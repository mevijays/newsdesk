<?php
/**
 * Software versions and available updates, for NewsDesk's site health view.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Answers GET /newsdesk/v1/site.
 *
 * Every account that may write gets the plugin version and the features it may
 * use. Software versions and updates go only to accounts with activate_plugins,
 * the capability WordPress's own /wp/v2/plugins endpoint asks for. Updates are
 * read from what WordPress stored at its last check; this never contacts
 * wordpress.org.
 */
class NewsDesk_Companion_Site {

	/**
	 * Whether the current account may see versions and updates.
	 *
	 * @return bool
	 */
	public static function can_see_health() {
		return current_user_can( 'activate_plugins' );
	}

	/**
	 * The features of the plugin the current account may use.
	 *
	 * @return string[]
	 */
	public static function features() {
		$features = array( 'notes', 'lock' );
		if ( 'none' !== NewsDesk_Companion_SEO::active_plugin() ) {
			$features[] = 'seo';
		}
		if ( current_user_can( 'list_users' ) ) {
			$features[] = 'users';
		}
		if ( self::can_see_health() ) {
			$features[] = 'health';
		}
		if ( NewsDesk_Companion_Roles::exists() ) {
			// The site offers the role; an admin can give it to this account.
			$features[] = 'writer_role';
		}
		return $features;
	}

	/**
	 * The answer for the current account.
	 *
	 * @return array<string, mixed>
	 */
	public static function describe() {
		$out = array(
			'version'    => NEWSDESK_COMPANION_VERSION,
			'wpVersion'  => '',
			'wpUpdate'   => '',
			'phpVersion' => '',
			'plugins'    => null,
			'themes'     => null,
			'features'   => self::features(),
			'updatesCheckedAt' => null,
		);
		if ( ! self::can_see_health() ) {
			return $out;
		}
		$out['wpVersion']  = (string) get_bloginfo( 'version' );
		$out['wpUpdate']   = self::core_update( $out['wpVersion'] );
		$out['phpVersion'] = PHP_VERSION;
		$out['plugins']    = self::plugins();
		$out['themes']     = self::themes();

		$out['updatesCheckedAt'] = self::updates_checked_at();
		return $out;
	}

	/**
	 * When WordPress last checked for updates of core, plugins and themes, the
	 * oldest of the three, or null when one of them never ran. A host that blocks
	 * requests to wordpress.org leaves this empty or old, and then "no update"
	 * means "not known".
	 *
	 * @return string|null RFC 3339 time in UTC.
	 */
	private static function updates_checked_at() {
		$oldest = null;
		foreach ( array( 'update_core', 'update_plugins', 'update_themes' ) as $key ) {
			$stored = get_site_transient( $key );
			if ( ! is_object( $stored ) || empty( $stored->last_checked ) ) {
				return null;
			}
			$at     = (int) $stored->last_checked;
			$oldest = null === $oldest ? $at : min( $oldest, $at );
		}
		return gmdate( 'Y-m-d\\TH:i:s\\Z', $oldest );
	}

	/**
	 * The newest core version offered at WordPress's last check, or ''.
	 *
	 * @param string $current The installed version.
	 * @return string
	 */
	private static function core_update( $current ) {
		$stored = get_site_transient( 'update_core' );
		if ( ! is_object( $stored ) || empty( $stored->updates ) || ! is_array( $stored->updates ) ) {
			return '';
		}
		$best = '';
		foreach ( $stored->updates as $offer ) {
			if ( ! is_object( $offer ) || ! isset( $offer->response, $offer->current ) || 'upgrade' !== $offer->response ) {
				continue;
			}
			$version = (string) $offer->current;
			if ( version_compare( $version, $current, '>' ) && ( '' === $best || version_compare( $version, $best, '>' ) ) ) {
				$best = $version;
			}
		}
		return $best;
	}

	/**
	 * Installed plugins with their stored updates.
	 *
	 * @return array<int, array<string, mixed>>
	 */
	private static function plugins() {
		if ( ! function_exists( 'get_plugins' ) ) {
			require_once ABSPATH . 'wp-admin/includes/plugin.php';
		}
		$stored  = get_site_transient( 'update_plugins' );
		$updates = self::stored_list( $stored, 'response' );
		$current = self::stored_list( $stored, 'no_update' );
		$out     = array();
		foreach ( get_plugins() as $file => $data ) {
			$update = '';
			if ( isset( $updates[ $file ] ) && is_object( $updates[ $file ] ) && isset( $updates[ $file ]->new_version ) ) {
				$update = (string) $updates[ $file ]->new_version;
			}
			$out[] = array(
				'slug'        => preg_replace( '/\.php$/', '', $file ),
				'name'        => wp_strip_all_tags( (string) $data['Name'] ),
				'version'     => (string) $data['Version'],
				'active'      => is_plugin_active( $file ),
				'update'      => $update,
				// Whether WordPress's last check covered it: plugins it could not ask
				// about, such as paid ones without an updater, are in neither list.
				'updateKnown' => isset( $updates[ $file ] ) || isset( $current[ $file ] ),
			);
		}
		return $out;
	}

	/**
	 * Installed themes with their stored updates. The active theme and its parent
	 * are both marked active.
	 *
	 * @return array<int, array<string, mixed>>
	 */
	private static function themes() {
		$stored  = get_site_transient( 'update_themes' );
		$updates = self::stored_list( $stored, 'response' );
		$current = self::stored_list( $stored, 'no_update' );
		$active  = array( get_stylesheet(), get_template() );
		$out     = array();
		foreach ( wp_get_themes() as $slug => $theme ) {
			$update = '';
			if ( isset( $updates[ $slug ]['new_version'] ) ) {
				$update = (string) $updates[ $slug ]['new_version'];
			}
			$out[] = array(
				'slug'        => (string) $slug,
				'name'        => wp_strip_all_tags( (string) $theme->get( 'Name' ) ),
				'version'     => (string) $theme->get( 'Version' ),
				'active'      => in_array( (string) $slug, $active, true ),
				'update'      => $update,
				'updateKnown' => isset( $updates[ $slug ] ) || isset( $current[ $slug ] ),
			);
		}
		return $out;
	}

	/**
	 * One list of WordPress's stored update check: "response" (updates) or
	 * "no_update" (checked and current).
	 *
	 * @param mixed  $stored The site transient.
	 * @param string $key    Which list.
	 * @return array<string, mixed>
	 */
	private static function stored_list( $stored, $key ) {
		return ( is_object( $stored ) && isset( $stored->$key ) && is_array( $stored->$key ) ) ? $stored->$key : array();
	}
}
