package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"newsdesk/internal/core"
)

// Submit implements core.Syncer.
func (e *Engine) Submit(ctx context.Context, postID string, r core.SubmitRequest) (core.Post, error) {
	post, err := e.store.GetPost(ctx, postID)
	if err != nil {
		return post, err
	}
	prof, err := e.store.GetProfile(ctx, post.ProfileID)
	if err != nil {
		return post, err
	}
	s := e.site(prof.ID)
	if err := e.validTime(s, prof, r.Status, r.ScheduledAt); err != nil {
		return post, err
	}
	if err := allowed(prof, post, r.Status); err != nil {
		return post, err
	}
	if post.Revision != r.Revision {
		return post, core.ErrStale
	}
	if post.SyncState == core.SyncConflict {
		return post, refuse(issueConflict(nil))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A pull may have found a conflict since the post was read; conflicts are
	// only set under s.mu, so this copy is current.
	if post, err = e.store.GetPost(ctx, postID); err != nil {
		return post, err
	}
	if post.SyncState == core.SyncConflict {
		return post, refuse(issueConflict(nil))
	}
	if err := e.keepVersion(ctx, post.ID, post.Title, post.Content, "before_sync"); err != nil {
		return post, err
	}
	post, err = e.queue(ctx, post.ID, r.Revision, nil, r.Status, r.ScheduledAt)
	if err == nil {
		e.log.Info("story submitted", "profile", prof.ID, "post", post.ID, "status", r.Status)
		e.wakeSends(s)
	}
	return post, err
}

// queue replaces the post's waiting items with a send of the post as it is at
// revision, asking for status. base, when set, becomes the post's Base.
func (e *Engine) queue(ctx context.Context, postID string, revision int64, base *core.RemotePost, status string, at *time.Time) (core.Post, error) {
	if status != core.StatusFuture {
		at = nil
	} else {
		at = new(at.UTC().Truncate(time.Second))
	}
	post, err := e.store.QueuePost(ctx, postID, revision, func(p *core.Post) (core.OutboxItem, error) {
		if base != nil {
			p.Base, p.Theirs = base, nil
		}
		p.Status, p.ScheduledAt, p.SyncState, p.SyncIssue = status, at, core.SyncQueued, nil
		if status == core.StatusTrash {
			return core.OutboxItem{Action: actTrash, Payload: encode(payload{WPID: p.WPID}), NextAttemptAt: e.now()}, nil
		}
		st := storyOf(*p)
		return core.OutboxItem{Action: actSave, NextAttemptAt: e.now(),
			Payload: encode(payload{Revision: p.Revision, Story: &st, Status: status, ScheduledAt: at})}, nil
	})
	if err == nil {
		e.bump(post.ProfileID)
	}
	return post, err
}

func (e *Engine) validTime(s *site, prof core.Profile, status string, at *time.Time) error {
	switch status {
	case core.StatusDraft, core.StatusPending, core.StatusPublish, core.StatusPrivate:
	case core.StatusFuture:
		if at == nil {
			return fmt.Errorf("%w: a scheduled story needs a time", errInvalid)
		}
		if at.Sub(e.siteNow(s, prof.RestURL)) < time.Minute {
			return refuse(issueTooSoon(e.clockKnown(s)))
		}
	default:
		return fmt.Errorf("%w: unknown status %q", errInvalid, status)
	}
	return nil
}

// allowed checks what WordPress would refuse anyway, so that the writer learns
// it now and not after going online.
func allowed(prof core.Profile, post core.Post, status string) error {
	if emptyStory(storyOf(post)) {
		return refuse(issueEmpty())
	}
	caps := prof.User.Capabilities
	if len(caps) == 0 {
		return nil // not known; WordPress decides
	}
	live := post.WPID != 0 && slices.Contains([]string{core.StatusPublish, core.StatusFuture, core.StatusPrivate}, post.RemoteStatus)
	switch {
	case status != core.StatusDraft && status != core.StatusPending && !caps["publish_posts"]:
		return refuse(issueCannotPublish())
	case live && !caps["edit_published_posts"]:
		return refuse(issueCannotEditPublished())
	case post.WPID != 0 && post.AuthorID != 0 && post.AuthorID != prof.User.ID && !caps["edit_others_posts"]:
		return refuse(issueCannotEditOthers())
	}
	return nil
}

var errInvalid = errors.New("invalid request")

// Cancel implements core.Syncer. The post gets back the status the site has.
func (e *Engine) Cancel(ctx context.Context, postID string) (core.Post, error) {
	post, err := e.store.GetPost(ctx, postID)
	if err != nil {
		return post, err
	}
	s := e.site(post.ProfileID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if post, err = e.store.GetPost(ctx, postID); err != nil {
		return post, err
	}
	equal := post.Base != nil && e.equalsSite(ctx, s, withSiteStatus(post), *post.Base)
	post, err = e.store.UnqueuePost(ctx, postID, func(p *core.Post) error {
		p.SyncIssue = nil
		switch {
		case p.WPID == 0:
			p.Status, p.ScheduledAt, p.SyncState = core.StatusDraft, nil, core.SyncLocal
		case p.Base == nil:
			p.Status, p.ScheduledAt, p.SyncState = p.RemoteStatus, nil, core.SyncDirty
		default:
			followSite(p, *p.Base)
			p.SyncState = core.SyncDirty
			if equal && p.Revision == post.Revision {
				p.SyncState = core.SyncSynced
			}
		}
		return nil
	})
	if err != nil {
		return post, err
	}
	if post.WPID == 0 && post.Theirs != nil || post.Base != nil && isDraftSlug(post.Base.Slug) {
		// A draft may be on the site under its temporary name.
		_, err = e.store.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: post.ProfileID, PostID: post.ID, Action: actSave,
			Payload: encode(payload{Tidy: true}), NextAttemptAt: e.now()})
		e.wakeSends(s)
	}
	if post.Theirs != nil {
		e.recheck(s, post.ID) // a lost write may have arrived after all
	}
	e.bump(post.ProfileID)
	return post, err
}

func withSiteStatus(p core.Post) core.Post {
	if p.Base != nil {
		followSite(&p, *p.Base)
	}
	return p
}

func (e *Engine) recheck(s *site, postID string) {
	e.mu.Lock()
	s.recheck[postID], s.wantPull = true, true
	e.mu.Unlock()
	e.kick()
}

// Retry implements core.Syncer.
func (e *Engine) Retry(ctx context.Context, postID string) (core.Post, error) {
	post, err := e.store.GetPost(ctx, postID)
	if err != nil {
		return post, err
	}
	s := e.site(post.ProfileID)
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := e.store.ListOutbox(ctx, post.ProfileID)
	if err != nil {
		return post, err
	}
	found := false
	for _, it := range items {
		if it.PostID != postID {
			continue
		}
		found = true
		if it.State == "running" {
			continue
		}
		var pl payload
		_ = json.Unmarshal(it.Payload, &pl)
		pl.Fails = 0
		it.State, it.NextAttemptAt, it.Payload = "queued", e.now(), encode(pl)
		if err := e.store.UpdateOutbox(ctx, it); err != nil {
			return post, err
		}
	}
	if !found {
		return post, fmt.Errorf("%w: %w", core.ErrNotFound, errNotQueued)
	}
	post, err = e.store.SetPostSync(ctx, postID, func(p *core.Post) error {
		if p.SyncState == core.SyncError {
			p.SyncState, p.SyncIssue = core.SyncQueued, nil
		}
		return nil
	})
	e.mu.Lock()
	s.retryAt, s.nextDue = time.Time{}, time.Time{}
	e.mu.Unlock()
	e.bump(post.ProfileID)
	e.kick()
	return post, err
}

// Trash implements core.Syncer.
func (e *Engine) Trash(ctx context.Context, postID string) (core.Post, error) {
	post, err := e.store.GetPost(ctx, postID)
	if err != nil {
		return post, err
	}
	s := e.site(post.ProfileID)
	s.mu.Lock()
	defer s.mu.Unlock()
	for range 3 {
		if post, err = e.store.GetPost(ctx, postID); err != nil {
			return post, err
		}
		if post.SyncState == core.SyncConflict {
			return post, refuse(issueConflict(nil))
		}
		if post.WPID == 0 && post.Theirs == nil || post.RemoteStatus == core.StatusTrash {
			change := func(p *core.Post) error {
				p.Status, p.ScheduledAt, p.SyncIssue = core.StatusTrash, nil, nil
				if p.WPID == 0 {
					p.SyncState = core.SyncLocal
				} else if p.SyncState != core.SyncSynced {
					p.SyncState = core.SyncDirty
				}
				return nil
			}
			post, err = e.store.UnqueuePost(ctx, postID, change)
			if errors.Is(err, core.ErrNotFound) {
				post, err = e.store.SetPostSync(ctx, postID, change)
			}
		} else {
			post, err = e.queue(ctx, postID, post.Revision, nil, core.StatusTrash, nil)
			e.wakeSends(s)
		}
		if !errors.Is(err, core.ErrStale) {
			break
		}
	}
	if err == nil {
		e.bump(post.ProfileID)
	}
	return post, err
}

// Resolve implements core.Syncer.
func (e *Engine) Resolve(ctx context.Context, postID, choice string) (core.Post, string, error) {
	post, err := e.store.GetPost(ctx, postID)
	if err != nil {
		return post, "", err
	}
	prof, err := e.store.GetProfile(ctx, post.ProfileID)
	if err != nil {
		return post, "", err
	}
	s := e.site(prof.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	for range 3 {
		if post, err = e.store.GetPost(ctx, postID); err != nil {
			return post, "", err
		}
		if post.SyncState != core.SyncConflict || post.Theirs == nil {
			return post, "", core.ErrStale
		}
		theirs := *post.Theirs
		copyID := ""
		switch choice {
		case core.ResolveMine:
			status, at := post.Status, post.ScheduledAt
			if theirs.Status != core.StatusTrash && (post.Base == nil || post.Status == post.Base.Status) {
				// The user changed the text, not the status: keep the site's.
				status, at = theirs.Status, timePtr(theirs.Date)
			}
			if status == core.StatusFuture && (at == nil || !at.After(e.siteNow(s, prof.RestURL))) {
				status, at = core.StatusPublish, nil // it was due meanwhile
			}
			if status != core.StatusTrash {
				if err := allowed(prof, post, status); err != nil {
					return post, "", err
				}
			}
			if err := e.keepVersion(ctx, post.ID, readable(theirs.Title), theirs.Content, "conflict"); err != nil {
				return post, "", err
			}
			post, err = e.queue(ctx, postID, post.Revision, &theirs, status, at)
			if err == nil {
				e.wakeSends(s)
			}
		case core.ResolveTheirs, core.ResolveCopy:
			if choice == core.ResolveCopy {
				if copyID, err = e.copyOf(ctx, s, prof, post); err != nil {
					return post, "", err
				}
			}
			if err := e.keepVersion(ctx, post.ID, post.Title, post.Content, "conflict"); err != nil {
				return post, "", err
			}
			if err = e.take(ctx, s, post, theirs); err == nil {
				post, err = e.store.GetPost(ctx, postID)
				e.recheck(s, postID) // the site may have changed again meanwhile
			}
		default:
			return post, "", fmt.Errorf("%w: unknown choice %q", errInvalid, choice)
		}
		if !errors.Is(err, core.ErrStale) {
			return post, copyID, err
		}
	}
	return post, "", err
}

// copyOf saves the user's version as a new local draft.
func (e *Engine) copyOf(ctx context.Context, s *site, prof core.Profile, p core.Post) (string, error) {
	c := core.Post{ID: newID(), ProfileID: p.ProfileID, Title: p.Title, Content: p.Content, Excerpt: p.Excerpt,
		FeaturedMediaID: p.FeaturedMediaID, Categories: p.Categories, Tags: p.Tags, Format: p.Format, Meta: p.Meta,
		Status: core.StatusDraft, SyncState: core.SyncLocal, AuthorID: prof.User.ID, AuthorName: prof.User.DisplayName, CreatedAt: e.now()}
	if p.Theirs == nil || baseSlug(p.Slug) != baseSlug(p.Theirs.Slug) {
		c.Slug = p.Slug
	}
	_, err := e.store.SavePost(ctx, c)
	e.bump(s.id)
	return c.ID, err
}
