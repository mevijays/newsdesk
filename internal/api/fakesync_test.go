package api

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"

	"newsdesk/internal/core"
)

// fakeSync does locally what the sync engine would do, with the real store.
type fakeSync struct {
	store     core.Store
	mu        sync.Mutex
	changed   map[string]int
	syncNow   []string
	err       error // returned by story actions and site searches when set
	submits   []core.SubmitRequest
	sitePosts []core.SitePost
}

func (f *fakeSync) fail() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

func (f *fakeSync) Submit(ctx context.Context, id string, r core.SubmitRequest) (core.Post, error) {
	if err := f.fail(); err != nil {
		return core.Post{}, err
	}
	f.mu.Lock()
	f.submits = append(f.submits, r)
	f.mu.Unlock()
	return f.store.QueuePost(ctx, id, r.Revision, func(p *core.Post) (core.OutboxItem, error) {
		p.Status, p.ScheduledAt, p.SyncState = r.Status, r.ScheduledAt, core.SyncQueued
		payload, _ := json.Marshal(map[string]string{"content": p.Content, "featured": p.FeaturedMediaID})
		return core.OutboxItem{Action: "save_post", Payload: payload}, nil
	})
}

func (f *fakeSync) Cancel(ctx context.Context, id string) (core.Post, error) {
	if err := f.fail(); err != nil {
		return core.Post{}, err
	}
	return f.store.UnqueuePost(ctx, id, func(p *core.Post) error {
		p.SyncState = core.SyncDirty
		if p.WPID == 0 {
			p.SyncState, p.Status = core.SyncLocal, core.StatusDraft
		}
		return nil
	})
}

func (f *fakeSync) Retry(ctx context.Context, id string) (core.Post, error) {
	if err := f.fail(); err != nil {
		return core.Post{}, err
	}
	p, err := f.store.GetPost(ctx, id)
	if err == nil && p.SyncState != core.SyncQueued && p.SyncState != core.SyncError {
		return core.Post{}, core.ErrNotFound
	}
	return p, err
}

func (f *fakeSync) Resolve(ctx context.Context, id, choice string) (core.Post, string, error) {
	if err := f.fail(); err != nil {
		return core.Post{}, "", err
	}
	p, err := f.store.SetPostSync(ctx, id, func(p *core.Post) error {
		if p.SyncState != core.SyncConflict {
			return core.ErrStale
		}
		p.SyncState, p.Theirs = core.SyncSynced, nil
		return nil
	})
	if choice == core.ResolveCopy {
		return p, "copy1", err
	}
	return p, "", err
}

func (f *fakeSync) Trash(ctx context.Context, id string) (core.Post, error) {
	if err := f.fail(); err != nil {
		return core.Post{}, err
	}
	p, err := f.store.GetPost(ctx, id)
	if err != nil {
		return p, err
	}
	if p.WPID == 0 {
		return f.store.SetPostSync(ctx, id, func(p *core.Post) error { p.Status = core.StatusTrash; return nil })
	}
	return f.store.QueuePost(ctx, id, p.Revision, func(p *core.Post) (core.OutboxItem, error) {
		p.Status, p.SyncState = core.StatusTrash, core.SyncQueued
		return core.OutboxItem{Action: "trash_post"}, nil
	})
}

func (f *fakeSync) SyncNow(profileID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.syncNow = append(f.syncNow, profileID)
}

func (f *fakeSync) Changed(profileID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changed[profileID]++
}

func (f *fakeSync) changes(profileID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changed[profileID]
}

func (f *fakeSync) Status(_ context.Context, profileID string) (core.SyncStatus, error) {
	return core.SyncStatus{Online: true, Change: strconv.Itoa(f.changes(profileID))}, nil
}

func (f *fakeSync) SearchPosts(context.Context, string, string, int) ([]core.SitePost, int, error) {
	if err := f.fail(); err != nil {
		return nil, 0, err
	}
	return f.sitePosts, len(f.sitePosts), nil
}

func (f *fakeSync) ImportPost(ctx context.Context, profileID string, wpID int64) (core.Post, error) {
	if err := f.fail(); err != nil {
		return core.Post{}, err
	}
	return f.store.SavePost(ctx, core.Post{ID: "imported" + strconv.FormatInt(wpID, 10), ProfileID: profileID, WPID: wpID,
		Title: "From the site", Status: core.StatusPublish, RemoteStatus: core.StatusPublish, SyncState: core.SyncSynced})
}

func (f *fakeSync) SearchMedia(context.Context, string, string, int) ([]core.SiteMedia, int, error) {
	return nil, 0, f.fail()
}

func (f *fakeSync) ImportMedia(ctx context.Context, profileID string, wpID int64) (core.Media, error) {
	if err := f.fail(); err != nil {
		return core.Media{}, err
	}
	m := core.Media{ID: "site" + strconv.FormatInt(wpID, 10), ProfileID: profileID, WPID: wpID, FileName: "a.jpg", MIME: "image/jpeg",
		RemoteURL: "https://elsewhere.example/a.jpg", UploadState: "uploaded"}
	return m, f.store.SaveMedia(ctx, m)
}
