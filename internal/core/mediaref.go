package core

import (
	"regexp"
	"strconv"
	"strings"
)

// An image that is not on the site yet is written into Post.Content with a
// placeholder address, ID and class, in an otherwise normal image block:
//
//	<!-- wp:image {"id":"nd:MEDIAID","sizeSlug":"full","linkDestination":"none"} -->
//	<figure class="wp-block-image size-full"><img src="newsdesk-media://MEDIAID" alt="" class="wp-image-nd:MEDIAID"/></figure>
//	<!-- /wp:image -->
//
// MEDIAID is Media.ID. The sync engine uploads the image and replaces all three.
// The editor (web/src/editor) writes and reads the same form.
const (
	MediaURLPrefix = "newsdesk-media://"
	MediaIDPrefix  = "nd:"
)

var mediaRefRE = regexp.MustCompile(`newsdesk-media://([a-z0-9]+)|"nd:([a-z0-9]+)"|wp-image-nd:([a-z0-9]+)`)

// MediaRefs returns the IDs of the local images in content, each once, in order.
func MediaRefs(content string) []string {
	var ids []string
	seen := map[string]bool{}
	for _, m := range mediaRefRE.FindAllStringSubmatch(content, -1) {
		if id := m[1] + m[2] + m[3]; !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// ResolveMediaRefs replaces the placeholders of the images in uploaded, keyed by
// Media.ID. Others stay, so check MediaRefs on the result before sending it.
func ResolveMediaRefs(content string, uploaded map[string]RemoteMedia) string {
	return mediaRefRE.ReplaceAllStringFunc(content, func(s string) string {
		m := mediaRefRE.FindStringSubmatch(s)
		r, ok := uploaded[m[1]+m[2]+m[3]]
		switch {
		case !ok || r.ID == 0 || r.SourceURL == "":
			return s
		case m[1] != "":
			return attrEscaper.Replace(r.SourceURL)
		case m[2] != "":
			return strconv.FormatInt(r.ID, 10)
		}
		return "wp-image-" + strconv.FormatInt(r.ID, 10)
	})
}

var attrEscaper = strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;")
