package api

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

type fakeHealth struct {
	mu      sync.Mutex
	err     error
	calls   []string // "site p1 true", "stats p1 7 false", "users p1"
	users   []core.SiteUser
	taken   time.Time
	partial bool
}

func (f *fakeHealth) note(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeHealth) Site(_ context.Context, id string, refresh bool) (core.SiteHealth, error) {
	f.note("site " + id + " " + map[bool]string{true: "refresh", false: "cached"}[refresh])
	return core.SiteHealth{TakenAt: f.taken, Source: "rest", WPVersion: "6.8", Issues: []core.Issue{}}, f.err
}

func (f *fakeHealth) Stats(_ context.Context, id string, days int, refresh bool) (core.SiteStats, error) {
	f.note("stats " + id + " " + map[int]string{7: "7", 30: "30", 90: "90"}[days] + " " + map[bool]string{true: "refresh", false: "cached"}[refresh])
	return core.SiteStats{TakenAt: f.taken, Days: days, Totals: map[string]int{"publish": 96}, Partial: f.partial}, f.err
}

func (f *fakeHealth) Users(_ context.Context, id string) ([]core.SiteUser, error) {
	f.note("users " + id)
	return f.users, f.err
}

// newHealthEnv is newEnv with the health service.
func newHealthEnv(t *testing.T, h core.Health) *env {
	e := newEnv(t)
	e.h = New(Deps{Store: e.store, Secrets: e.secrets, WordPress: e.wp, Sync: e.sync, Media: e.media, Health: h,
		Version: "1.2.3", Port: 47615, ControlSecret: testSecret, Now: func() time.Time { return e.now }})
	w := e.visit("/launch?t="+e.token(), nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("launch: %d", w.Code)
	}
	e.cookie = w.Result().Cookies()[0]
	return e
}

func TestHealthRoutes(t *testing.T) {
	f := &fakeHealth{taken: time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC)}
	e := newHealthEnv(t, f)
	e.addProfile()

	var h core.SiteHealth
	e.api("GET", "/api/profiles/p1/health", "", 200, &h)
	if h.WPVersion != "6.8" || !h.TakenAt.Equal(f.taken) {
		t.Errorf("health %+v", h)
	}
	e.api("GET", "/api/profiles/p1/health?refresh=1", "", 200, nil)

	var st core.SiteStats
	e.api("GET", "/api/profiles/p1/stats", "", 200, &st)
	if st.Days != 30 || st.Totals["publish"] != 96 {
		t.Errorf("stats %+v", st)
	}
	e.api("GET", "/api/profiles/p1/stats?days=7&refresh=1", "", 200, &st)
	e.api("GET", "/api/profiles/p1/stats?days=90", "", 200, &st)
	for _, bad := range []string{"0", "31", "x", "-7", "7.0"} {
		e.fail("GET", "/api/profiles/p1/stats?days="+bad, "", 400, "invalid")
	}

	var users []core.SiteUser
	e.api("GET", "/api/profiles/p1/users", "", 200, &users)
	if users == nil || len(users) != 0 {
		t.Errorf("no users must be an empty list, got %v", users)
	}
	want := []string{"site p1 cached", "site p1 refresh", "stats p1 30 cached", "stats p1 7 refresh", "stats p1 90 cached", "users p1"}
	if len(f.calls) != len(want) {
		t.Fatalf("calls %v", f.calls)
	}
	for i := range want {
		if f.calls[i] != want[i] {
			t.Errorf("call %d: %q, want %q", i, f.calls[i], want[i])
		}
	}
}

func TestHealthErrors(t *testing.T) {
	f := &fakeHealth{}
	e := newHealthEnv(t, f)

	f.err = &core.IssueError{Issue: core.Issue{Code: core.IssueUnreachable, Title: "The site did not answer"}, Err: core.ErrOffline}
	for _, path := range []string{"health", "stats", "users"} {
		e.fail("GET", "/api/profiles/p1/"+path, "", 503, "offline")
	}
	f.err = &core.IssueError{Issue: core.Issue{Code: core.IssueNoCompanion, Severity: "warning", Title: "Needs the plugin", Detail: "Install it."}}
	if got := e.fail("GET", "/api/profiles/p1/users", "", 422, core.IssueNoCompanion); got.Issue == nil || got.Message != "Install it." {
		t.Errorf("no companion: %+v", got)
	}
	f.err = core.ErrNotFound
	e.fail("GET", "/api/profiles/nobody/health", "", 404, "not_found")

	// Without the service the routes do not exist.
	e = newEnv(t)
	for _, path := range []string{"health", "stats", "users"} {
		e.fail("GET", "/api/profiles/p1/"+path, "", 404, "not_found")
	}
}
