// Package api serves the local HTTP API of contracts/openapi.yaml and the
// embedded UI. It trusts no request: any website open in the user's browser can
// reach 127.0.0.1 too.
package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/media"
)

const (
	sessionCookie = "newsdesk_session"
	maxBody       = 1 << 20
	maxStory      = 8 << 20
)

// Deps is what the API needs. Fields marked optional may be left out.
type Deps struct {
	Store     core.Store
	Secrets   core.Secrets
	WordPress core.WordPress
	Sync      core.Syncer
	// Milestone 3 services. Optional: routes of a missing one answer 404.
	AI        core.AI
	Reviews   core.Reviews
	Health    core.Health
	Companion core.Companion
	// Milestone 4. Optional like the above.
	Links core.Links
	// Milestone 5. Optional: nil in builds without an update repository and in
	// development builds.
	Updates core.Updates
	Media   *media.Library
	UI      fs.FS // rooted at index.html

	Version       string
	Port          int    // the port of the 127.0.0.1 listener
	ControlSecret string // authorises /control

	Computer string // this computer's name, shown on the site for connections through the plugin

	Quit            func()                   // called at most once; must not block
	SetStartAtLogin func(enabled bool) error // optional
	// SecretLost reports that a Secrets error means the value is gone for good, as
	// opposed to a keychain that is only locked. Optional.
	SecretLost func(error) bool
	Log        *slog.Logger     // optional
	Now        func() time.Time // optional
}

type server struct {
	Deps
	host    string // "127.0.0.1:port", the only accepted Host
	origin  string
	session string // one value per run of the service
	quit    sync.Once

	// stories are held for reading by every API change of a story and for writing
	// by its removal, so that a restore or submit cannot slip in between. Sharded by ID.
	stories [64]sync.RWMutex
	seed    maphash.Seed
	// pictures orders checks that a picture exists with its removal.
	pictures sync.Mutex
	history  history

	// data serialises read-modify-write on profiles, their secrets and settings.
	// It is never held during network calls. Lock it before mu.
	data sync.Mutex

	mu          sync.Mutex // guards the fields below and every connection
	launches    map[string]time.Time
	connections map[string]*connection // by public ID
	callbacks   map[string]*connection // by secret state; removed on first use
	// updateCheckAt is the last Check now that reached the update service.
	updateCheckAt time.Time
}

// New returns the handler for the whole local server.
func New(d Deps) http.Handler {
	if d.ControlSecret == "" || d.Sync == nil || d.Media == nil {
		panic("api: ControlSecret, Sync or Media is missing")
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.SecretLost == nil {
		d.SecretLost = func(error) bool { return false }
	}
	host := "127.0.0.1:" + strconv.Itoa(d.Port)
	s := &server{
		Deps: d, host: host, origin: "http://" + host, session: rand.Text(),
		launches:    map[string]time.Time{},
		connections: map[string]*connection{},
		callbacks:   map[string]*connection{},
		seed:        maphash.MakeSeed(),
		history:     history{recent: map[string]time.Time{}},
	}

	// Two muxes, because "GET /api/profiles/connect/{id}" and "GET /api/profiles/{id}/posts"
	// overlap and the standard mux refuses such pairs.
	mux, connect := http.NewServeMux(), http.NewServeMux()
	for pattern, h := range s.handlers() {
		if strings.Contains(pattern, " /api/profiles/connect/") || pattern == "/api/profiles/connect/" {
			connect.HandleFunc(pattern, h)
		} else {
			mux.HandleFunc(pattern, h)
		}
	}
	return s.outer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/profiles/connect/") {
			connect.ServeHTTP(w, r)
		} else {
			mux.ServeHTTP(w, r)
		}
	}))
}

type apiRoute struct {
	h     handler
	limit int64 // of the body
}

// apiRoutes lists every /api route. Each gets the guard with its registration, so
// no path trick can reach a handler without it.
func (s *server) apiRoutes() map[string]apiRoute {
	routes := map[string]apiRoute{
		"POST /api/profiles/{id}/posts": {s.createPost, maxStory},
		"PATCH /api/posts/{id}":         {s.patchPost, maxStory},
		"POST /api/profiles/{id}/media": {s.addMedia, media.MaxUpload + 1},
		"POST /api/ai/review":           {s.aiReview, maxStory},
		"POST /api/ai/rewrite":          {s.aiRewrite, maxStory},
	}
	for pattern, h := range map[string]handler{
		"GET /api/bootstrap":                     s.bootstrap,
		"GET /api/profiles":                      s.listProfiles,
		"POST /api/profiles/check":               s.checkSite,
		"POST /api/profiles/connect":             s.startConnection,
		"POST /api/profiles/pair":                s.pairSite,
		"GET /api/profiles/connect/{id}":         s.getConnection,
		"DELETE /api/profiles/connect/{id}":      s.cancelConnection,
		"POST /api/profiles/connect/{id}/manual": s.manualConnection,
		"/api/profiles/connect/":                 noRoute,
		"PATCH /api/profiles/{id}":               s.patchProfile,
		"DELETE /api/profiles/{id}":              s.deleteProfile,
		"POST /api/profiles/{id}/activate":       s.activateProfile,
		"POST /api/profiles/{id}/refresh":        s.refreshProfile,
		"POST /api/profiles/{id}/test":           s.testProfile,

		"GET /api/profiles/{id}/posts":           s.listPosts,
		"GET /api/profiles/{id}/posts/counts":    s.countPosts,
		"GET /api/posts/{id}":                    s.getPost,
		"DELETE /api/posts/{id}":                 s.deletePost,
		"POST /api/posts/{id}/submit":            s.submitPost,
		"POST /api/posts/{id}/cancel":            s.cancelPost,
		"POST /api/posts/{id}/retry":             s.retryPost,
		"POST /api/posts/{id}/trash":             s.trashPost,
		"POST /api/posts/{id}/restore":           s.restorePost,
		"POST /api/posts/{id}/duplicate":         s.duplicatePost,
		"GET /api/posts/{id}/conflict":           s.getConflict,
		"POST /api/posts/{id}/conflict":          s.resolveConflict,
		"GET /api/posts/{id}/versions":           s.listVersions,
		"GET /api/posts/{id}/versions/{version}": s.getVersion,
		"GET /api/profiles/{id}/terms":           s.listTerms,

		"GET /api/profiles/{id}/sync":                      s.syncStatus,
		"POST /api/profiles/{id}/sync":                     s.syncNow,
		"GET /api/profiles/{id}/outbox":                    s.listOutbox,
		"GET /api/profiles/{id}/site-posts":                s.searchSitePosts,
		"POST /api/profiles/{id}/site-posts/{wpId}/import": s.importSitePost,

		"GET /api/profiles/{id}/media":                     s.listMedia,
		"GET /api/media/{id}":                              s.getMedia,
		"PATCH /api/media/{id}":                            s.patchMedia,
		"DELETE /api/media/{id}":                           s.deleteMedia,
		"GET /api/media/{id}/file":                         s.mediaFile,
		"POST /api/media/{id}/edit":                        s.editMedia,
		"GET /api/profiles/{id}/site-media":                s.searchSiteMedia,
		"POST /api/profiles/{id}/site-media/{wpId}/import": s.importSiteMedia,
		"GET /api/profiles/{id}/image":                     s.siteImage,

		// Milestone 3. Package H: ai.go
		"PUT /api/settings/ai-key":    s.setAIKey,
		"DELETE /api/settings/ai-key": s.deleteAIKey,
		"POST /api/ai/test":           s.aiTest,
		"GET /api/ai/usage":           s.aiUsage,
		// Package J: review.go
		"POST /api/posts/{id}/review":   s.reviewPost,
		"GET /api/posts/{id}/notes":     s.listNotes,
		"POST /api/posts/{id}/notes":    s.addNote,
		"GET /api/posts/{id}/revisions": s.listRevisions,
		// Package K: health.go
		"GET /api/profiles/{id}/health": s.siteHealth,
		"GET /api/profiles/{id}/stats":  s.siteStats,
		"GET /api/profiles/{id}/users":  s.siteUsers,
		// Package I: companion.go
		"GET /api/posts/{id}/lock":  s.getLock,
		"POST /api/posts/{id}/lock": s.takeLock,
		"GET /api/companion.zip":    s.companionZip,
		// Package M: links.go
		"POST /api/links/check": s.checkLinks,
		// Milestone 5: updates.go
		"GET /api/updates":          s.getUpdates,
		"POST /api/updates/check":   s.checkUpdates,
		"POST /api/updates/dismiss": s.dismissUpdate,

		"GET /api/settings":   s.getSettings,
		"PATCH /api/settings": s.patchSettings,
		"POST /api/app/quit":  s.quitApp,
		"/api/":               noRoute,
	} {
		routes[pattern] = apiRoute{h, maxBody}
	}
	return routes
}

// handlers returns every route of the server.
func (s *server) handlers() map[string]http.HandlerFunc {
	out := map[string]http.HandlerFunc{
		"GET /launch":                   s.launch,
		"GET /connect/callback/{state}": s.callback,
		"GET /connect/done/{id}":        s.connectDone,
		"/":                             s.ui,
	}
	for pattern, r := range s.apiRoutes() {
		out[pattern] = s.json(s.guardAPI, r.limit, r.h)
	}
	for pattern, h := range map[string]handler{
		"GET /control/ping":          s.ping,
		"POST /control/launch-token": s.launchToken,
		"POST /control/quit":         s.quitApp,
		"/control/":                  noRoute,
	} {
		out[pattern] = s.json(s.guardControl, maxBody, h)
	}
	return out
}

// outer applies to every request: logging, panics, security headers, Host.
func (s *server) outer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := s.Now()
		rec := &recorder{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				// Other panic values could hold user data; their type and the stack are enough.
				what := fmt.Sprintf("%T", v)
				if re, ok := v.(runtime.Error); ok {
					what = re.Error()
				}
				s.Log.Error("panic", "route", r.Pattern, "panic", what, "stack", string(debug.Stack()))
				if rec.status != 0 {
					panic(http.ErrAbortHandler) // too late for an error response
				}
				writeError(rec, errInternal)
			}
			// The route pattern, not the URL: paths and queries carry tokens and passwords.
			if (r.Method != http.MethodGet && r.Pattern != "PATCH /api/posts/{id}") || rec.status >= 400 { // typing saves every second
				s.Log.Info("request", "method", logMethod(r.Method), "route", r.Pattern, "status", rec.status, "ms", s.Now().Sub(start).Milliseconds())
			}
		}()

		h := rec.Header()
		h.Set("Content-Security-Policy", uiCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), microphone=()")
		// Not no-referrer: some browsers then send "Origin: null" on our own requests.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")

		// Checking Host defeats DNS rebinding, where a hostile name resolves to 127.0.0.1.
		if r.Host != s.host {
			page := (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
				!strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/control/")
			if page && strings.EqualFold(r.Host, "localhost"+strings.TrimPrefix(s.host, "127.0.0.1")) {
				h.Set("Referrer-Policy", "no-referrer")
				u := *r.URL
				u.Scheme, u.Host, u.User = "http", s.host, nil
				http.Redirect(rec, r, u.String(), http.StatusTemporaryRedirect)
				return
			}
			writeError(rec, &apiError{http.StatusForbidden, "bad_host", "Open NewsDesk at " + s.origin + ".", nil})
			return
		}
		next.ServeHTTP(rec, r)
	})
}

func logMethod(m string) string {
	switch m {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		return m
	}
	return "other" // free text from the client
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// guardAPI admits only requests made by our own page with a session.
func (s *server) guardAPI(r *http.Request) error {
	bad := &apiError{http.StatusForbidden, "bad_origin", "This request did not come from NewsDesk.", nil}
	for _, o := range r.Header.Values("Origin") {
		if o != s.origin {
			return bad
		}
	}
	// Covers plain GETs without Origin, also from other ports on 127.0.0.1, which count as same-site.
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return bad
	}
	// A custom header cannot be sent cross-origin without a preflight, which we never grant.
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-NewsDesk") != "1" {
		return bad
	}
	if !s.hasSession(r) {
		return &apiError{http.StatusUnauthorized, "session_required", "Open NewsDesk again to continue.", nil}
	}
	return nil
}

func (s *server) hasSession(r *http.Request) bool {
	// Any match counts: another program on 127.0.0.1 could add a cookie with the same name.
	ok := false
	for _, c := range r.CookiesNamed(sessionCookie) {
		ok = equal(c.Value, s.session) || ok
	}
	return ok
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// handler returns an error to send, or writes its own response.
type handler func(w http.ResponseWriter, r *http.Request) error

func (s *server) json(guard func(*http.Request) error, limit int64, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		err := guard(r)
		if err == nil {
			err = h(w, r)
		}
		if err == nil || errors.Is(err, context.Canceled) && r.Context().Err() != nil { // the page went away
			return
		}
		e := toAPIError(err)
		if e.status == http.StatusInternalServerError {
			s.Log.Error("request failed", "route", r.Pattern, "err", err)
		}
		writeError(w, e)
	}
}

func noRoute(http.ResponseWriter, *http.Request) error { return core.ErrNotFound }

type apiError struct {
	status  int
	code    string
	message string
	issue   *core.Issue
}

func (e *apiError) Error() string { return e.code + ": " + e.message }

var errInternal = &apiError{http.StatusInternalServerError, "internal", "Something went wrong in NewsDesk. The log has the details.", nil}

func invalid(message string) error {
	return &apiError{http.StatusBadRequest, "invalid", message, nil}
}

// refused is a 422 with an explained problem.
func refused(i core.Issue) error { return &core.IssueError{Issue: i} }

func toAPIError(err error) *apiError {
	var ae *apiError
	var ie *core.IssueError
	var issue *core.Issue
	if errors.As(err, &ie) {
		issue = &ie.Issue
	}
	switch {
	case errors.As(err, &ae):
		return ae
	case errors.Is(err, core.ErrOffline):
		return &apiError{http.StatusServiceUnavailable, "offline", "The site cannot be reached. Check the internet connection and try again.", issue}
	case issue != nil:
		return &apiError{http.StatusUnprocessableEntity, issue.Code, issueText(*issue), issue}
	case errors.Is(err, core.ErrNotFound):
		return &apiError{http.StatusNotFound, "not_found", "This item no longer exists.", nil}
	case errors.Is(err, core.ErrStale):
		return &apiError{http.StatusConflict, "stale", "This was changed somewhere else. Reload and try again.", nil}
	case errors.Is(err, core.ErrBusy):
		return &apiError{http.StatusConflict, "busy", "This story is being sent to the site right now. Try again in a moment.", nil}
	case errors.Is(err, core.ErrInUse):
		return &apiError{http.StatusConflict, "in_use", "A story still uses this picture. Remove it from the story first.", nil}
	}
	return errInternal
}

func issueText(i core.Issue) string {
	if i.Detail != "" {
		return i.Detail
	}
	return i.Title
}

func writeError(w http.ResponseWriter, e *apiError) {
	type body struct {
		Code    string      `json:"code"`
		Message string      `json:"message"`
		Issue   *core.Issue `json:"issue,omitempty"`
	}
	writeJSON(w, e.status, map[string]body{"error": {e.code, e.message, e.issue}})
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(b)
	return nil
}

// readJSON decodes exactly one JSON object with known fields.
func readJSON(r *http.Request, v any) error {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		return &apiError{http.StatusUnsupportedMediaType, "invalid", "The request must be JSON.", nil}
	}
	b, err := io.ReadAll(r.Body)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &apiError{http.StatusRequestEntityTooLarge, "invalid", "The request is too large.", nil}
	}
	if err != nil {
		return invalid("The request could not be read.")
	}
	if !bytes.HasPrefix(bytes.TrimLeft(b, " \t\r\n"), []byte("{")) {
		return invalid("The request must be a JSON object.")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return invalid("The request is not valid.") // the decoder's text can quote the body
	}
	if _, err := d.Token(); err != io.EOF {
		return invalid("The request must be a single JSON object.")
	}
	return nil
}

func (s *server) bootstrap(w http.ResponseWriter, r *http.Request) error {
	profiles, err := s.profiles(r.Context())
	if err != nil {
		return err
	}
	settings, err := s.Store.GetSettings(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"version": s.Version, "profiles": profiles, "settings": settings})
}

func (s *server) quitApp(w http.ResponseWriter, r *http.Request) error {
	w.WriteHeader(http.StatusAccepted)
	if s.Quit != nil {
		s.quit.Do(s.Quit)
	}
	return nil
}
