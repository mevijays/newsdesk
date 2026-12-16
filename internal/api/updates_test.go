package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"newsdesk/internal/core"
)

type fakeUpdates struct {
	status    core.UpdateStatus
	checks    int
	err       error
	dismissed []string
}

func (f *fakeUpdates) Status(context.Context) (core.UpdateStatus, error) { return f.status, nil }

func (f *fakeUpdates) CheckNow(context.Context) (core.UpdateStatus, error) {
	f.checks++
	if f.err != nil {
		return core.UpdateStatus{}, f.err
	}
	return f.status, nil
}

func (f *fakeUpdates) Dismiss(_ context.Context, v string) (core.UpdateStatus, error) {
	f.dismissed = append(f.dismissed, v)
	s := f.status
	s.Dismissed = true
	return s, nil
}

func (f *fakeUpdates) Run(context.Context) {}

// newUpdatesEnv is newEnv with an update service; nil leaves it out.
func newUpdatesEnv(t *testing.T, u core.Updates) *env {
	e := newEnv(t)
	e.h = New(Deps{
		Store: e.store, Secrets: e.secrets, WordPress: e.wp, Sync: e.sync, Media: e.media, Updates: u,
		Version: "1.2.3", Port: 47615, ControlSecret: testSecret, UI: fstest.MapFS{"index.html": {Data: []byte("UI")}},
		Now: func() time.Time { return e.now },
	})
	w := e.visit("/launch?t="+e.token(), nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("launch: %d", w.Code)
	}
	e.cookie = w.Result().Cookies()[0]
	return e
}

func TestUpdatesAbsent(t *testing.T) {
	e := newUpdatesEnv(t, nil)
	e.fail("GET", "/api/updates", "", 404, "not_found")
	e.fail("POST", "/api/updates/check", "", 404, "not_found")
	e.fail("POST", "/api/updates/dismiss", `{"version":"1.2.0"}`, 404, "not_found")
}

func TestUpdates(t *testing.T) {
	published := time.Date(2027, 2, 27, 10, 30, 0, 0, time.UTC)
	f := &fakeUpdates{status: core.UpdateStatus{Enabled: true, Current: "1.2.3", Latest: "1.3.0", Name: "NewsDesk 1.3",
		URL: "https://github.com/mevijays/newsdesk/releases/tag/v1.3.0", PublishedAt: &published}}
	e := newUpdatesEnv(t, f)
	w := e.do(e.apiRequest("GET", "/api/updates", ""))
	if w.Code != 200 || w.Body.String() != `{"enabled":true,"current":"1.2.3","latest":"1.3.0","name":"NewsDesk 1.3","url":"https://github.com/mevijays/newsdesk/releases/tag/v1.3.0","publishedAt":"2027-02-27T10:30:00Z","dismissed":false}` {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if f.checks != 0 {
		t.Fatal("reading the status asked GitHub")
	}

	// Check now: once a minute at most.
	var got core.UpdateStatus
	e.api("POST", "/api/updates/check", "", 200, &got)
	if got.Latest != "1.3.0" || f.checks != 1 {
		t.Fatalf("%+v %d", got, f.checks)
	}
	e.now = e.now.Add(59 * time.Second)
	e.fail("POST", "/api/updates/check", "", 429, "too_soon")
	if f.checks != 1 {
		t.Fatal("asked again within a minute")
	}
	e.now = e.now.Add(time.Second)
	e.api("POST", "/api/updates/check", "", 200, nil)
	// A clock set back does not lock the button.
	e.now = e.now.Add(-time.Hour)
	e.api("POST", "/api/updates/check", "", 200, nil)
	if f.checks != 3 {
		t.Fatal(f.checks)
	}

	// GitHub not reachable: a calm 503, nothing about the cause.
	e.now = e.now.Add(time.Minute)
	f.err = fmt.Errorf("%w: status 403: rate limit", core.ErrOffline)
	if e := e.fail("POST", "/api/updates/check", "", 503, "offline"); strings.Contains(e.Message, "403") {
		t.Fatal(e.Message)
	}
	f.err = nil

	// Turned off: refused before anything is asked.
	e.now = e.now.Add(time.Minute)
	e.api("PATCH", "/api/settings", `{"checkUpdates":false}`, 200, nil)
	if e.store.settings.CheckUpdates {
		t.Fatal("setting not saved")
	}
	e.fail("POST", "/api/updates/check", "", 409, "updates_off")
	if f.checks != 4 {
		t.Fatal(f.checks)
	}

	// Not now.
	e.api("POST", "/api/updates/dismiss", `{"version":"1.3.0"}`, 200, &got)
	if !got.Dismissed || len(f.dismissed) != 1 || f.dismissed[0] != "1.3.0" {
		t.Fatalf("%+v %v", got, f.dismissed)
	}
	for _, body := range []string{`{}`, `{"version":""}`, `{"version":"latest"}`, `{"version":"1.3.0-rc.1"}`, `{"version":"1"}`,
		`{"version":"1.3.0.1"}`, `{"version":" 1.3.0"}`, `{"version":1}`, `{"version":"1.3.0","x":1}`, `{"version":"` + strings.Repeat("1", 30) + `.0"}`} {
		e.fail("POST", "/api/updates/dismiss", body, 400, "invalid")
	}
	if len(f.dismissed) != 1 {
		t.Fatal(f.dismissed)
	}
}
