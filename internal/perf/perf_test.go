// Package perf measures the store at newsroom scale. Run with
//
//	NEWSDESK_PERF=1 go test -run TestTenThousandStories -v -timeout 30m ./internal/perf
//
// It reports times; it fails only when a common screen action is clearly too
// slow (budgets are generous so that a loaded machine does not fail it).
package perf

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

const stories = 10_000

var (
	english  = strings.Fields("the minister said on monday that relief camps opened in twelve villages and more than three hundred people moved to safer places while the district team checked roads bridges schools and hospitals")
	hindi    = strings.Fields("मंत्री ने सोमवार को कहा कि बारह गांवों में राहत शिविर खोले गए और तीन सौ से अधिक लोगों को सुरक्षित स्थानों पर पहुंचाया गया जबकि जिला दल ने सड़कों पुलों स्कूलों और अस्पतालों की जांच की")
	hinglish = strings.Fields("mantri ne somvar ko kaha ki barah gaon mein rahat shivir khole gaye aur teen sau se zyada logon ko surakshit jagah pahunchaya gaya jabki zila team ne sadak pul school aur hospital check kiye")
	statuses = []string{core.StatusPublish, core.StatusPublish, core.StatusPublish, core.StatusDraft, core.StatusPending, core.StatusFuture}
)

func words(r *rand.Rand, vocab []string, n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = vocab[r.IntN(len(vocab))]
	}
	return strings.Join(out, " ")
}

func story(r *rand.Rand, i int, now time.Time) core.Post {
	vocab := [][]string{english, hindi, hinglish}[i%3]
	var b strings.Builder
	for range 12 { // about 600 words in 12 paragraphs
		fmt.Fprintf(&b, "<!-- wp:paragraph -->\n<p>%s</p>\n<!-- /wp:paragraph -->\n\n", words(r, vocab, 50))
	}
	status := statuses[r.IntN(len(statuses))]
	updated := now.Add(-time.Duration(r.IntN(365*24)) * time.Hour)
	p := core.Post{
		ID: fmt.Sprintf("s%05d", i), ProfileID: "p1", WPID: int64(1000 + i),
		Title: words(r, vocab, 8), Content: b.String(), Excerpt: words(r, vocab, 20), Slug: fmt.Sprintf("story-%d", i),
		Status: status, RemoteStatus: status, AuthorID: int64(2 + r.IntN(20)), AuthorName: "Writer",
		Categories: []int64{int64(1 + r.IntN(30))}, Tags: []string{"tag" + fmt.Sprint(r.IntN(200))},
		Format: "standard", Meta: []byte(`{}`), SyncState: core.SyncSynced, CreatedAt: updated, UpdatedAt: updated,
	}
	if status == core.StatusFuture {
		p.ScheduledAt = new(now.Add(time.Duration(1+r.IntN(240)) * time.Hour))
	}
	if status == core.StatusPublish {
		p.PublishedAt = new(updated)
	}
	return p
}

func timed(t *testing.T, name string, budget time.Duration, runs int, f func() error) {
	t.Helper()
	var all []time.Duration
	for range runs {
		start := time.Now()
		if err := f(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		all = append(all, time.Since(start))
	}
	slices.Sort(all)
	p50, worst := all[len(all)/2], all[len(all)-1]
	t.Logf("%-42s p50 %8s  worst %8s", name, p50.Round(10*time.Microsecond), worst.Round(10*time.Microsecond))
	if p50 > budget {
		t.Errorf("%s: p50 %s is over the budget of %s", name, p50, budget)
	}
}

func TestTenThousandStories(t *testing.T) {
	if os.Getenv("NEWSDESK_PERF") == "" {
		t.Skip("set NEWSDESK_PERF=1")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "newsdesk.db")
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProfile(ctx, core.Profile{ID: "p1", Label: "Big site", SiteURL: "https://big.test", RestURL: "https://big.test/wp-json/",
		Timezone: "Asia/Kolkata", Status: core.ProfileConnected, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(1, 2))
	now := time.Now().UTC()
	start := time.Now()
	for i := range stories {
		if _, err := db.SavePost(ctx, story(r, i, now)); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("saved %d stories in %s", stories, time.Since(start).Round(time.Millisecond))
	db.Close()
	if fi, err := os.Stat(path); err == nil {
		t.Logf("database file %.1f MB", float64(fi.Size())/1e6)
	}

	start = time.Now()
	db, err = store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t.Logf("open with 10,000 stories: %s", time.Since(start).Round(time.Millisecond))

	list := func(f core.PostFilter) func() error {
		return func() error {
			f.ProfileID = "p1"
			page, err := db.ListPosts(ctx, f)
			if err == nil && (page.Total == 0 || len(page.Items) == 0) {
				err = fmt.Errorf("nothing found for %+v", f)
			}
			return err
		}
	}
	const screen = 150 * time.Millisecond // a list must feel instant
	timed(t, "first page, newest change first", screen, 20, list(core.PostFilter{}))
	timed(t, "page 100 (offset 4,950)", screen, 20, list(core.PostFilter{Offset: 4950}))
	timed(t, "drafts", screen, 20, list(core.PostFilter{Statuses: []string{core.StatusDraft}}))
	timed(t, "scheduled, by time", screen, 20, list(core.PostFilter{Statuses: []string{core.StatusFuture}, Sort: "scheduled", Asc: true}))
	timed(t, "review queue, 200", screen, 20, list(core.PostFilter{Statuses: []string{core.StatusPending}, Limit: 200}))
	timed(t, "one author", screen, 20, list(core.PostFilter{AuthorID: 7}))
	timed(t, "one category", screen, 20, list(core.PostFilter{CategoryID: 9}))
	timed(t, "sorted by title", screen, 20, list(core.PostFilter{Sort: "title"}))
	timed(t, "search English word", screen, 20, list(core.PostFilter{Search: "hospitals"}))
	timed(t, "search Hindi word", screen, 20, list(core.PostFilter{Search: "अस्पतालों"}))
	timed(t, "search Hinglish word", screen, 20, list(core.PostFilter{Search: "shivir"}))
	timed(t, "search two words", screen, 20, list(core.PostFilter{Search: "relief bridges"}))
	timed(t, "search word start", screen, 20, list(core.PostFilter{Search: "hosp"}))
	timed(t, "count by status", screen, 20, func() error { _, err := db.CountPosts(ctx, "p1"); return err })
	timed(t, "count by sync state", screen, 20, func() error { _, err := db.CountSyncStates(ctx, "p1"); return err })
	timed(t, "open one story", 50*time.Millisecond, 50, func() error { _, err := db.GetPost(ctx, fmt.Sprintf("s%05d", r.IntN(stories))); return err })
	timed(t, "find story by WordPress ID", 50*time.Millisecond, 50, func() error {
		_, err := db.GetPostByWPID(ctx, "p1", int64(1000+r.IntN(stories)))
		return err
	})
	timed(t, "autosave an edit", 100*time.Millisecond, 50, func() error {
		id := fmt.Sprintf("s%05d", r.IntN(stories))
		p, err := db.GetPost(ctx, id)
		if err != nil {
			return err
		}
		_, err = db.EditPost(ctx, id, p.Revision, func(p *core.Post) error { p.Content += "<p>more</p>"; return nil })
		return err
	})
}
