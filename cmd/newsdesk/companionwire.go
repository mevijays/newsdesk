package main

import (
	"log/slog"

	"newsdesk/internal/companion"
	"newsdesk/internal/core"
)

// newCompanion builds the edit lock and the plugin download (package I).
func newCompanion(b *backend, log *slog.Logger) core.Companion {
	return companion.New(companion.Deps{Store: b.store, Secrets: b.secrets, WordPress: b.wordpress, Log: log})
}
