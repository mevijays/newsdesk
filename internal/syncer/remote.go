package syncer

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

// account returns the profile and its credentials.
func (e *Engine) account(ctx context.Context, profileID string) (core.Profile, core.Credentials, error) {
	p, err := e.store.GetProfile(ctx, profileID)
	if err != nil {
		return p, core.Credentials{}, err
	}
	if p.Status != core.ProfileConnected {
		return p, core.Credentials{}, errReconnect
	}
	password, err := e.secrets.Get(ctx, core.ProfileSecret(p.ID))
	if errors.Is(err, core.ErrNotFound) {
		return p, core.Credentials{}, &core.IssueError{Issue: issueNoPassword(), Err: err}
	}
	if err != nil {
		return p, core.Credentials{}, err
	}
	return p, core.Credentials{RestURL: p.RestURL, Username: p.User.Username, AppPassword: password}, nil
}

var errReconnect = errors.New("the profile needs to be connected again")

// note updates what the engine knows about a site from the outcome of a request.
func (e *Engine) note(s *site, err error) {
	switch {
	case err == nil:
		e.setOnline(s)
	case errors.Is(err, core.ErrOffline):
		e.setOffline(s, issueOf(err))
	}
}

func (e *Engine) setOnline(s *site) {
	e.mu.Lock()
	changed := !s.online
	s.online, s.failures, s.retryAt, s.issue = true, 0, time.Time{}, nil
	e.mu.Unlock()
	if changed {
		e.log.Info("site answers again", "profile", s.id)
		e.kick()
	}
}

// setOffline stops sending to the site until it answers again. It is asked
// again after a growing delay: 10 s, 20 s, 40 s ... up to 2 minutes, with jitter.
func (e *Engine) setOffline(s *site, issue *core.Issue) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s.online {
		e.log.Info("site not reachable", "profile", s.id)
	}
	s.online, s.issue = false, issue
	s.failures++
	s.retryAt = e.now().Add(backoff(s.failures, 2*time.Minute))
}

// backoff is the delay before attempt n+1: 10 s doubling up to limit, ±20%.
func backoff(n int, limit time.Duration) time.Duration {
	d := 10 * time.Second
	for range min(n-1, 12) {
		d *= 2
	}
	d = min(d, limit)
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

// probe asks the site who is signed in, the cheapest request that needs the
// credentials. It tells a problem of the whole site from one of a story.
func (e *Engine) probe(ctx context.Context, s *site, cred core.Credentials) error {
	_, err := e.wp.Me(ctx, cred)
	e.note(s, err)
	return err
}

// needsReconnect marks the profile, unless the user connected again with a new
// password while the refused request was on its way.
func (e *Engine) needsReconnect(ctx context.Context, s *site, cred core.Credentials, err error) {
	if current, gerr := e.secrets.Get(ctx, core.ProfileSecret(s.id)); gerr == nil && cred.AppPassword != "" && current != cred.AppPassword {
		return
	}
	_, perr := e.store.PatchProfile(ctx, s.id, func(p *core.Profile) error {
		if p.Status == core.ProfileConnected {
			p.Status = core.ProfileNeedsReconnect
		}
		return nil
	})
	if perr != nil && ctx.Err() == nil {
		e.log.Warn("mark profile", "profile", s.id, "err", perr)
	}
	e.mu.Lock()
	s.issue = issueOf(err)
	e.mu.Unlock()
	e.log.Info("profile needs to be connected again", "profile", s.id)
}

// siteNow is the site's time when its clock is known, else this computer's.
func (e *Engine) siteNow(s *site, restURL string) time.Time {
	type clock interface {
		ClockOffset(restURL string) (time.Duration, bool)
	}
	now := e.now()
	c, ok := e.wp.(clock)
	if !ok {
		return now
	}
	d, known := c.ClockOffset(restURL)
	e.mu.Lock()
	s.clock, s.clockKnown = d, known
	e.mu.Unlock()
	return now.Add(d)
}

func (e *Engine) clockKnown(s *site) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return s.clockKnown
}

// Kinds of failure.

func issueCode(err error) string {
	if ie, ok := errors.AsType[*core.IssueError](err); ok {
		return ie.Issue.Code
	}
	return ""
}

func issueOf(err error) *core.Issue {
	if ie, ok := errors.AsType[*core.IssueError](err); ok {
		i := ie.Issue
		return &i
	}
	if errors.Is(err, core.ErrOffline) {
		return new(issueUnreachable())
	}
	return nil
}

func isReconnect(err error) bool {
	return errors.Is(err, errReconnect) || slices.Contains([]string{core.IssueBadCredentials, core.IssueAppPasswordsOff,
		core.IssueAuthHeaderStripped, core.IssueDifferentUser}, issueCode(err))
}

// isSiteWide reports problems that usually concern the whole site, not a story.
func isSiteWide(err error) bool {
	return slices.Contains([]string{core.IssueRESTBlocked, core.IssueTLS, core.IssueInsecure, core.IssueNotWordPress,
		core.IssueUnreachable, core.IssueDifferentSite}, issueCode(err))
}

// isServerFault reports errors worth a few more attempts: the site failed, or
// its answer was not understood.
func isServerFault(err error) bool {
	if issueCode(err) != "" {
		return false
	}
	if e, ok := errors.AsType[*wp.APIError](err); ok {
		return e.Status >= 500 || e.Status == 409
	}
	return true
}
