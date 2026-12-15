package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

// The tests use the real store with fakes for the site and the sync engine.

var (
	editorCaps  = caps("edit_posts", "publish_posts", "edit_others_posts", "edit_published_posts", "upload_files")
	chiefCaps   = caps("edit_posts", "publish_posts", "edit_others_posts", "read") // a custom role: names do not matter
	authorCaps  = caps("edit_posts", "publish_posts", "edit_published_posts", "upload_files")
	writerCaps  = caps("edit_posts", "read")
	unknownCaps = map[string]bool{}
)

func caps(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}
	return m
}

// fakeSync queues a submit in the store, as the engine does, and counts calls.
type fakeSync struct {
	core.Syncer
	store   core.Store
	mu      sync.Mutex
	submits []core.SubmitRequest
	changed int
}

func (f *fakeSync) Submit(ctx context.Context, id string, r core.SubmitRequest) (core.Post, error) {
	f.mu.Lock()
	f.submits = append(f.submits, r)
	f.mu.Unlock()
	return f.store.QueuePost(ctx, id, r.Revision, func(p *core.Post) (core.OutboxItem, error) {
		p.Status, p.ScheduledAt, p.SyncState = r.Status, r.ScheduledAt, core.SyncQueued
		return core.OutboxItem{Action: "save_post", Payload: json.RawMessage(`{}`)}, nil
	})
}

func (f *fakeSync) Changed(string) {
	f.mu.Lock()
	f.changed++
	f.mu.Unlock()
}

// fakeSite is the WordPress client: revisions, and notes when plugin is set.
type fakeSite struct {
	core.WordPress
	mu        sync.Mutex
	plugin    bool
	down      bool
	revisions []core.RemoteRevision
	notes     []core.RemoteNote // on the site
	since     []time.Time       // asked for by ListNotes
	adds      int
	refuse    map[string]bool // note bodies the site refuses
	loseNext  bool            // the next AddNote is stored, but its answer is lost
	next      int64
	now       func() time.Time
}

func (f *fakeSite) ListRevisions(_ context.Context, c core.Credentials, postID int64) ([]core.RemoteRevision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, fmt.Errorf("dial: %w", core.ErrOffline)
	}
	if c.AppPassword != "secret" {
		return nil, errors.New("wrong password")
	}
	return f.revisions, nil
}

func (f *fakeSite) ListNotes(_ context.Context, _ core.Credentials, since time.Time) ([]core.RemoteNote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.since = append(f.since, since)
	if f.down {
		return nil, fmt.Errorf("dial: %w", core.ErrOffline)
	}
	if !f.plugin {
		return nil, &core.IssueError{Issue: core.Issue{Code: core.IssueNoCompanion, Title: "No plugin"}}
	}
	var out []core.RemoteNote
	for _, n := range f.notes {
		if n.Date.After(since) {
			out = append(out, n)
		}
	}
	return out, nil
}

func (f *fakeSite) AddNote(_ context.Context, _ core.Credentials, postID int64, kind, body string) (core.RemoteNote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.adds++
	switch {
	case f.down:
		return core.RemoteNote{}, fmt.Errorf("dial: %w", core.ErrOffline)
	case !f.plugin:
		return core.RemoteNote{}, &core.IssueError{Issue: core.Issue{Code: core.IssueNoCompanion, Title: "No plugin"}}
	case f.refuse[body]:
		return core.RemoteNote{}, &core.IssueError{Issue: core.Issue{Code: core.IssueNotPermitted, Title: "No"}}
	}
	f.next++
	n := core.RemoteNote{ID: 500 + f.next, PostID: postID, AuthorID: 3, Author: "Ravi", Kind: kind, Body: body, Date: f.now().Truncate(time.Millisecond)}
	f.notes = append(f.notes, n)
	if f.loseNext {
		f.loseNext = false
		return core.RemoteNote{}, fmt.Errorf("connection reset: %w", core.ErrOffline)
	}
	return n, nil
}

type fakeSecrets struct{ m map[string]string }

func (f *fakeSecrets) Set(_ context.Context, k, v string) error { f.m[k] = v; return nil }
func (f *fakeSecrets) Delete(_ context.Context, k string) error { delete(f.m, k); return nil }
func (f *fakeSecrets) Get(_ context.Context, k string) (string, error) {
	if v, ok := f.m[k]; ok {
		return v, nil
	}
	return "", core.ErrNotFound
}

type env struct {
	t    *testing.T
	db   *store.DB
	sync *fakeSync
	site *fakeSite
	svc  *Service
	log  *bytes.Buffer
	now  time.Time
	mu   sync.Mutex
}

// newEnv has profile "p" for Ravi (ID 3) with the given capabilities.
func newEnv(t *testing.T, userCaps map[string]bool) *env {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "newsdesk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &env{t: t, db: db, sync: &fakeSync{store: db}, site: &fakeSite{plugin: true, refuse: map[string]bool{}}, log: &bytes.Buffer{},
		now: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	prof := core.Profile{ID: "p", Label: "Desk", SiteURL: "https://news.example", RestURL: "https://news.example/wp-json/", HasCompanion: true,
		User: core.RemoteUser{ID: 3, Username: "ravi", DisplayName: "Ravi", Capabilities: userCaps}, Status: core.ProfileConnected, CreatedAt: e.now}
	if err := db.SaveProfile(t.Context(), prof); err != nil {
		t.Fatal(err)
	}
	e.site.now = e.clock
	e.svc = New(Deps{Store: db, Secrets: &fakeSecrets{m: map[string]string{core.ProfileSecret("p"): "secret"}}, WordPress: e.site, Sync: e.sync,
		Log: slog.New(slog.NewTextHandler(e.log, nil)), Now: e.clock})
	return e
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	e.now = e.now.Add(d)
	e.mu.Unlock()
}

// story stores a post as pulled from the site.
func (e *env) story(id string, wpID, author int64, status string) core.Post {
	e.t.Helper()
	remote := status
	state := core.SyncSynced
	if wpID == 0 {
		remote, state = "", core.SyncLocal
	}
	p, err := e.db.SavePost(e.t.Context(), core.Post{ID: id, ProfileID: "p", WPID: wpID, Title: "Budget " + id, Content: "<p>text</p>",
		Status: status, RemoteStatus: remote, AuthorID: author, AuthorName: "Asha", SyncState: state, CreatedAt: e.now})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) notes(postID string) []core.ReviewNote {
	e.t.Helper()
	n, err := e.svc.Notes(e.t.Context(), postID)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func wantIssue(t *testing.T, err error, code string) {
	t.Helper()
	ie, ok := errors.AsType[*core.IssueError](err)
	if !ok || ie.Issue.Code != code || ie.Issue.Title == "" || ie.Issue.Detail == "" || ie.Issue.Fix == "" {
		t.Fatalf("got %v, want a complete issue %s", err, code)
	}
}

func TestApprove(t *testing.T) {
	for name, c := range map[string]map[string]bool{"editor": editorCaps, "custom role": chiefCaps, "unknown": unknownCaps} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, c)
			p := e.story("s1", 41, 9, core.StatusPending)
			got, err := e.svc.Decide(t.Context(), p.ID, core.ReviewDecision{Revision: p.Revision, Approve: true, Status: core.StatusPublish, Note: "  Good. "})
			if err != nil || got.Status != core.StatusPublish || got.SyncState != core.SyncQueued {
				t.Fatalf("got %+v, %v", got, err)
			}
			if len(e.sync.submits) != 1 || e.sync.submits[0].Status != core.StatusPublish || e.sync.submits[0].Revision != p.Revision {
				t.Errorf("submits %+v", e.sync.submits)
			}
			n := e.notes(p.ID)
			if len(n) != 1 || n[0].Kind != core.NoteApproved || n[0].Body != "Good." || n[0].AuthorID != 3 || n[0].AuthorName != "Ravi" || n[0].RemoteID != 0 {
				t.Errorf("notes %+v", n)
			}
			// Once decided, the story is no longer waiting.
			_, err = e.svc.Decide(t.Context(), p.ID, core.ReviewDecision{Revision: got.Revision, Note: "No"})
			wantIssue(t, err, issueNotPending)
		})
	}
}

func TestApproveAndSchedule(t *testing.T) {
	e := newEnv(t, editorCaps)
	p := e.story("s1", 41, 9, core.StatusPending)
	at := e.now.Add(48 * time.Hour)
	for _, d := range []core.ReviewDecision{
		{Revision: p.Revision, Approve: true, Status: core.StatusFuture},
		{Revision: p.Revision, Approve: true, Status: core.StatusPublish, ScheduledAt: &at},
		{Revision: p.Revision, Approve: true, Status: core.StatusDraft},
	} {
		_, err := e.svc.Decide(t.Context(), p.ID, d)
		wantIssue(t, err, issueInvalid)
	}
	got, err := e.svc.Decide(t.Context(), p.ID, core.ReviewDecision{Revision: p.Revision, Approve: true, Status: core.StatusFuture, ScheduledAt: &at})
	if err != nil || got.Status != core.StatusFuture || !got.ScheduledAt.Equal(at) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if n := e.notes(p.ID); len(n) != 0 {
		t.Errorf("an approval without words left a note: %+v", n)
	}
}

func TestReturn(t *testing.T) {
	e := newEnv(t, editorCaps)
	p := e.story("s1", 41, 9, core.StatusPending)
	_, err := e.svc.Decide(t.Context(), p.ID, core.ReviewDecision{Revision: p.Revision, Note: "   "})
	wantIssue(t, err, issueInvalid)
	long := string(bytes.Repeat([]byte("अ"), MaxNote+1))
	_, err = e.svc.Decide(t.Context(), p.ID, core.ReviewDecision{Revision: p.Revision, Note: long})
	wantIssue(t, err, issueInvalid)
	if len(e.sync.submits) != 0 || len(e.notes(p.ID)) != 0 {
		t.Fatal("a refused decision changed something")
	}
	got, err := e.svc.Decide(t.Context(), p.ID, core.ReviewDecision{Revision: p.Revision, Note: "Quote the mayor, please. मेयर का बयान जोड़ें।"})
	if err != nil || got.Status != core.StatusDraft || e.sync.submits[0].Status != core.StatusDraft || e.sync.submits[0].ScheduledAt != nil {
		t.Fatalf("got %+v, %+v, %v", got, e.sync.submits, err)
	}
	if n := e.notes(p.ID); len(n) != 1 || n[0].Kind != core.NoteReturned || n[0].Body != "Quote the mayor, please. मेयर का बयान जोड़ें।" {
		t.Errorf("notes %+v", n)
	}
}

func TestDecideRefusals(t *testing.T) {
	approve := func(p core.Post) core.ReviewDecision {
		return core.ReviewDecision{Revision: p.Revision, Approve: true, Status: core.StatusPublish}
	}
	t.Run("stale", func(t *testing.T) {
		e := newEnv(t, editorCaps)
		p := e.story("s1", 41, 9, core.StatusPending)
		d := approve(p)
		d.Revision++
		if _, err := e.svc.Decide(t.Context(), p.ID, d); !errors.Is(err, core.ErrStale) {
			t.Fatalf("got %v", err)
		}
		if len(e.sync.submits) != 0 || len(e.notes(p.ID)) != 0 {
			t.Error("a stale decision was kept")
		}
	})
	t.Run("not waiting", func(t *testing.T) {
		e := newEnv(t, editorCaps)
		for _, p := range []core.Post{e.story("d", 41, 9, core.StatusDraft), e.story("pub", 42, 9, core.StatusPublish), e.story("local", 0, 9, core.StatusPending)} {
			_, err := e.svc.Decide(t.Context(), p.ID, approve(p))
			wantIssue(t, err, issueNotPending)
		}
		if _, err := e.svc.Decide(t.Context(), "none", core.ReviewDecision{Revision: 1, Approve: true, Status: core.StatusPublish}); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("missing story: %v", err)
		}
	})
	t.Run("author", func(t *testing.T) { // publish_posts without edit_others_posts
		e := newEnv(t, authorCaps)
		p := e.story("s1", 41, 9, core.StatusPending)
		_, err := e.svc.Decide(t.Context(), p.ID, approve(p))
		wantIssue(t, err, core.IssueNoWrite)
		_, err = e.svc.Decide(t.Context(), p.ID, core.ReviewDecision{Revision: p.Revision, Note: "No"})
		wantIssue(t, err, core.IssueNoWrite)
		// Their own story waiting for review is theirs to publish.
		own := e.story("own", 43, 3, core.StatusPending)
		if _, err := e.svc.Decide(t.Context(), own.ID, approve(own)); err != nil {
			t.Errorf("own story: %v", err)
		}
	})
	t.Run("writer", func(t *testing.T) {
		e := newEnv(t, writerCaps)
		p := e.story("s1", 41, 9, core.StatusPending)
		_, err := e.svc.Decide(t.Context(), p.ID, approve(p))
		wantIssue(t, err, core.IssueCannotPublish)
		if len(e.sync.submits) != 0 {
			t.Error("sent")
		}
	})
}

func TestAddNote(t *testing.T) {
	e := newEnv(t, writerCaps)
	p := e.story("s1", 41, 3, core.StatusPending)
	_, err := e.svc.AddNote(t.Context(), p.ID, " \n ")
	wantIssue(t, err, issueInvalid)
	if _, err := e.svc.AddNote(t.Context(), "none", "x"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("missing story: %v", err)
	}
	if _, err := e.svc.Notes(t.Context(), "none"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("missing story: %v", err)
	}
	if n := e.notes(p.ID); n == nil || len(n) != 0 {
		t.Errorf("no notes must be an empty list: %#v", n)
	}
	a, err := e.svc.AddNote(t.Context(), p.ID, " Photo credit added. ")
	e.advance(time.Minute)
	b, _ := e.svc.AddNote(t.Context(), p.ID, "kal tak final kar dunga")
	if err != nil || a.Body != "Photo credit added." || a.Kind != core.NoteNote || a.AuthorName != "Ravi" || !a.CreatedAt.Equal(e.now.Add(-time.Minute)) {
		t.Fatalf("got %+v, %v", a, err)
	}
	if n := e.notes(p.ID); len(n) != 2 || n[0].ID != a.ID || n[1].ID != b.ID {
		t.Errorf("oldest first: %+v", n)
	}
}

func TestRevisions(t *testing.T) {
	e := newEnv(t, editorCaps)
	local := e.story("local", 0, 3, core.StatusDraft)
	_, err := e.svc.Revisions(t.Context(), local.ID)
	wantIssue(t, err, core.IssueNotSaved)

	p := e.story("s1", 41, 9, core.StatusPending)
	if revs, err := e.svc.Revisions(t.Context(), p.ID); err != nil || revs == nil || len(revs) != 0 {
		t.Errorf("none: %#v, %v", revs, err)
	}
	e.site.revisions = []core.RemoteRevision{{ID: 2, AuthorID: 3}, {ID: 1, AuthorID: 9}}
	if revs, err := e.svc.Revisions(t.Context(), p.ID); err != nil || len(revs) != 2 || revs[0].ID != 2 {
		t.Errorf("got %+v, %v", revs, err)
	}
	e.site.down = true
	if _, err := e.svc.Revisions(t.Context(), p.ID); !errors.Is(err, core.ErrOffline) {
		t.Errorf("offline: %v", err)
	}
	if _, err := e.db.PatchProfile(t.Context(), "p", func(p *core.Profile) error { p.Status = core.ProfileNeedsReconnect; return nil }); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Revisions(t.Context(), p.ID)
	wantIssue(t, err, core.IssueBadCredentials)
}

func (e *env) round(fetch bool) {
	e.svc.round(e.t.Context(), "p", fetch)
}

func (e *env) unsent() []core.ReviewNote {
	e.t.Helper()
	n, err := e.db.UnsentReviewNotes(e.t.Context(), "p")
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestNotesTravel(t *testing.T) {
	e := newEnv(t, editorCaps)
	p := e.story("s1", 41, 9, core.StatusPending)
	other := e.story("s2", 42, 9, core.StatusPending)
	local := e.story("local", 0, 3, core.StatusDraft)
	at := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	e.site.notes = []core.RemoteNote{
		{ID: 1, PostID: 41, AuthorID: 9, Author: "Asha", Kind: core.NoteNote, Body: "Ready when you are", Date: at},
		{ID: 2, PostID: 777, AuthorID: 9, Body: "a story not on this computer", Date: at.Add(time.Minute)},
	}
	e.svc.AddNote(t.Context(), p.ID, "Checking the figures")
	e.svc.AddNote(t.Context(), local.ID, "Waits until the story is on the site")
	e.round(true)

	if n := e.notes(p.ID); len(n) != 2 || n[0].RemoteID == 0 || n[1].RemoteID == 0 || n[1].Body != "Ready when you are" && n[0].Body != "Ready when you are" {
		t.Errorf("merged and sent: %+v", n)
	}
	if u := e.unsent(); len(u) != 1 || u[0].PostID != local.ID {
		t.Errorf("unsent: %+v", u)
	}
	if e.sync.changed == 0 {
		t.Error("the UI was not told")
	}
	if len(e.site.since) != 1 || !e.site.since[0].Equal(e.now.Add(-firstFetch)) {
		t.Errorf("first fetch asks for the last 30 days: %v", e.site.since)
	}

	// The cursor is the newest note fetched, less an overlap; known notes are not added twice.
	e.site.notes = append(e.site.notes, core.RemoteNote{ID: 3, PostID: 42, AuthorID: 9, Author: "Asha", Kind: core.NoteNote, Body: "नई जानकारी", Date: at.Add(time.Hour)})
	e.round(true)
	if want := at.Add(time.Minute).Add(-overlap); !e.site.since[1].Equal(want) {
		t.Errorf("second fetch since %v, want %v", e.site.since[1], want)
	}
	if n := e.notes(other.ID); len(n) != 1 || n[0].Body != "नई जानकारी" {
		t.Errorf("other: %+v", n)
	}
	if n := e.notes(p.ID); len(n) != 2 {
		t.Errorf("no duplicates: %+v", n)
	}
	if e.site.adds != 1 {
		t.Errorf("sent %d times", e.site.adds)
	}
	if e.log.Len() != 0 {
		t.Errorf("log: %s", e.log)
	}
}

func TestLostAnswerIsNotSentTwice(t *testing.T) {
	e := newEnv(t, editorCaps)
	p := e.story("s1", 41, 9, core.StatusPending)
	e.svc.AddNote(t.Context(), p.ID, "Same words")
	e.site.loseNext = true
	e.round(true)
	if len(e.unsent()) != 1 || e.site.adds != 1 {
		t.Fatalf("the lost answer looked like success")
	}
	e.svc.AddNote(t.Context(), p.ID, "Same words") // written again on purpose
	e.round(true)
	if e.site.adds != 2 || len(e.site.notes) != 2 {
		t.Errorf("the first note was sent again: %d adds", e.site.adds)
	}
	n := e.notes(p.ID)
	if len(n) != 2 || n[0].RemoteID == 0 || n[1].RemoteID == 0 || n[0].RemoteID == n[1].RemoteID {
		t.Errorf("notes %+v", n)
	}
}

func TestWithoutCompanion(t *testing.T) {
	e := newEnv(t, editorCaps)
	e.site.plugin = false
	p := e.story("s1", 41, 9, core.StatusPending)
	e.svc.AddNote(t.Context(), p.ID, "Only here")
	e.round(true)
	asked := len(e.site.since) + e.site.adds
	prof, _ := e.db.GetProfile(t.Context(), "p")
	if prof.HasCompanion {
		t.Error("the profile still claims the plugin")
	}
	for range 3 {
		e.round(true)
		e.advance(time.Hour)
	}
	if len(e.site.since)+e.site.adds != asked {
		t.Errorf("asked again %d times", len(e.site.since)+e.site.adds-asked)
	}
	if len(e.unsent()) != 1 || e.log.Len() != 0 {
		t.Errorf("the note must stay, quietly: %v %s", e.unsent(), e.log)
	}
	// Installed later: found at the next check, and the note goes.
	e.site.plugin = true
	e.advance(recheckPlugin)
	e.round(true)
	prof, _ = e.db.GetProfile(t.Context(), "p")
	if len(e.unsent()) != 0 || !prof.HasCompanion {
		t.Errorf("after installing: unsent %v, profile %v", e.unsent(), prof.HasCompanion)
	}
}

func TestOfflineAndRefused(t *testing.T) {
	e := newEnv(t, editorCaps)
	p := e.story("s1", 41, 9, core.StatusPending)
	e.svc.AddNote(t.Context(), p.ID, "bad")
	e.svc.AddNote(t.Context(), p.ID, "good")
	e.site.down = true
	e.round(true)
	if len(e.unsent()) != 2 || e.log.Len() != 0 {
		t.Fatalf("offline: %v %s", e.unsent(), e.log)
	}
	e.site.down = false
	e.site.refuse["bad"] = true
	e.round(true)
	if u := e.unsent(); len(u) != 1 || u[0].Body != "bad" {
		t.Fatalf("a refused note held up the others: %+v", u)
	}
	e.round(false)
	e.advance(30 * time.Minute)
	e.round(false)
	if e.site.adds != 2 || bytes.Count(e.log.Bytes(), []byte("refused")) != 1 {
		t.Errorf("tried %d times; log %s", e.site.adds, e.log)
	}
	e.advance(31 * time.Minute)
	e.site.refuse["bad"] = false
	e.round(false)
	if len(e.unsent()) != 0 {
		t.Error("not tried again after an hour")
	}
}

func TestRunAndRefresh(t *testing.T) {
	e := newEnv(t, editorCaps)
	p := e.story("s1", 41, 9, core.StatusPending)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { e.svc.Run(ctx); close(done) }()
	waitFor(t, func() bool { e.site.mu.Lock(); defer e.site.mu.Unlock(); return len(e.site.since) == 1 })
	if _, err := e.svc.AddNote(t.Context(), p.ID, "sent soon"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(e.unsent()) == 0 })
	e.site.mu.Lock()
	fetches := len(e.site.since)
	e.site.mu.Unlock()
	if fetches != 1 {
		t.Errorf("a refresh soon after a fetch fetched again: %d", fetches)
	}
	e.advance(fetchGap)
	e.svc.Refresh("p")
	waitFor(t, func() bool { e.site.mu.Lock(); defer e.site.mu.Unlock(); return len(e.site.since) == 2 })
	cancel()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not return")
	}
}

// waitFor polls with a generous limit: this machine is often busy.
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !cond(); {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
