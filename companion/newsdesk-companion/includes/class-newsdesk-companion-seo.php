<?php
/**
 * SEO title, description and focus keyword, through the post REST API.
 *
 * @package NewsDesk_Companion
 */

defined( 'ABSPATH' ) || exit;

/**
 * Adds the field newsdesk_seo to posts in the REST API. It reads and writes the
 * fields of Yoast SEO or Rank Math, whichever is active, and is empty with plugin
 * "none" when neither is.
 */
class NewsDesk_Companion_SEO {

	const FIELD     = 'newsdesk_seo';
	const MAX_TITLE = 300;
	const MAX_DESC  = 1000;
	const MAX_KEY   = 200;

	/**
	 * Post meta keys of each supported SEO plugin.
	 *
	 * @return array<string, array<string, string>>
	 */
	private static function keys() {
		return array(
			'yoast'    => array(
				'title'        => '_yoast_wpseo_title',
				'description'  => '_yoast_wpseo_metadesc',
				'focusKeyword' => '_yoast_wpseo_focuskw',
			),
			'rankmath' => array(
				'title'        => 'rank_math_title',
				'description'  => 'rank_math_description',
				'focusKeyword' => 'rank_math_focus_keyword',
			),
		);
	}

	/**
	 * The active SEO plugin: yoast, rankmath or none. Yoast wins when both are active.
	 *
	 * @return string
	 */
	public static function active_plugin() {
		if ( defined( 'WPSEO_VERSION' ) ) {
			return 'yoast';
		}
		if ( defined( 'RANK_MATH_VERSION' ) || class_exists( 'RankMath' ) ) {
			return 'rankmath';
		}
		return 'none';
	}

	/**
	 * Registers the REST field on posts.
	 */
	public static function register_field() {
		register_rest_field(
			'post',
			self::FIELD,
			array(
				'get_callback'    => array( __CLASS__, 'get_value' ),
				'update_callback' => array( __CLASS__, 'update_value' ),
				'schema'          => array(
					'description' => __( 'SEO title, description and focus keyword, kept by the active SEO plugin.', 'newsdesk-companion' ),
					'type'        => 'object',
					'context'     => array( 'edit' ),
					'properties'  => array(
						'plugin'       => array(
							'type'     => 'string',
							'enum'     => array( 'yoast', 'rankmath', 'none' ),
							'readonly' => true,
							'context'  => array( 'edit' ),
						),
						'title'        => array(
							'type'      => 'string',
							'maxLength' => self::MAX_TITLE,
							'context'   => array( 'edit' ),
						),
						'description'  => array(
							'type'      => 'string',
							'maxLength' => self::MAX_DESC,
							'context'   => array( 'edit' ),
						),
						'focusKeyword' => array(
							'type'      => 'string',
							'maxLength' => self::MAX_KEY,
							'context'   => array( 'edit' ),
						),
					),
				),
			)
		);
	}

	/**
	 * The field's value for a post in the REST answer.
	 *
	 * @param array<string, mixed> $post Post as prepared for the REST answer.
	 * @return array<string, string>|null
	 */
	public static function get_value( $post ) {
		$post_id = isset( $post['id'] ) ? (int) $post['id'] : 0;
		if ( $post_id <= 0 || ! current_user_can( 'edit_post', $post_id ) ) {
			return null;
		}
		$plugin = self::active_plugin();
		$out    = array(
			'plugin'       => $plugin,
			'title'        => '',
			'description'  => '',
			'focusKeyword' => '',
		);
		if ( 'none' === $plugin ) {
			return $out;
		}
		foreach ( self::keys()[ $plugin ] as $field => $key ) {
			$out[ $field ] = (string) get_post_meta( $post_id, $key, true );
		}
		return $out;
	}

	/**
	 * Saves the fields that were sent. Empty text removes the plugin's value, so
	 * that it falls back to its own default.
	 *
	 * @param mixed   $value Field value from the request.
	 * @param WP_Post $post  The post being saved.
	 * @return true|WP_Error
	 */
	public static function update_value( $value, $post ) {
		if ( ! current_user_can( 'edit_post', $post->ID ) ) {
			return new WP_Error( 'rest_cannot_edit', __( 'Sorry, you are not allowed to edit the SEO fields of this post.', 'newsdesk-companion' ), array( 'status' => rest_authorization_required_code() ) );
		}
		$plugin = self::active_plugin();
		if ( 'none' === $plugin || ! is_array( $value ) ) {
			return true;
		}
		foreach ( self::keys()[ $plugin ] as $field => $key ) {
			if ( ! array_key_exists( $field, $value ) ) {
				continue;
			}
			$text = trim( sanitize_text_field( (string) $value[ $field ] ) );
			if ( '' === $text ) {
				delete_post_meta( $post->ID, $key );
			} else {
				update_post_meta( $post->ID, $key, wp_slash( $text ) );
			}
		}
		return true;
	}
}
