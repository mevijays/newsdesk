package main

import (
	"log/slog"

	"newsdesk/internal/core"
)

// Owned by package I. Returns nil until built.
func newCompanion(b *backend, log *slog.Logger) core.Companion {
	return nil
}
