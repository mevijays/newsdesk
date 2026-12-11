package main

import (
	"log/slog"

	"newsdesk/internal/core"
)

// Owned by package K. Returns nil until built.
func newHealth(b *backend, log *slog.Logger) core.Health {
	return nil
}
