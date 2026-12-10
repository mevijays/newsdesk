package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// postMeta is every column except the long ones, which lists leave out.
const postMeta = `id, profile_id, wp_id, title, excerpt, slug, status, remote_status, scheduled_at, author_id, author_name,
	featured_media_id, categories, tags, format, sticky, meta, link, word_count, sync_state, sync_issue,
	remote_modified, published_at, created_at, updated_at, revision`

func postDest(p *core.Post) []any {
	return []any{&p.ID, &p.ProfileID, &p.WPID, &p.Title, &p.Excerpt, &p.Slug, &p.Status, &p.RemoteStatus,
		nullTimeDest{&p.ScheduledAt}, &p.AuthorID, &p.AuthorName, &p.FeaturedMediaID,
		jsonDest{&p.Categories}, jsonDest{&p.Tags}, &p.Format, &p.Sticky, jsonDest{&p.Meta}, &p.Link,
		&p.WordCount, &p.SyncState, jsonDest{&p.SyncIssue}, nullTimeDest{&p.RemoteModified},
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
	err = q.QueryRowContext(ctx, `SELECT `+postMeta+`, doc, content, remote_base, remote_theirs FROM posts WHERE `+where, args...).
		Scan(append(postDest(&p), &doc, &p.Content, jsonDest{&p.Base}, jsonDest{&p.Theirs})...)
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
	row, err := encodePost(p)
	if err != nil {
		return saved, err
	}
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
			res, err := tx.ExecContext(ctx, `INSERT INTO posts (id, profile_id, created_at, updated_at, revision) VALUES (?, ?, ?, 0, 0)`,
				p.ID, p.ProfileID, millisOrNow(p.CreatedAt))
			if err != nil {
				return err
			}
			if seq, err = res.LastInsertId(); err != nil {
				return err
			}
		}
		if err := row.writeSync(ctx, tx, seq); err != nil {
			return err
		}
		if err := row.writeText(ctx, tx, seq); err != nil {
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

// postRow holds the column values of a post. The two write methods match its two
// writers, see core.Post.
type postRow struct {
	text, sync  []any
	title, body string // for the search index
	tagText     string
}

func encodePost(p core.Post) (r postRow, err error) {
	keep := func(v any, e error) any {
		err = errors.Join(err, e)
		return v
	}
	asJSON := func(v any) any {
		b, e := json.Marshal(v)
		return keep(string(b), e)
	}
	r.title, r.body, r.tagText = plainText(p.Title), plainText(p.Content), plainText(strings.Join(p.Tags, "\n"))
	categories, e1 := jsonArray(p.Categories)
	tags, e2 := jsonArray(p.Tags)
	r.text = []any{p.Title, p.Excerpt, p.Slug, p.FeaturedMediaID, keep(categories, e1), keep(tags, e2),
		orDefault(p.Format, "standard"), p.Sticky, keep(rawJSON("meta", p.Meta, "{}")), countWords(r.body),
		keep(rawJSON("doc", p.Doc, nil)), p.Content}
	r.sync = []any{p.WPID, orDefault(p.Status, core.StatusDraft), p.RemoteStatus, nullMillis(p.ScheduledAt), p.AuthorID,
		p.AuthorName, p.Link, orDefault(p.SyncState, core.SyncLocal), asJSON(p.SyncIssue), nullMillis(p.RemoteModified),
		nullMillis(p.PublishedAt), asJSON(p.Base), asJSON(p.Theirs)}
	return r, err
}

// writeText also raises the revision and updates the search index.
func (r postRow) writeText(ctx context.Context, tx *sql.Tx, seq int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE posts SET title = ?, excerpt = ?, slug = ?, featured_media_id = ?, categories = ?,
			tags = ?, format = ?, sticky = ?, meta = ?, word_count = ?, doc = ?, content = ?,
			updated_at = ?, revision = revision + 1
		WHERE seq = ?`, append(slices.Clone(r.text), now().UnixMilli(), seq)...)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO posts_fts (rowid, title, body, tags) VALUES (?, ?, ?, ?)`,
		seq, r.title, r.body, r.tagText)
	return err
}

func (r postRow) writeSync(ctx context.Context, tx *sql.Tx, seq int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE posts SET wp_id = ?, status = ?, remote_status = ?, scheduled_at = ?, author_id = ?,
			author_name = ?, link = ?, sync_state = ?, sync_issue = ?, remote_modified = ?, published_at = ?,
			remote_base = ?, remote_theirs = ?
		WHERE seq = ?`, append(slices.Clone(r.sync), seq)...)
	return err
}

// changePost reads, changes and writes a post in one transaction. The fields that
// write does not store are taken from the database again.
func (d *DB) changePost(ctx context.Context, id string, change func(tx *sql.Tx, p *core.Post) error,
	write func(postRow, context.Context, *sql.Tx, int64) error) (p core.Post, err error) {
	err = d.write(ctx, func(tx *sql.Tx) error {
		var seq int64
		if err := tx.QueryRowContext(ctx, `SELECT seq FROM posts WHERE id = ?`, id).Scan(&seq); err != nil {
			return err
		}
		old, err := getPost(ctx, tx, `seq = ?`, seq)
		if err != nil {
			return err
		}
		p = old
		p.Categories, p.Tags = slices.Clone(old.Categories), slices.Clone(old.Tags) // change may write into them
		if err := change(tx, &p); err != nil {
			return err
		}
		row, err := encodePost(p)
		if err != nil {
			return err
		}
		if err := write(row, ctx, tx, seq); err != nil {
			return err
		}
		p, err = getPost(ctx, tx, `seq = ?`, seq)
		return err
	})
	if err != nil {
		return core.Post{}, err
	}
	return p, nil
}

func (d *DB) EditPost(ctx context.Context, id string, revision int64, change func(*core.Post) error) (core.Post, error) {
	var before postRow
	var state string
	p, err := d.changePost(ctx, id, func(_ *sql.Tx, p *core.Post) (err error) {
		if p.Revision != revision {
			return core.ErrStale
		}
		if before, err = encodePost(*p); err != nil {
			return err
		}
		state = p.SyncState
		return change(p)
	}, func(r postRow, ctx context.Context, tx *sql.Tx, seq int64) error {
		if slices.Equal(r.text, before.text) {
			return nil
		}
		if state == core.SyncSynced {
			if _, err := tx.ExecContext(ctx, `UPDATE posts SET sync_state = ? WHERE seq = ?`, core.SyncDirty, seq); err != nil {
				return err
			}
		}
		return r.writeText(ctx, tx, seq)
	})
	return p, wrap(err, "edit post %s", id)
}

func (d *DB) SetPostSync(ctx context.Context, id string, change func(*core.Post) error) (core.Post, error) {
	p, err := d.changePost(ctx, id, func(_ *sql.Tx, p *core.Post) error { return change(p) }, postRow.writeSync)
	return p, wrap(err, "update post %s", id)
}

func (d *DB) QueuePost(ctx context.Context, id string, revision int64, change func(*core.Post) (core.OutboxItem, error)) (core.Post, error) {
	p, err := d.changePost(ctx, id, func(tx *sql.Tx, p *core.Post) error {
		if p.Revision != revision {
			return core.ErrStale
		}
		item, err := change(p)
		if err != nil {
			return err
		}
		if _, err := deleteWaiting(ctx, tx, id); err != nil {
			return err
		}
		item.ProfileID, item.PostID = p.ProfileID, id
		_, err = insertOutbox(ctx, tx, item)
		return err
	}, postRow.writeSync)
	return p, wrap(err, "queue post %s", id)
}

func (d *DB) UnqueuePost(ctx context.Context, id string, change func(*core.Post) error) (core.Post, error) {
	p, err := d.changePost(ctx, id, func(tx *sql.Tx, p *core.Post) error {
		var running bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM outbox WHERE post_id = ? AND state = 'running')`, id).Scan(&running); err != nil {
			return err
		}
		if running {
			return core.ErrBusy
		}
		if err := mustChange(deleteWaiting(ctx, tx, id)); err != nil {
			return err
		}
		return change(p)
	}, postRow.writeSync)
	return p, wrap(err, "take post %s out of the outbox", id)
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
	for _, in := range []struct {
		column string
		values []string
	}{{"status", f.Statuses}, {"remote_status", f.RemoteStatuses}, {"sync_state", f.SyncStates}} {
		if len(in.values) > 0 {
			values, err := jsonArray(in.values)
			if err != nil {
				return core.PostPage{}, err
			}
			add(in.column+" IN (SELECT value FROM json_each(?))", values)
		}
	}
	if f.CategoryID != 0 {
		add("EXISTS (SELECT 1 FROM json_each(categories) WHERE value = ?)", f.CategoryID)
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
	return d.countPosts(ctx, "status", profileID)
}

func (d *DB) CountSyncStates(ctx context.Context, profileID string) (map[string]int, error) {
	return d.countPosts(ctx, "sync_state", profileID)
}

func (d *DB) countPosts(ctx context.Context, column, profileID string) (map[string]int, error) {
	type count struct {
		key string
		n   int
	}
	rows, err := d.db.QueryContext(ctx, `SELECT `+column+`, count(*) FROM posts WHERE profile_id = ? GROUP BY 1`, profileID)
	counts, err := collect(rows, err, func(s scanner) (c count, err error) { return c, s.Scan(&c.key, &c.n) })
	if err != nil {
		return nil, wrap(err, "count posts")
	}
	out := map[string]int{}
	for _, c := range counts {
		out[c.key] = c.n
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
