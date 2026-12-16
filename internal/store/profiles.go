package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"newsdesk/internal/core"
)

// ErrProfileExists is returned by SaveProfile when another profile already uses
// the same site and username.
var ErrProfileExists = errors.New("a profile for this site and user already exists")

const profileCols = `id, label, color, site_url, rest_url, site_name, timezone, gmt_offset, wp_version, has_companion,
	user_json, status, created_at, last_used_at, last_sync_at`

func scanProfile(s scanner) (p core.Profile, err error) {
	err = s.Scan(&p.ID, &p.Label, &p.Color, &p.SiteURL, &p.RestURL, &p.SiteName, &p.Timezone, &p.GMTOffset, &p.WPVersion,
		&p.HasCompanion, jsonDest{&p.User}, &p.Status, timeDest{&p.CreatedAt}, nullTimeDest{&p.LastUsedAt}, nullTimeDest{&p.LastSyncAt})
	if p.User.Roles == nil {
		p.User.Roles = []string{}
	}
	if p.User.Capabilities == nil {
		p.User.Capabilities = map[string]bool{}
	}
	return p, err
}

func (d *DB) ListProfiles(ctx context.Context) ([]core.Profile, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT `+profileCols+` FROM profiles ORDER BY last_used_at DESC NULLS LAST, created_at DESC, id`)
	ps, err := collect(rows, err, scanProfile)
	return ps, wrap(err, "list profiles")
}

func (d *DB) GetProfile(ctx context.Context, id string) (core.Profile, error) {
	p, err := scanProfile(d.db.QueryRowContext(ctx, `SELECT `+profileCols+` FROM profiles WHERE id = ?`, id))
	return p, wrap(err, "profile %s", id)
}

// SaveProfile keeps CreatedAt from the first save.
func (d *DB) SaveProfile(ctx context.Context, p core.Profile) error {
	if p.ID == "" {
		return errors.New("save profile: the ID is empty")
	}
	return wrap(d.write(ctx, func(tx *sql.Tx) error { return saveProfile(ctx, tx, p) }), "save profile %s", p.ID)
}

func (d *DB) PatchProfile(ctx context.Context, id string, change func(*core.Profile) error) (p core.Profile, err error) {
	err = d.write(ctx, func(tx *sql.Tx) error {
		if p, err = scanProfile(tx.QueryRowContext(ctx, `SELECT `+profileCols+` FROM profiles WHERE id = ?`, id)); err != nil {
			return err
		}
		created := p.CreatedAt
		if err := change(&p); err != nil {
			return err
		}
		p.ID, p.CreatedAt = id, created
		return saveProfile(ctx, tx, p)
	})
	if err != nil {
		return core.Profile{}, wrap(err, "change profile %s", id)
	}
	return p, nil
}

func saveProfile(ctx context.Context, tx *sql.Tx, p core.Profile) error {
	user, err := json.Marshal(p.User)
	if err != nil {
		return err
	}
	// Not INSERT OR REPLACE: that deletes the old row and cascades to all content.
	_, err = tx.ExecContext(ctx, `INSERT INTO profiles (`+profileCols+`, username) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET label = excluded.label, color = excluded.color, site_url = excluded.site_url,
			rest_url = excluded.rest_url, site_name = excluded.site_name, timezone = excluded.timezone,
			gmt_offset = excluded.gmt_offset, wp_version = excluded.wp_version, has_companion = excluded.has_companion,
			user_json = excluded.user_json, status = excluded.status, last_used_at = excluded.last_used_at,
			last_sync_at = excluded.last_sync_at, username = excluded.username`,
		p.ID, p.Label, p.Color, p.SiteURL, p.RestURL, p.SiteName, p.Timezone, p.GMTOffset, p.WPVersion, p.HasCompanion,
		string(user), orDefault(p.Status, core.ProfileConnected), millisOrNow(p.CreatedAt), nullMillis(p.LastUsedAt),
		nullMillis(p.LastSyncAt), p.User.Username)
	if isUnique(err) {
		err = ErrProfileExists
	}
	return err
}

// DeleteProfile does not remove image files from disk; the caller must.
func (d *DB) DeleteProfile(ctx context.Context, id string) error {
	err := d.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM posts_fts WHERE rowid IN (SELECT seq FROM posts WHERE profile_id = ?)`, id); err != nil {
			return err
		}
		if err := mustChange(affected(tx.ExecContext(ctx, `DELETE FROM profiles WHERE id = ?`, id))); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM secrets WHERE name = ?`, core.ProfileSecret(id)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM activity_log WHERE profile_id = ?`, id); err != nil {
			return err
		}
		s, err := getSettings(ctx, tx)
		if err != nil || s.ActiveProfileID != id {
			return err
		}
		s.ActiveProfileID = ""
		return saveSettings(ctx, tx, s)
	})
	return wrap(err, "delete profile %s", id)
}

// Settings are one JSON value, read over the defaults, so that a setting added
// later starts with its default.

func getSettings(ctx context.Context, q querier) (core.Settings, error) {
	s := core.DefaultSettings()
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'settings'`).Scan(jsonDest{&s})
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return core.Settings{}, err
	}
	err = q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM secrets WHERE name = ?)`, core.AISecret).Scan(&s.AIKeySet)
	return s, err
}

func saveSettings(ctx context.Context, tx *sql.Tx, s core.Settings) error {
	s.AIKeySet = false // derived when read
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('settings', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, string(b))
	return err
}

// GetSettings reports AIKeySet from the stored secrets.
func (d *DB) GetSettings(ctx context.Context) (core.Settings, error) {
	s, err := getSettings(ctx, d.db)
	return s, wrap(err, "read settings")
}

func (d *DB) SaveSettings(ctx context.Context, s core.Settings) error {
	return wrap(d.write(ctx, func(tx *sql.Tx) error { return saveSettings(ctx, tx, s) }), "save settings")
}

// GetUpdateState returns what internal/updates keeps between runs: the newest
// release seen, when to ask GitHub next and the dismissed version. Its own row,
// so that saving settings and saving this never overwrite each other.
func (d *DB) GetUpdateState(ctx context.Context) (core.UpdateState, error) {
	var s core.UpdateState
	err := d.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'updates'`).Scan(jsonDest{&s})
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	if err != nil {
		return core.UpdateState{}, wrap(err, "read update state")
	}
	return s, nil
}

func (d *DB) SaveUpdateState(ctx context.Context, s core.UpdateState) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = d.exec(ctx, `INSERT INTO settings (key, value) VALUES ('updates', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, string(b))
	return wrap(err, "save update state")
}

func (d *DB) LogActivity(ctx context.Context, profileID, kind, message string) error {
	_, err := d.exec(ctx, `INSERT INTO activity_log (profile_id, kind, message, created_at) VALUES (?, ?, ?, ?)`,
		profileID, kind, message, time.Now().UnixMilli())
	return wrap(err, "log activity")
}
