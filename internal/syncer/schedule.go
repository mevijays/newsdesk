package syncer

import (
	"context"
	"time"

	"newsdesk/internal/core"
)

const (
	// WordPress publishes at once a story scheduled less than a minute ahead.
	// With a few seconds for the request, a story due sooner waits here instead,
	// so that it never goes live early.
	minLead = 65 * time.Second
	// A story that waited here, or was tried before its time while the site was
	// away, is still on time this long after its due time. It is more than the
	// longest wait between attempts to reach an unreachable site.
	heldGrace = 3 * time.Minute
	// WordPress may publish a little late; after this the user is told.
	publishGrace = 5 * time.Minute
)

// checkTime decides what to do with a scheduled story whose time is near or
// gone, comparing with the site's clock. It returns a warning for the post when
// the story is published late.
func (e *Engine) checkTime(ctx context.Context, s *site, prof core.Profile, pl *payload) (*core.Issue, error) {
	if pl.Status != core.StatusFuture || pl.ScheduledAt == nil {
		return nil, nil
	}
	due := *pl.ScheduledAt
	left := due.Sub(e.siteNow(s, prof.RestURL))
	switch {
	case left >= minLead:
		pl.Held = true // stored only if this attempt fails
		return nil, nil
	case left > 0:
		return nil, holdError{until: e.now().Add(left)}
	case pl.Held && -left < heldGrace:
		pl.Status, pl.ScheduledAt = core.StatusPublish, nil
		return nil, nil
	}
	settings, err := e.store.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	if settings.MissedSchedule != "publish" {
		return nil, refuse(issueMissedSchedule(due, location(prof), e.clockKnown(s)))
	}
	pl.Status, pl.ScheduledAt = core.StatusPublish, nil
	return warnPublishedLate(due, location(prof)), nil
}

// checkScheduled reads scheduled stories shortly after their time to see that
// WordPress published them. Reading also wakes WordPress's scheduler.
func (e *Engine) checkScheduled(ctx context.Context, s *site, prof core.Profile, cred core.Credentials) error {
	page, err := e.store.ListPosts(ctx, core.PostFilter{ProfileID: prof.ID, RemoteStatuses: []string{core.StatusFuture},
		Sort: "scheduled", Asc: true, Limit: 50})
	if err != nil {
		return err
	}
	siteNow, now := e.siteNow(s, prof.RestURL), e.now()
	for _, p := range page.Items {
		base := p.ScheduledAt
		if p.SyncState == core.SyncQueued || p.WPID == 0 || base == nil {
			continue
		}
		due := *base
		e.mu.Lock()
		next, seen := s.scheduled[p.ID]
		e.mu.Unlock()
		if siteNow.Before(due.Add(30*time.Second)) || seen && now.Before(next) {
			continue
		}
		if p.Status != core.StatusFuture && p.SyncState != core.SyncSynced {
			// the user wants another status; the site's time is in Base
			continue
		}
		seq := e.seqNow(s)
		r, err := e.wp.GetPost(ctx, cred, p.WPID)
		e.note(s, err)
		if err != nil {
			return err
		}
		if err := e.apply(ctx, s, r, seq); err != nil {
			e.log.Warn("scheduled story not checked", "post", p.ID, "err", err)
		}
		late := siteNow.Sub(due)
		e.mu.Lock()
		if r.Status == core.StatusFuture {
			s.scheduled[p.ID] = now.Add(time.Minute)
			if late > 10*time.Minute {
				s.scheduled[p.ID] = now.Add(10 * time.Minute)
			}
		} else {
			delete(s.scheduled, p.ID)
		}
		e.mu.Unlock()
		if r.Status == core.StatusFuture && r.Date.Equal(due) && late >= publishGrace {
			e.warn(ctx, s, p.ID, issueNotPublished(due, location(prof)))
		}
	}
	return nil
}
