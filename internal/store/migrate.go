package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const (
	keepBackups = 3
	tmpInfix    = ".backup-tmp-"
)

// migration files are named NNNN_name.sql and numbered 1, 2, 3 without gaps.
// The version of a database is in PRAGMA user_version.
type migration struct {
	name string
	sql  string
}

func loadMigrations(files fs.FS) ([]migration, error) {
	names, err := fs.Glob(files, "migrations/*.sql") // sorted
	if err != nil {
		return nil, err
	}
	var ms []migration
	for i, name := range names {
		num, _, _ := strings.Cut(filepath.Base(name), "_")
		if n, err := strconv.Atoi(num); err != nil || n != i+1 {
			return nil, fmt.Errorf("migration %s: expected number %d", name, i+1)
		}
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		ms = append(ms, migration{filepath.Base(name), string(b)})
	}
	return ms, nil
}

// migrate uses its own connection with foreign keys off: rebuilding a table
// with them on would cascade its DROP into the tables that refer to it.
func migrate(ctx context.Context, path string, ms []migration) error {
	db, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	var version, objects int
	err = db.QueryRowContext(ctx, `SELECT (SELECT user_version FROM pragma_user_version), count(*) FROM sqlite_master`).
		Scan(&version, &objects)
	if err != nil {
		return fmt.Errorf("open database %s: %w", path, err)
	}
	if err := checkVersion(version, len(ms)); err != nil {
		return err
	}
	if version < len(ms) && objects > 0 {
		if err := backup(ctx, db, path, version); err != nil {
			return fmt.Errorf("back up database before upgrade: %w", err)
		}
	}
	if err := enableWAL(ctx, db); err != nil {
		return fmt.Errorf("enable write-ahead log: %w", err)
	}
	for version < len(ms) {
		if version, err = step(ctx, db, ms); err != nil {
			return err
		}
	}
	return nil
}

// enableWAL retries by itself because SQLite does not apply busy_timeout to this
// switch, so two programs starting on a new file would collide.
func enableWAL(ctx context.Context, db *sql.DB) error {
	for deadline := time.Now().Add(15 * time.Second); ; {
		var mode string
		err := db.QueryRowContext(ctx, `PRAGMA journal_mode = WAL`).Scan(&mode)
		if err == nil && mode != "wal" {
			return fmt.Errorf("journal mode stayed %q", mode)
		}
		if !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func checkVersion(version, latest int) error {
	if version > latest {
		return fmt.Errorf("the database was written by a newer NewsDesk (database version %d, this program supports up to %d): install the latest NewsDesk", version, latest)
	}
	return nil
}

// step applies the next migration. It reads the version again inside the
// transaction, in case another process has upgraded the file meanwhile.
func step(ctx context.Context, db *sql.DB, ms []migration) (version int, err error) {
	err = inTx(ctx, db, nil, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
			return err
		}
		if version >= len(ms) {
			return checkVersion(version, len(ms))
		}
		m := ms[version]
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
		var broken int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&broken); err != nil {
			return fmt.Errorf("migration %s: %w", m.name, err)
		}
		if broken > 0 {
			return fmt.Errorf("migration %s: leaves %d broken references", m.name, broken)
		}
		version++
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, version))
		return err
	})
	if err != nil {
		return version, fmt.Errorf("upgrade database: %w", err)
	}
	return version, nil
}

// backup writes <path>.<UTC time>-v<version>.bak and keeps the newest three.
// The name is final only once the copy is complete and on disk.
func backup(ctx context.Context, db *sql.DB, path string, version int) error {
	// CreateTemp gives a private file under a name no other process uses, and
	// VACUUM INTO accepts a file that exists if it is empty.
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+tmpInfix)
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Close(); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return err
	}
	if f, err = os.OpenFile(tmp, os.O_RDWR, 0); err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	stamp := time.Now().UTC().Format("20060102T150405.000")
	if err := os.Rename(tmp, fmt.Sprintf("%s.%s-v%d.bak", path, stamp, version)); err != nil {
		return err
	}
	old, err := backups(path)
	if err != nil {
		return err
	}
	for _, p := range old[:max(0, len(old)-keepBackups)] {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// backups lists finished backups, oldest first. It does not use filepath.Glob
// because the path may contain pattern characters.
func backups(path string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(path)+tmpInfix) {
			continue
		}
		if strings.HasPrefix(e.Name(), filepath.Base(path)+".") && strings.HasSuffix(e.Name(), ".bak") {
			out = append(out, filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
	slices.Sort(out)
	return out, nil
}
