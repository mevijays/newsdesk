package main

// STAND-IN until internal/syncer exists. Replace this file with:
//
//	func newSyncer(b *backend, log *slog.Logger) (core.Syncer, func(context.Context)) {
//		e := syncer.New(syncer.Deps{Store: b.store, Secrets: b.secrets, WordPress: b.wordpress, Files: b.media, Log: log, Now: time.Now})
//		return e, e.Run
//	}

import (
	"context"
	"log/slog"
	"strconv"
	"sync/atomic"

	"newsdesk/internal/core"
)

func newSyncer(*backend, *slog.Logger) (core.Syncer, func(context.Context)) {
	return &standIn{}, func(ctx context.Context) { <-ctx.Done() }
}

var errNoSync = &core.IssueError{Issue: core.Issue{Code: core.IssueUnreachable, Severity: "error",
	Title: "Sending is not part of this build", Detail: "This copy of NewsDesk cannot reach sites yet. Stories are kept on this computer."}}

// standIn keeps everything on this computer.
type standIn struct{ change atomic.Int64 }

func (s *standIn) Submit(context.Context, string, core.SubmitRequest) (core.Post, error) {
	return core.Post{}, errNoSync
}
func (s *standIn) Cancel(context.Context, string) (core.Post, error) {
	return core.Post{}, core.ErrNotFound
}
func (s *standIn) Retry(context.Context, string) (core.Post, error) {
	return core.Post{}, core.ErrNotFound
}
func (s *standIn) Resolve(context.Context, string, string) (core.Post, string, error) {
	return core.Post{}, "", core.ErrNotFound
}
func (s *standIn) Trash(context.Context, string) (core.Post, error) { return core.Post{}, errNoSync }
func (s *standIn) SyncNow(string)                                   {}
func (s *standIn) Changed(string)                                   { s.change.Add(1) }
func (s *standIn) Status(context.Context, string) (core.SyncStatus, error) {
	return core.SyncStatus{Change: strconv.FormatInt(s.change.Load(), 10)}, nil
}
func (s *standIn) SearchPosts(context.Context, string, string, int) ([]core.SitePost, int, error) {
	return nil, 0, core.ErrOffline
}
func (s *standIn) ImportPost(context.Context, string, int64) (core.Post, error) {
	return core.Post{}, core.ErrOffline
}
func (s *standIn) SearchMedia(context.Context, string, string, int) ([]core.SiteMedia, int, error) {
	return nil, 0, core.ErrOffline
}
func (s *standIn) ImportMedia(context.Context, string, int64) (core.Media, error) {
	return core.Media{}, core.ErrOffline
}
