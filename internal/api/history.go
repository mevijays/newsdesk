package api

import (
	"context"
	"sync"
	"time"

	"newsdesk/internal/core"
)

// historyGap is how long autosaves go without a history entry.
const historyGap = 5 * time.Minute

// history remembers the newest entry of each story, so that most autosaves need
// no lookup. Entries only ever get newer (the sync engine adds its own), so a
// remembered time that is recent is always right.
type history struct {
	mu     sync.Mutex
	recent map[string]time.Time
}

// keepVersion adds the history entry that a save calls for: for a manual save
// the text after it, unless the newest entry holds that text already; for an
// autosave the text before it, when the newest entry is older than historyGap;
// before AI text is applied (before_ai) the text before the save, unless the
// newest entry is that same text kept for the same reason.
func (s *server) keepVersion(ctx context.Context, before, after core.Post, reason string) error {
	now := s.Now().UTC()
	v := core.PostVersion{PostID: after.ID, Title: after.Title, Content: after.Content, Reason: reason, CreatedAt: now}
	if reason == "before_ai" {
		v.Title, v.Content = before.Title, before.Content
		newest, err := s.newestVersion(ctx, after.ID)
		if err != nil || v.Title == "" && v.Content == "" || newest != nil && newest.Reason == reason && newest.Title == v.Title && newest.Content == v.Content {
			return err
		}
	} else if reason == "manual" {
		if newest, err := s.newestVersion(ctx, after.ID); err != nil || newest != nil && newest.Title == v.Title && newest.Content == v.Content {
			return err
		}
	} else {
		if before.Title == after.Title && before.Content == after.Content {
			return nil
		}
		h := &s.history
		h.mu.Lock()
		defer h.mu.Unlock()
		if within(h.recent[after.ID], now) {
			return nil
		}
		vs, _, err := s.Store.ListPostVersionsPage(ctx, after.ID, 1, 0)
		if err != nil {
			return err
		}
		if len(vs) > 0 && within(vs[0].CreatedAt, now) {
			h.remember(after.ID, vs[0].CreatedAt, now)
			return nil
		}
		h.remember(after.ID, now, now)
		if before.Title == "" && before.Content == "" { // nothing to go back to yet
			return nil
		}
		v.Title, v.Content = before.Title, before.Content
	}
	_, err := s.Store.AddPostVersion(ctx, v)
	return err
}

func within(t, now time.Time) bool {
	d := now.Sub(t)
	return d < historyGap && d > -historyGap
}

// remember needs h.mu.
func (h *history) remember(id string, t, now time.Time) {
	if len(h.recent) > 1000 {
		for k, v := range h.recent {
			if !within(v, now) {
				delete(h.recent, k)
			}
		}
	}
	h.recent[id] = t
}

func (s *server) newestVersion(ctx context.Context, postID string) (*core.PostVersion, error) {
	vs, _, err := s.Store.ListPostVersionsPage(ctx, postID, 1, 0)
	if err != nil || len(vs) == 0 {
		return nil, err
	}
	v, err := s.Store.GetPostVersion(ctx, vs[0].ID)
	return &v, err
}
