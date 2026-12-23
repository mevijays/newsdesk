package syncer

import (
	"context"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

// TestLiveProcessKill kills a real process running the engine at random moments
// while it sends stories with images to a test site, and starts it again on the
// same database. Each story and image must reach the site exactly once.
func TestLiveProcessKill(t *testing.T) {
	if os.Getenv("NEWSDESK_KILL_CHILD") != "" {
		t.Skip("child")
	}
	onLive(t, func(t *testing.T, l *liveRun) {
		if !strings.Contains(l.site.Version, "7.2") {
			t.Skip("one site is enough")
		}
		dir := t.TempDir()
		path := filepath.Join(dir, "newsdesk.db")
		db, err := store.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() }) // after the world's clean-up, which reads it
		w := l.world("editor")           // its engine is stopped; the children send
		w.stop()
		w.stop = func() {}
		if err := db.SaveProfile(t.Context(), w.prof); err != nil {
			t.Fatal(err)
		}
		w.db = db
		w.eng = New(Deps{Store: db, Secrets: &fakeSecrets{m: map[string]string{}}, WordPress: l.client, Files: w.files})
		var ids []string
		for i := range 4 {
			img := w.image("kill.png")
			data, _, _ := w.files.Open(core.Media{ID: img})
			b, _ := io.ReadAll(data)
			os.WriteFile(filepath.Join(dir, img), b, 0o600)
			p := w.newPost("Killed "+string(rune('A'+i)), para("text")+"\n\n"+imageBlock(img), func(p *core.Post) { p.FeaturedMediaID = img })
			w.submit(p.ID, core.StatusPublish, nil)
			ids = append(ids, p.ID)
		}

		rnd := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 1))
		quiet := func() bool {
			items, err := db.ListOutbox(t.Context(), w.prof.ID)
			for _, i := range items {
				if i.State == "queued" || i.State == "running" {
					return false
				}
			}
			return err == nil
		}
		run := func(d time.Duration) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestLiveProcessKillChild$", "-test.v")
			cmd.Env = append(os.Environ(), "NEWSDESK_KILL_CHILD="+dir, "NEWSDESK_KILL_SITE="+l.site.TLSURL, "NEWSDESK_KILL_SECRET="+l.cred("editor").AppPassword)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			for end := time.Now().Add(d); time.Now().Before(end); {
				time.Sleep(50 * time.Millisecond)
				if d > 5*time.Second && quiet() {
					break
				}
			}
			cmd.Process.Kill()
			cmd.Wait()
		}
		kills := 0
		for range 12 {
			run(time.Duration(50+rnd.IntN(1500)) * time.Millisecond)
			kills++
		}
		run(60 * time.Second) // the last one may finish
		for _, id := range ids {
			p := w.get(id)
			if p.SyncState != core.SyncSynced || p.WPID == 0 {
				t.Errorf("post %s: %s %+v", id, p.SyncState, p.SyncIssue)
				continue
			}
			found, _, err := w.client.ListPosts(t.Context(), w.cred("admin"), core.RemoteQuery{Search: p.Title,
				Statuses: []string{core.StatusPublish, core.StatusDraft, core.StatusPending}, Page: 1, PerPage: 10})
			found = slices.DeleteFunc(found, func(r core.RemotePost) bool { return readable(r.Title) != p.Title })
			if err != nil || len(found) != 1 || isDraftSlug(found[0].Slug) {
				t.Errorf("%q is %d times on the site (%v)", p.Title, len(found), err)
			}
		}
		for _, id := range w.images {
			found, _, err := w.client.ListMedia(t.Context(), w.cred("admin"), mediaSlug(id), 1, 10)
			if err != nil || len(found) != 1 {
				t.Errorf("image %s is %d times on the site (%v)", id, len(found), err)
			}
			for _, m := range found[min(1, len(found)):] { // clean up duplicates too
				if strings.Contains(m.AltText, l.tag) {
					l.delete("media", m.ID)
				}
			}
		}
		t.Logf("killed %d times", kills)
	})
}

// TestLiveProcessKillChild is the process that gets killed.
func TestLiveProcessKillChild(t *testing.T) {
	dir := os.Getenv("NEWSDESK_KILL_CHILD")
	if dir == "" {
		t.Skip("run by TestLiveProcessKill")
	}
	onLive(t, func(t *testing.T, l *liveRun) {
		if l.site.TLSURL != os.Getenv("NEWSDESK_KILL_SITE") {
			t.Skip()
		}
		db, err := store.Open(context.Background(), filepath.Join(dir, "newsdesk.db"))
		if err != nil {
			t.Fatal(err)
		}
		secrets := &fakeSecrets{m: map[string]string{core.ProfileSecret("peditor"): os.Getenv("NEWSDESK_KILL_SECRET")}}
		e := New(Deps{Store: db, Secrets: secrets, WordPress: l.client, Files: dirFiles(dir)})
		e.Run(context.Background()) // until killed
	})
}

type dirFiles string

func (d dirFiles) Open(m core.Media) (io.ReadCloser, int64, error) {
	f, err := os.Open(filepath.Join(string(d), m.ID))
	if err != nil {
		return nil, 0, core.ErrNotFound
	}
	st, _ := f.Stat()
	return f, st.Size(), nil
}
