package syncer

import (
	"context"
	"errors"
	"slices"
	"time"

	"newsdesk/internal/core"
)

// save brings a story to the site as the user approved it. Every step is stored
// before the next, so that an interrupted send continues correctly:
//
//  1. images the story needs are uploaded (media.go);
//  2. a new story is created as a draft under a temporary slug, found again by
//     that slug after a lost answer, and its WordPress ID is stored;
//  3. the site's copy is read and compared with the last synced copy (Base); a
//     change on the site that the user could lose is a conflict;
//  4. what differs is sent. A new story first gets its text and real slug as a
//     draft, then its status, so the temporary slug is never published and
//     WordPress keeps no redirect from it. Before each write, the copy we are
//     about to send is kept in Post.Theirs: after a lost answer, a site copy that
//     looks like it is our own work, not a conflict.
//  5. the returned copy becomes Base, and the text, unless the user edited it.
func (e *Engine) save(ctx context.Context, s *site, item core.OutboxItem, pl *payload) error {
	post, err := e.store.GetPost(ctx, item.PostID)
	if errors.Is(err, core.ErrNotFound) || err == nil && obsolete(post) {
		return nil
	}
	if err != nil {
		return err
	}
	prof, cred, err := e.account(ctx, post.ProfileID)
	if err != nil {
		return err
	}
	late, err := e.checkTime(ctx, s, prof, pl)
	if err != nil {
		return err
	}
	want, err := e.prepare(ctx, s, cred, *pl)
	if err != nil {
		return err
	}
	sent := map[field]bool{}
	var remote core.RemotePost
	if post.WPID == 0 {
		if remote, post, err = e.create(ctx, s, cred, post, want, sent); err != nil {
			return err
		}
	} else {
		remote, err = e.wp.GetPost(ctx, cred, post.WPID)
		e.note(s, err)
		if errors.Is(err, core.ErrNotFound) {
			return e.vanished(ctx, s, post.ID)
		}
		if err != nil {
			return err
		}
	}
	var theirs []field // changed on the site only, kept as the site has them
	for range 4 {
		v := judge(remote, post.Base, attempt(post), want)
		if len(v.conflict) > 0 {
			return e.conflict(ctx, s, post.ID, remote, v.conflict)
		}
		for _, f := range v.theirs {
			copyField(f, &want, remote)
			if !slices.Contains(theirs, f) {
				theirs = append(theirs, f)
			}
		}
		w, final := plan(remote, want, sent)
		if empty(w) {
			return e.finish(ctx, s, item, *pl, want, remote, late, theirs)
		}
		try := applied(remote, w)
		if post, err = e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
			p.Base, p.Theirs = &remote, &try
			return nil
		}); err != nil {
			return err
		}
		remote, err = e.wp.UpdatePost(ctx, cred, post.WPID, w)
		e.note(s, err)
		if errors.Is(err, core.ErrNotFound) {
			return e.vanished(ctx, s, post.ID)
		}
		if err != nil {
			return err
		}
		markSent(sent, w)
		if final {
			return e.finish(ctx, s, item, *pl, want, remote, late, theirs)
		}
		if post, err = e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
			setSynced(p, remote)
			return nil
		}); err != nil {
			return err
		}
	}
	return errors.New("the site does not keep what is sent")
}

// prepare uploads the images and creates the tags the story needs, and returns
// the story as the site should have it.
func (e *Engine) prepare(ctx context.Context, s *site, cred core.Credentials, pl payload) (core.RemotePost, error) {
	st := *pl.Story
	ids := core.MediaRefs(st.Content)
	if st.FeaturedMediaID != "" && !slices.Contains(ids, st.FeaturedMediaID) {
		ids = append(ids, st.FeaturedMediaID)
	}
	uploaded := map[string]core.RemoteMedia{}
	for _, id := range ids {
		m, err := e.store.GetMedia(ctx, id)
		if errors.Is(err, core.ErrNotFound) {
			return core.RemotePost{}, refuse(issueMediaMissing(""))
		}
		if err != nil {
			return core.RemotePost{}, err
		}
		if uploaded[id], err = e.upload(ctx, s, cred, m); err != nil {
			return core.RemotePost{}, err
		}
	}
	content := core.ResolveMediaRefs(st.Content, uploaded)
	if len(core.MediaRefs(content)) > 0 {
		return core.RemotePost{}, refuse(issueMediaMissing(""))
	}
	if err := e.checkCategories(ctx, s, cred, st.Categories); err != nil {
		return core.RemotePost{}, err
	}
	tags, err := e.tagIDs(ctx, s, cred, st.Tags)
	if err != nil {
		return core.RemotePost{}, err
	}
	want := core.RemotePost{Title: st.Title, Content: content, Excerpt: st.Excerpt, Slug: st.Slug, FeaturedMedia: uploaded[st.FeaturedMediaID].ID,
		Categories: slices.Clone(st.Categories), Tags: tags, Format: format(st.Format), Sticky: st.Sticky}
	if e.companionOn(ctx, s) {
		want.SEO = cloneSEO(st.SEO)
	}
	want.Status, want.Date = desired(pl.Status, pl.ScheduledAt)
	return want, nil
}

// create finds or makes the story's draft on the site and stores its ID.
func (e *Engine) create(ctx context.Context, s *site, cred core.Credentials, post core.Post, want core.RemotePost, sent map[field]bool) (core.RemotePost, core.Post, error) {
	slug := draftSlug(post.ID)
	found, _, err := e.wp.ListPosts(ctx, cred, core.RemoteQuery{Slug: slug, PerPage: 1})
	e.note(s, err)
	if err != nil {
		return core.RemotePost{}, post, err
	}
	var remote core.RemotePost
	if len(found) > 0 {
		remote = found[0] // an earlier attempt arrived
	} else {
		w := core.PostWrite{Title: &want.Title, Content: &want.Content, Excerpt: &want.Excerpt, Slug: &slug, Status: new(core.StatusDraft),
			Categories: &want.Categories, Tags: &want.Tags, Format: &want.Format}
		if want.FeaturedMedia != 0 {
			w.FeaturedMedia = &want.FeaturedMedia
		}
		try := applied(core.RemotePost{Status: core.StatusDraft}, w)
		if post, err = e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
			p.Theirs = &try
			return nil
		}); err != nil {
			return remote, post, err
		}
		remote, err = e.wp.CreatePost(ctx, cred, w)
		e.note(s, err)
		if err != nil {
			return remote, post, err
		}
		markSent(sent, w)
		delete(sent, fSlug) // the temporary one
		e.log.Info("story created", "profile", s.id, "post", post.ID, "wp", remote.ID)
	}
	post, err = e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
		p.WPID, p.RemoteStatus, p.Link, p.RemoteModified = remote.ID, remote.Status, remote.Link, timePtr(remote.Modified)
		if p.AuthorID == 0 {
			p.AuthorID = remote.AuthorID
		}
		if len(found) == 0 {
			p.Base, p.Theirs = &remote, nil
		}
		return nil
	})
	e.bump(s.id)
	return remote, post, err
}

// plan returns the changes that bring r to want, leaving out fields already sent
// unchanged in this run (WordPress may have changed them on saving). final is
// false while a new story still has its temporary slug: its status follows in a
// second write.
func plan(r, want core.RemotePost, sent map[field]bool) (w core.PostWrite, final bool) {
	diff := func(f field) bool { return !sent[f] && !matches(f, r, want) }
	if diff(fTitle) {
		w.Title = &want.Title
	}
	if diff(fContent) {
		w.Content = &want.Content
	}
	if diff(fExcerpt) {
		w.Excerpt = &want.Excerpt
	}
	if diff(fSlug) {
		w.Slug = &want.Slug
	}
	if diff(fFeatured) {
		w.FeaturedMedia = &want.FeaturedMedia
	}
	if diff(fCategories) {
		w.Categories = &want.Categories
	}
	if diff(fTags) {
		w.Tags = &want.Tags
	}
	if diff(fFormat) {
		w.Format = &want.Format
	}
	if diff(fSticky) {
		w.Sticky = &want.Sticky
	}
	if diff(fSEO) {
		w.SEO = cloneSEO(want.SEO)
	}
	if isDraftSlug(r.Slug) && want.Status != core.StatusDraft {
		return w, false
	}
	now := new(time.Time{}) // a cleared date: WordPress uses its own clock
	switch {
	case want.Status == core.StatusFuture:
		if r.Status != core.StatusFuture || !r.Date.Equal(want.Date) {
			w.Status, w.Date = &want.Status, &want.Date
		}
	case r.Status == want.Status:
	case want.Status == core.StatusPublish && r.Status == core.StatusPrivate:
		w.Status = &want.Status // keeps its date
	case want.Status == core.StatusPublish, r.Status == core.StatusFuture:
		// Publishing keeps a date set earlier, which may lie in the future or
		// bury the story in the past; leaving a schedule must drop it.
		w.Status, w.Date = &want.Status, now
	default:
		w.Status = &want.Status
	}
	return w, true
}

func empty(w core.PostWrite) bool { return w == core.PostWrite{} }

// applied returns r as it would be after w.
func applied(r core.RemotePost, w core.PostWrite) core.RemotePost {
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = *src
		}
	}
	set(&r.Title, w.Title)
	set(&r.Content, w.Content)
	set(&r.Excerpt, w.Excerpt)
	set(&r.Slug, w.Slug)
	set(&r.Status, w.Status)
	set(&r.Format, w.Format)
	if w.Date != nil {
		r.Date = *w.Date
	}
	if w.FeaturedMedia != nil {
		r.FeaturedMedia = *w.FeaturedMedia
	}
	if w.Categories != nil {
		r.Categories = *w.Categories
	}
	if w.Tags != nil {
		r.Tags = *w.Tags
	}
	if w.Sticky != nil {
		r.Sticky = *w.Sticky
	}
	if w.SEO != nil {
		seo := *w.SEO
		seo.Plugin = ""
		if r.SEO != nil {
			seo.Plugin = r.SEO.Plugin
		}
		r.SEO = &seo
	}
	return r
}

func markSent(sent map[field]bool, w core.PostWrite) {
	for f, set := range map[field]bool{fTitle: w.Title != nil, fContent: w.Content != nil, fExcerpt: w.Excerpt != nil,
		fSlug: w.Slug != nil, fFeatured: w.FeaturedMedia != nil, fCategories: w.Categories != nil, fTags: w.Tags != nil,
		fFormat: w.Format != nil, fSticky: w.Sticky != nil, fSEO: w.SEO != nil} {
		sent[f] = sent[f] || set
	}
}

// finish stores the site's copy after a send. If the user did not edit the
// story meanwhile, the local text becomes the site's, which differs where
// images were uploaded or WordPress filtered the text; the approved text is in
// the history (Submit keeps it). Otherwise the user's text stays and the story
// is dirty.
func (e *Engine) finish(ctx context.Context, s *site, item core.OutboxItem, pl payload, want, remote core.RemotePost, warn *core.Issue, theirs []field) error {
	if warn == nil && slices.Contains(theirs, fStatus) && remote.Status != pl.Status {
		warn = warnStatusKept(pl.Status, remote.Status)
	}
	if warn == nil {
		warn = checkResult(want, remote)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	newer, err := e.hasNewer(ctx, item)
	if err != nil {
		return err
	}
	for range 3 {
		post, err := e.store.GetPost(ctx, item.PostID)
		if err != nil {
			return err
		}
		next := post
		setSynced(&next, remote)
		if !newer {
			followSite(&next, remote)
			next.SyncIssue = warn
		}
		var only []field // what to take from the site: all of it, unless edited meanwhile
		if post.Revision != pl.Revision {
			only = append(theirs[:len(theirs):len(theirs)], nFields) // never nil
		}
		changed, err := e.takeText(ctx, s, &next, remote, only)
		if err != nil {
			return err
		}
		state := core.SyncQueued
		if !newer {
			state = core.SyncDirty
			if e.equalsSite(ctx, s, next, remote) {
				state = core.SyncSynced
			}
		}
		if changed {
			next.SyncState = state
			if _, err = e.store.SavePost(ctx, next); errors.Is(err, core.ErrStale) {
				continue // edited this instant
			}
		} else {
			_, err = e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
				if p.Revision != post.Revision && state == core.SyncSynced {
					state = core.SyncDirty
				}
				p.WPID, p.RemoteStatus, p.Link, p.Base, p.Theirs = next.WPID, next.RemoteStatus, next.Link, next.Base, nil
				p.RemoteModified, p.PublishedAt, p.AuthorID = next.RemoteModified, next.PublishedAt, next.AuthorID
				p.Status, p.ScheduledAt, p.SyncIssue, p.SyncState = next.Status, next.ScheduledAt, next.SyncIssue, state
				return nil
			})
		}
		if err != nil {
			return err
		}
		e.markSentNow(s, post.ID)
		e.activity(ctx, s.id, remote, next.Title)
		return nil
	}
	return core.ErrStale
}

// checkResult notices what WordPress silently did not take.
func checkResult(want, got core.RemotePost) *core.Issue {
	switch {
	case got.Status != want.Status && !(want.Status == core.StatusFuture && got.Status == core.StatusPublish && !got.Date.After(want.Date)):
		return warnStatus(want.Status, got.Status)
	case want.FeaturedMedia != 0 && got.FeaturedMedia != want.FeaturedMedia:
		return warnDropped("featured image")
	case !subset(want.Categories, got.Categories):
		return warnDropped("categories")
	case !subset(want.Tags, got.Tags):
		return warnDropped("tags")
	}
	return nil
}

func (e *Engine) activity(ctx context.Context, profileID string, r core.RemotePost, title string) {
	what := map[string]string{core.StatusPublish: "published", core.StatusFuture: "scheduled", core.StatusPending: "submitted for review",
		core.StatusDraft: "saved as a draft", core.StatusPrivate: "published privately", core.StatusTrash: "moved to the trash"}[r.Status]
	if what == "" {
		what = "sent"
	}
	if err := e.store.LogActivity(ctx, profileID, "sync", "\""+title+"\" "+what+" on the site"); err != nil && ctx.Err() == nil {
		e.log.Warn("log activity", "err", err)
	}
	e.bump(profileID)
}

// markSentNow tells pulls that started earlier to leave the post alone: their
// copy may be older than what was just sent.
func (e *Engine) markSentNow(s *site, postID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s.seq++
	s.sent[postID] = s.seq
}

// conflict stops the send: the site's copy has changes the user could lose.
func (e *Engine) conflict(ctx context.Context, s *site, postID string, theirs core.RemotePost, fields []field) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return e.setConflict(ctx, s, postID, theirs, fields)
}

func (e *Engine) setConflict(ctx context.Context, s *site, postID string, theirs core.RemotePost, fields []field) error {
	issue := issueConflict(names(fields))
	change := func(p *core.Post) error {
		p.SyncState, p.Theirs, p.SyncIssue = core.SyncConflict, &theirs, &issue
		p.RemoteStatus, p.Link, p.RemoteModified = theirs.Status, theirs.Link, timePtr(theirs.Modified)
		return nil
	}
	_, err := e.store.UnqueuePost(ctx, postID, change) // drops blocked items
	if errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrBusy) {
		_, err = e.store.SetPostSync(ctx, postID, change)
	}
	e.bump(s.id)
	e.log.Info("conflict", "profile", s.id, "post", postID, "fields", len(fields))
	return err
}

// vanished handles a post deleted from the site for good. An unchanged story
// follows into the local trash; a changed one keeps its text and needs the user.
// Either way it is no longer linked to the site.
func (e *Engine) vanished(ctx context.Context, s *site, postID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	post, err := e.store.GetPost(ctx, postID)
	if err != nil {
		return err
	}
	if post.Theirs != nil && post.SyncState == core.SyncConflict {
		if err := e.keepVersion(ctx, post.ID, readable(post.Theirs.Title), post.Theirs.Content, "conflict"); err != nil {
			return err
		}
	}
	change := func(p *core.Post) error {
		clean := p.SyncState == core.SyncSynced
		p.WPID, p.RemoteStatus, p.Base, p.Theirs, p.Link, p.RemoteModified, p.PublishedAt = 0, "", nil, nil, "", nil, nil
		p.ScheduledAt = nil
		if clean {
			p.Status, p.SyncState, p.SyncIssue = core.StatusTrash, core.SyncLocal, nil
		} else {
			p.Status, p.SyncState, p.SyncIssue = core.StatusDraft, core.SyncError, new(issueDeletedThere())
		}
		return nil
	}
	_, err = e.store.UnqueuePost(ctx, postID, change)
	if errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrBusy) {
		_, err = e.store.SetPostSync(ctx, postID, change)
	}
	e.bump(s.id)
	return err
}

// trash moves the story to the site's trash, unless someone changed it there.
func (e *Engine) trash(ctx context.Context, s *site, item core.OutboxItem, pl *payload) error {
	post, err := e.store.GetPost(ctx, item.PostID)
	if errors.Is(err, core.ErrNotFound) {
		return e.trashOrphan(ctx, s, pl.WPID)
	}
	if err != nil || obsolete(post) {
		return err
	}
	_, cred, err := e.account(ctx, post.ProfileID)
	if err != nil {
		return err
	}
	if post.WPID == 0 { // a creation whose answer was lost
		found, err := e.findDraft(ctx, s, cred, post)
		if err != nil || found == nil {
			if err == nil {
				err = e.trashedHere(ctx, s, post.ID, nil)
			}
			return err
		}
		post.WPID = found.ID
	}
	remote, err := e.wp.GetPost(ctx, cred, post.WPID)
	e.note(s, err)
	if errors.Is(err, core.ErrNotFound) {
		return e.trashedHere(ctx, s, post.ID, nil)
	}
	if err != nil {
		return err
	}
	if remote.Status != core.StatusTrash {
		if post.Base != nil {
			// What the user wants is the copy they saw: any change there conflicts.
			if v := judge(remote, post.Base, nil, *post.Base); len(v.conflict)+len(v.theirs) > 0 {
				return e.conflict(ctx, s, post.ID, remote, append(v.conflict, v.theirs...))
			}
		}
		err = e.wp.TrashPost(ctx, cred, post.WPID)
		e.note(s, err)
		if errors.Is(err, core.ErrNotFound) {
			return e.trashedHere(ctx, s, post.ID, nil)
		}
		if err != nil {
			return err
		}
		if after, err := e.wp.GetPost(ctx, cred, post.WPID); err == nil {
			remote = after
		} else {
			// Trashed, but the copy could not be read: the one from before will do.
			remote.Status, remote.Slug = core.StatusTrash, remote.Slug+"__trashed"
		}
	}
	return e.trashedHere(ctx, s, post.ID, &remote)
}

// trashedHere records the end of a trash item: remote is the site's trashed
// copy, or nil when the site does not have the story.
func (e *Engine) trashedHere(ctx context.Context, s *site, postID string, remote *core.RemotePost) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	post, err := e.store.GetPost(ctx, postID)
	if err != nil {
		return err
	}
	equal := remote != nil && e.equalsSite(ctx, s, post, *remote)
	_, err = e.store.SetPostSync(ctx, postID, func(p *core.Post) error {
		if p.SyncState != core.SyncQueued {
			return nil // a newer submit took over
		}
		p.Status, p.ScheduledAt, p.SyncIssue, p.Theirs = core.StatusTrash, nil, nil, nil
		if remote == nil {
			p.WPID, p.RemoteStatus, p.Base, p.Link, p.SyncState = 0, "", nil, "", core.SyncLocal
			return nil
		}
		setSynced(p, *remote)
		p.SyncState = core.SyncDirty
		if equal && p.Revision == post.Revision {
			p.SyncState = core.SyncSynced
		}
		return nil
	})
	if err == nil && remote != nil {
		e.markSentNow(s, postID)
		e.activity(ctx, s.id, *remote, post.Title)
	}
	return err
}

// trashOrphan trashes the site copy of a story that is no longer on this computer.
func (e *Engine) trashOrphan(ctx context.Context, s *site, wpID int64) error {
	if wpID == 0 {
		return nil
	}
	_, cred, err := e.account(ctx, s.id)
	if err != nil {
		return err
	}
	err = e.wp.TrashPost(ctx, cred, wpID)
	e.note(s, err)
	if errors.Is(err, core.ErrNotFound) {
		return nil
	}
	return err
}

// findDraft looks for the draft an interrupted creation may have left.
func (e *Engine) findDraft(ctx context.Context, s *site, cred core.Credentials, post core.Post) (*core.RemotePost, error) {
	found, _, err := e.wp.ListPosts(ctx, cred, core.RemoteQuery{Slug: draftSlug(post.ID), PerPage: 1})
	e.note(s, err)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// tidy runs after the user cancelled a send that may have created a draft on the
// site: the draft is linked to the story, and its temporary slug removed.
func (e *Engine) tidy(ctx context.Context, s *site, item core.OutboxItem) error {
	post, err := e.store.GetPost(ctx, item.PostID)
	if errors.Is(err, core.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	_, cred, err := e.account(ctx, post.ProfileID)
	if err != nil {
		return err
	}
	var remote *core.RemotePost
	if post.WPID == 0 {
		if post.Theirs == nil {
			return nil
		}
		if remote, err = e.findDraft(ctx, s, cred, post); err != nil {
			return err
		}
	} else if post.Base != nil && isDraftSlug(post.Base.Slug) {
		r, err := e.wp.GetPost(ctx, cred, post.WPID)
		e.note(s, err)
		if err != nil && !errors.Is(err, core.ErrNotFound) {
			return err
		}
		if err == nil {
			remote = &r
		}
	}
	if remote != nil && isDraftSlug(remote.Slug) && remote.Status != core.StatusTrash {
		r, err := e.wp.UpdatePost(ctx, cred, remote.ID, core.PostWrite{Slug: new("")})
		e.note(s, err)
		if err != nil {
			return err
		}
		remote = &r
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
		if p.SyncState == core.SyncQueued || p.SyncState == core.SyncConflict {
			return nil // sent again meanwhile
		}
		if remote == nil {
			if p.WPID == 0 {
				p.Theirs = nil
			}
			return nil
		}
		setSynced(p, *remote)
		if p.SyncState == core.SyncLocal || p.SyncState == core.SyncSynced {
			p.SyncState = core.SyncDirty
		}
		if p.Status != core.StatusTrash {
			followSite(p, *remote)
		}
		return nil
	})
	e.bump(s.id)
	return err
}
