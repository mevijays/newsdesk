package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// apiRoutes are all registered /api routes, with "x" for every wildcard, so that
// a route added without the guard fails TestEveryRouteIsGuarded.
var apiRoutes = func() []string {
	var out []string
	for pattern := range (&server{}).apiRoutes() {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			method, path = "GET", pattern+"unknown"
		}
		out = append(out, method+" "+wildcard.ReplaceAllString(path, "x"))
	}
	slices.Sort(out)
	return out
}()

var wildcard = regexp.MustCompile(`\{[^}]+\}`)

// Routes outside /api and /control, which need neither session nor secret.
var publicRoutes = []string{"GET /launch", "GET /connect/callback/{state}", "GET /connect/done/{id}", "/"}

func TestNoRouteWithoutGuard(t *testing.T) {
	if len(apiRoutes) < 45 {
		t.Fatalf("only %d API routes", len(apiRoutes))
	}
	for pattern := range (&server{}).handlers() {
		_, path, ok := strings.Cut(pattern, " ")
		if !ok {
			path = pattern
		}
		if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/control/") && !slices.Contains(publicRoutes, pattern) {
			t.Errorf("%s is registered without a guard", pattern)
		}
	}
}

func TestEveryRouteIsGuarded(t *testing.T) {
	e := newEnv(t)
	header := func(k, v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set(k, v) } }
	host := func(h string) func(*http.Request) { return func(r *http.Request) { r.Host = h } }
	for _, route := range apiRoutes {
		method, path, _ := strings.Cut(route, " ")
		for name, c := range map[string]struct {
			change func(*http.Request)
			status int
			code   string
		}{
			"rebound host":      {host("evil.example:47615"), 403, "bad_host"},
			"localhost":         {host("localhost:47615"), 403, "bad_host"},
			"other port":        {host("127.0.0.1:1"), 403, "bad_host"},
			"no port":           {host("127.0.0.1"), 403, "bad_host"},
			"empty host":        {host(""), 403, "bad_host"},
			"foreign origin":    {header("Origin", "https://evil.example"), 403, "bad_origin"},
			"null origin":       {header("Origin", "null"), 403, "bad_origin"},
			"localhost origin":  {header("Origin", "http://localhost:47615"), 403, "bad_origin"},
			"https origin":      {header("Origin", "https://"+testHost), 403, "bad_origin"},
			"second origin":     {func(r *http.Request) { r.Header.Add("Origin", "https://evil.example") }, 403, "bad_origin"},
			"other local port":  {func(r *http.Request) { r.Header.Del("Origin"); r.Header.Set("Sec-Fetch-Site", "same-site") }, 403, "bad_origin"},
			"cross-site":        {func(r *http.Request) { r.Header.Del("Origin"); r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403, "bad_origin"},
			"no cookie":         {func(r *http.Request) { r.Header.Del("Cookie") }, 401, "session_required"},
			"wrong cookie":      {header("Cookie", sessionCookie+"=wrong"), 401, "session_required"},
			"empty cookie":      {header("Cookie", sessionCookie+"="), 401, "session_required"},
			"control not valid": {func(r *http.Request) { r.Header.Del("Cookie"); r.Header.Set("Authorization", "Bearer "+testSecret) }, 401, "session_required"},
		} {
			t.Run(route+" "+name, func(t *testing.T) {
				r := e.apiRequest(method, path, "")
				c.change(r)
				wantError(t, e.do(r), c.status, c.code)
			})
		}
		if method != "GET" {
			r := e.apiRequest(method, path, "")
			r.Header.Del("X-NewsDesk")
			wantError(t, e.do(r), 403, "bad_origin")
			r.Header.Set("X-NewsDesk", "0")
			wantError(t, e.do(r), 403, "bad_origin")
		}
	}
	if e.quits != 0 {
		t.Fatal("a refused request stopped the service")
	}
	e.fail("GET", "/api/unknown", "", 404, "not_found")
	e.fail("PUT", "/api/settings", "", 404, "not_found")

	// No preflight is ever granted.
	r := newRequest("OPTIONS", "/api/settings", "")
	r.Header.Set("Origin", "https://evil.example")
	w := e.do(r)
	if w.Code != 403 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("preflight: %d %v", w.Code, w.Header())
	}

	// A GET typed in the address bar has no Origin and must work.
	r = newRequest("GET", "/api/settings", "")
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "planted by another local program"})
	r.AddCookie(e.cookie)
	if w := e.do(r); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
}

func TestPathTricksDoNotBypassGuard(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"//api/bootstrap", "/x/../api/bootstrap", "/%61pi/bootstrap", "/api%2fbootstrap", "/API/bootstrap"} {
		w := e.visit(p, nil)
		if w.Code == 200 || strings.Contains(w.Body.String(), "profiles") {
			t.Errorf("%s: %d %s", p, w.Code, w.Body)
		}
	}
}

func TestStrictJSON(t *testing.T) {
	e := newEnv(t)
	for name, c := range map[string]struct {
		body   string
		status int
	}{
		"unknown field": {`{"url":"x","extra":1}`, 400},
		"two values":    {`{"url":"x"}{}`, 400},
		"trailing text": {`{"url":"x"} x`, 400},
		"not an object": {`null`, 400},
		"array":         {`[]`, 400},
		"wrong type":    {`{"url":1}`, 400},
		"broken":        {`{"url":`, 400},
		"no address":    {`{"url":"  "}`, 400},
		"too large":     {`{"url":"` + strings.Repeat("x", maxBody) + `"}`, 413},
	} {
		t.Run(name, func(t *testing.T) {
			e.t = t
			e.fail("POST", "/api/profiles/check", c.body, c.status, "invalid")
		})
	}
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
		r := e.apiRequest("POST", "/api/profiles/check", `{"url":"x"}`)
		r.Header.Set("Content-Type", ct)
		wantError(t, e.do(r), 415, "invalid")
	}
}

func TestLaunchToken(t *testing.T) {
	e := newEnv(t)
	c := e.cookie
	if c.Name != sessionCookie || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge != 0 {
		t.Fatalf("cookie: %+v", c)
	}
	refused := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != 403 || len(w.Result().Cookies()) != 0 || !strings.Contains(w.Body.String(), "Open NewsDesk again") {
			t.Fatalf("%d %v", w.Code, w.Header())
		}
		if w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("headers %v", w.Header())
		}
	}
	tok := e.token()
	if w := e.visit("/launch?t="+tok, nil); w.Code != 303 || w.Header().Get("Location") != "/" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	refused(e.visit("/launch?t="+tok, nil)) // reused
	if w := e.visit("/launch?t="+tok, e.cookie); w.Code != 303 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("reload with a session: %d", w.Code)
	}
	for _, bad := range []string{"/launch", "/launch?t=", "/launch?t=wrong"} {
		refused(e.visit(bad, nil))
	}

	tok = e.token()
	e.now = e.now.Add(launchTTL)
	refused(e.visit("/launch?t="+tok, nil)) // expired
	e.now = e.now.Add(-time.Second)
	refused(e.visit("/launch?t="+tok, nil)) // and spent by that attempt

	// Preloading and HEAD must not spend it.
	tok = e.token()
	r := newRequest("GET", "/launch?t="+tok, "")
	r.Header.Set("Sec-Purpose", "prefetch;prerender")
	if w := e.do(r); w.Code != 403 || len(w.Result().Cookies()) != 0 {
		t.Fatalf("prefetch: %d", w.Code)
	}
	e.do(newRequest("HEAD", "/launch?t="+tok, ""))
	if w := e.visit("/launch?t="+tok, nil); w.Code != 303 {
		t.Fatalf("after preload: %d", w.Code)
	}

	if strings.Contains(e.log.String(), tok) || strings.Contains(e.log.String(), "t=") {
		t.Fatalf("token in log: %s", e.log)
	}
}

func TestControl(t *testing.T) {
	e := newEnv(t)
	for _, route := range []string{"GET /control/ping", "POST /control/launch-token", "POST /control/quit", "GET /control/x"} {
		method, path, _ := strings.Cut(route, " ")
		for _, auth := range []string{"", "Bearer ", "Bearer wrong", testSecret, "Basic " + testSecret, "Bearer " + testSecret + "x"} {
			r := newRequest(method, path, "")
			r.AddCookie(e.cookie) // a session is not enough
			r.Header.Set("Authorization", auth)
			wantError(t, e.do(r), 403, "bad_origin")
		}
		r := newRequest(method, path, "")
		r.Header.Set("Authorization", "Bearer "+testSecret)
		r.Header.Set("Origin", testOrigin)
		wantError(t, e.do(r), 403, "bad_origin")
		r.Header.Del("Origin")
		r.Host = "localhost:47615"
		wantError(t, e.do(r), 403, "bad_host")
	}
	if w := e.control("GET", "/control/ping"); w.Code != 200 || !strings.Contains(w.Body.String(), `"version":"1.2.3"`) {
		t.Fatalf("ping: %d %s", w.Code, w.Body)
	}
	if e.quits != 0 {
		t.Fatal("quit too early")
	}
	if w := e.control("POST", "/control/quit"); w.Code != 202 || e.quits != 1 {
		t.Fatalf("quit: %d, %d", w.Code, e.quits)
	}
	e.api("POST", "/api/app/quit", "", 202, nil)
	if e.quits != 1 {
		t.Fatal("Quit called twice")
	}
}

func TestUI(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/", "/posts/12", "/index.html", "/.gitkeep", "/profiles/a.b"} {
		w := e.visit(p, e.cookie)
		if w.Code != 200 || w.Body.String() != "<!doctype html>UI" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", p, w.Code, w.Body)
		}
		w = e.visit(p, nil)
		if w.Code != 403 || !strings.Contains(w.Body.String(), "Open NewsDesk again") || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%s without session: %d %s", p, w.Code, w.Body)
		}
	}
	csp := e.visit("/", e.cookie).Header().Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'self';", "style-src 'self' 'unsafe-inline'", "img-src 'self' data: blob: https:", "connect-src 'self';", "frame-ancestors 'none'", "base-uri 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP lacks %s: %s", want, csp)
		}
	}
	w := e.visit("/assets/app-1.js", nil)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Errorf("asset: %d %v", w.Code, w.Header())
	}
	if w := e.visit("/favicon.svg", nil); w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("favicon: %d %v", w.Code, w.Header())
	}
	for _, p := range []string{"/assets/gone.js", "/assets/none", "/gone.png"} {
		if w := e.visit(p, e.cookie); w.Code != 404 || strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
			t.Errorf("%s: %d %v", p, w.Code, w.Header())
		}
	}
	if w := e.do(newRequest("POST", "/", "")); w.Code != 405 {
		t.Errorf("POST /: %d", w.Code)
	}

	// localhost is moved to the real address, and nowhere else.
	r := newRequest("GET", "/posts?x=1", "")
	r.Host = "localhost:47615"
	if w := e.do(r); w.Code != 307 || w.Header().Get("Location") != testOrigin+"/posts?x=1" {
		t.Errorf("localhost: %d %v", w.Code, w.Header())
	}
	r = newRequest("GET", "/", "")
	r.URL.Path, r.Host = "//evil.example/", "localhost:47615"
	if w := e.do(r); !strings.HasPrefix(w.Header().Get("Location"), testOrigin+"/") {
		t.Errorf("open redirect: %v", w.Header())
	}
	r = newRequest("GET", "/", "")
	r.Host = "evil.example"
	wantError(t, e.do(r), 403, "bad_host")
}

func TestPanicAndInternalErrorsDoNotLeak(t *testing.T) {
	e := newEnv(t)
	e.store.panicOn = true
	if msg := e.fail("GET", "/api/profiles", "", 500, "internal").Message; strings.Contains(msg, "secret") {
		t.Fatal(msg)
	}
	if !strings.Contains(e.log.String(), "panic") || strings.Contains(e.log.String(), "secret detail") {
		t.Fatalf("log: %s", e.log)
	}
	e.store.panicOn = false
	e.store.setErr = errBoom
	if msg := e.fail("PATCH", "/api/settings", `{"theme":"dark"}`, 500, "internal").Message; strings.Contains(msg, "boom") {
		t.Fatal(msg)
	}
}

func TestSettings(t *testing.T) {
	e := newEnv(t)
	var got core.Settings
	e.api("GET", "/api/settings", "", 200, &got)
	if got != core.DefaultSettings() {
		t.Fatalf("%+v", got)
	}
	e.api("PATCH", "/api/settings", `{"theme":"dark","missedSchedule":"publish","checkWordPressOrg":true,"startAtLogin":true,"aiBaseUrl":" https://ai.example/v1/ ","aiModel":" m ","autosaveHistoryDays":7,"checkUpdates":false}`, 200, &got)
	want := core.Settings{Theme: "dark", MissedSchedule: "publish", CheckWordPressOrg: true, StartAtLogin: true, AIBaseURL: "https://ai.example/v1", AIModel: "m", AutosaveHistoryDays: 7}
	if got != want || e.store.settings != want {
		t.Fatalf("%+v", got)
	}
	e.api("PATCH", "/api/settings", `{"startAtLogin":true,"aiBaseUrl":"","aiModel":""}`, 200, &got)
	if got.AIBaseURL != "" || got.AIModel != "" || got.Theme != "dark" {
		t.Fatalf("%+v", got)
	}
	if !reflect.DeepEqual(e.login, []bool{true}) {
		t.Fatalf("login item changed without need: %v", e.login)
	}
	e.secrets.m[core.AISecret] = "key"
	e.api("GET", "/api/settings", "", 200, &got)
	if !got.AIKeySet {
		t.Fatal("aiKeySet not derived from the secret")
	}

	before := e.store.settings
	for _, body := range []string{
		`{"theme":"pink"}`, `{"missedSchedule":"x"}`, `{"autosaveHistoryDays":0}`, `{"autosaveHistoryDays":99999}`,
		`{"aiKeySet":false}`, `{"activeProfileId":"x"}`, `{"theme":"light","other":1}`, `{"aiModel":"` + strings.Repeat("x", 201) + `"}`,
	} {
		e.fail("PATCH", "/api/settings", body, 400, "invalid")
	}

	// The setting follows the login item, also when one of the two fails.
	e.loginEr = errBoom
	e.fail("PATCH", "/api/settings", `{"startAtLogin":false}`, 422, "invalid")
	e.loginEr, e.login, e.store.setErr = nil, nil, errBoom
	e.fail("PATCH", "/api/settings", `{"startAtLogin":false}`, 500, "internal")
	if !reflect.DeepEqual(e.login, []bool{false, true}) || e.store.settings != before {
		t.Fatalf("%v %+v", e.login, e.store.settings)
	}
}

func TestAIBaseURL(t *testing.T) {
	e := newEnv(t)
	for _, u := range []string{
		"https://api.example.com/v1", "https://api.example.com:8443", "https://8.8.8.8/v1", "http://localhost:11434/v1", "http://LOCALHOST.:1234",
		"http://127.0.0.1:8080", "http://127.9.9.9", "http://[::1]:8080/v1", "http://10.0.0.5/v1", "http://172.16.0.1", "http://172.31.255.1",
		"http://192.168.1.20:8000/v1", "http://[fd00::1]/v1", "http://mac-mini.local:1234/v1", "http://ai.internal", "http://x.home.arpa", "http://[::ffff:10.0.0.1]",
	} {
		var got core.Settings
		e.api("PATCH", "/api/settings", `{"aiBaseUrl":"`+u+`"}`, 200, &got)
		if got.AIBaseURL != u {
			t.Errorf("%s stored as %s", u, got.AIBaseURL)
		}
	}
	e.store.settings.AIBaseURL = "https://kept.example"
	for _, u := range []string{
		"api.example.com/v1", "ftp://host", "file:///etc/passwd", "javascript:alert(1)", "//host/v1", "https://", "https:///v1", "https:host", "http://:8080",
		"https://user:pw@host/v1", "https://user@host", "https://@host", "https://host/v1?key=1", "https://host/v1?", "https://host/v1#x", "https://host/v1#",
		"http://api.example.com/v1", "http://8.8.8.8", "http://172.32.0.1", "http://192.169.0.1", "http://169.254.169.254", "http://0.0.0.0:80", "http://[2001:db8::1]",
		"http://localhost.example.com", "http://127.0.0.1.example.com", "http://notlocalhost", "http://evillocal", "http://gpu-box:8000", "http://2130706433", "http://[::ffff:8.8.8.8]",
		"https://host:0", "https://host:99999", "https://host:x", "https://ho st/v1", "https://host/" + strings.Repeat("x", 500),
	} {
		e.fail("PATCH", "/api/settings", `{"aiBaseUrl":"`+u+`"}`, 400, "invalid")
	}
	if e.store.settings.AIBaseURL != "https://kept.example" {
		t.Fatal("a refused address was stored")
	}
}

func TestBootstrapAndProfiles(t *testing.T) {
	e := newEnv(t)
	if b := e.do(e.apiRequest("GET", "/api/bootstrap", "")).Body.String(); !strings.Contains(b, `"profiles":[]`) || !strings.Contains(b, `"version":"1.2.3"`) {
		t.Fatal(b)
	}
	e.addProfile()
	b := e.do(e.apiRequest("GET", "/api/profiles", "")).Body.String()
	if !strings.HasPrefix(b, `{"items":[{"id":"p1"`) || !strings.Contains(b, `"roles":[],"capabilities":{}`) || strings.Contains(b, "goodpass") {
		t.Fatal(b)
	}

	var p core.Profile
	e.api("PATCH", "/api/profiles/p1", `{"label":"  New  "}`, 200, &p)
	if p.Label != "New" || p.Color != "red" {
		t.Fatalf("%+v", p)
	}
	for _, body := range []string{`{"label":" "}`, `{"label":"` + strings.Repeat("x", 101) + `"}`, `{"color":"red;background:url(x)"}`, `{"siteUrl":"https://evil.example"}`} {
		e.fail("PATCH", "/api/profiles/p1", body, 400, "invalid")
	}
	e.fail("PATCH", "/api/profiles/none", `{"label":"x"}`, 404, "not_found")

	// Activating must not touch the network.
	e.wp.checkErr, e.wp.meErr = core.ErrOffline, core.ErrOffline
	e.api("POST", "/api/profiles/p1/activate", "", 200, &p)
	if e.store.settings.ActiveProfileID != "p1" || p.LastUsedAt == nil || !p.LastUsedAt.Equal(e.now) {
		t.Fatalf("%+v", p)
	}
	e.fail("POST", "/api/profiles/none/activate", "", 404, "not_found")
}

func TestCheckSite(t *testing.T) {
	e := newEnv(t)
	if b := e.do(e.apiRequest("POST", "/api/profiles/check", `{"url":"news.example"}`)); b.Code != 200 || !strings.Contains(b.Body.String(), `"issues":[]`) {
		t.Fatal(b.Body)
	}
	e.wp.check = core.SiteCheck{Issues: []core.Issue{{Code: core.IssueTLS, Severity: "error"}}}
	var c core.SiteCheck
	e.api("POST", "/api/profiles/check", `{"url":"news.example"}`, 200, &c)
	if c.OK || len(c.Issues) != 1 {
		t.Fatalf("%+v", c)
	}
	e.wp.checkErr = core.ErrOffline
	e.fail("POST", "/api/profiles/check", `{"url":"news.example"}`, 503, "offline")
}

func TestDeleteProfile(t *testing.T) {
	e := newEnv(t)
	var out struct{ Revoked bool }

	e.addProfile()
	e.store.settings.ActiveProfileID = "p1"
	e.api("DELETE", "/api/profiles/p1", "", 200, &out)
	if !out.Revoked || len(e.store.profiles) != 0 || len(e.secrets.m) != 0 || e.store.settings.ActiveProfileID != "" || len(e.wp.revoked) != 1 {
		t.Fatalf("%+v %v", out, e.wp.revoked)
	}

	e.addProfile()
	e.wp.revoke = func(ctx context.Context) error {
		if d, ok := ctx.Deadline(); !ok || time.Until(d) > revokeTimeout {
			t.Error("revoking has no short timeout")
		}
		return core.ErrOffline
	}
	e.api("DELETE", "/api/profiles/p1", "", 200, &out)
	if out.Revoked || len(e.store.profiles) != 0 || len(e.secrets.m) != 0 {
		t.Fatalf("%+v", out)
	}

	e.addProfile()
	e.secrets.getErr = errBoom // keychain locked
	e.api("DELETE", "/api/profiles/p1", "", 200, &out)
	if out.Revoked || len(e.store.profiles) != 0 {
		t.Fatalf("%+v", out)
	}
	e.fail("DELETE", "/api/profiles/p1", "", 404, "not_found")
}

func TestRefresh(t *testing.T) {
	e := newEnv(t)
	old := e.addProfile()
	var p core.Profile
	e.api("POST", "/api/profiles/p1/refresh", "", 200, &p)
	if p.SiteName != "Daily <News>" || p.Timezone != "Europe/Paris" || p.WPVersion != "7.2" || !p.User.Capabilities["edit_posts"] || p.Label != "Mine" {
		t.Fatalf("%+v", p)
	}

	same := func(want core.Profile) {
		t.Helper()
		if !reflect.DeepEqual(e.store.profiles["p1"], want) {
			t.Fatalf("changed to %+v", e.store.profiles["p1"])
		}
	}
	e.addProfile()
	e.wp.meErr = &core.IssueError{Issue: core.Issue{Code: core.IssueUnreachable}, Err: core.ErrOffline}
	e.fail("POST", "/api/profiles/p1/refresh", "", 503, "offline")
	same(old)
	e.wp.meErr = nil
	good := e.wp.check
	e.wp.check = core.SiteCheck{Issues: []core.Issue{{Code: core.IssueUnreachable, Severity: "error"}}}
	e.fail("POST", "/api/profiles/p1/refresh", "", 503, "offline")
	same(old)
	e.wp.check = good
	e.wp.meErr = &core.IssueError{Issue: core.Issue{Code: core.IssueRESTBlocked, Title: "Blocked"}}
	e.fail("POST", "/api/profiles/p1/refresh", "", 422, core.IssueRESTBlocked)
	same(old)
	e.wp.meErr = nil

	// A check that points elsewhere must not redirect the stored password.
	e.wp.check.RestURL = "https://evil.example/wp-json/"
	e.api("POST", "/api/profiles/p1/refresh", "", 200, &p)
	if p.RestURL != old.RestURL || p.SiteName != "Old name" {
		t.Fatalf("%+v", p)
	}
	e.wp.check = good

	needs := func(name string) {
		t.Helper()
		e.api("POST", "/api/profiles/p1/refresh", "", 200, &p)
		if p.Status != core.ProfileNeedsReconnect || e.store.profiles["p1"].Status != core.ProfileNeedsReconnect {
			t.Fatalf("%s: %+v", name, p)
		}
		e.addProfile()
	}
	e.secrets.m["profile:p1"] = "revoked"
	needs("refused password")
	delete(e.secrets.m, "profile:p1")
	needs("missing password")
	e.secrets.lost = true
	needs("lost key")
	e.secrets.lost = false
	e.secrets.getErr = errBoom
	e.fail("POST", "/api/profiles/p1/refresh", "", 500, "internal")
	same(old)
	e.secrets.getErr = nil

	// Deleted while the site was answering: it must stay deleted.
	e.wp.onMe = func() { e.store.DeleteProfile(t.Context(), "p1") }
	e.fail("POST", "/api/profiles/p1/refresh", "", 404, "not_found")
	if len(e.store.profiles) != 0 {
		t.Fatal("profile came back")
	}
	e.fail("POST", "/api/profiles/none/refresh", "", 404, "not_found")
}
