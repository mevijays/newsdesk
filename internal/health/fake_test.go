package health

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

// fakeWP is a site with posts, plugins and themes, and optionally the NewsDesk plugin.
type fakeWP struct {
	core.WordPress
	mu sync.Mutex

	posts     []core.PostFact
	refused   map[string]bool // statuses the account may not list
	names     map[int64]string
	cats      []core.Term
	plugins   []core.SiteComponent
	themes    []core.SiteComponent
	admin     bool
	version   string // what SiteVersion gives
	companion *core.CompanionSite
	users     []core.SiteUser
	usersErr  error
	offline   bool
	onPage    func(page int) // runs before a page of facts is answered

	factCalls, pageCalls, siteCalls int
}

var offlineErr = &core.IssueError{Issue: core.Issue{Code: core.IssueUnreachable, Severity: "error", Title: "The site did not answer"}, Err: core.ErrOffline}

func notPermitted() error {
	return &core.IssueError{Issue: core.Issue{Code: core.IssueNotPermitted, Severity: "warning", Title: "Your account may not see this"}}
}

func noCompanion() error {
	return &core.IssueError{Issue: core.Issue{Code: core.IssueNoCompanion, Severity: "warning", Title: "Needs the NewsDesk plugin"}}
}

func (f *fakeWP) down() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.offline {
		return offlineErr
	}
	return nil
}

func (f *fakeWP) PostFacts(_ context.Context, _ core.Credentials, q core.FactsQuery) ([]core.PostFact, int, error) {
	if err := f.down(); err != nil {
		return nil, 0, err
	}
	f.mu.Lock()
	f.factCalls++
	hook := f.onPage
	f.mu.Unlock()
	if hook != nil && q.PerPage > 1 {
		hook(q.Page)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if q.PerPage > 1 {
		f.pageCalls++
	}
	var match []core.PostFact
	for _, st := range q.Statuses {
		if f.refused[st] {
			return nil, 0, notPermitted()
		}
	}
	for _, p := range f.posts {
		if slices.Contains(q.Statuses, p.Status) && (q.After.IsZero() || p.Date.After(q.After)) && (q.Before.IsZero() || p.Date.Before(q.Before)) {
			match = append(match, p)
		}
	}
	slices.SortStableFunc(match, func(a, b core.PostFact) int { return b.Date.Compare(a.Date) })
	from := min((max(q.Page, 1)-1)*q.PerPage, len(match))
	to := min(from+q.PerPage, len(match))
	return slices.Clone(match[from:to]), len(match), nil
}

func (f *fakeWP) UserNames(_ context.Context, _ core.Credentials, ids []int64) (map[int64]string, error) {
	if err := f.down(); err != nil {
		return nil, err
	}
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.names[id]; ok {
			out[id] = n
		}
	}
	return out, nil
}

func (f *fakeWP) ListTerms(_ context.Context, _ core.Credentials, taxonomy string) ([]core.Term, error) {
	if err := f.down(); err != nil {
		return nil, err
	}
	return f.cats, nil
}

func (f *fakeWP) SiteVersion(context.Context, core.Credentials) (string, error) {
	if err := f.down(); err != nil {
		return "", err
	}
	if !f.admin {
		return "", nil
	}
	return f.version, nil
}

func (f *fakeWP) ListPlugins(context.Context, core.Credentials) ([]core.SiteComponent, error) {
	if err := f.down(); err != nil {
		return nil, err
	}
	if !f.admin {
		return nil, notPermitted()
	}
	return slices.Clone(f.plugins), nil
}

func (f *fakeWP) ListThemes(context.Context, core.Credentials) ([]core.SiteComponent, error) {
	if err := f.down(); err != nil {
		return nil, err
	}
	if !f.admin {
		return slices.DeleteFunc(slices.Clone(f.themes), func(c core.SiteComponent) bool { return !c.Active }), nil
	}
	return slices.Clone(f.themes), nil
}

func (f *fakeWP) CompanionSite(context.Context, core.Credentials) (core.CompanionSite, error) {
	if err := f.down(); err != nil {
		return core.CompanionSite{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.siteCalls++
	if f.companion == nil {
		return core.CompanionSite{}, noCompanion()
	}
	return *f.companion, nil
}

func (f *fakeWP) CompanionUsers(context.Context, core.Credentials) ([]core.SiteUser, error) {
	if err := f.down(); err != nil {
		return nil, err
	}
	if f.companion == nil {
		return nil, noCompanion()
	}
	return f.users, f.usersErr
}

type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSecrets) Set(_ context.Context, name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[name] = value
	return nil
}

func (s *memSecrets) Get(_ context.Context, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[name]
	if !ok {
		return "", core.ErrNotFound
	}
	return v, nil
}

func (s *memSecrets) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, name)
	return nil
}

// orgRequest is one call to the pretend wordpress.org.
type orgRequest struct {
	path string
	form url.Values
	ua   string
}

// fakeOrg answers like api.wordpress.org: akismet and twentytwentyfive have
// updates, hello-dolly and twentytwentyfour are current, anything else is unknown.
type fakeOrg struct {
	*httptest.Server
	mu       sync.Mutex
	requests []orgRequest
	broken   bool
}

func newFakeOrg(t *testing.T) *fakeOrg {
	o := &fakeOrg{}
	o.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		o.mu.Lock()
		o.requests = append(o.requests, orgRequest{r.URL.Path + "?" + r.URL.RawQuery, form, r.UserAgent()})
		broken := o.broken
		o.mu.Unlock()
		if broken {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		switch r.URL.Path {
		case "/core/version-check/1.7/":
			resp := "latest"
			if r.URL.Query().Get("version") < "7.2" {
				resp = "upgrade"
			}
			io.WriteString(w, `{"offers":[{"response":"`+resp+`","current":"7.2","version":"7.2"},{"response":"autoupdate","current":"6.8.9"}]}`)
		case "/plugins/update-check/1.1/", "/themes/update-check/1.1/":
			kind := "plugins"
			if r.URL.Path == "/themes/update-check/1.1/" {
				kind = "themes"
			}
			var in map[string]map[string]struct{ Version string }
			json.Unmarshal([]byte(form.Get(kind)), &in)
			updates, current := map[string]any{}, map[string]any{}
			for k := range in[kind] {
				switch k {
				case "akismet/akismet.php":
					updates[k] = map[string]string{"new_version": "5.7.2", "slug": "akismet"}
				case "twentytwentyfive":
					updates[k] = map[string]string{"new_version": "1.6"}
				case "hello-dolly/hello.php", "twentytwentyfour":
					current[k] = map[string]string{"new_version": in[kind][k].Version}
				}
			}
			out := map[string]any{kind: updates, "no_update": current, "translations": []string{}}
			if len(updates) == 0 {
				out[kind] = []string{} // as PHP sends an empty map
			}
			json.NewEncoder(w).Encode(out)
		case "/themes/info/1.2/":
			author := map[string]string{"twentytwentyfive": "the WordPress team", "twentytwentyfour": "the WordPress team"}[r.URL.Query().Get("request[slug]")]
			if author == "" {
				http.Error(w, `{"error":"Theme not found"}`, http.StatusNotFound)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"slug": r.URL.Query().Get("request[slug]"),
				"author": map[string]string{"user_nicename": "wordpressdotorg", "display_name": "WordPress.org", "author": author}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(o.Close)
	return o
}

func (o *fakeOrg) calls() []orgRequest {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.requests)
}

type world struct {
	t    *testing.T
	db   *store.DB
	wp   *fakeWP
	org  *fakeOrg
	svc  *Service
	prof core.Profile
	mu   sync.Mutex
	now  time.Time
}

var (
	editorCaps = map[string]bool{"edit_posts": true, "publish_posts": true, "edit_others_posts": true, "read_private_posts": true}
	authorCaps = map[string]bool{"edit_posts": true, "publish_posts": true, "upload_files": true}
)

func newWorld(t *testing.T, prof core.Profile) *world {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "newsdesk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if prof.ID == "" {
		prof.ID = "p1"
	}
	prof.SiteURL, prof.RestURL, prof.Status, prof.CreatedAt = "https://news.test", "https://news.test/wp-json/", core.ProfileConnected, time.Now()
	if prof.User.Username == "" {
		prof.User = core.RemoteUser{ID: 2, Username: "editor", Capabilities: editorCaps}
	}
	if err := db.SaveProfile(t.Context(), prof); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, db: db, prof: prof, now: time.Date(2026, 12, 11, 6, 0, 0, 0, time.UTC),
		wp: &fakeWP{refused: map[string]bool{}, names: map[int64]string{}}, org: newFakeOrg(t)}
	secrets := &memSecrets{m: map[string]string{core.ProfileSecret(prof.ID): "secret"}}
	w.svc = New(Deps{Store: db, Secrets: secrets, WordPress: w.wp, HTTP: w.org.Client(), OrgURL: w.org.URL,
		Now: w.clock, PagePause: time.Nanosecond})
	return w
}

func (w *world) clock() time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.now
}

func (w *world) advance(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
}

func (w *world) setOffline(off bool) {
	w.wp.mu.Lock()
	defer w.wp.mu.Unlock()
	w.wp.offline = off
}

func (w *world) checkOrg(on bool) {
	s, err := w.db.GetSettings(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	s.CheckWordPressOrg = on
	if err := w.db.SaveSettings(w.t.Context(), s); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) stats(days int, refresh bool) core.SiteStats {
	w.t.Helper()
	st, err := w.svc.Stats(w.t.Context(), w.prof.ID, days, refresh)
	if err != nil {
		w.t.Fatalf("stats: %v", err)
	}
	return st
}

func (w *world) site(refresh bool) core.SiteHealth {
	w.t.Helper()
	h, err := w.svc.Site(w.t.Context(), w.prof.ID, refresh)
	if err != nil {
		w.t.Fatalf("site: %v", err)
	}
	return h
}

func published(id int64, at string, author int64, cats ...int64) core.PostFact {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		panic(err)
	}
	return core.PostFact{ID: id, Status: core.StatusPublish, Date: t.UTC(), AuthorID: author, Categories: cats}
}

func codes(issues []core.Issue) []string {
	var out []string
	for _, i := range issues {
		out = append(out, i.Code)
	}
	return out
}

func issueTitled(issues []core.Issue, title string) *core.Issue {
	for i := range issues {
		if issues[i].Title == title {
			return &issues[i]
		}
	}
	return nil
}

func isOffline(err error) bool { return errors.Is(err, core.ErrOffline) }
