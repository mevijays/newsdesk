package store

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func queued(postID, action string) core.OutboxItem {
	return core.OutboxItem{ProfileID: "a", PostID: postID, Action: action, NextAttemptAt: t0, CreatedAt: t0}
}

func claim(t *testing.T, d *DB, at time.Time, want string) core.OutboxItem {
	t.Helper()
	i, err := d.ClaimOutbox(ctx, at)
	if want == "" {
		wantErr(t, err, core.ErrNotFound)
		return i
	}
	ok(t, err)
	if i.Action != want || i.State != "running" {
		t.Fatalf("claimed %s (%s), want %s", i.Action, i.State, want)
	}
	return i
}

func finish(t *testing.T, d *DB, i core.OutboxItem, state string) {
	t.Helper()
	i.State = state
	ok(t, d.UpdateOutbox(ctx, i))
}

func TestOutboxOrder(t *testing.T) {
	d := testDB(t)
	claim(t, d, t0, "")
	later := queued("p3", "future")
	later.NextAttemptAt = t0.Add(time.Hour)
	ids := must(d.EnqueueOutbox(ctx, queued("p1", "p1-first"), queued("p1", "p1-second"), queued("p2", "p2-first"),
		queued("", "free-1"), queued("", "free-2"), later))(t)
	if len(ids) != 6 || ids[0] >= ids[5] {
		t.Fatalf("ids = %v", ids)
	}
	claim(t, d, t0.Add(-time.Millisecond), "")

	p1 := claim(t, d, t0, "p1-first")
	p2 := claim(t, d, t0, "p2-first") // p1-second waits for the running item
	free := claim(t, d, t0, "free-1")
	claim(t, d, t0, "free-2") // although free-1 is still running
	claim(t, d, t0, "")

	// A retry keeps its place, even while it is not due.
	p1.Attempts, p1.LastError, p1.NextAttemptAt, p1.Payload = 1, "timeout", t0.Add(time.Minute), json.RawMessage(`{"slug":"x"}`)
	finish(t, d, p1, "queued")
	claim(t, d, t0, "")
	p1 = claim(t, d, t0.Add(time.Minute), "p1-first")
	if p1.Attempts != 1 || p1.LastError != "timeout" || string(p1.Payload) != `{"slug":"x"}` || !p1.CreatedAt.Equal(t0) {
		t.Errorf("progress was lost: %+v", p1)
	}

	finish(t, d, p1, "blocked")
	finish(t, d, free, "blocked")
	finish(t, d, p2, "done")
	claim(t, d, t0.Add(time.Minute), "")
	finish(t, d, p1, "done")
	claim(t, d, t0.Add(time.Minute), "p1-second")
	claim(t, d, t0.Add(time.Hour), "future")

	list := []string{}
	for _, i := range must(d.ListOutbox(ctx, "a"))(t) {
		list = append(list, i.Action+" "+i.State)
	}
	equal(t, list, []string{"p1-second running", "free-1 blocked", "free-2 running", "future running"})
	equal(t, must(d.ListOutbox(ctx, "b"))(t), []core.OutboxItem{})
}

func TestEnqueueIsAllOrNothing(t *testing.T) {
	d := testDB(t)
	equal(t, must(d.EnqueueOutbox(ctx))(t), []int64{})
	bad := queued("p", "x")
	bad.ProfileID = "nope"
	_, err := d.EnqueueOutbox(ctx, queued("p", "x"), bad)
	wantErr(t, err, core.ErrNotFound)
	bad = queued("p", "x")
	bad.State = "Done"
	badJSON := queued("p", "x")
	badJSON.Payload = json.RawMessage(`{`)
	for _, i := range []core.OutboxItem{bad, badJSON} {
		if _, err := d.EnqueueOutbox(ctx, queued("p", "x"), i); err == nil {
			t.Errorf("accepted %+v", i)
		}
	}
	if n := count(t, d, `SELECT count(*) FROM outbox`); n != 0 {
		t.Errorf("%d items stored by failed calls", n)
	}
	// Defaults make an item that is due at once.
	must(d.EnqueueOutbox(ctx, core.OutboxItem{ProfileID: "a", Action: "now"}))(t)
	i := claim(t, d, time.Now(), "now")
	equal(t, string(i.Payload), "{}")
	i.State = ""
	if d.UpdateOutbox(ctx, i) == nil {
		t.Error("an empty state was accepted")
	}
	wantErr(t, d.UpdateOutbox(ctx, core.OutboxItem{ID: 999, State: "done"}), core.ErrNotFound)
}

func TestConcurrentClaimsAreExclusiveAndOrdered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	dbs := []*DB{openAt(t, path), openAt(t, path)}
	ok(t, dbs[0].SaveProfile(ctx, testProfile("a")))
	const posts, steps = 6, 8
	var items []core.OutboxItem
	for s := range steps {
		for p := range posts {
			items = append(items, queued(fmt.Sprint("p", p), fmt.Sprint(s)))
		}
	}
	must(dbs[0].EnqueueOutbox(ctx, items...))(t)

	var mu sync.Mutex
	running, next, done := map[string]bool{}, map[string]int{}, 0
	var wg sync.WaitGroup
	for w := range 10 {
		d := dbs[w%2]
		wg.Go(func() {
			for {
				i, err := d.ClaimOutbox(ctx, t0)
				mu.Lock()
				if err != nil { // the rest may be held back by items now running
					stop := done == len(items) || t.Failed()
					mu.Unlock()
					if stop {
						return
					}
					time.Sleep(time.Millisecond)
					continue
				}
				if running[i.PostID] || i.Action != fmt.Sprint(next[i.PostID]) {
					t.Errorf("post %s: claimed step %s, expected %d, other step running: %v", i.PostID, i.Action, next[i.PostID], running[i.PostID])
				}
				running[i.PostID] = true
				mu.Unlock()

				time.Sleep(time.Millisecond)
				mu.Lock() // before the update: after it, another worker may claim the next step
				running[i.PostID] = false
				next[i.PostID]++
				done++
				mu.Unlock()
				i.State = "done"
				if err := d.UpdateOutbox(ctx, i); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	if done != len(items) {
		t.Errorf("%d of %d items ran", done, len(items))
	}
}

// claimAndDie runs in a child process that is killed while an item is running.
func claimAndDie(path string) {
	d, err := Open(ctx, path)
	if err == nil {
		_, err = d.ClaimOutbox(ctx, t0)
	}
	if err != nil {
		fmt.Println(err)
		os.Exit(3)
	}
	fmt.Println("claimed")
	self, _ := os.FindProcess(os.Getpid())
	self.Kill()
	select {}
}

func TestOutboxSurvivesAKilledProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	d := openAt(t, path)
	ok(t, d.SaveProfile(ctx, testProfile("a")))
	must(d.EnqueueOutbox(ctx, queued("p", "first"), queued("p", "second")))(t)
	ok(t, d.Close())

	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "NEWSDESK_TEST_CLAIM_AND_DIE="+path)
	out, err := cmd.Output()
	if err == nil || string(out) != "claimed\n" {
		t.Fatalf("child: %v, output %q", err, out)
	}

	d = openAt(t, path)
	claim(t, d, t0, "") // the claim was stored, and "second" is not let past it
	equal(t, must(d.ResetRunningOutbox(ctx))(t), int64(1))
	equal(t, must(d.ResetRunningOutbox(ctx))(t), int64(0))
	finish(t, d, claim(t, d, t0, "first"), "done")
	claim(t, d, t0, "second")
}
