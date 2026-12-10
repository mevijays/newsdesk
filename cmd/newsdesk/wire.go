package main

import (
	"context"
	"errors"
	"path/filepath"

	"newsdesk/internal/core"
	"newsdesk/internal/secrets"
	"newsdesk/internal/store"
	"newsdesk/internal/wp"
)

type backend struct {
	store      core.Store
	secrets    core.Secrets
	wordpress  core.WordPress
	secretLost func(error) bool
}

// openBackend connects the real implementations. The keychain is first used when
// a secret is read or written, not here.
func openBackend(ctx context.Context, dir string) (*backend, error) {
	db, err := store.Open(ctx, filepath.Join(dir, "newsdesk.db"))
	if err != nil {
		return nil, err
	}
	return &backend{
		store:     db,
		secrets:   secrets.New(db.SQL(), secrets.OSKeyStore()),
		wordpress: wp.New(wp.Options{UserAgent: "NewsDesk/" + core.Version}),
		secretLost: func(err error) bool {
			return errors.Is(err, secrets.ErrKeyMissing) || errors.Is(err, secrets.ErrUndecryptable)
		},
	}, nil
}
