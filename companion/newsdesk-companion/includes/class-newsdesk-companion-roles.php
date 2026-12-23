<?php
/**
 * The News Writer role, and setup when the plugin is activated or updated.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Adds the News Writer role: writers who may upload images but not publish.
 */
class NewsDesk_Companion_Roles {

	const ROLE           = 'newsdesk_writer';
	const VERSION_OPTION = 'newsdesk_companion_version';

	/**
	 * Capabilities of the News Writer role. Like Contributor, plus image uploads.
	 *
	 * @return array<string, bool>
	 */
	public static function capabilities() {
		return array(
			'read'         => true,
			'edit_posts'   => true,
			'delete_posts' => true,
			'upload_files' => true,
		);
	}

	/**
	 * Runs on activation: adds the role when it is missing, creates the tables and
	 * records the version.
	 */
	public static function install() {
		if ( null === get_role( self::ROLE ) ) {
			// Role names are stored untranslated, as WordPress does for its own roles.
			add_role( self::ROLE, 'News Writer', self::capabilities() );
		}
		NewsDesk_Companion_Devices::install();
		update_option( self::VERSION_OPTION, NEWSDESK_COMPANION_VERSION );
	}

	/**
	 * Repeats the setup after the plugin files were replaced without a new activation.
	 */
	public static function maybe_upgrade() {
		if ( get_option( self::VERSION_OPTION ) !== NEWSDESK_COMPANION_VERSION ) {
			self::install();
		}
	}

	/**
	 * Whether the site offers the News Writer role.
	 *
	 * @return bool
	 */
	public static function exists() {
		return null !== get_role( self::ROLE );
	}
}
