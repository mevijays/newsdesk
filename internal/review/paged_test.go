package review

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// pagedSite lists notes as plugin 1.1 does: the posts in the order of their
// newest note, then ID, a few posts a page, after a cursor.
type pagedSite struct {
	*fakeSite
	perPage int
	pages   int
	failAt  int // the page that fails as if offline, 0 for none
}

func (f *pagedSite) ListNotesPage(_ context.Context, _ core.Credentials, since time.Time, cursor string, _ int) ([]core.RemoteNote, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages++
	if f.pages == f.failAt {
		return nil, "", fmt.Errorf("dial: %w", core.ErrOffline)
	}
	if cursor == "" {
		f.since = append(f.since, since)
	}
	type post struct {
		id     int64
		latest time.Time
	}
	latest := map[int64]time.Time{}
	for _, n := range f.notes {
		if n.Date.After(latest[n.PostID]) {
			latest[n.PostID] = n.Date
		}
	}
	var posts []post
	for id, at := range latest {
		if !at.Before(since) {
			posts = append(posts, post{id, at})
		}
	}
	slices.SortFunc(posts, func(a, b post) int { return cmp.Or(a.latest.Compare(b.latest), cmp.Compare(a.id, b.id)) })
	if cursor != "" {
		at, id, _ := strings.Cut(cursor, "-")
		unix, _ := strconv.ParseInt(at, 10, 64)
		after, _ := strconv.ParseInt(id, 10, 64)
		posts = slices.DeleteFunc(posts, func(p post) bool {
			return p.latest.Unix() < unix || p.latest.Unix() == unix && p.id <= after
		})
	}
	next := ""
	if len(posts) > f.perPage {
		posts = posts[:f.perPage]
		last := posts[len(posts)-1]
		next = fmt.Sprintf("%d-%d", last.latest.Unix(), last.id)
	}
	var out []core.RemoteNote
	for _, p := range posts {
		for _, n := range f.notes {
			if n.PostID == p.id && !n.Date.Before(since) {
				out = append(out, n)
			}
		}
	}
	return out, next, nil
}

// ListNotes is how plugin 1.0 answered without a cursor: the notes of at most
// one page of posts, in WordPress's default order (newest post first), so a
// client that reads only this misses the rest for good.
func (f *pagedSite) ListNotes(_ context.Context, _ core.Credentials, since time.Time) ([]core.RemoteNote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.since = append(f.since, since)
	var posts []int64
	for _, n := range f.notes {
		if !n.Date.Before(since) && !slices.Contains(posts, n.PostID) {
			posts = append(posts, n.PostID)
		}
	}
	slices.Sort(posts)
	slices.Reverse(posts)
	posts = posts[:min(len(posts), f.perPage)]
	var out []core.RemoteNote
	for _, n := range f.notes {
		if !n.Date.Before(since) && slices.Contains(posts, n.PostID) {
			out = append(out, n)
		}
	}
	return out, nil
}

// On a site with many stories with notes, every note of the last 30 days
// arrives, however many there are, including old stories with new notes.
func TestNotesOfManyStoriesAllArrive(t *testing.T) {
	e := newEnv(t, editorCaps)
	site := &pagedSite{fakeSite: e.site, perPage: 7}
	e.svc.wp = site
	for i := range 60 {
		e.story(fmt.Sprintf("s%d", i), int64(100+i), 9, core.StatusPending)
	}
	at := e.now.Add(-20 * 24 * time.Hour)
	id := int64(0)
	note := func(post int64, when time.Time) {
		id++
		site.notes = append(site.notes, core.RemoteNote{ID: id, PostID: post, AuthorID: 9, Kind: core.NoteNote, Body: fmt.Sprint("note ", id), Date: when})
	}
	for i := range 60 {
		for j := range 3 { // many share a second, as after a bulk change
			note(int64(100+i), at.Add(time.Duration(i/10)*time.Hour).Add(time.Duration(j)*time.Minute))
		}
	}
	note(100, e.now.Add(-40*24*time.Hour)) // older than the first fetch reaches

	site.failAt = 4 // offline in the middle: the cursor stays
	e.round(true)
	if snap, err := e.db.GetSnapshot(t.Context(), "p", cursorKind); err == nil {
		t.Fatalf("cursor saved after a fetch cut short: %s", snap.Data)
	}
	e.svc.siteLocked("p").fetchedAt = time.Time{}
	e.round(true)
	if n := countNotes(t, e, 60); n != 180 {
		t.Fatalf("%d of 180 notes arrived", n)
	}
	if site.pages != 4+9 { // three pages and a failed one, then all nine of seven stories
		t.Errorf("%d pages read", site.pages)
	}

	// Later notes on the oldest stories come in the next fetch.
	e.advance(time.Hour)
	note(100, e.now)
	note(101, e.now)
	e.round(true)
	if n := countNotes(t, e, 60); n != 182 {
		t.Fatalf("%d of 182 notes arrived", n)
	}
}

func countNotes(t *testing.T, e *env, stories int) (n int) {
	t.Helper()
	for i := range stories {
		n += len(e.notes(fmt.Sprintf("s%d", i)))
	}
	return n
}
