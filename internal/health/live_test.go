package health

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
	"newsdesk/internal/wp"
)

// Live tests compare with wp-cli on the Docker sites from test/e2e. They only
// read: nothing on the sites is changed.

type liveSite struct {
	URL          string            `json:"url"`
	AppPasswords map[string]string `json:"appPasswords"`
}

var liveTools = map[string]string{"wp72": "newsdesk-e2e-tool72", "wp68": "newsdesk-e2e-tool68"}

func onLiveSites(t *testing.T, f func(t *testing.T, name, user string, svc *Service, prof core.Profile, cli func(args ...string) string)) {
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "test", "e2e", ".state", "sites.json"))
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("test sites are not set up; run test/e2e/seed.sh")
	}
	if err != nil {
		t.Fatal(err)
	}
	var sites map[string]liveSite
	if err := json.Unmarshal(raw, &sites); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEWSDESK_HOME", t.TempDir())
	client := wp.New(wp.Options{})
	for name, site := range sites {
		tool := liveTools[name]
		cli := func(args ...string) string {
			out, err := exec.Command("docker", append([]string{"exec", tool, "wp", "--path=/var/www/html"}, args...)...).Output()
			if err != nil {
				t.Skipf("wp-cli on %s: %v", name, err)
			}
			return strings.TrimSpace(string(out))
		}
		for _, user := range []string{"admin", "editor"} {
			t.Run(name+"/"+user, func(t *testing.T) {
				check, err := client.Check(t.Context(), site.URL)
				if err != nil || !check.OK {
					t.Fatalf("check: %v %+v", err, check.Issues)
				}
				cred := core.Credentials{RestURL: check.RestURL, Username: user, AppPassword: site.AppPasswords[user]}
				me, err := client.Me(t.Context(), cred)
				if err != nil {
					t.Fatal(err)
				}
				db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "newsdesk.db"))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { db.Close() })
				prof := core.Profile{ID: "live", SiteURL: check.SiteURL, RestURL: check.RestURL, Timezone: check.Timezone, GMTOffset: check.GMTOffset,
					WPVersion: check.WPVersion, User: me, Status: core.ProfileConnected, CreatedAt: time.Now()}
				if err := db.SaveProfile(t.Context(), prof); err != nil {
					t.Fatal(err)
				}
				secrets := &memSecrets{m: map[string]string{core.ProfileSecret("live"): cred.AppPassword}}
				svc := New(Deps{Store: db, Secrets: secrets, WordPress: client})
				f(t, name, user, svc, prof, cli)
			})
		}
	}
}

func TestLiveStatsMatchWPCLI(t *testing.T) {
	onLiveSites(t, func(t *testing.T, name, user string, svc *Service, prof core.Profile, cli func(...string) string) {
		// wp-cli's view of the site: totals per status and published per day,
		// whose post_date is already in the site's time zone.
		siteView := func(days int) (map[string]int, map[string]int) {
			// One wp-cli call for both: each takes seconds on a loaded computer.
			var rows []struct {
				Status   string `json:"post_status"`
				PostDate string `json:"post_date"`
			}
			list := cli("post", "list", "--post_type=post", "--post_status="+strings.Join(totalStatuses, ","), "--fields=post_status,post_date", "--format=json", "--posts_per_page=-1")
			if err := json.Unmarshal([]byte(list), &rows); err != nil {
				t.Fatal(err)
			}
			totals := map[string]int{}
			for _, status := range totalStatuses {
				totals[status] = 0
			}
			for _, r := range rows {
				totals[r.Status]++
			}
			loc := location(prof)
			y, m, d := time.Now().In(loc).Date()
			first := time.Date(y, m, d-days+1, 12, 0, 0, 0, loc).Format(time.DateOnly)
			last := time.Date(y, m, d, 12, 0, 0, 0, loc).Format(time.DateOnly)
			perDay := map[string]int{}
			for _, r := range rows {
				if day := r.PostDate[:10]; r.Status == core.StatusPublish && day >= first && day <= last {
					perDay[day]++
				}
			}
			return totals, perDay
		}
		for _, days := range []int{7, 90} {
			var st core.SiteStats
			matched := false
			// Other tests may add and remove stories meanwhile, even between two
			// wp-cli readings: a difference counts only when it stays.
			for attempt := range 4 {
				totals, perDay := siteView(days)
				var err error
				if st, err = svc.Stats(t.Context(), "live", days, true); err != nil {
					t.Fatal(err)
				}
				totals2, perDay2 := siteView(days)
				if !maps.Equal(totals, totals2) || !maps.Equal(perDay, perDay2) {
					continue
				}
				got := map[string]int{}
				for _, d := range st.PerDay {
					if d.Count > 0 {
						got[d.Day] = d.Count
					}
				}
				if (!maps.Equal(st.Totals, totals) || !maps.Equal(got, perDay)) && attempt < 3 {
					continue
				}
				matched = true
				if !maps.Equal(st.Totals, totals) {
					t.Errorf("%d days: totals %v, wp-cli %v", days, st.Totals, totals)
				}
				if !maps.Equal(got, perDay) {
					t.Errorf("%d days: per day %v, wp-cli %v", days, got, perDay)
				}
				break
			}
			if !matched {
				t.Skip("the site kept changing")
			}
			sum := func(cs []core.Count) (n int) {
				for _, c := range cs {
					n += c.Count
				}
				return n
			}
			published := 0
			for _, d := range st.PerDay {
				published += d.Count
			}
			// The seeded posts age, so a short window can be empty.
			if len(st.PerDay) != days || st.Partial || sum(st.PerAuthor) != published || (published > 0) != (len(st.PerCategory) > 0) || len(st.Issues) != 0 {
				t.Errorf("%d days: %d days, partial %v, %d by author of %d, issues %+v", days, len(st.PerDay), st.Partial, sum(st.PerAuthor), published, st.Issues)
			}
			for _, c := range append(st.PerAuthor, st.PerCategory...) {
				if strings.HasPrefix(c.Name, "Author ") || strings.HasPrefix(c.Name, "Category ") {
					t.Errorf("no name for %+v", c)
				}
			}
			if published == 0 {
				t.Logf("%s as %s, %d days: totals %v, nothing published", name, user, days, st.Totals)
				continue
			}
			t.Logf("%s as %s, %d days: totals %v, %d published, top author %q, top category %q", name, user, days, st.Totals, published, st.PerAuthor[0].Name, st.PerCategory[0].Name)
		}
	})
}

func TestLiveHealthMatchesWPCLI(t *testing.T) {
	onLiveSites(t, func(t *testing.T, name, user string, svc *Service, prof core.Profile, cli func(...string) string) {
		version := cli("core", "version")
		active := map[string]bool{}
		var plugins []struct{ Name, Status, Version string }
		if err := json.Unmarshal([]byte(cli("plugin", "list", "--format=json")), &plugins); err != nil {
			t.Fatal(err)
		}
		cliVersions := map[string]string{}
		for _, p := range plugins {
			cliVersions[p.Name] = p.Version
			active[p.Name] = p.Status == "active"
		}
		h, err := svc.Site(t.Context(), "live", true)
		if err != nil {
			t.Fatal(err)
		}
		// The NewsDesk plugin may be switched on or off by its own tests meanwhile.
		withPlugin := h.Source == "companion"
		t.Logf("%s as %s: source %s, WordPress %q, PHP %q, %d plugins, %d themes, %d users, updates known %v, issues %v",
			name, user, h.Source, h.WPVersion, h.PHPVersion, len(h.Plugins), len(h.Themes), len(h.Users), h.UpdatesKnown, codes(h.Issues))

		if h.WPVersion != "" && h.WPVersion != version && !strings.HasPrefix(version, h.WPVersion) {
			t.Errorf("WordPress %q, wp-cli %q", h.WPVersion, version)
		}
		switch user {
		case "admin":
			if h.WPVersion == "" && (withPlugin || name == "wp72") {
				t.Error("the version is known to administrators on 6.9 and later, and with the plugin")
			}
			if len(h.Plugins) == 0 {
				t.Fatal("no plugins for an administrator")
			}
			for _, p := range h.Plugins {
				folder, _, _ := strings.Cut(p.Slug, "/")
				if v, ok := cliVersions[folder]; !ok || v != p.Version {
					t.Errorf("plugin %+v, wp-cli %q", p, v)
				}
			}
			if withPlugin && (h.PHPVersion == "" || !h.UpdatesKnown || h.Users == nil) {
				t.Errorf("with the plugin: %+v", h)
			}
		case "editor":
			if h.Plugins != nil || issueTitled(h.Issues, "Plugins and themes need an administrator account") == nil {
				t.Errorf("editor sees plugins %v, issues %+v", h.Plugins, h.Issues)
			}
			if len(h.Themes) != 1 || !h.Themes[0].Active || h.Themes[0].Slug != cli("option", "get", "stylesheet") {
				t.Errorf("active theme %+v", h.Themes)
			}
			if h.Users != nil {
				t.Errorf("an editor sees who is signed in: %v", h.Users)
			}
		}
		if !withPlugin && (h.UpdatesKnown || issueTitled(h.Issues, "Updates are not checked") == nil) {
			t.Errorf("without the plugin and with wordpress.org off, updates must be unknown: %+v", h.Issues)
		}

		users, err := svc.Users(t.Context(), "live")
		switch {
		case err == nil:
			if user != "admin" {
				t.Errorf("%s sees users", user)
			}
			t.Logf("%d accounts signed in", len(users))
		case hasCode(err, core.IssueNoCompanion, core.IssueNotPermitted):
		default:
			t.Errorf("users: %v", err)
		}
	})
}
