<?php
/**
 * WordPress's "someone is editing this post" mark, shared with NewsDesk.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Reads and sets the post lock WordPress's editor uses, so that the editor shows
 * a NewsDesk writer as editing, and NewsDesk shows someone in the editor.
 */
class NewsDesk_Companion_Lock {

	/**
	 * Loads the editor functions that manage locks.
	 */
	private static function load() {
		if ( ! function_exists( 'wp_check_post_lock' ) ) {
			require_once ABSPATH . 'wp-admin/includes/post.php';
		}
	}

	/**
	 * The lock of a post as seen by the current account.
	 *
	 * @param int $post_id Post ID.
	 * @return array<string, mixed>
	 */
	public static function describe( $post_id ) {
		self::load();
		$holder = wp_check_post_lock( $post_id ); // Another account, within WordPress's lock window.
		if ( ! $holder ) {
			return array(
				'known'  => true,
				'held'   => false,
				'userId' => 0,
				'name'   => '',
				'since'  => null,
			);
		}
		$user  = get_userdata( $holder );
		$since = 0;
		$lock  = explode( ':', (string) get_post_meta( $post_id, '_edit_lock', true ) );
		if ( isset( $lock[0] ) ) {
			$since = (int) $lock[0];
		}
		return array(
			'known'  => true,
			'held'   => true,
			'userId' => (int) $holder,
			'name'   => $user ? wp_strip_all_tags( $user->display_name ) : '',
			'since'  => $since > 0 ? NewsDesk_Companion_REST::date( $since ) : null,
		);
	}

	/**
	 * Marks the post as being edited by the current account, unless someone else
	 * holds it: NewsDesk does not take over, it tells its writer instead.
	 *
	 * @param int $post_id Post ID.
	 * @return array<string, mixed>
	 */
	public static function take( $post_id ) {
		$lock = self::describe( $post_id );
		if ( ! $lock['held'] ) {
			wp_set_post_lock( $post_id );
		}
		return $lock;
	}
}
