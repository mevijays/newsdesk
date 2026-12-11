package main

import (
	"context"
	"log/slog"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/syncer"
)

func newSyncer(b *backend, log *slog.Logger) (core.Syncer, func(context.Context)) {
	e := syncer.New(syncer.Deps{Store: b.store, Secrets: b.secrets, WordPress: b.wordpress, Files: b.media, Log: log, Now: time.Now})
	return e, e.Run
}
