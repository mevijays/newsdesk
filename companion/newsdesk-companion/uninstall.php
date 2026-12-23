<?php
/**
 * Removes what the plugin stored when it is deleted from the Plugins screen.
 *
 * Removed: connected computers and connection codes, review notes and their
 * index (each NewsDesk computer keeps its own copy), the last-seen times, the plugin's version option, and the News Writer
 * role when no account has it. Kept: the role while any account has it, so that
 * nobody loses access, and the SEO plugin's own fields.
 *
 * @package NewsDesk_Companion
 */

defined( 'WP_UNINSTALL_PLUGIN' ) || exit;

require_once __DIR__ . '/includes/class-newsdesk-companion-devices.php';

/**
 * Removes the plugin's data from the current site.
 */
function newsdesk_companion_uninstall_site() {
	delete_metadata( 'post', 0, '_newsdesk_note', '', true );
	delete_metadata( 'post', 0, '_newsdesk_note_at', '', true );
	delete_option( 'newsdesk_companion_version' );
	NewsDesk_Companion_Devices::uninstall();
	$holders = get_users(
		array(
			'role'        => 'newsdesk_writer',
			'number'      => 1,
			'fields'      => 'ID',
			'count_total' => false,
		)
	);
	if ( empty( $holders ) ) {
		remove_role( 'newsdesk_writer' );
	}
}

newsdesk_companion_uninstall_site();
// User meta is shared by all sites of a network.
delete_metadata( 'user', 0, 'newsdesk_last_seen', '', true );
