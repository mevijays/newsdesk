package main

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"

	"newsdesk/internal/core"
	"newsdesk/internal/media"
	"newsdesk/internal/secrets"
	"newsdesk/internal/store"
	"newsdesk/internal/wp"
)

type backend struct {
	store      core.Store
	secrets    core.Secrets
	wordpress  core.WordPress
	media      *media.Library
	sync       core.Syncer
	run        func(ctx context.Context) // the sync engine; returns when ctx ends and its work has stopped
	secretLost func(error) bool

	// Milestone 3; each built in its own file of this folder, nil until then.
	ai        core.AI
	reviews   core.Reviews
	health    core.Health
	companion core.Companion
	// Milestone 4.
	links core.Links
	// Milestone 5; nil when the build has no update repository.
	updates core.Updates
}

// openBackend connects the real implementations. The keychain is first used when
// a secret is read or written, not here.
func openBackend(ctx context.Context, dir string, log *slog.Logger) (*backend, error) {
	db, err := store.Open(ctx, filepath.Join(dir, "newsdesk.db"))
	if err != nil {
		return nil, err
	}
	files, err := media.Open(filepath.Join(dir, "media"), siteHTTPClient(dir))
	if err != nil {
		db.Close()
		return nil, err
	}
	b := &backend{
		store:     db,
		secrets:   secrets.New(db.SQL(), masterKeyStore(dir)),
		wordpress: wp.New(wp.Options{UserAgent: "NewsDesk/" + core.Version, HTTPClient: siteHTTPClient(dir)}),
		media:     files,
		secretLost: func(err error) bool {
			return errors.Is(err, secrets.ErrKeyMissing) || errors.Is(err, secrets.ErrUndecryptable)
		},
	}
	b.sync, b.run = newSyncer(b, log)
	b.ai = newAI(b, log)
	b.reviews = newReviews(b, log)
	b.health = newHealth(b, log)
	b.companion = newCompanion(b, log)
	b.links = newLinks(b, log)
	b.updates = newUpdates(b, db, dir, log)
	return b, nil
}
