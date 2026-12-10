package core

import (
	"reflect"
	"testing"
)

func TestMediaRefs(t *testing.T) {
	block := func(id, url, class string) string {
		return `<!-- wp:image {"id":` + id + `,"sizeSlug":"full"} -->` + "\n" +
			`<figure class="wp-block-image size-full"><img src="` + url + `" alt="चित्र" class="` + class + `"/></figure>` + "\n<!-- /wp:image -->"
	}
	a := block(`"nd:aaa2"`, "newsdesk-media://aaa2", "wp-image-nd:aaa2")
	b := block(`"nd:bbb3"`, "newsdesk-media://bbb3", "wp-image-nd:bbb3")
	content := a + "\n\n<p>nd: and \"nd\" stay</p>\n\n" + b + "\n" + a
	if got := MediaRefs(content); !reflect.DeepEqual(got, []string{"aaa2", "bbb3"}) {
		t.Fatalf("refs = %v", got)
	}
	done := block("7", "https://x.test/a.jpg?b=1&amp;c=2", "wp-image-7")
	got := ResolveMediaRefs(content, map[string]RemoteMedia{"aaa2": {ID: 7, SourceURL: "https://x.test/a.jpg?b=1&c=2"}})
	if want := done + "\n\n<p>nd: and \"nd\" stay</p>\n\n" + b + "\n" + done; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if left := MediaRefs(got); !reflect.DeepEqual(left, []string{"bbb3"}) {
		t.Errorf("left = %v", left)
	}
}
