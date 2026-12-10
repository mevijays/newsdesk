// Package store is the SQLite database behind core.Store.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"newsdesk/internal/core"
)

// DB implements core.Store. It is safe for concurrent use.
type DB struct {
	db *sql.DB
	// writer admits one write transaction at a time. SQLite allows only one
	// anyway; queueing here is fair, while its busy handler just polls.
	writer chan struct{}
}

var _ core.Store = (*DB)(nil)

// Open opens the database at path, creating or upgrading it as needed.
func Open(ctx context.Context, path string) (*DB, error) {
	ms, err := loadMigrations(migrationFiles)
	if err != nil {
		return nil, err
	}
	return open(ctx, path, ms)
}

func open(ctx context.Context, path string, ms []migration) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := createFile(path); err != nil {
		return nil, fmt.Errorf("create database: %w", err)
	}
	if err := migrate(ctx, path, ms); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	return &DB{db: db, writer: make(chan struct{}, 1)}, nil
}

// createFile makes the folder and an empty private file. SQLite gives its -wal
// and -shm files the same mode as the database.
func createFile(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// dsn carries every per-connection setting, so each pooled connection gets them.
// synchronous is FULL because in WAL mode NORMAL can lose the last saves on
// power failure, and this file holds unpublished work.
func dsn(path string, foreignKeys bool) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/... becomes file:///C:/...
	}
	fk := "0"
	if foreignKeys {
		fk = "1"
	}
	q := url.Values{
		"_busy_timeout": {"15000"},
		"_foreign_keys": {fk},
		"_synchronous":  {"FULL"},
		"_txlock":       {"immediate"},
	}
	return (&url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}).String()
}

// SQL returns the pool, for packages that keep their own table in this database.
// Transactions begun on it are immediate unless they are read-only.
func (d *DB) SQL() *sql.DB { return d.db }

// Close releases the database.
func (d *DB) Close() error { return d.db.Close() }

// write runs fn in an immediate transaction.
func (d *DB) write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	select {
	case d.writer <- struct{}{}:
		defer func() { <-d.writer }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return inTx(ctx, d.db, nil, fn)
}

// read runs fn on one consistent snapshot.
func (d *DB) read(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return inTx(ctx, d.db, &sql.TxOptions{ReadOnly: true}, fn)
}

func inTx(ctx context.Context, db *sql.DB, opts *sql.TxOptions, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// exec runs a single writing statement and returns the number of rows it changed.
func (d *DB) exec(ctx context.Context, query string, args ...any) (n int64, err error) {
	err = d.write(ctx, func(tx *sql.Tx) error {
		n, err = affected(tx.ExecContext(ctx, query, args...))
		return err
	})
	return n, err
}

func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type scanner interface{ Scan(dest ...any) error }

// collect scans all rows into a slice that is never nil.
func collect[T any](rows *sql.Rows, err error, scan func(scanner) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// wrap adds context and maps driver errors to the ones in core.
func wrap(err error, format string, args ...any) error {
	if err == nil {
		return nil
	}
	what := fmt.Sprintf(format, args...)
	var se *sqlite.Error
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%s: %w", what, core.ErrNotFound)
	case errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY:
		return fmt.Errorf("%s: the profile or post it belongs to: %w", what, core.ErrNotFound)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// mustChange reports ErrNotFound when a statement aimed at one row hit none.
func mustChange(n int64, err error) error {
	if err == nil && n == 0 {
		return core.ErrNotFound
	}
	return err
}

func isUnique(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

func isBusy(err error) bool {
	var se *sqlite.Error
	return errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_BUSY
}

func page(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = 50
	}
	return min(limit, 200), max(offset, 0)
}

// Times are Unix milliseconds.

func now() time.Time { return time.UnixMilli(time.Now().UnixMilli()).UTC() }

func millisOrNow(t time.Time) int64 {
	if t.IsZero() {
		t = time.Now()
	}
	return t.UnixMilli()
}

func nullMillis(t *time.Time) any {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

type timeDest struct{ t *time.Time }

func (d timeDest) Scan(v any) error {
	ms, ok := v.(int64)
	if !ok {
		return fmt.Errorf("time column holds %T", v)
	}
	*d.t = time.UnixMilli(ms).UTC()
	return nil
}

type nullTimeDest struct{ t **time.Time }

func (d nullTimeDest) Scan(v any) error {
	if v == nil {
		*d.t = nil
		return nil
	}
	*d.t = new(time.Time)
	return timeDest{*d.t}.Scan(v)
}

// jsonDest decodes a JSON text column.
type jsonDest struct{ v any }

func (d jsonDest) Scan(v any) error {
	switch s := v.(type) {
	case string:
		return json.Unmarshal([]byte(s), d.v)
	case []byte:
		return json.Unmarshal(s, d.v)
	}
	return fmt.Errorf("JSON column holds %T", v)
}

// jsonArray encodes a slice, with nil as [].
func jsonArray[T any](v []T) (string, error) {
	if v == nil {
		return "[]", nil
	}
	b, err := json.Marshal(v)
	return string(b), err
}

// rawJSON checks a JSON value before it is stored: one bad value would later
// make every response that contains it fail to encode.
func rawJSON(field string, v json.RawMessage, empty any) (any, error) {
	s := strings.TrimSpace(string(v))
	if s == "" || s == "null" {
		return empty, nil
	}
	if !json.Valid([]byte(s)) {
		return nil, fmt.Errorf("%s is not valid JSON", field)
	}
	return s, nil
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
