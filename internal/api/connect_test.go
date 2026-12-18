package api

import (
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

func (e *env) start(body string) connectionView {
	e.t.Helper()
	var c connectionView
	e.api("POST", "/api/profiles/connect", body, 200, &c)
	if c.State != pending || c.ID == "" || c.AuthorizeURL == "" || c.Check == nil {
		e.t.Fatalf("%+v", c)
	}
	return c
}

func (e *env) get(id string) connectionView {
	e.t.Helper()
	var c connectionView
	e.api("GET", "/api/profiles/connect/"+id, "", 200, &c)
	return c
}

// wpReturns plays the browser coming back from WordPress: cross-site, so without
// the cookie. It checks the redirect and returns the page that follows.
func (e *env) wpReturns(q url.Values) *httptest.ResponseRecorder {
	e.t.Helper()
	cb, err := url.Parse(e.wp.callback)
	if err != nil || cb.Host != testHost || !strings.HasPrefix(cb.Path, "/connect/callback/") {
		e.t.Fatalf("callback %q", e.wp.callback)
	}
	return e.follow(cb.Path + "?" + q.Encode())
}

func (e *env) follow(target string) *httptest.ResponseRecorder {
	e.t.Helper()
	r := newRequest("GET", target, "")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := e.do(r)
	loc := w.Header().Get("Location")
	if w.Code != 303 || !strings.HasPrefix(loc, "/connect/done/") || w.Header().Get("Set-Cookie") != "" {
		e.t.Fatalf("callback: %d %v", w.Code, w.Header())
	}
	page := e.visit(loc, nil)
	if page.Code != 200 {
		e.t.Fatalf("page: %d", page.Code)
	}
	for _, x := range []*httptest.ResponseRecorder{w, page} {
		if x.Header().Get("Referrer-Policy") != "no-referrer" || x.Header().Get("Cache-Control") != "no-store" {
			e.t.Fatalf("headers %v", x.Header())
		}
		for _, secret := range []string{"goodpass", "newpass", "bobpass", "wrongpass"} {
			if strings.Contains(x.Body.String()+loc, secret) {
				e.t.Fatal("password in the answer")
			}
		}
	}
	body := page.Body.String()
	if !strings.Contains(body, `history.replaceState(null, "", "/")`) {
		e.t.Fatal("the page keeps its address")
	}
	// The first tab shows the result, so this page must not open a second one by itself.
	if strings.Contains(body, "location") || strings.Contains(body, "http-equiv") || page.Header().Get("Refresh") != "" {
		e.t.Fatalf("the page moves on by itself: %s", body)
	}
	if !strings.Contains(body, "Return to your NewsDesk tab") || !strings.Contains(body, `<a href="/">`) {
		e.t.Fatalf("the page does not say how to go on: %s", body)
	}
	return page
}

func approval(user, password string) url.Values {
	return url.Values{"site_url": {"https://news.example/wp"}, "user_login": {user}, "password": {password}}
}

func TestConnectAuto(t *testing.T) {
	e := newEnv(t)
	c := e.start(`{"url":"news.example","color":"blue"}`)
	state := strings.TrimPrefix(e.wp.callback, testOrigin+"/connect/callback/")
	if c.Mode != "auto" || len(state) < 20 || strings.Contains(state, c.ID) || strings.Contains(c.ID, state) {
		t.Fatalf("%+v %s", c, e.wp.callback)
	}
	page := e.wpReturns(approval("ann", "good pass"))
	if body := page.Body.String(); !strings.Contains(body, "Daily &lt;News&gt; is connected") || strings.Contains(body, "<News>") {
		t.Fatal(body)
	}

	c = e.get(c.ID)
	if c.State != complete || c.Profile == nil || c.Issue != nil || len(c.Check.Issues) != 0 {
		t.Fatalf("%+v", c)
	}
	p := e.store.profiles[c.Profile.ID]
	if p.Label != "Daily <News>" || p.Color != "blue" || p.User.ID != 7 || p.Status != core.ProfileConnected || p.WPVersion != "7.2" || p.CreatedAt.IsZero() {
		t.Fatalf("%+v", p)
	}
	if e.secrets.m[core.ProfileSecret(p.ID)] != "goodpass" || e.store.settings.ActiveProfileID != p.ID {
		t.Fatalf("%v %+v", e.secrets.m, e.store.settings)
	}

	// Replay: nothing changes and the page explains.
	if body := e.wpReturns(approval("bob", "bobpass")).Body.String(); !strings.Contains(body, "no longer valid") {
		t.Fatal(body)
	}
	if len(e.store.profiles) != 1 || len(e.secrets.m) != 1 || len(e.wp.revoked) != 0 {
		t.Fatal("a replayed callback had an effect")
	}
	e.fail("POST", "/api/profiles/connect/"+c.ID+"/manual", `{"username":"ann","appPassword":"goodpass"}`, 409, "stale")
	for _, s := range []string{state, "goodpass", "good+pass", "password="} {
		if strings.Contains(e.log.String(), s) {
			t.Fatalf("%s in log: %s", s, e.log)
		}
	}
}

func TestCallbackUnknownState(t *testing.T) {
	e := newEnv(t)
	c := e.start(`{"url":"news.example"}`)
	for _, state := range []string{"x", c.ID, "%3Cscript%3Ealert(1)%3C%2Fscript%3E"} {
		body := e.follow("/connect/callback/" + state + "?" + approval("ann", "goodpass").Encode()).Body.String()
		if !strings.Contains(body, "no longer valid") || strings.Contains(body, "alert(1)") {
			t.Fatal(body)
		}
	}
	if len(e.store.profiles) != 0 || e.get(c.ID).State != pending {
		t.Fatal("an unknown state had an effect")
	}

	// Neither HEAD nor preloading spends the state.
	path := strings.TrimPrefix(e.wp.callback, testOrigin) + "?" + approval("ann", "goodpass").Encode()
	e.do(newRequest("HEAD", path, ""))
	r := newRequest("GET", path, "")
	r.Header.Set("Sec-Purpose", "prefetch")
	e.do(r)
	r = newRequest("GET", path, "")
	r.Host = "evil.example"
	wantError(t, e.do(r), 403, "bad_host")
	e.follow(path)
	if e.get(c.ID).State != complete {
		t.Fatal("not completed")
	}
}

func TestCallbackFailures(t *testing.T) {
	with := func(k, v string) url.Values { q := approval("ann", "goodpass"); q.Set(k, v); return q }
	evil := `"><script>alert(1)</script>`
	for name, c := range map[string]struct {
		q           url.Values
		state, code string
		revoked     bool
	}{
		"rejected":             {url.Values{"success": {"false"}}, rejected, "", false},
		"disabled":             {url.Values{"success": {"false"}, "error": {"disabled"}}, failed, core.IssueAppPasswordsOff, false},
		"other site":           {with("site_url", "https://evil.example"), failed, core.IssueDifferentSite, false},
		"look-alike site":      {with("site_url", "https://news.example.evil.example"), failed, core.IssueDifferentSite, false},
		"user info trick":      {with("site_url", "https://news.example@evil.example"), failed, core.IssueDifferentSite, false},
		"other port":           {with("site_url", "https://news.example:8443"), failed, core.IssueDifferentSite, false},
		"sibling on multisite": {with("site_url", "https://news.example/other"), failed, core.IssueDifferentSite, false},
		"no site":              {with("site_url", ""), failed, core.IssueDifferentSite, false},
		"injected site":        {with("site_url", evil), failed, core.IssueDifferentSite, false},
		"no password":          {with("password", ""), failed, core.IssueBadCredentials, false},
		"no user":              {with("user_login", ""), failed, core.IssueBadCredentials, false},
		"wrong password":       {with("password", "wrongpass"), failed, core.IssueBadCredentials, true},
		"injected user":        {with("user_login", evil), failed, core.IssueBadCredentials, true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			conn := e.start(`{"url":"news.example"}`)
			body := e.wpReturns(c.q).Body.String()
			if strings.Contains(body, "alert(1)") || strings.Contains(body, "evil.example") {
				t.Fatal(body)
			}
			got := e.get(conn.ID)
			if want := "declined in WordPress"; c.state == rejected && !strings.Contains(body, want) {
				t.Fatalf("page lacks %q: %s", want, body)
			}
			if c.state == failed && (!strings.Contains(body, got.Issue.Title) || !strings.Contains(body, got.Issue.Detail)) {
				t.Fatalf("page does not explain %+v: %s", got.Issue, body)
			}
			if got.State != c.state || got.Profile != nil || (got.Issue == nil) != (c.code == "") || (c.code != "" && got.Issue.Code != c.code) {
				t.Fatalf("%+v %+v", got, got.Issue)
			}
			if len(e.store.profiles) != 0 || len(e.secrets.m) != 0 || (len(e.wp.revoked) > 0) != c.revoked {
				t.Fatalf("left behind: %v %v %v", e.store.profiles, e.secrets.m, e.wp.revoked)
			}
		})
	}
}

// Issue texts can repeat what a hostile site sent.
func TestDonePageEscapesIssues(t *testing.T) {
	e := newEnv(t)
	e.start(`{"url":"news.example"}`)
	evil := `</title><script>alert(1)</script><img src=x onerror=alert(1)>`
	e.wp.meErr = &core.IssueError{Issue: core.Issue{Code: "x", Title: evil, Detail: evil, Fix: evil}}
	page := e.wpReturns(approval("ann", "goodpass"))
	if body := page.Body.String(); strings.Contains(body, "<script>") || strings.Contains(body, "<img") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatal(body)
	}
	nonces := regexp.MustCompile(`nonce="([^"]+)"`).FindAllStringSubmatch(page.Body.String(), -1)
	csp := page.Header().Get("Content-Security-Policy")
	if len(nonces) != 2 || !strings.Contains(csp, "script-src 'nonce-"+nonces[1][1]+"'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("%v %s", nonces, csp)
	}
	if again := e.visit("/connect/done/unknown", nil).Body.String(); strings.Contains(again, nonces[0][1]) {
		t.Fatal("nonce used twice")
	}
}

func TestConnectManual(t *testing.T) {
	e := newEnv(t)
	e.wp.check.AutoReturn = false
	c := e.start(`{"url":"news.example","label":" My site "}`)
	if c.Mode != "manual" || e.wp.callback != "" {
		t.Fatalf("%+v %q", c, e.wp.callback)
	}
	path := "/api/profiles/connect/" + c.ID + "/manual"
	for _, body := range []string{`{}`, `{"username":" ","appPassword":"x"}`, `{"username":"ann","appPassword":"  "}`} {
		e.fail("POST", path, body, 400, "invalid")
	}
	if err := e.fail("POST", path, `{"username":"bob","appPassword":"wrong pass"}`, 422, core.IssueBadCredentials); err.Issue == nil {
		t.Fatal("no issue")
	}
	e.wp.meErr = core.ErrOffline
	e.fail("POST", path, `{"username":"bob","appPassword":"bobpass"}`, 503, "offline")
	e.wp.meErr = nil
	if e.get(c.ID).State != pending || len(e.wp.revoked) != 0 {
		t.Fatal("must stay pending")
	}

	e.api("POST", path, `{"username":" bob ","appPassword":" b ob`+" "+`pass "}`, 200, &c)
	if c.State != complete || c.Profile.Label != "My site" || e.secrets.m[core.ProfileSecret(c.Profile.ID)] != "bobpass" {
		t.Fatalf("%+v", c)
	}
	if !reflect.DeepEqual(e.sync.syncNow, []string{c.Profile.ID}) {
		t.Fatalf("no first sync: %v", e.sync.syncNow)
	}
	// One wording for what an account cannot do: the WordPress client's.
	if want := wp.AccountIssues(core.RemoteUser{Capabilities: map[string]bool{"edit_posts": true}}); !reflect.DeepEqual(c.Check.Issues, want) ||
		want[0].Code != core.IssueNoUpload || want[0].Severity != "warning" {
		t.Fatalf("bob cannot upload: %+v", c.Check.Issues)
	}
	e.fail("POST", "/api/profiles/connect/none/manual", `{"username":"a","appPassword":"b"}`, 404, "not_found")
}

// A firewall that refuses links with a local address gets the paste flow.
func TestConnectFallsBackWhenTheReturnIsBlocked(t *testing.T) {
	e := newEnv(t)
	c := e.start(`{"url":"news.example"}`)
	if c.Mode != "auto" || c.ReturnBlocked || !strings.Contains(c.AuthorizeURL, "success_url=") || strings.Contains(c.ManualURL, "success_url") || c.ManualURL == "" {
		t.Fatalf("%+v", c)
	}
	if len(e.wp.probed) != 2 || e.wp.probed[0] != c.AuthorizeURL || e.wp.probed[1] != c.ManualURL {
		t.Fatalf("probed %v", e.wp.probed)
	}

	e.wp.blocked = true
	c = e.start(`{"url":"news.example"}`)
	if c.Mode != "manual" || !c.ReturnBlocked || c.AuthorizeURL != c.ManualURL || strings.Contains(c.AuthorizeURL, "success_url") {
		t.Fatalf("%+v", c)
	}
	// The callback of a fallen-back connection is not accepted.
	if body := e.wpReturns(approval("ann", "goodpass")).Body.String(); !strings.Contains(body, "no longer valid") {
		t.Fatal(body)
	}
	e.api("POST", "/api/profiles/connect/"+c.ID+"/manual", `{"username":"ann","appPassword":"goodpass"}`, 200, &c)
	if c.State != complete || !c.ReturnBlocked {
		t.Fatalf("%+v", c)
	}
}

func TestManualConnectionIsNotProbed(t *testing.T) {
	e := newEnv(t)
	e.wp.check.AutoReturn = false
	c := e.start(`{"url":"news.example"}`)
	if c.Mode != "manual" || c.ReturnBlocked || c.AuthorizeURL != c.ManualURL || len(e.wp.probed) != 0 {
		t.Fatalf("%+v %v", c, e.wp.probed)
	}
}

func TestManualWorksInAutoMode(t *testing.T) {
	e := newEnv(t)
	c := e.start(`{"url":"news.example"}`)
	e.api("POST", "/api/profiles/connect/"+c.ID+"/manual", `{"username":"ann","appPassword":"goodpass"}`, 200, &c)
	if c.State != complete || len(c.Check.Issues) != 0 {
		t.Fatalf("%+v", c)
	}
	e.wpReturns(approval("bob", "bobpass")) // the late callback changes nothing
	if len(e.store.profiles) != 1 {
		t.Fatal("second profile")
	}
}

func TestConnectExpiry(t *testing.T) {
	e := newEnv(t)
	c := e.start(`{"url":"news.example"}`)
	e.now = e.now.Add(connectTTL)
	if body := e.wpReturns(approval("ann", "goodpass")).Body.String(); !strings.Contains(body, "no longer valid") {
		t.Fatal(body)
	}
	if e.get(c.ID).State != expired || len(e.store.profiles) != 0 {
		t.Fatal("expired connection was used")
	}
	e.fail("POST", "/api/profiles/connect/"+c.ID+"/manual", `{"username":"ann","appPassword":"goodpass"}`, 409, "stale")
	e.now = e.now.Add(connectTTL + time.Second)
	e.start(`{"url":"news.example"}`)
	e.fail("GET", "/api/profiles/connect/"+c.ID, "", 404, "not_found") // cleaned up
}

func TestCancel(t *testing.T) {
	e := newEnv(t)
	c := e.start(`{"url":"news.example"}`)
	e.api("DELETE", "/api/profiles/connect/"+c.ID, "", 204, nil)
	e.fail("DELETE", "/api/profiles/connect/"+c.ID, "", 404, "not_found")
	e.wpReturns(approval("ann", "goodpass"))
	if len(e.store.profiles) != 0 {
		t.Fatal("cancelled connection was used")
	}

	// Cancelled while WordPress was answering.
	c = e.start(`{"url":"news.example"}`)
	e.wp.onMe = func() { e.api("DELETE", "/api/profiles/connect/"+c.ID, "", 204, nil) }
	e.wpReturns(approval("ann", "goodpass"))
	if len(e.store.profiles) != 0 || len(e.secrets.m) != 0 || len(e.wp.revoked) != 1 {
		t.Fatalf("%v %v %v", e.store.profiles, e.secrets.m, e.wp.revoked)
	}
}

func TestConnectBlocked(t *testing.T) {
	e := newEnv(t)
	for _, body := range []string{`{}`, `{"url":"x","color":"a b"}`, `{"url":"x","label":"` + strings.Repeat("x", 101) + `"}`} {
		e.fail("POST", "/api/profiles/connect", body, 400, "invalid")
	}
	e.fail("POST", "/api/profiles/connect", `{"url":"x","profileId":"none"}`, 404, "not_found")
	e.wp.check.OK = false
	e.fail("POST", "/api/profiles/connect", `{"url":"x"}`, 422, core.IssueNotWordPress)
	e.wp.check.Issues = []core.Issue{{Code: core.IssueOldWordPress, Severity: "warning"}, {Code: core.IssueAppPasswordsOff, Severity: "error", Title: "Off"}}
	if err := e.fail("POST", "/api/profiles/connect", `{"url":"x"}`, 422, core.IssueAppPasswordsOff); err.Issue == nil || err.Message != "Off" {
		t.Fatalf("%+v", err)
	}
	e.wp.checkErr = core.ErrOffline
	e.fail("POST", "/api/profiles/connect", `{"url":"x"}`, 503, "offline")
	e.fail("GET", "/api/profiles/connect/none", "", 404, "not_found")
}

func TestReconnect(t *testing.T) {
	e := newEnv(t)
	old := e.addProfile()
	old.Status = core.ProfileNeedsReconnect
	e.store.profiles["p1"] = old
	c := e.start(`{"url":"www.news.example","profileId":"p1"}`)
	path := "/api/profiles/connect/" + c.ID + "/manual"
	if err := e.fail("POST", path, `{"username":"bob","appPassword":"bobpass"}`, 422, core.IssueDifferentUser); !strings.Contains(err.Message, "ann") || !strings.Contains(err.Message, "bob") {
		t.Fatalf("%+v", err)
	}
	if e.get(c.ID).State != pending || e.secrets.m["profile:p1"] != "goodpass" {
		t.Fatal("refusal changed something")
	}
	e.wpReturns(approval("ann", "newpass"))
	c = e.get(c.ID)
	p := e.store.profiles["p1"]
	if c.State != complete || c.Profile.ID != "p1" || p.Status != core.ProfileConnected || p.Label != "Mine" || p.Color != "red" || !p.CreatedAt.Equal(old.CreatedAt) {
		t.Fatalf("%+v", p)
	}
	if !reflect.DeepEqual(e.sync.syncNow, []string{"p1"}) {
		t.Fatalf("no sync after reconnect: %v", e.sync.syncNow)
	}
	if len(e.store.profiles) != 1 || e.secrets.m["profile:p1"] != "newpass" || len(e.wp.revoked) != 1 || e.wp.revoked[0] != "goodpass" {
		t.Fatalf("%v %v", e.secrets.m, e.wp.revoked)
	}

	// The automatic flow refuses another user too, and removes the password it got.
	c = e.start(`{"url":"news.example","profileId":"p1"}`)
	if body := e.wpReturns(approval("bob", "bobpass")).Body.String(); !strings.Contains(body, "different WordPress user") {
		t.Fatal(body)
	}
	if got := e.get(c.ID); got.State != failed || got.Issue.Code != core.IssueDifferentUser || e.secrets.m["profile:p1"] != "newpass" || e.wp.revoked[1] != "bobpass" {
		t.Fatalf("%+v %v", got, e.wp.revoked)
	}

	e.wp.check.SiteURL = "https://other.example"
	e.fail("POST", "/api/profiles/connect", `{"url":"other.example","profileId":"p1"}`, 422, core.IssueDifferentSite)
}

func TestSameSiteAndUserUpdatesProfile(t *testing.T) {
	e := newEnv(t)
	e.addProfile()
	e.store.settings.ActiveProfileID = "other"
	c := e.start(`{"url":"news.example","label":"Renamed"}`)
	e.wpReturns(approval("ANN", "newpass"))
	if got := e.get(c.ID); got.State != complete || got.Profile.ID != "p1" || got.Profile.Label != "Renamed" || len(e.store.profiles) != 1 {
		t.Fatalf("%+v", got)
	}
	if e.store.settings.ActiveProfileID != "other" {
		t.Fatal("switched the active profile")
	}
	e.start(`{"url":"news.example"}`)
	e.wpReturns(approval("bob", "bobpass"))
	if len(e.store.profiles) != 2 || len(e.secrets.m) != 2 {
		t.Fatal("another user needs another profile")
	}
}

func TestConnectIsAllOrNothing(t *testing.T) {
	for _, existing := range []bool{false, true} {
		for _, broken := range []string{"secret", "profile"} {
			e := newEnv(t)
			want := 0
			if existing {
				e.addProfile()
				want = 1
			}
			c := e.start(`{"url":"news.example"}`)
			if broken == "secret" {
				e.secrets.setErr = errBoom
			} else {
				e.store.saveErr = errBoom
			}
			if body := e.wpReturns(approval("ann", "newpass")).Body.String(); strings.Contains(body, "boom") {
				t.Fatal(body)
			}
			if got := e.get(c.ID); got.State != failed || got.Issue == nil || strings.Contains(got.Issue.Detail, "boom") {
				t.Fatalf("%+v", got)
			}
			if len(e.store.profiles) != want || len(e.secrets.m) != want || (existing && e.secrets.m["profile:p1"] != "goodpass") {
				t.Fatalf("%s: %v %v", broken, e.store.profiles, e.secrets.m)
			}
			if len(e.wp.revoked) != 1 || e.wp.revoked[0] != "newpass" {
				t.Fatalf("unused password left on the site: %v", e.wp.revoked)
			}
		}
	}
}

func TestReconnectAfterLostKey(t *testing.T) {
	e := newEnv(t)
	e.addProfile()
	e.store.profiles["p2"] = core.Profile{ID: "p2", SiteURL: "https://two.example", Status: core.ProfileConnected}
	e.secrets.m["profile:p2"] = "x"
	e.secrets.lost = true
	e.start(`{"url":"news.example","profileId":"p1"}`)
	e.wpReturns(approval("ann", "newpass"))
	if len(e.secrets.m) != 1 || e.secrets.m["profile:p1"] != "newpass" ||
		e.store.profiles["p1"].Status != core.ProfileConnected || e.store.profiles["p2"].Status != core.ProfileNeedsReconnect {
		t.Fatalf("%v %+v", e.secrets.m, e.store.profiles)
	}
}

// Many answers at once must give one profile.
func TestConcurrentFinish(t *testing.T) {
	e := newEnv(t)
	var ids []string
	var callbacks []string
	for range 4 {
		ids = append(ids, e.start(`{"url":"news.example"}`).ID)
		callbacks = append(callbacks, strings.TrimPrefix(e.wp.callback, testOrigin))
	}
	var wg sync.WaitGroup
	for i := range ids {
		for range 3 {
			wg.Go(func() { e.do(newRequest("GET", callbacks[i]+"?"+approval("ann", "goodpass").Encode(), "")) })
			wg.Go(func() {
				e.do(e.apiRequest("POST", "/api/profiles/connect/"+ids[i]+"/manual", `{"username":"ann","appPassword":"newpass"}`))
			})
			wg.Go(func() { e.do(e.apiRequest("GET", "/api/profiles/connect/"+ids[i], "")) })
		}
	}
	wg.Wait()
	if len(e.store.profiles) != 1 || len(e.secrets.m) != 1 {
		t.Fatalf("%d profiles, %d secrets", len(e.store.profiles), len(e.secrets.m))
	}
	for _, id := range ids {
		if c := e.get(id); c.State != complete {
			t.Fatalf("%+v", c)
		}
	}
}
