<?php
/**
 * Review notes between writers and editors.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Stores review notes as protected post meta of the story. Protected meta (a key
 * starting with "_") is never shown on the public site, in the REST API's meta,
 * in the custom fields box or in the comment queue, and goes with the post when
 * it is deleted.
 */
class NewsDesk_Companion_Notes {

	const META      = '_newsdesk_note';    // One row per note.
	const LATEST    = '_newsdesk_note_at'; // Unix time of the newest note of the post, to find posts with new notes.
	const MAX_BODY  = 2000;                // Characters.
	const MAX_LIST  = 500;
	const SAME_NOTE = 600; // Seconds in which an identical note is taken for a repeat of a request whose answer was lost.

	/**
	 * The kinds a note can have.
	 *
	 * @return string[]
	 */
	public static function kinds() {
		return array( 'note', 'returned', 'approved' );
	}

	/**
	 * Whether the current account may give this kind of note on a post. Returning
	 * or approving a story is for accounts that may publish and edit others' posts.
	 *
	 * @param string $kind Note kind.
	 * @return bool
	 */
	public static function may_give( $kind ) {
		if ( 'note' === $kind ) {
			return true;
		}
		return current_user_can( 'publish_posts' ) && current_user_can( 'edit_others_posts' );
	}

	/**
	 * Cleans a note text: plain text, no markup, at most MAX_BODY characters.
	 *
	 * @param string $body Text as sent.
	 * @return string|WP_Error
	 */
	public static function clean_body( $body ) {
		$body = trim( sanitize_textarea_field( (string) $body ) );
		if ( '' === $body ) {
			return new WP_Error( 'newsdesk_note_empty', __( 'The note is empty.', 'newsdesk-companion' ), array( 'status' => 400 ) );
		}
		if ( mb_strlen( $body ) > self::MAX_BODY ) {
			return new WP_Error(
				'newsdesk_note_too_long',
				/* translators: %d: the largest number of characters a note may have. */
				sprintf( __( 'A note can have at most %d characters.', 'newsdesk-companion' ), self::MAX_BODY ),
				array( 'status' => 400 )
			);
		}
		return $body;
	}

	/**
	 * Adds a note by the current account. An identical note by the same account
	 * from the last ten minutes is returned instead of adding a second one.
	 *
	 * @param int    $post_id Post ID.
	 * @param string $kind    Note kind.
	 * @param string $body    Clean text.
	 * @return array<string, mixed>|WP_Error
	 */
	public static function add( $post_id, $kind, $body ) {
		$user_id = get_current_user_id();
		$now     = time();
		foreach ( self::of_post( $post_id ) as $note ) {
			if ( $note['author'] === $user_id && $note['kind'] === $kind && $note['body'] === $body && $now - $note['date'] < self::SAME_NOTE ) {
				return self::public_form( $post_id, $note );
			}
		}
		$user = wp_get_current_user();
		$note = array(
			'author' => $user_id,
			'name'   => $user->display_name,
			'kind'   => $kind,
			'body'   => $body,
			'date'   => $now,
		);
		$mid  = add_post_meta( $post_id, self::META, wp_slash( $note ) );
		if ( ! $mid ) {
			return new WP_Error( 'newsdesk_note_not_saved', __( 'The note could not be saved.', 'newsdesk-companion' ), array( 'status' => 500 ) );
		}
		$note['id'] = (int) $mid;
		update_metadata_by_mid( 'post', $mid, $note );
		update_post_meta( $post_id, self::LATEST, $now );
		return self::public_form( $post_id, $note );
	}

	/**
	 * Notes on posts the current account may edit, from since on, oldest first.
	 *
	 * @param int $since Unix time.
	 * @return array<int, array<string, mixed>>
	 */
	public static function since( $since ) {
		$args = array(
			'post_type'              => 'post',
			'post_status'            => 'any',
			'fields'                 => 'ids',
			'posts_per_page'         => self::MAX_LIST,
			'no_found_rows'          => true,
			'update_post_term_cache' => false,
			// phpcs:ignore WordPress.DB.SlowDBQuery.slow_db_query_meta_query -- one indexed key, only posts that have notes.
			'meta_query'             => array(
				array(
					'key'     => self::LATEST,
					'value'   => (int) $since,
					'compare' => '>=',
					'type'    => 'NUMERIC',
				),
			),
		);
		if ( ! current_user_can( 'edit_others_posts' ) ) {
			$args['author'] = get_current_user_id();
		}
		$notes = array();
		$me    = get_current_user_id();
		foreach ( get_posts( $args ) as $post_id ) {
			if ( ! self::may_read( $post_id, $me ) ) {
				continue;
			}
			foreach ( self::of_post( $post_id ) as $note ) {
				if ( $note['date'] >= $since ) {
					$notes[] = self::public_form( $post_id, $note );
				}
			}
		}
		usort(
			$notes,
			static function ( $a, $b ) {
				return array( $a['date'], $a['id'] ) <=> array( $b['date'], $b['id'] );
			}
		);
		if ( count( $notes ) > self::MAX_LIST ) {
			// Keep every note of the last second listed, so a caller that asks again
			// from that second misses none.
			$last  = $notes[ self::MAX_LIST - 1 ]['date'];
			$notes = array_values(
				array_filter(
					$notes,
					static function ( $n ) use ( $last ) {
						return $n['date'] <= $last;
					}
				)
			);
		}
		return $notes;
	}

	/**
	 * Whether a user may read a post's notes: when they may edit it, or when they
	 * wrote it. Writers keep seeing the editor's answer after their story is
	 * published, even though they may no longer edit it then.
	 *
	 * @param int $post_id Post ID.
	 * @param int $user_id User ID.
	 * @return bool
	 */
	private static function may_read( $post_id, $user_id ) {
		if ( current_user_can( 'edit_post', $post_id ) ) {
			return true;
		}
		$post = get_post( $post_id );
		return $post && $user_id > 0 && (int) $post->post_author === $user_id && current_user_can( 'edit_posts' );
	}

	/**
	 * The stored notes of a post, in a checked form.
	 *
	 * @param int $post_id Post ID.
	 * @return array<int, array<string, mixed>>
	 */
	private static function of_post( $post_id ) {
		$out = array();
		foreach ( get_post_meta( $post_id, self::META, false ) as $note ) {
			if ( ! is_array( $note ) || empty( $note['id'] ) ) {
				continue;
			}
			$out[] = array(
				'id'     => (int) $note['id'],
				'author' => isset( $note['author'] ) ? (int) $note['author'] : 0,
				'name'   => isset( $note['name'] ) ? (string) $note['name'] : '',
				'kind'   => isset( $note['kind'] ) ? (string) $note['kind'] : 'note',
				'body'   => isset( $note['body'] ) ? (string) $note['body'] : '',
				'date'   => isset( $note['date'] ) ? (int) $note['date'] : 0,
			);
		}
		return $out;
	}

	/**
	 * A note as the REST API returns it. The author's current name is used while
	 * the account exists.
	 *
	 * @param int                  $post_id Post ID.
	 * @param array<string, mixed> $note    Stored note.
	 * @return array<string, mixed>
	 */
	private static function public_form( $post_id, $note ) {
		$user = $note['author'] > 0 ? get_userdata( $note['author'] ) : false;
		return array(
			'id'       => (int) $note['id'],
			'postId'   => (int) $post_id,
			'authorId' => (int) $note['author'],
			'author'   => wp_strip_all_tags( $user ? $user->display_name : (string) $note['name'] ),
			'kind'     => (string) $note['kind'],
			'body'     => (string) $note['body'],
			'date'     => NewsDesk_Companion_REST::date( (int) $note['date'] ),
		);
	}
}
