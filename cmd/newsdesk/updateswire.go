package main

import (
	"errors"
	"log/slog"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/updates"
)

// newUpdates builds the notice of a newer release (milestone 5). It is nil, and
// nothing is ever asked of GitHub, when the build names no repository
// (core.UpdateRepo) and in development builds.
func newUpdates(b *backend, state updates.State, dir string, log *slog.Logger) core.Updates {
	log = log.With("part", "updates")
	s, err := updates.New(updates.Deps{
		Repo: core.UpdateRepo, Current: core.Version, Settings: b.store, State: state,
		BaseURL: updateAPIBase(dir), Log: log, Now: time.Now,
	})
	if errors.Is(err, updates.ErrOff) {
		return nil
	}
	if err != nil {
		log.Warn("update check off", "err", err)
		return nil
	}
	return s
}
