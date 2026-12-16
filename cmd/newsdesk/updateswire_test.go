package main

import (
	"context"
	"log/slog"
	"testing"

	"newsdesk/internal/core"
)

type noUpdateState struct{}

func (noUpdateState) GetUpdateState(context.Context) (core.UpdateState, error) {
	return core.UpdateState{}, nil
}
func (noUpdateState) SaveUpdateState(context.Context, core.UpdateState) error { return nil }

// The update check exists only in release builds that name a repository. Nothing
// here makes a request.
func TestUpdatesWiring(t *testing.T) {
	repo, version := core.UpdateRepo, core.Version
	t.Cleanup(func() { core.UpdateRepo, core.Version = repo, version })
	b := &backend{}
	log := slog.New(slog.DiscardHandler)
	for _, c := range []struct {
		repo, version string
		on            bool
	}{
		{"", "1.0.0", false},
		{"mevijays/newsdesk", "dev", false},
		{"mevijays/newsdesk", "0.1.0-dev", false},
		{"not a repo", "1.0.0", false},
		{"mevijays/newsdesk", "1.0.0-dev", false},
		{"mevijays/newsdesk", "1.0.0", true},
		{"mevijays/newsdesk", "1.0.0-beta", true},
	} {
		core.UpdateRepo, core.Version = c.repo, c.version
		u := newUpdates(b, noUpdateState{}, t.TempDir(), log)
		if (u != nil) != c.on {
			t.Errorf("%+v: %v", c, u)
		}
	}
}
