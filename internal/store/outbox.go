package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"newsdesk/internal/core"
)

const outboxCols = `id, profile_id, post_id, action, payload, state, attempts, next_attempt_at, last_error, created_at`

func scanOutbox(s scanner) (i core.OutboxItem, err error) {
	return i, s.Scan(&i.ID, &i.ProfileID, &i.PostID, &i.Action, jsonDest{&i.Payload}, &i.State, &i.Attempts,
		timeDest{&i.NextAttemptAt}, &i.LastError, timeDest{&i.CreatedAt})
}

// EnqueueOutbox defaults State to queued and NextAttemptAt and CreatedAt to now.
func (d *DB) EnqueueOutbox(ctx context.Context, items ...core.OutboxItem) ([]int64, error) {
	ids := make([]int64, 0, len(items))
	if len(items) == 0 {
		return ids, nil
	}
	err := d.write(ctx, func(tx *sql.Tx) error {
		for _, i := range items {
			id, err := insertOutbox(ctx, tx, i)
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		return nil, wrap(err, "add to outbox")
	}
	return ids, nil
}

func insertOutbox(ctx context.Context, tx *sql.Tx, i core.OutboxItem) (int64, error) {
	state := orDefault(i.State, "queued")
	if err := checkState(state); err != nil {
		return 0, err
	}
	payload, err := rawJSON("payload", i.Payload, "{}")
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO outbox (profile_id, post_id, action, payload, state, attempts, next_attempt_at, last_error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		i.ProfileID, i.PostID, i.Action, payload, state, i.Attempts, millisOrNow(i.NextAttemptAt), i.LastError, millisOrNow(i.CreatedAt))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func deleteWaiting(ctx context.Context, tx *sql.Tx, postID string) (int64, error) {
	return affected(tx.ExecContext(ctx, `DELETE FROM outbox WHERE post_id = ? AND state IN ('queued', 'blocked')`, postID))
}

// ClaimOutbox takes due items oldest first. It leaves Attempts to the caller.
func (d *DB) ClaimOutbox(ctx context.Context, now time.Time) (item core.OutboxItem, err error) {
	err = d.write(ctx, func(tx *sql.Tx) error {
		item, err = scanOutbox(tx.QueryRowContext(ctx, `UPDATE outbox SET state = 'running' WHERE id = (
				SELECT o.id FROM outbox o
				WHERE o.state = 'queued' AND o.next_attempt_at <= ?
				  AND (o.post_id = '' OR NOT EXISTS (
					SELECT 1 FROM outbox e WHERE e.post_id = o.post_id AND e.id < o.id AND e.state <> 'done'))
				ORDER BY o.id LIMIT 1)
			RETURNING `+outboxCols, now.UnixMilli()))
		return err
	})
	if err != nil {
		return core.OutboxItem{}, wrap(err, "claim outbox item")
	}
	return item, nil
}

// UpdateOutbox stores the progress of an item: payload, state, attempts, next
// attempt and last error. What the item is about does not change.
func (d *DB) UpdateOutbox(ctx context.Context, i core.OutboxItem) error {
	err := checkState(i.State)
	if err == nil {
		var payload any
		if payload, err = rawJSON("payload", i.Payload, "{}"); err == nil {
			err = mustChange(d.exec(ctx, `UPDATE outbox SET payload = ?, state = ?, attempts = ?, next_attempt_at = ?, last_error = ? WHERE id = ?`,
				payload, i.State, i.Attempts, millisOrNow(i.NextAttemptAt), i.LastError, i.ID))
		}
	}
	return wrap(err, "update outbox item %d", i.ID)
}

func (d *DB) ListOutbox(ctx context.Context, profileID string) ([]core.OutboxItem, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT `+outboxCols+` FROM outbox WHERE profile_id = ? AND state <> 'done' ORDER BY id`, profileID)
	items, err := collect(rows, err, scanOutbox)
	return items, wrap(err, "list outbox")
}

func (d *DB) WakeOutbox(ctx context.Context, profileID, postID string) (int64, error) {
	n, err := d.exec(ctx, `UPDATE outbox SET state = 'queued', next_attempt_at = ?1
		WHERE profile_id = ?2 AND CASE WHEN ?3 = '' THEN state = 'queued' ELSE post_id = ?3 AND state IN ('queued', 'blocked') END`,
		now().UnixMilli(), profileID, postID)
	return n, wrap(err, "wake outbox")
}

func (d *DB) PruneOutbox(ctx context.Context, before time.Time) (int64, error) {
	n, err := d.exec(ctx, `DELETE FROM outbox WHERE state = 'done' AND created_at < ?`, before.UnixMilli())
	return n, wrap(err, "prune outbox")
}

func (d *DB) ResetRunningOutbox(ctx context.Context) (int64, error) {
	n, err := d.exec(ctx, `UPDATE outbox SET state = 'queued' WHERE state = 'running'`)
	return n, wrap(err, "reset outbox")
}

// checkState guards against a typo, which would hold back a post for ever.
func checkState(s string) error {
	switch s {
	case "queued", "running", "blocked", "done":
		return nil
	}
	return fmt.Errorf("unknown outbox state %q", s)
}
