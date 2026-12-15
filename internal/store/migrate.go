package store

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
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

// ErrDamaged marks a database file that cannot be read. Open leaves it as it is.
var ErrDamaged = errors.New("damaged database")

// crashPoint is called at the steps of an upgrade where a crash must leave a
// usable file. Only tests set it.
var crashPoint func(point string)

func reached(point string) {
	if crashPoint != nil {
		crashPoint(point)
	}
}

// migrate uses its own connection with foreign keys off: rebuilding a table
// with them on would cascade its DROP into the tables that refer to it.
func migrate(ctx context.Context, path string, ms []migration) error {
	if err := checkFile(path); err != nil {
		return err
	}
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
		if isDamage(err) {
			return damaged(path, "SQLite cannot read it")
		}
		return fmt.Errorf("open database %s: %w", path, err)
	}
	if err := checkVersion(version, len(ms)); err != nil {
		return err
	}
	if version < len(ms) && objects > 0 {
		if err := backup(ctx, db, path, version); err != nil {
			if isDamage(err) {
				return damaged(path, "parts of it cannot be read")
			}
			return fmt.Errorf("back up database before upgrade: %w", err)
		}
	}
	if err := enableWAL(ctx, db); err != nil {
		return fmt.Errorf("enable write-ahead log: %w", err)
	}
	if version < len(ms) {
		return upgrade(ctx, db, ms)
	}
	return nil
}

// damaged explains a file that cannot be used, for the dialog the service shows.
func damaged(path, why string) error {
	return fmt.Errorf("%w: the file %s is damaged or is not a NewsDesk database (%s). NewsDesk has not changed it. "+
		"Quit NewsDesk, move the file somewhere else and put a backup in its place, or move it away to start with an empty database",
		ErrDamaged, path, why)
}

func isDamage(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	code := se.Code() & 0xff
	return code == sqlite3.SQLITE_NOTADB || code == sqlite3.SQLITE_CORRUPT
}

// checkFile looks at the file's header before SQLite does: SQLite reads a file
// that was cut short as if the missing pages had never been written. An empty
// file is a new database.
func checkFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}
	header := make([]byte, 100)
	if _, err := io.ReadFull(f, header); err != nil || !bytes.HasPrefix(header, []byte("SQLite format 3\x00")) {
		return damaged(path, "it is not an SQLite file")
	}
	pageSize := int64(binary.BigEndian.Uint16(header[16:18]))
	if pageSize == 1 {
		pageSize = 65536
	}
	pages := int64(binary.BigEndian.Uint32(header[28:32]))
	// The page count is valid when it was written with the last change, and the
	// file may be shorter while the write-ahead log holds pages not yet copied.
	valid := bytes.Equal(header[24:28], header[92:96])
	if valid && info.Size() < pages*pageSize && !hasWAL(path) {
		return damaged(path, fmt.Sprintf("it is %d bytes long instead of %d; perhaps a copy did not finish", info.Size(), pages*pageSize))
	}
	return nil
}

// hasWAL reports pages SQLite will still apply: a write-ahead log, or a rollback
// journal left by a crash, which SQLite plays back when it opens the file.
func hasWAL(path string) bool {
	for _, suffix := range []string{"-wal", "-journal"} {
		if info, err := os.Stat(path + suffix); err == nil && info.Size() > 0 {
			return true
		}
	}
	return false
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
		return fmt.Errorf("the database was written by a newer NewsDesk (database version %d, this program supports up to %d). NewsDesk has not changed it: install the latest NewsDesk", version, latest)
	}
	return nil
}

// upgrade applies every missing migration in one transaction, so that a crash
// leaves the old version or the new one, never one in between. It reads the
// version again inside the transaction, in case another process has upgraded
// the file meanwhile.
func upgrade(ctx context.Context, db *sql.DB, ms []migration) error {
	err := inTx(ctx, db, nil, func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
			return err
		}
		if version >= len(ms) {
			return checkVersion(version, len(ms))
		}
		for _, m := range ms[version:] {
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
			reached("migrated " + m.name)
		}
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, len(ms)))
		return err
	})
	if err != nil {
		return fmt.Errorf("upgrade database: %w", err)
	}
	reached("upgraded")
	return nil
}

// backup writes <path>.<UTC time>-v<version>.bak and keeps the newest three.
// The name is final only once the copy is complete and on disk.
func backup(ctx context.Context, db *sql.DB, path string, version int) error {
	removeStaleTemp(path)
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
	reached("backup written")
	if err := os.Rename(tmp, fmt.Sprintf("%s.%s-v%d.bak", path, stamp, version)); err != nil {
		return err
	}
	reached("backup renamed")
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

// removeStaleTemp removes unfinished backups left by a crash. One from the last
// hour may belong to another NewsDesk starting at the same moment.
func removeStaleTemp(path string) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && strings.HasPrefix(e.Name(), filepath.Base(path)+tmpInfix) && time.Since(info.ModTime()) > time.Hour {
			os.Remove(filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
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
