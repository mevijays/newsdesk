package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"newsdesk/internal/desktop"
)

// These tests run the real program. They use --no-browser, a temporary data
// folder and home, and nothing that touches the keychain or login items.

func build(t *testing.T, version string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs the program")
	}
	exe := filepath.Join(t.TempDir(), "newsdesk-"+version)
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cmd := exec.Command("go", "build", "-ldflags", "-X newsdesk/internal/core.Version="+version, "-o", exe, ".")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	t.Cleanup(func() { // whatever happened, leave no process behind
		if runtime.GOOS == "windows" {
			exec.Command("taskkill", "/F", "/IM", filepath.Base(exe)).Run()
		} else {
			exec.Command("pkill", "-9", "-f", exe).Run()
		}
	})
	return exe
}

type home struct {
	t   *testing.T
	dir string
}

func newHome(t *testing.T) home { return home{t, filepath.Join(t.TempDir(), ".newsdesk")} }

func (h home) command(exe string, args ...string) *exec.Cmd {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	h.t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, exe, args...)
	user := filepath.Dir(h.dir)
	cmd.Env = append(os.Environ(), desktop.HomeEnv+"="+h.dir, "HOME="+user, "USERPROFILE="+user)
	return cmd
}

func (h home) launch(exe string) (address string) {
	h.t.Helper()
	var out, errs bytes.Buffer
	cmd := h.command(exe, "--no-browser")
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		h.t.Errorf("launcher: %v: %s", err, &errs)
		return ""
	}
	address = strings.TrimSpace(out.String())
	if !strings.HasPrefix(address, "http://127.0.0.1:") || !strings.Contains(address, "/launch?t=") {
		h.t.Errorf("launcher printed %q", address)
	}
	return address
}

func (h home) info() runInfo {
	h.t.Helper()
	info, err := readRunInfo(h.dir)
	if err != nil {
		h.t.Fatal(err)
	}
	return info
}

func (h home) starts() int {
	b, _ := os.ReadFile(logPath(h.dir))
	return strings.Count(string(b), `msg="service started"`)
}

// quit stops the service through the control route and waits until it is gone.
func (h home) quit() {
	h.t.Helper()
	if err := h.info().call(context.Background(), "POST", "/control/quit", http.StatusAccepted, nil); err != nil {
		h.t.Fatal(err)
	}
	h.waitStopped()
	if _, err := os.Stat(runPath(h.dir)); err == nil {
		h.t.Error("run.json left after a clean exit")
	}
}

func (h home) waitStopped() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	l, err := desktop.WaitLock(ctx, serviceLockPath(h.dir))
	if err != nil {
		h.t.Fatalf("service still running: %v", err)
	}
	l.Release()
}

func wantProcesses(t *testing.T, exe string, want int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	var pids []string
	for range 100 { // a process that released its lock may still be exiting
		out, _ := exec.Command("pgrep", "-f", exe).Output()
		if pids = strings.Fields(string(out)); len(pids) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("want %d running, found %v", want, pids)
}

func TestTwoLaunchersOneService(t *testing.T) {
	exe, h := build(t, "1.0.0"), newHome(t)
	addresses := make([]string, 2)
	var wg sync.WaitGroup
	for i := range addresses {
		wg.Go(func() { addresses[i] = h.launch(exe) })
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
	wantProcesses(t, exe, 1)
	if n := h.starts(); n != 1 {
		t.Fatalf("%d services were started", n)
	}
	info := h.info()
	if info.Version != "1.0.0" || info.PID == 0 {
		t.Fatalf("%+v", info)
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{h.dir: 0o700, runPath(h.dir): 0o600, logPath(h.dir): 0o600} {
			if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != want {
				t.Errorf("%s: %v %v", path, fi.Mode(), err)
			}
		}
	}

	for _, address := range addresses {
		u, _ := url.Parse(address)
		if u.Port() != strconv.Itoa(info.Port) {
			t.Fatalf("%s is not the service on port %d", u.Host, info.Port)
		}
		jar, _ := cookiejar.New(nil)
		browser := &http.Client{Jar: jar, Timeout: 10 * time.Second}
		get := func(address string) (int, string) {
			res, err := browser.Get(address)
			if err != nil {
				t.Fatal("request failed")
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			return res.StatusCode, string(b)
		}
		origin := "http://" + u.Host
		if code, _ := get(origin + "/api/bootstrap"); code != 401 {
			t.Fatalf("without a session: %d", code)
		}
		get(address)
		if code, body := get(origin + "/api/bootstrap"); code != 200 || !strings.Contains(body, `"version":"1.0.0"`) {
			t.Fatalf("bootstrap: %d %s", code, body)
		}
		browser.Jar, _ = cookiejar.New(nil)
		if code, _ := get(address); code != 403 {
			t.Fatalf("launch link worked twice: %d", code)
		}
		if b, _ := os.ReadFile(logPath(h.dir)); strings.Contains(string(b), u.Query().Get("t")) || strings.Contains(string(b), info.Secret) {
			t.Fatal("secret in the log")
		}
	}

	// A later double-click reuses the service; a second --serve steps back.
	h.launch(exe)
	if out, err := h.command(exe, "--serve").CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("second service: %v %s", err, out)
	}
	if h.info() != info || h.starts() != 1 {
		t.Fatal("the service was replaced")
	}
	h.quit()
	wantProcesses(t, exe, 0)
}

func TestLaunchAfterCrash(t *testing.T) {
	exe, h := build(t, "1.0.0"), newHome(t)
	h.launch(exe)
	old := h.info()
	p, err := os.FindProcess(old.PID)
	if err != nil {
		t.Fatal(err)
	}
	p.Kill()
	h.waitStopped()

	// Another program now has the old port. It must not be sent the old secret.
	ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(old.Port)))
	if err != nil {
		t.Skipf("the old port was taken: %v", err)
	}
	var hits atomic.Int32
	other := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) })}
	go other.Serve(ln)
	defer other.Close()

	h.launch(exe)
	if now := h.info(); now.PID == old.PID || now.Port == old.Port || now.Secret == old.Secret {
		t.Fatalf("stale run.json: %+v", now)
	}
	if hits.Load() != 0 {
		t.Fatal("the launcher talked to another program")
	}
	h.quit()

	if err := os.WriteFile(runPath(h.dir), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.launch(exe)
	h.quit()
	wantProcesses(t, exe, 0)
}

func TestOtherVersionIsReplaced(t *testing.T) {
	v1, v2, h := build(t, "1.0.0"), build(t, "2.0.0"), newHome(t)
	h.launch(v1)
	h.launch(v2)
	if info := h.info(); info.Version != "2.0.0" {
		t.Fatalf("%+v", info)
	}
	wantProcesses(t, v1, 0)
	wantProcesses(t, v2, 1)
	h.quit()
	wantProcesses(t, v2, 0)
}

func TestStartFailureIsExplained(t *testing.T) {
	exe, h := build(t, "1.0.0"), newHome(t)
	if err := os.MkdirAll(filepath.Join(h.dir, "newsdesk.db"), 0o700); err != nil { // a folder in place of the database
		t.Fatal(err)
	}
	start := time.Now()
	out, err := h.command(exe, "--no-browser").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "could not open its database") || !strings.Contains(string(out), filepath.Join(h.dir, "logs")) {
		t.Fatalf("%v: %s", err, out)
	}
	if time.Since(start) > 30*time.Second {
		t.Fatal("waited although the service had stopped")
	}
	wantProcesses(t, exe, 0)
}

func TestVersionFlag(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"-psn_0_1", "--version"}, &out, &errs); code != 0 || !strings.HasPrefix(out.String(), "NewsDesk ") {
		t.Fatalf("%d %s %s", code, &out, &errs)
	}
	if code := run([]string{"--nonsense"}, &out, &errs); code != 2 {
		t.Fatal(code)
	}
}

func TestListenFallsBack(t *testing.T) {
	first, err := listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	port := first.Addr().(*net.TCPAddr).Port
	second, err := listen(port)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if a := second.Addr().(*net.TCPAddr); a.Port == port || !a.IP.IsLoopback() {
		t.Fatal(a)
	}
}

func TestLoginItemIsOffWithOtherHome(t *testing.T) {
	t.Setenv(desktop.HomeEnv, t.TempDir())
	if setStartAtLogin(true) == nil {
		t.Fatal("a login item was created")
	}
	if err := setStartAtLogin(false); err != nil {
		t.Fatal(err)
	}
}

func TestReadRunInfo(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []runInfo{{}, {Port: 1}, {Secret: "x"}, {Port: 70000, Secret: "x"}} {
		b, _ := json.Marshal(bad)
		os.WriteFile(runPath(dir), b, 0o600)
		if _, err := readRunInfo(dir); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

// Installers run --quit before they replace the program, which Windows keeps locked while it runs.
func TestQuitFlagStopsTheService(t *testing.T) {
	exe := build(t, "1.0.0")
	h := newHome(t)
	if out, err := h.command(exe, "--quit").CombinedOutput(); err != nil { // nothing running yet
		t.Fatalf("--quit with no service: %v: %s", err, out)
	}
	if h.launch(exe) == "" {
		return
	}
	wantProcesses(t, exe, 1)
	if out, err := h.command(exe, "--quit").CombinedOutput(); err != nil {
		t.Fatalf("--quit: %v: %s", err, out)
	}
	if held, err := desktop.Held(serviceLockPath(h.dir)); err != nil || held {
		t.Fatalf("service lock still held after --quit (%v)", err)
	}
	wantProcesses(t, exe, 0)
}
