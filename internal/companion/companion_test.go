package companion

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

type fakeWP struct {
	core.WordPress
	mu    sync.Mutex
	lock  core.PostLock
	err   error
	calls []string
}

func (f *fakeWP) answer(name string, c core.Credentials, id int64) (core.PostLock, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("%s %s %d %s", name, c.Username, id, c.AppPassword))
	return f.lock, f.err
}

func (f *fakeWP) GetPostLock(_ context.Context, c core.Credentials, id int64) (core.PostLock, error) {
	return f.answer("get", c, id)
}

func (f *fakeWP) TakePostLock(_ context.Context, c core.Credentials, id int64) (core.PostLock, error) {
	return f.answer("take", c, id)
}

type fakeSecrets struct{ m map[string]string }

func (s fakeSecrets) Set(_ context.Context, k, v string) error { s.m[k] = v; return nil }
func (s fakeSecrets) Delete(_ context.Context, k string) error { delete(s.m, k); return nil }
func (s fakeSecrets) Get(_ context.Context, k string) (string, error) {
	v, ok := s.m[k]
	if !ok {
		return "", core.ErrNotFound
	}
	return v, nil
}

type env struct {
	db   *store.DB
	wp   *fakeWP
	svc  *Service
	prof core.Profile
	post core.Post // on the site
	new  core.Post // only here
}

func newEnv(t *testing.T) *env {
	t.Setenv("NEWSDESK_HOME", t.TempDir())
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "newsdesk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := &env{db: db, wp: &fakeWP{lock: core.PostLock{Known: true}}}
	e.prof = core.Profile{ID: "p1", SiteURL: "https://news.example", RestURL: "https://news.example/wp-json/", HasCompanion: true,
		User: core.RemoteUser{ID: 7, Username: "asha"}, Status: core.ProfileConnected, CreatedAt: time.Now()}
	if err := db.SaveProfile(t.Context(), e.prof); err != nil {
		t.Fatal(err)
	}
	secrets := fakeSecrets{m: map[string]string{core.ProfileSecret("p1"): "pass"}}
	for i, wpid := range []int64{41, 0} {
		p, err := db.SavePost(t.Context(), core.Post{ID: fmt.Sprint("s", i), ProfileID: "p1", WPID: wpid, Title: "T", Status: core.StatusDraft,
			SyncState: core.SyncSynced, CreatedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if wpid > 0 {
			e.post = p
		} else {
			e.new = p
		}
	}
	e.svc = New(Deps{Store: db, Secrets: secrets, WordPress: e.wp})
	return e
}

func code(err error) string { return issueCode(err) }

func TestLock(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	since := time.Date(2026, 12, 11, 7, 0, 0, 0, time.UTC)
	e.wp.lock = core.PostLock{Known: true, Held: true, UserID: 3, Name: "Ravi", Since: &since}
	lock, err := e.svc.Lock(ctx, e.post.ID)
	if err != nil || !lock.Held || lock.Name != "Ravi" || e.wp.calls[0] != "get asha 41 pass" {
		t.Fatalf("%+v %v %v", lock, err, e.wp.calls)
	}
	if lock, err = e.svc.TakeLock(ctx, e.post.ID); err != nil || !lock.Held || e.wp.calls[1] != "take asha 41 pass" {
		t.Fatalf("take %+v %v", lock, err)
	}

	// A story only on this computer.
	if lock, err = e.svc.Lock(ctx, e.new.ID); err != nil || lock.Known {
		t.Errorf("local story: %+v %v", lock, err)
	}
	if _, err = e.svc.TakeLock(ctx, e.new.ID); code(err) != core.IssueNotSaved {
		t.Errorf("take on a local story: %v", err)
	}
	if _, err = e.svc.Lock(ctx, "nope"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("missing story: %v", err)
	}
	if n := len(e.wp.calls); n != 2 {
		t.Errorf("%d calls to the site", n)
	}
}

func TestLockQuietFailures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		takeCode string // TakeLock's issue; "" for Known false and no error
	}{
		{"offline", &core.IssueError{Issue: core.Issue{Code: core.IssueUnreachable}, Err: core.ErrOffline}, ""},
		{"gone from the site", fmt.Errorf("HTTP 404 rest_post_invalid_id (%w)", core.ErrNotFound), ""},
		{"slow", context.DeadlineExceeded, ""},
		{"not permitted", &core.IssueError{Issue: core.Issue{Code: core.IssueNotPermitted}}, core.IssueNotPermitted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.wp.err = tc.err
			if lock, err := e.svc.Lock(t.Context(), e.post.ID); err != nil || lock.Known {
				t.Errorf("Lock: %+v %v", lock, err)
			}
			lock, err := e.svc.TakeLock(t.Context(), e.post.ID)
			if code(err) != tc.takeCode || (tc.takeCode == "" && (err != nil || lock.Known)) {
				t.Errorf("TakeLock: %+v %v", lock, err)
			}
		})
	}
}

func TestLockWithoutCompanion(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	// The plugin was removed from the site: the profile learns it.
	e.wp.err = &core.IssueError{Issue: core.Issue{Code: core.IssueNoCompanion}}
	if lock, err := e.svc.Lock(ctx, e.post.ID); err != nil || lock.Known {
		t.Fatalf("%+v %v", lock, err)
	}
	if p, _ := e.db.GetProfile(ctx, "p1"); p.HasCompanion {
		t.Fatal("the profile still has the companion")
	}
	// From now on the site is not asked.
	if _, err := e.svc.TakeLock(ctx, e.post.ID); code(err) != core.IssueNoCompanion {
		t.Errorf("take: %v", err)
	}
	if lock, err := e.svc.Lock(ctx, e.post.ID); err != nil || lock.Known || len(e.wp.calls) != 1 {
		t.Errorf("%+v %v %v", lock, err, e.wp.calls)
	}
}

func TestLockDisconnected(t *testing.T) {
	e := newEnv(t)
	if _, err := e.db.PatchProfile(t.Context(), "p1", func(p *core.Profile) error { p.Status = core.ProfileNeedsReconnect; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, f := range []func(context.Context, string) (core.PostLock, error){e.svc.Lock, e.svc.TakeLock} {
		if lock, err := f(t.Context(), e.post.ID); err != nil || lock.Known {
			t.Errorf("%+v %v", lock, err)
		}
	}
	if len(e.wp.calls) != 0 {
		t.Errorf("site asked: %v", e.wp.calls)
	}
}

func TestPackage(t *testing.T) {
	svc := New(Deps{})
	name, data, err := svc.Package()
	if err != nil || name != "newsdesk-companion.zip" {
		t.Fatal(name, err)
	}
	_, again, _ := New(Deps{}).Package()
	if !bytes.Equal(data, again) {
		t.Error("the zip differs between builds")
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, "newsdesk-companion/") {
			t.Errorf("file outside the plugin folder: %s", f.Name)
		}
		found[f.Name] = true
		if f.Name == "newsdesk-companion/newsdesk-companion.php" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			if !bytes.Contains(b, []byte("Plugin Name:       NewsDesk Companion")) || !bytes.Contains(b, []byte("Text Domain:       newsdesk-companion")) {
				t.Error("main file without its header")
			}
		}
	}
	for _, want := range []string{"newsdesk-companion/readme.txt", "newsdesk-companion/uninstall.php", "newsdesk-companion/includes/class-newsdesk-companion-rest.php"} {
		if !found[want] {
			t.Errorf("%s missing", want)
		}
	}
}
