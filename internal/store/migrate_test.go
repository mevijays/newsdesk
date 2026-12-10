package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"newsdesk/internal/core"
)

func migrations(t *testing.T, extra ...string) []migration {
	t.Helper()
	ms := must(loadMigrations(migrationFiles))(t)
	for i, s := range extra {
		ms = append(ms, migration{fmt.Sprintf("extra %d", i+1), s})
	}
	return ms
}

func userVersion(t *testing.T, path string) (v int) {
	t.Helper()
	db := must(sql.Open("sqlite", dsn(path, true)))(t)
	defer db.Close()
	ok(t, db.QueryRow(`PRAGMA user_version`).Scan(&v))
	return v
}

func TestOpenCreatesPrivateFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "50% off? #1 é [x]")
	path := filepath.Join(dir, "newsdesk.db")
	if runtime.GOOS == "windows" {
		path = filepath.Join(t.TempDir(), "50% off #1 é [x]", "newsdesk.db")
		dir = filepath.Dir(path)
	}
	d := openAt(t, path)
	ok(t, d.SaveProfile(ctx, testProfile("a")))
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{filepath.Dir(dir): 0o700, dir: 0o700, path: 0o600, path + "-wal": 0o600, path + "-shm": 0o600} {
			if got := must(os.Stat(p))(t).Mode().Perm(); got != want {
				t.Errorf("%s has mode %o, want %o", p, got, want)
			}
		}
	}
	ok(t, d.Close())
	must(openAt(t, path).GetProfile(ctx, "a"))(t)
	if b := must(backups(path))(t); len(b) != 0 {
		t.Errorf("backups without an upgrade: %v", b)
	}
}

func TestOpenEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	ok(t, os.WriteFile(path, nil, 0o600))
	equal(t, must(openAt(t, path).ListProfiles(ctx))(t), []core.Profile{})
	if b := must(backups(path))(t); len(b) != 0 {
		t.Errorf("an empty file was backed up: %v", b)
	}
	equal(t, userVersion(t, path), len(migrations(t)))
}

func TestOpenRefusesWhatItCannotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	d := openAt(t, path)
	must(d.db.Exec(`PRAGMA user_version = 99`))(t)
	ok(t, d.Close())
	before := must(os.ReadFile(path))(t)
	_, err := Open(ctx, path)
	if err == nil || !strings.Contains(err.Error(), "newer NewsDesk") || !strings.Contains(err.Error(), "99") {
		t.Fatalf("got %v", err)
	}
	if string(must(os.ReadFile(path))(t)) != string(before) {
		t.Error("the refused database was changed")
	}

	garbage := filepath.Join(t.TempDir(), "g.db")
	ok(t, os.WriteFile(garbage, []byte(strings.Repeat("not a database ", 500)), 0o600))
	if _, err := Open(ctx, garbage); err == nil {
		t.Error("garbage was opened")
	}
}

func TestUpgradeBacksUpFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	d := openAt(t, path)
	ok(t, d.SaveProfile(ctx, testProfile("a")))
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a", Title: "before upgrade"}))(t)
	// Left open on purpose: the newest data is then only in the -wal file.
	base := len(migrations(t))

	var extra []string
	for i := 1; i <= 5; i++ {
		extra = append(extra, fmt.Sprintf(`CREATE TABLE extra%d (x)`, i))
		up := must(open(ctx, path, migrations(t, extra...)))(t)
		ok(t, up.Close())
	}
	equal(t, userVersion(t, path), base+5)
	got := must(backups(path))(t)
	if len(got) != keepBackups {
		t.Fatalf("backups: %v", got)
	}
	for i, b := range got { // the newest three were made at base+2, base+3 and base+4
		want := base + 2 + i
		if !strings.HasSuffix(b, fmt.Sprintf("-v%d.bak", want)) || userVersion(t, b) != want {
			t.Errorf("backup %s has version %d, want %d", b, userVersion(t, b), want)
		}
		if runtime.GOOS != "windows" && must(os.Stat(b))(t).Mode().Perm() != 0o600 {
			t.Errorf("%s is not private", b)
		}
	}
	restored := must(open(ctx, got[0], migrations(t, extra[:2]...)))(t)
	defer restored.Close()
	equal(t, must(restored.ListPosts(ctx, core.PostFilter{Search: "upgrade"}))(t).Items[0].ID, "p")
	noTempFiles(t, path)
}

func TestFailedMigrationChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	d := openAt(t, path)
	ok(t, d.SaveProfile(ctx, testProfile("a")))
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	base := len(migrations(t))
	for _, bad := range []string{`CREATE TABLE half (x); INSERT INTO nowhere VALUES (1)`, `DELETE FROM profiles`} {
		if _, err := open(ctx, path, migrations(t, bad)); err == nil {
			t.Errorf("%q succeeded", bad)
		}
	}
	equal(t, userVersion(t, path), base)
	equal(t, count(t, d, `SELECT count(*) FROM sqlite_master WHERE name = 'half'`), 0)
	must(d.GetPost(ctx, "p"))(t)
}

func TestMigrationMayRebuildAParentTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	d := openAt(t, path)
	ok(t, d.SaveProfile(ctx, testProfile("a")))
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	ok(t, d.Close())
	up := must(open(ctx, path, migrations(t, `CREATE TABLE p2 AS SELECT * FROM profiles; DROP TABLE profiles;
		ALTER TABLE p2 RENAME TO profiles; CREATE UNIQUE INDEX profiles_id ON profiles(id)`)))(t)
	defer up.Close()
	must(up.GetPost(ctx, "p"))(t)
}

// Version 1 was the first one users had.
func TestUpgradeFromVersion1KeepsPosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	old := must(open(ctx, path, migrations(t)[:1]))(t)
	ok(t, old.SaveProfile(ctx, testProfile("a")))
	must(old.db.Exec(`INSERT INTO posts (seq, id, profile_id, title, tags, content, created_at, updated_at, revision) VALUES (41, 'p', 'a', 'बाढ़', '["x"]', 'body', 5, 6, 7)`))(t)
	must(old.db.Exec(`INSERT INTO posts_fts (rowid, title, body, tags) VALUES (41, 'बाढ़', 'body', 'x')`))(t)
	must(old.AddPostVersion(ctx, core.PostVersion{PostID: "p", Reason: "manual"}))(t)
	ok(t, old.Close())

	d := openAt(t, path)
	p := must(d.GetPost(ctx, "p"))(t)
	if p.Title != "बाढ़" || p.Revision != 7 || p.Content != "body" || p.Tags[0] != "x" || p.Base != nil || p.SyncIssue != nil {
		t.Errorf("after upgrade: %+v", p)
	}
	equal(t, must(d.ListPosts(ctx, core.PostFilter{Search: "body"}))(t).Total, 1)
	equal(t, len(must(d.ListPostVersions(ctx, "p"))(t)), 1)
	ok(t, d.DeletePost(ctx, "p")) // the reference from post_versions still points here
	equal(t, count(t, d, `SELECT count(*) FROM post_versions`), 0)
}

func noTempFiles(t *testing.T, path string) {
	t.Helper()
	for _, e := range must(os.ReadDir(filepath.Dir(path)))(t) {
		if strings.Contains(e.Name(), tmpInfix) {
			t.Errorf("%s was left behind", e.Name())
		}
	}
}

func TestConcurrentOpen(t *testing.T) {
	for range 10 {
		path := filepath.Join(t.TempDir(), "x.db")
		openAll := func(ms []migration) {
			t.Helper()
			var wg sync.WaitGroup
			for range 6 {
				wg.Go(func() {
					d, err := open(ctx, path, ms)
					if err != nil {
						t.Error(err)
						return
					}
					d.Close()
				})
			}
			wg.Wait()
		}
		openAll(migrations(t))
		d := openAt(t, path)
		ok(t, d.SaveProfile(ctx, testProfile("a")))
		ok(t, d.Close())

		openAll(migrations(t, `CREATE TABLE extra (x)`))
		equal(t, userVersion(t, path), len(migrations(t))+1)
		noTempFiles(t, path)
		got := must(backups(path))(t)
		if len(got) == 0 {
			t.Fatal("no backup")
		}
		for _, b := range got {
			db := must(sql.Open("sqlite", dsn(b, true)))(t)
			var check, id string
			ok(t, db.QueryRow(`PRAGMA integrity_check`).Scan(&check))
			ok(t, db.QueryRow(`SELECT id FROM profiles`).Scan(&id))
			db.Close()
			if check != "ok" || id != "a" {
				t.Errorf("%s: integrity %q, profile %q", b, check, id)
			}
		}
	}
}

func TestMigrationNumbers(t *testing.T) {
	for _, names := range [][]string{{"0002_x.sql"}, {"0001_x.sql", "0003_y.sql"}, {"0001_x.sql", "0001_y.sql"}, {"init.sql"}} {
		files := fstest.MapFS{}
		for _, n := range names {
			files["migrations/"+n] = &fstest.MapFile{}
		}
		if _, err := loadMigrations(files); err == nil {
			t.Errorf("accepted %v", names)
		}
	}
}
