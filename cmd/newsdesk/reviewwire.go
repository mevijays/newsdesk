package main

import (
	"log/slog"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/review"
)

// newReviews builds approval on top of the sync engine, which must exist already.
func newReviews(b *backend, log *slog.Logger) core.Reviews {
	return review.New(review.Deps{Store: b.store, Secrets: b.secrets, WordPress: b.wordpress, Sync: b.sync, Log: log, Now: time.Now})
}
