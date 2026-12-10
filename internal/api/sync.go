package api

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"newsdesk/internal/core"
)

// Everything that reaches the site goes through the sync engine.

func (s *server) submitPost(w http.ResponseWriter, r *http.Request) error {
	var in core.SubmitRequest
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Revision <= 0 {
		return invalid("The revision is missing.")
	}
	if !slices.Contains([]string{core.StatusDraft, core.StatusPending, core.StatusFuture, core.StatusPublish, core.StatusPrivate}, in.Status) {
		return invalid("The status must be draft, pending, future, publish or private.")
	}
	switch {
	case in.Status == core.StatusFuture && in.ScheduledAt == nil:
		return invalid("Choose when the story should appear.")
	case in.Status != core.StatusFuture && in.ScheduledAt != nil:
		// Sending it anyway could publish at once what was meant for later.
		return invalid("Only a scheduled story has a time. Choose schedule, or remove the time.")
	case in.ScheduledAt != nil && (in.ScheduledAt.Year() < 2000 || in.ScheduledAt.Year() > 9999):
		return invalid("The time is not valid.")
	}
	if in.ScheduledAt != nil {
		t := in.ScheduledAt.UTC()
		in.ScheduledAt = &t
	}
	return s.syncAction(w, r, func(ctx context.Context, id string) (core.Post, error) { return s.Sync.Submit(ctx, id, in) })
}

func (s *server) cancelPost(w http.ResponseWriter, r *http.Request) error {
	return s.syncAction(w, r, s.Sync.Cancel)
}

func (s *server) retryPost(w http.ResponseWriter, r *http.Request) error {
	return s.syncAction(w, r, s.Sync.Retry)
}

func (s *server) trashPost(w http.ResponseWriter, r *http.Request) error {
	return s.syncAction(w, r, s.Sync.Trash)
}

// restorePost brings a story out of the trash as a draft: here only when it was
// never on the site, else by a submit.
func (s *server) restorePost(w http.ResponseWriter, r *http.Request) error {
	return s.syncAction(w, r, func(ctx context.Context, id string) (core.Post, error) {
		p, err := s.Store.SetPostSync(ctx, id, func(p *core.Post) error {
			switch {
			case p.Status != core.StatusTrash:
				return errNotTrashed
			case p.WPID != 0 || p.RemoteStatus != "" || p.SyncState == core.SyncQueued:
				return errOnSite
			}
			p.Status, p.SyncState, p.SyncIssue, p.ScheduledAt = core.StatusDraft, core.SyncLocal, nil, nil
			return nil
		})
		if errors.Is(err, errOnSite) {
			p, err = s.Store.GetPost(ctx, id)
			if err == nil {
				p, err = s.Sync.Submit(ctx, id, core.SubmitRequest{Revision: p.Revision, Status: core.StatusDraft})
			}
		} else if err == nil {
			s.Sync.Changed(p.ProfileID)
		}
		return p, err
	})
}

var (
	errNotTrashed = &apiError{http.StatusConflict, "stale", "This story is not in the trash any more.", nil}
	errOnSite     = &apiError{} // internal signal
)

// syncAction runs one story action. A story that exists but has nothing to act
// on is stale, not missing.
func (s *server) syncAction(w http.ResponseWriter, r *http.Request, act func(context.Context, string) (core.Post, error)) error {
	ctx := context.WithoutCancel(r.Context())
	id := r.PathValue("id")
	lock := s.story(id)
	lock.RLock()
	defer lock.RUnlock()
	p, err := act(ctx, id)
	if isNotFound(err) {
		if _, getErr := s.Store.GetPost(ctx, id); getErr == nil {
			err = &apiError{http.StatusConflict, "stale", "There is nothing waiting to be sent for this story.", nil}
		}
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, normalPost(p))
}

func (s *server) getConflict(w http.ResponseWriter, r *http.Request) error {
	p, err := s.Store.GetPost(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if p.SyncState != core.SyncConflict || p.Theirs == nil {
		return core.ErrNotFound
	}
	return writeJSON(w, http.StatusOK, map[string]any{"mine": normalPost(p), "theirs": normalRemote(p.Theirs), "base": normalRemote(p.Base)})
}

func (s *server) resolveConflict(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Choice string `json:"choice"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if !slices.Contains([]string{core.ResolveMine, core.ResolveTheirs, core.ResolveCopy}, in.Choice) {
		return invalid("The choice must be mine, theirs or copy.")
	}
	id := r.PathValue("id")
	lock := s.story(id)
	lock.RLock()
	defer lock.RUnlock()
	p, copyID, err := s.Sync.Resolve(context.WithoutCancel(r.Context()), id, in.Choice)
	if err != nil {
		return err
	}
	out := map[string]any{"post": normalPost(p)}
	if copyID != "" {
		out["copyId"] = copyID
	}
	return writeJSON(w, http.StatusOK, out)
}

func (s *server) syncStatus(w http.ResponseWriter, r *http.Request) error {
	if _, err := query(r); err != nil {
		return err
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	status, err := s.Sync.Status(r.Context(), p.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, status)
}

func (s *server) syncNow(w http.ResponseWriter, r *http.Request) error {
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	s.Sync.SyncNow(p.ID)
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func (s *server) listOutbox(w http.ResponseWriter, r *http.Request) error {
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	items, err := s.Store.ListOutbox(r.Context(), p.ID)
	if err != nil {
		return err
	}
	type entry struct {
		core.OutboxItem
		Post *core.Post `json:"post"`
	}
	posts := map[string]*core.Post{}
	out := make([]entry, 0, len(items))
	for _, i := range items {
		post, seen := posts[i.PostID]
		if !seen && i.PostID != "" {
			p, err := s.Store.GetPost(r.Context(), i.PostID)
			if err == nil {
				p = normalPost(p)
				p.Content, p.Base, p.Theirs = "", nil, nil // as in lists
				post = &p
			} else if !isNotFound(err) {
				return err
			}
			posts[i.PostID] = post
		}
		out = append(out, entry{i, post})
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// siteSearch reads search and page and gives the site a limited time.
func (s *server) siteSearch(r *http.Request) (context.Context, context.CancelFunc, string, int, error) {
	q, err := query(r, "search", "page")
	if err != nil {
		return nil, nil, "", 0, err
	}
	text, err := search(q)
	if err != nil {
		return nil, nil, "", 0, err
	}
	page, err := number(q, "page", 1, 10000, 1)
	if err != nil {
		return nil, nil, "", 0, err
	}
	if _, err := s.profile(r); err != nil {
		return nil, nil, "", 0, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), siteTimeout)
	return ctx, cancel, text, page, nil
}

func (s *server) searchSitePosts(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel, text, page, err := s.siteSearch(r)
	if err != nil {
		return err
	}
	defer cancel()
	items, total, err := s.Sync.SearchPosts(ctx, r.PathValue("id"), text, page)
	if err != nil {
		return err
	}
	if items == nil {
		items = []core.SitePost{}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *server) importSitePost(w http.ResponseWriter, r *http.Request) error {
	wpID, err := pathID(r, "wpId")
	if err != nil {
		return err
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), siteTimeout)
	defer cancel()
	post, err := s.Sync.ImportPost(ctx, p.ID, wpID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, normalPost(post))
}
