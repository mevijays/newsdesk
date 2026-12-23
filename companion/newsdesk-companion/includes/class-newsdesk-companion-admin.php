<?php
/**
 * The NewsDesk page in wp-admin.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Lets users connect and disconnect their computers, and admins choose who may.
 */
class NewsDesk_Companion_Admin {

	const PAGE = 'newsdesk';

	/**
	 * The code made by this request, shown once and never stored readable.
	 *
	 * @var string|null
	 */
	private static $code = null;

	/**
	 * Whether making a code failed.
	 *
	 * @var bool
	 */
	private static $failed = false;

	/**
	 * Adds the page to the menu of accounts that may connect, and of admins.
	 */
	public static function add_page() {
		if ( ! NewsDesk_Companion_Devices::user_allowed( wp_get_current_user() ) && ! current_user_can( 'manage_options' ) ) {
			return;
		}
		$hook = add_menu_page( 'NewsDesk', 'NewsDesk', 'read', self::PAGE, array( __CLASS__, 'render' ), 'dashicons-edit-page', 81 );
		add_action( 'load-' . $hook, array( __CLASS__, 'handle' ) );
	}

	/**
	 * Handles the forms of the page before it is shown.
	 */
	public static function handle() {
		if ( ! isset( $_SERVER['REQUEST_METHOD'] ) || 'POST' !== $_SERVER['REQUEST_METHOD'] ) {
			return;
		}
		check_admin_referer( 'newsdesk-page' );
		$action = isset( $_POST['newsdesk_action'] ) ? sanitize_key( $_POST['newsdesk_action'] ) : '';
		$done   = '';
		if ( 'code' === $action && NewsDesk_Companion_Devices::user_allowed( wp_get_current_user() ) ) {
			self::$code   = NewsDesk_Companion_Devices::create_code( get_current_user_id() );
			self::$failed = null === self::$code;
			return; // Shown in this answer, so that it is in no address and no log.
		}
		if ( 'disconnect' === $action && isset( $_POST['device'] ) ) {
			$device = NewsDesk_Companion_Devices::get( sanitize_key( $_POST['device'] ) );
			if ( $device && ( (int) $device->user_id === get_current_user_id() || current_user_can( 'manage_options' ) ) ) {
				NewsDesk_Companion_Devices::remove( $device->id );
				$done = 'disconnected';
			}
		}
		if ( 'roles' === $action && current_user_can( 'manage_options' ) ) {
			$chosen = isset( $_POST['roles'] ) ? array_map( 'sanitize_text_field', (array) wp_unslash( $_POST['roles'] ) ) : array();
			$known  = array_map( 'strval', array_keys( self::writer_roles() ) );
			$chosen = array_values( array_intersect( $known, $chosen ) );
			if ( $chosen === $known ) {
				delete_option( NewsDesk_Companion_Devices::ROLES_OPTION ); // Also roles added later.
			} else {
				update_option( NewsDesk_Companion_Devices::ROLES_OPTION, $chosen );
			}
			$done = 'saved';
		}
		wp_safe_redirect( add_query_arg( 'done', $done, menu_page_url( self::PAGE, false ) ) );
		exit;
	}

	/**
	 * Roles that may write stories: name => translated name.
	 *
	 * @return array<string, string>
	 */
	private static function writer_roles() {
		$out = array();
		foreach ( wp_roles()->roles as $name => $role ) {
			if ( ! empty( $role['capabilities']['edit_posts'] ) ) {
				$out[ $name ] = translate_user_role( $role['name'] );
			}
		}
		return $out;
	}

	/**
	 * Shows the page.
	 */
	public static function render() {
		$admin = current_user_can( 'manage_options' );
		$done  = isset( $_GET['done'] ) ? sanitize_key( $_GET['done'] ) : ''; // phpcs:ignore WordPress.Security.NonceVerification -- only chooses a message.
		?>
		<div class="wrap">
			<h1>NewsDesk</h1>
			<?php
			if ( 'disconnected' === $done ) {
				self::notice( __( 'The computer is disconnected.', 'newsdesk-companion' ) );
			} elseif ( 'saved' === $done ) {
				self::notice( __( 'Saved.', 'newsdesk-companion' ) );
			}
			self::render_connect();
			self::render_devices( __( 'Your computers', 'newsdesk-companion' ), NewsDesk_Companion_Devices::all( get_current_user_id() ), false );
			if ( $admin ) {
				self::render_roles();
				self::render_devices( __( 'All connected computers', 'newsdesk-companion' ), NewsDesk_Companion_Devices::all(), true );
			}
			?>
		</div>
		<?php
	}

	/**
	 * Shows a message.
	 *
	 * @param string $text Text.
	 * @param string $type success or error.
	 */
	private static function notice( $text, $type = 'success' ) {
		printf( '<div class="notice notice-%s"><p>%s</p></div>', esc_attr( $type ), esc_html( $text ) );
	}

	/**
	 * The start of a form of this page.
	 *
	 * @param string $action What the form does.
	 */
	private static function form( $action ) {
		echo '<form method="post" action="' . esc_url( menu_page_url( self::PAGE, false ) ) . '">';
		wp_nonce_field( 'newsdesk-page' );
		echo '<input type="hidden" name="newsdesk_action" value="' . esc_attr( $action ) . '">';
	}

	/**
	 * Connecting a computer.
	 */
	private static function render_connect() {
		echo '<h2>' . esc_html__( 'Connect a computer', 'newsdesk-companion' ) . '</h2>';
		if ( ! NewsDesk_Companion_Devices::user_allowed( wp_get_current_user() ) ) {
			echo '<p>' . esc_html__( 'Your role may not connect NewsDesk. Choose the roles below.', 'newsdesk-companion' ) . '</p>';
			return;
		}
		if ( self::$failed ) {
			self::notice( __( 'The code could not be stored. Deactivate and activate the plugin, then try again.', 'newsdesk-companion' ), 'error' );
		}
		if ( null !== self::$code ) {
			?>
			<p><label for="newsdesk-code"><strong><?php esc_html_e( 'Copy this code and paste it in NewsDesk on your computer.', 'newsdesk-companion' ); ?></strong></label></p>
			<p>
				<input id="newsdesk-code" class="large-text code" style="max-width:46em" type="text" readonly value="<?php echo esc_attr( self::$code ); ?>" onfocus="this.select()">
				<button type="button" class="button button-primary" id="newsdesk-copy"><?php esc_html_e( 'Copy', 'newsdesk-companion' ); ?></button>
				<span id="newsdesk-copied" role="status"></span>
			</p>
			<p><?php esc_html_e( 'It works once, for the next 10 minutes. Do not send it to anyone: whoever has it can connect as you.', 'newsdesk-companion' ); ?></p>
			<script>
				document.getElementById( 'newsdesk-copy' ).addEventListener( 'click', function () {
					var field = document.getElementById( 'newsdesk-code' );
					field.select();
					var done = function () {
						document.getElementById( 'newsdesk-copied' ).textContent = <?php echo wp_json_encode( __( 'Copied', 'newsdesk-companion' ), JSON_HEX_TAG | JSON_HEX_AMP ); ?>;
					};
					if ( navigator.clipboard ) {
						navigator.clipboard.writeText( field.value ).then( done );
					} else if ( document.execCommand( 'copy' ) ) {
						done();
					}
				} );
			</script>
			<?php
			return;
		}
		echo '<p>' . esc_html__( 'NewsDesk connects to this site with a code, not with your password.', 'newsdesk-companion' ) . '</p>';
		self::form( 'code' );
		submit_button( __( 'Create a connection code', 'newsdesk-companion' ), 'primary', 'submit', false );
		echo '</form>';
	}

	/**
	 * A list of computers.
	 *
	 * @param string   $title     Heading.
	 * @param object[] $devices   Computers.
	 * @param bool     $with_user Whether to say whose they are.
	 */
	private static function render_devices( $title, $devices, $with_user ) {
		echo '<h2>' . esc_html( $title ) . '</h2>';
		if ( ! $devices ) {
			echo '<p>' . esc_html__( 'None yet.', 'newsdesk-companion' ) . '</p>';
			return;
		}
		?>
		<table class="widefat striped" style="max-width:60em">
			<thead><tr>
				<th scope="col"><?php esc_html_e( 'Computer', 'newsdesk-companion' ); ?></th>
				<?php if ( $with_user ) : ?>
					<th scope="col"><?php esc_html_e( 'Account', 'newsdesk-companion' ); ?></th>
				<?php endif; ?>
				<th scope="col"><?php esc_html_e( 'Connected', 'newsdesk-companion' ); ?></th>
				<th scope="col"><?php esc_html_e( 'Last used', 'newsdesk-companion' ); ?></th>
				<th scope="col"><span class="screen-reader-text"><?php esc_html_e( 'Actions', 'newsdesk-companion' ); ?></span></th>
			</tr></thead>
			<tbody>
			<?php
			foreach ( $devices as $device ) :
				$user = $with_user ? get_userdata( (int) $device->user_id ) : null;
				$name = '' !== $device->name ? $device->name : __( 'Unnamed computer', 'newsdesk-companion' );
				?>
				<tr>
					<td><?php echo esc_html( $name ); ?></td>
					<?php if ( $with_user ) : ?>
						<td><?php echo esc_html( $user ? $user->display_name : '-' ); ?></td>
					<?php endif; ?>
					<td><?php echo esc_html( wp_date( get_option( 'date_format' ), (int) $device->created ) ); ?></td>
					<td><?php echo esc_html( wp_date( get_option( 'date_format' ) . ' ' . get_option( 'time_format' ), (int) $device->last_used ) ); ?></td>
					<td>
						<?php self::form( 'disconnect' ); ?>
						<input type="hidden" name="device" value="<?php echo esc_attr( $device->id ); ?>">
						<?php /* translators: %s: name of a computer. */ ?>
						<button class="button" aria-label="<?php echo esc_attr( sprintf( __( 'Disconnect %s', 'newsdesk-companion' ), $name ) ); ?>"><?php esc_html_e( 'Disconnect', 'newsdesk-companion' ); ?></button>
						</form>
					</td>
				</tr>
			<?php endforeach; ?>
			</tbody>
		</table>
		<?php
	}

	/**
	 * Which roles may connect.
	 */
	private static function render_roles() {
		$allowed = NewsDesk_Companion_Devices::allowed_roles();
		echo '<h2>' . esc_html__( 'Who may connect', 'newsdesk-companion' ) . '</h2>';
		echo '<p>' . esc_html__( 'Connected computers of other roles stop working at once.', 'newsdesk-companion' ) . '</p>';
		self::form( 'roles' );
		echo '<fieldset><legend class="screen-reader-text">' . esc_html__( 'Who may connect', 'newsdesk-companion' ) . '</legend>';
		foreach ( self::writer_roles() as $name => $label ) {
			printf(
				'<p><label><input type="checkbox" name="roles[]" value="%s"%s> %s</label></p>',
				esc_attr( $name ),
				checked( null === $allowed || in_array( (string) $name, $allowed, true ), true, false ),
				esc_html( $label )
			);
		}
		echo '</fieldset>';
		submit_button( __( 'Save roles', 'newsdesk-companion' ), 'secondary', 'submit', false );
		echo '</form>';
	}
}
