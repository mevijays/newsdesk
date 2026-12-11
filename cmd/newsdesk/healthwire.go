package main

import (
	"log/slog"
	"net/http"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/health"
)

// newHealth builds site health and statistics (package K). Its own HTTP client
// reaches api.wordpress.org, only when the user allows it in Settings.
func newHealth(b *backend, log *slog.Logger) core.Health {
	return health.New(health.Deps{
		Store: b.store, Secrets: b.secrets, WordPress: b.wordpress,
		HTTP: &http.Client{Timeout: 20 * time.Second},
		Log:  log, Now: time.Now,
	})
}
