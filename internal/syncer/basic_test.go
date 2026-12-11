package syncer

import (
	"strings"
	"testing"
	"testing/synctest"

	"newsdesk/internal/core"
)

func TestPublishNewStory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		img := w.image("rally.jpg")
		p := w.newPost("चुनाव & नतीजे", para("पहला")+"\n\n"+imageBlock(img), func(p *core.Post) {
			p.Tags, p.Categories, p.FeaturedMediaID = []string{"चुनाव", "Delhi"}, []int64{2}, img
		})
		w.submit(p.ID, core.StatusPublish, nil)
		w.run()
		w.checkSite()
		got := w.get(p.ID)
		live := w.site.live()
		if len(live) != 1 || got.WPID != live[0].ID || got.SyncState != core.SyncSynced || got.Status != core.StatusPublish || got.RemoteStatus != core.StatusPublish {
			t.Fatalf("local %+v\nsite %+v", got, live)
		}
		r := live[0]
		if r.Slug != "चुनाव-नतीजे" || len(r.Tags) != 2 || r.FeaturedMedia == 0 || got.Content != r.Content || !strings.Contains(r.Content, "https://site.test/up/") {
			t.Errorf("site copy %+v\nlocal %q", r, got.Content)
		}
		if got.Title != "चुनाव & नतीजे" || got.PublishedAt == nil || got.Base == nil || got.Theirs != nil || got.SyncIssue != nil {
			t.Errorf("local %+v", got)
		}
	})
}
