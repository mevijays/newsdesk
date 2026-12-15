package store

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// The upgrade and restore path, as a user meets it: databases written by every
// earlier version, the backup taken before an upgrade, a database from a newer
// NewsDesk, a damaged file, and a crash in the middle of an upgrade.

type row struct {
	table string
	cols  map[string]any
}

const (
	hindiTitle    = "बाढ़ से 20 गाँव प्रभावित, राहत शिविर खुले"
	hinglishTitle = "Barish ke baad sheher ki sadkein band"
	englishTitle  = "Council approves new bus routes"
)

// fixture is a desk as a user would have it: two profiles, stories in three
// languages, outbox items in each state, pictures, notes and snapshots. Columns
// a version does not have are left out when it is written.
func fixture() []row {
	ms := func(day int) int64 { return time.Date(2026, 11, day, 9, 30, 0, 0, time.UTC).UnixMilli() }
	profile := func(id, site, user string, companion int) row {
		return row{"profiles", map[string]any{"id": id, "label": "Desk " + id, "color": "#1f5f8b", "site_url": "https://" + site,
			"rest_url": "https://" + site + "/wp-json/", "site_name": "समाचार " + id, "timezone": "Asia/Kolkata", "gmt_offset": 5.5,
			"wp_version": "7.2", "has_companion": companion, "username": user, "status": "connected", "created_at": ms(1),
			"last_used_at": ms(10), "last_sync_at": ms(11),
			"user_json": `{"id":7,"username":"` + user + `","displayName":"Asha","roles":["editor"],"capabilities":{"edit_posts":true,"publish_posts":true}}`}}
	}
	post := func(seq int, id, profile, title, body, lang, status, state string, wpID int, featured string) []row {
		content := "<!-- wp:paragraph -->\n<p>" + body + "</p>\n<!-- /wp:paragraph -->"
		return []row{
			{"posts", map[string]any{"seq": seq, "id": id, "profile_id": profile, "wp_id": wpID, "title": title, "excerpt": body[:min(len(body), 40)],
				"slug": "story-" + id, "status": status, "remote_status": status, "author_id": 7, "author_name": "Asha",
				"featured_media_id": featured, "categories": "[3,5]", "tags": `["बाढ़","rain"]`, "format": "standard", "sticky": 0,
				"meta": `{"language":"` + lang + `"}`, "link": "https://news.test/?p=" + strconv.Itoa(wpID), "word_count": len(strings.Fields(body)),
				"sync_state": state, "sync_error": "", "sync_issue": "null", "remote_modified": ms(9), "published_at": nil,
				"created_at": ms(2), "updated_at": ms(9), "revision": 4, "doc": nil, "content": content,
				"remote_base": `{"id":` + strconv.Itoa(wpID) + `,"title":"` + title + `"}`, "remote_theirs": "null"}},
			{"posts_fts", map[string]any{"rowid": seq, "title": title, "body": body, "tags": "बाढ़\nrain"}},
			{"post_versions", map[string]any{"post_id": id, "title": title, "doc": nil, "content": content, "reason": "manual", "created_at": ms(3)}},
			{"post_versions", map[string]any{"post_id": id, "title": title + " (पहले)", "doc": nil, "content": "<p>old</p>", "reason": "autosave", "created_at": ms(4)}},
		}
	}
	outbox := func(id int, post, action, state string, attempts int) row {
		return row{"outbox", map[string]any{"id": id, "profile_id": "a", "post_id": post, "action": action,
			"payload": `{"story":{"title":"` + hindiTitle + `","featuredMediaId":"m1"}}`, "state": state, "attempts": attempts,
			"next_attempt_at": ms(12), "last_error": "", "created_at": ms(12)}}
	}
	rows := []row{
		profile("a", "news.test", "asha", 1),
		profile("b", "samachar.test", "kshitij", 0),
		{"secrets", map[string]any{"name": "profile:a", "nonce": []byte{1, 2, 3}, "ciphertext": []byte{4, 5, 6, 7}, "updated_at": ms(1)}},
		{"secrets", map[string]any{"name": "ai:key", "nonce": []byte{8}, "ciphertext": []byte{9, 10}, "updated_at": ms(1)}},
		{"media", map[string]any{"id": "m1", "profile_id": "a", "wp_id": 0, "sha256": "abc", "file_name": "बाढ़.jpg", "mime": "image/jpeg",
			"width": 1600, "height": 900, "size": 123456, "alt_text": "पानी में डूबी सड़क", "caption": "Ganga ka jalstar", "credit": "PTI",
			"remote_url": "", "upload_state": "local", "created_at": ms(5)}},
		{"media", map[string]any{"id": "m2", "profile_id": "a", "wp_id": 88, "sha256": "def", "file_name": "bus.png", "mime": "image/png",
			"width": 800, "height": 600, "size": 4567, "alt_text": "A new bus", "caption": "", "credit": "",
			"remote_url": "https://news.test/wp-content/uploads/bus.png", "upload_state": "uploaded", "created_at": ms(5)}},
		{"terms", map[string]any{"profile_id": "a", "taxonomy": "category", "wp_id": 3, "name": "देश", "slug": "desh", "parent_id": 0, "count": 12}},
		{"terms", map[string]any{"profile_id": "a", "taxonomy": "post_tag", "wp_id": 9, "name": "rain", "slug": "rain", "parent_id": 0, "count": 2}},
	}
	rows = append(rows, post(11, "hi", "a", hindiTitle, "गंगा का जलस्तर बढ़ने से बीस गाँवों में पानी भर गया है।", "hi", "draft", "dirty", 101, "m1")...)
	rows = append(rows, post(12, "hinglish", "a", hinglishTitle, "Subah se ho rahi barish ki wajah se kai sadkein band hain.", "hinglish", "pending", "queued", 102, "")...)
	rows = append(rows, post(13, "en", "a", englishTitle, "The council approved four new bus routes on Tuesday.", "en", "publish", "synced", 103, "m2")...)
	rows = append(rows, post(14, "gone", "a", "Picture removed", "Its picture is no longer here.", "en", "draft", "local", 0, "m-removed")...)
	rows = append(rows, post(15, "other", "b", "दूसरी साइट की ख़बर", "दूसरी साइट पर लिखी गई ख़बर।", "hi", "draft", "local", 0, "")...)
	rows = append(rows,
		outbox(1, "hinglish", "save_post", "queued", 0),
		outbox(2, "hi", "save_post", "running", 1),
		outbox(3, "hi", "save_post", "blocked", 3),
		outbox(4, "en", "save_post", "done", 1),
		outbox(5, "en", "trash_post", "queued", 0),
		row{"review_notes", map[string]any{"id": 1, "post_id": "hinglish", "wp_id": 102, "author": "Ravi", "body": "Headline chhota karo, please.",
			"created_at": ms(6), "remote_id": 5001, "author_id": 31, "kind": "returned"}},
		row{"review_notes", map[string]any{"id": 2, "post_id": "hi", "wp_id": 101, "author": "Asha", "body": "तस्वीर बदल दी है।",
			"created_at": ms(7), "remote_id": 0, "author_id": 7, "kind": "note"}},
		row{"site_snapshots", map[string]any{"id": 1, "profile_id": "a", "kind": "health", "data": `{"wpVersion":"7.1"}`, "taken_at": ms(8)}},
		row{"site_snapshots", map[string]any{"id": 2, "profile_id": "a", "kind": "stats:30", "data": `{"days":30}`, "taken_at": ms(8)}},
		row{"ai_runs", map[string]any{"id": 1, "post_id": "hi", "action": "review", "model": "qwen2.5:1.5b", "input_tokens": 812,
			"output_tokens": 240, "cost_usd": 0, "created_at": ms(8), "millis": 11000, "error": ""}},
		row{"settings", map[string]any{"key": "settings", "value": `{"theme":"dark","missedSchedule":"publish","activeProfileId":"a","autosaveHistoryDays":45}`}},
		row{"activity_log", map[string]any{"id": 1, "profile_id": "a", "kind": "publish", "message": "Published “" + englishTitle + "”", "created_at": ms(9)}},
	)
	return rows
}

// lostByDesign lists what an upgrade drops on purpose: version 2 replaced the
// unused sync_error text, version 4 drops featured images that are not in the
// library.
var lostByDesign = map[string]bool{"posts.sync_error": true}

// createAt writes the fixture into a database of the given version.
func createAt(t *testing.T, path string, version int) {
	t.Helper()
	d := must(open(ctx, path, migrations(t)[:version]))(t)
	defer d.Close()
	for _, r := range fixture() {
		cols := columns(t, d.db, r.table)
		var names, marks []string
		var args []any
		for name, v := range r.cols {
			if cols[name] || name == "rowid" {
				names, marks, args = append(names, name), append(marks, "?"), append(args, v)
			}
		}
		must(d.db.Exec(`INSERT INTO `+r.table+` (`+strings.Join(names, ", ")+`) VALUES (`+strings.Join(marks, ", ")+`)`, args...))(t)
	}
	equal(t, userVersion(t, path), version)
}

func columns(t *testing.T, db *sql.DB, table string) map[string]bool {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	names := must(collect(rows, err, func(s scanner) (n string, err error) { return n, s.Scan(&n) }))(t)
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

// dump reads every row of every table, keyed by table and rowid.
func dump(t *testing.T, path string) map[string]map[int64]map[string]any {
	t.Helper()
	db := must(sql.Open("sqlite", dsn(path, true)))(t)
	defer db.Close()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE 'posts_fts_%'`)
	tables := must(collect(rows, err, func(s scanner) (n string, err error) { return n, s.Scan(&n) }))(t)
	out := map[string]map[int64]map[string]any{}
	for _, table := range tables {
		rs := must(db.Query(`SELECT rowid AS _rowid, * FROM ` + table))(t)
		names := must(rs.Columns())(t)
		out[table] = map[int64]map[string]any{}
		for rs.Next() {
			vals := make([]any, len(names))
			ptrs := make([]any, len(names))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			ok(t, rs.Scan(ptrs...))
			m := map[string]any{}
			for i, n := range names[1:] {
				m[n] = vals[i+1]
			}
			out[table][vals[0].(int64)] = m
		}
		ok(t, rs.Err())
		rs.Close()
	}
	return out
}

// kept checks that every row and value of before is still in after, which is
// upgraded unless old is set.
func kept(t *testing.T, before, after map[string]map[int64]map[string]any, old bool) {
	t.Helper()
	for table, rows := range before {
		for id, cols := range rows {
			now, found := after[table][id]
			if !found {
				t.Errorf("%s row %d lost: %v", table, id, cols)
				continue
			}
			for name, v := range cols {
				if _, has := now[name]; !has || lostByDesign[table+"."+name] {
					continue
				}
				if table == "posts" && name == "featured_media_id" && v == "m-removed" && !old {
					if now[name] != "" {
						t.Errorf("a featured image that is not in the library was kept: %v", now[name])
					}
					continue
				}
				if !reflect.DeepEqual(now[name], v) {
					t.Errorf("%s row %d column %s: was %v, now %v", table, id, name, v, now[name])
				}
			}
		}
	}
}

// readable checks the upgraded database through the store, as the app reads it.
func readable(t *testing.T, d *DB) {
	t.Helper()
	ps := must(d.ListProfiles(ctx))(t)
	if len(ps) != 2 || !ps[0].HasCompanion && !ps[1].HasCompanion {
		t.Errorf("profiles: %+v", ps)
	}
	for id, title := range map[string]string{"hi": hindiTitle, "hinglish": hinglishTitle, "en": englishTitle} {
		p := must(d.GetPost(ctx, id))(t)
		if p.Title != title || !strings.Contains(p.Content, "<p>") || p.Revision != 4 || len(p.Tags) != 2 || string(p.Meta) == "{}" {
			t.Errorf("post %s: %+v", id, p)
		}
	}
	equal(t, must(d.GetPost(ctx, "en"))(t).FeaturedMediaID, "m2")
	equal(t, must(d.GetPost(ctx, "gone"))(t).FeaturedMediaID, "")
	for word, want := range map[string]string{"जलस्तर": "hi", "barish": "hinglish", "council": "en"} {
		page := must(d.ListPosts(ctx, core.PostFilter{ProfileID: "a", Search: word}))(t)
		if page.Total != 1 || page.Items[0].ID != want {
			t.Errorf("search %q: %+v", word, page.Items)
		}
	}
	states := []string{}
	for _, i := range must(d.ListOutbox(ctx, "a"))(t) {
		states = append(states, i.State)
	}
	equal(t, states, []string{"queued", "running", "blocked", "queued"})
	equal(t, len(must(d.ListPostVersions(ctx, "hi"))(t)), 2)
	if _, total, err := d.ListMedia(ctx, "a", "", 0, 0); err != nil || total != 2 {
		t.Errorf("media: %d, %v", total, err)
	}
	notes := must(d.ListReviewNotes(ctx, "hinglish"))(t)
	if len(notes) != 1 || notes[0].Body != "Headline chhota karo, please." {
		t.Errorf("notes: %+v", notes)
	}
	must(d.GetSnapshot(ctx, "a", "health"))(t)
	s := must(d.GetSettings(ctx))(t)
	if s.Theme != "dark" || s.ActiveProfileID != "a" || s.AutosaveHistoryDays != 45 || !s.AIKeySet {
		t.Errorf("settings: %+v", s)
	}
	equal(t, len(must(d.ListTerms(ctx, "a", "category"))(t)), 1)
	var check string
	ok(t, d.db.QueryRow(`PRAGMA integrity_check`).Scan(&check))
	equal(t, check, "ok")
}

func TestUpgradeFromEveryVersionKeepsEverything(t *testing.T) {
	latest := len(migrations(t))
	for v := 1; v < latest; v++ {
		t.Run(fmt.Sprintf("from %d", v), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "newsdesk.db")
			createAt(t, path, v)
			before := dump(t, path)

			d := openAt(t, path)
			equal(t, userVersion(t, path), latest)
			kept(t, before, dump(t, path), false)
			readable(t, d)

			// The backup is the database as it was, and can be put back.
			bs := must(backups(path))(t)
			if len(bs) != 1 || !strings.HasSuffix(bs[0], fmt.Sprintf("-v%d.bak", v)) {
				t.Fatalf("backups: %v", bs)
			}
			equal(t, dump(t, bs[0]), before)
			ok(t, d.Close())
			restore(t, bs[0], path)
			equal(t, userVersion(t, path), v)
			again := openAt(t, path)
			kept(t, before, dump(t, path), false)
			readable(t, again)
		})
	}
}

// restore is what the user guide asks for: with NewsDesk quit, move the
// database and its -wal and -shm files away and copy the backup in its place.
func restore(t *testing.T, backup, path string) {
	t.Helper()
	aside := filepath.Join(t.TempDir(), "set-aside")
	ok(t, os.MkdirAll(aside, 0o700))
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Rename(path+suffix, filepath.Join(aside, filepath.Base(path)+suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	in := must(os.Open(backup))(t)
	defer in.Close()
	out := must(os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600))(t)
	must(io.Copy(out, in))(t)
	ok(t, out.Close())
}

func TestNewerDatabaseIsRefusedAndLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "newsdesk.db")
	createAt(t, path, len(migrations(t)))
	db := must(sql.Open("sqlite", dsn(path, true)))(t)
	must(db.Exec(`PRAGMA user_version = 99`))(t)
	ok(t, db.Close())
	before := files(t, path)

	_, err := Open(ctx, path)
	if err == nil || !strings.Contains(err.Error(), "newer NewsDesk") || !strings.Contains(err.Error(), "has not changed it") || errors.Is(err, ErrDamaged) {
		t.Fatalf("got %v", err)
	}
	equal(t, files(t, path), before)
	if bs := must(backups(path))(t); len(bs) != 0 {
		t.Errorf("backed up: %v", bs)
	}
}

// files reads the database and its companions; a missing one reads as "".
func files(t *testing.T, path string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		b, err := os.ReadFile(path + suffix)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if len(b) > 0 {
			out[suffix] = string(b)
		}
	}
	return out
}

func TestDamagedFileIsRefusedAndNeverOverwritten(t *testing.T) {
	good := filepath.Join(t.TempDir(), "newsdesk.db")
	createAt(t, good, len(migrations(t)))
	db := must(sql.Open("sqlite", dsn(good, true)))(t)
	// Enough rows for a file of several pages, and no -wal left beside it.
	must(db.Exec(`INSERT INTO activity_log (kind, message, created_at) WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 200) SELECT 'x', printf('%0500d', i), 1 FROM n`))(t)
	must(db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`))(t)
	ok(t, db.Close())
	whole := must(os.ReadFile(good))(t)
	if len(whole) < 20*4096 {
		t.Fatalf("fixture too small: %d bytes", len(whole))
	}

	for name, content := range map[string][]byte{
		"text":           []byte(strings.Repeat("not a database ", 500)),
		"zip":            append([]byte("PK\x03\x04"), make([]byte, 5000)...),
		"header only":    whole[:100],
		"first page":     whole[:4096],
		"cut in half":    whole[:len(whole)/2],
		"short by bytes": whole[:len(whole)-10],
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "newsdesk.db")
			ok(t, os.WriteFile(path, content, 0o600))
			_, err := Open(ctx, path)
			if !errors.Is(err, ErrDamaged) || !strings.Contains(err.Error(), "has not changed it") || !strings.Contains(err.Error(), path) {
				t.Fatalf("got %v", err)
			}
			equal(t, files(t, path), map[string]string{"": string(content)})
			if bs := must(backups(path))(t); len(bs) != 0 {
				t.Errorf("backed up: %v", bs)
			}
		})
	}
}

// upgradeAndDie runs in a child process that kills itself at a step of the upgrade.
func upgradeAndDie(arg string) {
	path, point, _ := strings.Cut(arg, "|")
	crashPoint = func(at string) {
		if at == point {
			fmt.Println("dying at " + at)
			self, _ := os.FindProcess(os.Getpid())
			self.Kill()
			select {}
		}
	}
	_, err := Open(ctx, path)
	fmt.Println("not killed:", err)
	os.Exit(3)
}

func TestCrashDuringUpgradeLeavesOldOrNew(t *testing.T) {
	latest := len(migrations(t))
	points := []string{"backup written", "backup renamed"}
	for _, m := range migrations(t)[1:] {
		points = append(points, "migrated "+m.name)
	}
	points = append(points, "upgraded")
	for _, point := range points {
		t.Run(point, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "newsdesk.db")
			createAt(t, path, 1)
			before := dump(t, path)

			cmd := exec.Command(os.Args[0], "-test.run=^$")
			cmd.Env = append(os.Environ(), "NEWSDESK_TEST_UPGRADE_AND_DIE="+path+"|"+point)
			out, err := cmd.Output()
			if err == nil || string(out) != "dying at "+point+"\n" {
				t.Fatalf("child: %v, output %q", err, out)
			}

			want := 1
			if point == "upgraded" {
				want = latest
			}
			equal(t, userVersion(t, path), want)
			equal(t, schema(t, path), schemaOf(t, want))
			kept(t, before, dump(t, path), want == 1)
			for _, b := range must(backups(path))(t) {
				equal(t, dump(t, b), before)
			}

			// The next start finishes the upgrade; an unfinished backup from an
			// earlier crash is removed once it is old.
			for _, e := range must(os.ReadDir(filepath.Dir(path)))(t) {
				if strings.Contains(e.Name(), tmpInfix) {
					old := time.Now().Add(-2 * time.Hour)
					ok(t, os.Chtimes(filepath.Join(filepath.Dir(path), e.Name()), old, old))
				}
			}
			d := openAt(t, path)
			equal(t, userVersion(t, path), latest)
			kept(t, before, dump(t, path), false)
			readable(t, d)
			if want == 1 {
				noTempFiles(t, path)
			}
		})
	}
}

// schema is the tables, indexes and columns of a database, for comparing
// versions.
func schema(t *testing.T, path string) []string {
	t.Helper()
	db := must(sql.Open("sqlite", dsn(path, true)))(t)
	defer db.Close()
	rows, err := db.Query(`SELECT type || ' ' || name || ' ' || coalesce(sql, '') FROM sqlite_master ORDER BY type, name`)
	out := must(collect(rows, err, func(s scanner) (v string, err error) { return v, s.Scan(&v) }))(t)
	return slices.Compact(out)
}

func schemaOf(t *testing.T, version int) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fresh.db")
	createAt(t, path, version)
	return schema(t, path)
}
