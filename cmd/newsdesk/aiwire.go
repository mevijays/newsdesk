package main

import (
	"log/slog"

	"newsdesk/internal/ai"
	"newsdesk/internal/core"
)

// newAI connects the publisher's own AI endpoint, read from Settings and Secrets on every call.
func newAI(b *backend, log *slog.Logger) core.AI {
	return ai.New(ai.Deps{Store: b.store, Secrets: b.secrets, Log: log.With("part", "ai")})
}
