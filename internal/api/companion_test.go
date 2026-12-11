package api

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/companion"
	"newsdesk/internal/core"
)

// What the fake site's companion plugin answers, per fakeWP; no entry means
// the site has no plugin.
var companionSites sync.Map // *fakeWP -> error (nil: the plugin answers)

func (f *fakeWP) CompanionSite(context.Context, core.Credentials) (core.CompanionSite, error) {
	v, ok := companionSites.Load(f)
	if !ok {
		return core.CompanionSite{}, &core.IssueError{Issue: core.Issue{Code: core.IssueNoCompanion, Title: "No plugin"}}
	}
	if err, _ := v.(error); err != nil {
		return core.CompanionSite{}, err
	}
	return core.CompanionSite{Version: "1.0.0", Features: []string{"notes", "lock"}}, nil
}

type fakeCompanion struct {
	mu    sync.Mutex
	calls []string
	lock  core.PostLock
	err   error
}

func (f *fakeCompanion) Lock(_ context.Context, id string) (core.PostLock, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "lock "+id)
	return f.lock, f.err
}

func (f *fakeCompanion) TakeLock(_ context.Context, id string) (core.PostLock, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "take "+id)
	return f.lock, f.err
}

func (f *fakeCompanion) Package() (string, []byte, error) {
	return companion.New(companion.Deps{}).Package()
}

func newCompanionEnv(t *testing.T, c core.Companion) *env {
	e := newEnv(t)
	e.h = New(Deps{Store: e.store, Secrets: e.secrets, WordPress: e.wp, Sync: e.sync, Media: e.media, Companion: c,
		Version: "1.2.3", Port: 47615, ControlSecret: testSecret, Now: func() time.Time { return e.now }})
	w := e.visit("/launch?t="+e.token(), nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("launch: %d", w.Code)
	}
	e.cookie = w.Result().Cookies()[0]
	return e
}

func TestLockRoutes(t *testing.T) {
	since := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	f := &fakeCompanion{lock: core.PostLock{Known: true, Held: true, UserID: 3, Name: "Ravi", Since: &since}}
	e := newCompanionEnv(t, f)
	var lock core.PostLock
	e.api("GET", "/api/posts/s1/lock", "", 200, &lock)
	if !lock.Held || lock.Name != "Ravi" || !lock.Since.Equal(since) {
		t.Errorf("%+v", lock)
	}
	e.api("POST", "/api/posts/s1/lock", "", 200, &lock)
	if len(f.calls) != 2 || f.calls[1] != "take s1" {
		t.Errorf("calls %v", f.calls)
	}
	f.err = &core.IssueError{Issue: core.Issue{Code: core.IssueNoCompanion, Severity: "warning", Title: "No plugin", Detail: "Install it."}}
	if got := e.fail("POST", "/api/posts/s1/lock", "", 422, core.IssueNoCompanion); got.Issue == nil {
		t.Errorf("%+v", got)
	}
	f.err = core.ErrNotFound
	e.fail("GET", "/api/posts/nope/lock", "", 404, "not_found")
	// Like every route, these need the session.
	r := newRequest("POST", "/api/posts/s1/lock", "")
	r.Host = testHost
	if w := e.do(r); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", w.Code)
	}
}

func TestCompanionZip(t *testing.T) {
	e := newCompanionEnv(t, &fakeCompanion{})
	w := e.do(e.apiRequest("GET", "/api/companion.zip", ""))
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" ||
		w.Header().Get("Content-Disposition") != `attachment; filename=newsdesk-companion.zip` {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	body := w.Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil || len(zr.File) < 5 {
		t.Fatalf("zip: %v", err)
	}
}

func TestCompanionRoutesWithoutService(t *testing.T) {
	e := newEnv(t)
	e.fail("GET", "/api/posts/s1/lock", "", 404, "not_found")
	e.fail("POST", "/api/posts/s1/lock", "", 404, "not_found")
	e.fail("GET", "/api/companion.zip", "", 404, "not_found")
}

func TestRefreshFindsCompanion(t *testing.T) {
	e := newEnv(t)
	t.Cleanup(func() { companionSites.Delete(e.wp) })
	e.addProfile()
	var p core.Profile
	e.api("POST", "/api/profiles/p1/refresh", "", 200, &p)
	if p.HasCompanion {
		t.Fatal("companion without the plugin")
	}
	// Installed on the site, even though the REST index does not list it.
	companionSites.Store(e.wp, nil)
	e.api("POST", "/api/profiles/p1/refresh", "", 200, &p)
	if !p.HasCompanion || e.wp.check.HasCompanion {
		t.Fatalf("plugin not found: %+v", p)
	}
	// An answer that says nothing either way keeps what the check found.
	companionSites.Store(e.wp, &core.IssueError{Issue: core.Issue{Code: core.IssueUnreachable}, Err: core.ErrOffline})
	e.wp.check.HasCompanion = true
	e.api("POST", "/api/profiles/p1/refresh", "", 200, &p)
	if !p.HasCompanion {
		t.Fatal("lost")
	}
	// Removed from the site.
	companionSites.Delete(e.wp)
	e.api("POST", "/api/profiles/p1/refresh", "", 200, &p)
	if p.HasCompanion {
		t.Fatal("still there")
	}
}
