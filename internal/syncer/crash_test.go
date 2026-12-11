package syncer

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"newsdesk/internal/core"
)

// A crash scenario prepares a world, queues the work and checks the end result.
type scenario struct {
	name, role string
	setup      func(w *world) []string
	check      func(w *world, ids []string)
}

var scenarios = []scenario{
	{"new story with images, published", "editor", func(w *world) []string {
		a, b := w.image("a.jpg"), w.image("b.jpg")
		p := w.newPost("Rally in Delhi", para("Crowds")+"\n\n"+imageBlock(a)+"\n\n"+imageBlock(b), func(p *core.Post) {
			p.Tags, p.Categories, p.FeaturedMediaID = []string{"चुनाव", "Delhi"}, []int64{2}, a
		})
		q := w.newPost("Second story shares an image", para("Again")+"\n\n"+imageBlock(a))
		w.submit(p.ID, core.StatusPublish, nil)
		w.submit(q.ID, core.StatusPublish, nil)
		return []string{p.ID, q.ID}
	}, func(w *world, ids []string) {
		wantSite(w, ids, core.StatusPublish)
		if n := w.site.mediaCount(); n != 2 {
			w.t.Errorf("%d images on the site", n)
		}
	}},
	{"update of a published story", "editor", func(w *world) []string {
		p := w.newPost("Budget", para("old text"))
		w.submit(p.ID, core.StatusPublish, nil)
		w.run()
		w.edit(p.ID, func(p *core.Post) { p.Content = para("new text"); p.Title = "Budget 2027" })
		w.submit(p.ID, core.StatusPublish, nil)
		return []string{p.ID}
	}, func(w *world, ids []string) {
		wantSite(w, ids, core.StatusPublish)
		if r := w.site.post(w.get(ids[0]).WPID); r.Content != para("new text") || r.Title != "Budget 2027" || r.Slug != "budget" {
			w.t.Errorf("site has %+v", r)
		}
	}},
	{"schedule", "author", func(w *world) []string {
		p := w.newPost("Match & result", para("Tomorrow"), func(p *core.Post) { p.Slug = "match-result" })
		w.submit(p.ID, core.StatusFuture, new(time.Now().Add(48*time.Hour).Truncate(time.Second)))
		return []string{p.ID}
	}, func(w *world, ids []string) {
		wantSite(w, ids, core.StatusFuture)
		p := w.get(ids[0])
		if r := w.site.post(p.WPID); !r.Date.Equal(*p.ScheduledAt) || r.Slug != "match-result" || r.Title != "Match &amp; result" || p.Title != "Match & result" {
			w.t.Errorf("site %+v local %+v", r, p)
		}
	}},
	{"trash", "editor", func(w *world) []string {
		p := w.newPost("Old news", para("x"))
		w.submit(p.ID, core.StatusPublish, nil)
		w.run()
		if _, err := w.engine().Trash(w.t.Context(), p.ID); err != nil {
			w.t.Fatal(err)
		}
		return []string{p.ID}
	}, func(w *world, ids []string) {
		p := w.get(ids[0])
		edited := strings.Contains(p.Content, "edited here") // kept here, on the trashed story
		if r := w.site.post(p.WPID); r.Status != core.StatusTrash || p.Status != core.StatusTrash || (p.SyncState != core.SyncSynced && !(edited && p.SyncState == core.SyncDirty)) || len(w.site.live()) != 0 {
			w.t.Errorf("site %+v local %+v", r, p)
		}
	}},
	{"contributor submits for review", "contributor", func(w *world) []string {
		p := w.newPost("Reader's letter", para("Dear editor"), func(p *core.Post) { p.Slug = "letter" })
		w.submit(p.ID, core.StatusPending, nil)
		return []string{p.ID}
	}, func(w *world, ids []string) {
		wantSite(w, ids, core.StatusPending)
		if r := w.site.post(w.get(ids[0]).WPID); r.Slug != "" {
			w.t.Errorf("slug %q", r.Slug)
		}
	}},
}

// wantSite checks that each story is on the site once, with the status, and
// that the local copy matches it.
func wantSite(w *world, ids []string, status string) {
	w.t.Helper()
	w.checkSite()
	if live := w.site.live(); len(live) != len(ids) {
		w.t.Errorf("%d stories on the site, want %d", len(live), len(ids))
	}
	for _, id := range ids {
		p := w.get(id)
		r := w.site.post(p.WPID)
		edited := strings.Contains(p.Content, "edited here")
		switch {
		case p.WPID == 0 || r.Status != status || p.Status != status:
			w.t.Errorf("post %s: site %q, local %q (%s)", id, r.Status, p.Status, p.SyncState)
		case !edited && (p.SyncState != core.SyncSynced || p.Content != r.Content):
			w.t.Errorf("post %s is %s, %+v\nlocal %q\nsite  %q", id, p.SyncState, p.SyncIssue, p.Content, r.Content)
		case edited && (p.SyncState != core.SyncDirty || strings.Contains(r.Content, "edited here")):
			w.t.Errorf("post %s with a later edit is %s; site %q", id, p.SyncState, r.Content)
		case p.Base == nil || p.Theirs != nil || p.SyncIssue != nil:
			w.t.Errorf("post %s: base %v theirs %v issue %+v", id, p.Base != nil, p.Theirs, p.SyncIssue)
		}
	}
}

// TestCrashMatrix stops the engine at every request to the site, before and
// after the site acts, and restarts it on the same database. Each run may also
// have the user edit the story at that moment.
func TestCrashMatrix(t *testing.T) {
	type variant struct {
		name      string
		mode      fault
		userEdits bool
		killToo   bool
	}
	variants := []variant{{"kill before", killBefore, false, true}, {"kill after", killAfter, false, true},
		{"cut before", cutBefore, false, false}, {"cut after", cutAfter, false, false},
		{"edit", pass, true, false}, {"edit and kill after", killAfter, true, true}, {"edit and cut after", cutAfter, true, false}}
	points := 0
	for _, sc := range scenarios {
		for _, v := range variants {
			for n := 1; n < 100; n++ {
				fired := false
				ok := t.Run(fmt.Sprintf("%s/%s/call %d", sc.name, v.name, n), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						w := newWorld(t, sc.role)
						w.noPulls = true
						ids := sc.setup(w)
						count, call := 0, ""
						w.site.setFault(func(name string) fault {
							if count++; count != n {
								return pass
							}
							fired, call = true, name
							if v.userEdits {
								for _, id := range ids {
									w.edit(id, func(p *core.Post) { p.Content += para("edited here") })
								}
							}
							return v.mode
						}, w.kill)
						w.start()
						w.settle()
						w.stop()
						if !fired {
							return
						}
						w.site.setFault(nil, nil)
						w.noPulls = false
						w.run()
						w.start() // a second restart finds nothing to do
						w.settle()
						w.stop()
						sc.check(w, ids)
						if t.Failed() {
							t.Logf("stopped at %s, calls %v", call, w.site.calls)
						}
					})
				})
				if !fired || !ok {
					break
				}
				points++
			}
		}
	}
	t.Logf("%d crash points checked", points)
}
