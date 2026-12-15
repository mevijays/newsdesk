package syncer

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"newsdesk/internal/core"
)

func (f *fakeWP) callsSince(n int) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls[n:])
}

// A news site can have tens of thousands of tags. The engine keeps the most
// used ones and looks up others by ID, instead of reading every tag whenever a
// colleague adds a new one.
func TestManyTagsAreNotAllDownloaded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		w.site.mu.Lock()
		for i := range 3000 {
			w.site.tags[int64(5000+i)] = fmt.Sprintf("tag %d", i)
		}
		w.site.mu.Unlock()
		p := w.published("Bridge", para("opened today"))
		local, err := w.db.ListTerms(t.Context(), w.prof.ID, "post_tag")
		if err != nil || len(local) != topTags {
			t.Fatalf("%d tags kept here (%v), want the %d most used", len(local), err, topTags)
		}

		// The app keeps running: it has read the most used tags once.
		w.start()
		w.settle()
		w.site.mu.Lock()
		w.site.tags[9000] = "बाढ़ राहत" // a colleague adds a new tag on the site
		w.site.mu.Unlock()
		w.site.edit(p.WPID, func(r *core.RemotePost) { r.Tags = []int64{9000, 5001} })
		before := w.site.callCount()
		w.engine().SyncNow(w.prof.ID)
		w.settle()
		w.stop()
		calls := w.site.callsSince(before)
		if slices.Contains(calls, "TopTags") {
			t.Errorf("tags read again because of one new tag: %v", calls)
		}
		if countOf(calls, "TagsByID") != 1 {
			t.Errorf("unknown tags looked up %d times, want 1: %v", countOf(calls, "TagsByID"), calls)
		}
		if got := w.get(p.ID).Tags; !slices.Contains(got, "बाढ़ राहत") || !slices.Contains(got, "tag 1") {
			t.Errorf("tags here %v", got)
		}
	})
}

func countOf(calls []string, name string) (n int) {
	for _, c := range calls {
		if c == name {
			n++
		}
	}
	return n
}
