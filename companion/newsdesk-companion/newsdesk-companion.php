<?php
/**
 * Plugin Name:       NewsDesk Companion
 * Description:       Lets the NewsDesk desktop app show who is editing a story, who is signed in, available updates, SEO fields and review notes, and adds the News Writer role.
 * Version:           1.1.0
 * Requires at least: 6.0
 * Requires PHP:      7.4
 * Author:            NewsDesk
 * License:           GPLv2 or later
 * License URI:       https://www.gnu.org/licenses/gpl-2.0.html
 * Text Domain:       newsdesk-companion
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

define( 'NEWSDESK_COMPANION_VERSION', '1.1.0' );
define( 'NEWSDESK_COMPANION_DIR', plugin_dir_path( __FILE__ ) );

require_once NEWSDESK_COMPANION_DIR . 'includes/class-newsdesk-companion-roles.php';
require_once NEWSDESK_COMPANION_DIR . 'includes/class-newsdesk-companion-site.php';
require_once NEWSDESK_COMPANION_DIR . 'includes/class-newsdesk-companion-users.php';
require_once NEWSDESK_COMPANION_DIR . 'includes/class-newsdesk-companion-lock.php';
require_once NEWSDESK_COMPANION_DIR . 'includes/class-newsdesk-companion-notes.php';
require_once NEWSDESK_COMPANION_DIR . 'includes/class-newsdesk-companion-seo.php';
require_once NEWSDESK_COMPANION_DIR . 'includes/class-newsdesk-companion-rest.php';

register_activation_hook( __FILE__, array( 'NewsDesk_Companion_Roles', 'install' ) );

add_action( 'plugins_loaded', array( 'NewsDesk_Companion_Roles', 'maybe_upgrade' ) );
add_action( 'rest_api_init', array( 'NewsDesk_Companion_REST', 'register_routes' ) );
add_action( 'rest_api_init', array( 'NewsDesk_Companion_SEO', 'register_field' ) );
add_action( 'shutdown', array( 'NewsDesk_Companion_Users', 'record_last_seen' ) );
