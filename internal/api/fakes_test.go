package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/media"
)

const testSecret = "control-secret"

var (
	errBoom = errors.New("boom: secret detail")
	errLost = errors.New("key lost")
)

// fakeStore implements the part of core.Store the API uses; the rest panics.
type fakeStore struct {
	core.Store
	mu       sync.Mutex
	profiles map[string]core.Profile
	settings core.Settings
	secrets  *fakeSecrets
	saveErr  error // SaveProfile
	setErr   error // SaveSettings
	panicOn  bool
}

func (f *fakeStore) ListProfiles(context.Context) ([]core.Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.panicOn {
		panic("secret detail")
	}
	ps := slices.Collect(maps.Values(f.profiles))
	slices.SortFunc(ps, func(a, b core.Profile) int { return strings.Compare(a.ID, b.ID) })
	return ps, nil
}

func (f *fakeStore) GetProfile(_ context.Context, id string) (core.Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.profiles[id]
	if !ok {
		return p, core.ErrNotFound
	}
	return p, nil
}

func (f *fakeStore) SaveProfile(_ context.Context, p core.Profile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr == nil {
		f.profiles[p.ID] = p
	}
	return f.saveErr
}

func (f *fakeStore) PatchProfile(_ context.Context, id string, change func(*core.Profile) error) (core.Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.profiles[id]
	if !ok {
		return p, core.ErrNotFound
	}
	if err := change(&p); err != nil {
		return core.Profile{}, err
	}
	if f.saveErr != nil {
		return core.Profile{}, f.saveErr
	}
	f.profiles[id] = p
	return p, nil
}

func (f *fakeStore) DeleteProfile(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.profiles[id]; !ok {
		return core.ErrNotFound
	}
	delete(f.profiles, id)
	if f.settings.ActiveProfileID == id {
		f.settings.ActiveProfileID = ""
	}
	return f.secrets.Delete(nil, core.ProfileSecret(id))
}

func (f *fakeStore) GetSettings(context.Context) (core.Settings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.settings
	s.AIKeySet = f.secrets.value(core.AISecret) != ""
	return s, nil
}

func (f *fakeStore) SaveSettings(_ context.Context, s core.Settings) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.setErr == nil {
		f.settings = s
	}
	return f.setErr
}

type fakeSecrets struct {
	mu     sync.Mutex
	m      map[string]string
	setErr error
	getErr error
	lost   bool // like a missing master key: nothing readable, Set refused until empty
}

func (f *fakeSecrets) value(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.m[name]
}

func (f *fakeSecrets) Set(_ context.Context, name, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lost && len(f.m) > 0 {
		return errLost
	}
	f.lost = false
	if f.setErr == nil {
		f.m[name] = value
	}
	return f.setErr
}

func (f *fakeSecrets) Get(_ context.Context, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.m[name]
	switch {
	case !ok:
		return "", core.ErrNotFound
	case f.lost:
		return "", errLost
	}
	return v, f.getErr
}

func (f *fakeSecrets) Delete(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.m, name)
	return nil
}

// fakeWP accepts the passwords in users.
type fakeWP struct {
	core.WordPress
	mu       sync.Mutex
	check    core.SiteCheck
	checkErr error
	users    map[string]core.RemoteUser // by password
	meErr    error
	onMe     func() // runs during verification
	revoked  []string
	revoke   func(context.Context) error
	callback string // last one given to AuthorizeURL
	blocked  bool   // ApprovalBlocked answers this
	probed   []string
	codes    map[string]pairing // by connection code
	pairErr  error
	computer string // last name given to Pair
	info     core.SiteCheck
}

// pairing is what a connection code leads to.
type pairing struct{ site, secret string }

func (f *fakeWP) CodeSite(code string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.codes[code]
	return p.site, ok
}

func (f *fakeWP) Pair(_ context.Context, code, computer string) (core.SiteCheck, core.Credentials, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.codes[code]
	if f.pairErr != nil || !ok {
		return core.SiteCheck{}, core.Credentials{}, cmp.Or(f.pairErr, error(&core.IssueError{Issue: core.Issue{Code: core.IssueBadCode, Title: "Bad code"}}))
	}
	delete(f.codes, code)
	f.computer = computer
	root := p.site + "/?newsdesk-gateway=/"
	return core.SiteCheck{OK: true, SiteURL: p.site, RestURL: root, SiteName: "Daily", Timezone: "Asia/Kolkata", HasCompanion: true, Issues: []core.Issue{}},
		core.Credentials{RestURL: root, AppPassword: p.secret}, nil
}

func (f *fakeWP) SiteInfo(context.Context, core.Credentials) (core.SiteCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.info, nil
}

func (f *fakeWP) TestConnection(context.Context, core.Credentials) ([]core.ConnectionCheck, error) {
	return []core.ConnectionCheck{{ID: "read", OK: true}}, nil
}

func (f *fakeWP) Check(context.Context, string) (core.SiteCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.check, f.checkErr
}

func (f *fakeWP) AuthorizeURL(c core.SiteCheck, name, id, callback string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callback = callback
	q := url.Values{"app_name": {name}, "app_id": {id}}
	if callback != "" {
		q.Set("success_url", callback)
	}
	return c.AuthorizeURL + "?" + q.Encode(), nil
}

func (f *fakeWP) ApprovalBlocked(_ context.Context, link, plain string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probed = append(f.probed, link, plain)
	return f.blocked
}

func (f *fakeWP) Me(_ context.Context, c core.Credentials) (core.RemoteUser, error) {
	f.mu.Lock()
	u, ok := f.users[c.AppPassword]
	err, hook := f.meErr, f.onMe
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if err == nil && (!ok || (!c.Plugin() && !strings.EqualFold(u.Username, c.Username))) {
		err = &core.IssueError{Issue: core.Issue{Code: core.IssueBadCredentials, Severity: "error", Title: "Wrong password", Detail: "WordPress refused it."}}
	}
	return u, err
}

func (f *fakeWP) SiteVersion(context.Context, core.Credentials) (string, error) { return "7.2", nil }

func (f *fakeWP) RevokeSelf(ctx context.Context, c core.Credentials) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, c.AppPassword)
	if f.revoke != nil {
		return f.revoke(ctx)
	}
	return nil
}

type env struct {
	t       *testing.T
	h       http.Handler
	db      core.Store // the real store in story tests
	sync    *fakeSync
	media   *media.Library
	dir     string
	store   *fakeStore
	secrets *fakeSecrets
	wp      *fakeWP
	log     *bytes.Buffer
	now     time.Time
	cookie  *http.Cookie
	quits   int
	login   []bool // calls to SetStartAtLogin
	loginEr error
}

const (
	testHost   = "127.0.0.1:47615"
	testOrigin = "http://" + testHost
)

// newEnv returns a server with a fake store and one open session.
func newEnv(t *testing.T) *env {
	return newEnvWith(t, nil)
}

// newEnvWith uses db as the store when it is not nil.
func newEnvWith(t *testing.T, db core.Store) *env {
	secrets := &fakeSecrets{m: map[string]string{}}
	e := &env{t: t, secrets: secrets, log: &bytes.Buffer{}, now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		store: &fakeStore{profiles: map[string]core.Profile{}, settings: core.DefaultSettings(), secrets: secrets},
		wp: &fakeWP{
			check: core.SiteCheck{OK: true, SiteURL: "https://news.example", RestURL: "https://news.example/wp-json/", SiteName: "Daily <News>",
				Timezone: "Europe/Paris", AuthorizeURL: "https://news.example/wp/wp-admin/authorize-application.php", AutoReturn: true},
			users: map[string]core.RemoteUser{
				"goodpass": {ID: 7, Username: "ann", Capabilities: map[string]bool{"edit_posts": true, "upload_files": true}},
				"newpass":  {ID: 7, Username: "ann", Capabilities: map[string]bool{"edit_posts": true, "upload_files": true}},
				"bobpass":  {ID: 8, Username: "bob", Capabilities: map[string]bool{"edit_posts": true}},
			},
		},
	}
	e.dir = t.TempDir()
	t.Setenv("NEWSDESK_HOME", e.dir) // nothing here may touch the real data folder
	var err error
	if e.media, err = media.Open(filepath.Join(e.dir, "media"), nil); err != nil {
		t.Fatal(err)
	}
	e.db = db
	if db == nil {
		db = e.store
	}
	e.sync = &fakeSync{store: db, changed: map[string]int{}}
	e.h = New(Deps{
		Store: db, Secrets: secrets, WordPress: e.wp, Sync: e.sync, Media: e.media, Version: "1.2.3", Port: 47615, ControlSecret: testSecret, Computer: "Desk 1",
		UI: fstest.MapFS{
			"index.html":       {Data: []byte("<!doctype html>UI")},
			"assets/app-1.js":  {Data: []byte("let a")},
			"assets/font.woff": {Data: []byte("font")},
			"favicon.svg":      {Data: []byte("<svg/>")},
			".gitkeep":         {},
		},
		Quit:            func() { e.quits++ },
		SetStartAtLogin: func(on bool) error { e.login = append(e.login, on); return e.loginEr },
		SecretLost:      func(err error) bool { return errors.Is(err, errLost) },
		Log:             slog.New(slog.NewTextHandler(e.log, nil)),
		Now:             func() time.Time { return e.now },
	})
	w := e.visit("/launch?t="+e.token(), nil)
	if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 {
		t.Fatalf("launch: %d", w.Code)
	}
	e.cookie = w.Result().Cookies()[0]
	return e
}

func (e *env) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func newRequest(method, target, body string) *http.Request {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = testHost
	return r
}

// visit is a page load.
func (e *env) visit(target string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := newRequest("GET", target, "")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	return e.do(r)
}

func (e *env) control(method, path string) *httptest.ResponseRecorder {
	r := newRequest(method, path, "")
	r.Header.Set("Authorization", "Bearer "+testSecret)
	return e.do(r)
}

func (e *env) token() string {
	var out struct{ Token string }
	json.Unmarshal(e.control("POST", "/control/launch-token").Body.Bytes(), &out)
	if out.Token == "" {
		e.t.Fatal("no launch token")
	}
	return out.Token
}

// apiRequest is what the UI sends.
func (e *env) apiRequest(method, path, body string) *http.Request {
	r := newRequest(method, path, body)
	r.AddCookie(e.cookie)
	r.Header.Set("Origin", testOrigin)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("X-NewsDesk", "1")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}

// api calls the API, checks the status and decodes the body into out.
func (e *env) api(method, path, body string, status int, out any) {
	e.t.Helper()
	w := e.do(e.apiRequest(method, path, body))
	if w.Code != status {
		e.t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body)
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			e.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body)
		}
	}
}

// fail is api for calls that must be refused; it returns the error.
func (e *env) fail(method, path, body string, status int, code string) errorBody {
	e.t.Helper()
	return wantError(e.t, e.do(e.apiRequest(method, path, body)), status, code)
}

type errorBody struct {
	Code, Message string
	Issue         *core.Issue
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) errorBody {
	t.Helper()
	var out struct{ Error errorBody }
	b, _ := io.ReadAll(w.Body)
	if err := json.Unmarshal(b, &out); err != nil || w.Code != status || out.Error.Code != code || out.Error.Message == "" {
		t.Fatalf("got %d %s, want %d %s", w.Code, b, status, code)
	}
	return out.Error
}

// addProfile stores a connected profile for ann.
func (e *env) addProfile() core.Profile {
	p := core.Profile{ID: "p1", Label: "Mine", Color: "red", SiteURL: "https://news.example", RestURL: "https://news.example/wp-json/",
		SiteName: "Old name", User: core.RemoteUser{ID: 7, Username: "ann"}, Status: core.ProfileConnected, CreatedAt: e.now.Add(-time.Hour)}
	e.store.profiles[p.ID] = p
	e.secrets.m[core.ProfileSecret(p.ID)] = "goodpass"
	return p
}
