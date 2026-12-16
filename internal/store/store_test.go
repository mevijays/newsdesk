package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

var ctx = context.Background()

func openAt(t *testing.T, path string) *DB {
	t.Helper()
	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// testDB has the profiles "a" and "b".
func testDB(t *testing.T) *DB {
	t.Helper()
	d := openAt(t, filepath.Join(t.TempDir(), "newsdesk.db"))
	for _, id := range []string{"a", "b"} {
		ok(t, d.SaveProfile(ctx, testProfile(id)))
	}
	return d
}

func testProfile(id string) core.Profile {
	return core.Profile{ID: id, Label: "Site " + id, SiteURL: "https://" + id + ".test", RestURL: "https://" + id + ".test/wp-json/",
		User: core.RemoteUser{ID: 1, Username: "writer"}}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T { t.Helper(); ok(t, err); return v }
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got error %v, want %v", err, want)
	}
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}
}

func count(t *testing.T, d *DB, query string, args ...any) (n int) {
	t.Helper()
	ok(t, d.db.QueryRow(query, args...).Scan(&n))
	return n
}

func TestEveryPooledConnectionIsConfigured(t *testing.T) {
	d := testDB(t)
	for i := range 8 { // held open together, so these are different connections
		c := must(d.SQL().Conn(ctx))(t)
		defer c.Close()
		for pragma, want := range map[string]string{"foreign_keys": "1", "journal_mode": "wal", "busy_timeout": "15000", "synchronous": "2"} {
			var got string
			ok(t, c.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got))
			if got != want {
				t.Errorf("connection %d: %s = %s, want %s", i, pragma, got, want)
			}
		}
	}
}

func TestProfiles(t *testing.T) {
	d := openAt(t, filepath.Join(t.TempDir(), "x.db"))
	equal(t, must(d.ListProfiles(ctx))(t), []core.Profile{})

	used := time.Date(2026, 12, 1, 10, 0, 0, 123e6, time.FixedZone("IST", 19800))
	p := testProfile("a")
	p.GMTOffset, p.HasCompanion, p.LastUsedAt = 5.5, true, &used
	p.User.Roles, p.User.Capabilities = []string{"editor"}, map[string]bool{"publish_posts": true}
	ok(t, d.SaveProfile(ctx, p))
	got := must(d.GetProfile(ctx, "a"))(t)
	if got.CreatedAt.IsZero() || got.Status != core.ProfileConnected || got.LastSyncAt != nil {
		t.Errorf("unexpected defaults: %+v", got)
	}
	if !got.LastUsedAt.Equal(used) || got.LastUsedAt.Location() != time.UTC {
		t.Errorf("LastUsedAt = %v", got.LastUsedAt)
	}
	equal(t, got.User, p.User)

	ok(t, d.SaveProfile(ctx, testProfile("never-used")))
	b, later := testProfile("b"), used.Add(time.Hour)
	b.LastUsedAt = &later
	ok(t, d.SaveProfile(ctx, b))
	var order []string
	for _, p := range must(d.ListProfiles(ctx))(t) {
		order = append(order, p.ID)
		if p.User.Roles == nil || p.User.Capabilities == nil {
			t.Errorf("%s: nil roles or capabilities", p.ID)
		}
	}
	equal(t, order, []string{"b", "a", "never-used"})

	// An update must keep the content and the creation time.
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	upd := got
	upd.Label, upd.CreatedAt = "Renamed", time.Time{}
	ok(t, d.SaveProfile(ctx, upd))
	again := must(d.GetProfile(ctx, "a"))(t)
	if again.Label != "Renamed" || !again.CreatedAt.Equal(got.CreatedAt) {
		t.Errorf("after update: %+v", again)
	}
	must(d.GetPost(ctx, "p"))(t)

	dup := testProfile("a")
	dup.ID = "other"
	wantErr(t, d.SaveProfile(ctx, dup), ErrProfileExists)
	if d.SaveProfile(ctx, core.Profile{}) == nil {
		t.Error("a profile without ID was accepted")
	}
	_, err := d.GetProfile(ctx, "nope")
	wantErr(t, err, core.ErrNotFound)
	wantErr(t, d.DeleteProfile(ctx, "nope"), core.ErrNotFound)
}

func TestDeleteProfileRemovesEverythingOfThatProfileOnly(t *testing.T) {
	d := testDB(t)
	for _, id := range []string{"a", "b"} {
		must(d.SavePost(ctx, core.Post{ID: "post-" + id, ProfileID: id, Title: "Flood"}))(t)
		must(d.AddPostVersion(ctx, core.PostVersion{PostID: "post-" + id, Reason: "manual"}))(t)
		ok(t, d.SaveMedia(ctx, core.Media{ID: "media-" + id, ProfileID: id, FileName: "f.jpg"}))
		ok(t, d.ReplaceTerms(ctx, id, "category", []core.Term{{WPID: 1, Name: "News"}}))
		must(d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: id, PostID: "post-" + id, Action: "save_post"}))(t)
		ok(t, d.LogActivity(ctx, id, "publish", "Flood"))
		for _, q := range []string{
			`INSERT INTO secrets VALUES ('profile:' || ?1, x'00', x'00', 0)`,
			`INSERT INTO review_notes (post_id, author, body, created_at) VALUES ('post-' || ?1, '', '', 0)`,
			`INSERT INTO site_snapshots (profile_id, kind, data, taken_at) VALUES (?1, '', '', 0)`,
		} {
			must(d.db.Exec(q, id))(t)
		}
	}
	s := core.DefaultSettings()
	s.ActiveProfileID, s.Theme = "b", "dark"
	ok(t, d.SaveSettings(ctx, s))

	ok(t, d.DeleteProfile(ctx, "a"))
	if got := must(d.GetSettings(ctx))(t); got.ActiveProfileID != "b" {
		t.Errorf("deleting another profile changed the active one to %q", got.ActiveProfileID)
	}
	tables := []string{"profiles", "posts", "posts_fts", "post_versions", "media", "terms", "outbox", "secrets", "review_notes", "site_snapshots", "activity_log"}
	for _, table := range tables {
		if n := count(t, d, `SELECT count(*) FROM `+table); n != 1 {
			t.Errorf("after deleting a: %s has %d rows, want 1", table, n)
		}
	}
	equal(t, must(d.ListPosts(ctx, core.PostFilter{Search: "flood"}))(t).Items[0].ID, "post-b")

	ok(t, d.DeleteProfile(ctx, "b"))
	for _, table := range tables {
		if n := count(t, d, `SELECT count(*) FROM `+table); n != 0 {
			t.Errorf("after deleting b: %s has %d rows", table, n)
		}
	}
	s.ActiveProfileID = ""
	equal(t, must(d.GetSettings(ctx))(t), s)
}

func TestSettings(t *testing.T) {
	d := testDB(t)
	equal(t, must(d.GetSettings(ctx))(t), core.DefaultSettings())
	want := core.Settings{Theme: "light", MissedSchedule: "publish", CheckWordPressOrg: true, ActiveProfileID: "a",
		AIBaseURL: "http://127.0.0.1:11434/v1", AIModel: "m", AutosaveHistoryDays: 7}
	in := want
	in.AIKeySet = true // read-only: must not be stored
	ok(t, d.SaveSettings(ctx, in))
	equal(t, must(d.GetSettings(ctx))(t), want)
	equal(t, count(t, d, `SELECT value ->> 'aiKeySet' FROM settings`), 0)
	must(d.db.Exec(`INSERT INTO secrets VALUES (?, x'00', x'00', 0)`, core.AISecret))(t)
	if !must(d.GetSettings(ctx))(t).AIKeySet {
		t.Error("AIKeySet is false although the key is stored")
	}
	// A setting that did not exist when the row was written gets its default.
	must(d.db.Exec(`UPDATE settings SET value = '{"theme":"dark"}'`))(t)
	if s := must(d.GetSettings(ctx))(t); s.Theme != "dark" || s.AutosaveHistoryDays != 30 {
		t.Errorf("got %+v", s)
	}
}

// Installs from before milestone 5 have no checkUpdates in their stored
// settings; they must get the update check on, like a new install. A user who
// turned it off keeps it off.
func TestCheckUpdatesSetting(t *testing.T) {
	d := testDB(t)
	if !must(d.GetSettings(ctx))(t).CheckUpdates {
		t.Error("a new install has the update check off")
	}
	must(d.db.Exec(`INSERT INTO settings (key, value) VALUES ('settings', ?)`,
		`{"theme":"dark","missedSchedule":"publish","checkWordPressOrg":true,"startAtLogin":false,"activeProfileId":"a","aiBaseUrl":"","aiModel":"","aiKeySet":false,"autosaveHistoryDays":45}`))(t)
	if s := must(d.GetSettings(ctx))(t); !s.CheckUpdates || s.Theme != "dark" {
		t.Errorf("settings stored before milestone 5: %+v", s)
	}
	s := must(d.GetSettings(ctx))(t)
	s.CheckUpdates = false
	ok(t, d.SaveSettings(ctx, s))
	if must(d.GetSettings(ctx))(t).CheckUpdates {
		t.Error("turned off, but read back on")
	}
	equal(t, count(t, d, `SELECT value ->> 'checkUpdates' FROM settings WHERE key = 'settings'`), 0)
}

func TestUpdateState(t *testing.T) {
	d := testDB(t)
	equal(t, must(d.GetUpdateState(ctx))(t), core.UpdateState{})
	when := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	want := core.UpdateState{
		Release:   &core.UpdateRelease{Version: "1.2.0", Name: "NewsDesk 1.2", URL: "https://github.com/o/n/releases/tag/v1.2.0", PublishedAt: &when},
		ETag:      `W/"abc"`,
		CheckedAt: &when,
		NextAt:    &when,
		Dismissed: "1.1.0",
		Failure:   "status 403",
	}
	ok(t, d.SaveUpdateState(ctx, want))
	equal(t, must(d.GetUpdateState(ctx))(t), want)
	// Separate from the settings: saving one leaves the other.
	s := must(d.GetSettings(ctx))(t)
	s.Theme = "light"
	ok(t, d.SaveSettings(ctx, s))
	equal(t, must(d.GetUpdateState(ctx))(t), want)
	equal(t, must(d.GetSettings(ctx))(t).Theme, "light")
}

func TestPostRoundTripAndLocking(t *testing.T) {
	d := testDB(t)
	ok(t, d.SaveMedia(ctx, core.Media{ID: "m", ProfileID: "a", FileName: "m.jpg", MIME: "image/jpeg"}))
	when := time.Date(2027, 1, 2, 3, 4, 5, 6e6, time.UTC)
	in := core.Post{ID: "p1", ProfileID: "a", WPID: 9, Title: "T", Doc: json.RawMessage(`{"type":"doc"}`), Content: "<p>x</p>",
		Excerpt: "e", Slug: "s", Status: "future", ScheduledAt: &when, AuthorID: 3, AuthorName: "N", FeaturedMediaID: "m",
		Categories: []int64{4, 2}, Tags: []string{"z", "a, b"}, Format: "video", Sticky: true, Meta: json.RawMessage(`{"k":[1]}`),
		Link: "l", WordCount: 1, SyncState: "dirty", SyncIssue: &core.Issue{Code: "c", Title: "t"}, RemoteStatus: "draft",
		Base: &core.RemotePost{ID: 9, Title: "b", Modified: when}, Theirs: &core.RemotePost{ID: 9, Title: "th"}, RemoteModified: &when, PublishedAt: &when, CreatedAt: when}
	p1 := must(d.SavePost(ctx, in))(t)
	want := in
	want.Revision, want.UpdatedAt = 1, p1.UpdatedAt
	equal(t, p1, want)
	if time.Since(p1.UpdatedAt) > time.Minute {
		t.Errorf("UpdatedAt = %v", p1.UpdatedAt)
	}
	equal(t, must(d.GetPost(ctx, "p1"))(t), want)
	equal(t, must(d.GetPostByWPID(ctx, "a", 9))(t), want)

	edit := p1
	edit.Title, edit.Doc, edit.ScheduledAt, edit.CreatedAt = "T2", nil, nil, time.Time{}
	p2 := must(d.SavePost(ctx, edit))(t)
	if p2.Revision != 2 || p2.Title != "T2" || p2.Doc != nil || p2.ScheduledAt != nil || !p2.CreatedAt.Equal(when) {
		t.Errorf("after edit: %+v", p2)
	}

	_, err := d.SavePost(ctx, edit) // still revision 1
	wantErr(t, err, core.ErrStale)
	_, err = d.SavePost(ctx, in) // a repeated first save
	wantErr(t, err, core.ErrStale)
	equal(t, must(d.GetPost(ctx, "p1"))(t), p2)

	moved := p2
	moved.ProfileID = "b"
	if _, err := d.SavePost(ctx, moved); err == nil {
		t.Error("a post moved to another profile")
	}
	for _, bad := range []core.Post{{ProfileID: "a"}, {ID: "x", ProfileID: "a", Doc: json.RawMessage(`{`)}, {ID: "x", ProfileID: "a", Meta: json.RawMessage(`{`)}} {
		if _, err := d.SavePost(ctx, bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	_, err = d.SavePost(ctx, core.Post{ID: "gone", ProfileID: "a", Revision: 3})
	wantErr(t, err, core.ErrNotFound)
	_, err = d.SavePost(ctx, core.Post{ID: "x", ProfileID: "no such profile"})
	wantErr(t, err, core.ErrNotFound)
	_, err = d.GetPostByWPID(ctx, "b", 9)
	wantErr(t, err, core.ErrNotFound)
	_, err = d.GetPostByWPID(ctx, "a", 0)
	wantErr(t, err, core.ErrNotFound)

	// The smallest post must encode with [] and {} and a null issue.
	b := must(json.Marshal(must(d.SavePost(ctx, core.Post{ID: "min", ProfileID: "a"}))(t)))(t)
	for _, part := range []string{`"categories":[]`, `"tags":[]`, `"meta":{}`, `"syncIssue":null`, `"status":"draft"`, `"syncState":"local"`, `"format":"standard"`} {
		if !strings.Contains(string(b), part) {
			t.Errorf("%s lacks %s", b, part)
		}
	}
}

func TestConcurrentSavesOfOnePostHaveOneWinnerPerRevision(t *testing.T) {
	d := testDB(t)
	base := must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	const writers = 16
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			p := base
			p.Title = fmt.Sprint("writer ", i)
			_, errs[i] = d.SavePost(ctx, p)
		})
	}
	wg.Wait()
	winner := -1
	for i, err := range errs {
		if err == nil {
			if winner >= 0 {
				t.Fatal("two writers saved the same revision")
			}
			winner = i
		} else {
			wantErr(t, err, core.ErrStale)
		}
	}
	if winner < 0 {
		t.Fatal("no writer won")
	}
	p := must(d.GetPost(ctx, "p"))(t)
	if p.Revision != 2 || p.Title != fmt.Sprint("writer ", winner) {
		t.Errorf("stored %+v, winner %d", p, winner)
	}
}

// Two DB values on one file stand for two processes: they share no Go lock, so
// only SQLite's own locking keeps them apart.
func TestConcurrentWritersNeverSeeBusy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	dbs := []*DB{openAt(t, path), openAt(t, path)}
	ok(t, dbs[0].SaveProfile(ctx, testProfile("a")))
	const workers, rounds = 12, 15
	var wg sync.WaitGroup
	for w := range workers {
		d := dbs[w%2]
		wg.Go(func() {
			id := fmt.Sprint("p", w)
			p := core.Post{ID: id, ProfileID: "a", Content: "<p>shared words</p>"}
			for range rounds {
				var err error
				if p, err = d.SavePost(ctx, p); err != nil {
					t.Error(err)
					return
				}
				_, err1 := d.AddPostVersion(ctx, core.PostVersion{PostID: id, Reason: "autosave"})
				_, err2 := d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: "a", PostID: id, Action: "save_post"})
				_, err3 := d.ListPosts(ctx, core.PostFilter{ProfileID: "a", Search: "shared"})
				// SQL() is used by internal/secrets, outside the write queue.
				_, err4 := d.SQL().Exec(`INSERT INTO secrets VALUES (?, x'00', x'00', 0) ON CONFLICT DO UPDATE SET updated_at = updated_at + 1`, id)
				if err := errors.Join(err1, err2, err3, err4); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	for table, want := range map[string]int{"posts": workers, "posts_fts": workers, "post_versions": workers * rounds, "outbox": workers * rounds} {
		if n := count(t, dbs[0], `SELECT count(*) FROM `+table); n != want {
			t.Errorf("%s has %d rows, want %d", table, n, want)
		}
	}
}

func TestWriteWaitsOnlyAsLongAsItsContext(t *testing.T) {
	d := testDB(t)
	d.writer <- struct{}{}
	defer func() { <-d.writer }()
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	wantErr(t, d.LogActivity(short, "", "k", "m"), context.DeadlineExceeded)
}

func TestListPosts(t *testing.T) {
	d := testDB(t)
	equal(t, must(d.ListPosts(ctx, core.PostFilter{}))(t), core.PostPage{Items: []core.Post{}})
	at := func(h int) *time.Time { v := time.Date(2027, 1, 1, h, 0, 0, 0, time.UTC); return &v }
	for i, p := range []core.Post{
		{ID: "1", ProfileID: "a", Title: "banana", Status: "draft", AuthorID: 7, SyncState: "dirty"},
		{ID: "2", ProfileID: "a", Title: "Apple", Status: "publish", Categories: []int64{3, 12}, PublishedAt: at(1)},
		{ID: "3", ProfileID: "a", Title: "cherry", Status: "future", RemoteStatus: "future", Categories: []int64{1}, ScheduledAt: at(5)},
		{ID: "4", ProfileID: "a", Title: "Date", Status: "future", ScheduledAt: at(3)},
		{ID: "5", ProfileID: "b", Title: "elder", Status: "draft"},
	} {
		p.Doc, p.Content = json.RawMessage(`{}`), "body"
		must(d.SavePost(ctx, p))(t)
		must(d.db.Exec(`UPDATE posts SET updated_at = ? WHERE id = ?`, 1000+i, p.ID))(t)
	}
	for _, c := range []struct {
		name string
		f    core.PostFilter
		ids  string
		tot  int
	}{
		{"all, newest first", core.PostFilter{}, "5 4 3 2 1", 5},
		{"oldest first", core.PostFilter{ProfileID: "a", Asc: true}, "1 2 3 4", 4},
		{"statuses", core.PostFilter{ProfileID: "a", Statuses: []string{"draft", "publish"}}, "2 1", 2},
		{"sync state", core.PostFilter{SyncStates: []string{"dirty", "error"}}, "1", 1},
		{"remote status", core.PostFilter{RemoteStatuses: []string{"future"}}, "3", 1},
		{"category", core.PostFilter{CategoryID: 12}, "2", 1},
		{"author", core.PostFilter{AuthorID: 7}, "1", 1},
		{"title ignores case", core.PostFilter{Sort: "title", Asc: true}, "2 1 3 4 5", 5},
		{"title descending", core.PostFilter{Sort: "title"}, "5 4 3 1 2", 5},
		{"unscheduled last", core.PostFilter{ProfileID: "a", Sort: "scheduled", Asc: true}, "4 3 1 2", 4},
		{"unscheduled last, descending", core.PostFilter{ProfileID: "a", Sort: "scheduled"}, "3 4 2 1", 4},
		{"published", core.PostFilter{ProfileID: "a", Sort: "published"}, "2 4 3 1", 4},
		{"unknown sort", core.PostFilter{ProfileID: "a", Sort: "id; DROP TABLE posts"}, "4 3 2 1", 4},
		{"page", core.PostFilter{Limit: 2, Offset: 1}, "4 3", 5},
		{"past the end", core.PostFilter{Offset: 99}, "", 5},
		{"negative", core.PostFilter{Limit: -1, Offset: -5}, "5 4 3 2 1", 5},
		{"search with filter", core.PostFilter{ProfileID: "a", Search: "body", Statuses: []string{"future"}, Limit: 1}, "4", 2},
	} {
		p := must(d.ListPosts(ctx, c.f))(t)
		ids := []string{}
		for _, i := range p.Items {
			ids = append(ids, i.ID)
			if i.Doc != nil || i.Content != "" {
				t.Errorf("%s: doc or content in a list", c.name)
			}
		}
		if got := strings.Join(ids, " "); got != c.ids || p.Total != c.tot {
			t.Errorf("%s: got %q of %d, want %q of %d", c.name, got, p.Total, c.ids, c.tot)
		}
	}
	equal(t, must(d.CountPosts(ctx, "a"))(t), map[string]int{"draft": 1, "publish": 1, "future": 2})
	equal(t, must(d.CountPosts(ctx, "none"))(t), map[string]int{})
	equal(t, must(d.CountSyncStates(ctx, "a"))(t), map[string]int{"dirty": 1, "local": 3})
}

func TestPageSizes(t *testing.T) {
	d := testDB(t)
	ok(t, d.write(ctx, func(tx *sql.Tx) error {
		for i := range 210 {
			if _, err := tx.Exec(`INSERT INTO posts (id, profile_id, created_at, updated_at) VALUES (?, 'a', 0, 0)`, i); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO media (id, profile_id, file_name, mime, created_at) VALUES (?, 'a', 'f', '', 0)`, i); err != nil {
				return err
			}
		}
		return nil
	}))
	for limit, want := range map[int]int{0: 50, 7: 7, 200: 200, 5000: 200} {
		p := must(d.ListPosts(ctx, core.PostFilter{Limit: limit}))(t)
		m, total, err := d.ListMedia(ctx, "a", "", limit, 0)
		ok(t, err)
		if len(p.Items) != want || len(m) != want || p.Total != 210 || total != 210 {
			t.Errorf("limit %d: %d posts of %d, %d media of %d", limit, len(p.Items), p.Total, len(m), total)
		}
	}
}

func TestDeletePost(t *testing.T) {
	d := testDB(t)
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a", Title: "quake"}))(t)
	must(d.AddPostVersion(ctx, core.PostVersion{PostID: "p", Reason: "manual"}))(t)
	item := func(action, state string) core.OutboxItem {
		return core.OutboxItem{ProfileID: "a", PostID: "p", Action: action, State: state}
	}
	must(d.EnqueueOutbox(ctx, item("upload_media", "done"), item("save_post", "running"), item("save_post", "blocked"), item("trash_post", "queued")))(t)
	ok(t, d.DeletePost(ctx, "p"))
	_, err := d.GetPost(ctx, "p")
	wantErr(t, err, core.ErrNotFound)
	wantErr(t, d.DeletePost(ctx, "p"), core.ErrNotFound)
	if n := count(t, d, `SELECT (SELECT count(*) FROM posts_fts) + (SELECT count(*) FROM post_versions)`); n != 0 {
		t.Errorf("%d rows left behind", n)
	}
	left := []string{}
	for _, i := range must(d.ListOutbox(ctx, "a"))(t) {
		left = append(left, i.Action+" "+i.State)
	}
	equal(t, left, []string{"save_post running", "trash_post queued"})
}

func TestPostVersions(t *testing.T) {
	d := testDB(t)
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	equal(t, must(d.ListPostVersions(ctx, "p"))(t), []core.PostVersion{})
	old, recent := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	full := core.PostVersion{PostID: "p", Title: "t", Doc: json.RawMessage(`{"a":1}`), Content: "c", Reason: "autosave", CreatedAt: recent}
	must(d.AddPostVersion(ctx, core.PostVersion{PostID: "p", Reason: "autosave", CreatedAt: old}))(t)
	keep := must(d.AddPostVersion(ctx, core.PostVersion{PostID: "p", Reason: "manual", CreatedAt: old}))(t)
	full.ID = must(d.AddPostVersion(ctx, full))(t)
	equal(t, must(d.GetPostVersion(ctx, full.ID))(t), full)

	equal(t, must(d.PruneAutosaves(ctx, recent))(t), int64(1))
	short := full
	short.Doc, short.Content = nil, ""
	equal(t, must(d.ListPostVersions(ctx, "p"))(t), []core.PostVersion{short, {ID: keep, PostID: "p", Reason: "manual", CreatedAt: old}})

	_, err := d.AddPostVersion(ctx, core.PostVersion{PostID: "nope"})
	wantErr(t, err, core.ErrNotFound)
	_, err = d.GetPostVersion(ctx, 999)
	wantErr(t, err, core.ErrNotFound)
}

func TestMedia(t *testing.T) {
	d := testDB(t)
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	m := core.Media{ID: "m1", ProfileID: "a", SHA256: "h", FileName: "100%_flood.jpg", MIME: "image/jpeg", Width: 4, Height: 3, Size: 12,
		AltText: "Yamuna river", Caption: "c", Credit: "PTI", UploadState: "local", CreatedAt: day}
	ok(t, d.SaveMedia(ctx, m))
	equal(t, must(d.GetMedia(ctx, "m1"))(t), m)
	up := core.Media{ID: "m2", ProfileID: "a", SHA256: "h", WPID: 5, FileName: "other.png", UploadState: "uploaded", CreatedAt: day.Add(time.Hour)}
	ok(t, d.SaveMedia(ctx, up))
	ok(t, d.SaveMedia(ctx, core.Media{ID: "remote", ProfileID: "a", WPID: 6, FileName: "r", CreatedAt: day.Add(-time.Hour)}))
	equal(t, must(d.FindMediaByHash(ctx, "a", "h"))(t).ID, "m2")
	for _, c := range [][2]string{{"a", ""}, {"b", "h"}, {"a", "zz"}} {
		_, err := d.FindMediaByHash(ctx, c[0], c[1])
		wantErr(t, err, core.ErrNotFound)
	}
	for search, want := range map[string]string{"": "m2 m1 remote", "YAMUNA pti": "m1", "0%_f": "m1", "%": "m1", "_x": "", `'"\`: "", "png": "m2"} {
		items, total, err := d.ListMedia(ctx, "a", search, 0, 0)
		ok(t, err)
		ids := []string{}
		for _, i := range items {
			ids = append(ids, i.ID)
		}
		if strings.Join(ids, " ") != want || total != len(ids) || items == nil {
			t.Errorf("search %q: got %v (%d), want %q", search, ids, total, want)
		}
	}
	m.WPID, m.UploadState, m.CreatedAt = 8, "uploaded", time.Time{}
	ok(t, d.SaveMedia(ctx, m))
	if got := must(d.GetMedia(ctx, "m1"))(t); got.WPID != 8 || !got.CreatedAt.Equal(day) {
		t.Errorf("after update: %+v", got)
	}
	m.ProfileID = "b"
	if d.SaveMedia(ctx, m) == nil {
		t.Error("media moved to another profile")
	}
	must(d.SavePost(ctx, core.Post{ID: "f", ProfileID: "a", FeaturedMediaID: "m1"}))(t)
	wantErr(t, d.DeleteMedia(ctx, "m1"), core.ErrInUse)
	ok(t, d.DeletePost(ctx, "f"))
	must(d.SavePost(ctx, core.Post{ID: "c", ProfileID: "a", Content: `<img src="newsdesk-media://m1">`}))(t)
	wantErr(t, d.DeleteMedia(ctx, "m1"), core.ErrInUse)
	ok(t, d.DeletePost(ctx, "c"))

	patched := must(d.PatchMedia(ctx, "m1", func(m *core.Media) error { m.AltText, m.ID, m.ProfileID = "नदी", "zz", "b"; return nil }))(t)
	equal(t, patched, must(d.GetMediaByWPID(ctx, "a", 8))(t))
	if patched.ID != "m1" || patched.ProfileID != "a" || patched.AltText != "नदी" {
		t.Errorf("patched: %+v", patched)
	}
	_, err := d.GetMediaByWPID(ctx, "a", 0)
	wantErr(t, err, core.ErrNotFound)
	_, err = d.PatchMedia(ctx, "nope", func(*core.Media) error { return nil })
	wantErr(t, err, core.ErrNotFound)

	ok(t, d.DeleteMedia(ctx, "m1"))
	wantErr(t, d.DeleteMedia(ctx, "m1"), core.ErrNotFound)
}

func TestTerms(t *testing.T) {
	d := testDB(t)
	equal(t, must(d.ListTerms(ctx, "a", "category"))(t), []core.Term{})
	ok(t, d.ReplaceTerms(ctx, "a", "category", []core.Term{{WPID: 1, Name: "old"}}))
	ok(t, d.ReplaceTerms(ctx, "a", "post_tag", []core.Term{{WPID: 1, Name: "tag"}}))
	ok(t, d.ReplaceTerms(ctx, "a", "category", []core.Term{{WPID: 2, Name: "World"}, {WPID: 3, Name: "india", Slug: "in", ParentID: 2, Count: 4}, {WPID: 2, Name: "World"}}))
	equal(t, must(d.ListTerms(ctx, "a", "category"))(t), []core.Term{
		{ProfileID: "a", Taxonomy: "category", WPID: 3, Name: "india", Slug: "in", ParentID: 2, Count: 4},
		{ProfileID: "a", Taxonomy: "category", WPID: 2, Name: "World"}})
	equal(t, len(must(d.ListTerms(ctx, "a", "post_tag"))(t)), 1)
	wantErr(t, d.ReplaceTerms(ctx, "nope", "category", []core.Term{{WPID: 1}}), core.ErrNotFound)
	ok(t, d.ReplaceTerms(ctx, "a", "category", nil))
	equal(t, must(d.ListTerms(ctx, "a", "category"))(t), []core.Term{})
}

func TestMain(m *testing.M) {
	if path := os.Getenv("NEWSDESK_TEST_CLAIM_AND_DIE"); path != "" {
		claimAndDie(path)
	}
	if arg := os.Getenv("NEWSDESK_TEST_UPGRADE_AND_DIE"); arg != "" {
		upgradeAndDie(arg)
	}
	os.Exit(m.Run())
}
