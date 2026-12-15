package syncer

import (
	"context"
	"errors"
	"slices"
	"time"

	"newsdesk/internal/core"
)

// translate gives the form a story would have on the site, using only what is
// on this computer. Images not uploaded yet and unknown tags get IDs that match
// nothing, so such a story never looks equal to the site's copy.
func (e *Engine) translate(ctx context.Context, s *site, st story, status string, scheduled *time.Time) core.RemotePost {
	_ = s.terms.load(ctx, e.store, s.id)
	r := core.RemotePost{Title: st.Title, Excerpt: st.Excerpt, Slug: st.Slug, Format: format(st.Format), Sticky: st.Sticky,
		Categories: slices.Clone(st.Categories), Tags: s.terms.ids(st.Tags)}
	r.Status, r.Date = desired(status, scheduled)
	if e.companionOn(ctx, s) {
		r.SEO = cloneSEO(st.SEO)
	}
	uploaded := map[string]core.RemoteMedia{}
	for _, id := range core.MediaRefs(st.Content) {
		if m, err := e.store.GetMedia(ctx, id); err == nil && m.WPID > 0 && m.RemoteURL != "" {
			uploaded[id] = core.RemoteMedia{ID: m.WPID, SourceURL: m.RemoteURL}
		}
	}
	r.Content = core.ResolveMediaRefs(st.Content, uploaded)
	if st.FeaturedMediaID != "" {
		r.FeaturedMedia = -1
		if m, err := e.store.GetMedia(ctx, st.FeaturedMediaID); err == nil && m.WPID > 0 {
			r.FeaturedMedia = m.WPID
		}
	}
	return r
}

// companionOn tells whether SEO fields go to the site: only to sites where the
// profile found the companion plugin.
func (e *Engine) companionOn(ctx context.Context, s *site) bool {
	p, err := e.store.GetProfile(ctx, s.id)
	return err == nil && p.HasCompanion
}

func (e *Engine) local(ctx context.Context, s *site, p core.Post) core.RemotePost {
	return e.translate(ctx, s, storyOf(p), p.Status, p.ScheduledAt)
}

// equalsSite tells whether the post, text and status, is what the site has.
func (e *Engine) equalsSite(ctx context.Context, s *site, p core.Post, r core.RemotePost) bool {
	return len(differs(r, e.local(ctx, s, p))) == 0
}

// takeText changes the user's fields of p to the site's copy where they differ,
// and tells whether any did. only limits it to some fields; nil means all.
func (e *Engine) takeText(ctx context.Context, s *site, p *core.Post, r core.RemotePost, only []field) (bool, error) {
	cur := e.translate(ctx, s, storyOf(*p), r.Status, nil)
	changed := false
	in := func(f field) bool { return only == nil || slices.Contains(only, f) }
	set := func(f field, apply func()) {
		if in(f) && !matches(f, r, cur) {
			apply()
			changed = true
		}
	}
	set(fTitle, func() { p.Title = readable(r.Title) })
	if in(fContent) && p.Content != r.Content { // also replaces image placeholders with addresses
		p.Content, changed = r.Content, true
	}
	set(fExcerpt, func() { p.Excerpt = r.Excerpt })
	if in(fSlug) && !isDraftSlug(r.Slug) && baseSlug(p.Slug) != baseSlug(r.Slug) {
		p.Slug, changed = baseSlug(r.Slug), true
	}
	set(fFormat, func() { p.Format = format(r.Format) })
	if in(fSEO) && r.SEO != nil && e.companionOn(ctx, s) {
		// Also records which SEO plugin the site has, for the editor to show. A
		// site without one keeps no text, so the writer's stays.
		seo, next := seoOf(p.Meta), cloneSEO(r.SEO)
		if next.Plugin == seoNone && seo != nil {
			next = &core.SEOFields{Plugin: seoNone, Title: seo.Title, Description: seo.Description, FocusKeyword: seo.FocusKeyword}
		}
		if seo == nil || *seo != *next {
			p.Meta, changed = withSEO(p.Meta, next), true
		}
	}
	set(fSticky, func() { p.Sticky = r.Sticky })
	if in(fCategories) && !sameSet(cur.Categories, r.Categories) {
		p.Categories, changed = slices.Clone(r.Categories), true
	}
	if in(fTags) && !sameSet(cur.Tags, r.Tags) {
		names, ok := s.terms.names(r.Tags)
		if !ok {
			return false, errUnknownTag
		}
		p.Tags, changed = names, true
	}
	if in(fFeatured) && cur.FeaturedMedia != r.FeaturedMedia {
		p.FeaturedMediaID, changed = "", true
		if r.FeaturedMedia > 0 {
			m, err := e.store.GetMediaByWPID(ctx, s.id, r.FeaturedMedia)
			if err != nil {
				return false, err
			}
			p.FeaturedMediaID = m.ID
		}
	}
	return changed, nil
}

// setSynced copies the site's copy into the engine's fields of p.
func setSynced(p *core.Post, r core.RemotePost) {
	p.WPID, p.RemoteStatus, p.Link = r.ID, r.Status, r.Link
	p.Base, p.Theirs = &r, nil
	p.RemoteModified = timePtr(r.Modified)
	p.PublishedAt = nil
	if r.Status == core.StatusPublish || r.Status == core.StatusPrivate {
		p.PublishedAt = timePtr(r.Date)
	}
	if p.AuthorID == 0 {
		p.AuthorID = r.AuthorID
	}
}

// followSite makes the post's status that of the site's copy.
func followSite(p *core.Post, r core.RemotePost) {
	p.Status, p.ScheduledAt = r.Status, nil
	if r.Status == core.StatusFuture {
		p.ScheduledAt = timePtr(r.Date)
	}
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// attempt is the copy we tried to write and whose answer was lost. Outside a
// conflict, Post.Theirs holds it.
func attempt(p core.Post) *core.RemotePost {
	if p.SyncState == core.SyncConflict {
		return nil
	}
	return p.Theirs
}

// keepVersion adds a history entry unless the newest one already has this text.
func (e *Engine) keepVersion(ctx context.Context, postID, title, content, reason string) error {
	vs, _, err := e.store.ListPostVersionsPage(ctx, postID, 200, 0)
	if err != nil {
		return err
	}
	for _, v := range vs {
		if v.Reason == "autosave" {
			continue // autosaves are pruned
		}
		if full, err := e.store.GetPostVersion(ctx, v.ID); err == nil && full.Title == title && full.Content == content {
			return nil
		}
		break
	}
	_, err = e.store.AddPostVersion(ctx, core.PostVersion{PostID: postID, Title: title, Content: content, Reason: reason, CreatedAt: e.now()})
	return err
}

func newID() string { return randText() }

// obsolete tells whether a post's outbox item lost its purpose: the post was
// sent, cancelled or is in conflict. Items of blocked posts (error) stay valid.
func obsolete(p core.Post) bool {
	return p.SyncState != core.SyncQueued && p.SyncState != core.SyncError
}

var errNotQueued = errors.New("nothing is waiting to be sent for this story")
