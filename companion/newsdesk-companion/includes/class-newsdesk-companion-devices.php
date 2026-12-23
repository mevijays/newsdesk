<?php
/**
 * Connected computers, connection codes and used nonces.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Stores which computers may sign requests for which account.
 *
 * Only public keys are kept, and of connection codes only a hash, so a copy of
 * the database does not let anyone in.
 */
class NewsDesk_Companion_Devices {

	const ROLES_OPTION  = 'newsdesk_companion_allowed_roles'; // Missing: every role that may write.
	const CODE_PREFIX   = 'newsdesk1';
	const CODE_LIFETIME = 600; // Seconds.
	const MAX_PER_USER  = 20;
	const SEEN_INTERVAL = 300; // Seconds between writes of the last-used time.

	/**
	 * The table of connected computers.
	 *
	 * @return string
	 */
	private static function table() {
		global $wpdb;
		return $wpdb->prefix . 'newsdesk_devices';
	}

	/**
	 * The table of things that work once: connection codes and nonces.
	 *
	 * @return string
	 */
	private static function once_table() {
		global $wpdb;
		return $wpdb->prefix . 'newsdesk_once';
	}

	/**
	 * Creates or updates the tables.
	 */
	public static function install() {
		global $wpdb;
		require_once ABSPATH . 'wp-admin/includes/upgrade.php';
		$charset = $wpdb->get_charset_collate();
		$devices = self::table();
		$once    = self::once_table();
		dbDelta(
			"CREATE TABLE $devices (
  id varchar(32) NOT NULL,
  user_id bigint(20) unsigned NOT NULL,
  public_key varchar(64) NOT NULL,
  name varchar(100) NOT NULL DEFAULT '',
  created bigint(20) NOT NULL,
  last_used bigint(20) NOT NULL DEFAULT 0,
  PRIMARY KEY  (id),
  KEY user_id (user_id)
) $charset;"
		);
		dbDelta(
			"CREATE TABLE $once (
  token char(64) NOT NULL,
  user_id bigint(20) unsigned NOT NULL DEFAULT 0,
  expires bigint(20) NOT NULL,
  PRIMARY KEY  (token),
  KEY expires (expires),
  KEY user_id (user_id)
) $charset;"
		);
	}

	/**
	 * Removes the tables and settings of the current site.
	 */
	public static function uninstall() {
		global $wpdb;
		foreach ( array( self::table(), self::once_table() ) as $table ) {
			// phpcs:ignore WordPress.DB -- a table of this plugin; its name has no outside input.
			$wpdb->query( "DROP TABLE IF EXISTS $table" );
		}
		delete_option( self::ROLES_OPTION );
	}

	/**
	 * The role names an admin chose, or null while every writer may connect.
	 *
	 * @return string[]|null
	 */
	public static function allowed_roles() {
		$roles = get_option( self::ROLES_OPTION, null );
		return is_array( $roles ) ? array_values( array_map( 'strval', $roles ) ) : null;
	}

	/**
	 * Whether the account may connect a computer and use a connected one. Checked
	 * again with every request.
	 *
	 * @param WP_User|false|null $user Account.
	 * @return bool
	 */
	public static function user_allowed( $user ) {
		if ( ! $user instanceof WP_User || ! $user->exists() || ! user_can( $user, 'edit_posts' ) ) {
			return false;
		}
		if ( is_multisite() && ! is_user_member_of_blog( $user->ID ) && ! is_super_admin( $user->ID ) ) {
			return false;
		}
		$roles = self::allowed_roles();
		return null === $roles || array_intersect( $roles, (array) $user->roles ) || ( is_multisite() && is_super_admin( $user->ID ) );
	}

	/**
	 * Bytes as base64url without padding.
	 *
	 * @param string $bytes Bytes.
	 * @return string
	 */
	public static function encode( $bytes ) {
		// phpcs:ignore WordPress.PHP.DiscouragedPHPFunctions -- an encoding for a code people copy.
		return rtrim( strtr( base64_encode( $bytes ), '+/', '-_' ), '=' );
	}

	/**
	 * Makes a connection code for the account and forgets its older one.
	 *
	 * @param int $user_id Account.
	 * @return string|null The code, shown once; null when it could not be stored.
	 */
	public static function create_code( $user_id ) {
		global $wpdb;
		self::forget_expired();
		// phpcs:ignore WordPress.DB
		$wpdb->delete( self::once_table(), array( 'user_id' => $user_id ), array( '%d' ) );
		$secret = self::encode( random_bytes( 16 ) );
		// phpcs:ignore WordPress.DB
		$stored = $wpdb->insert(
			self::once_table(),
			array(
				'token'   => self::code_token( $secret ),
				'user_id' => $user_id,
				'expires' => time() + self::CODE_LIFETIME,
			),
			array( '%s', '%d', '%d' )
		);
		if ( ! $stored ) {
			return null;
		}
		return self::CODE_PREFIX . '.' . self::encode( NewsDesk_Companion_Gateway::site_url() ) . '.' . $secret;
	}

	/**
	 * The stored form of a code's secret.
	 *
	 * @param string $secret Secret part of the code.
	 * @return string
	 */
	private static function code_token( $secret ) {
		return hash( 'sha256', "code\n" . $secret );
	}

	/**
	 * The account a code belongs to, or 0. Does not use the code up.
	 *
	 * @param string $secret Secret part of the code.
	 * @return int
	 */
	public static function code_owner( $secret ) {
		global $wpdb;
		$table = self::once_table();
		// phpcs:ignore WordPress.DB
		return (int) $wpdb->get_var( $wpdb->prepare( "SELECT user_id FROM $table WHERE token = %s AND user_id > 0 AND expires > %d", self::code_token( $secret ), time() ) );
	}

	/**
	 * Uses a code up. Of two requests at the same time only one gets true.
	 *
	 * @param string $secret Secret part of the code.
	 * @return bool
	 */
	public static function use_code( $secret ) {
		global $wpdb;
		$table = self::once_table();
		// phpcs:ignore WordPress.DB
		return 1 === $wpdb->query( $wpdb->prepare( "DELETE FROM $table WHERE token = %s AND user_id > 0 AND expires > %d", self::code_token( $secret ), time() ) );
	}

	/**
	 * Records a nonce. False when it was used before, or could not be recorded.
	 *
	 * @param string $device_id Computer.
	 * @param string $nonce     Nonce.
	 * @param int    $expires   Unix time after which the request is too old anyway.
	 * @return bool
	 */
	public static function use_nonce( $device_id, $nonce, $expires ) {
		global $wpdb;
		if ( 1 === wp_rand( 1, 50 ) ) {
			self::forget_expired();
		}
		$table = self::once_table();
		// phpcs:ignore WordPress.DB
		return 1 === $wpdb->query( $wpdb->prepare( "INSERT IGNORE INTO $table (token, user_id, expires) VALUES (%s, 0, %d)", hash( 'sha256', "nonce\n$device_id\n$nonce" ), $expires ) );
	}

	/**
	 * Deletes codes and nonces that no longer matter.
	 */
	private static function forget_expired() {
		global $wpdb;
		$table = self::once_table();
		// phpcs:ignore WordPress.DB
		$wpdb->query( $wpdb->prepare( "DELETE FROM $table WHERE expires < %d", time() ) );
	}

	/**
	 * Adds a computer.
	 *
	 * @param int    $user_id    Account.
	 * @param string $public_key Base64 of the Ed25519 public key.
	 * @param string $name       Name of the computer.
	 * @return string|null Its ID; null when it could not be stored.
	 */
	public static function add( $user_id, $public_key, $name ) {
		global $wpdb;
		$id = bin2hex( random_bytes( 16 ) );
		// phpcs:ignore WordPress.DB
		$stored = $wpdb->insert(
			self::table(),
			array(
				'id'         => $id,
				'user_id'    => $user_id,
				'public_key' => $public_key,
				'name'       => $name,
				'created'    => time(),
				'last_used'  => time(),
			),
			array( '%s', '%d', '%s', '%s', '%d', '%d' )
		);
		return $stored ? $id : null;
	}

	/**
	 * A computer by its ID.
	 *
	 * @param string $id ID.
	 * @return object|null
	 */
	public static function get( $id ) {
		global $wpdb;
		$table = self::table();
		// phpcs:ignore WordPress.DB
		return $wpdb->get_row( $wpdb->prepare( "SELECT * FROM $table WHERE id = %s", $id ) );
	}

	/**
	 * Computers, most recently used first.
	 *
	 * @param int $user_id Only those of this account; 0 for all.
	 * @return object[]
	 */
	public static function all( $user_id = 0 ) {
		global $wpdb;
		$table = self::table();
		if ( $user_id > 0 ) {
			// phpcs:ignore WordPress.DB
			return (array) $wpdb->get_results( $wpdb->prepare( "SELECT * FROM $table WHERE user_id = %d ORDER BY last_used DESC", $user_id ) );
		}
		// phpcs:ignore WordPress.DB
		return (array) $wpdb->get_results( "SELECT * FROM $table ORDER BY last_used DESC LIMIT 500" );
	}

	/**
	 * Notes that a computer was used, at most once every five minutes.
	 *
	 * @param object $device Computer.
	 */
	public static function touch( $device ) {
		global $wpdb;
		if ( time() - (int) $device->last_used >= self::SEEN_INTERVAL ) {
			// phpcs:ignore WordPress.DB
			$wpdb->update( self::table(), array( 'last_used' => time() ), array( 'id' => $device->id ), array( '%d' ), array( '%s' ) );
		}
	}

	/**
	 * Disconnects a computer.
	 *
	 * @param string $id ID.
	 * @return bool
	 */
	public static function remove( $id ) {
		global $wpdb;
		// phpcs:ignore WordPress.DB
		return (bool) $wpdb->delete( self::table(), array( 'id' => $id ), array( '%s' ) );
	}

	/**
	 * Disconnects every computer of an account and drops its code, when the account
	 * is deleted or leaves the site.
	 *
	 * @param int $user_id Account.
	 */
	public static function remove_user( $user_id ) {
		global $wpdb;
		foreach ( array( self::table(), self::once_table() ) as $table ) {
			// phpcs:ignore WordPress.DB
			$wpdb->delete( $table, array( 'user_id' => (int) $user_id ), array( '%d' ) );
		}
	}

	/**
	 * As remove_user, on the site of a network that the account leaves.
	 *
	 * @param int $user_id Account.
	 * @param int $blog_id Site.
	 */
	public static function remove_user_from_site( $user_id, $blog_id ) {
		if ( (int) $blog_id === get_current_blog_id() ) {
			self::remove_user( $user_id );
		}
	}
}
