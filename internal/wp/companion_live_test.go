package wp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// The companion plugin on the test sites. Each site is tested as it is: with the
// plugin active, every role is checked against every route; without it, every
// call must say so. Run once with the plugin active on 6.8 and once without.

func TestLiveCompanion(t *testing.T) {
	onBothWays(t, func(t *testing.T, l live) {
		if !l.check.HasCompanion {
			companionMissing(t, l)
			return
		}
		creds := map[string]core.Credentials{}
		for _, u := range []string{"admin", "editor", "author", "contributor", "chief"} {
			creds[u] = l.cred(u)
		}
		creds["writer"] = l.newsWriter(t)
		t.Run("site", func(t *testing.T) { companionSite(t, l, creds) })
		t.Run("users", func(t *testing.T) { companionUsers(t, l, creds) })
		t.Run("lock", func(t *testing.T) { companionLock(t, l, creds) })
		t.Run("notes", func(t *testing.T) { companionNotes(t, l, creds) })
		t.Run("notes after publishing", func(t *testing.T) { companionNotesPublished(t, l, creds) })
		t.Run("notes of many stories", func(t *testing.T) { companionNotesPaged(t, l, creds) })
		t.Run("seo", func(t *testing.T) { companionSEO(t, l, creds) })
	})
}

func companionMissing(t *testing.T, l live) {
	ctx, c := t.Context(), l.cred("admin")
	_, err := l.client.CompanionSite(ctx, c)
	wantIssue(t, err, core.IssueNoCompanion)
	_, err = l.client.CompanionUsers(ctx, c)
	wantIssue(t, err, core.IssueNoCompanion)
	_, err = l.client.GetPostLock(ctx, c, 1)
	wantIssue(t, err, core.IssueNoCompanion)
	_, err = l.client.TakePostLock(ctx, c, 1)
	wantIssue(t, err, core.IssueNoCompanion)
	_, err = l.client.ListNotes(ctx, c, time.Now())
	wantIssue(t, err, core.IssueNoCompanion)
	_, err = l.client.AddNote(ctx, c, 1, core.NoteNote, "x")
	wantIssue(t, err, core.IssueNoCompanion)
	posts, _, err := l.client.ListPosts(ctx, c, core.RemoteQuery{PerPage: 3})
	if err != nil || len(posts) == 0 || posts[0].SEO != nil {
		t.Errorf("posts without the plugin: %v", err)
	}
	// Sending SEO fields to a site without the plugin changes nothing.
	p := l.createAs(t, "author", core.PostWrite{Title: new("No plugin " + unique()), Content: new("<p>x</p>"), SEO: &core.SEOFields{Title: "x"}})
	if p.SEO != nil {
		t.Errorf("SEO from a site without the plugin: %+v", p.SEO)
	}
}

// companionRoutes lists the plugin's routes from the site's REST index: an
// active plugin registers every one of them.
var companionRoutes = []string{"/newsdesk/v1/site", "/newsdesk/v1/users", "/newsdesk/v1/notes", `/newsdesk/v1/posts/(?P<id>\d+)/lock`, `/newsdesk/v1/posts/(?P<id>\d+)/notes`}

func companionSite(t *testing.T, l live, creds map[string]core.Credentials) {
	var index struct {
		Routes map[string]any `json:"routes"`
	}
	if _, err := l.client.call(t.Context(), l.admin, http.MethodGet, "newsdesk/v1", nil, nil, &index); err != nil {
		t.Fatalf("route index: %v", err)
	}
	for _, r := range companionRoutes {
		if _, ok := index.Routes[r]; !ok {
			t.Errorf("route %s is missing; the site has %v", r, slices.Collect(maps.Keys(index.Routes)))
		}
	}
	for user, c := range creds {
		s, err := l.client.CompanionSite(t.Context(), c)
		if err != nil {
			t.Fatalf("%s: %v", user, err)
		}
		admin := user == "admin"
		if s.Version == "" || !slices.Contains(s.Features, "notes") || !slices.Contains(s.Features, "lock") || !slices.Contains(s.Features, "writer_role") {
			t.Errorf("%s: %+v", user, s)
		}
		if slices.Contains(s.Features, "users") != admin || slices.Contains(s.Features, "health") != admin {
			t.Errorf("%s may use %v", user, s.Features)
		}
		if !admin {
			if s.WPVersion != "" || s.PHPVersion != "" || s.Plugins != nil || s.Themes != nil {
				t.Errorf("%s sees versions: %+v", user, s)
			}
			continue
		}
		self := slices.IndexFunc(s.Plugins, func(p core.SiteComponent) bool { return p.Slug == "newsdesk-companion/newsdesk-companion" })
		if !strings.HasPrefix(s.WPVersion, l.site.Version) || s.PHPVersion == "" || self < 0 || !s.Plugins[self].Active || len(s.Themes) == 0 {
			t.Errorf("admin: %+v", s)
		}
		if !slices.ContainsFunc(s.Themes, func(th core.SiteComponent) bool { return th.Active }) {
			t.Errorf("no active theme: %+v", s.Themes)
		}
	}
}

func companionUsers(t *testing.T, l live, creds map[string]core.Credentials) {
	for user, c := range creds {
		users, err := l.client.CompanionUsers(t.Context(), c)
		if user != "admin" {
			wantIssue(t, err, core.IssueNotPermitted)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range users {
			if u.ID == 0 || u.Sessions < 1 || u.LoginAt == nil || len(u.Roles) == 0 {
				t.Errorf("user %+v", u)
			}
		}
	}
	// Nothing but names, roles, avatars and times leaves the site.
	var raw []map[string]any
	if _, err := l.client.call(t.Context(), creds["admin"], http.MethodGet, companionPath+"users", nil, nil, &raw); err != nil {
		t.Fatal(err)
	}
	for _, u := range raw {
		for k, v := range u {
			if !slices.Contains([]string{"id", "displayName", "roles", "avatarUrl", "lastSeen", "loginAt", "sessions"}, k) {
				t.Errorf("unexpected field %s", k)
			}
			if s, ok := v.(string); ok && strings.Contains(s, "@") {
				t.Errorf("%s looks like an e-mail address", k)
			}
		}
	}
}

func companionLock(t *testing.T, l live, creds map[string]core.Credentials) {
	ctx := t.Context()
	p := l.createAs(t, "contributor", core.PostWrite{Title: new("Lock " + unique()), Content: new("<p>x</p>")})
	editor, err := l.client.Me(ctx, creds["editor"])
	if err != nil {
		t.Fatal(err)
	}
	lock, err := l.client.TakePostLock(ctx, creds["editor"], p.ID)
	if err != nil || !lock.Known || lock.Held {
		t.Fatalf("editor takes the lock: %+v, %v", lock, err)
	}
	for _, user := range []string{"admin", "chief", "contributor"} {
		lock, err := l.client.GetPostLock(ctx, creds[user], p.ID)
		if err != nil || !lock.Held || lock.UserID != editor.ID || lock.Name != editor.DisplayName || lock.Since == nil {
			t.Errorf("%s sees %+v, %v", user, lock, err)
		}
	}
	// Someone else holding it is reported, not taken over.
	if lock, err = l.client.TakePostLock(ctx, creds["admin"], p.ID); err != nil || !lock.Held || lock.UserID != editor.ID {
		t.Errorf("admin takes over: %+v, %v", lock, err)
	}
	if lock, err = l.client.GetPostLock(ctx, creds["editor"], p.ID); err != nil || lock.Held {
		t.Errorf("the editor's own lock: %+v, %v", lock, err)
	}
	for _, user := range []string{"author", "writer"} { // may not edit the contributor's draft
		_, err := l.client.GetPostLock(ctx, creds[user], p.ID)
		wantIssue(t, err, core.IssueNotPermitted)
		_, err = l.client.TakePostLock(ctx, creds[user], p.ID)
		wantIssue(t, err, core.IssueNotPermitted)
	}
	if _, err := l.client.GetPostLock(ctx, creds["admin"], 999999999); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("lock of a missing post: %v", err)
	}
}

func companionNotes(t *testing.T, l live, creds map[string]core.Credentials) {
	ctx := t.Context()
	since := time.Now().Add(-10 * time.Minute)
	p := l.createAs(t, "contributor", core.PostWrite{Title: new("Notes " + unique()), Content: new("<p>x</p>")})
	add := func(user, kind, body string) (core.RemoteNote, error) {
		return l.client.AddNote(ctx, creds[user], p.ID, kind, body)
	}
	first, err := add("contributor", core.NoteNote, "कृपया देखें, please check")
	if err != nil || first.ID == 0 || first.PostID != p.ID || first.Kind != core.NoteNote || first.Author == "" {
		t.Fatalf("contributor's note: %+v, %v", first, err)
	}
	if again, err := add("contributor", core.NoteNote, "कृपया देखें, please check"); err != nil || again.ID != first.ID {
		t.Errorf("a repeated note was added again: %+v, %v", again, err)
	}
	for user, kinds := range map[string][]string{"editor": {core.NoteReturned}, "chief": {core.NoteApproved}, "admin": {core.NoteNote}} {
		for _, k := range kinds {
			if n, err := add(user, k, user+" "+k); err != nil || n.Kind != k {
				t.Errorf("%s %s: %+v, %v", user, k, n, err)
			}
		}
	}
	for _, refused := range [][2]string{{"contributor", core.NoteReturned}, {"contributor", core.NoteApproved}, {"author", core.NoteNote}, {"writer", core.NoteNote}} {
		_, err := add(refused[0], refused[1], "no")
		wantIssue(t, err, core.IssueNotPermitted)
	}
	if n, err := add("editor", core.NoteNote, "  <b>Bold</b> & <script>alert(1)</script>\nline two  "); err != nil || n.Body != "Bold &amp; \nline two" && n.Body != "Bold & \nline two" {
		t.Errorf("markup in a note: %q, %v", n.Body, err)
	}
	for _, bad := range [][2]string{{core.NoteNote, " "}, {core.NoteNote, strings.Repeat("ब", 2001)}, {"praise", "x"}} {
		if _, err := add("editor", bad[0], bad[1]); apiCode(err) == "" {
			t.Errorf("note %q %.10q accepted: %v", bad[0], bad[1], err)
		}
	}
	mine := func(user string, since time.Time) []core.RemoteNote {
		notes, err := l.client.ListNotes(ctx, creds[user], since)
		if err != nil {
			t.Fatalf("%s lists: %v", user, err)
		}
		return slices.DeleteFunc(notes, func(n core.RemoteNote) bool { return n.PostID != p.ID })
	}
	for user, want := range map[string]int{"contributor": 5, "editor": 5, "chief": 5, "admin": 5, "author": 0, "writer": 0} {
		notes := mine(user, since)
		if len(notes) != want {
			t.Errorf("%s sees %d notes, want %d", user, len(notes), want)
		}
		if !slices.IsSortedFunc(notes, func(a, b core.RemoteNote) int { return a.Date.Compare(b.Date) }) {
			t.Errorf("%s: not oldest first", user)
		}
	}
	if notes := mine("editor", time.Now().Add(time.Hour)); len(notes) != 0 {
		t.Errorf("notes from the future: %v", notes)
	}
	if notes := mine("editor", time.Time{}); len(notes) != 5 {
		t.Errorf("all notes: %d", len(notes))
	}
	// Notes never reach the public site or the comments.
	var meta []map[string]any
	if _, err := l.client.call(ctx, l.admin, http.MethodGet, "wp/v2/comments", url.Values{"post": {fmt.Sprint(p.ID)}, "status": {"all"}}, nil, &meta); err != nil || len(meta) != 0 {
		t.Errorf("comments: %v, %v", meta, err)
	}
	var post map[string]any
	if _, err := l.client.call(ctx, creds["admin"], http.MethodGet, postPath(p.ID), url.Values{"context": {"edit"}}, nil, &post); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(post); strings.Contains(string(b), "please check") {
		t.Error("a note is in the post's REST answer")
	}
}

// companionNotesPublished: a contributor may not edit a story once it is
// published, but still reads the editor's notes on it. Nobody else who may not
// edit it reads them.
func companionNotesPublished(t *testing.T, l live, creds map[string]core.Credentials) {
	ctx := t.Context()
	since := time.Now().Add(-10 * time.Minute)
	p := l.createAs(t, "contributor", core.PostWrite{Title: new("Approved " + unique()), Content: new("<p>x</p>")})
	if _, err := l.client.UpdatePost(ctx, creds["contributor"], p.ID, core.PostWrite{Status: new(core.StatusPending)}); err != nil {
		t.Fatalf("submit for review: %v", err)
	}
	asked, err := l.client.AddNote(ctx, creds["contributor"], p.ID, core.NoteNote, "Ready for a look")
	if err != nil {
		t.Fatal(err)
	}
	approved, err := l.client.AddNote(ctx, creds["chief"], p.ID, core.NoteApproved, "Good to go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.client.UpdatePost(ctx, creds["editor"], p.ID, core.PostWrite{Status: new(core.StatusPublish)}); err != nil {
		t.Fatalf("publish: %v", err)
	}
	// The contributor may no longer edit it, nor add to it.
	_, err = l.client.TakePostLock(ctx, creds["contributor"], p.ID)
	wantIssue(t, err, core.IssueNotPermitted)
	_, err = l.client.AddNote(ctx, creds["contributor"], p.ID, core.NoteNote, "One more thing")
	wantIssue(t, err, core.IssueNotPermitted)

	ids := func(user string) []int64 {
		notes, err := l.client.ListNotes(ctx, creds[user], since)
		if err != nil {
			t.Fatalf("%s lists: %v", user, err)
		}
		var out []int64
		for _, n := range notes {
			if n.PostID == p.ID {
				out = append(out, n.ID)
			}
		}
		return out
	}
	want := []int64{asked.ID, approved.ID}
	for user, see := range map[string]bool{"contributor": true, "editor": true, "chief": true, "admin": true, "author": false, "writer": false} {
		got := ids(user)
		if see && !slices.Equal(got, want) || !see && len(got) != 0 {
			t.Errorf("%s sees notes %v on a published story of the contributor's", user, got)
		}
	}
	// Notes on another's published story stay hidden from those who cannot edit it.
	other := l.createAs(t, "editor", core.PostWrite{Title: new("Others " + unique()), Content: new("<p>x</p>"), Status: new(core.StatusPublish)})
	if _, err := l.client.AddNote(ctx, creds["editor"], other.ID, core.NoteNote, "Desk only"); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"contributor", "author", "writer"} {
		notes, err := l.client.ListNotes(ctx, creds[user], since)
		if err != nil || slices.ContainsFunc(notes, func(n core.RemoteNote) bool { return n.PostID == other.ID }) {
			t.Errorf("%s sees notes on the editor's story: %v", user, err)
		}
	}
}

// companionNotesPaged: with more stories with notes than fit a page, every note
// arrives once, the stories in the order of their newest note, and a story
// with a new note comes last. Apps without paging still get one list.
func companionNotesPaged(t *testing.T, l live, creds map[string]core.Credentials) {
	ctx := t.Context()
	since := time.Now().Add(-time.Minute)
	tag := "Paged " + unique()
	var posts []int64
	want := map[int64]bool{}
	for i := range 12 {
		p := l.createAs(t, "author", core.PostWrite{Title: new(fmt.Sprintf("%s %d", tag, i)), Content: new("<p>x</p>"), Status: new(core.StatusPending)})
		posts = append(posts, p.ID)
		for j := range 1 + i%3 {
			n, err := l.client.AddNote(ctx, creds["editor"], p.ID, core.NoteNote, fmt.Sprintf("%s note %d.%d", tag, i, j))
			if err != nil {
				t.Fatal(err)
			}
			want[n.ID] = true
		}
	}
	// A new note on the first story, a second later, moves it to the end.
	time.Sleep(1100 * time.Millisecond) // the plugin orders by the second
	last, err := l.client.AddNote(ctx, creds["chief"], posts[0], core.NoteApproved, tag+" later")
	if err != nil {
		t.Fatal(err)
	}
	want[last.ID] = true

	ours := func(notes []core.RemoteNote) []core.RemoteNote {
		return slices.DeleteFunc(notes, func(n core.RemoteNote) bool { return !slices.Contains(posts, n.PostID) })
	}
	got := map[int64]bool{}
	pageOf := map[int64]int{}
	cursor, pages := "", 0
	for {
		notes, next, err := l.client.ListNotesPage(ctx, creds["editor"], since, cursor, 5)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		pages++
		for _, n := range ours(notes) {
			if got[n.ID] {
				t.Errorf("note %d came twice", n.ID)
			}
			got[n.ID] = true
			if page, ok := pageOf[n.PostID]; ok && page != pages {
				t.Errorf("the notes of story %d came on pages %d and %d", n.PostID, page, pages)
			}
			pageOf[n.PostID] = pages
		}
		if next == "" {
			break
		}
		if pages > 50 {
			t.Fatal("no end to the pages")
		}
		cursor = next
	}
	if !maps.Equal(got, want) || pages < 3 {
		t.Errorf("%d pages, %d of %d notes", pages, len(got), len(want))
	}
	if len(pageOf) != 12 || pageOf[posts[0]] != slices.Max(slices.Collect(maps.Values(pageOf))) || pageOf[posts[1]] != 1 {
		t.Errorf("stories on pages %v, want the first one (%d) on the last", pageOf, posts[0])
	}
	all, err := l.client.ListNotes(ctx, creds["editor"], since)
	if err != nil || len(ours(all)) != len(want) {
		t.Errorf("ListNotes: %d of %d, %v", len(ours(all)), len(want), err)
	}
	// The author edits these stories, so reads their notes too.
	mine, err := l.client.ListNotes(ctx, creds["author"], since)
	if err != nil || len(ours(mine)) != len(want) {
		t.Errorf("the author sees %d of %d notes, %v", len(ours(mine)), len(want), err)
	}
	// An app without paging sends no cursor and gets one list, as from plugin 1.0.
	var old []core.RemoteNote
	err = l.client.companion(ctx, creds["editor"], http.MethodGet, "notes", url.Values{"since": {since.UTC().Format(time.RFC3339)}}, nil, &old)
	if err != nil || len(ours(old)) != len(want) {
		t.Errorf("without a cursor: %d of %d, %v", len(ours(old)), len(want), err)
	}
	// A wrong cursor is refused, not read as the start.
	_, _, err = l.client.ListNotesPage(ctx, creds["editor"], since, "12-x", 5)
	if apiCode(err) != "rest_invalid_param" {
		t.Errorf("bad cursor: %v", err)
	}
}

func companionSEO(t *testing.T, l live, creds map[string]core.Credentials) {
	ctx := t.Context()
	want := core.SEOFields{Title: "चुनाव 2026: नतीजे", Description: "Aaj ke chunav results, seat by seat", FocusKeyword: "chunav"}
	p := l.createAs(t, "author", core.PostWrite{Title: new("SEO " + unique()), Content: new("<p>x</p>"), SEO: &want})
	if p.SEO == nil {
		t.Fatal("no SEO fields from a site with the plugin")
	}
	plugin := p.SEO.Plugin
	want.Plugin = plugin
	if plugin == "none" {
		want = core.SEOFields{Plugin: "none"}
	}
	if *p.SEO != want {
		t.Errorf("created with %+v, want %+v", *p.SEO, want)
	}
	got, err := l.client.UpdatePost(ctx, creds["editor"], p.ID, core.PostWrite{SEO: &core.SEOFields{Title: "", Description: "<b>New</b> text", FocusKeyword: "chunav"}})
	if plugin != "none" {
		want.Title, want.Description = "", "New text"
	}
	if err != nil || got.SEO == nil || *got.SEO != want {
		t.Errorf("updated to %+v, want %+v, %v", got.SEO, want, err)
	}
	posts, _, err := l.client.ListPosts(ctx, creds["author"], core.RemoteQuery{Slug: got.Slug, PerPage: 1})
	if err != nil || len(posts) != 1 || posts[0].SEO == nil || *posts[0].SEO != want {
		t.Errorf("listed: %+v, %v", posts, err)
	}
	// Accounts that may not edit the post get nothing and change nothing.
	_, err = l.client.UpdatePost(ctx, creds["contributor"], p.ID, core.PostWrite{SEO: &core.SEOFields{Title: "x"}})
	if err == nil {
		t.Error("a contributor changed another's SEO fields")
	}
	if site, err := l.client.CompanionSite(ctx, creds["author"]); err != nil || slices.Contains(site.Features, "seo") != (plugin != "none") {
		t.Errorf("features %v with SEO plugin %s, %v", site.Features, plugin, err)
	}
	t.Logf("SEO plugin on %s: %s", l.site.Version, plugin)
}

// createAs makes a post that is deleted for good afterwards.
func (l live) createAs(t *testing.T, user string, w core.PostWrite) core.RemotePost {
	t.Helper()
	if w.Status == nil {
		w.Status = new(core.StatusDraft)
	}
	p, err := l.client.CreatePost(t.Context(), l.cred(user), w)
	if err != nil {
		t.Fatalf("create as %s: %v", user, err)
	}
	t.Cleanup(func() {
		if _, err := l.client.call(context.Background(), l.admin, http.MethodDelete, postPath(p.ID), url.Values{"force": {"true"}}, nil, nil); err != nil {
			t.Errorf("delete post %d: %v", p.ID, err)
		}
	})
	return p
}

// newsWriter creates an account with the News Writer role and an application
// password, removed again after the test.
func (l live) newsWriter(t *testing.T) core.Credentials {
	t.Helper()
	ctx, admin := t.Context(), l.admin // the plugin does not let anyone manage accounts
	me, err := l.client.Me(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	name := "nd-writer-" + unique()
	var user struct {
		ID int64 `json:"id"`
	}
	if _, err := l.client.call(ctx, admin, http.MethodPost, "wp/v2/users", nil, map[string]any{
		"username": name, "email": name + "@example.invalid", "password": unique() + unique(), "roles": []string{"newsdesk_writer"},
	}, &user); err != nil {
		t.Fatalf("create the News Writer: %v", err)
	}
	t.Cleanup(func() {
		q := url.Values{"force": {"true"}, "reassign": {fmt.Sprint(me.ID)}}
		if _, err := l.client.call(context.Background(), admin, http.MethodDelete, fmt.Sprintf("wp/v2/users/%d", user.ID), q, nil, nil); err != nil {
			t.Errorf("delete the News Writer: %v", err)
		}
	})
	var c core.Credentials
	if l.cred("admin").Plugin() {
		if _, c, err = l.client.Pair(ctx, pairingCode(t, l.site.Version, name, l.check.SiteURL), "Test computer"); err != nil {
			t.Fatalf("pair the News Writer: %v", err)
		}
	} else {
		var pass struct {
			Password string `json:"password"`
		}
		if _, err := l.client.call(ctx, admin, http.MethodPost, fmt.Sprintf("wp/v2/users/%d/application-passwords", user.ID), nil, map[string]any{"name": "NewsDesk test"}, &pass); err != nil {
			t.Fatalf("application password: %v", err)
		}
		c = core.Credentials{RestURL: l.check.RestURL, Username: name, AppPassword: pass.Password}
	}
	u, err := l.client.Me(ctx, c)
	if err != nil || !slices.Equal(u.Roles, []string{"newsdesk_writer"}) || !u.Capabilities["upload_files"] || u.Capabilities["publish_posts"] {
		t.Fatalf("News Writer: %+v, %v", u, err)
	}
	// The role writes and uploads, but WordPress still does not let it publish.
	p, err := l.client.CreatePost(ctx, c, core.PostWrite{Title: new("Writer " + unique()), Content: new("<p>x</p>"), Status: new(core.StatusDraft)})
	if err != nil {
		t.Fatalf("News Writer writes: %v", err)
	}
	defer func() {
		if _, err := l.client.call(context.Background(), admin, http.MethodDelete, postPath(p.ID), url.Values{"force": {"true"}}, nil, nil); err != nil {
			t.Errorf("delete post %d: %v", p.ID, err)
		}
	}()
	_, err = l.client.UpdatePost(ctx, c, p.ID, core.PostWrite{Status: new(core.StatusPublish)})
	wantIssue(t, err, core.IssueCannotPublish)
	if lock, err := l.client.TakePostLock(ctx, c, p.ID); err != nil || !lock.Known {
		t.Errorf("News Writer locks own draft: %+v, %v", lock, err)
	}
	img := testPNG(t)
	m, err := l.client.UploadMedia(ctx, c, core.MediaUpload{FileName: "writer-" + unique() + ".png", MIME: "image/png", Size: int64(len(img)), Body: bytes.NewReader(img)})
	if err != nil {
		t.Fatalf("News Writer uploads: %v", err)
	}
	l.remove(t, mediaPath, m.ID)
	return c
}
