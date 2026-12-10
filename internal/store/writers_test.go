package store

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestUserAndEngineNeverOverwriteEachOther(t *testing.T) {
	d := testDB(t)
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a", Title: "one", SyncState: core.SyncSynced, Tags: []string{"x"}}))(t)

	// Each tries to change a field of the other as well; that part is ignored.
	p := must(d.EditPost(ctx, "p", 1, func(p *core.Post) error {
		p.Title, p.Status, p.WPID = "two", "publish", 99
		p.Tags[0] = "y"
		return nil
	}))(t)
	if p.Title != "two" || p.Tags[0] != "y" || p.Revision != 2 || p.Status != "draft" || p.WPID != 0 || p.SyncState != core.SyncDirty {
		t.Errorf("after edit: %+v", p)
	}
	p = must(d.SetPostSync(ctx, "p", func(p *core.Post) error {
		p.Title, p.WPID, p.Status, p.SyncState = "engine", 5, "publish", core.SyncSynced
		p.Base = &core.RemotePost{ID: 5, Title: "two"}
		return nil
	}))(t)
	if p.Title != "two" || p.WPID != 5 || p.Revision != 2 || p.Status != "publish" || p.Base.Title != "two" {
		t.Errorf("after sync: %+v", p)
	}

	// An edit that changes nothing is not an edit.
	same := must(d.EditPost(ctx, "p", 2, func(p *core.Post) error { p.Title = "two"; return nil }))(t)
	equal(t, same, p)

	_, err := d.EditPost(ctx, "p", 1, func(*core.Post) error { t.Error("change ran on a stale revision"); return nil })
	wantErr(t, err, core.ErrStale)
	stop := errors.New("stop")
	_, err = d.SetPostSync(ctx, "p", func(p *core.Post) error { p.WPID = 77; return stop })
	wantErr(t, err, stop)
	equal(t, must(d.GetPost(ctx, "p"))(t), p)
	_, err = d.EditPost(ctx, "nope", 1, func(*core.Post) error { return nil })
	wantErr(t, err, core.ErrNotFound)

	for _, state := range []string{core.SyncLocal, core.SyncQueued, core.SyncConflict, core.SyncError} {
		must(d.SetPostSync(ctx, "p", func(p *core.Post) error { p.SyncState = state; return nil }))(t)
		rev := must(d.GetPost(ctx, "p"))(t).Revision
		got := must(d.EditPost(ctx, "p", rev, func(p *core.Post) error { p.Title += "!"; return nil }))(t)
		equal(t, got.SyncState, state)
	}
}

func TestConcurrentEditsAndSyncWritesAllCount(t *testing.T) {
	d := testDB(t)
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	const n = 40
	var wg sync.WaitGroup
	wg.Go(func() {
		for rev := int64(1); rev <= n; rev++ {
			if _, err := d.EditPost(ctx, "p", rev, func(p *core.Post) error { p.Title = fmt.Sprint(rev); return nil }); err != nil {
				t.Errorf("edit %d: %v", rev, err)
			}
		}
	})
	wg.Go(func() {
		for range n {
			if _, err := d.SetPostSync(ctx, "p", func(p *core.Post) error { p.WPID++; return nil }); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Wait()
	if p := must(d.GetPost(ctx, "p"))(t); p.WPID != n || p.Title != fmt.Sprint(n) || p.Revision != n+1 {
		t.Errorf("got %d %q r%d", p.WPID, p.Title, p.Revision)
	}
}

func TestQueueAndUnqueue(t *testing.T) {
	d := testDB(t)
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a"}))(t)
	queue := func(payload string) func(*core.Post) (core.OutboxItem, error) {
		return func(p *core.Post) (core.OutboxItem, error) {
			p.Status, p.SyncState = "publish", core.SyncQueued
			return core.OutboxItem{Action: "save_post", Payload: []byte(payload)}, nil
		}
	}
	list := func() (s []string) {
		for _, i := range must(d.ListOutbox(ctx, "a"))(t) {
			s = append(s, i.State+string(i.Payload))
		}
		return s
	}
	_, err := d.UnqueuePost(ctx, "p", func(*core.Post) error { return nil })
	wantErr(t, err, core.ErrNotFound)
	_, err = d.QueuePost(ctx, "p", 9, queue("1"))
	wantErr(t, err, core.ErrStale)
	_, err = d.QueuePost(ctx, "p", 1, func(*core.Post) (core.OutboxItem, error) { return core.OutboxItem{State: "typo"}, nil })
	if err == nil || must(d.GetPost(ctx, "p"))(t).SyncState != core.SyncLocal {
		t.Error("a failed queue left traces")
	}

	must(d.QueuePost(ctx, "p", 1, queue("1")))(t)
	p := must(d.QueuePost(ctx, "p", 1, queue("2")))(t) // replaces the first
	equal(t, list(), []string{"queued2"})
	if p.SyncState != core.SyncQueued || p.Revision != 1 {
		t.Errorf("queued: %+v", p)
	}
	item := must(d.ClaimOutbox(ctx, time.Now()))(t)
	_, err = d.UnqueuePost(ctx, "p", func(*core.Post) error { return nil })
	wantErr(t, err, core.ErrBusy)
	must(d.QueuePost(ctx, "p", 1, queue("3")))(t) // waits behind the running one
	equal(t, list(), []string{"running2", "queued3"})
	_, err = d.ClaimOutbox(ctx, time.Now())
	wantErr(t, err, core.ErrNotFound)
	item.State = "done"
	ok(t, d.UpdateOutbox(ctx, item))
	p = must(d.UnqueuePost(ctx, "p", func(p *core.Post) error { p.Status = "draft"; return nil }))(t)
	equal(t, p.Status, "draft")
	equal(t, len(list()), 0)
	equal(t, must(d.PruneOutbox(ctx, time.Now().Add(time.Hour)))(t), int64(1))
}

func TestWakeOutbox(t *testing.T) {
	d := testDB(t)
	later := time.Now().Add(time.Hour)
	add := func(profile, post, state string) int64 {
		return must(d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: profile, PostID: post, State: state, NextAttemptAt: later}))(t)[0]
	}
	add("a", "p1", "queued")
	add("a", "p2", "blocked")
	add("b", "p3", "queued")
	due := func() int {
		return count(t, d, `SELECT count(*) FROM outbox WHERE state = 'queued' AND next_attempt_at <= ?`, time.Now().UnixMilli())
	}
	equal(t, must(d.WakeOutbox(ctx, "a", ""))(t), int64(1))
	equal(t, due(), 1)
	equal(t, must(d.WakeOutbox(ctx, "a", "p2"))(t), int64(1))
	equal(t, due(), 2)
}

func TestPatchProfile(t *testing.T) {
	d := testDB(t)
	before := must(d.GetProfile(ctx, "a"))(t)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	p := must(d.PatchProfile(ctx, "a", func(p *core.Profile) error {
		p.ID, p.Label, p.LastSyncAt, p.CreatedAt = "z", "New", &at, at
		return nil
	}))(t)
	equal(t, must(d.GetProfile(ctx, "a"))(t), p)
	if p.ID != "a" || p.Label != "New" || !p.CreatedAt.Equal(before.CreatedAt) {
		t.Errorf("patched: %+v", p)
	}
	_, err := d.PatchProfile(ctx, "nope", func(*core.Profile) error { return nil })
	wantErr(t, err, core.ErrNotFound)
}

func TestCountWords(t *testing.T) {
	for text, want := range map[string]int{"": 0, " - — ": 0, "covid-19 cases": 2, "नगर परिषद ने 40 नए बस स्टॉप": 7, "Team ने match जीता!": 4} {
		if got := countWords(text); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}
