<?php
/**
 * The REST routes under newsdesk/v1.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Registers the routes NewsDesk uses. Every route checks the account's
 * capabilities; WordPress itself checks the application password.
 */
class NewsDesk_Companion_REST {

	const NS = 'newsdesk/v1';

	/**
	 * A Unix time in the format the app reads (RFC 3339, UTC).
	 *
	 * @param int $time Unix time.
	 * @return string
	 */
	public static function date( $time ) {
		return gmdate( 'Y-m-d\TH:i:s\Z', (int) $time );
	}

	/**
	 * Registers the routes.
	 */
	public static function register_routes() {
		$post_id = array(
			'id' => array(
				'type'     => 'integer',
				'minimum'  => 1,
				'required' => true,
			),
		);

		register_rest_route(
			self::NS,
			'/site',
			array(
				'methods'             => WP_REST_Server::READABLE,
				'callback'            => array( __CLASS__, 'get_site' ),
				'permission_callback' => array( __CLASS__, 'can_write' ),
			)
		);
		register_rest_route(
			self::NS,
			'/users',
			array(
				'methods'             => WP_REST_Server::READABLE,
				'callback'            => array( __CLASS__, 'get_users' ),
				'permission_callback' => array( __CLASS__, 'can_list_users' ),
			)
		);
		register_rest_route(
			self::NS,
			'/posts/(?P<id>\d+)/lock',
			array(
				array(
					'methods'             => WP_REST_Server::READABLE,
					'callback'            => array( __CLASS__, 'get_lock' ),
					'permission_callback' => array( __CLASS__, 'can_edit_post' ),
					'args'                => $post_id,
				),
				array(
					'methods'             => WP_REST_Server::CREATABLE,
					'callback'            => array( __CLASS__, 'take_lock' ),
					'permission_callback' => array( __CLASS__, 'can_edit_post' ),
					'args'                => $post_id,
				),
			)
		);
		register_rest_route(
			self::NS,
			'/notes',
			array(
				'methods'             => WP_REST_Server::READABLE,
				'callback'            => array( __CLASS__, 'get_notes' ),
				'permission_callback' => array( __CLASS__, 'can_write' ),
				'args'                => array(
					'since'    => array(
						'type'   => 'string',
						'format' => 'date-time',
					),
					// With a cursor the answer is one page: { notes, next }.
					'cursor'   => array(
						'type'    => 'string',
						'pattern' => '^(start|[0-9]{1,12}-[0-9]{1,20})$',
					),
					'per_page' => array(
						'type'    => 'integer',
						'minimum' => 1,
						'maximum' => NewsDesk_Companion_Notes::PER_PAGE,
						'default' => NewsDesk_Companion_Notes::PER_PAGE,
					),
				),
			)
		);
		register_rest_route(
			self::NS,
			'/posts/(?P<id>\d+)/notes',
			array(
				'methods'             => WP_REST_Server::CREATABLE,
				'callback'            => array( __CLASS__, 'add_note' ),
				'permission_callback' => array( __CLASS__, 'can_add_note' ),
				'args'                => array_merge(
					$post_id,
					array(
						'kind' => array(
							'type'     => 'string',
							'enum'     => NewsDesk_Companion_Notes::kinds(),
							'default'  => 'note',
							'required' => false,
						),
						'body' => array(
							'type'     => 'string',
							'required' => true,
						),
					)
				),
			)
		);
	}

	/**
	 * The error for a refused request: 401 without sign-in, else 403.
	 *
	 * @param string $message Explanation.
	 * @return WP_Error
	 */
	private static function forbidden( $message ) {
		return new WP_Error( 'rest_forbidden', $message, array( 'status' => rest_authorization_required_code() ) );
	}

	/**
	 * Accounts that may write posts.
	 *
	 * @return true|WP_Error
	 */
	public static function can_write() {
		if ( current_user_can( 'edit_posts' ) ) {
			return true;
		}
		return self::forbidden( __( 'Sorry, only accounts that may write posts can use NewsDesk.', 'newsdesk-companion' ) );
	}

	/**
	 * Accounts that may see the list of users.
	 *
	 * @return true|WP_Error
	 */
	public static function can_list_users() {
		if ( current_user_can( 'list_users' ) ) {
			return true;
		}
		return self::forbidden( __( 'Sorry, you are not allowed to see who is signed in.', 'newsdesk-companion' ) );
	}

	/**
	 * Accounts that may edit the post in the route.
	 *
	 * @param WP_REST_Request $request Request.
	 * @return true|WP_Error
	 */
	public static function can_edit_post( $request ) {
		$post = get_post( (int) $request['id'] );
		if ( ! $post || 'post' !== $post->post_type ) {
			return new WP_Error( 'rest_post_invalid_id', __( 'Invalid post ID.', 'newsdesk-companion' ), array( 'status' => 404 ) );
		}
		if ( current_user_can( 'edit_post', $post->ID ) ) {
			return true;
		}
		return self::forbidden( __( 'Sorry, you are not allowed to edit this post.', 'newsdesk-companion' ) );
	}

	/**
	 * Accounts that may edit the post and give this kind of note.
	 *
	 * @param WP_REST_Request $request Request.
	 * @return true|WP_Error
	 */
	public static function can_add_note( $request ) {
		$allowed = self::can_edit_post( $request );
		if ( true !== $allowed ) {
			return $allowed;
		}
		$kind = isset( $request['kind'] ) ? (string) $request['kind'] : 'note';
		if ( NewsDesk_Companion_Notes::may_give( $kind ) ) {
			return true;
		}
		return self::forbidden( __( 'Sorry, only editors can return or approve a story.', 'newsdesk-companion' ) );
	}

	/**
	 * GET /site.
	 *
	 * @return WP_REST_Response
	 */
	public static function get_site() {
		return rest_ensure_response( NewsDesk_Companion_Site::describe() );
	}

	/**
	 * GET /users.
	 *
	 * @return WP_REST_Response
	 */
	public static function get_users() {
		return rest_ensure_response( NewsDesk_Companion_Users::signed_in() );
	}

	/**
	 * GET /posts/{id}/lock.
	 *
	 * @param WP_REST_Request $request Request.
	 * @return WP_REST_Response
	 */
	public static function get_lock( $request ) {
		return rest_ensure_response( NewsDesk_Companion_Lock::describe( (int) $request['id'] ) );
	}

	/**
	 * POST /posts/{id}/lock.
	 *
	 * @param WP_REST_Request $request Request.
	 * @return WP_REST_Response
	 */
	public static function take_lock( $request ) {
		return rest_ensure_response( NewsDesk_Companion_Lock::take( (int) $request['id'] ) );
	}

	/**
	 * GET /notes?since=&cursor=&per_page=. Without a cursor, as NewsDesk before
	 * 1.1 asks, the answer is a list of notes.
	 *
	 * @param WP_REST_Request $request Request.
	 * @return WP_REST_Response|WP_Error
	 */
	public static function get_notes( $request ) {
		$since = 0;
		if ( ! empty( $request['since'] ) ) {
			$since = rest_parse_date( (string) $request['since'] );
			if ( false === $since ) {
				return new WP_Error( 'rest_invalid_param', __( 'The time in "since" is not valid.', 'newsdesk-companion' ), array( 'status' => 400 ) );
			}
		}
		if ( ! empty( $request['cursor'] ) ) {
			return rest_ensure_response( NewsDesk_Companion_Notes::page( (int) $since, (string) $request['cursor'], (int) $request['per_page'] ) );
		}
		return rest_ensure_response( NewsDesk_Companion_Notes::since( (int) $since ) );
	}

	/**
	 * POST /posts/{id}/notes.
	 *
	 * @param WP_REST_Request $request Request.
	 * @return WP_REST_Response|WP_Error
	 */
	public static function add_note( $request ) {
		$body = NewsDesk_Companion_Notes::clean_body( (string) $request['body'] );
		if ( is_wp_error( $body ) ) {
			return $body;
		}
		$note = NewsDesk_Companion_Notes::add( (int) $request['id'], (string) $request['kind'], $body );
		if ( is_wp_error( $note ) ) {
			return $note;
		}
		$response = rest_ensure_response( $note );
		$response->set_status( 201 );
		return $response;
	}
}
