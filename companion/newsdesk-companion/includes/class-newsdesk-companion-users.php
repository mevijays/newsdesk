<?php
/**
 * Signed-in accounts, for NewsDesk's site health view.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Lists accounts with valid login sessions and records when each was last seen.
 *
 * Only names, roles, avatars and times leave the site: never e-mail addresses,
 * IP addresses or browser details, which WordPress keeps with each session.
 */
class NewsDesk_Companion_Users {

	const LAST_SEEN_META = 'newsdesk_last_seen';
	const SEEN_INTERVAL  = 300; // Seconds between writes of the last-seen time.
	const MAX_USERS      = 500;

	/**
	 * Records the time of a signed-in request, at most once every five minutes per
	 * account. It runs at shutdown, when WordPress has settled who is signed in.
	 */
	public static function record_last_seen() {
		$user_id = get_current_user_id();
		if ( $user_id <= 0 ) {
			return;
		}
		$now  = time();
		$seen = (int) get_user_meta( $user_id, self::LAST_SEEN_META, true );
		if ( $now - $seen < self::SEEN_INTERVAL ) {
			return;
		}
		update_user_meta( $user_id, self::LAST_SEEN_META, $now );
	}

	/**
	 * Accounts with at least one valid session, most recently active first.
	 *
	 * @return array<int, array<string, mixed>>
	 */
	public static function signed_in() {
		$users = get_users(
			array(
				// phpcs:ignore WordPress.DB.SlowDBQuery.slow_db_query_meta_key -- only accounts that ever signed in have this key.
				'meta_key'    => 'session_tokens',
				'number'      => self::MAX_USERS,
				'count_total' => false,
			)
		);
		$out = array();
		foreach ( $users as $user ) {
			$sessions = WP_Session_Tokens::get_instance( $user->ID )->get_all();
			if ( empty( $sessions ) ) {
				continue;
			}
			$login = 0;
			foreach ( $sessions as $session ) {
				if ( isset( $session['login'] ) ) {
					$login = max( $login, (int) $session['login'] );
				}
			}
			$seen  = (int) get_user_meta( $user->ID, self::LAST_SEEN_META, true );
			$out[] = array(
				'id'          => (int) $user->ID,
				'displayName' => wp_strip_all_tags( $user->display_name ),
				'roles'       => array_values( (array) $user->roles ),
				'avatarUrl'   => (string) get_avatar_url( $user->ID, array( 'size' => 96 ) ),
				'lastSeen'    => $seen > 0 ? self::minute( $seen ) : null,
				'loginAt'     => $login > 0 ? NewsDesk_Companion_REST::date( $login ) : null,
				'sessions'    => count( $sessions ),
			);
		}
		usort(
			$out,
			static function ( $a, $b ) {
				return strcmp( (string) max( $b['lastSeen'], $b['loginAt'] ), (string) max( $a['lastSeen'], $a['loginAt'] ) );
			}
		);
		return $out;
	}

	/**
	 * A time rounded down to the minute.
	 *
	 * @param int $time Unix time.
	 * @return string
	 */
	private static function minute( $time ) {
		return NewsDesk_Companion_REST::date( $time - ( $time % 60 ) );
	}
}
