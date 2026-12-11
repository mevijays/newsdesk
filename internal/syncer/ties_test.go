package syncer

import (
	"fmt"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"newsdesk/internal/core"
)

// Bulk edits and imports give many posts one modified time, which WordPress
// orders differently on each call.
func TestPullFindsPostsThatShareAModifiedTime(t *testing.T) {
	for _, n := range []int{130, firstLive + 70} { // fits the first pull's limit, and does not
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				site := newFakeWP()
				when := site.now().Truncate(time.Second)
				for range n {
					site.nextID++
					id := site.nextID
					site.posts[id] = &fakePost{RemotePost: core.RemotePost{ID: id, Title: fmt.Sprint("Story ", id), Content: para("text"),
						Slug: fmt.Sprint("story-", id), Status: core.StatusPublish, AuthorID: site.users["editor"].id, Format: "standard",
						Date: when, Modified: when}}
				}
				w := newWorldOn(t, "editor", site, filepath.Join(t.TempDir(), "newsdesk.db"))
				w.start()
				time.Sleep(time.Minute)
				w.settle()
				w.stop()
				counts, err := w.db.CountPosts(t.Context(), w.prof.ID)
				if err != nil {
					t.Fatal(err)
				}
				if counts[core.StatusPublish] != n {
					t.Fatalf("%d of %d stories pulled", counts[core.StatusPublish], n)
				}
			})
		})
	}
}
