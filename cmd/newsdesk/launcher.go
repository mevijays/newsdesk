package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/desktop"
)

const (
	startTimeout = time.Minute // a database upgrade can take a while
	pollInterval = 50 * time.Millisecond
	quitTimeout  = 30 * time.Second // the service finishes saving before it stops
)

// runInfo is run.json: how the launcher reaches the service.
type runInfo struct {
	PID     int    `json:"pid"`
	Port    int    `json:"port"`
	Secret  string `json:"secret"`
	Version string `json:"version"`
}

func readRunInfo(dir string) (runInfo, error) {
	var info runInfo
	b, err := os.ReadFile(runPath(dir))
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return info, err
	}
	if info.Port <= 0 || info.Port > 65535 || info.Secret == "" {
		return info, errors.New("run.json is incomplete")
	}
	return info, nil
}

// controlClient ignores proxy settings and never follows a redirect with the secret.
var controlClient = &http.Client{
	Timeout:       3 * time.Second,
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (i runInfo) call(ctx context.Context, method, path string, want int, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", i.Port, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+i.Secret)
	res, err := controlClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		return fmt.Errorf("%s: status %d", path, res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(out)
}

func launch(ctx context.Context, dir string, noBrowser bool, stdout io.Writer) error {
	if exe, err := os.Executable(); err == nil && desktop.FromDiskImage(exe) {
		return errFromDiskImage
	}
	// Launchers take turns. Twice the timeout, so one that has to wait outlasts a slow start.
	waitCtx, cancel := context.WithTimeout(ctx, 2*startTimeout)
	defer cancel()
	lock, err := desktop.WaitLock(waitCtx, launcherLockPath(dir))
	if errors.Is(err, desktop.ErrLocked) {
		return errors.New("NewsDesk is already being started. Wait a moment and try again.")
	}
	if err != nil {
		return fmt.Errorf("NewsDesk cannot use its data folder.\n\n%w", err)
	}
	defer lock.Release()

	info, err := ensureService(ctx, dir)
	if err != nil {
		return err
	}
	var out struct{ Token string }
	if err := info.call(ctx, "POST", "/control/launch-token", http.StatusOK, &out); err != nil || out.Token == "" {
		return errors.New("NewsDesk is running but does not answer. Restart the computer and try again.")
	}
	address := fmt.Sprintf("http://127.0.0.1:%d/launch?t=%s", info.Port, url.QueryEscape(out.Token))
	if noBrowser {
		_, err := fmt.Fprintln(stdout, address)
		return err
	}
	if err := desktop.OpenBrowser(address); err != nil {
		return errors.New("NewsDesk is running, but the browser could not be opened. Choose a default browser in the system settings and open NewsDesk again.")
	}
	return nil
}

var errFromDiskImage = errors.New("Drag NewsDesk into the Applications folder first, then open it from there.\n\nIt cannot run from the disk image it came in.")

// stopService asks a running service to quit and waits until its lock is free,
// so that an installer can replace the program file. No service is not an error.
func stopService(ctx context.Context, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, quitTimeout)
	defer cancel()
	asked := false
	for {
		info, err := findService(ctx, dir)
		switch {
		case errors.Is(err, errNotRunning):
			return nil
		case err == nil && !asked:
			asked = info.call(ctx, "POST", "/control/quit", http.StatusAccepted, nil) == nil
		case err != nil && !errors.Is(err, errNotReady):
			return fmt.Errorf("NewsDesk cannot use its data folder.\n\n%w", err)
		}
		select {
		case <-ctx.Done():
			return errors.New("NewsDesk did not stop in time. Close it from its menu, or restart the computer, and try again.")
		case <-time.After(pollInterval):
		}
	}
}

// ensureService returns a running service of this version, starting or replacing one as needed.
func ensureService(ctx context.Context, dir string) (runInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	var child chan error // receives the exit of the service we started
	starts, quitSent := 0, false
	for {
		info, err := findService(ctx, dir)
		switch {
		case err == nil && info.Version == core.Version:
			return info, nil
		case err == nil && !quitSent:
			quitSent = info.call(ctx, "POST", "/control/quit", http.StatusAccepted, nil) == nil
		case errors.Is(err, errNotRunning) && child == nil:
			if starts++; starts > 3 {
				return info, startError(dir, false)
			}
			if child, err = startService(dir); err != nil {
				return info, fmt.Errorf("The NewsDesk service could not be started.\n\n%w", err)
			}
			quitSent = false
		case err != nil && !errors.Is(err, errNotRunning) && !errors.Is(err, errNotReady):
			return info, fmt.Errorf("NewsDesk cannot use its data folder.\n\n%w", err)
		}

		select {
		case err := <-child:
			if err != nil {
				return info, startError(dir, true)
			}
			child = nil // it found another service; look again
		case <-ctx.Done():
			return info, errors.New("NewsDesk did not start in time. Wait a minute and try again. If that does not help, restart the computer.")
		case <-time.After(pollInterval):
		}
	}
}

var errNotReady = errors.New("the service is not ready")

// findService trusts run.json only while the service lock is held. After a crash
// or reboot the file is stale and its port may belong to another program.
func findService(ctx context.Context, dir string) (runInfo, error) {
	held, err := desktop.Held(serviceLockPath(dir))
	if err != nil {
		return runInfo{}, err
	}
	if !held {
		return runInfo{}, errNotRunning
	}
	info, err := readRunInfo(dir)
	if err != nil {
		return info, errNotReady
	}
	var pong struct{ Version string }
	if err := info.call(ctx, "GET", "/control/ping", http.StatusOK, &pong); err != nil {
		return info, errNotReady
	}
	info.Version = pong.Version
	return info, nil
}

func startService(dir string) (chan error, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	// Truncated at every start, so it stays small. It also catches Go crash reports.
	if err := os.MkdirAll(filepath.Dir(stderrPath(dir)), 0o700); err != nil {
		return nil, err
	}
	stderr, err := os.OpenFile(stderrPath(dir), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer stderr.Close()
	cmd, err := desktop.StartDetached(exe, dir, stderr, "--serve")
	if err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return exited, nil
}

// startError repeats what the service said before it gave up, unless that is a crash report.
func startError(dir string, useStderr bool) error {
	reason := ""
	if b, err := os.ReadFile(stderrPath(dir)); err == nil && useStderr {
		reason = strings.TrimSpace(string(b))
	}
	if reason == "" || len(reason) > 1000 || strings.Contains(reason, "goroutine ") {
		reason = "The background service stopped unexpectedly."
	}
	return fmt.Errorf("%s\n\nDetails are in %s", reason, filepath.Dir(logPath(dir)))
}
