package wp

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestPostFacts(t *testing.T) {
	var q url.Values
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		w.Header().Set("X-WP-Total", "131")
		switch {
		case q.Get("page") == "9":
			answer(400, `{"code":"rest_post_invalid_page_number","message":"x"}`)(w, r)
		case q.Get("status") == "private":
			answer(400, `{"code":"rest_invalid_param","message":"Invalid parameter(s): status","data":{"status":400,"params":{"status":"Status is forbidden."},
				"details":{"status":{"code":"rest_forbidden_status","message":"Status is forbidden.","data":{"status":403}}}}}`)(w, r)
		default:
			answer(200, `[{"id":5,"date_gmt":"2026-12-10T18:29:59","author":3,"categories":[4,9],"status":"publish"},
				{"id":4,"date_gmt":null,"author":2,"categories":[],"status":"publish"}]`)(w, r)
		}
	}})
	after := time.Date(2026, 12, 3, 18, 30, 0, 0, time.UTC)
	facts, total, err := c.PostFacts(t.Context(), cred, core.FactsQuery{After: after, Before: after.AddDate(0, 0, 7).In(time.FixedZone("IST", 19800)), Page: 2, PerPage: 50})
	want := []core.PostFact{
		{ID: 5, Status: "publish", Date: time.Date(2026, 12, 10, 18, 29, 59, 0, time.UTC), AuthorID: 3, Categories: []int64{4, 9}},
		{ID: 4, Status: "publish", AuthorID: 2, Categories: []int64{}},
	}
	if err != nil || total != 131 || len(facts) != 2 || facts[0].Date != want[0].Date || !slices.Equal(facts[0].Categories, want[0].Categories) || facts[1].AuthorID != 2 || !facts[1].Date.IsZero() {
		t.Fatalf("got %+v %d %v", facts, total, err)
	}
	for k, v := range map[string]string{"status": "publish", "after": "2026-12-03T18:30:00Z", "before": "2026-12-10T18:30:00Z", "page": "2",
		"per_page": "50", "orderby": "date", "order": "desc", "_fields": "id,date_gmt,author,categories,status", "context": ""} {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}

	_, total, err = c.PostFacts(t.Context(), cred, core.FactsQuery{Statuses: []string{"draft", "future"}, PerPage: 1})
	if err != nil || total != 131 || q.Get("status") != "draft,future" || q.Get("per_page") != "1" || q.Has("after") {
		t.Errorf("total only: %d %v %v", total, err, q)
	}
	if facts, total, err = c.PostFacts(t.Context(), cred, core.FactsQuery{Page: 9}); err != nil || len(facts) != 0 || total != 131 {
		t.Errorf("past the end: %v %d %v", facts, total, err)
	}
	_, _, err = c.PostFacts(t.Context(), cred, core.FactsQuery{Statuses: []string{"private"}, PerPage: 1})
	wantIssueCode(t, err, core.IssueNotPermitted)
}

func TestPluginsAndThemes(t *testing.T) {
	admin := true
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/wp-json/wp/v2/plugins" && admin:
			answer(200, `[{"plugin":"akismet/akismet","name":"Akismet &amp; Co","version":"5.5","status":"active"},
				{"plugin":"hello","name":"","version":"1.7.2","status":"inactive"},
				{"plugin":"net/net","name":"Network","version":"1","status":"network-active"}]`)(w, r)
		case r.URL.Path == "/wp-json/wp/v2/plugins":
			answer(403, `{"code":"rest_cannot_view_plugins","message":"Sorry, you are not allowed to manage plugins for this site.","data":{"status":403}}`)(w, r)
		case r.URL.Path == "/wp-json/wp/v2/themes" && (admin || q.Get("status") == "active"):
			answer(200, `[{"stylesheet":"ipsum","version":"1.0","name":{"raw":"Ipsum","rendered":"Ipsum"},"status":"active"}`+
				map[bool]string{true: `,{"stylesheet":"tt5","version":"1.6","name":{"rendered":"Twenty &#8211; Five"},"status":"inactive"}`}[admin]+`]`)(w, r)
		case r.URL.Path == "/wp-json/wp/v2/themes":
			answer(403, `{"code":"rest_cannot_view_themes","message":"Sorry, you are not allowed to view themes.","data":{"status":403}}`)(w, r)
		default:
			answer(503, "down")(w, r)
		}
	}})
	plugins, err := c.ListPlugins(t.Context(), cred)
	want := []core.SiteComponent{
		{Slug: "akismet/akismet", Name: "Akismet & Co", Version: "5.5", Active: true},
		{Slug: "hello", Name: "hello", Version: "1.7.2"},
		{Slug: "net/net", Name: "Network", Version: "1", Active: true},
	}
	if err != nil || !slices.Equal(plugins, want) {
		t.Errorf("plugins: %+v %v", plugins, err)
	}
	themes, err := c.ListThemes(t.Context(), cred)
	if err != nil || !slices.Equal(themes, []core.SiteComponent{{Slug: "ipsum", Name: "Ipsum", Version: "1.0", Active: true}, {Slug: "tt5", Name: "Twenty – Five", Version: "1.6"}}) {
		t.Errorf("themes: %+v %v", themes, err)
	}

	admin = false
	_, err = c.ListPlugins(t.Context(), cred)
	if i := wantIssueCode(t, err, core.IssueNotPermitted); i.Severity != "warning" {
		t.Errorf("issue %+v", i)
	}
	if themes, err = c.ListThemes(t.Context(), cred); err != nil || len(themes) != 1 || !themes[0].Active {
		t.Errorf("only the active theme: %+v %v", themes, err)
	}
}

func TestStatsOfflineIsNotAPermissionProblem(t *testing.T) {
	c := clientFor(web{"https://example.com": answer(503, "<html>maintenance</html>")})
	if _, err := c.ListPlugins(t.Context(), cred); !errors.Is(err, core.ErrOffline) {
		t.Errorf("plugins: %v", err)
	}
	if _, _, err := c.PostFacts(t.Context(), cred, core.FactsQuery{}); !errors.Is(err, core.ErrOffline) {
		t.Errorf("facts: %v", err)
	}
	c = clientFor(web{})
	if _, err := c.ListThemes(t.Context(), cred); !errors.Is(err, core.ErrOffline) {
		t.Errorf("themes: %v", err)
	}
	// A firewall's block page is not WordPress refusing a permission.
	c = clientFor(web{"https://example.com": answer(403, "<html>Wordfence blocked this</html>")})
	if _, err := c.ListPlugins(t.Context(), cred); issueCodeOf(err) != core.IssueRESTBlocked {
		t.Errorf("firewall: %v", err)
	}
}

func issueCodeOf(err error) string {
	if e, ok := errors.AsType[*core.IssueError](err); ok {
		return e.Issue.Code
	}
	return ""
}

func wantIssueCode(t *testing.T, err error, code string) core.Issue {
	t.Helper()
	e, ok := errors.AsType[*core.IssueError](err)
	if !ok || e.Issue.Code != code {
		t.Fatalf("got %v, want issue %s", err, code)
	}
	return e.Issue
}
