package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"newsdesk/internal/core"
)

type fakeLinks struct {
	got      []string
	excluded int
	err      error
}

func (f *fakeLinks) ExcludePort(port int) { f.excluded = port }

func (f *fakeLinks) Check(_ context.Context, urls []string) ([]core.LinkCheck, error) {
	f.got = urls
	if f.err != nil {
		return nil, f.err
	}
	out := make([]core.LinkCheck, len(urls))
	for i, u := range urls {
		out[i] = core.LinkCheck{URL: u, OK: true, Status: 200}
	}
	return out, nil
}

// newLinksEnv is newEnv with a link checker; nil leaves it out.
func newLinksEnv(t *testing.T, l core.Links) *env {
	e := newEnv(t)
	e.h = New(Deps{
		Store: e.store, Secrets: e.secrets, WordPress: e.wp, Sync: e.sync, Media: e.media, Links: l,
		Version: "1.2.3", Port: 47615, ControlSecret: testSecret, UI: fstest.MapFS{"index.html": {Data: []byte("UI")}},
	})
	w := e.visit("/launch?t="+e.token(), nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("launch: %d", w.Code)
	}
	e.cookie = w.Result().Cookies()[0]
	return e
}

func TestCheckLinks(t *testing.T) {
	f := &fakeLinks{}
	e := newLinksEnv(t, f)
	var out []core.LinkCheck
	e.api("POST", "/api/links/check", `{"urls":["https://news.example/a","https://news.example/a"]}`, http.StatusOK, &out)
	if len(out) != 2 || !out[0].OK || len(f.got) != 2 || f.excluded != 47615 {
		t.Fatalf("%+v %v %d", out, f.got, f.excluded)
	}

	e.fail("POST", "/api/links/check", `{"urls":[]}`, http.StatusBadRequest, "invalid")
	e.fail("POST", "/api/links/check", `{}`, http.StatusBadRequest, "invalid")
	e.fail("POST", "/api/links/check", `{"links":["x"]}`, http.StatusBadRequest, "invalid")
	many := `"https://news.example/"` + strings.Repeat(`,"https://news.example/"`, core.MaxLinkCheck)
	e.fail("POST", "/api/links/check", `{"urls":[`+many+`]}`, http.StatusBadRequest, "invalid")

	f.err = fmt.Errorf("links: %w", core.ErrOffline)
	if msg := e.fail("POST", "/api/links/check", `{"urls":["https://news.example/"]}`, http.StatusServiceUnavailable, "offline").Message; !strings.Contains(msg, "not checked") {
		t.Errorf("offline message %q", msg)
	}
	// Only the UI may ask: a request without the session is refused before the checker sees it.
	f.got = nil
	r := newRequest("POST", "/api/links/check", `{"urls":["https://news.example/"]}`)
	r.Header.Set("Content-Type", "application/json")
	if w := e.do(r); w.Code < 400 || f.got != nil {
		t.Errorf("without a session: %d", w.Code)
	}
}

func TestCheckLinksMissing(t *testing.T) {
	e := newLinksEnv(t, nil)
	e.fail("POST", "/api/links/check", `{"urls":["https://news.example/"]}`, http.StatusNotFound, "not_found")
}
