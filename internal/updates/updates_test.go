package updates

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// Every test talks to a local server. Nothing here reaches api.github.com.

type fakeStore struct {
	mu       sync.Mutex
	settings core.Settings
	state    core.UpdateState
	saves    int
}

func (f *fakeStore) GetSettings(context.Context) (core.Settings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.settings, nil
}

func (f *fakeStore) GetUpdateState(context.Context) (core.UpdateState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state, nil
}

func (f *fakeStore) SaveUpdateState(_ context.Context, s core.UpdateState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = s
	f.saves++
	return nil
}

func (f *fakeStore) setChecks(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings.CheckUpdates = on
}

type safeBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *safeBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// github is a pretend GitHub API. Handle answers each request; requests are counted.
type github struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	calls  int
	last   http.Header
	handle func(w http.ResponseWriter, r *http.Request)
}

func newGitHub(t *testing.T) *github {
	g := &github{t: t}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.calls++
		g.last = r.Header.Clone()
		h := g.handle
		g.mu.Unlock()
		if r.URL.Path != "/repos/mevijays/newsdesk/releases/latest" || r.Method != http.MethodGet {
			t.Errorf("request %s %s", r.Method, r.URL)
		}
		h(w, r)
	}))
	t.Cleanup(g.srv.Close)
	g.release(`{"tag_name":"v1.0.0"}`, `"e0"`)
	return g
}

func (g *github) set(h func(w http.ResponseWriter, r *http.Request)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.handle = h
}

// release answers with body and ETag, and with 304 when the client sends that ETag.
func (g *github) release(body, etag string) {
	g.set(func(w http.ResponseWriter, r *http.Request) {
		if etag != "" && r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if etag != "" {
			w.Header().Set("ETag", etag)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	})
}

func (g *github) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

func (g *github) header(name string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.last.Get(name)
}

type env struct {
	*Service
	gh    *github
	store *fakeStore
	log   *safeBuffer
	now   time.Time
	mu    sync.Mutex
}

func newTestEnv(t *testing.T, current string) *env {
	t.Helper()
	e := &env{gh: newGitHub(t), store: &fakeStore{settings: core.DefaultSettings()}, log: &safeBuffer{},
		now: time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)}
	s, err := New(Deps{
		Repo: "mevijays/newsdesk", Current: current, Settings: e.store, State: e.store, BaseURL: e.gh.srv.URL,
		Log:    slog.New(slog.NewTextHandler(e.log, nil)),
		Now:    e.clock,
		Jitter: func() time.Duration { return 30 * time.Minute },
	})
	if err != nil {
		t.Fatal(err)
	}
	e.Service = s
	return e
}

func (e *env) clock() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.now
}

func (e *env) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = e.now.Add(d)
}

func TestVersions(t *testing.T) {
	ordered := []string{"0.9.0", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1",
		"1.0.0", "1.0.1", "1.2.0", "1.9.0", "1.10.0", "1.10.2", "2.0.0", "10.0.0"}
	for i := range ordered {
		for j := range ordered {
			a, aok := parseVersion(ordered[i])
			b, bok := parseVersion(ordered[j])
			if !aok || !bok {
				t.Fatalf("%q or %q not parsed", ordered[i], ordered[j])
			}
			if got, want := a.compare(b), sign(i-j); got != want {
				t.Errorf("compare(%s, %s) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
	for in, want := range map[string]string{"v1.2.3": "1.2.3", "V1.2": "1.2.0", "1.2.3+build.5": "1.2.3", "v2.0.0-rc.1": "2.0.0-rc.1", "0.0.0": "0.0.0"} {
		if v, ok := parseVersion(in); !ok || v.String() != want {
			t.Errorf("%q: %v %v, want %s", in, v, ok, want)
		}
	}
	for _, in := range []string{"", "dev", "v", "1", "1.2.3.4", "1..2", "1.2.x", "1.2.3-", "1.2.3-a..b", "1.2.3-ü", "vv1.2.3", " 1.2.3", "1.2.3 ", "-1.2.3",
		"1.2.1234567890", "1.2.+3", strings.Repeat("1", 101)} {
		if v, ok := parseVersion(in); ok {
			t.Errorf("%q parsed as %v", in, v)
		}
	}
}

func TestNew(t *testing.T) {
	st := &fakeStore{}
	for _, c := range []struct{ repo, current string }{{"", "1.0.0"}, {"", "1.0.0-beta"}, {"o/n", "dev"}, {"o/n", "0.1.0-dev"}, {"o/n", "1.0.0-dev"}, {"o/n", ""}} {
		if _, err := New(Deps{Repo: c.repo, Current: c.current, Settings: st, State: st}); !errors.Is(err, ErrOff) {
			t.Errorf("%+v: %v, want ErrOff", c, err)
		}
	}
	for _, repo := range []string{"o", "o/n/x", "../n", "o/..", "o/.", "-o/n", "o/n?x", "o /n", "https://github.com/o/n"} {
		if _, err := New(Deps{Repo: repo, Current: "1.0.0", Settings: st, State: st}); err == nil || errors.Is(err, ErrOff) {
			t.Errorf("repo %q: %v", repo, err)
		}
	}
	// Pre-release builds other than -dev are real builds and check.
	for _, v := range []string{"1.0.0-beta", "1.0.0-beta.2", "1.0.0-rc.1", "v1.0.0-beta"} {
		if _, err := New(Deps{Repo: "o/n", Current: v, Settings: st, State: st}); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	if _, err := New(Deps{Repo: "o/n", Current: "nightly", Settings: st, State: st}); err == nil || errors.Is(err, ErrOff) {
		t.Errorf("version nightly: %v", err)
	}
	if _, err := New(Deps{Repo: "o/n", Current: "1.0.0", Settings: st, State: st, BaseURL: "ftp://x"}); err == nil {
		t.Error("ftp base accepted")
	}
	s, err := New(Deps{Repo: "mevijays/news.desk_2", Current: "v1.0.0", Settings: st, State: st})
	if err != nil || s.endpoint != "https://api.github.com/repos/mevijays/news.desk_2/releases/latest" {
		t.Fatal(s, err)
	}
}

func TestCheckFindsNewerRelease(t *testing.T) {
	e := newTestEnv(t, "1.9.0")
	e.gh.release(`{"tag_name":"v1.10.0","name":"  NewsDesk\n1.10 <b>bold</b>‮\u0000 `+strings.Repeat("x", 100)+`",
		"html_url":"https://github.com/mevijays/newsdesk/releases/tag/v1.10.0","draft":false,"prerelease":false,
		"published_at":"2027-02-27T10:30:00Z","body":"<script>alert(1)</script> **notes**"}`, `W/"abc"`)
	got, err := e.CheckNow(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Latest != "1.10.0" || got.Current != "1.9.0" || !got.Enabled || got.Dismissed ||
		got.URL != "https://github.com/mevijays/newsdesk/releases/tag/v1.10.0" ||
		got.PublishedAt == nil || !got.PublishedAt.Equal(time.Date(2027, 2, 27, 10, 30, 0, 0, time.UTC)) ||
		got.CheckedAt == nil || !got.CheckedAt.Equal(e.clock()) {
		t.Fatalf("%+v", got)
	}
	// One line of plain text; markup is only text and is shown escaped by the page.
	if !strings.HasPrefix(got.Name, "NewsDesk 1.10 <b>bold</b> xxx") || strings.ContainsAny(got.Name, "\n‮\x00") || len([]rune(got.Name)) != maxName {
		t.Errorf("name %q", got.Name)
	}
	if e.gh.header("Accept") != "application/vnd.github+json" || e.gh.header("User-Agent") != "NewsDesk/1.9.0" ||
		e.gh.header("If-None-Match") != "" || e.gh.header("Authorization") != "" || e.gh.header("Cookie") != "" {
		t.Errorf("headers %v", e.gh.last)
	}

	// The next check asks with the ETag, and "not changed" keeps what is known.
	e.advance(time.Hour)
	got, err = e.CheckNow(t.Context())
	if err != nil || e.gh.header("If-None-Match") != `W/"abc"` || got.Latest != "1.10.0" || !got.CheckedAt.Equal(e.clock()) {
		t.Fatalf("%+v %v %q", got, err, e.gh.header("If-None-Match"))
	}
	if e.gh.count() != 2 {
		t.Fatalf("%d requests", e.gh.count())
	}

	// Once this version runs, nothing is offered.
	e.Service.current, _ = parseVersion("1.10.0")
	if got, _ := e.Status(t.Context()); got.Latest != "" || got.URL != "" || got.PublishedAt != nil {
		t.Fatalf("same version offered: %+v", got)
	}
}

func TestNotOffered(t *testing.T) {
	for name, body := range map[string]string{
		"older":             `{"tag_name":"v1.4.9","html_url":"https://github.com/mevijays/newsdesk/releases/tag/v1.4.9"}`,
		"same":              `{"tag_name":"1.5.0"}`,
		"prerelease":        `{"tag_name":"v2.0.0","prerelease":true}`,
		"pre-release tag":   `{"tag_name":"v2.0.0-rc.1","prerelease":false}`,
		"draft":             `{"tag_name":"v2.0.0","draft":true}`,
		"not a version":     `{"tag_name":"nightly"}`,
		"no tag":            `{"name":"2.0.0"}`,
		"tag is not a text": `{"tag_name":200}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv(t, "1.5.0")
			e.gh.release(body, "")
			got, err := e.CheckNow(t.Context())
			if name == "tag is not a text" {
				if !errors.Is(err, core.ErrOffline) {
					t.Fatal(err)
				}
				return
			}
			if err != nil || got.Latest != "" || got.URL != "" || got.CheckedAt == nil {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}

// A beta build hears of the stable release, never of other pre-releases:
// /releases/latest leaves them out, and they are ignored if one comes anyway.
func TestBetaBuild(t *testing.T) {
	for _, c := range []struct {
		current, body, want string
	}{
		{"1.0.0-beta", `{"tag_name":"v1.0.0"}`, "1.0.0"},
		{"1.0.0-beta", `{"tag_name":"v1.0.1"}`, "1.0.1"},
		{"1.0.0-beta.2", `{"tag_name":"v1.0.0"}`, "1.0.0"},
		{"1.0.0-rc.1", `{"tag_name":"v1.0.0"}`, "1.0.0"},
		{"1.0.0-beta", `{"tag_name":"v1.0.0-beta"}`, ""},
		{"1.0.0-beta", `{"tag_name":"v1.0.0-beta.2","prerelease":true}`, ""},
		{"1.0.0-beta", `{"tag_name":"v1.0.0-rc.1","prerelease":false}`, ""},
		{"1.0.0-beta", `{"tag_name":"v1.0.0","draft":true}`, ""},
		{"1.0.0-beta", `{"tag_name":"v0.9.0"}`, ""},
		{"1.0.0", `{"tag_name":"v1.0.0"}`, ""},
	} {
		e := newTestEnv(t, c.current)
		e.gh.release(c.body, "")
		got, err := e.CheckNow(t.Context())
		if err != nil || got.Latest != c.want || got.Current != c.current {
			t.Errorf("%s with %s: %+v %v, want latest %q", c.current, c.body, got, err, c.want)
		}
		if e.gh.header("User-Agent") != "NewsDesk/"+c.current {
			t.Errorf("user agent %q", e.gh.header("User-Agent"))
		}
	}
	// A beta user dismisses 1.0.0; 1.0.1 brings the notice back.
	e := newTestEnv(t, "1.0.0-beta")
	e.gh.release(`{"tag_name":"v1.0.0"}`, "")
	e.CheckNow(t.Context())
	if got, _ := e.Dismiss(t.Context(), "1.0.0"); !got.Dismissed {
		t.Fatalf("%+v", got)
	}
	e.gh.release(`{"tag_name":"v1.0.1"}`, "")
	if got, _ := e.CheckNow(t.Context()); got.Dismissed || got.Latest != "1.0.1" {
		t.Fatalf("%+v", got)
	}
}

// Background checks: at most one a day plus jitter, never while turned off.
func TestOnceADay(t *testing.T) {
	e := newTestEnv(t, "1.0.0")
	ctx := t.Context()
	e.tick(ctx)
	if e.gh.count() != 1 {
		t.Fatalf("first check: %d requests", e.gh.count())
	}
	for _, d := range []time.Duration{time.Minute, time.Hour, 20 * time.Hour, 3*time.Hour + 28*time.Minute} { // 24h29m in all
		e.advance(d)
		if wait := e.tick(ctx); wait <= 0 || wait > time.Hour {
			t.Fatalf("wait %v", wait)
		}
		if e.gh.count() != 1 {
			t.Fatalf("after %v: %d requests", e.clock().Sub(time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)), e.gh.count())
		}
	}
	e.advance(time.Minute) // 24h + 30m of jitter
	e.tick(ctx)
	if e.gh.count() != 2 {
		t.Fatalf("a day later: %d requests", e.gh.count())
	}
	// A check now also counts as the day's check.
	e.advance(12 * time.Hour)
	if _, err := e.CheckNow(ctx); err != nil {
		t.Fatal(err)
	}
	e.advance(23 * time.Hour)
	e.tick(ctx)
	if e.gh.count() != 3 {
		t.Fatalf("after check now: %d requests", e.gh.count())
	}

	// Turned off: nothing at all, even when due, and Check now asks nobody.
	e.store.setChecks(false)
	for range 5 {
		e.advance(25 * time.Hour)
		e.tick(ctx)
	}
	got, err := e.CheckNow(ctx)
	if err != nil || got.Enabled || e.gh.count() != 3 {
		t.Fatalf("turned off: %+v %v, %d requests", got, err, e.gh.count())
	}
	e.store.setChecks(true)
	e.tick(ctx)
	if e.gh.count() != 4 {
		t.Fatalf("turned on again: %d requests", e.gh.count())
	}

	// A clock set back a year does not stop checks for a year.
	e.advance(-365 * 24 * time.Hour)
	e.tick(ctx)
	if e.gh.count() != 5 {
		t.Fatalf("clock set back: %d requests", e.gh.count())
	}
}

func TestFailuresAreQuiet(t *testing.T) {
	e := newTestEnv(t, "1.0.0")
	ctx := t.Context()
	e.gh.set(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	})
	for range 3 {
		if _, err := e.CheckNow(ctx); !errors.Is(err, core.ErrOffline) {
			t.Fatalf("404: %v", err)
		}
	}
	if n := strings.Count(e.log.String(), "update check failed"); n != 1 {
		t.Fatalf("logged %d times:\n%s", n, e.log)
	}
	if !strings.Contains(e.log.String(), "level=INFO") || !strings.Contains(e.log.String(), "private") {
		t.Fatal(e.log)
	}
	if st := e.store.state; st.NextAt == nil || !st.NextAt.Equal(e.clock().Add(24*time.Hour+30*time.Minute)) || st.CheckedAt != nil {
		t.Fatalf("%+v", st)
	}
	if got, err := e.Status(ctx); err != nil || got.Latest != "" {
		t.Fatalf("%+v %v", got, err)
	}

	// The rate limit: the reset time is respected when it is later than a day.
	reset := e.clock().Add(30 * time.Hour)
	e.gh.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", fmt.Sprint(reset.Unix()))
		http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
	})
	e.CheckNow(ctx)
	if st := e.store.state; !st.NextAt.Equal(reset) || !strings.Contains(st.Failure, "rate limit") {
		t.Fatalf("%+v", st)
	}
	e.advance(29 * time.Hour)
	e.tick(ctx)
	if e.gh.count() != 4 {
		t.Fatalf("asked before the reset: %d", e.gh.count())
	}
	// Retry-After in seconds, on 429.
	e.gh.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", fmt.Sprint(48*3600))
		w.WriteHeader(http.StatusTooManyRequests)
	})
	e.CheckNow(ctx)
	if st := e.store.state; !st.NextAt.Equal(e.clock().Add(48 * time.Hour)) {
		t.Fatalf("%+v", st)
	}
	// An absurd wait is not taken.
	e.gh.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", fmt.Sprint(365*24*3600))
		w.WriteHeader(http.StatusTooManyRequests)
	})
	e.CheckNow(ctx)
	if st := e.store.state; !st.NextAt.Equal(e.clock().Add(24*time.Hour + 30*time.Minute)) {
		t.Fatalf("%+v", st)
	}

	for name, h := range map[string]func(w http.ResponseWriter, r *http.Request){
		"answer not understood": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"tag_name":`) },
		"answer too large": func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"tag_name":"v9.0.0","name":"`+strings.Repeat("x", maxBody)+`"}`)
		},
		"status 500": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
	} {
		e.gh.set(h)
		if _, err := e.CheckNow(ctx); !errors.Is(err, core.ErrOffline) || e.store.state.Failure != name {
			t.Errorf("%s: %v %q", name, err, e.store.state.Failure)
		}
	}

	// A success clears the failure, so the next failure is logged again.
	e.gh.release(`{"tag_name":"v1.1.0"}`, "")
	if got, err := e.CheckNow(ctx); err != nil || got.Latest != "1.1.0" || e.store.state.Failure != "" {
		t.Fatalf("%+v %v", got, err)
	}

	// Offline: no server at all. What was known stays.
	e.gh.srv.Close()
	before := strings.Count(e.log.String(), "update check failed")
	got, err := e.CheckNow(ctx)
	if !errors.Is(err, core.ErrOffline) || e.store.state.Failure != "no answer from GitHub" || strings.Count(e.log.String(), "update check failed") != before+1 {
		t.Fatalf("%+v %v %q", got, err, e.store.state.Failure)
	}
	if got, _ := e.Status(ctx); got.Latest != "1.1.0" {
		t.Fatalf("offline lost the known release: %+v", got)
	}
	if strings.Contains(e.log.String(), "Authorization") {
		t.Fatal(e.log)
	}
}

// A page that goes away during Check now is not a failure of GitHub.
func TestCancelledCheckIsNotRecorded(t *testing.T) {
	e := newTestEnv(t, "1.0.0")
	ctx, cancel := context.WithCancel(t.Context())
	e.gh.set(func(w http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() })
	if _, err := e.CheckNow(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if e.store.saves != 0 || strings.Contains(e.log.String(), "failed") {
		t.Fatalf("%d saves, log %s", e.store.saves, e.log)
	}
}

func TestRedirects(t *testing.T) {
	e := newTestEnv(t, "1.0.0")
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed a redirect to another host")
		fmt.Fprint(w, `{"tag_name":"v9.0.0"}`)
	}))
	defer other.Close()
	e.gh.set(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	})
	if _, err := e.CheckNow(t.Context()); !errors.Is(err, core.ErrOffline) {
		t.Fatal(err)
	}

	// A renamed repository: GitHub redirects within its own API, which is followed.
	moved := false
	e.gh.set(func(w http.ResponseWriter, r *http.Request) {
		if !moved {
			moved = true
			http.Redirect(w, r, r.URL.Path+"?moved=1", http.StatusMovedPermanently)
			return
		}
		fmt.Fprint(w, `{"tag_name":"v1.2.0"}`)
	})
	if got, err := e.CheckNow(t.Context()); err != nil || got.Latest != "1.2.0" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestReleaseURL(t *testing.T) {
	e := newTestEnv(t, "1.0.0")
	const fallback = "https://github.com/mevijays/newsdesk/releases/latest"
	for in, want := range map[string]string{
		"https://github.com/mevijays/newsdesk/releases/tag/v1.2.0":     "https://github.com/mevijays/newsdesk/releases/tag/v1.2.0",
		"https://github.com/MeVijays/NewsDesk/releases/tag/v1.2.0":     "https://github.com/MeVijays/NewsDesk/releases/tag/v1.2.0",
		"https://github.com/mevijays/newsdesk/releases/tag/v1.2.0%2B1": "https://github.com/mevijays/newsdesk/releases/tag/v1.2.0%2B1",
		"": fallback,
		"http://github.com/mevijays/newsdesk/releases/tag/v1.2.0":     fallback,
		"https://github.com.evil.example/mevijays/newsdesk/releases/": fallback,
		"https://evil.example/mevijays/newsdesk/releases/tag/v1.2.0":  fallback,
		"https://github.com:8443/mevijays/newsdesk/releases/tag/v1":   fallback,
		"https://user@github.com/mevijays/newsdesk/releases/tag/v1":   fallback,
		"https://github.com/someone/else/releases/tag/v1.2.0":         fallback,
		"https://github.com/mevijays/newsdesk-evil/releases/tag/v1":   fallback,
		"https://github.com/mevijays/newsdesk/releases/":              fallback,
		"https://github.com/mevijays/newsdesk/releases/../../../x":    fallback,
		"https://github.com/mevijays/newsdesk/releases/%2e%2e/x":      fallback,
		"https://github.com/mevijays/newsdesk/releases/tag/v1?x=1":    fallback,
		"https://github.com/mevijays/newsdesk/releases/tag/v1#x":      fallback,
		"https://github.com/mevijays/newsdesk/archive/v1.zip":         fallback,
		"javascript:alert(1)":                            fallback,
		"//github.com/mevijays/newsdesk/releases/tag/v1": fallback,
	} {
		if got := e.releaseURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestDismiss(t *testing.T) {
	e := newTestEnv(t, "1.0.0")
	ctx := t.Context()
	e.gh.release(`{"tag_name":"v1.2.0"}`, "")
	e.CheckNow(ctx)
	got, err := e.Dismiss(ctx, "1.2.0")
	if err != nil || !got.Dismissed || got.Latest != "1.2.0" {
		t.Fatalf("%+v %v", got, err)
	}
	// An older version cannot bring back a dismissed one.
	if got, _ := e.Dismiss(ctx, "v1.1.0"); !got.Dismissed || e.store.state.Dismissed != "1.2.0" {
		t.Fatalf("%+v %q", got, e.store.state.Dismissed)
	}
	for _, bad := range []string{"", "latest", "1.3.0-rc.1", "1"} {
		if _, err := e.Dismiss(ctx, bad); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// A newer release brings the notice back.
	e.gh.release(`{"tag_name":"v1.3.0"}`, "")
	if got, _ := e.CheckNow(ctx); got.Dismissed || got.Latest != "1.3.0" {
		t.Fatalf("%+v", got)
	}
	// A check that runs while Not now is pressed keeps the dismissal.
	e.Dismiss(ctx, "1.3.0")
	e.CheckNow(ctx)
	if got, _ := e.Status(ctx); !got.Dismissed {
		t.Fatalf("%+v", got)
	}
	// Turned off: no notice, whatever is known.
	e.store.setChecks(false)
	if got, _ := e.Status(ctx); got.Latest != "" || got.Enabled {
		t.Fatalf("%+v", got)
	}
}

func TestRun(t *testing.T) {
	e := newTestEnv(t, "1.0.0")
	e.firstWait = time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for e.gh.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if e.gh.count() != 1 {
		t.Fatalf("%d requests", e.gh.count())
	}

	// Turned off before the start: Run asks nobody.
	e = newTestEnv(t, "1.0.0")
	e.store.setChecks(false)
	e.firstWait = time.Millisecond
	ctx, cancel = context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	e.Run(ctx)
	if e.gh.count() != 0 {
		t.Fatalf("turned off: %d requests", e.gh.count())
	}
}
