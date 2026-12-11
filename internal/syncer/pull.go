package syncer

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"time"

	"newsdesk/internal/core"
)

const (
	pageSize    = 50
	pagePause   = 200 * time.Millisecond // between pages, to be kind to small hosts
	overlap     = 10 * time.Minute       // of the cursor; WordPress's filter excludes the exact second
	sweepSize   = 10                     // local posts read again per pull, to notice deletions
	firstOpen   = 5000                   // pending and scheduled stories on the first pull
	firstDrafts = 1000
	firstLive   = 200 // most recently changed published stories on the first pull
	laterLimit  = 2000
)

// Where the pull cursor lives: Profile.LastSyncAt holds the site's time (by its
// own clock, see siteNow) at the start of the last complete pull. The next pull
// asks for posts modified after it, minus an overlap. A cursor that lies ahead
// of the site's time means it was written with a wrong clock, and the pull
// starts over.

// pullSite runs a pull, or only the scheduled-story check, in the background.
func (e *Engine) pullSite(ctx context.Context, s *site, full bool) {
	e.mu.Lock()
	s.busy = s.busy || full
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		s.pulling, s.busy, s.choresAt = false, s.sending && s.busy, e.now()
		if full {
			s.pulledAt = e.now()
		}
		e.mu.Unlock()
		e.kick()
	}()
	prof, cred, err := e.account(ctx, s.id)
	if err == nil && full {
		err = e.pull(ctx, s, prof, cred)
	}
	if err == nil {
		err = e.checkScheduled(ctx, s, prof, cred)
	}
	switch {
	case err == nil || ctx.Err() != nil || errors.Is(err, core.ErrNotFound):
	case isReconnect(err):
		e.needsReconnect(ctx, s, cred, err)
	case errors.Is(err, core.ErrOffline):
	case isSiteWide(err):
		e.setOffline(s, issueOf(err))
	default:
		e.log.Warn("pull failed", "profile", s.id, "err", err)
		e.mu.Lock()
		s.issue = issueOf(err)
		e.mu.Unlock()
	}
}

func (e *Engine) pull(ctx context.Context, s *site, prof core.Profile, cred core.Credentials) error {
	me, err := e.wp.Me(ctx, cred)
	e.note(s, err)
	if err != nil {
		return err
	}
	if me.ID == prof.User.ID && !maps.Equal(me.Capabilities, prof.User.Capabilities) {
		if prof, err = e.store.PatchProfile(ctx, prof.ID, func(p *core.Profile) error {
			p.User.Capabilities, p.User.Roles = me.Capabilities, me.Roles
			return nil
		}); err != nil {
			return err
		}
	}
	start := e.siteNow(s, prof.RestURL)
	e.mu.Lock()
	forceTags := s.pulledAt.IsZero()
	e.mu.Unlock()
	s.terms.mu.Lock()
	forceTags = forceTags && len(s.terms.tags) == 0
	s.terms.mu.Unlock()
	if err := e.refreshTerms(ctx, s, cred, forceTags); err != nil {
		return err
	}
	var author int64
	if !me.Capabilities["edit_others_posts"] {
		author = me.ID
	}
	type group struct {
		statuses []string
		limit    int
	}
	groups := []group{{[]string{core.StatusPending, core.StatusFuture}, firstOpen}, {[]string{core.StatusDraft}, firstDrafts},
		{[]string{core.StatusPublish, core.StatusPrivate}, firstLive}}
	var since time.Time
	if c := prof.LastSyncAt; c != nil && !c.After(start) {
		since = c.Add(-overlap)
		groups = []group{{[]string{core.StatusDraft, core.StatusPending, core.StatusFuture, core.StatusPublish, core.StatusPrivate, core.StatusTrash}, laterLimit}}
	}
	for _, g := range groups {
		seq := e.seqNow(s)
		posts, err := e.fetch(ctx, s, cred, core.RemoteQuery{Statuses: g.statuses, ModifiedAfter: since, AuthorID: author}, g.limit)
		if err != nil {
			return err
		}
		if err := e.applyAll(ctx, s, cred, posts, seq); err != nil {
			return err
		}
	}
	if err := e.recheckWaiting(ctx, s, prof); err != nil {
		return err
	}
	if err := e.sweep(ctx, s, prof, cred); err != nil {
		return err
	}
	if _, err := e.store.PatchProfile(ctx, prof.ID, func(p *core.Profile) error {
		p.LastSyncAt = &start
		return nil
	}); err != nil {
		return err
	}
	e.bump(s.id)
	return nil
}

func (e *Engine) seqNow(s *site) uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return s.seq
}

var errShifted = errors.New("the site's list of stories kept changing")

// fetch returns up to limit posts of a query. When all of them fit, it pages by
// ID, a stable order. Otherwise it takes the most recently modified, and where
// two pages meet at the same modified time it also fetches every post of that
// second by ID: WordPress orders equal times differently on each call, so the
// pages could overlap and skip posts (bulk edits give many posts one time).
// When posts drop out of the list meanwhile, later pages shift, so it starts again.
func (e *Engine) fetch(ctx context.Context, s *site, cred core.Credentials, q core.RemoteQuery, limit int) ([]core.RemotePost, error) {
	for range 3 {
		q.ByID = true
		pages, total, err := e.pages(ctx, s, cred, q, limit, true)
		if err == nil && total > limit {
			q.ByID = false
			pages, _, err = e.pages(ctx, s, cred, q, limit, false)
		}
		var out []core.RemotePost
		for i, page := range pages {
			out = append(out, page...)
			if q.ByID || err != nil || i+1 == len(pages) || len(page) == 0 || len(pages[i+1]) == 0 {
				continue
			}
			if t := page[len(page)-1].Modified; t.Equal(pages[i+1][0].Modified) {
				tie := q
				tie.ByID, tie.ModifiedAfter, tie.ModifiedBefore = true, t.Add(-time.Second), t.Add(time.Second)
				var same [][]core.RemotePost
				if same, _, err = e.pages(ctx, s, cred, tie, math.MaxInt, false); err == nil {
					out = append(out, slices.Concat(same...)...)
				}
			}
		}
		if errors.Is(err, errShifted) {
			continue
		}
		if err != nil {
			return nil, err
		}
		seen := map[int64]bool{}
		return slices.DeleteFunc(out, func(p core.RemotePost) bool {
			dup := seen[p.ID]
			seen[p.ID] = true
			return dup
		}), nil
	}
	return nil, errShifted
}

// pages lists the pages of q until limit posts or the end. With firstOnly it
// stops after the first page when the whole list would not fit in limit.
func (e *Engine) pages(ctx context.Context, s *site, cred core.Credentials, q core.RemoteQuery, limit int, firstOnly bool) ([][]core.RemotePost, int, error) {
	var out [][]core.RemotePost
	first, n := -1, 0
	for page := 1; n < limit; page++ {
		q.Page, q.PerPage = page, pageSize
		posts, total, err := e.wp.ListPosts(ctx, cred, q)
		e.note(s, err)
		if err != nil {
			return nil, 0, err
		}
		if first < 0 {
			first = total
		} else if total < first {
			return nil, 0, errShifted
		}
		out, n = append(out, posts), n+len(posts)
		if page*pageSize >= total || firstOnly && total > limit {
			break
		}
		select {
		case <-ctx.Done():
			return nil, 0, ctx.Err()
		case <-time.After(pagePause):
		}
	}
	return out, first, nil
}

// applyAll stores what the site sent, oldest first, so that recent stories are
// also the most recently updated here.
func (e *Engine) applyAll(ctx context.Context, s *site, cred core.Credentials, posts []core.RemotePost, seq uint64) error {
	if len(posts) == 0 {
		return nil
	}
	var media, authors, tags []int64
	for _, p := range posts {
		media, tags = append(media, p.FeaturedMedia), append(tags, p.Tags...)
		authors = append(authors, p.AuthorID)
	}
	if err := e.mediaRows(ctx, s, cred, media); err != nil {
		return err
	}
	if !s.terms.knowsTags(tags) {
		if err := e.refreshTerms(ctx, s, cred, true); err != nil {
			return err
		}
	}
	if err := e.authorNames(ctx, s, cred, authors); err != nil {
		return err
	}
	for _, p := range slices.Backward(posts) {
		if err := e.apply(ctx, s, p, seq); err != nil {
			if ctx.Err() != nil {
				return err
			}
			e.log.Warn("story from the site not stored", "profile", s.id, "wp", p.ID, "err", err)
		}
	}
	return nil
}

func (e *Engine) authorNames(ctx context.Context, s *site, cred core.Credentials, ids []int64) error {
	e.mu.Lock()
	ids = slices.DeleteFunc(slices.Clone(ids), func(id int64) bool {
		_, known := s.authors[id]
		return known || id <= 0
	})
	e.mu.Unlock()
	if len(ids) == 0 {
		return nil
	}
	found, err := e.wp.UserNames(ctx, cred, ids)
	e.note(s, err)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, id := range ids {
		s.authors[id] = found[id] // "" for people the account may not see
	}
	return nil
}

func (e *Engine) authorName(s *site, id int64) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return s.authors[id]
}

// apply brings one copy from the site into the local post. It never overwrites a
// local edit: a changed post whose site copy changed too becomes a conflict.
// seq is from before the copy was read; a send that finished since is newer.
func (e *Engine) apply(ctx context.Context, s *site, r core.RemotePost, seq uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for range 3 {
		post, err := e.store.GetPostByWPID(ctx, s.id, r.ID)
		if errors.Is(err, core.ErrNotFound) {
			return e.adopt(ctx, s, r)
		}
		if err != nil {
			return err
		}
		e.mu.Lock()
		newer := s.sent[post.ID] > seq
		e.mu.Unlock()
		if post.SyncState == core.SyncQueued || newer {
			return nil // the sender compares itself
		}
		if err = e.merge(ctx, s, post, r); !errors.Is(err, core.ErrStale) {
			return err
		}
	}
	return core.ErrStale
}

// adopt stores a story that is new to this computer.
func (e *Engine) adopt(ctx context.Context, s *site, r core.RemotePost) error {
	if r.Status == core.StatusTrash || isDraftSlug(r.Slug) {
		return nil // a draft being created, maybe from another computer
	}
	p := core.Post{ID: newID(), ProfileID: s.id, AuthorID: r.AuthorID, AuthorName: e.authorName(s, r.AuthorID), Format: "standard"}
	if _, err := e.takeText(ctx, s, &p, r, nil); err != nil {
		return err
	}
	setSynced(&p, r)
	followSite(&p, r)
	p.SyncState = core.SyncSynced
	_, err := e.store.SavePost(ctx, p)
	e.bump(s.id)
	return err
}

func (e *Engine) merge(ctx context.Context, s *site, post core.Post, r core.RemotePost) error {
	if post.Base != nil && len(differs(r, *post.Base)) == 0 && post.SyncState != core.SyncConflict {
		return e.refreshMeta(ctx, s, post, r)
	}
	switch post.SyncState {
	case core.SyncConflict:
		if post.Theirs != nil && len(differs(r, *post.Theirs)) == 0 || !e.equalsSite(ctx, s, post, r) {
			// Theirs stays the copy the user is comparing; see Resolve.
			return nil
		}
		return e.rebase(ctx, s, post, r)
	case core.SyncSynced, core.SyncLocal:
		return e.take(ctx, s, post, r)
	}
	if r.Status == core.StatusTrash {
		return e.goneThere(ctx, s, post, r)
	}
	v := judge(r, post.Base, attempt(post), e.local(ctx, s, post))
	if len(v.conflict) > 0 {
		return e.setConflict(ctx, s, post.ID, r, v.conflict)
	}
	if len(v.theirs) > 0 {
		return e.mergeTheirs(ctx, s, post, r, v.theirs)
	}
	return e.rebase(ctx, s, post, r)
}

// mergeTheirs takes into a changed post what only the site changed, and rebases
// it. If the user edits meanwhile it waits: Base stays, so the next look at the
// post or its send finds the same.
func (e *Engine) mergeTheirs(ctx context.Context, s *site, post core.Post, r core.RemotePost, theirs []field) error {
	next := post
	changed, err := e.takeText(ctx, s, &next, r, theirs)
	if err != nil || !changed {
		if err == nil {
			err = e.rebase(ctx, s, post, r)
		}
		return err
	}
	e.rebaseFields(ctx, s, &next, post, r)
	_, err = e.store.SavePost(ctx, next)
	if errors.Is(err, core.ErrStale) {
		return nil
	}
	e.bump(s.id)
	return err
}

// refreshMeta stores details that are not the story itself, when they changed.
func (e *Engine) refreshMeta(ctx context.Context, s *site, post core.Post, r core.RemotePost) error {
	name := e.authorName(s, r.AuthorID)
	if post.Link == r.Link && post.RemoteModified != nil && post.RemoteModified.Equal(r.Modified) && post.AuthorName == name && post.RemoteStatus == r.Status {
		return nil
	}
	_, err := e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
		p.Link, p.RemoteModified, p.AuthorName, p.RemoteStatus = r.Link, timePtr(r.Modified), name, r.Status
		p.Base = &r
		return nil
	})
	e.bump(s.id)
	return err
}

// take replaces an unchanged local post with the site's copy. The old text goes
// to the history first. ErrStale means the user edited meanwhile.
func (e *Engine) take(ctx context.Context, s *site, post core.Post, r core.RemotePost) error {
	next := post
	changed, err := e.takeText(ctx, s, &next, r, nil)
	if err != nil {
		return err
	}
	setSynced(&next, r)
	followSite(&next, r)
	next.AuthorName, next.SyncState, next.SyncIssue = e.authorName(s, r.AuthorID), core.SyncSynced, nil
	if !changed {
		_, err = e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
			if p.Revision != post.Revision {
				return core.ErrStale
			}
			p.WPID, p.RemoteStatus, p.Link, p.Base, p.Theirs = next.WPID, next.RemoteStatus, next.Link, next.Base, nil
			p.RemoteModified, p.PublishedAt, p.AuthorID, p.AuthorName = next.RemoteModified, next.PublishedAt, next.AuthorID, next.AuthorName
			p.Status, p.ScheduledAt, p.SyncState, p.SyncIssue = next.Status, next.ScheduledAt, next.SyncState, nil
			return nil
		})
	} else {
		if post.Title != next.Title || post.Content != next.Content {
			if err := e.keepVersion(ctx, post.ID, post.Title, post.Content, "before_sync"); err != nil {
				return err
			}
		}
		_, err = e.store.SavePost(ctx, next)
	}
	e.bump(s.id)
	return err
}

// rebase makes the site's copy the new Base of a changed post, when the site's
// changes take nothing from the user: the same as theirs, our own lost write, or
// WordPress publishing a scheduled story.
func (e *Engine) rebase(ctx context.Context, s *site, post core.Post, r core.RemotePost) error {
	_, err := e.store.SetPostSync(ctx, post.ID, func(p *core.Post) error {
		e.rebaseFields(ctx, s, p, post, r)
		return nil
	})
	e.bump(s.id)
	return err
}

// rebaseFields makes r the base of p, which was read as post.
func (e *Engine) rebaseFields(ctx context.Context, s *site, p *core.Post, post core.Post, r core.RemotePost) {
	if p.Base == nil || p.Status == p.Base.Status {
		followSite(p, r) // the user did not ask for another status
	}
	setSynced(p, r)
	p.AuthorName = e.authorName(s, r.AuthorID)
	if p.SyncIssue != nil && (p.SyncIssue.Code == core.IssueNotPublished || p.SyncState == core.SyncConflict) {
		p.SyncIssue = nil
	}
	if p.SyncState == core.SyncConflict {
		p.SyncState = core.SyncDirty
	}
	if p.Revision == post.Revision && p.SyncState != core.SyncError && e.equalsSite(ctx, s, *p, r) {
		p.SyncState = core.SyncSynced
	}
}

// goneThere handles a changed post that someone moved to the site's trash.
func (e *Engine) goneThere(ctx context.Context, s *site, post core.Post, r core.RemotePost) error {
	change := func(p *core.Post) error {
		setSynced(p, r)
		p.Status, p.ScheduledAt, p.SyncState, p.SyncIssue = core.StatusDraft, nil, core.SyncError, new(issueTrashedThere())
		return nil
	}
	_, err := e.store.UnqueuePost(ctx, post.ID, change)
	if errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrBusy) {
		_, err = e.store.SetPostSync(ctx, post.ID, change)
	}
	e.bump(s.id)
	return err
}

// sweep reads a few local stories from the site again, in turn, plus those
// marked for it. A story deleted for good on the site appears in no list, and
// this is how it is noticed.
func (e *Engine) sweep(ctx context.Context, s *site, prof core.Profile, cred core.Credentials) error {
	e.mu.Lock()
	offset, ids := s.sweep, slices.Collect(maps.Keys(s.recheck))
	clear(s.recheck)
	e.mu.Unlock()
	page, err := e.store.ListPosts(ctx, core.PostFilter{ProfileID: prof.ID, Sort: "title", Limit: sweepSize, Offset: offset,
		RemoteStatuses: []string{core.StatusDraft, core.StatusPending, core.StatusFuture, core.StatusPublish, core.StatusPrivate, core.StatusTrash}})
	if err != nil {
		return err
	}
	e.mu.Lock()
	s.sweep = offset + len(page.Items)
	if len(page.Items) < sweepSize {
		s.sweep = 0
	}
	e.mu.Unlock()
	for _, p := range page.Items {
		ids = append(ids, p.ID)
	}
	for _, id := range ids {
		p, err := e.store.GetPost(ctx, id)
		if errors.Is(err, core.ErrNotFound) || err == nil && (p.WPID == 0 || p.SyncState == core.SyncQueued) {
			continue
		}
		if err != nil {
			return err
		}
		seq := e.seqNow(s)
		r, err := e.wp.GetPost(ctx, cred, p.WPID)
		e.note(s, err)
		switch {
		case cannotEdit(err):
			if err := e.readOnly(ctx, s, cred, p.ID, p.WPID); err != nil {
				return err
			}
		case errors.Is(err, core.ErrNotFound):
			if err := e.vanished(ctx, s, p.ID); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := e.applyAll(ctx, s, cred, []core.RemotePost{r}, seq); err != nil {
				return err
			}
		}
	}
	return nil
}
