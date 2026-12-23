<?php
/**
 * The address NewsDesk connects to: /?newsdesk-gateway=1.
 *
 * The protocol is described in docs/PLUGIN_CONNECTION.md of the NewsDesk project.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Checks signed requests from connected computers and runs them inside WordPress
 * as the account that connected the computer.
 *
 * Nothing in a request is used before its signature is checked, except the
 * device ID, the connection code and the time, which decide how to check it.
 */
class NewsDesk_Companion_Gateway {

	const PARAM     = 'newsdesk-gateway';
	const CONTEXT   = "newsdesk-gateway-1\n"; // What signatures start with, so that they mean nothing elsewhere.
	const TOLERANCE = 300;                    // Seconds a computer's clock may differ.

	/**
	 * The WordPress REST requests that are let through: pattern => methods. A
	 * connected computer can do nothing else, whatever its account may do.
	 */
	const ROUTES = array(
		'/wp/v2/(posts|media|tags)'                      => 'GET POST',
		'/wp/v2/(categories|users|plugins|themes)'       => 'GET',
		'/wp/v2/posts/\d+'                               => 'GET POST DELETE',
		'/wp/v2/posts/\d+/revisions'                     => 'GET',
		'/wp/v2/media/\d+'                               => 'GET',
		'/wp/v2/media/\d+/post-process'                  => 'POST',
		'/wp-abilities/v1/abilities/core/(get-site-info|get-environment-info)/run' => 'GET',
		'/newsdesk/v1/(site|users|notes)'                => 'GET',
		'/newsdesk/v1/posts/\d+/(lock|notes)'            => 'GET POST',
	);

	/**
	 * Takes over the request when it is for the gateway.
	 */
	public static function maybe_serve() {
		// phpcs:ignore WordPress.Security.NonceVerification -- requests are signed; no cookie counts here.
		if ( ! isset( $_GET[ self::PARAM ] ) || ! isset( $_SERVER['REQUEST_METHOD'] ) ) {
			return;
		}
		if ( ! defined( 'DONOTCACHEPAGE' ) ) {
			define( 'DONOTCACHEPAGE', true ); // Read by the common page cache plugins.
		}
		if ( 'POST' === $_SERVER['REQUEST_METHOD'] ) {
			self::answer( self::handle() );
		}
		self::answer( self::hello() );
	}

	/**
	 * The site's public address with a slash at the end, as set in Settings. When
	 * the public pages are on another server, the address of WordPress itself.
	 *
	 * @return string
	 */
	public static function site_url() {
		$home = (string) get_option( 'home' );
		$wp   = (string) get_option( 'siteurl' );
		$host = static function ( $url ) {
			return preg_replace( '/^www\./', '', strtolower( (string) wp_parse_url( $url, PHP_URL_HOST ) ) );
		};
		if ( $host( $home ) !== $host( $wp ) ) {
			$home = $wp;
		}
		// Only ever up to https: behind a proxy WordPress may not know that it is on https.
		return trailingslashit( is_ssl() ? set_url_scheme( $home, 'https' ) : $home );
	}

	/**
	 * What anyone may know: the plugin is here, and where to get a code.
	 *
	 * @return array<string, mixed>
	 */
	private static function hello() {
		return array(
			'hello'   => true,
			'site'    => self::site_url(),
			'name'    => wp_specialchars_decode( (string) get_bloginfo( 'name' ), ENT_QUOTES ),
			'pairUrl' => admin_url( 'admin.php?page=' . NewsDesk_Companion_Admin::PAGE ),
		);
	}

	/**
	 * An error of the gateway itself, as opposed to one of WordPress.
	 *
	 * @param string $code    Code from the protocol description.
	 * @param string $message Explanation.
	 * @return array<string, mixed>
	 */
	private static function error( $code, $message ) {
		return array(
			'error'   => $code,
			'message' => $message,
			'time'    => time(),
		);
	}

	/**
	 * Sends the answer and ends the request. Always HTTP 200: error pages of the
	 * server must not replace it, and NewsDesk can tell it from a firewall's.
	 *
	 * @param array<string, mixed> $answer Answer.
	 */
	private static function answer( $answer ) {
		while ( ob_get_level() > 0 && ob_end_clean() ) {
			continue; // Notices of other plugins would break the JSON.
		}
		status_header( 200 );
		nocache_headers();
		header( 'Content-Type: application/json; charset=UTF-8' );
		header( 'X-Content-Type-Options: nosniff' );
		header( 'X-Robots-Tag: noindex' );
		$json = wp_json_encode( array( 'newsdesk' => 1 ) + $answer );
		if ( false === $json ) {
			$json = wp_json_encode( array( 'newsdesk' => 1 ) + self::error( 'internal', 'The answer could not be written as JSON.' ) );
		}
		echo $json; // phpcs:ignore WordPress.Security.EscapeOutput -- JSON.
		exit;
	}

	/**
	 * Reads the envelope and signature from a JSON or multipart body.
	 *
	 * @return array{0: string, 1: string}|null
	 */
	private static function read() {
		$type = isset( $_SERVER['CONTENT_TYPE'] ) ? strtolower( (string) $_SERVER['CONTENT_TYPE'] ) : ''; // phpcs:ignore WordPress.Security.ValidatedSanitizedInput
		if ( 0 === strpos( $type, 'multipart/form-data' ) ) {
			// phpcs:disable WordPress.Security.NonceVerification, WordPress.Security.ValidatedSanitizedInput -- the signature covers the exact bytes.
			$envelope  = isset( $_POST['envelope'] ) ? wp_unslash( $_POST['envelope'] ) : null;
			$signature = isset( $_POST['signature'] ) ? wp_unslash( $_POST['signature'] ) : null;
			// phpcs:enable
		} else {
			$body      = json_decode( (string) file_get_contents( 'php://input' ), true, 4 );
			$envelope  = isset( $body['envelope'] ) ? $body['envelope'] : null;
			$signature = isset( $body['signature'] ) ? $body['signature'] : null;
		}
		return is_string( $envelope ) && is_string( $signature ) ? array( $envelope, $signature ) : null;
	}

	/**
	 * Whether the signature belongs to the envelope and key.
	 *
	 * @param string $envelope   Signed text.
	 * @param string $signature  Base64 of the signature.
	 * @param string $public_key Base64 of the key.
	 * @return bool
	 */
	private static function verify( $envelope, $signature, $public_key ) {
		// phpcs:disable WordPress.PHP.DiscouragedPHPFunctions
		$signature  = base64_decode( $signature, true );
		$public_key = base64_decode( $public_key, true );
		// phpcs:enable
		if ( ! is_string( $signature ) || 64 !== strlen( $signature ) || ! is_string( $public_key ) || 32 !== strlen( $public_key ) ) {
			return false;
		}
		try {
			// WordPress brings this function along for servers without the extension.
			return sodium_crypto_sign_verify_detached( $signature, self::CONTEXT . $envelope, $public_key );
		} catch ( Throwable $e ) {
			return false; // For example a key that is not a point on the curve.
		}
	}

	/**
	 * A text field of the envelope, or ''.
	 *
	 * @param array<string, mixed> $in    Envelope.
	 * @param string               $field Name.
	 * @return string
	 */
	private static function text( $in, $field ) {
		return isset( $in[ $field ] ) && is_string( $in[ $field ] ) ? $in[ $field ] : '';
	}

	/**
	 * Handles a POST request.
	 *
	 * @return array<string, mixed>
	 */
	private static function handle() {
		$parts = self::read();
		if ( null === $parts ) {
			return self::too_large() ? self::too_large_answer() : self::error( 'invalid', 'This is not a NewsDesk request.' );
		}
		list( $envelope, $signature ) = $parts;

		$in = json_decode( $envelope, true, 8 );
		if ( ! is_array( $in ) || ! isset( $in['time'] ) || ! is_int( $in['time'] ) || ! preg_match( '/^[A-Za-z0-9_-]{16,64}$/D', self::text( $in, 'nonce' ) ) ) {
			return self::error( 'invalid', 'This is not a NewsDesk request.' );
		}
		if ( abs( time() - $in['time'] ) > self::TOLERANCE ) {
			return self::error( 'clock', 'The clocks of the computer and the site differ too much.' );
		}
		if ( 'pair' === self::text( $in, 'op' ) ) {
			return self::pair( $in, $envelope, $signature );
		}

		$id     = self::text( $in, 'device' );
		$device = preg_match( '/^[0-9a-f]{32}$/D', $id ) ? NewsDesk_Companion_Devices::get( $id ) : null;
		if ( ! $device ) {
			return self::error( 'unknown_device', 'This computer is not connected to the site.' );
		}
		if ( ! self::verify( $envelope, $signature, $device->public_key ) ) {
			return self::error( 'bad_signature', 'The signature does not match the request.' );
		}
		if ( ! NewsDesk_Companion_Devices::use_nonce( $device->id, $in['nonce'], $in['time'] + self::TOLERANCE + 60 ) ) {
			return self::error( 'replayed', 'This request was already handled.' );
		}
		if ( 'disconnect' === self::text( $in, 'op' ) ) { // Also for accounts that may no longer connect.
			NewsDesk_Companion_Devices::remove( $device->id );
			return self::result( array( 'disconnected' => true ) );
		}
		$user = get_userdata( (int) $device->user_id );
		if ( ! $user ) {
			return self::error( 'unknown_device', 'The account of this computer no longer exists.' );
		}
		if ( ! NewsDesk_Companion_Devices::user_allowed( $user ) ) {
			return self::error( 'not_allowed', 'This account may not use NewsDesk on this site.' );
		}
		NewsDesk_Companion_Devices::touch( $device );
		wp_set_current_user( $user->ID );

		switch ( self::text( $in, 'op' ) ) {
			case 'request':
				return self::run( $in );
			case 'me':
				return self::result( self::me( $user ) );
			case 'info':
				return self::result( self::info() );
			case 'echo':
				return self::echo_back( $in );
		}
		return self::error( 'invalid', 'This is not a NewsDesk request.' );
	}

	/**
	 * An answer that did not come from WordPress's REST API.
	 *
	 * @param mixed $body   Body.
	 * @param int   $status Status.
	 * @return array<string, mixed>
	 */
	private static function result( $body, $status = 200 ) {
		return array(
			'status'  => $status,
			'headers' => new stdClass(),
			'body'    => $body,
		);
	}

	/**
	 * Connects a computer.
	 *
	 * @param array<string, mixed> $in        Envelope.
	 * @param string               $envelope  Its text.
	 * @param string               $signature Made with the new key.
	 * @return array<string, mixed>
	 */
	private static function pair( $in, $envelope, $signature ) {
		$code = self::text( $in, 'code' );
		$user = get_userdata( '' === $code ? 0 : NewsDesk_Companion_Devices::code_owner( $code ) );
		if ( ! $user ) {
			return self::error( 'bad_code', 'This connection code is wrong, was already used or is too old.' );
		}
		if ( ! self::verify( $envelope, $signature, self::text( $in, 'key' ) ) ) {
			return self::error( 'bad_signature', 'The signature does not match the request.' );
		}
		if ( ! NewsDesk_Companion_Devices::user_allowed( $user ) ) {
			return self::error( 'not_allowed', 'This account may not use NewsDesk on this site.' );
		}
		if ( count( NewsDesk_Companion_Devices::all( $user->ID ) ) >= NewsDesk_Companion_Devices::MAX_PER_USER ) {
			return self::error( 'too_many', 'This account has too many connected computers.' );
		}
		if ( ! NewsDesk_Companion_Devices::use_code( $code ) ) {
			return self::error( 'bad_code', 'This connection code was already used.' );
		}
		$name = mb_substr( sanitize_text_field( self::text( $in, 'name' ) ), 0, 100 );
		$id   = NewsDesk_Companion_Devices::add( $user->ID, self::text( $in, 'key' ), $name );
		if ( null === $id ) {
			return self::error( 'internal', 'The site could not store the connection.' );
		}
		wp_set_current_user( $user->ID );
		return self::result( array( 'device' => $id ) + self::info() );
	}

	/**
	 * The site, as NewsDesk shows it.
	 *
	 * @return array<string, mixed>
	 */
	private static function info() {
		return array(
			'home'      => self::site_url(),
			'name'      => wp_specialchars_decode( (string) get_bloginfo( 'name' ), ENT_QUOTES ),
			'timezone'  => (string) get_option( 'timezone_string' ),
			'gmtOffset' => (float) get_option( 'gmt_offset' ),
			'version'   => NEWSDESK_COMPANION_VERSION,
		);
	}

	/**
	 * The signed-in account, in the form of GET /wp/v2/users/me?context=edit but
	 * without its e-mail address. Sites often block or remove that address.
	 *
	 * @param WP_User $user Account.
	 * @return array<string, mixed>
	 */
	private static function me( $user ) {
		return array(
			'id'           => (int) $user->ID,
			'username'     => $user->user_login,
			'name'         => $user->display_name,
			'roles'        => array_values( (array) $user->roles ),
			'capabilities' => (object) $user->allcaps,
			'avatar_urls'  => (object) rest_get_avatar_urls( $user ),
		);
	}

	/**
	 * For NewsDesk's connection test: tells what arrived, and keeps nothing.
	 *
	 * @param array<string, mixed> $in Envelope.
	 * @return array<string, mixed>
	 */
	private static function echo_back( $in ) {
		if ( isset( $in['file'] ) ) {
			$file = self::upload( $in );
			return isset( $file['tmp_name'] ) ? self::result( array( 'sha256' => $in['file']['sha256'] ) ) : $file;
		}
		return self::result( array( 'sha256' => hash( 'sha256', self::text( $in, 'body' ) ) ) );
	}

	/**
	 * Whether the route and method are on the list.
	 *
	 * @param string $method HTTP method.
	 * @param string $route  REST route.
	 * @return bool
	 */
	public static function route_allowed( $method, $route ) {
		foreach ( self::ROUTES as $pattern => $methods ) {
			if ( in_array( $method, explode( ' ', $methods ), true ) && preg_match( '#^' . $pattern . '$#D', $route ) ) {
				return true;
			}
		}
		return false;
	}

	/**
	 * Runs a WordPress REST request as the current account.
	 *
	 * @param array<string, mixed> $in Envelope.
	 * @return array<string, mixed>
	 */
	private static function run( $in ) {
		$method = self::text( $in, 'method' );
		$route  = self::text( $in, 'route' );
		if ( ! self::route_allowed( $method, $route ) ) {
			return self::error( 'route', 'The plugin does not offer this action. A newer version may.' );
		}
		$file = null;
		if ( isset( $in['file'] ) ) {
			$file = '/wp/v2/media' === $route && 'POST' === $method ? self::upload( $in ) : self::error( 'invalid', 'A file does not belong here.' );
			if ( ! isset( $file['tmp_name'] ) ) {
				return $file;
			}
		}

		// Plugins behave differently while a REST request saves a post.
		if ( ! defined( 'REST_REQUEST' ) ) {
			define( 'REST_REQUEST', true );
		}
		$request = new WP_REST_Request( $method, $route );
		$query   = array();
		parse_str( self::text( $in, 'query' ), $query );
		if ( 'DELETE' === $method ) {
			unset( $query['force'] ); // To the trash, never for good.
		}
		$request->set_query_params( $query );
		if ( 'POST' === $method && '' !== self::text( $in, 'body' ) ) {
			$request->set_header( 'Content-Type', 'application/json' );
			$request->set_body( $in['body'] );
		}
		if ( null !== $file ) {
			$request->set_file_params( array( 'file' => $file ) );
		}

		$response = rest_ensure_response( rest_do_request( $request ) );
		// Normally done by the REST server while it sends the answer.
		$response = rest_filter_response_fields( $response, rest_get_server(), $request );
		$headers  = array();
		foreach ( $response->get_headers() as $name => $value ) {
			if ( in_array( strtolower( $name ), array( 'x-wp-total', 'x-wp-totalpages', 'retry-after' ), true ) ) {
				$headers[ $name ] = (string) $value;
			}
		}
		return array(
			'status'  => (int) $response->get_status(),
			'headers' => (object) $headers,
			'body'    => rest_get_server()->response_to_data( $response, false ),
		);
	}

	/**
	 * The uploaded file in the form of $_FILES, checked against the signed
	 * description, or an answer that explains what is wrong.
	 *
	 * @param array<string, mixed> $in Envelope.
	 * @return array<string, mixed>
	 */
	private static function upload( $in ) {
		$want = $in['file'];
		// phpcs:ignore WordPress.Security -- checked below against the signed hash.
		$file = isset( $_FILES['file'] ) ? $_FILES['file'] : null;
		if ( is_array( $file ) && isset( $file['error'] ) && in_array( $file['error'], array( UPLOAD_ERR_INI_SIZE, UPLOAD_ERR_FORM_SIZE ), true ) ) {
			return self::too_large_answer();
		}
		if ( ! is_array( $want ) || ! is_array( $file ) || ! isset( $file['tmp_name'] ) || ! is_string( $file['tmp_name'] ) || UPLOAD_ERR_OK !== $file['error'] || ! is_uploaded_file( $file['tmp_name'] ) ) {
			return self::error( 'invalid', 'The file did not arrive.' );
		}
		if ( ! hash_equals( (string) hash_file( 'sha256', $file['tmp_name'] ), self::text( $want, 'sha256' ) ) ) {
			return self::error( 'bad_signature', 'The file was changed on the way.' );
		}
		return array(
			'name'     => self::text( $want, 'name' ),
			'type'     => self::text( $want, 'type' ),
			'tmp_name' => $file['tmp_name'],
			'error'    => UPLOAD_ERR_OK,
			'size'     => (int) filesize( $file['tmp_name'] ),
		);
	}

	/**
	 * Whether PHP dropped the body because it is over post_max_size.
	 *
	 * @return bool
	 */
	private static function too_large() {
		$limit = wp_convert_hr_to_bytes( (string) ini_get( 'post_max_size' ) );
		return $limit > 0 && isset( $_SERVER['CONTENT_LENGTH'] ) && (int) $_SERVER['CONTENT_LENGTH'] > $limit;
	}

	/**
	 * The answer to a file or story over the server's limits.
	 *
	 * @return array<string, mixed>
	 */
	private static function too_large_answer() {
		return self::result(
			array(
				'code'    => 'newsdesk_too_large',
				/* translators: %s: size such as 8 MB. */
				'message' => sprintf( __( 'This is larger than the site accepts (%s). The site admin can raise the upload limit.', 'newsdesk-companion' ), size_format( wp_max_upload_size() ) ),
				'data'    => array( 'status' => 413 ),
			),
			413
		);
	}
}
