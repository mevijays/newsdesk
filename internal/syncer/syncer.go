// Package syncer is the only part of NewsDesk that changes stories on WordPress
// sites. It sends the outbox, pulls the sites' changes, settles conflicts and
// watches scheduled stories. See docs/IMPLEMENTATION_PLAN.md, "Sync rules".
package syncer

import (
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"newsdesk/internal/core"
)

var _ core.Syncer = (*Engine)(nil)

// Deps are the engine's collaborators. Log and Now are optional.
type Deps struct {
	Store     core.Store
	Secrets   core.Secrets
	WordPress core.WordPress
	Files     core.MediaFiles
	Log       *slog.Logger
	Now       func() time.Time // this computer's clock
}

// Engine implements core.Syncer. Call Run to make it work; the methods of
// core.Syncer may be used before and while it runs.
type Engine struct {
	store   core.Store
	secrets core.Secrets
	wp      core.WordPress
	files   core.MediaFiles
	log     *slog.Logger
	clock   func() time.Time
	boot    string // makes SyncStatus.Change differ after a restart

	wake    chan struct{}
	working sync.WaitGroup

	mu    sync.Mutex // guards sites and the fields of site marked as such
	sites map[string]*site

	pullsOff bool // tests: only sends run, so that the order of requests is fixed
}

const (
	pullEvery      = 5 * time.Minute
	tickEvery      = 30 * time.Second
	housekeepEvery = time.Hour
	keepDoneFor    = 7 * 24 * time.Hour
	// History kept per story: the newest entries, enough for an afternoon of
	// writing at one autosave entry per five minutes, plus the last entry of each
	// day for a month (longer when autosaves are kept longer).
	keepVersions    = 50
	keepVersionDays = 30
)

// New returns an engine. It does nothing until Run.
func New(d Deps) *Engine {
	e := &Engine{store: d.Store, secrets: d.Secrets, wp: d.WordPress, files: d.Files, log: d.Log, clock: d.Now,
		boot: randText()[:8], wake: make(chan struct{}, 1), sites: map[string]*site{}}
	if e.log == nil {
		e.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if e.clock == nil {
		e.clock = time.Now
	}
	return e
}

// now is this computer's time, without the monotonic reading, which stops while
// the computer sleeps.
func (e *Engine) now() time.Time { return e.clock().UTC().Round(0) }

// kick makes Run look at all sites at once.
func (e *Engine) kick() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Run works until ctx ends, then waits for running requests to stop. Each request
// is aborted by ctx; nothing is written after that, and what was running is
// picked up again at the next start.
func (e *Engine) Run(ctx context.Context) {
	if n, err := e.store.ResetRunningOutbox(ctx); err != nil {
		e.log.Error("reset outbox", "err", err)
	} else if n > 0 {
		e.log.Info("resuming interrupted work", "items", n)
	}
	var housekept time.Time
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		if e.now().Sub(housekept) >= housekeepEvery {
			housekept = e.now()
			e.housekeep(ctx)
		}
		next := e.tick(ctx)
		timer.Reset(min(max(next.Sub(e.now()), 50*time.Millisecond), tickEvery))
		select {
		case <-ctx.Done():
			e.working.Wait()
			return
		case <-e.wake:
		case <-timer.C:
		}
	}
}

func (e *Engine) housekeep(ctx context.Context) {
	if _, err := e.store.PruneOutbox(ctx, e.now().Add(-keepDoneFor)); err != nil {
		e.log.Warn("prune outbox", "err", err)
	}
	days := keepVersionDays
	settings, err := e.store.GetSettings(ctx)
	if err == nil && settings.AutosaveHistoryDays > 0 {
		days = max(days, settings.AutosaveHistoryDays)
		_, err = e.store.PruneAutosaves(ctx, e.now().AddDate(0, 0, -settings.AutosaveHistoryDays))
	}
	if err != nil {
		e.log.Warn("prune history", "err", err)
	}
	if _, err := e.store.PrunePostVersions(ctx, e.now(), keepVersions, days); err != nil {
		e.log.Warn("prune history", "err", err)
	}
}

// tick starts the work that is due on each site and returns when to look again.
func (e *Engine) tick(ctx context.Context) time.Time {
	now := e.now()
	next := now.Add(tickEvery)
	profiles, err := e.store.ListProfiles(ctx)
	if err != nil {
		if ctx.Err() == nil {
			e.log.Error("list profiles", "err", err)
		}
		return next
	}
	settings, _ := e.store.GetSettings(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	present := map[string]bool{}
	for _, p := range profiles {
		present[p.ID] = true
		s := e.siteLocked(p.ID)
		if p.Status != core.ProfileConnected {
			continue
		}
		reachable := s.online || !now.Before(s.retryAt)
		if !s.online && e.pullsOff && reachable {
			s.online = true // tests without pulls: the next send is the probe
		}
		if !s.online {
			next = minTime(next, s.retryAt)
		}
		active := p.ID == settings.ActiveProfileID
		if !s.pulling && reachable && !e.pullsOff {
			pull := s.wantPull || s.pulledAt.IsZero() || !s.online || (active && now.Sub(s.pulledAt) >= pullEvery)
			if pull || now.Sub(s.choresAt) >= tickEvery {
				s.pulling, s.wantPull = true, false
				e.goWork(func() { e.pullSite(ctx, s, pull) })
			}
		}
		if !s.sending && s.online && !now.Before(s.nextDue) {
			s.sending = true
			e.goWork(func() { e.sendSite(ctx, s) })
		} else if s.online && !s.sending {
			next = minTime(next, s.nextDue)
		}
	}
	for id, s := range e.sites {
		if !present[id] && !s.sending && !s.pulling {
			delete(e.sites, id)
		}
	}
	return next
}

func (e *Engine) goWork(f func()) {
	e.working.Add(1)
	go func() {
		defer e.working.Done()
		f()
	}()
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// site is the engine's memory of one profile. Fields after mu are guarded by
// Engine.mu; site.mu orders changes to the profile's posts and outbox.
type site struct {
	id    string
	mu    sync.Mutex // held while posts or outbox items change state; never during a request
	terms termCache

	sending, pulling, busy bool
	online                 bool
	failures               int
	retryAt                time.Time // next attempt while offline
	issue                  *core.Issue
	wantPull               bool
	pulledAt, choresAt     time.Time
	nextDue                time.Time // earliest waiting outbox item
	change                 uint64
	counts                 *counts
	seq                    uint64            // counts finished sends, see pull.go
	sent                   map[string]uint64 // post ID -> seq of its last send
	recheck                map[string]bool   // posts to read again at the next pull
	sweep                  int
	scheduled              map[string]time.Time // post ID -> next publication check
	authors                map[int64]string
	clock                  time.Duration // site clock minus this computer's
	clockKnown             bool
}

func (e *Engine) site(id string) *site {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.siteLocked(id)
}

func (e *Engine) siteLocked(id string) *site {
	s := e.sites[id]
	if s == nil {
		s = &site{id: id, online: true, sent: map[string]uint64{}, recheck: map[string]bool{},
			scheduled: map[string]time.Time{}, authors: map[int64]string{}}
		e.sites[id] = s
	}
	return s
}

// bump records that local data of the profile changed, for SyncStatus.Change.
func (e *Engine) bump(profileID string) {
	e.mu.Lock()
	e.siteLocked(profileID).change++
	e.mu.Unlock()
}

// Changed implements core.Syncer.
func (e *Engine) Changed(profileID string) { e.bump(profileID) }

// SyncNow implements core.Syncer.
func (e *Engine) SyncNow(profileID string) {
	e.mu.Lock()
	s := e.siteLocked(profileID)
	s.wantPull, s.nextDue, s.retryAt = true, time.Time{}, time.Time{}
	e.mu.Unlock()
	e.kick()
}

// wakeSends makes the sender look at the outbox now.
func (e *Engine) wakeSends(s *site) {
	e.mu.Lock()
	s.nextDue = time.Time{}
	e.mu.Unlock()
	e.kick()
}

type counts struct {
	change            uint64
	queued, attention int
}

// Status implements core.Syncer. It reads the database only when something changed.
func (e *Engine) Status(ctx context.Context, profileID string) (core.SyncStatus, error) {
	p, err := e.store.GetProfile(ctx, profileID)
	if err != nil {
		return core.SyncStatus{}, err
	}
	s := e.site(profileID)
	e.mu.Lock()
	change, c := s.change, s.counts
	e.mu.Unlock()
	if c == nil || c.change != change {
		c = &counts{change: change}
		items, err := e.store.ListOutbox(ctx, profileID)
		if err != nil {
			return core.SyncStatus{}, err
		}
		for _, i := range items {
			if i.State == "queued" || i.State == "running" {
				c.queued++
			}
		}
		states, err := e.store.CountSyncStates(ctx, profileID)
		if err != nil {
			return core.SyncStatus{}, err
		}
		c.attention = states[core.SyncConflict] + states[core.SyncError]
		e.mu.Lock()
		s.counts = c
		e.mu.Unlock()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return core.SyncStatus{Online: s.online, Syncing: s.busy, LastSyncAt: p.LastSyncAt,
		Queued: c.queued, Attention: c.attention, Issue: s.issue, Change: e.boot + "-" + strconv.FormatUint(change, 10)}, nil
}

func randText() string { return strings.ToLower(rand.Text()) }
