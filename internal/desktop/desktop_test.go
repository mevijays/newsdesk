package desktop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	// Child mode for TestLockAcrossProcesses: hold the lock until killed.
	if p := os.Getenv("TEST_HOLD_LOCK"); p != "" {
		l, err := TryLock(p)
		if err != nil {
			os.Exit(1)
		}
		os.Stdout.WriteString("held\n")
		time.Sleep(time.Minute)
		l.Release()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", ".newsdesk")
	t.Setenv(HomeEnv, dir)
	got, err := DataDir()
	if err != nil || got != dir {
		t.Fatalf("got %q, %v", got, err)
	}
	if !isWindows {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := DataDir(); err != nil {
			t.Fatal(err)
		}
		if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
			t.Fatalf("mode %v", fi.Mode())
		}
	}

	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0o600)
	t.Setenv(HomeEnv, file)
	if _, err := DataDir(); err == nil {
		t.Fatal("a file was accepted as data folder")
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "run.json")
	for _, s := range []string{"one", "two"} {
		if err := WriteFileAtomic(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path); string(b) != s {
			t.Fatalf("got %q", b)
		}
	}
	if fi, _ := os.Stat(path); !isWindows && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}

func TestLockAcrossProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "service.lock")
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), "TEST_HOLD_LOCK="+path)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { child.Process.Kill(); child.Wait() })
	if _, err := out.Read(make([]byte, 5)); err != nil {
		t.Fatal(err)
	}

	if _, err := TryLock(path); !errors.Is(err, ErrLocked) {
		t.Fatalf("want ErrLocked, got %v", err)
	}
	if held, err := Held(path); !held || err != nil {
		t.Fatalf("held %v, %v", held, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := WaitLock(ctx, path); !errors.Is(err, ErrLocked) {
		t.Fatalf("want ErrLocked, got %v", err)
	}

	// A crash must free the lock although the file stays.
	child.Process.Kill()
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	l, err := WaitLock(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	l.Release()
	if held, err := Held(path); held || err != nil {
		t.Fatalf("held %v, %v", held, err)
	}
}

func TestLogFileIsBounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "app.log")
	l, err := OpenLog(path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	line := bytes.Repeat([]byte("x"), 99)
	for range 100 {
		if _, err := l.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	l.Close()
	for _, p := range []string{path, path + ".1"} {
		if fi, err := os.Stat(p); err != nil || fi.Size() == 0 || fi.Size() > 1000 {
			t.Fatalf("%s: %v %v", p, fi, err)
		}
	}
	if _, err := l.Write(line); err == nil {
		t.Fatal("write after close succeeded")
	}
}

func TestOpenBrowserRefusesOtherSchemes(t *testing.T) {
	for _, s := range []string{"file:///etc/passwd", "javascript:alert(1)", "-a Calculator", "", "http:"} {
		if err := OpenBrowser(s); err == nil || strings.Contains(err.Error(), "passwd") {
			t.Errorf("%q: %v", s, err)
		}
	}
}
