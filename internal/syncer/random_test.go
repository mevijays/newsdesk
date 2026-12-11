package syncer

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"newsdesk/internal/core"
)

// TestRandomTwoWriters has two computers of one newsroom and the desk on the
// site edit the same stories at random, with the site away at times and the
// program restarted. In the end every word anyone typed must still exist
// somewhere: in a story, its history, a copy, or on the site. No story may be on
// the site twice.
func TestRandomTwoWriters(t *testing.T) {
	for seed := range uint64(randomSeeds()) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { randomRun(t, seed) })
		})
	}
}

func randomRun(t *testing.T, seed uint64) {
	rnd := rand.New(rand.NewPCG(seed, 99))
	site := newFakeWP()
	a := newWorldOn(t, "editor", site, dbPath(t))
	b := newWorldOn(t, "editor", site, dbPath(t))
	worlds := []*world{a, b}
	for _, w := range worlds {
		w.start()
	}
	n := 0
	token := func() string { n++; return fmt.Sprintf("tok%05d", n) }
	var typed []string
	pick := func(w *world) (core.Post, bool) {
		ps := w.posts()
		if len(ps) == 0 {
			return core.Post{}, false
		}
		return w.get(ps[rnd.IntN(len(ps))].ID), true
	}
	submit := func(w *world, id string) {
		p := w.get(id)
		status := []string{core.StatusPublish, core.StatusDraft, core.StatusPublish}[rnd.IntN(3)]
		w.engine().Submit(context.Background(), id, core.SubmitRequest{Revision: p.Revision, Status: status})
	}
	down := false
	for range 160 {
		w := worlds[rnd.IntN(2)]
		switch r := rnd.IntN(100); {
		case r < 12: // a new story
			tok := token()
			typed = append(typed, tok)
			p := w.newPost("story "+tok, para(tok))
			if rnd.IntN(3) > 0 {
				submit(w, p.ID)
			}
		case r < 40: // an edit here, often sent
			p, ok := pick(w)
			if !ok || p.Status == core.StatusTrash {
				continue
			}
			tok := token()
			typed = append(typed, tok)
			w.edit(p.ID, func(p *core.Post) { p.Content += para(tok) })
			if rnd.IntN(4) > 0 {
				submit(w, p.ID)
			}
		case r < 52: // the desk edits on the site
			live := site.live()
			if len(live) == 0 {
				continue
			}
			tok := token()
			typed = append(typed, tok)
			site.edit(live[rnd.IntN(len(live))].ID, func(r *core.RemotePost) { r.Content += para(tok) })
		case r < 60: // the other computer opens a story from the site
			live := site.live()
			if len(live) > 0 {
				w.engine().ImportPost(context.Background(), w.prof.ID, live[rnd.IntN(len(live))].ID)
			}
		case r < 68: // a conflict is settled
			for _, p := range w.posts() {
				if p.SyncState != core.SyncConflict {
					continue
				}
				choice := []string{core.ResolveMine, core.ResolveTheirs, core.ResolveCopy}[rnd.IntN(3)]
				_, copyID, err := w.engine().Resolve(context.Background(), p.ID, choice)
				if err == nil && copyID != "" {
					w.edit(copyID, func(p *core.Post) { p.Title += " copy " + token() })
				}
				break
			}
		case r < 72: // a blocked story is sent again
			for _, p := range w.posts() {
				if p.SyncState == core.SyncError {
					w.engine().Retry(context.Background(), p.ID)
					break
				}
			}
		case r < 80:
			down = !down
			site.setDown(down)
		case r < 86:
			w.restart()
		default:
			time.Sleep(time.Duration(rnd.IntN(600)) * time.Second)
		}
		synctest.Wait()
	}
	// The site comes back and everyone settles their conflicts.
	site.setDown(false)
	for range 6 {
		time.Sleep(10 * time.Minute)
		for _, w := range worlds {
			for _, p := range w.posts() {
				switch p.SyncState {
				case core.SyncConflict:
					w.engine().Resolve(context.Background(), p.ID, core.ResolveMine)
				case core.SyncError:
					w.engine().Retry(context.Background(), p.ID)
				}
			}
			w.settle()
		}
	}
	for _, w := range worlds {
		w.stop()
	}
	a.checkSite()
	b.checkSite()

	// Every word typed still exists.
	var all strings.Builder
	for _, p := range site.allPosts() {
		all.WriteString(p.Content)
	}
	for _, w := range worlds {
		for _, item := range w.posts() {
			p := w.get(item.ID)
			all.WriteString(p.Title + p.Content)
			for _, r := range []*core.RemotePost{p.Base, p.Theirs} {
				if r != nil {
					all.WriteString(r.Content)
				}
			}
			for _, v := range w.versions(p.ID) {
				all.WriteString(v.Title + v.Content)
			}
		}
	}
	have := map[string]bool{}
	for _, m := range regexp.MustCompile(`tok\d{5}`).FindAllString(all.String(), -1) {
		have[m] = true
	}
	var lost []string
	for _, tok := range typed {
		if !have[tok] {
			lost = append(lost, tok)
		}
	}
	if len(lost) > 0 {
		t.Errorf("lost %d of %d typed words: %v", len(lost), len(typed), lost)
	}
	// Nothing waits, and every story sent is as the site has it, or says why not.
	states := map[string]int{}
	for _, w := range worlds {
		for _, p := range w.posts() {
			states[p.SyncState]++
			if p.SyncState == core.SyncQueued || p.SyncState == core.SyncConflict {
				t.Errorf("post %s still %s: %+v", p.ID, p.SyncState, p.SyncIssue)
			}
		}
		if !w.quiet() {
			t.Error("outbox not empty")
		}
	}
	t.Logf("%d words, %d site posts, %d site calls, states %v", len(typed), len(site.allPosts()), site.callCount(), states)
}

// randomSeeds is 4, or NEWSDESK_SEEDS for a longer run.
func randomSeeds() int {
	if n, err := strconv.Atoi(os.Getenv("NEWSDESK_SEEDS")); err == nil && n > 0 {
		return n
	}
	return 4
}
