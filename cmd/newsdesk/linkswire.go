package main

import (
	"log/slog"

	"newsdesk/internal/core"
)

// Owned by package M. Returns nil until built.
func newLinks(b *backend, log *slog.Logger) core.Links {
	return nil
}
