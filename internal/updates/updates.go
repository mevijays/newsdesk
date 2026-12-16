// Package updates tells the user when a newer NewsDesk release exists. It reads
// the latest release of core.UpdateRepo from the GitHub API, at most once a day,
// and never downloads or installs anything. It implements core.Updates.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"newsdesk/internal/core"
)

var _ core.Updates = (*Service)(nil)

const (
	// DefaultBaseURL is the GitHub API.
	DefaultBaseURL = "https://api.github.com"

	// Interval is the least time between two background checks. GitHub allows 60
	// requests an hour per IP address without sign-in, and a newsroom's computers
	// often share one address.
	Interval = 24 * time.Hour
	// maxJitter spreads computers that start at the same time over a few hours.
	maxJitter = 3 * time.Hour
	// maxWait caps a wait that GitHub asks for, and a next-check time that a
	// clock set back would push far into the future.
	maxWait      = 7 * 24 * time.Hour
	maxBody      = 1 << 20
	timeout      = 15 * time.Second
	maxRedirects = 3
	maxName      = 80
	maxETag      = 200
)

// ErrOff is returned by New when there is nothing to check: no repository was
// built in, or this is a development build ("dev" or a version ending in
// "-dev"), which never reports an update. Other pre-release builds such as
// 1.0.0-beta do check, and hear only of stable releases.
var ErrOff = errors.New("update check not available in this build")

var repoName = regexp.MustCompile(`^([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))/([A-Za-z0-9._-]{1,100})$`)

// Settings gives Settings.CheckUpdates; core.Store implements it.
type Settings interface {
	GetSettings(ctx context.Context) (core.Settings, error)
}

// State keeps core.UpdateState; *store.DB implements it.
type State interface {
	GetUpdateState(ctx context.Context) (core.UpdateState, error)
	SaveUpdateState(ctx context.Context, s core.UpdateState) error
}

// Deps is what a Service needs. Fields marked optional may be left out.
type Deps struct {
	Repo     string // "owner/name", core.UpdateRepo
	Current  string // the running version, core.Version
	Settings Settings
	State    State

	BaseURL   string            // optional, DefaultBaseURL; tests use a local server
	Transport http.RoundTripper // optional, a copy of http.DefaultTransport
	Log       *slog.Logger      // optional
	Now       func() time.Time  // optional
	// Jitter is added to every wait of Interval. Optional: random, up to 3 hours.
	Jitter func() time.Duration
}

// Service checks for updates. It is safe for concurrent use.
type Service struct {
	d           Deps
	owner, name string
	current     version
	endpoint    string
	base        *url.URL
	client      *http.Client
	firstWait   time.Duration // before Run's first check

	checking sync.Mutex // one request at a time
	mu       sync.Mutex // read-modify-write of the state
}

// New returns ErrOff when the build has no repository or is a development
// build, and another error when Repo or BaseURL is not valid.
func New(d Deps) (*Service, error) {
	if d.Repo == "" {
		return nil, ErrOff
	}
	if devBuild(d.Current) {
		return nil, ErrOff
	}
	current, ok := parseVersion(d.Current)
	if !ok {
		return nil, fmt.Errorf("version %q is not a semantic version", d.Current)
	}
	m := repoName.FindStringSubmatch(d.Repo)
	if m == nil || m[2] == "." || m[2] == ".." {
		return nil, fmt.Errorf("update repository %q is not owner/name", d.Repo)
	}
	if d.BaseURL == "" {
		d.BaseURL = DefaultBaseURL
	}
	base, err := url.Parse(strings.TrimRight(d.BaseURL, "/"))
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" || base.User != nil {
		return nil, fmt.Errorf("update API address %q is not valid", d.BaseURL)
	}
	if d.Transport == nil {
		d.Transport = http.DefaultTransport.(*http.Transport).Clone()
	}
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Jitter == nil {
		d.Jitter = func() time.Duration { return rand.N(maxJitter) }
	}
	s := &Service{
		d: d, owner: m[1], name: m[2], current: current, base: base,
		endpoint:  base.String() + "/repos/" + m[1] + "/" + m[2] + "/releases/latest",
		firstWait: time.Minute + rand.N(9*time.Minute),
	}
	s.client = &http.Client{
		Transport: d.Transport,
		Timeout:   timeout,
		// GitHub redirects a renamed repository within the API. Nothing else is followed.
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			if r.URL.Scheme != base.Scheme || r.URL.Host != base.Host {
				return errors.New("redirect to another host")
			}
			return nil
		},
	}
	return s, nil
}

func devBuild(v string) bool { return v == "" || v == "dev" || strings.HasSuffix(v, "-dev") }

// Status reads what is known; it makes no request.
func (s *Service) Status(ctx context.Context) (core.UpdateStatus, error) {
	settings, err := s.d.Settings.GetSettings(ctx)
	if err != nil {
		return core.UpdateStatus{}, err
	}
	st, err := s.d.State.GetUpdateState(ctx)
	if err != nil {
		return core.UpdateStatus{}, err
	}
	return s.status(st, settings.CheckUpdates), nil
}

func (s *Service) status(st core.UpdateState, enabled bool) core.UpdateStatus {
	out := core.UpdateStatus{Enabled: enabled, Current: s.d.Current, CheckedAt: st.CheckedAt}
	r := st.Release
	if !enabled || r == nil {
		return out
	}
	latest, ok := parseVersion(r.Version)
	if !ok || latest.compare(s.current) <= 0 {
		return out
	}
	out.Latest, out.Name, out.URL, out.PublishedAt = r.Version, r.Name, r.URL, r.PublishedAt
	if d, ok := parseVersion(st.Dismissed); ok && d.compare(latest) >= 0 {
		out.Dismissed = true
	}
	return out
}

// CheckNow asks GitHub at once, unless checking is turned off in Settings.
func (s *Service) CheckNow(ctx context.Context) (core.UpdateStatus, error) {
	settings, err := s.d.Settings.GetSettings(ctx)
	if err != nil {
		return core.UpdateStatus{}, err
	}
	if !settings.CheckUpdates {
		return s.Status(ctx)
	}
	st, err := s.check(ctx)
	if err != nil {
		return core.UpdateStatus{}, err
	}
	return s.status(st, true), nil
}

// Dismiss records "Not now" for v. The notice returns for a newer version only.
func (s *Service) Dismiss(ctx context.Context, v string) (core.UpdateStatus, error) {
	d, ok := parseVersion(v)
	if !ok || d.pre != "" {
		return core.UpdateStatus{}, fmt.Errorf("version %q: %w", v, core.ErrNotFound)
	}
	settings, err := s.d.Settings.GetSettings(ctx)
	if err != nil {
		return core.UpdateStatus{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.d.State.GetUpdateState(ctx)
	if err != nil {
		return core.UpdateStatus{}, err
	}
	// Never back: dismissing an older version than one already dismissed changes nothing.
	if old, ok := parseVersion(st.Dismissed); !ok || d.compare(old) > 0 {
		st.Dismissed = d.String()
		if err := s.d.State.SaveUpdateState(ctx, st); err != nil {
			return core.UpdateStatus{}, err
		}
	}
	return s.status(st, settings.CheckUpdates), nil
}

// Run checks in the background until ctx ends: a few minutes after the start,
// then whenever a day has passed since the last check, while Settings allow it.
func (s *Service) Run(ctx context.Context) {
	wait := s.firstWait
	for {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		wait = s.tick(ctx)
	}
}

// tick checks when a check is due and allowed. It returns how long to wait
// before looking again. Settings are read every hour, so turning the check on
// takes effect within an hour and off at once.
func (s *Service) tick(ctx context.Context) time.Duration {
	const again = time.Hour
	settings, err := s.d.Settings.GetSettings(ctx)
	if err != nil || !settings.CheckUpdates {
		return again
	}
	st, err := s.d.State.GetUpdateState(ctx)
	if err != nil {
		return again
	}
	now := s.d.Now()
	if st.NextAt != nil && now.Before(*st.NextAt) && st.NextAt.Sub(now) <= maxWait {
		return min(st.NextAt.Sub(now)+time.Second, again)
	}
	s.check(ctx)
	return again
}

// failure is a failed check. Reason is short, stable from day to day, and holds
// nothing about the user: it is logged when it differs from the last one.
type failure struct {
	reason  string
	err     error     // detail for the log, if any
	retryAt time.Time // asked for by GitHub, zero if not
}

func (f *failure) Error() string { return f.reason }

type answer struct {
	release     *core.UpdateRelease // nil when the latest release is not usable
	etag        string
	notModified bool
}

func (s *Service) check(ctx context.Context) (core.UpdateState, error) {
	s.checking.Lock()
	defer s.checking.Unlock()
	st, err := s.d.State.GetUpdateState(ctx)
	if err != nil {
		return st, err
	}
	a, err := s.fetch(ctx, st)
	if err != nil && ctx.Err() != nil {
		return st, ctx.Err() // stopping, or the page went away: not GitHub's fault
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	save := context.WithoutCancel(ctx)
	st, rerr := s.d.State.GetUpdateState(save) // Dismiss may have run meanwhile
	if rerr != nil {
		return st, rerr
	}
	now := s.d.Now()
	next := now.Add(Interval + s.d.Jitter())
	var f *failure
	if errors.As(err, &f) {
		if f.retryAt.After(next) && f.retryAt.Before(now.Add(maxWait)) {
			next = f.retryAt
		}
		if f.reason != st.Failure {
			args := []any{"reason", f.reason, "next", next.UTC().Format(time.RFC3339)}
			if f.err != nil {
				args = append(args, "err", f.err)
			}
			s.d.Log.Info("update check failed", args...)
		}
		st.Failure = f.reason
	}
	st.NextAt = &next
	if err == nil {
		st.Failure = ""
		st.CheckedAt = &now
		if !a.notModified {
			if a.release != nil && (st.Release == nil || st.Release.Version != a.release.Version) {
				s.d.Log.Info("update check", "latest", a.release.Version, "current", s.d.Current)
			}
			st.Release, st.ETag = a.release, a.etag
		}
	}
	if serr := s.d.State.SaveUpdateState(save, st); serr != nil {
		return st, serr
	}
	if err != nil {
		return st, fmt.Errorf("%w: %w", core.ErrOffline, err)
	}
	return st, nil
}

func (s *Service) fetch(ctx context.Context, st core.UpdateState) (answer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.endpoint, nil)
	if err != nil {
		return answer{}, &failure{reason: "request not made", err: err}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "NewsDesk/"+s.d.Current)
	if st.ETag != "" {
		req.Header.Set("If-None-Match", st.ETag)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return answer{}, &failure{reason: "no answer from GitHub", err: err}
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified:
		if st.ETag == "" {
			return answer{}, &failure{reason: "unexpected status 304"}
		}
		return answer{notModified: true}, nil
	default:
		io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10)) // lets the connection be reused
		f := &failure{reason: "status " + strconv.Itoa(res.StatusCode)}
		switch res.StatusCode {
		case http.StatusNotFound:
			f.reason += ": no release, or the repository is private"
		case http.StatusForbidden, http.StatusTooManyRequests:
			f.retryAt = retryAt(res.Header, s.d.Now())
			if !f.retryAt.IsZero() || res.StatusCode == http.StatusTooManyRequests {
				f.reason += ": rate limit"
			}
		}
		return answer{}, f
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return answer{}, &failure{reason: "answer cut off", err: err}
	}
	if len(body) > maxBody {
		return answer{}, &failure{reason: "answer too large"}
	}
	var r struct {
		TagName     string `json:"tag_name"`
		Name        string `json:"name"`
		HTMLURL     string `json:"html_url"`
		Draft       bool   `json:"draft"`
		Prerelease  bool   `json:"prerelease"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return answer{}, &failure{reason: "answer not understood"}
	}
	return answer{release: s.release(r.TagName, r.Name, r.HTMLURL, r.PublishedAt, r.Draft || r.Prerelease), etag: cleanETag(res.Header.Get("ETag"))}, nil
}

// release returns nil for drafts, pre-releases and tags that are not versions.
func (s *Service) release(tag, name, link, published string, notFinal bool) *core.UpdateRelease {
	v, ok := parseVersion(tag)
	if notFinal || !ok || v.pre != "" {
		return nil
	}
	r := &core.UpdateRelease{Version: v.String(), Name: cleanName(name), URL: s.releaseURL(link)}
	if t, err := time.Parse(time.RFC3339, published); err == nil && t.Year() >= 2000 && t.Year() < 10000 {
		t = t.UTC()
		r.PublishedAt = &t
	}
	return r
}

// releaseURL accepts only a release page of our own repository on github.com,
// so that a changed or hostile answer cannot send the user anywhere else.
func (s *Service) releaseURL(raw string) string {
	fallback := "https://github.com/" + s.owner + "/" + s.name + "/releases/latest"
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 500 || u.Scheme != "https" || u.Host != "github.com" || u.User != nil ||
		u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(raw, "\\\x00") {
		return fallback
	}
	prefix := strings.ToLower("/" + s.owner + "/" + s.name + "/releases/")
	if !strings.HasPrefix(strings.ToLower(u.Path), prefix) || len(u.Path) == len(prefix) {
		return fallback
	}
	for _, seg := range strings.Split(u.Path[len(prefix):], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fallback
		}
	}
	return u.String()
}

// cleanName keeps the release title as one line of plain text. Release notes
// are not used at all.
func cleanName(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
		case unicode.IsSpace(r):
			space = b.Len() > 0
		case unicode.IsGraphic(r):
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
		}
	}
	out := b.String()
	if utf8.RuneCountInString(out) > maxName {
		out = string([]rune(out)[:maxName-1]) + "…"
	}
	return out
}

func cleanETag(s string) string {
	if len(s) > maxETag {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7e {
			return ""
		}
	}
	return s
}

// retryAt reads when GitHub allows the next request: Retry-After, or the reset
// time of an exhausted rate limit. Zero when neither is given.
func retryAt(h http.Header, now time.Time) time.Time {
	if v := h.Get("Retry-After"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return now.Add(time.Duration(n) * time.Second)
		}
		if t, err := http.ParseTime(v); err == nil {
			return t
		}
	}
	if h.Get("X-RateLimit-Remaining") == "0" {
		if n, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil && n > 0 {
			return time.Unix(n, 0)
		}
	}
	return time.Time{}
}
