package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"newsdesk/internal/core"
)

func scanNote(r scanner) (core.ReviewNote, error) {
	var n core.ReviewNote
	err := r.Scan(&n.ID, &n.PostID, &n.RemoteID, &n.AuthorID, &n.AuthorName, &n.Kind, &n.Body, timeDest{&n.CreatedAt})
	return n, err
}

const noteColumns = `n.id, n.post_id, n.remote_id, n.author_id, n.author, n.kind, n.body, n.created_at`

func (d *DB) AddReviewNote(ctx context.Context, n core.ReviewNote) (core.ReviewNote, error) {
	n.Body = strings.TrimSpace(n.Body)
	if n.Kind == "" {
		n.Kind = core.NoteNote
	}
	if n.CreatedAt.IsZero() {
		n.CreatedAt = now()
	}
	err := d.write(ctx, func(tx *sql.Tx) error {
		var wpID int64
		if err := tx.QueryRowContext(ctx, `SELECT wp_id FROM posts WHERE id = ?`, n.PostID).Scan(&wpID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO review_notes (post_id, wp_id, remote_id, author_id, author, kind, body, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, n.PostID, wpID, n.RemoteID, n.AuthorID, n.AuthorName, n.Kind, n.Body, n.CreatedAt.UnixMilli())
		if err != nil {
			return err
		}
		n.ID, err = res.LastInsertId()
		return err
	})
	return n, wrap(err, "add review note to %s", n.PostID)
}

func (d *DB) ListReviewNotes(ctx context.Context, postID string) ([]core.ReviewNote, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT `+noteColumns+` FROM review_notes n WHERE n.post_id = ? ORDER BY n.created_at, n.id`, postID)
	out, err := collect(rows, err, scanNote)
	return out, wrap(err, "review notes of %s", postID)
}

func (d *DB) UnsentReviewNotes(ctx context.Context, profileID string) ([]core.ReviewNote, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT `+noteColumns+` FROM review_notes n JOIN posts p ON p.id = n.post_id
		WHERE n.remote_id = 0 AND p.profile_id = ? ORDER BY n.id`, profileID)
	out, err := collect(rows, err, scanNote)
	return out, wrap(err, "unsent review notes")
}

func (d *DB) MarkReviewNoteSent(ctx context.Context, id, remoteID int64) error {
	return wrap(mustChange(d.exec(ctx, `UPDATE review_notes SET remote_id = ? WHERE id = ?`, remoteID, id)), "mark note %d sent", id)
}

func (d *DB) MergeRemoteNotes(ctx context.Context, profileID string, notes []core.RemoteNote) (int, error) {
	added := 0
	err := d.write(ctx, func(tx *sql.Tx) error {
		added = 0
		for _, rn := range notes {
			var postID string
			err := tx.QueryRowContext(ctx, `SELECT id FROM posts WHERE profile_id = ? AND wp_id = ?`, profileID, rn.PostID).Scan(&postID)
			if err == sql.ErrNoRows || rn.ID <= 0 {
				continue
			}
			if err != nil {
				return err
			}
			n, err := affected(tx.ExecContext(ctx, `INSERT INTO review_notes (post_id, wp_id, remote_id, author_id, author, kind, body, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (post_id, remote_id) WHERE remote_id > 0 DO NOTHING`,
				postID, rn.PostID, rn.ID, rn.AuthorID, rn.Author, orDefault(rn.Kind, core.NoteNote), rn.Body, millisOrNow(rn.Date)))
			if err != nil {
				return err
			}
			added += int(n)
		}
		return nil
	})
	return added, wrap(err, "merge review notes")
}

func (d *DB) SaveSnapshot(ctx context.Context, profileID string, s core.Snapshot) error {
	_, err := d.exec(ctx, `INSERT INTO site_snapshots (profile_id, kind, data, taken_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (profile_id, kind) DO UPDATE SET data = excluded.data, taken_at = excluded.taken_at`,
		profileID, s.Kind, string(s.Data), millisOrNow(s.TakenAt))
	return wrap(err, "save %s snapshot", s.Kind)
}

func (d *DB) GetSnapshot(ctx context.Context, profileID, kind string) (core.Snapshot, error) {
	s := core.Snapshot{Kind: kind}
	var data string
	err := d.db.QueryRowContext(ctx, `SELECT data, taken_at FROM site_snapshots WHERE profile_id = ? AND kind = ?`, profileID, kind).
		Scan(&data, timeDest{&s.TakenAt})
	s.Data = []byte(data)
	return s, wrap(err, "%s snapshot", kind)
}

func (d *DB) AddAIRun(ctx context.Context, r core.AIRun) error {
	_, err := d.exec(ctx, `INSERT INTO ai_runs (post_id, action, model, input_tokens, output_tokens, millis, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, r.PostID, r.Action, r.Model, r.InputTokens, r.OutputTokens, r.Millis, r.Error, millisOrNow(r.CreatedAt))
	return wrap(err, "log AI run")
}

func (d *DB) AIUsage(ctx context.Context, since time.Time) (core.AIUsage, error) {
	u := core.AIUsage{Since: since.UTC(), ByAction: map[string]int{}}
	rows, err := d.db.QueryContext(ctx, `SELECT action, count(*), sum(error <> ''), sum(input_tokens), sum(output_tokens)
		FROM ai_runs WHERE created_at >= ? GROUP BY action`, since.UnixMilli())
	if err != nil {
		return u, wrap(err, "AI usage")
	}
	defer rows.Close()
	for rows.Next() {
		var action string
		var runs, failed, in, out int
		if err := rows.Scan(&action, &runs, &failed, &in, &out); err != nil {
			return u, wrap(err, "AI usage")
		}
		u.ByAction[action] = runs
		u.Runs += runs
		u.Failed += failed
		u.InputTokens += in
		u.OutputTokens += out
	}
	return u, wrap(rows.Err(), "AI usage")
}
