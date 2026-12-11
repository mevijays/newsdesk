package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/review"
)

// reviewWP adds revisions to the fake site.
type reviewWP struct {
	*fakeWP
	revisions []core.RemoteRevision
	down      bool
}

func (f *reviewWP) ListRevisions(context.Context, core.Credentials, int64) ([]core.RemoteRevision, error) {
	if f.down {
		return nil, fmt.Errorf("dial: %w", core.ErrOffline)
	}
	return f.revisions, nil
}

// countingReviews is the real service, with Refresh calls counted.
type countingReviews struct {
	core.Reviews
	mu        sync.Mutex
	refreshes []string
}

func (c *countingReviews) Refresh(profileID string) {
	c.mu.Lock()
	c.refreshes = append(c.refreshes, profileID)
	c.mu.Unlock()
}

type reviewEnv struct {
	*env
	site    *reviewWP
	reviews *countingReviews
}

// newReviewEnv is the story environment with approval switched on. ann (p1) may review.
func newReviewEnv(t *testing.T) *reviewEnv {
	e := newStoryEnv(t)
	e.secrets.m[core.ProfileSecret("p1")] = "goodpass"
	if _, err := e.db.PatchProfile(t.Context(), "p1", func(p *core.Profile) error {
		p.Status = core.ProfileConnected
		p.User.Capabilities = map[string]bool{"edit_posts": true, "publish_posts": true, "edit_others_posts": true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := &reviewEnv{env: e, site: &reviewWP{fakeWP: e.wp}}
	r.reviews = &countingReviews{Reviews: review.New(review.Deps{Store: e.db, Secrets: e.secrets, WordPress: r.site, Sync: e.sync})}
	e.h = New(Deps{Store: e.db, Secrets: e.secrets, WordPress: r.site, Sync: e.sync, Media: e.media, Reviews: r.reviews,
		Version: "1.2.3", Port: 47615, ControlSecret: testSecret, Now: func() time.Time { return e.now }})
	w := e.visit("/launch?t="+e.token(), nil)
	e.cookie = w.Result().Cookies()[0]
	return r
}

// waiting stores a story by someone else that waits for review on the site.
func (e *reviewEnv) waiting(id string, wpID int64) core.Post {
	e.t.Helper()
	p, err := e.db.SavePost(e.t.Context(), core.Post{ID: id, ProfileID: "p1", WPID: wpID, Title: "बजट", Content: "<p>x</p>",
		Status: core.StatusPending, RemoteStatus: core.StatusPending, AuthorID: 9, AuthorName: "Asha", SyncState: core.SyncSynced, CreatedAt: e.now})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func TestReviewRoutesNeedTheService(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"T"}`)
	e.fail("GET", "/api/posts/"+p.ID+"/notes", "", 404, "not_found")
	e.fail("POST", "/api/posts/"+p.ID+"/notes", `{"body":"x"}`, 404, "not_found")
	e.fail("POST", "/api/posts/"+p.ID+"/review", `{"revision":1,"approve":true,"status":"publish"}`, 404, "not_found")
	e.fail("GET", "/api/posts/"+p.ID+"/revisions", "", 404, "not_found")
}

func TestReviewDecisionValidation(t *testing.T) {
	e := newReviewEnv(t)
	p := e.waiting("s1", 41)
	path := "/api/posts/" + p.ID + "/review"
	rev := fmt.Sprint(p.Revision)
	long := strings.Repeat("न", 2001)
	for _, body := range []string{
		`{"approve":true,"status":"publish"}`,
		`{"revision":` + rev + `,"approve":false,"note":"  "}`,
		`{"revision":` + rev + `,"approve":false,"note":"x","status":"draft"}`,
		`{"revision":` + rev + `,"approve":true,"status":"draft"}`,
		`{"revision":` + rev + `,"approve":true,"status":"pending"}`,
		`{"revision":` + rev + `,"approve":true,"status":"future"}`,
		`{"revision":` + rev + `,"approve":true,"status":"publish","scheduledAt":"2027-01-01T10:00:00Z"}`,
		`{"revision":` + rev + `,"approve":true,"status":"future","scheduledAt":"0001-01-01T00:00:00Z"}`,
		`{"revision":` + rev + `,"approve":true,"status":"publish","note":"` + long + `"}`,
		`{"revision":` + rev + `,"approve":true,"status":"publish","extra":1}`,
	} {
		e.fail("POST", path, body, 400, "invalid")
	}
	if len(e.sync.submits) != 0 {
		t.Error("an invalid decision was sent")
	}
	e.fail("POST", path, `{"revision":`+rev+`9,"approve":true,"status":"publish"}`, 409, "stale")
	e.fail("POST", "/api/posts/none/review", `{"revision":1,"approve":true,"status":"publish"}`, 404, "not_found")
	draft := e.newPost("p1", `{"title":"Mine"}`)
	e.fail("POST", "/api/posts/"+draft.ID+"/review", fmt.Sprintf(`{"revision":%d,"approve":true,"status":"publish"}`, draft.Revision), 422, "not_pending")
}

func TestReviewApproveAndReturn(t *testing.T) {
	e := newReviewEnv(t)
	a := e.waiting("s1", 41)
	var got core.Post
	e.api("POST", "/api/posts/s1/review", fmt.Sprintf(`{"revision":%d,"approve":true,"status":"future","scheduledAt":"2027-01-01T10:00:00+05:30","note":"Nice"}`, a.Revision), 200, &got)
	if got.Status != core.StatusFuture || got.SyncState != core.SyncQueued || !got.ScheduledAt.Equal(time.Date(2027, 1, 1, 4, 30, 0, 0, time.UTC)) {
		t.Fatalf("approved: %+v", got)
	}
	b := e.waiting("s2", 42)
	e.api("POST", "/api/posts/s2/review", fmt.Sprintf(`{"revision":%d,"approve":false,"note":"Add the mayor's quote"}`, b.Revision), 200, &got)
	if got.Status != core.StatusDraft || e.sync.submits[1].Status != core.StatusDraft {
		t.Fatalf("returned: %+v", got)
	}
	var notes []core.ReviewNote
	e.api("GET", "/api/posts/s2/notes", "", 200, &notes)
	if len(notes) != 1 || notes[0].Kind != core.NoteReturned || notes[0].Body != "Add the mayor's quote" || notes[0].AuthorName != "Ann" {
		t.Errorf("notes %+v", notes)
	}
	// The site enforces it too; a refusal from the engine reaches the user as it is.
	c := e.waiting("s3", 43)
	e.sync.err = &core.IssueError{Issue: core.Issue{Code: core.IssueCannotPublish, Severity: "error", Title: "No", Detail: "You may not publish."}}
	e.fail("POST", "/api/posts/s3/review", fmt.Sprintf(`{"revision":%d,"approve":true,"status":"publish"}`, c.Revision), 422, core.IssueCannotPublish)
	e.sync.err = nil
	e.api("GET", "/api/posts/s3/notes", "", 200, &notes)
	if len(notes) != 0 {
		t.Errorf("a refused decision left a note: %+v", notes)
	}
}

func TestReviewNotes(t *testing.T) {
	e := newReviewEnv(t)
	e.waiting("s1", 41)
	w := e.do(e.apiRequest("GET", "/api/posts/s1/notes", ""))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty list: %d %s", w.Code, w.Body)
	}
	if len(e.reviews.refreshes) != 1 || e.reviews.refreshes[0] != "p1" {
		t.Errorf("opening the notes did not ask the site: %v", e.reviews.refreshes)
	}
	e.fail("GET", "/api/posts/s1/notes?x=1", "", 400, "invalid")
	e.fail("GET", "/api/posts/none/notes", "", 404, "not_found")
	e.fail("POST", "/api/posts/s1/notes", `{"body":"  "}`, 400, "invalid")
	e.fail("POST", "/api/posts/s1/notes", `{"body":"`+strings.Repeat("a", 2001)+`"}`, 400, "invalid")
	e.fail("POST", "/api/posts/s1/notes", `{"text":"x"}`, 400, "invalid")
	e.fail("POST", "/api/posts/none/notes", `{"body":"x"}`, 404, "not_found")
	var n core.ReviewNote
	e.api("POST", "/api/posts/s1/notes", `{"body":" फोटो बदल दी "}`, 201, &n)
	if n.Body != "फोटो बदल दी" || n.Kind != core.NoteNote || n.PostID != "s1" || n.ID == 0 {
		t.Errorf("note %+v", n)
	}
	var notes []core.ReviewNote
	e.api("GET", "/api/posts/s1/notes", "", 200, &notes)
	if len(notes) != 1 || notes[0].ID != n.ID {
		t.Errorf("notes %+v", notes)
	}
}

func TestReviewRevisions(t *testing.T) {
	e := newReviewEnv(t)
	local := e.newPost("p1", `{"title":"Only here"}`)
	e.fail("GET", "/api/posts/"+local.ID+"/revisions", "", 422, core.IssueNotSaved)
	e.waiting("s1", 41)
	w := e.do(e.apiRequest("GET", "/api/posts/s1/revisions", ""))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("no revisions: %d %s", w.Code, w.Body)
	}
	e.site.revisions = []core.RemoteRevision{{ID: 7, AuthorID: 9, Title: "बजट", Content: "<p>x</p>", Date: e.now}}
	var revs []core.RemoteRevision
	e.api("GET", "/api/posts/s1/revisions", "", 200, &revs)
	if len(revs) != 1 || revs[0].ID != 7 || revs[0].Title != "बजट" {
		t.Errorf("revisions %+v", revs)
	}
	raw, _ := json.Marshal(revs[0])
	for _, key := range []string{`"authorId"`, `"date"`, `"content"`, `"excerpt"`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("missing %s in %s", key, raw)
		}
	}
	e.site.down = true
	e.fail("GET", "/api/posts/s1/revisions", "", 503, "offline")
	e.fail("GET", "/api/posts/none/revisions", "", 404, "not_found")
}
