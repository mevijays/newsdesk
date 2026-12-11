package syncer

import (
	"context"
	"errors"

	"newsdesk/internal/core"
)

// SearchPosts implements core.Syncer.
func (e *Engine) SearchPosts(ctx context.Context, profileID, search string, page int) ([]core.SitePost, int, error) {
	prof, cred, err := e.account(ctx, profileID)
	if err != nil {
		return nil, 0, err
	}
	s := e.site(profileID)
	q := core.RemoteQuery{Search: search, Page: page, PerPage: 20,
		Statuses: []string{core.StatusDraft, core.StatusPending, core.StatusFuture, core.StatusPublish, core.StatusPrivate}}
	if !prof.User.Capabilities["edit_others_posts"] {
		q.AuthorID = prof.User.ID
	}
	posts, total, err := e.wp.ListPosts(ctx, cred, q)
	e.note(s, err)
	if err != nil {
		return nil, 0, err
	}
	out := make([]core.SitePost, 0, len(posts))
	for _, p := range posts {
		sp := core.SitePost{WPID: p.ID, Title: readable(p.Title), Status: p.Status, Date: p.Date, Modified: p.Modified, Link: p.Link}
		if local, err := e.store.GetPostByWPID(ctx, profileID, p.ID); err == nil {
			sp.PostID = local.ID
		}
		out = append(out, sp)
	}
	return out, total, nil
}

// ImportPost implements core.Syncer. A story already here is updated by the pull
// rules, so a local edit is never overwritten.
func (e *Engine) ImportPost(ctx context.Context, profileID string, wpID int64) (core.Post, error) {
	_, cred, err := e.account(ctx, profileID)
	if err != nil {
		return core.Post{}, err
	}
	s := e.site(profileID)
	seq := e.seqNow(s)
	r, err := e.wp.GetPost(ctx, cred, wpID)
	e.note(s, err)
	if err != nil {
		return core.Post{}, err
	}
	if r.Status == core.StatusTrash || isDraftSlug(r.Slug) {
		return core.Post{}, core.ErrNotFound
	}
	if err := e.applyAll(ctx, s, cred, []core.RemotePost{r}, seq); err != nil {
		return core.Post{}, err
	}
	return e.store.GetPostByWPID(ctx, profileID, wpID)
}

// SearchMedia implements core.Syncer.
func (e *Engine) SearchMedia(ctx context.Context, profileID, search string, page int) ([]core.SiteMedia, int, error) {
	_, cred, err := e.account(ctx, profileID)
	if err != nil {
		return nil, 0, err
	}
	s := e.site(profileID)
	items, total, err := e.wp.ListMedia(ctx, cred, search, page, 40)
	e.note(s, err)
	if err != nil {
		return nil, 0, err
	}
	out := make([]core.SiteMedia, 0, len(items))
	for _, m := range items {
		sm := core.SiteMedia{RemoteMedia: m}
		if local, err := e.store.GetMediaByWPID(ctx, profileID, m.ID); err == nil {
			sm.MediaID = local.ID
		}
		out = append(out, sm)
	}
	return out, total, nil
}

// ImportMedia implements core.Syncer.
func (e *Engine) ImportMedia(ctx context.Context, profileID string, wpID int64) (core.Media, error) {
	if m, err := e.store.GetMediaByWPID(ctx, profileID, wpID); err == nil || !errors.Is(err, core.ErrNotFound) {
		return m, err
	}
	_, cred, err := e.account(ctx, profileID)
	if err != nil {
		return core.Media{}, err
	}
	s := e.site(profileID)
	r, err := e.wp.GetMedia(ctx, cred, wpID)
	e.note(s, err)
	if err != nil {
		return core.Media{}, err
	}
	return e.mediaRow(ctx, s, r)
}
