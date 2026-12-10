<?php
/**
 * Fills a throwaway test site with invented news in English, Hindi and Hinglish.
 * Run through seed-news.sh. Does nothing on a site that already has the data.
 * All people, places and events in the stories are made up.
 */
require '/var/www/html/wp-load.php';
require_once ABSPATH . 'wp-admin/includes/image.php';

if ( get_option( 'newsdesk_demo_news' ) ) {
	echo "already filled\n";
	exit;
}
mt_srand( 7 ); // the same data on every site
wp_defer_term_counting( true );
kses_remove_filters(); // plugin blocks and iframes must arrive as a plugin would store them

$authors = array();
foreach ( array( 'admin', 'editor', 'author', 'contributor', 'chief' ) as $login ) {
	$authors[ $login ] = get_user_by( 'login', $login )->ID;
}

$categories = array();
foreach ( array( 'Politics', 'Sport', 'Business', 'Entertainment', 'राजनीति', 'खेल', 'शिक्षा', 'मनोरंजन' ) as $name ) {
	$term                = term_exists( $name, 'category' ) ?: wp_insert_term( $name, 'category' );
	$categories[ $name ] = (int) $term['term_id'];
}

function nd_image( $n, $name, $alt, $caption ) {
	$w  = 1600;
	$h  = 900;
	$im = imagecreatetruecolor( $w, $h );
	for ( $y = 0; $y < $h; $y++ ) {
		$c = imagecolorallocate( $im, (int) ( 30 + ( $n * 37 ) % 150 + $y / 12 ), (int) ( 60 + ( $n * 53 ) % 110 ), (int) ( 90 + ( $n * 71 ) % 100 ) );
		imageline( $im, 0, $y, $w, $y, $c );
	}
	for ( $i = 0; $i < 12; $i++ ) {
		$c = imagecolorallocatealpha( $im, 255, 255, 255, 90 + $i * 3 );
		imagefilledellipse( $im, mt_rand( 0, $w ), mt_rand( 0, $h ), mt_rand( 80, 500 ), mt_rand( 80, 500 ), $c );
	}
	ob_start();
	imagejpeg( $im, null, 82 );
	$upload = wp_upload_bits( $name, null, ob_get_clean() );
	if ( $upload['error'] ) {
		throw new RuntimeException( $upload['error'] );
	}
	$id = wp_insert_attachment(
		array(
			'post_mime_type' => 'image/jpeg',
			'post_title'     => $alt,
			'post_excerpt'   => $caption,
			'post_status'    => 'inherit',
		),
		$upload['file']
	);
	wp_update_attachment_metadata( $id, wp_generate_attachment_metadata( $id, $upload['file'] ) );
	update_post_meta( $id, '_wp_attachment_image_alt', $alt );
	return $id;
}

$images = array();
for ( $i = 1; $i <= 10; $i++ ) {
	$images[] = 0 === $i % 3
		? nd_image( $i, "समाचार-चित्र-$i.jpg", "समाचार चित्र $i", 'फोटो: संवाददाता' )
		: nd_image( $i, "news-photo-$i.jpg", "News photo $i", 'Photo: Staff reporter' );
}

function nd_p( $text ) {
	return "<!-- wp:paragraph -->\n<p>$text</p>\n<!-- /wp:paragraph -->\n\n";
}
function nd_h( $text ) {
	return "<!-- wp:heading -->\n<h2 class=\"wp-block-heading\">$text</h2>\n<!-- /wp:heading -->\n\n";
}
function nd_img( $id ) {
	$url = wp_get_attachment_image_url( $id, 'large' );
	$alt = esc_attr( get_post_meta( $id, '_wp_attachment_image_alt', true ) );
	$cap = wp_get_attachment_caption( $id );
	return "<!-- wp:image {\"id\":$id,\"sizeSlug\":\"large\",\"linkDestination\":\"none\"} -->\n<figure class=\"wp-block-image size-large\"><img src=\"$url\" alt=\"$alt\" class=\"wp-image-$id\"/><figcaption class=\"wp-element-caption\">$cap</figcaption></figure>\n<!-- /wp:image -->\n\n";
}

$sets = array(
	'en' => array(
		'cats'   => array( 'Politics', 'Sport', 'Business', 'Entertainment' ),
		'tags'   => array( 'Rampur', 'Council', 'Monsoon', 'Budget', 'Cricket' ),
		'titles' => array(
			'Rampur council clears plan for 40 new bus stops',
			'Heavy rain shuts two bridges, schools to open late',
			'Local side wins district final by three wickets',
			'Traders ask for longer market hours before festival',
			'“We were not told”: residents question water cuts',
			'Film festival returns to Surya Hall after four years',
		),
		'paras'  => array(
			'The decision came after a four-hour meeting on <strong>Tuesday evening</strong>, with two members voting against it.',
			'“People have waited long enough,” said council member Anil Rao. “Work should start within <em>six weeks</em>.”',
			'Officials said the first phase would cost ₹2.4 crore. <a href="https://example.com/report">The full report</a> is public.',
			'Residents had mixed views. Some welcomed the move, while others asked why earlier promises were not kept.',
		),
		'head'   => 'What happens next',
	),
	'hi' => array(
		'cats'   => array( 'राजनीति', 'खेल', 'शिक्षा', 'मनोरंजन' ),
		'tags'   => array( 'रामपुर', 'नगर परिषद', 'मानसून', 'बजट', 'क्रिकेट' ),
		'titles' => array(
			'नगर परिषद ने 40 नए बस स्टॉप की योजना को मंज़ूरी दी',
			'भारी बारिश से दो पुल बंद, स्कूल देर से खुलेंगे',
			'ज़िला फाइनल में स्थानीय टीम की तीन विकेट से जीत',
			'त्योहार से पहले व्यापारियों ने बाज़ार का समय बढ़ाने की मांग की',
			'‘हमें बताया नहीं गया’: पानी की कटौती पर निवासियों के सवाल',
			'चार साल बाद सूर्या हॉल में लौटा फिल्म महोत्सव, पहले ही दिन दर्शकों की लंबी कतारें, आयोजकों ने कहा कि इस बार टिकट केवल ऑनलाइन मिलेंगे और विद्यार्थियों को विशेष छूट दी जाएगी',
		),
		'paras'  => array(
			'यह फैसला <strong>मंगलवार शाम</strong> चार घंटे चली बैठक के बाद लिया गया। दो सदस्यों ने इसका विरोध किया।',
			'परिषद सदस्य अनिल राव ने कहा, “लोगों ने बहुत इंतज़ार किया है। काम <em>छह हफ्ते</em> में शुरू होना चाहिए।”',
			'अधिकारियों के अनुसार पहले चरण पर ₹2.4 करोड़ खर्च होंगे। <a href="https://example.com/report">पूरी रिपोर्ट</a> सार्वजनिक है।',
			'निवासियों की राय बंटी हुई है। कुछ ने कदम का स्वागत किया, तो कुछ ने पुराने वादों पर सवाल उठाए।',
		),
		'head'   => 'आगे क्या होगा',
	),
	'hx' => array(
		'cats'   => array( 'Entertainment', 'Sport', 'मनोरंजन' ),
		'tags'   => array( 'Viral', 'Cricket', 'Rampur', 'त्योहार' ),
		'titles' => array(
			'Rampur ki team ne last over mein jeeta match, fans khush',
			'Baarish ke baad traffic jam, log ghanton phanse rahe',
			'Festival sale shuru, market mein bheed badhi',
			'Naya bus route kab shuru hoga? जानिए पूरी details',
			'Film festival ke tickets ab sirf online milenge',
		),
		'paras'  => array(
			'Match ka result <strong>last ball</strong> par aaya, aur stadium mein sab log khade ho gaye.',
			'Captain ne kaha, “Humne plan simple rakha tha, bas <em>pressure</em> handle karna tha.”',
			'Officials ke mutabik kaam agle mahine start hoga. <a href="https://example.com/report">पूरी रिपोर्ट</a> yahan padhein.',
			'Logon ka reaction mixed hai. Kuch log khush hain, lekin kuch ne purane promises yaad dilaye.',
		),
		'head'   => 'Ab aage kya hoga',
	),
);

// Content an editor must give back unchanged.
$special = array(
	'classic'  => "Written in the classic editor, with no block markers.\n\nSecond paragraph with <b>old bold</b> and a line<br />break.\n\n[gallery ids=\"{$images[0]},{$images[1]}\"]\n\n<!--more-->\n\nThe rest of the story.",
	'plugin'   => nd_p( 'A paragraph before a plugin block.' ) . "<!-- wp:acme/live-score {\"matchId\":\"42\",\"teams\":[\"Rampur\",\"Sitapur\"],\"opts\":{\"live\":true}} -->\n<div class=\"acme-live-score\" data-match=\"42\"><span>Rampur 182/7</span></div>\n<!-- /wp:acme/live-score -->\n\n<!-- wp:acme/ad-slot {\"slot\":\"mid-article\"} /-->\n\n" . nd_p( 'A paragraph after it.' ),
	'columns'  => "<!-- wp:columns -->\n<div class=\"wp-block-columns\"><!-- wp:column {\"width\":\"66.66%\"} -->\n<div class=\"wp-block-column\" style=\"flex-basis:66.66%\"><!-- wp:paragraph {\"dropCap\":true} -->\n<p class=\"has-drop-cap\">Left column.</p>\n<!-- /wp:paragraph --></div>\n<!-- /wp:column -->\n\n<!-- wp:column {\"width\":\"33.33%\"} -->\n<div class=\"wp-block-column\" style=\"flex-basis:33.33%\"><!-- wp:list -->\n<ul class=\"wp-block-list\"><!-- wp:list-item -->\n<li>One</li>\n<!-- /wp:list-item -->\n\n<!-- wp:list-item -->\n<li>Two</li>\n<!-- /wp:list-item --></ul>\n<!-- /wp:list --></div>\n<!-- /wp:column --></div>\n<!-- /wp:columns -->",
	'table'    => nd_p( 'मतदान के आंकड़े नीचे दिए गए हैं।' ) . "<!-- wp:table -->\n<figure class=\"wp-block-table\"><table class=\"has-fixed-layout\"><thead><tr><th>वार्ड</th><th>मतदान</th></tr></thead><tbody><tr><td>1</td><td>62.4%</td></tr><tr><td>2</td><td>58.1%</td></tr></tbody></table><figcaption class=\"wp-element-caption\">स्रोत: काल्पनिक</figcaption></figure>\n<!-- /wp:table -->",
	'embed'    => "<!-- wp:embed {\"url\":\"https://www.youtube.com/watch?v=aqz-KE-bpKQ\",\"type\":\"video\",\"providerNameSlug\":\"youtube\",\"responsive\":true} -->\n<figure class=\"wp-block-embed is-type-video is-provider-youtube wp-block-embed-youtube\"><div class=\"wp-block-embed__wrapper\">\nhttps://www.youtube.com/watch?v=aqz-KE-bpKQ\n</div></figure>\n<!-- /wp:embed -->\n\n<!-- wp:html -->\n<iframe src=\"https://example.com/widget\" width=\"300\"></iframe>\n<!-- /wp:html -->",
	'pullquote' => "<!-- wp:pullquote -->\n<figure class=\"wp-block-pullquote\"><blockquote><p>“अब और इंतज़ार नहीं।”</p><cite>एक निवासी</cite></blockquote></figure>\n<!-- /wp:pullquote -->\n\n<!-- wp:separator -->\n<hr class=\"wp-block-separator has-alpha-channel-opacity\"/>\n<!-- /wp:separator -->\n\n<!-- wp:paragraph {\"align\":\"center\",\"style\":{\"color\":{\"text\":\"#aa0000\"}}} -->\n<p class=\"has-text-align-center has-text-color\" style=\"color:#aa0000\">Entities &amp; symbols: &lt;tag&gt;, 5 &gt; 3, non-breaking&nbsp;space, emoji 🏏</p>\n<!-- /wp:paragraph -->",
);

$now   = time();
$count = 0;
$add   = function ( $title, $content, $set, $i, $status = null ) use ( &$count, $authors, $categories, $images, $now ) {
	$logins = array_keys( $authors );
	$login  = $logins[ $i % count( $logins ) ];
	$status = $status ?: ( 'contributor' === $login ? 'pending' : array( 'publish', 'publish', 'publish', 'publish', 'draft', 'publish', 'pending', 'publish', 'future' )[ $i % 9 ] );
	$when   = 'future' === $status ? $now + ( $i % 20 + 1 ) * DAY_IN_SECONDS : $now - $i * 11 * HOUR_IN_SECONDS - mt_rand( 0, 30000 );
	$id     = wp_insert_post(
		wp_slash(
			array(
				'post_title'    => $title,
				'post_content'  => $content,
				'post_excerpt'  => 0 === $i % 3 ? wp_trim_words( wp_strip_all_tags( $content ), 18 ) : '',
				'post_status'   => $status,
				'post_author'   => $authors[ $login ],
				'post_date_gmt' => gmdate( 'Y-m-d H:i:s', $when ),
				'post_date'     => get_date_from_gmt( gmdate( 'Y-m-d H:i:s', $when ) ),
				'post_category' => array( $categories[ $set['cats'][ $i % count( $set['cats'] ) ] ] ),
				'tags_input'    => array( $set['tags'][ $i % count( $set['tags'] ) ], $set['tags'][ ( $i + 2 ) % count( $set['tags'] ) ] ),
			)
		),
		true
	);
	if ( is_wp_error( $id ) ) {
		throw new RuntimeException( $id->get_error_message() );
	}
	if ( 0 !== $i % 4 ) {
		set_post_thumbnail( $id, $images[ $i % count( $images ) ] );
	}
	++$count;
};

$keys = array( 'en', 'hi', 'hi', 'hx' );
for ( $i = 0; $i < 150; $i++ ) {
	$set   = $sets[ $keys[ $i % 4 ] ];
	$title = $set['titles'][ intdiv( $i, 4 ) % count( $set['titles'] ) ];
	if ( $i >= 24 ) {
		$title .= ' (' . ( $i + 1 ) . ')';
	}
	$p    = $set['paras'];
	$body = nd_p( $p[0] ) . ( $i % 2 ? nd_img( $images[ $i % 10 ] ) : '' ) . nd_p( $p[1] ) . nd_h( $set['head'] ) . nd_p( $p[2] ) . nd_p( $p[3] );
	$add( $title, trim( $body ), $set, $i );
}
$i = 0;
foreach ( $special as $name => $content ) {
	$add( "Round trip: $name", $content, $sets['en'], $i, 'publish' );
	++$i;
}

wp_defer_term_counting( false );
update_option( 'newsdesk_demo_news', gmdate( 'c' ), false );
echo "added $count stories and " . count( $images ) . " images\n";
