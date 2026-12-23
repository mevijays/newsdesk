package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"newsdesk/internal/api"
	"newsdesk/internal/core"
	"newsdesk/internal/desktop"
	"newsdesk/web"
)

const (
	preferredPort = 47615 // fixed, so that the browser keeps per-address data such as zoom
	maxLogSize    = 1 << 20
	// How long sending may take to stop. Sent work is never repeated
	// automatically, so cutting it short is safe, just slower next time.
	workStopTimeout = 15 * time.Second
)

// serve runs the background service until it is asked to quit. It returns nil at
// once when another service already runs.
func serve(dir string) (err error) {
	// The launcher tests this lock by taking it for an instant, hence the short wait.
	lockCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	lock, err := desktop.WaitLock(lockCtx, serviceLockPath(dir))
	if errors.Is(err, desktop.ErrLocked) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("NewsDesk cannot use its data folder.\n\n%w", err)
	}
	defer lock.Release()    // last, when everything below is closed
	os.Remove(runPath(dir)) // left by a crash

	logFile, err := desktop.OpenLog(logPath(dir), maxLogSize)
	if err != nil {
		return fmt.Errorf("NewsDesk cannot write its log.\n\n%w", err)
	}
	defer logFile.Close()
	log := slog.New(slog.NewTextHandler(logFile, nil))
	defer func() {
		if err != nil {
			log.Error("service stopped", "err", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	b, err := openBackend(ctx, dir, log)
	if err != nil {
		return fmt.Errorf("NewsDesk could not open its database.\n\n%w", err)
	}
	defer func() {
		if err := b.store.Close(); err != nil {
			log.Error("close database", "err", err)
		}
	}()
	// Background work stops before the database closes.
	work, stopWork := context.WithCancel(context.Background())
	var running sync.WaitGroup
	defer waitFor(&running, workStopTimeout, log)
	defer stopWork()
	running.Go(func() { b.run(work) })
	if b.reviews != nil {
		running.Go(func() { b.reviews.Run(work) })
	}
	if b.updates != nil {
		running.Go(func() { b.updates.Run(work) })
	}
	running.Go(func() {
		if err := b.media.RemoveOrphans(work, b.store); err != nil && work.Err() == nil {
			log.Warn("orphan picture files not removed", "err", err)
		}
	})

	ln, err := listen(preferredPort)
	if err != nil {
		return fmt.Errorf("NewsDesk could not open a local network port.\n\n%w", err)
	}
	defer ln.Close()
	info := runInfo{PID: os.Getpid(), Port: ln.Addr().(*net.TCPAddr).Port, Secret: rand.Text(), Version: core.Version}

	refreshLoginItem(ctx, b.store, log)
	srv := &http.Server{
		Handler: api.New(api.Deps{
			Store: b.store, Secrets: b.secrets, WordPress: b.wordpress, Sync: b.sync, Media: b.media,
			AI: b.ai, Reviews: b.reviews, Health: b.health, Companion: b.companion, Links: b.links, Updates: b.updates, SecretLost: b.secretLost, UI: web.Files(),
			Version: core.Version, Port: info.Port, ControlSecret: info.Secret,
			Computer: computerName(),
			Quit:     stop, SetStartAtLogin: setStartAtLogin, Log: log,
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	if err := desktop.WriteFileAtomic(runPath(dir), data, 0o600); err != nil {
		return fmt.Errorf("NewsDesk cannot write to its data folder.\n\n%w", err)
	}
	defer os.Remove(runPath(dir))
	log.Info("service started", "version", core.Version, "port", info.Port, "pid", info.PID)

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	log.Info("service stopping")
	os.Remove(runPath(dir)) // first, so that no launcher picks this service now
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		srv.Close()
	}
	return nil
}

// listen prefers a fixed port and takes any free one when that is in use.
func listen(port int) (net.Listener, error) {
	ln, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		ln, err = net.Listen("tcp4", "127.0.0.1:0")
	}
	return ln, err
}

func setStartAtLogin(enabled bool) error {
	// The login item would start with the default folder. This also keeps tests
	// away from the user's real login items.
	if os.Getenv(desktop.HomeEnv) != "" {
		if enabled {
			return errors.New("it is not available while " + desktop.HomeEnv + " is set")
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return desktop.SetStartAtLogin(enabled, exe, "--serve")
}

// refreshLoginItem points an enabled login item at this program, which may have moved or been updated.
func refreshLoginItem(ctx context.Context, store core.Store, log *slog.Logger) {
	settings, err := store.GetSettings(ctx)
	if err == nil && settings.StartAtLogin {
		err = setStartAtLogin(true)
	}
	if err != nil {
		log.Warn("login item not updated", "err", err)
	}
}

func waitFor(wg *sync.WaitGroup, limit time.Duration, log *slog.Logger) {
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
		log.Error("background work did not stop in time; closing the database anyway")
	}
}

// computerName tells the user's computers apart on the site's NewsDesk page.
func computerName() string {
	name, err := os.Hostname()
	name = strings.TrimSuffix(name, ".local")
	if err != nil || name == "" {
		return "Computer"
	}
	return name
}
