package health

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func dayCounts(st core.SiteStats) map[string]int {
	out := map[string]int{}
	for _, d := range st.PerDay {
		out[d.Day] = d.Count
	}
	return out
}

func TestPerDayFollowsTheSiteClock(t *testing.T) {
	posts := []core.PostFact{
		published(1, "2026-12-11T18:29:59Z", 3), // 23:59:59 on the 11th in India
		published(2, "2026-12-11T18:30:00Z", 3), // 00:00 on the 12th
		published(3, "2026-12-05T18:29:59Z", 3), // the 5th: one day too early for 7 days
		published(4, "2026-12-05T18:30:00Z", 3), // the 6th: first day of the period
		published(5, "2026-12-12T19:00:00Z", 3), // the 13th in India: after the period
		{ID: 6, Status: core.StatusDraft, Date: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), AuthorID: 3},
	}
	for name, prof := range map[string]core.Profile{
		"named zone":   {Timezone: "Asia/Kolkata"},
		"fixed offset": {GMTOffset: 5.5},
		"unknown name": {Timezone: "Mars/Olympus", GMTOffset: 5.5},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, prof)
			w.now = time.Date(2026, 12, 11, 18, 45, 0, 0, time.UTC) // 00:15 on the 12th in India
			w.wp.posts = posts
			st := w.stats(7, false)
			if len(st.PerDay) != 7 || st.PerDay[0].Day != "2026-12-06" || st.PerDay[6].Day != "2026-12-12" {
				t.Fatalf("days %+v", st.PerDay)
			}
			want := map[string]int{"2026-12-06": 1, "2026-12-07": 0, "2026-12-08": 0, "2026-12-09": 0, "2026-12-10": 0, "2026-12-11": 1, "2026-12-12": 1}
			if got := dayCounts(st); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("per day %v, want %v", got, want)
			}
			if st.Days != 7 || st.Partial || len(st.PerAuthor) != 1 || st.PerAuthor[0].Count != 3 {
				t.Errorf("stats %+v", st)
			}
		})
	}
}

func TestPerDayWestOfGreenwichAndAcrossDaylightSaving(t *testing.T) {
	w := newWorld(t, core.Profile{Timezone: "America/New_York"})
	w.now = time.Date(2026, 11, 3, 3, 0, 0, 0, time.UTC) // 22:00 on 2 November in New York; clocks went back on the 1st
	w.wp.posts = []core.PostFact{
		published(1, "2026-11-01T04:30:00Z", 1), // 00:30 on the 1st (EDT)
		published(2, "2026-11-01T03:59:00Z", 1), // 23:59 on 31 October
		published(3, "2026-11-03T02:00:00Z", 1), // 21:00 on the 2nd (EST)
	}
	st := w.stats(7, false)
	want := map[string]int{"2026-10-27": 0, "2026-10-28": 0, "2026-10-29": 0, "2026-10-30": 0, "2026-10-31": 1, "2026-11-01": 1, "2026-11-02": 1}
	if got := dayCounts(st); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("per day %v, want %v", got, want)
	}
	if st.PerDay[6].Day != "2026-11-02" {
		t.Errorf("last day %v", st.PerDay[6])
	}
}

func TestTotalsAuthorsAndCategories(t *testing.T) {
	w := newWorld(t, core.Profile{Timezone: "Asia/Kolkata"})
	day := "2026-12-10T06:00:00Z"
	w.wp.posts = []core.PostFact{
		published(1, day, 3, 10, 11), published(2, day, 3, 10, 10), published(3, day, 4, 12), published(4, day, 5, 99),
		published(5, "2026-01-01T00:00:00Z", 6, 10), // published long ago: in the total only
		{ID: 6, Status: core.StatusDraft}, {ID: 7, Status: core.StatusDraft}, {ID: 8, Status: core.StatusPending},
		{ID: 9, Status: core.StatusFuture}, {ID: 10, Status: core.StatusPrivate},
	}
	w.wp.names = map[int64]string{3: "Asha Menon", 4: "क्षितिज द्विवेदी"} // 5 is not visible to this account
	if err := w.db.ReplaceTerms(t.Context(), "p1", "category", []core.Term{{WPID: 10, Name: "राजनीति", Taxonomy: "category"}, {WPID: 11, Name: "Sport", Taxonomy: "category"}}); err != nil {
		t.Fatal(err)
	}
	w.wp.cats = []core.Term{{WPID: 12, Name: "Desh"}} // created on the site since the last sync
	st := w.stats(30, false)
	wantTotals := map[string]int{"publish": 5, "draft": 2, "pending": 1, "future": 1, "private": 1}
	if fmt.Sprint(st.Totals) != fmt.Sprint(wantTotals) || len(st.Issues) != 0 {
		t.Errorf("totals %v, issues %+v", st.Totals, st.Issues)
	}
	wantAuthors := []core.Count{{ID: 3, Name: "Asha Menon", Count: 2}, {ID: 5, Name: "Author 5", Count: 1}, {ID: 4, Name: "क्षितिज द्विवेदी", Count: 1}}
	if !slices.Equal(st.PerAuthor, wantAuthors) {
		t.Errorf("authors %+v", st.PerAuthor)
	}
	// A story listed twice in one category counts once.
	wantCats := []core.Count{{ID: 10, Name: "राजनीति", Count: 2}, {ID: 99, Name: "Category 99", Count: 1}, {ID: 12, Name: "Desh", Count: 1}, {ID: 11, Name: "Sport", Count: 1}}
	if !slices.Equal(st.PerCategory, wantCats) {
		t.Errorf("categories %+v", st.PerCategory)
	}
	if sum := dayCounts(st)["2026-12-10"]; sum != 4 {
		t.Errorf("10 December: %d", sum)
	}
}

func TestTotalsTheAccountMayNotRead(t *testing.T) {
	w := newWorld(t, core.Profile{Timezone: "Asia/Kolkata", User: core.RemoteUser{ID: 3, Username: "author", Capabilities: authorCaps}})
	w.wp.refused[core.StatusPending] = true // as a site with a stricter plugin would
	st := w.stats(7, false)
	if _, ok := st.Totals["private"]; ok {
		t.Error("private counted for an account that sees only its own")
	}
	if _, ok := st.Totals["pending"]; ok {
		t.Error("pending counted although refused")
	}
	if _, ok := st.Totals["draft"]; !ok {
		t.Error("draft missing")
	}
	i := issueTitled(st.Issues, "Some totals are not shown")
	if i == nil || i.Code != core.IssueNotPermitted || !strings.Contains(i.Detail, "pending or private") {
		t.Errorf("issues %+v", st.Issues)
	}
}

func TestPagingAndPartial(t *testing.T) {
	var posts []core.PostFact
	for i := range 250 {
		posts = append(posts, published(int64(i+1), time.Date(2026, 12, 10, 0, 0, i, 0, time.UTC).Format(time.RFC3339), 3, 10))
	}
	w := newWorld(t, core.Profile{Timezone: "UTC"})
	w.wp.posts = posts
	// A story published while the pages are read pushes the others down one
	// place. The one pushed onto the next page is not counted twice; the
	// newcomer is counted next time.
	w.wp.onPage = func(page int) {
		if page == 2 {
			w.wp.mu.Lock()
			w.wp.posts = append(w.wp.posts, published(1000, "2026-12-10T05:00:00Z", 3, 10))
			w.wp.mu.Unlock()
		}
	}
	st := w.stats(7, false)
	if st.Partial || dayCounts(st)["2026-12-10"] != 250 || w.wp.pageCalls != 3 {
		t.Errorf("partial %v, counted %d in %d pages", st.Partial, dayCounts(st)["2026-12-10"], w.wp.pageCalls)
	}

	w = newWorld(t, core.Profile{Timezone: "UTC"})
	w.svc.d.MaxFacts = 150
	w.wp.posts = posts
	st = w.stats(7, false)
	if !st.Partial || dayCounts(st)["2026-12-10"] != 200 || w.wp.pageCalls != 2 {
		t.Errorf("capped: partial %v, counted %d in %d pages", st.Partial, dayCounts(st)["2026-12-10"], w.wp.pageCalls)
	}
}

func TestStoredCopyAndOffline(t *testing.T) {
	w := newWorld(t, core.Profile{Timezone: "Asia/Kolkata"})
	w.wp.posts = []core.PostFact{published(1, "2026-12-10T06:00:00Z", 3)}

	// Offline before anything was read.
	w.setOffline(true)
	if _, err := w.svc.Stats(t.Context(), "p1", 30, false); !isOffline(err) {
		t.Fatalf("offline without a copy: %v", err)
	}
	if _, err := w.svc.Site(t.Context(), "p1", false); !isOffline(err) {
		t.Fatalf("offline health without a copy: %v", err)
	}
	if _, err := w.svc.Users(t.Context(), "p1"); !isOffline(err) {
		t.Fatalf("offline users: %v", err)
	}
	w.setOffline(false)

	first := w.stats(30, false)
	calls := w.wp.factCalls
	w.advance(10 * time.Minute)
	if again := w.stats(30, false); !again.TakenAt.Equal(first.TakenAt) || w.wp.factCalls != calls {
		t.Errorf("a fresh copy was read again: %v %d", again.TakenAt, w.wp.factCalls)
	}
	// Another period is its own copy.
	if other := w.stats(7, false); other.Days != 7 || w.wp.factCalls == calls {
		t.Errorf("7 days: %+v", other)
	}
	calls = w.wp.factCalls
	refreshed := w.stats(30, true)
	if !refreshed.TakenAt.After(first.TakenAt) || w.wp.factCalls == calls {
		t.Errorf("refresh did not read the site")
	}
	w.advance(20 * time.Minute)
	calls = w.wp.factCalls
	if old := w.stats(30, false); w.wp.factCalls == calls || !old.TakenAt.Equal(w.clock().UTC()) {
		t.Errorf("an old copy was not read again")
	}

	// Offline: the stored copy, with the reason first.
	taken := w.clock().UTC()
	w.advance(2 * time.Hour)
	w.setOffline(true)
	for _, refresh := range []bool{false, true} {
		st := w.stats(30, refresh)
		if !st.TakenAt.Equal(taken) || len(st.Issues) == 0 || st.Issues[0].Code != core.IssueUnreachable || st.Issues[0].Severity != "warning" || st.Totals["publish"] != 1 {
			t.Errorf("offline copy: %v %+v", st.TakenAt, st.Issues)
		}
	}
	// The note is not stored with the copy.
	w.setOffline(false)
	w.advance(time.Minute)
	if st := w.stats(30, false); len(st.Issues) != 0 {
		t.Errorf("note stored: %+v", st.Issues)
	}

	// A profile that must connect again shows the copy and says so.
	if _, err := w.db.PatchProfile(t.Context(), "p1", func(p *core.Profile) error { p.Status = core.ProfileNeedsReconnect; return nil }); err != nil {
		t.Fatal(err)
	}
	if st := w.stats(30, true); len(st.Issues) == 0 || st.Issues[0].Code != core.IssueBadCredentials {
		t.Errorf("reconnect: %+v", st.Issues)
	}
	if _, err := w.svc.Stats(t.Context(), "p1", 90, false); !hasCode(err, core.IssueBadCredentials) {
		t.Errorf("reconnect without a copy: %v", err)
	}
	if _, err := w.svc.Stats(t.Context(), "nobody", 30, false); err == nil {
		t.Error("unknown profile")
	}
	if _, err := w.svc.Stats(t.Context(), "p1", 31, false); err == nil {
		t.Error("31 days")
	}
}

func TestOneReadAtATime(t *testing.T) {
	w := newWorld(t, core.Profile{Timezone: "Asia/Kolkata"})
	w.wp.posts = []core.PostFact{published(1, "2026-12-10T06:00:00Z", 3)}
	reading, release := make(chan struct{}), make(chan struct{})
	w.wp.onPage = func(int) {
		close(reading)
		<-release
	}
	var queued sync.WaitGroup
	queued.Add(4)
	w.svc.queued = queued.Done
	results := make([]core.SiteStats, 4)
	var wg sync.WaitGroup
	ask := func(i int) {
		wg.Go(func() {
			st, err := w.svc.Stats(t.Context(), "p1", 30, true)
			if err != nil {
				t.Error(err)
			}
			results[i] = st
		})
	}
	ask(0)
	<-reading
	for i := 1; i < 4; i++ {
		ask(i)
	}
	queued.Wait()
	close(release)
	wg.Wait()
	// Refresh pressed in several tabs while the site is read gives that one read.
	if w.wp.pageCalls != 1 {
		t.Errorf("%d reads", w.wp.pageCalls)
	}
	for _, r := range results {
		if r.Totals["publish"] != 1 || !r.TakenAt.Equal(results[0].TakenAt) {
			t.Errorf("result %+v", r)
		}
	}
}

func TestHealthWithCompanion(t *testing.T) {
	w := newWorld(t, core.Profile{Timezone: "Asia/Kolkata"})
	seen := time.Date(2026, 12, 11, 5, 58, 0, 0, time.UTC)
	w.wp.companion = &core.CompanionSite{Version: "1.0.0", WPVersion: "6.8", WPUpdate: "7.2", PHPVersion: "8.3.1",
		Plugins: []core.SiteComponent{
			{Slug: "zeta/zeta", Name: "Zeta", Version: "1", UpdateKnown: true},
			{Slug: "premium/premium", Name: "Premium SEO", Version: "2.0", Active: true, Update: "2.1", UpdateKnown: true},
			{Slug: "newsdesk/newsdesk", Name: "NewsDesk", Version: "1.0.0", Active: true, UpdateKnown: true},
		},
		Themes:           []core.SiteComponent{{Slug: "tt5", Name: "Twenty Twenty-Five", Version: "1.3", Active: true, Update: "1.6", UpdateKnown: true}},
		UpdatesCheckedAt: new(seen.Add(-6 * time.Hour)),
		Features:         []string{"notes", "lock", "users", "health"}}
	w.wp.users = []core.SiteUser{{ID: 2, DisplayName: "Asha", LastSeen: &seen, Sessions: 1}}
	w.checkOrg(true) // not needed with the plugin

	h := w.site(false)
	if h.Source != "companion" || h.WPVersion != "6.8" || h.WPUpdate != "7.2" || h.PHPVersion != "8.3.1" || !h.UpdatesKnown {
		t.Errorf("health %+v", h)
	}
	if names := []string{h.Plugins[0].Name, h.Plugins[1].Name, h.Plugins[2].Name}; !slices.Equal(names, []string{"NewsDesk", "Premium SEO", "Zeta"}) || h.Plugins[1].Update != "2.1" {
		t.Errorf("plugins %+v", h.Plugins)
	}
	if len(h.Users) != 1 || len(h.Issues) != 0 {
		t.Errorf("users %+v issues %+v", h.Users, h.Issues)
	}
	if n := len(w.org.calls()); n != 0 {
		t.Errorf("asked wordpress.org %d times although the plugin knows", n)
	}
	// Who is signed in is not kept.
	snap, err := w.db.GetSnapshot(t.Context(), "p1", "health")
	if err != nil || strings.Contains(string(snap.Data), "Asha") {
		t.Errorf("stored %s %v", snap.Data, err)
	}
	if again := w.site(false); again.Users != nil || again.PHPVersion != "8.3.1" {
		t.Errorf("stored copy %+v", again)
	}
	users, err := w.svc.Users(t.Context(), "p1")
	if err != nil || len(users) != 1 {
		t.Errorf("users %v %v", users, err)
	}

	// An account the plugin does not show software or users to, as an editor.
	w.wp.companion = &core.CompanionSite{Version: "1.0.0", Features: []string{"notes", "lock"}}
	w.wp.themes = []core.SiteComponent{{Slug: "tt5", Name: "TT5", Version: "1.3", Active: true}, {Slug: "tt4", Name: "TT4", Version: "1.7"}}
	if _, err := w.db.PatchProfile(t.Context(), "p1", func(p *core.Profile) error { p.WPVersion = "6.8"; return nil }); err != nil {
		t.Fatal(err)
	}
	h = w.site(true)
	if h.Source != "companion" || h.Plugins != nil || len(h.Themes) != 1 || h.Users != nil || h.WPVersion != "6.8" || h.WPUpdate != "7.2" {
		t.Errorf("health %+v", h)
	}
	if issueTitled(h.Issues, "Plugins and themes need an administrator account") == nil || issueTitled(h.Issues, "Your account may not see who is signed in") == nil ||
		issueTitled(h.Issues, "Some updates are not known") == nil { // TT5 is not on the pretend wordpress.org
		t.Errorf("issues %+v", h.Issues)
	}
	w.checkOrg(false)
	if h = w.site(true); h.UpdatesKnown || h.WPUpdate != "" {
		t.Errorf("updates claimed: %+v", h)
	}
	w.wp.companion.Features = []string{"users"}
	w.wp.usersErr = notPermitted()
	if h = w.site(true); issueTitled(h.Issues, "Your account may not see who is signed in") == nil {
		t.Errorf("issues %+v", h.Issues)
	}
}

func TestHealthWithoutCompanion(t *testing.T) {
	plugins := []core.SiteComponent{
		{Slug: "akismet/akismet", Name: "Akismet", Version: "5.5"},
		{Slug: "hello-dolly/hello", Name: "Hello Dolly", Version: "1.7.2", Active: true},
		{Slug: "gold/gold", Name: "Gold Paywall", Version: "3.0", Active: true},
	}
	themes := []core.SiteComponent{{Slug: "twentytwentyfive", Name: "TT5", Version: "1.3", Active: true, Author: "the WordPress team"},
		{Slug: "twentytwentyfour", Name: "TT4", Version: "1.7", Author: "The WordPress  Team"}}

	t.Run("admin, wordpress.org off", func(t *testing.T) {
		w := newWorld(t, core.Profile{WPVersion: "6.8"})
		w.wp.admin, w.wp.version, w.wp.plugins, w.wp.themes = true, "6.8", plugins, themes
		h := w.site(false)
		if h.Source != "rest" || h.UpdatesKnown || h.WPUpdate != "" || h.PHPVersion != "" || h.Users != nil || len(h.Plugins) != 3 || !h.Plugins[0].Active {
			t.Errorf("health %+v", h)
		}
		for _, p := range h.Plugins {
			if p.Update != "" {
				t.Errorf("an update was claimed without checking: %+v", p)
			}
		}
		if issueTitled(h.Issues, "Updates are not checked") == nil || issueTitled(h.Issues, "Who is signed in needs the NewsDesk plugin") == nil {
			t.Errorf("issues %+v", h.Issues)
		}
		if n := len(w.org.calls()); n != 0 {
			t.Errorf("wordpress.org was asked %d times with the setting off", n)
		}
	})

	t.Run("admin, wordpress.org on", func(t *testing.T) {
		w := newWorld(t, core.Profile{})
		w.wp.admin, w.wp.version, w.wp.plugins, w.wp.themes = true, "6.8", plugins, themes
		w.checkOrg(true)
		h := w.site(false)
		if h.WPUpdate != "7.2" || h.UpdatesKnown {
			t.Errorf("health %+v", h)
		}
		up := map[string]string{}
		for _, p := range slices.Concat(h.Plugins, h.Themes) {
			up[p.Slug] = p.Update
		}
		if up["akismet/akismet"] != "5.7.2" || up["hello-dolly/hello"] != "" || up["twentytwentyfive"] != "1.6" || up["twentytwentyfour"] != "" {
			t.Errorf("updates %v", up)
		}
		i := issueTitled(h.Issues, "Some updates are not known")
		if i == nil || !strings.Contains(i.Detail, "Gold Paywall") || strings.Contains(i.Detail, "Akismet") {
			t.Errorf("issues %+v", h.Issues)
		}
		// Only file names and versions leave the computer.
		calls := slices.DeleteFunc(w.org.calls(), func(c orgRequest) bool { return strings.HasPrefix(c.path, "/themes/info/") })
		if len(calls) != 3 {
			t.Fatalf("calls %+v", calls)
		}
		for _, c := range calls {
			if strings.Contains(c.path+fmt.Sprint(c.form), "news.test") || !strings.HasPrefix(c.ua, "NewsDesk/") {
				t.Errorf("sent %+v", c)
			}
		}
		if calls[0].path != "/core/version-check/1.7/?version=6.8" {
			t.Errorf("core check %s", calls[0].path)
		}
		var sent map[string]map[string]map[string]string
		json.Unmarshal([]byte(calls[1].form.Get("plugins")), &sent)
		if fmt.Sprint(sent["plugins"]) != "map[akismet/akismet.php:map[Version:5.5] gold/gold.php:map[Version:3.0] hello-dolly/hello.php:map[Version:1.7.2]]" {
			t.Errorf("plugins sent %v", calls[1].form)
		}

		// Everything known: updates can be trusted.
		w.wp.plugins = plugins[:2]
		if h = w.site(true); !h.UpdatesKnown || issueTitled(h.Issues, "Some updates are not known") != nil {
			t.Errorf("all known: %+v", h)
		}
		// wordpress.org down: unknown, and said so.
		w.org.mu.Lock()
		w.org.broken = true
		w.org.mu.Unlock()
		if h = w.site(true); h.UpdatesKnown || issueTitled(h.Issues, "wordpress.org did not answer") == nil {
			t.Errorf("org down: %+v", h)
		}
	})

	t.Run("editor", func(t *testing.T) {
		w := newWorld(t, core.Profile{WPVersion: "6.8"})
		w.wp.plugins, w.wp.themes = plugins, themes
		w.checkOrg(true)
		h := w.site(false)
		if h.Plugins != nil || len(h.Themes) != 1 || !h.Themes[0].Active || h.WPVersion != "6.8" || h.WPUpdate != "7.2" {
			t.Errorf("health %+v", h)
		}
		if i := issueTitled(h.Issues, "Plugins and themes need an administrator account"); i == nil || i.Severity != "warning" {
			t.Errorf("issues %+v", h.Issues)
		}
	})

	t.Run("version unknown", func(t *testing.T) {
		w := newWorld(t, core.Profile{})
		w.checkOrg(true)
		h := w.site(false)
		if h.WPVersion != "" || h.UpdatesKnown || issueTitled(h.Issues, "WordPress version not known") == nil {
			t.Errorf("health %+v", h)
		}
		for _, c := range w.org.calls() {
			if strings.HasPrefix(c.path, "/core/") {
				t.Errorf("asked about an unknown version: %s", c.path)
			}
		}
	})

	t.Run("users", func(t *testing.T) {
		w := newWorld(t, core.Profile{})
		if _, err := w.svc.Users(t.Context(), "p1"); !hasCode(err, core.IssueNoCompanion) {
			t.Errorf("users without the plugin: %v", err)
		}
	})
}

func TestHealthIsReadAgainAfterAnHour(t *testing.T) {
	w := newWorld(t, core.Profile{})
	w.site(false)
	w.advance(59 * time.Minute)
	w.site(false)
	if w.wp.siteCalls != 1 {
		t.Errorf("read %d times within the hour", w.wp.siteCalls)
	}
	w.advance(2 * time.Minute)
	w.site(false)
	if w.wp.siteCalls != 2 {
		t.Errorf("not read again after an hour")
	}
	w.setOffline(true)
	w.advance(5 * time.Hour)
	if h := w.site(true); h.Source != "rest" || h.Issues[0].Code != core.IssueUnreachable {
		t.Errorf("offline: %+v", h)
	}
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"7.2", "6.8", true}, {"6.10", "6.9", true}, {"6.9", "6.10", false}, {"6.8.1", "6.8", true}, {"6.8", "6.8.0", false},
		{"7.2", "7.2-RC1", true}, {"7.2-RC1", "7.2", false}, {"", "1", false}, {"1.0", "", false},
	} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

// WordPress's "no update" means "up to date" only when it checked lately: hosts
// that block wordpress.org leave the stored update data empty or old.
func TestCompanionUpdatesOnlyKnownWhenChecked(t *testing.T) {
	for _, tc := range []struct {
		name    string
		checked *time.Time
		known   bool
	}{
		{"never", nil, false},
		{"a week ago", new(time.Date(2026, 12, 4, 6, 0, 0, 0, time.UTC)), false},
		{"this morning", new(time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t, core.Profile{Timezone: "Asia/Kolkata"})
			w.wp.companion = &core.CompanionSite{Version: "1.0.0", WPVersion: "7.2", Plugins: []core.SiteComponent{{Slug: "a/a", Name: "A", Version: "1", UpdateKnown: tc.checked != nil}},
				Themes: []core.SiteComponent{}, UpdatesCheckedAt: tc.checked, Features: []string{"health"}}
			h := w.site(true)
			flagged := slices.ContainsFunc(h.Issues, func(i core.Issue) bool { return i.Title == "Updates are not known" })
			if h.UpdatesKnown != tc.known || flagged == tc.known {
				t.Fatalf("known %v, issues %+v", h.UpdatesKnown, h.Issues)
			}
		})
	}
}
