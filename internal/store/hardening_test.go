package store

import (
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestDeleteTrashedPost(t *testing.T) {
	d := testDB(t)
	save := func(id, status, state string) {
		t.Helper()
		must(d.SavePost(ctx, core.Post{ID: id, ProfileID: "a", Status: status, SyncState: state}))(t)
	}
	save("draft", core.StatusDraft, core.SyncLocal)
	wantErr(t, d.DeleteTrashedPost(ctx, "draft"), core.ErrStale)
	save("queued", core.StatusTrash, core.SyncQueued)
	wantErr(t, d.DeleteTrashedPost(ctx, "queued"), core.ErrBusy)
	save("blocked", core.StatusTrash, core.SyncError)
	must(d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: "a", PostID: "blocked", Action: "trash_post", State: "blocked"}))(t)
	wantErr(t, d.DeleteTrashedPost(ctx, "blocked"), core.ErrBusy)
	save("sent", core.StatusTrash, core.SyncSynced)
	must(d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: "a", PostID: "sent", Action: "trash_post", State: "done"}))(t)
	ok(t, d.DeleteTrashedPost(ctx, "sent"))
	wantErr(t, d.DeleteTrashedPost(ctx, "sent"), core.ErrNotFound)
	for _, id := range []string{"draft", "queued", "blocked"} {
		must(d.GetPost(ctx, id))(t)
	}
}

// The API checks under its story lock, which the sync engine does not take. The
// engine restoring or queueing a story at the same moment must win or lose as a
// whole: a story it changed is never removed.
func TestDeleteTrashedPostRacesTheEngine(t *testing.T) {
	d := testDB(t)
	for i := range 40 {
		id := "p" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		must(d.SavePost(ctx, core.Post{ID: id, ProfileID: "a", Status: core.StatusTrash, SyncState: core.SyncSynced}))(t)
		var delErr, engErr error
		var wg sync.WaitGroup
		wg.Go(func() { delErr = d.DeleteTrashedPost(ctx, id) })
		wg.Go(func() {
			if i%2 == 0 { // the site restored it
				_, engErr = d.SetPostSync(ctx, id, func(p *core.Post) error { p.Status = core.StatusDraft; return nil })
			} else { // queued again
				_, engErr = d.QueuePost(ctx, id, 1, func(p *core.Post) (core.OutboxItem, error) {
					p.SyncState = core.SyncQueued
					return core.OutboxItem{Action: "save_post"}, nil
				})
			}
		})
		wg.Wait()
		_, getErr := d.GetPost(ctx, id)
		switch {
		case delErr == nil && engErr == nil:
			t.Fatalf("%s: both the removal and the engine's change succeeded", id)
		case delErr == nil:
			wantErr(t, engErr, core.ErrNotFound)
			wantErr(t, getErr, core.ErrNotFound)
		default:
			ok(t, engErr)
			ok(t, getErr)
		}
	}
}

func TestPrunePostVersions(t *testing.T) {
	d := testDB(t)
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	must(d.SavePost(ctx, core.Post{ID: "long", ProfileID: "a"}))(t)
	must(d.SavePost(ctx, core.Post{ID: "short", ProfileID: "a"}))(t)
	// Four entries a day for 60 days, oldest first, then 10 more today.
	var ids []int64
	for day := 59; day >= 0; day-- {
		for h := range 4 {
			at := now.AddDate(0, 0, -day).Add(time.Duration(h-8) * time.Hour)
			ids = append(ids, must(d.AddPostVersion(ctx, core.PostVersion{PostID: "long", Reason: "manual", CreatedAt: at}))(t))
		}
	}
	for range 10 {
		ids = append(ids, must(d.AddPostVersion(ctx, core.PostVersion{PostID: "long", Reason: "autosave", CreatedAt: now}))(t))
	}
	for day := range 70 {
		must(d.AddPostVersion(ctx, core.PostVersion{PostID: "short", Reason: "manual", CreatedAt: now.AddDate(0, 0, -100-day)}))(t)
	}

	removed := must(d.PrunePostVersions(ctx, now, 50, 30))(t)
	kept := map[int64]bool{}
	for _, v := range must(d.ListPostVersions(ctx, "long"))(t) {
		kept[v.ID] = true
	}
	want := map[int64]bool{}
	for _, id := range ids[len(ids)-50:] {
		want[id] = true
	}
	for day := 0; day <= 30; day++ { // the last of each day of the window
		if 59-day >= 0 {
			want[ids[(59-day)*4+3]] = true
		}
	}
	// The window starts at noon 30 days ago, after that day's last entry (04:00).
	delete(want, ids[(59-30)*4+3])
	if len(kept) != len(want) {
		t.Fatalf("kept %d, want %d", len(kept), len(want))
	}
	for id := range want {
		if !kept[id] {
			t.Errorf("version %d removed", id)
		}
	}
	equal(t, removed, int64(len(ids)-len(want)+70-50))
	equal(t, len(must(d.ListPostVersions(ctx, "short"))(t)), 50)
	equal(t, must(d.PrunePostVersions(ctx, now, 50, 30))(t), int64(0))

	page, total := must2(d.ListPostVersionsPage(ctx, "long", 10, 5))(t)
	all := must(d.ListPostVersions(ctx, "long"))(t)
	equal(t, total, len(all))
	equal(t, page, all[5:15])
	page, _ = must2(d.ListPostVersionsPage(ctx, "long", 500, 0))(t)
	equal(t, len(page), min(200, len(all)))
	page, total = must2(d.ListPostVersionsPage(ctx, "nope", 10, 0))(t)
	if page == nil || len(page) != 0 || total != 0 {
		t.Errorf("unknown post: %v %d", page, total)
	}
}

func must2[A, B any](a A, b B, err error) func(*testing.T) (A, B) {
	return func(t *testing.T) (A, B) { t.Helper(); ok(t, err); return a, b }
}

// A featured image must be one of the profile's own pictures; one that is gone
// is dropped instead of being kept as a link to nothing.
func TestFeaturedImageIsAlwaysInTheLibrary(t *testing.T) {
	d := testDB(t)
	ok(t, d.SaveMedia(ctx, core.Media{ID: "mine", ProfileID: "a", FileName: "a.jpg", MIME: "image/jpeg"}))
	ok(t, d.SaveMedia(ctx, core.Media{ID: "theirs", ProfileID: "b", FileName: "b.jpg", MIME: "image/jpeg"}))
	equal(t, must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a", FeaturedMediaID: "mine"}))(t).FeaturedMediaID, "mine")
	equal(t, must(d.SavePost(ctx, core.Post{ID: "q", ProfileID: "a", FeaturedMediaID: "theirs"}))(t).FeaturedMediaID, "")
	p := must(d.EditPost(ctx, "p", 1, func(p *core.Post) error { p.FeaturedMediaID = "missing"; return nil }))(t)
	equal(t, p.FeaturedMediaID, "")
	p = must(d.EditPost(ctx, "p", p.Revision, func(p *core.Post) error { p.FeaturedMediaID = "mine"; return nil }))(t)
	equal(t, p.FeaturedMediaID, "mine")

	// Removal and choosing the picture at once: either the removal is refused,
	// or the story ends up without it.
	for i := range 30 {
		id := "m" + string(rune('a'+i))
		ok(t, d.SaveMedia(ctx, core.Media{ID: id, ProfileID: "a", FileName: id + ".jpg", MIME: "image/jpeg"}))
		cur := must(d.GetPost(ctx, "p"))(t)
		var delErr, editErr error
		var wg sync.WaitGroup
		wg.Go(func() { delErr = d.DeleteMedia(ctx, id) })
		wg.Go(func() {
			_, editErr = d.EditPost(ctx, "p", cur.Revision, func(p *core.Post) error { p.FeaturedMediaID = id; return nil })
		})
		wg.Wait()
		ok(t, editErr)
		got := must(d.GetPost(ctx, "p"))(t).FeaturedMediaID
		_, mediaErr := d.GetMedia(ctx, id)
		switch {
		case delErr == nil && got != "":
			t.Fatalf("featured image %q points to removed media", got)
		case delErr != nil:
			wantErr(t, delErr, core.ErrInUse)
			ok(t, mediaErr)
			equal(t, got, id)
		}
	}
}

func TestQueuedWorkKeepsItsPictures(t *testing.T) {
	d := testDB(t)
	ok(t, d.SaveMedia(ctx, core.Media{ID: "photo1", ProfileID: "a", FileName: "a.jpg", MIME: "image/jpeg"}))
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	ids := must(d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: "a", PostID: "p", Action: "save_post",
		Payload: []byte(`{"story":{"content":"<img src=\"newsdesk-media://photo1\">"}}`)}))(t)
	wantErr(t, d.DeleteMedia(ctx, "photo1"), core.ErrInUse)
	ok(t, d.UpdateOutbox(ctx, core.OutboxItem{ID: ids[0], State: "done", Payload: []byte(`{"story":{"featuredMediaId":"photo1"}}`)}))
	must(d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: "b", PostID: "x", Action: "save_post", Payload: []byte(`{"m":"photo1"}`)}))(t)
	ok(t, d.DeleteMedia(ctx, "photo1")) // done work, and another profile's, do not count
}
