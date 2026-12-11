package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"newsdesk/internal/core"
)

const (
	actSave  = "save_post"
	actTrash = "trash_post"

	serverAttempts = 5 // 5xx answers before an item is blocked
	stuckAttempts  = 5 // broken connections on one story before the user is told
)

// payload is the private part of an outbox item.
type payload struct {
	Revision    int64      `json:"revision,omitempty"`
	Story       *story     `json:"story,omitempty"` // what the user approved
	Status      string     `json:"status,omitempty"`
	ScheduledAt *time.Time `json:"scheduledAt,omitempty"`
	Held        bool       `json:"held,omitempty"`  // waited for its time here, see schedule.go
	Fails       int        `json:"fails,omitempty"` // server errors so far
	Tidy        bool       `json:"tidy,omitempty"`  // only clean up after a cancelled send, see send.go
	WPID        int64      `json:"wpId,omitempty"`  // trash_post: the site's ID, for a post deleted here
}

func encode(pl payload) json.RawMessage {
	b, _ := json.Marshal(pl) // plain data, cannot fail
	return b
}

// holdError keeps an item waiting until a time, without counting an attempt.
type holdError struct{ until time.Time }

func (h holdError) Error() string { return "waiting until " + h.until.Format(time.RFC3339) }

// sendSite works through the site's due items one by one, in order.
func (e *Engine) sendSite(ctx context.Context, s *site) {
	sent := false
	defer func() {
		e.mu.Lock()
		s.sending, s.busy = false, s.pulling && s.busy
		if sent {
			s.wantPull = true
		}
		e.mu.Unlock()
		e.kick()
	}()
	for ctx.Err() == nil {
		item, next, err := e.claim(ctx, s)
		if err != nil {
			if ctx.Err() == nil {
				e.log.Error("read outbox", "profile", s.id, "err", err)
			}
			next = e.now().Add(tickEvery)
		}
		if item == nil {
			e.mu.Lock()
			s.nextDue = next
			e.mu.Unlock()
			return
		}
		e.mu.Lock()
		s.busy = true
		e.mu.Unlock()
		goOn := e.process(ctx, s, *item)
		sent = true
		e.mu.Lock()
		stop := !s.online
		e.mu.Unlock()
		if stop || !goOn {
			return
		}
	}
}

// claim marks the first due item running. Items of one post run in order, and a
// later item waits while an earlier one is not done. Without a due item it
// returns when the next one is due.
func (e *Engine) claim(ctx context.Context, s *site) (*core.OutboxItem, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items, err := e.store.ListOutbox(ctx, s.id)
	if err != nil {
		return nil, time.Time{}, err
	}
	now, next := e.now(), e.now().Add(24*time.Hour)
	waiting := map[string]bool{}
	for _, it := range items {
		if waiting[it.PostID] {
			continue
		}
		if it.PostID != "" {
			waiting[it.PostID] = true
		}
		if it.State != "queued" {
			continue
		}
		if it.NextAttemptAt.After(now) {
			next = minTime(next, it.NextAttemptAt)
			continue
		}
		it.State = "running"
		if err := e.store.UpdateOutbox(ctx, it); err != nil {
			return nil, now, err
		}
		e.bump(s.id)
		return &it, now, nil
	}
	return nil, next, nil
}

// process sends one item. It returns false when the next items cannot be sent
// either until the user acts, such as connecting again.
func (e *Engine) process(ctx context.Context, s *site, item core.OutboxItem) bool {
	var pl payload
	err := json.Unmarshal(item.Payload, &pl)
	if err == nil {
		switch {
		case item.Action == actTrash:
			err = e.trash(ctx, s, item, &pl)
		case item.Action == actSave && pl.Tidy:
			err = e.tidy(ctx, s, item)
		case item.Action == actSave && pl.Story != nil:
			err = e.save(ctx, s, item, &pl)
		default:
			err = errors.New("unknown outbox item")
		}
	}
	return e.settle(ctx, s, item, pl, err)
}

// settle stores the outcome of an item. A stopped engine leaves the item
// running; the next start queues it again.
func (e *Engine) settle(ctx context.Context, s *site, item core.OutboxItem, pl payload, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	now := e.now()
	if err != nil {
		e.log.Info("outbox item not sent", "profile", s.id, "post", item.PostID, "item", item.ID, "err", err)
		if newer, nerr := e.hasNewer(ctx, item); nerr == nil && newer {
			err = nil // the newer submit takes over
		}
	}
	item.LastError = ""
	if err != nil {
		item.LastError = err.Error()
	}
	hold, isHold := errors.AsType[holdError](err)
	retry := func(at time.Time) {
		item.State, item.NextAttemptAt, item.Payload = "queued", at, encode(pl)
		e.update(ctx, s, item)
	}
	switch {
	case err == nil:
		item.State = "done"
		e.update(ctx, s, item)
	case isHold:
		pl.Held = true
		retry(hold.until)
	case isReconnect(err):
		_, cred, _ := e.account(ctx, s.id)
		e.needsReconnect(ctx, s, cred, err)
		retry(now)
		return false
	case errors.Is(err, core.ErrOffline), isSiteWide(err):
		_, cred, aerr := e.account(ctx, s.id)
		if aerr == nil && e.probe(ctx, s, cred) == nil && ctx.Err() == nil {
			// The site answers: something about this story breaks the connection.
			item.Attempts++
			if item.Attempts == stuckAttempts {
				e.warn(ctx, s, item.PostID, warnStuck())
			}
			if !errors.Is(err, core.ErrOffline) {
				e.block(ctx, s, item, *issueOf(err))
				return true
			}
			retry(now.Add(backoff(item.Attempts, 10*time.Minute)))
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if i := issueOf(err); i != nil {
			e.setOffline(s, i)
		}
		retry(now) // waits for the site, see tick
	case isServerFault(err) && pl.Fails+1 < serverAttempts:
		pl.Fails++
		item.Attempts++
		retry(now.Add(backoff(pl.Fails, 10*time.Minute)))
	case isServerFault(err):
		e.block(ctx, s, item, issueServerFailed(err))
	default:
		i := issueOf(err)
		if i == nil {
			i = new(issueRejected(err))
		}
		e.block(ctx, s, item, *i)
	}
	return true
}

func (e *Engine) update(ctx context.Context, s *site, item core.OutboxItem) {
	if err := e.store.UpdateOutbox(ctx, item); err != nil && !errors.Is(err, core.ErrNotFound) && ctx.Err() == nil {
		e.log.Error("update outbox", "item", item.ID, "err", err)
	}
	e.bump(s.id)
}

// block stops an item until the user acts. The post shows why.
func (e *Engine) block(ctx context.Context, s *site, item core.OutboxItem, issue core.Issue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := e.store.SetPostSync(ctx, item.PostID, func(p *core.Post) error {
		if p.SyncState == core.SyncQueued || p.SyncState == core.SyncError {
			p.SyncState, p.SyncIssue = core.SyncError, &issue
		}
		return nil
	})
	if err != nil && !errors.Is(err, core.ErrNotFound) && ctx.Err() == nil {
		e.log.Error("block post", "post", item.PostID, "err", err)
	}
	item.State = "blocked"
	e.update(ctx, s, item)
	e.log.Info("outbox item blocked", "post", item.PostID, "item", item.ID, "issue", issue.Code)
}

// warn shows a warning on a post without changing its state.
func (e *Engine) warn(ctx context.Context, s *site, postID string, issue *core.Issue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := e.store.SetPostSync(ctx, postID, func(p *core.Post) error {
		if p.SyncState != core.SyncConflict && p.SyncState != core.SyncError {
			p.SyncIssue = issue
		}
		return nil
	})
	if err == nil {
		e.bump(s.id)
	}
}

// hasNewer tells whether a later item waits for the same post.
func (e *Engine) hasNewer(ctx context.Context, item core.OutboxItem) (bool, error) {
	items, err := e.store.ListOutbox(ctx, item.ProfileID)
	for _, it := range items {
		if it.PostID == item.PostID && it.ID > item.ID {
			return true, err
		}
	}
	return false, err
}
