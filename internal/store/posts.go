package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// postMeta is every column except doc and content, which lists leave out.
const postMeta = `id, profile_id, wp_id, title, excerpt, slug, status, scheduled_at, author_id, author_name,
	featured_media_id, categories, tags, format, sticky, meta, link, word_count, sync_state, sync_error,
	remote_modified, published_at, created_at, updated_at, revision`

func postDest(p *core.Post) []any {
	return []any{&p.ID, &p.ProfileID, &p.WPID, &p.Title, &p.Excerpt, &p.Slug, &p.Status,
		nullTimeDest{&p.ScheduledAt}, &p.AuthorID, &p.AuthorName, &p.FeaturedMediaID,
		jsonDest{&p.Categories}, jsonDest{&p.Tags}, &p.Format, &p.Sticky, jsonDest{&p.Meta}, &p.Link,
		&p.WordCount, &p.SyncState, &p.SyncError, nullTimeDest{&p.RemoteModified},
		nullTimeDest{&p.PublishedAt}, timeDest{&p.CreatedAt}, timeDest{&p.UpdatedAt}, &p.Revision}
}

func scanPostMeta(s scanner) (p core.Post, err error) {
	return p, s.Scan(postDest(&p)...)
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getPost(ctx context.Context, q querier, where string, args ...any) (p core.Post, err error) {
	var doc sql.NullString
	err = q.QueryRowContext(ctx, `SELECT `+postMeta+`, doc, content FROM posts WHERE `+where, args...).
		Scan(append(postDest(&p), &doc, &p.Content)...)
	if err != nil {
		return core.Post{}, err
	}
	p.Doc = rawDoc(doc)
	return p, nil
}

func rawDoc(s sql.NullString) json.RawMessage {
	if !s.Valid {
		return nil
	}
	return json.RawMessage(s.String)
}

// SavePost treats an insert of an ID that already exists as stale, not as a
// failure: it is what a repeated first save looks like. CreatedAt is kept from
// the first save, and a post cannot move to another profile.
func (d *DB) SavePost(ctx context.Context, p core.Post) (core.Post, error) {
	saved, err := d.savePost(ctx, p)
	return saved, wrap(err, "save post %s", p.ID)
}

func (d *DB) savePost(ctx context.Context, p core.Post) (saved core.Post, err error) {
	if p.ID == "" {
		return saved, errors.New("the ID is empty")
	}
	categories, err := jsonArray(p.Categories)
	if err != nil {
		return saved, err
	}
	tags, err := jsonArray(p.Tags)
	if err != nil {
		return saved, err
	}
	doc, err := rawJSON("doc", p.Doc, nil)
	if err != nil {
		return saved, err
	}
	meta, err := rawJSON("meta", p.Meta, "{}")
	if err != nil {
		return saved, err
	}
	updated := now()
	title, body := plainText(p.Title), plainText(p.Content)

	err = d.write(ctx, func(tx *sql.Tx) error {
		var seq, revision int64
		var profileID string
		err := tx.QueryRowContext(ctx, `SELECT seq, revision, profile_id FROM posts WHERE id = ?`, p.ID).
			Scan(&seq, &revision, &profileID)
		isNew := errors.Is(err, sql.ErrNoRows)
		switch {
		case isNew && p.Revision != 0:
			return core.ErrNotFound
		case err != nil && !isNew:
			return err
		case revision != p.Revision:
			return core.ErrStale
		case !isNew && profileID != p.ProfileID:
			return errors.New("it belongs to another profile")
		}
		if isNew {
			created := p.CreatedAt
			if created.IsZero() {
				created = updated
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO posts (id, profile_id, created_at, updated_at, revision) VALUES (?, ?, ?, 0, 0)`,
				p.ID, p.ProfileID, created.UnixMilli())
			if err != nil {
				return err
			}
			if seq, err = res.LastInsertId(); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE posts SET
				wp_id = ?, title = ?, excerpt = ?, slug = ?, status = ?, scheduled_at = ?, author_id = ?, author_name = ?,
				featured_media_id = ?, categories = ?, tags = ?, format = ?, sticky = ?, meta = ?, link = ?, word_count = ?,
				sync_state = ?, sync_error = ?, remote_modified = ?, published_at = ?, updated_at = ?,
				revision = revision + 1, doc = ?, content = ?
			WHERE seq = ?`,
			p.WPID, p.Title, p.Excerpt, p.Slug, orDefault(p.Status, core.StatusDraft), nullMillis(p.ScheduledAt), p.AuthorID, p.AuthorName,
			p.FeaturedMediaID, categories, tags, orDefault(p.Format, "standard"), p.Sticky, meta, p.Link, p.WordCount,
			orDefault(p.SyncState, core.SyncLocal), p.SyncError, nullMillis(p.RemoteModified), nullMillis(p.PublishedAt), updated.UnixMilli(),
			doc, p.Content, seq)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO posts_fts (rowid, title, body, tags) VALUES (?, ?, ?, ?)`,
			seq, title, body, plainText(strings.Join(p.Tags, "\n")))
		if err != nil {
			return err
		}
		saved, err = getPost(ctx, tx, `seq = ?`, seq)
		return err
	})
	if err != nil {
		return core.Post{}, err
	}
	return saved, nil
}

func (d *DB) GetPost(ctx context.Context, id string) (core.Post, error) {
	p, err := getPost(ctx, d.db, `id = ?`, id)
	return p, wrap(err, "post %s", id)
}

func (d *DB) GetPostByWPID(ctx context.Context, profileID string, wpID int64) (core.Post, error) {
	// wp_id > 0 is also what lets SQLite use the partial index.
	p, err := getPost(ctx, d.db, `profile_id = ? AND wp_id = ? AND wp_id > 0`, profileID, wpID)
	return p, wrap(err, "post with WordPress ID %d", wpID)
}

var postSorts = map[string]string{
	"title":     "title COLLATE NOCASE",
	"scheduled": "scheduled_at",
	"published": "published_at",
}

func (d *DB) ListPosts(ctx context.Context, f core.PostFilter) (core.PostPage, error) {
	where, args := []string{"1"}, []any{}
	add := func(cond string, values ...any) {
		where, args = append(where, cond), append(args, values...)
	}
	if f.ProfileID != "" {
		add("profile_id = ?", f.ProfileID)
	}
	if len(f.Statuses) > 0 {
		statuses, err := jsonArray(f.Statuses)
		if err != nil {
			return core.PostPage{}, err
		}
		add("status IN (SELECT value FROM json_each(?))", statuses)
	}
	if f.SyncState != "" {
		add("sync_state = ?", f.SyncState)
	}
	if f.AuthorID != 0 {
		add("author_id = ?", f.AuthorID)
	}
	if strings.TrimSpace(f.Search) != "" {
		q := ftsQuery(f.Search)
		if q == "" { // only punctuation, which is not indexed
			return core.PostPage{Items: []core.Post{}}, nil
		}
		add("seq IN (SELECT rowid FROM posts_fts WHERE posts_fts MATCH ?)", q)
	}
	cond := strings.Join(where, " AND ")
	dir := " DESC"
	if f.Asc {
		dir = " ASC"
	}
	order := "updated_at" + dir + ", id"
	if col, ok := postSorts[f.Sort]; ok {
		order = col + dir + " NULLS LAST, " + order
	}
	limit, offset := page(f.Limit, f.Offset)

	var out core.PostPage
	err := d.read(ctx, func(tx *sql.Tx) (err error) {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM posts WHERE `+cond, args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+postMeta+` FROM posts WHERE `+cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`,
			append(args, limit, offset)...)
		out.Items, err = collect(rows, err, scanPostMeta)
		return err
	})
	if err != nil {
		return core.PostPage{}, wrap(err, "list posts")
	}
	return out, nil
}

// DeletePost also drops the post's queued work, which cannot run without it.
// A queued trash_post stays: it concerns the remote copy.
func (d *DB) DeletePost(ctx context.Context, id string) error {
	err := d.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM posts_fts WHERE rowid = (SELECT seq FROM posts WHERE id = ?)`, id); err != nil {
			return err
		}
		if err := mustChange(affected(tx.ExecContext(ctx, `DELETE FROM posts WHERE id = ?`, id))); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM outbox WHERE post_id = ? AND state <> 'running' AND (state = 'done' OR action <> 'trash_post')`, id)
		return err
	})
	return wrap(err, "delete post %s", id)
}

func (d *DB) CountPosts(ctx context.Context, profileID string) (map[string]int, error) {
	type count struct {
		status string
		n      int
	}
	rows, err := d.db.QueryContext(ctx, `SELECT status, count(*) FROM posts WHERE profile_id = ? GROUP BY status`, profileID)
	counts, err := collect(rows, err, func(s scanner) (c count, err error) { return c, s.Scan(&c.status, &c.n) })
	if err != nil {
		return nil, wrap(err, "count posts")
	}
	out := map[string]int{}
	for _, c := range counts {
		out[c.status] = c.n
	}
	return out, nil
}

func (d *DB) AddPostVersion(ctx context.Context, v core.PostVersion) (id int64, err error) {
	doc, err := rawJSON("doc", v.Doc, nil)
	if err == nil {
		err = d.write(ctx, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `INSERT INTO post_versions (post_id, title, doc, content, reason, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
				v.PostID, v.Title, doc, v.Content, v.Reason, millisOrNow(v.CreatedAt))
			if err != nil {
				return err
			}
			id, err = res.LastInsertId()
			return err
		})
	}
	return id, wrap(err, "add version of post %s", v.PostID)
}

func (d *DB) ListPostVersions(ctx context.Context, postID string) ([]core.PostVersion, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, post_id, title, reason, created_at FROM post_versions WHERE post_id = ? ORDER BY id DESC`, postID)
	vs, err := collect(rows, err, func(s scanner) (v core.PostVersion, err error) {
		return v, s.Scan(&v.ID, &v.PostID, &v.Title, &v.Reason, timeDest{&v.CreatedAt})
	})
	return vs, wrap(err, "list versions of post %s", postID)
}

func (d *DB) GetPostVersion(ctx context.Context, id int64) (core.PostVersion, error) {
	var v core.PostVersion
	var doc sql.NullString
	err := d.db.QueryRowContext(ctx, `SELECT id, post_id, title, doc, content, reason, created_at FROM post_versions WHERE id = ?`, id).
		Scan(&v.ID, &v.PostID, &v.Title, &doc, &v.Content, &v.Reason, timeDest{&v.CreatedAt})
	v.Doc = rawDoc(doc)
	return v, wrap(err, "post version %d", id)
}

func (d *DB) PruneAutosaves(ctx context.Context, before time.Time) (int64, error) {
	n, err := d.exec(ctx, `DELETE FROM post_versions WHERE reason = 'autosave' AND created_at < ?`, before.UnixMilli())
	return n, wrap(err, "prune autosaves")
}
