package media

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestFilesAreSafe(t *testing.T) {
	l := newLibrary(t)
	if _, _, err := add(t, l, encJPEG(t, quadrants(1000, 500))); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{l.dir + "/p1", l.dir + "/p1/m1", l.dir + "/p1/m1.thumb"} {
			fi, err := os.Stat(p)
			if err != nil || fi.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s: %v %v", p, fi.Mode(), err)
			}
		}
	}
	for _, m := range []core.Media{{ID: "../p1/m1", ProfileID: "p1"}, {ID: "m1", ProfileID: ".."}, {ID: "M1", ProfileID: "p1"}, {ID: "", ProfileID: "p1"}} {
		if _, _, err := l.Open(m); err == nil {
			t.Errorf("%+v opened", m)
		}
	}
	// Left by a crash: a temporary file is never under a final name and goes at start.
	os.WriteFile(filepath.Join(l.tmp, "file-123"), []byte("half"), 0o600)
	l2, err := Open(l.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(l2.tmp); len(left) != 0 {
		t.Fatal("temporary files kept")
	}
	f, err := l2.Picture(context.Background(), core.Profile{ID: "p1"}, core.Media{ID: "m1", ProfileID: "p1"}, true)
	if err != nil || f.MIME != typeJPEG || f.ETag == "" {
		t.Fatal(err)
	}
	f.Close()
	if err := l2.Remove(core.Media{ID: "m1", ProfileID: "p1"}); err != nil || exists(l.dir+"/p1/m1") || exists(l.dir+"/p1/m1.thumb") {
		t.Fatal("not removed")
	}
}

func TestThumbnailMadeOnDemand(t *testing.T) {
	l := newLibrary(t)
	if _, _, err := add(t, l, encPNG(t, quadrants(900, 300))); err != nil {
		t.Fatal(err)
	}
	os.Remove(l.dir + "/p1/m1.thumb")
	f, err := l.Picture(context.Background(), core.Profile{ID: "p1"}, core.Media{ID: "m1", ProfileID: "p1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var b bytes.Buffer
	b.ReadFrom(f)
	if img := decodeAny(t, b.Bytes()); img.Bounds().Dx() != 400 || img.Bounds().Dy() != 133 {
		t.Fatal(img.Bounds())
	}
	// A small picture is its own thumbnail.
	l2 := newLibrary(t)
	add(t, l2, encPNG(t, quadrants(100, 80)))
	f2, err := l2.Picture(context.Background(), core.Profile{ID: "p1"}, core.Media{ID: "m1", ProfileID: "p1"}, true)
	if err != nil || filepath.Base(f2.Name()) != "m1" {
		t.Fatal(err)
	}
	f2.Close()
}

type orphanStore struct {
	core.Store
	profiles map[string]bool
	media    map[string]bool
}

func (s orphanStore) ListProfiles(context.Context) ([]core.Profile, error) {
	var out []core.Profile
	for id := range s.profiles {
		out = append(out, core.Profile{ID: id})
	}
	return out, nil
}

func (s orphanStore) GetProfile(_ context.Context, id string) (core.Profile, error) {
	if !s.profiles[id] {
		return core.Profile{}, core.ErrNotFound
	}
	return core.Profile{ID: id}, nil
}

func (s orphanStore) GetMedia(_ context.Context, id string) (core.Media, error) {
	if !s.media[id] {
		return core.Media{}, core.ErrNotFound
	}
	return core.Media{ID: id}, nil
}

func TestRemoveOrphans(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "media")
	old := time.Now().Add(-time.Hour)
	for _, p := range []string{"p1/keep", "p1/keep.thumb", "p1/gone", "p1/gone.thumb", "p1/cache/abc", "p2/x", "p1/.DS_Store"} {
		path := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(path), 0o700)
		os.WriteFile(path, []byte("x"), 0o600)
		os.Chtimes(path, old, old)
	}
	os.Chtimes(filepath.Join(dir, "p2"), old, old)
	l, err := Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveOrphans(context.Background(), orphanStore{profiles: map[string]bool{}}); err != nil || !exists(dir+"/p2/x") {
		t.Fatal("removed files while the database has no profile")
	}
	os.WriteFile(dir+"/p1/fresh", []byte("x"), 0o600) // made after Open
	if err := l.RemoveOrphans(context.Background(), orphanStore{profiles: map[string]bool{"p1": true}, media: map[string]bool{"keep": true}}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{"p1/keep": true, "p1/keep.thumb": true, "p1/gone": false, "p1/gone.thumb": false, "p1/cache/abc": true, "p2": false, "p1/fresh": true, "p1/.DS_Store": true} {
		if exists(filepath.Join(dir, p)) != want {
			t.Errorf("%s: exists %v", p, !want)
		}
	}
	if err := l.RemoveProfile("p1"); err != nil || exists(dir+"/p1") {
		t.Fatal("profile folder left")
	}
	if err := l.write(filepath.Join(dir, "p1", "cache", "late"), []byte("x")); err == nil || exists(dir+"/p1") {
		t.Fatal("a late fetch brought the folder of a removed profile back")
	}
}

func TestBaseName(t *testing.T) {
	long := strings.Repeat("क", 49) + "कि" // 150 bytes end inside the last syllable
	for in, want := range map[string]string{
		"photo.JPG": "photo",
		"C:\\Users\\a\\Desktop\\मेरी फ़ोटो.jpeg": "मेरी फ़ोटो",
		"../../etc/passwd":        "passwd",
		"report 12.5":             "report 12.5",
		"  a\tb\x00c\u202e.png  ": "a bc",
		"x<>:\"|?*y.webp":         "xy",
		"...":                     "",
		"क्षत्रिय\u200d.heic":     "क्षत्रिय\u200d",
		long:                      strings.Repeat("क", 49),
		strings.Repeat("a", 300):  strings.Repeat("a", 150),
	} {
		if got := BaseName(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
