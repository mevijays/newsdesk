// Package health reads site statistics and site software for the dashboard and
// the site health screen, and keeps the last copy of each for offline use.
package health

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"newsdesk/internal/core"
)

var _ core.Health = (*Service)(nil)

const (
	healthMaxAge = time.Hour
	// Statistics go stale sooner: a newsroom publishes all day, and the dashboard
	// is the first screen. Refresh reads them at once.
	statsMaxAge = 15 * time.Minute

	defaultMaxFacts  = 3000
	defaultPagePause = 200 * time.Millisecond // between pages, as the sync engine does
	defaultOrgURL    = "https://api.wordpress.org"
)

// Deps are the service's collaborators. HTTP, Log and Now are optional.
type Deps struct {
	Store     core.Store
	Secrets   core.Secrets
	WordPress core.WordPress
	// HTTP reaches api.wordpress.org when Settings.CheckWordPressOrg is on.
	HTTP *http.Client
	Log  *slog.Logger
	Now  func() time.Time

	// For tests. Zero values mean the defaults above.
	OrgURL    string
	MaxFacts  int
	PagePause time.Duration
}

// Service implements core.Health.
type Service struct {
	d Deps

	mu    sync.Mutex
	locks map[string]chan struct{} // one read of the site per profile and kind
	reads map[string]uint64        // finished reads per profile and kind

	queued func() // for tests: a request is about to wait for its turn
}

// New returns the service.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 20 * time.Second}
	}
	if d.OrgURL == "" {
		d.OrgURL = defaultOrgURL
	}
	if d.MaxFacts <= 0 {
		d.MaxFacts = defaultMaxFacts
	}
	if d.PagePause == 0 {
		d.PagePause = defaultPagePause
	}
	return &Service{d: d, locks: map[string]chan struct{}{}, reads: map[string]uint64{}}
}

// ValidDays reports whether Stats accepts the period.
func ValidDays(days int) bool { return days == 7 || days == 30 || days == 90 }

// Site implements core.Health.
func (s *Service) Site(ctx context.Context, profileID string, refresh bool) (core.SiteHealth, error) {
	var out core.SiteHealth
	err := s.cached(ctx, profileID, "health", refresh, healthMaxAge, &out, func(ctx context.Context, p core.Profile, c core.Credentials) (any, error) {
		h, err := s.readHealth(ctx, p, c)
		return &h, err
	})
	return out, err
}

// Stats implements core.Health.
func (s *Service) Stats(ctx context.Context, profileID string, days int, refresh bool) (core.SiteStats, error) {
	if !ValidDays(days) {
		return core.SiteStats{}, fmt.Errorf("statistics cover 7, 30 or 90 days, not %d", days)
	}
	var out core.SiteStats
	err := s.cached(ctx, profileID, fmt.Sprintf("stats:%d", days), refresh, statsMaxAge, &out, func(ctx context.Context, p core.Profile, c core.Credentials) (any, error) {
		st, err := s.readStats(ctx, p, c, days)
		return &st, err
	})
	return out, err
}

// Users implements core.Health. Nothing is stored: who is signed in is only
// worth knowing now.
func (s *Service) Users(ctx context.Context, profileID string) ([]core.SiteUser, error) {
	_, cred, err := s.account(ctx, profileID)
	if err != nil {
		return nil, err
	}
	users, err := s.d.WordPress.CompanionUsers(ctx, cred)
	if errors.Is(err, errors.ErrUnsupported) { // the client cannot talk to the plugin yet
		err = &core.IssueError{Issue: issueNoUsers(), Err: err}
	}
	if err != nil {
		return nil, err
	}
	if users == nil {
		users = []core.SiteUser{}
	}
	return users, nil
}

// cached fills out, a *core.SiteHealth or *core.SiteStats, with the stored copy
// when it is fresh, else reads the site. When the site cannot be read it gives
// the stored copy with the reason first among its issues, or the error.
func (s *Service) cached(ctx context.Context, profileID, kind string, refresh bool, maxAge time.Duration, out any,
	read func(context.Context, core.Profile, core.Credentials) (any, error)) error {
	key := profileID + "\x00" + kind
	s.mu.Lock()
	before := s.reads[key]
	s.mu.Unlock()
	if s.queued != nil {
		s.queued()
	}
	unlock, err := s.lock(ctx, key)
	if err != nil {
		return err
	}
	defer unlock()

	taken, have, err := s.snapshot(ctx, profileID, kind, out)
	if err != nil {
		return err
	}
	s.mu.Lock()
	justRead := s.reads[key] != before // by a request that was already running
	s.mu.Unlock()
	if have && (justRead || !refresh && s.d.Now().Sub(taken) < maxAge) {
		return nil
	}

	prof, cred, err := s.account(ctx, profileID)
	var fresh any
	if err == nil {
		fresh, err = read(ctx, prof, cred)
	}
	if err != nil {
		if errors.Is(err, core.ErrNotFound) || ctx.Err() != nil || !have {
			return err
		}
		s.d.Log.Info("site data not read; showing the stored copy", "profile", profileID, "kind", kind, "err", err)
		note(out, staleIssue(err))
		return nil
	}
	data, err := json.Marshal(withoutUsers(fresh))
	if err != nil {
		return err
	}
	if err := s.d.Store.SaveSnapshot(ctx, profileID, core.Snapshot{Kind: kind, Data: data, TakenAt: takenAt(fresh)}); err != nil {
		return err
	}
	s.mu.Lock()
	s.reads[key]++
	s.mu.Unlock()
	return copyInto(fresh, out)
}

// snapshot loads the stored copy into out and returns when it was taken.
func (s *Service) snapshot(ctx context.Context, profileID, kind string, out any) (time.Time, bool, error) {
	snap, err := s.d.Store.GetSnapshot(ctx, profileID, kind)
	if errors.Is(err, core.ErrNotFound) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	if err := json.Unmarshal(snap.Data, out); err != nil {
		s.d.Log.Warn("stored site data not readable", "profile", profileID, "kind", kind, "err", err)
		return time.Time{}, false, nil
	}
	return snap.TakenAt, true, nil
}

func (s *Service) lock(ctx context.Context, key string) (func(), error) {
	s.mu.Lock()
	ch, ok := s.locks[key]
	if !ok {
		ch = make(chan struct{}, 1)
		s.locks[key] = ch
	}
	s.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// account returns the profile and its credentials, as the sync engine does.
func (s *Service) account(ctx context.Context, profileID string) (core.Profile, core.Credentials, error) {
	p, err := s.d.Store.GetProfile(ctx, profileID)
	if err != nil {
		return p, core.Credentials{}, err
	}
	if p.Status != core.ProfileConnected {
		return p, core.Credentials{}, &core.IssueError{Issue: issueReconnect()}
	}
	password, err := s.d.Secrets.Get(ctx, core.ProfileSecret(p.ID))
	if errors.Is(err, core.ErrNotFound) {
		return p, core.Credentials{}, &core.IssueError{Issue: issueReconnect(), Err: err}
	}
	if err != nil {
		return p, core.Credentials{}, err
	}
	return p, core.Credentials{RestURL: p.RestURL, Username: p.User.Username, AppPassword: password}, nil
}

func takenAt(v any) time.Time {
	switch v := v.(type) {
	case *core.SiteHealth:
		return v.TakenAt
	case *core.SiteStats:
		return v.TakenAt
	}
	return time.Time{}
}

// withoutUsers drops who is signed in from what is stored.
func withoutUsers(v any) any {
	if h, ok := v.(*core.SiteHealth); ok {
		c := *h
		c.Users = nil
		return &c
	}
	return v
}

func copyInto(from any, to any) error {
	switch f := from.(type) {
	case *core.SiteHealth:
		*to.(*core.SiteHealth) = *f
	case *core.SiteStats:
		*to.(*core.SiteStats) = *f
	default:
		return fmt.Errorf("health: unexpected %T", from)
	}
	return nil
}

func note(v any, i core.Issue) {
	switch v := v.(type) {
	case *core.SiteHealth:
		v.Issues = append([]core.Issue{i}, v.Issues...)
	case *core.SiteStats:
		v.Issues = append([]core.Issue{i}, v.Issues...)
	}
}

// issueOf returns the explanation inside err, if any.
func issueOf(err error) (core.Issue, bool) {
	if e, ok := errors.AsType[*core.IssueError](err); ok {
		return e.Issue, true
	}
	return core.Issue{}, false
}

func hasCode(err error, codes ...string) bool {
	i, ok := issueOf(err)
	if !ok {
		return false
	}
	for _, c := range codes {
		if i.Code == c {
			return true
		}
	}
	return false
}
