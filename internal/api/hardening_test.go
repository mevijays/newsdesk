package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/media"
	"newsdesk/internal/store"
)

// engineStep is a store that lets the sync engine change a story right after the
// API has read it, which is where the engine can slip in: it does not take the
// API's story lock.
type engineStep struct {
	*store.DB
	once   sync.Once
	change func(id string)
}

func (s *engineStep) GetPost(ctx context.Context, id string) (core.Post, error) {
	p, err := s.DB.GetPost(ctx, id)
	if err == nil && s.change != nil {
		s.once.Do(func() { s.change(id) })
	}
	return p, err
}

func TestDeleteRefusesAStoryTheEngineChanged(t *testing.T) {
	for name, change := range map[string]func(db *store.DB, id string){
		"restored on the site": func(db *store.DB, id string) {
			db.SetPostSync(context.Background(), id, func(p *core.Post) error { p.Status = core.StatusDraft; return nil })
		},
		"queued again": func(db *store.DB, id string) {
			db.QueuePost(context.Background(), id, 1, func(p *core.Post) (core.OutboxItem, error) {
				p.SyncState = core.SyncQueued
				return core.OutboxItem{Action: "save_post"}, nil
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "newsdesk.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			step := &engineStep{DB: db}
			e := newEnvWith(t, step)
			if err := db.SaveProfile(t.Context(), core.Profile{ID: "p1", Label: "One", SiteURL: "https://news.example", RestURL: "https://news.example/wp-json/"}); err != nil {
				t.Fatal(err)
			}
			p, err := db.SavePost(t.Context(), core.Post{ID: "s1", ProfileID: "p1", WPID: 4, Status: core.StatusTrash, SyncState: core.SyncSynced})
			if err != nil {
				t.Fatal(err)
			}
			step.change = func(id string) { change(db, id) }
			e.fail("DELETE", "/api/posts/"+p.ID, "", 409, "stale")
			if _, err := db.GetPost(t.Context(), p.ID); err != nil {
				t.Fatalf("the story the engine changed was removed: %v", err)
			}
		})
	}
}

func TestVersionsArePaged(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"T"}`)
	start := e.now
	for i := range 130 {
		e.db.AddPostVersion(t.Context(), core.PostVersion{PostID: p.ID, Title: fmt.Sprint(i), Reason: "manual", CreatedAt: start.Add(time.Duration(i) * time.Minute)})
	}
	var page struct {
		Items []core.PostVersion
		Total int
	}
	e.api("GET", "/api/posts/"+p.ID+"/versions", "", 200, &page)
	if len(page.Items) != 100 || page.Total != 130 || page.Items[0].Title != "129" {
		t.Fatalf("default page: %d of %d, first %q", len(page.Items), page.Total, page.Items[0].Title)
	}
	e.api("GET", "/api/posts/"+p.ID+"/versions?limit=20&offset=120", "", 200, &page)
	if len(page.Items) != 10 || page.Total != 130 || page.Items[0].Title != "9" {
		t.Fatalf("last page: %d of %d", len(page.Items), page.Total)
	}
	for _, q := range []string{"limit=0", "limit=201", "offset=-1", "limit=x", "page=2", "limit=1&limit=2"} {
		e.fail("GET", "/api/posts/"+p.ID+"/versions?"+q, "", 400, "invalid")
	}
}

// The record goes first and the file after it, so a crash in between leaves a
// file nobody points to, which the next start removes; never a record whose
// file is gone. A failing removal stands in for the crash.
func TestPictureFileOutlivesItsRecordOnlyUntilTheNextStart(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("folder permissions")
	}
	e := newStoryEnv(t)
	m := e.upload("p1", "a.jpg", testJPEG(t, 300, 200, 1))
	folder := filepath.Join(e.dir, "media", "p1")
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	e.api("DELETE", "/api/media/"+m.ID, "", 204, nil)
	os.Chmod(folder, 0o700)
	if !e.media.Has(m) {
		t.Fatal("the stand-in crash did not keep the file")
	}
	e.fail("GET", "/api/media/"+m.ID, "", 404, "not_found")

	old := time.Now().Add(-time.Hour)
	entries, _ := os.ReadDir(folder)
	for _, f := range entries {
		os.Chtimes(filepath.Join(folder, f.Name()), old, old)
	}
	next, err := media.Open(filepath.Join(e.dir, "media"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.RemoveOrphans(t.Context(), e.db); err != nil {
		t.Fatal(err)
	}
	if next.Has(m) {
		t.Fatal("the file of the removed picture is still there after the next start")
	}
}
