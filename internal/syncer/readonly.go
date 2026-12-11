package syncer

import (
	"context"
	"errors"
	"time"

	"newsdesk/internal/core"
)

// cannotEdit reports a refusal to show the editable form of a post: the account
// may still read it. WordPress also leaves such posts out of lists in that form.
func cannotEdit(err error) bool {
	ie, ok := errors.AsType[*core.IssueError](err)
	return ok && ie.Issue.Code == core.IssueNoWrite
}

// recheckWaiting marks the account's stories waiting on the site for the sweep.
// An account that may not edit published stories, such as a contributor, sees
// its story vanish from lists once the desk publishes or schedules it.
func (e *Engine) recheckWaiting(ctx context.Context, s *site, prof core.Profile) error {
	if prof.User.Capabilities["edit_published_posts"] {
		return nil
	}
	page, err := e.store.ListPosts(ctx, core.PostFilter{ProfileID: prof.ID, RemoteStatuses: []string{core.StatusPending, core.StatusFuture}, Limit: 200})
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range page.Items {
		s.recheck[p.ID] = true
	}
	return nil
}

// readOnly follows the status of a story this account may only read now. The
// text stays as it is here: the site sends none in this form.
func (e *Engine) readOnly(ctx context.Context, s *site, cred core.Credentials, postID string, wpID int64) error {
	r, err := e.wp.GetPostReadOnly(ctx, cred, wpID)
	e.note(s, err)
	if errors.Is(err, core.ErrNotFound) {
		return e.vanished(ctx, s, postID)
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = e.store.SetPostSync(ctx, postID, func(p *core.Post) error {
		if p.SyncState == core.SyncQueued || p.WPID != r.ID {
			return errUnchanged
		}
		modified := timePtr(r.Modified)
		if p.RemoteStatus == r.Status && p.Link == r.Link && equalTime(p.RemoteModified, modified) {
			return errUnchanged
		}
		p.RemoteStatus, p.Link, p.RemoteModified = r.Status, r.Link, modified
		p.PublishedAt = nil
		if r.Status == core.StatusPublish || r.Status == core.StatusPrivate {
			p.PublishedAt = timePtr(r.Date)
		}
		followSite(p, r)
		if p.SyncState != core.SyncConflict && p.SyncState != core.SyncError {
			p.SyncIssue = warnReadOnly(r.Status)
		}
		return nil
	})
	if errors.Is(err, errUnchanged) {
		return nil
	}
	e.bump(s.id)
	return err
}

var errUnchanged = errors.New("nothing to change")

func equalTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}
