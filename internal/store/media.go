package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"newsdesk/internal/core"
)

const mediaCols = `id, profile_id, wp_id, sha256, file_name, mime, width, height, size, alt_text, caption, credit,
	remote_url, upload_state, created_at`

func scanMedia(s scanner) (m core.Media, err error) {
	return m, s.Scan(&m.ID, &m.ProfileID, &m.WPID, &m.SHA256, &m.FileName, &m.MIME, &m.Width, &m.Height, &m.Size,
		&m.AltText, &m.Caption, &m.Credit, &m.RemoteURL, &m.UploadState, timeDest{&m.CreatedAt})
}

// SaveMedia inserts or updates. It keeps CreatedAt from the first save.
func (d *DB) SaveMedia(ctx context.Context, m core.Media) error {
	if m.ID == "" {
		return errors.New("save media: the ID is empty")
	}
	return wrap(d.write(ctx, func(tx *sql.Tx) error { return saveMedia(ctx, tx, m) }), "save media %s", m.ID)
}

func saveMedia(ctx context.Context, tx *sql.Tx, m core.Media) error {
	n, err := affected(tx.ExecContext(ctx, `INSERT INTO media (`+mediaCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET wp_id = excluded.wp_id, sha256 = excluded.sha256, file_name = excluded.file_name,
			mime = excluded.mime, width = excluded.width, height = excluded.height, size = excluded.size,
			alt_text = excluded.alt_text, caption = excluded.caption, credit = excluded.credit,
			remote_url = excluded.remote_url, upload_state = excluded.upload_state
		WHERE profile_id = excluded.profile_id`,
		m.ID, m.ProfileID, m.WPID, m.SHA256, m.FileName, m.MIME, m.Width, m.Height, m.Size, m.AltText, m.Caption, m.Credit,
		m.RemoteURL, orDefault(m.UploadState, "local"), millisOrNow(m.CreatedAt)))
	if err == nil && n == 0 {
		err = errors.New("it belongs to another profile")
	}
	return err
}

func (d *DB) PatchMedia(ctx context.Context, id string, change func(*core.Media) error) (m core.Media, err error) {
	err = d.write(ctx, func(tx *sql.Tx) error {
		if m, err = getMedia(ctx, tx, `id = ?`, id); err != nil {
			return err
		}
		old := m
		if err := change(&m); err != nil {
			return err
		}
		m.ID, m.ProfileID, m.CreatedAt = old.ID, old.ProfileID, old.CreatedAt
		return saveMedia(ctx, tx, m)
	})
	if err != nil {
		return core.Media{}, wrap(err, "change media %s", id)
	}
	return m, nil
}

func getMedia(ctx context.Context, q querier, where string, args ...any) (core.Media, error) {
	return scanMedia(q.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media WHERE `+where, args...))
}

func (d *DB) GetMedia(ctx context.Context, id string) (core.Media, error) {
	m, err := getMedia(ctx, d.db, `id = ?`, id)
	return m, wrap(err, "media %s", id)
}

func (d *DB) GetMediaByWPID(ctx context.Context, profileID string, wpID int64) (core.Media, error) {
	m, err := getMedia(ctx, d.db, `profile_id = ? AND wp_id = ? AND wp_id > 0`, profileID, wpID)
	return m, wrap(err, "media with WordPress ID %d", wpID)
}

// FindMediaByHash prefers a copy that is already uploaded. Media known only
// from the site has no hash and is never matched.
func (d *DB) FindMediaByHash(ctx context.Context, profileID, sha256 string) (core.Media, error) {
	m, err := scanMedia(d.db.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media
		WHERE profile_id = ? AND sha256 = ? AND sha256 <> '' ORDER BY wp_id > 0 DESC, created_at, id LIMIT 1`, profileID, sha256))
	return m, wrap(err, "media with hash %s", sha256)
}

// ListMedia returns the newest first. Every word of search must occur in the
// file name, alt text, caption or credit. Limits are those of PostFilter.
func (d *DB) ListMedia(ctx context.Context, profileID, search string, limit, offset int) (items []core.Media, total int, err error) {
	cond, args := `profile_id = ?`, []any{profileID}
	words := strings.Fields(search)
	for _, w := range words[:min(len(words), 32)] {
		cond += ` AND instr(lower(file_name || ' ' || alt_text || ' ' || caption || ' ' || credit), lower(?)) > 0`
		args = append(args, w)
	}
	limit, offset = page(limit, offset)
	err = d.read(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM media WHERE `+cond, args...).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+mediaCols+` FROM media WHERE `+cond+` ORDER BY created_at DESC, id LIMIT ? OFFSET ?`,
			append(args, limit, offset)...)
		items, err = collect(rows, err, scanMedia)
		return err
	})
	if err != nil {
		return nil, 0, wrap(err, "list media")
	}
	return items, total, nil
}

// DeleteMedia does not remove the image file from disk; the caller must, after
// this returns, so that a crash in between leaves a file without a record
// (removed at the next start), never a record without its file. Queued work
// holds the story as it was submitted, which may still show the picture.
func (d *DB) DeleteMedia(ctx context.Context, id string) error {
	err := d.write(ctx, func(tx *sql.Tx) error {
		var used bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE featured_media_id = m.id)
			OR EXISTS (SELECT 1 FROM posts WHERE profile_id = m.profile_id AND instr(content, ?1) > 0)
			OR EXISTS (SELECT 1 FROM outbox WHERE profile_id = m.profile_id AND state <> 'done' AND instr(payload, m.id) > 0)
			FROM media m WHERE id = ?2`, core.MediaURLPrefix+id, id).Scan(&used)
		if err != nil {
			return err
		}
		if used {
			return core.ErrInUse
		}
		return mustChange(affected(tx.ExecContext(ctx, `DELETE FROM media WHERE id = ?`, id)))
	})
	return wrap(err, "delete media %s", id)
}

// ReplaceTerms takes the profile and taxonomy from its arguments, not from the
// terms. A term listed twice, as happens when the site changes between two
// pages of results, is stored once.
func (d *DB) ReplaceTerms(ctx context.Context, profileID, taxonomy string, terms []core.Term) error {
	err := d.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM terms WHERE profile_id = ? AND taxonomy = ?`, profileID, taxonomy); err != nil {
			return err
		}
		stmt, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO terms (profile_id, taxonomy, wp_id, name, slug, parent_id, count) VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, t := range terms {
			if _, err := stmt.ExecContext(ctx, profileID, taxonomy, t.WPID, t.Name, t.Slug, t.ParentID, t.Count); err != nil {
				return err
			}
		}
		return nil
	})
	return wrap(err, "replace %s terms", taxonomy)
}

func (d *DB) ListTerms(ctx context.Context, profileID, taxonomy string) ([]core.Term, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT profile_id, wp_id, taxonomy, name, slug, parent_id, count FROM terms
		WHERE profile_id = ? AND taxonomy = ? ORDER BY name COLLATE NOCASE, wp_id`, profileID, taxonomy)
	ts, err := collect(rows, err, func(s scanner) (t core.Term, err error) {
		return t, s.Scan(&t.ProfileID, &t.WPID, &t.Taxonomy, &t.Name, &t.Slug, &t.ParentID, &t.Count)
	})
	return ts, wrap(err, "list %s terms", taxonomy)
}
