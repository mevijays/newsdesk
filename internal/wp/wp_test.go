package wp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// web is a pretend internet: handlers by origin, such as "https://example.com".
type web map[string]http.HandlerFunc

func (w web) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	h, ok := w[r.URL.Scheme+"://"+r.URL.Host]
	if !ok {
		return nil, &net.OpError{Op: "dial", Err: &net.DNSError{Name: r.URL.Hostname(), Err: "no such host", IsNotFound: true}}
	}
	rec := httptest.NewRecorder()
	if r.Body == nil {
		r.Body = http.NoBody
	}
	h(rec, r)
	resp := rec.Result()
	resp.Request = r
	return resp, nil
}

func clientFor(w http.RoundTripper) *Client {
	c := New(Options{HTTPClient: &http.Client{Transport: w}, UserAgent: "test"})
	c.retryWait = time.Millisecond
	return c
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func redirect(to string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, status) }
}

// routes serves exact paths; "rest:/x" matches ?rest_route=/x.
func routes(m map[string]http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Path
		if rr := r.URL.Query().Get("rest_route"); rr != "" {
			key = "rest:" + rr
		}
		if h, ok := m[key]; ok {
			h(w, r)
			return
		}
		answer(404, "<html>nothing here</html>")(w, r)
	}
}

const icons = `,"/wp/v2/icons":{}`

func indexJSON(home, extraRoutes string, appPasswords bool) string {
	auth := `[]`
	if appPasswords {
		auth = fmt.Sprintf(`{"application-passwords":{"endpoints":{"authorization":"%s/wp-admin/authorize-application.php"}}}`, home)
	}
	return fmt.Sprintf(`{"name":"News &amp; Views","home":"%s","url":"%s","gmt_offset":"5.5","timezone_string":"","namespaces":["oembed/1.0","wp/v2"],
		"authentication":%s,"routes":{"/wp/v2/posts":{},"/wp/v2/users/(?P<user_id>(?:[\\d]+|me))/application-passwords":{}%s}}`, home, home, auth, extraRoutes)
}

func pageHTML(head string) string {
	return "<!doctype html><html><head>" + head + "</head><body>hello</body></html>"
}

func linkTag(href string) string { return `<link rel='https://api.w.org/' href='` + href + `' />` }

func TestParseSite(t *testing.T) {
	for in, want := range map[string]string{
		"example.com":                                 "https://example.com",
		"  Example.COM/ ":                             "https://example.com",
		"HTTPS://Example.com":                         "https://example.com",
		"http://example.com":                          "https://example.com",
		"http:/example.com":                           "https://example.com",
		"https//example.com":                          "https://example.com",
		"//example.com/a":                             "https://example.com/a",
		"<https://example.com/>":                      "https://example.com",
		"\u200bexample.com\u00a0":                     "https://example.com",
		"example.com.":                                "https://example.com",
		"example.com/wp-admin":                        "https://example.com",
		"example.com/news/wp-admin/post.php?post=3#x": "https://example.com/news",
		"example.com/news/WP-LOGIN.php?redirect_to=x": "https://example.com/news",
		"example.com/wp-json/wp/v2/posts":             "https://example.com",
		"example.com/index.php":                       "https://example.com",
		"example.com/wp-administration":               "https://example.com/wp-administration",
		"example.com/2026/12/story/?utm=1":            "https://example.com/2026/12/story",
		"localhost:8172":                              "https://localhost:8172",
		"me:secret@example.com":                       "",
		"https://me:secret@example.com/":              "https://example.com",
		"writer@example.com":                          "https://example.com",
		"समाचार.example":                              "https://समाचार.example",
		"":                                            "", " ": "", "https://": "", "ftp://example.com": "", "mailto:a@example.com": "", "https://exa%zzmple": "",
	} {
		got := ""
		if u, _, ok := parseSite(in); ok {
			got = u.Scheme + "://" + u.Host + u.Path
		}
		if got != want {
			t.Errorf("parseSite(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEndpoint(t *testing.T) {
	q := url.Values{"slug": {"a&b"}}
	for _, c := range [][3]string{
		{"https://x.com/wp-json/", "wp/v2/posts", "https://x.com/wp-json/wp/v2/posts?slug=a%26b"},
		{"https://x.com/wp-json", "wp/v2/posts", "https://x.com/wp-json/wp/v2/posts?slug=a%26b"},
		{"https://x.com/wp-json/?lang=hi", "wp/v2/posts", "https://x.com/wp-json/wp/v2/posts?slug=a%26b"},
		{"https://x.com/?rest_route=/", "wp/v2/posts", "https://x.com/?rest_route=/wp/v2/posts&slug=a%26b"},
		{"https://x.com/n/index.php?lang=hi&rest_route=%2F", "wp/v2/posts", "https://x.com/n/index.php?rest_route=/wp/v2/posts&slug=a%26b"},
		{"https://u:p@x.com/wp-json/", "", "https://x.com/wp-json/?slug=a%26b"},
	} {
		if got, err := endpoint(c[0], c[1], q); err != nil || got != c[2] {
			t.Errorf("endpoint(%q) = %q, %v; want %q", c[0], got, err, c[2])
		}
	}
	for _, bad := range []string{"", "x.com/wp-json/", "file:///etc"} {
		if _, err := endpoint(bad, "", nil); err == nil {
			t.Errorf("endpoint(%q) accepted", bad)
		}
	}
}

func TestLocalHosts(t *testing.T) {
	for h, want := range map[string]bool{
		"localhost": true, "LOCALHOST.": true, "a.localhost": true, "site.local": true, "site.test": true, "127.0.0.1": true, "127.9.9.9": true, "::1": true,
		"example.com": false, "192.168.1.5": false, "10.0.0.1": false, "local": false, "test": false, "localhost.example.com": false, "mytest": false,
	} {
		if isLocalHost(h) != want {
			t.Errorf("isLocalHost(%q) = %v", h, !want)
		}
	}
}

func TestCheckDiscovery(t *testing.T) {
	const gen = `<meta name="generator" content="WordPress 6.8.3" />`
	index := func(home string) http.HandlerFunc { return answer(200, indexJSON(home, "", true)) }
	for name, c := range map[string]struct {
		typed string
		web   web
		rest  string
		home  string
	}{
		"link header": {"example.com", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"/": func(w http.ResponseWriter, r *http.Request) {
				w.Header().Add("Link", `<https://example.com/x>; rel="alternate", <https://example.com/api/>; rel="https://api.w.org/"`)
				answer(200, pageHTML(gen))(w, r)
			}, "/api/": index("https://example.com")})}, "https://example.com/api/", "https://example.com"},
		"html link, plain permalinks": {"http://example.com", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"/": answer(200, pageHTML(gen+linkTag("https://example.com/index.php?rest_route=/"))), "rest:/": index("https://example.com")})},
			"https://example.com/index.php?rest_route=/", "https://example.com"},
		"no link, wp-json": {"example.com", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"/": answer(200, "hi"), "/wp-json/": index("https://example.com")})}, "https://example.com/wp-json/", "https://example.com"},
		"no link, rest_route": {"example.com", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"rest:/": index("https://example.com")})}, "https://example.com/?rest_route=/", "https://example.com"},
		"folder install, admin link": {"example.com/news/wp-admin/", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"/": answer(200, "a shop"), "/news/": answer(200, pageHTML(linkTag("/news/wp-json/"))), "/news/wp-json/": index("https://example.com/news")})},
			"https://example.com/news/wp-json/", "https://example.com/news"},
		"story link in a folder install": {"example.com/news/2026/story", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"/news/wp-json/": index("https://example.com/news")})}, "https://example.com/news/wp-json/", "https://example.com/news"},
		"moves to www": {"example.com", web{
			"https://example.com": func(w http.ResponseWriter, r *http.Request) {
				redirect("https://www.example.com"+r.URL.Path, 301)(w, r)
			},
			"https://www.example.com": routes(map[string]http.HandlerFunc{"/wp-json/": index("https://www.example.com")})},
			"https://www.example.com/wp-json/", "https://www.example.com"},
		"settings still say http": {"example.com", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"/": answer(200, pageHTML(linkTag("http://example.com/wp-json/"))), "/wp-json/": index("http://example.com")})},
			"https://example.com/wp-json/", "https://example.com"},
		"local site without https": {"news.test", web{"http://news.test": routes(map[string]http.HandlerFunc{"/wp-json/": index("http://news.test")})},
			"http://news.test/wp-json/", "http://news.test"},
		"PHP notice and BOM before the JSON": {"example.com", web{"https://example.com": routes(map[string]http.HandlerFunc{
			"/wp-json/": answer(200, "\xef\xbb\xbf<br />Notice: x in y.php\n"+indexJSON("https://example.com", "", true))})}, "https://example.com/wp-json/", "https://example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := clientFor(c.web).Check(t.Context(), c.typed)
			if err != nil || !got.OK || len(got.Issues) != 0 {
				t.Fatalf("got %+v, %v", got, err)
			}
			if got.RestURL != c.rest || got.SiteURL != c.home || got.AuthorizeURL != c.home+"/wp-admin/authorize-application.php" ||
				got.SiteName != "News & Views" || got.GMTOffset != 5.5 || got.Timezone != "" || got.AutoReturn || got.HasCompanion {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestCheckIssues(t *testing.T) {
	wpPage := answer(200, pageHTML(`<meta name="generator" content="WordPress 6.8.3" />`+linkTag("https://example.com/wp-json/")))
	one := func(h http.HandlerFunc) web { return web{"https://example.com": h} }
	for name, c := range map[string]struct {
		typed string
		web   web
		code  string
		text  string // must appear in the issue
	}{
		"not an address": {"ftp://x", nil, core.IssueUnreachable, "not a web address"},
		"empty":          {"", nil, core.IssueUnreachable, "not a web address"},
		"unknown name":   {"exmaple.com", web{}, core.IssueUnreachable, "spelling"},
		"maintenance":    {"example.com", one(answer(503, "Briefly unavailable")), core.IssueUnreachable, "maintenance"},
		"cloudflare 522": {"example.com", one(answer(522, "cf-error-details")), core.IssueUnreachable, "not available"},
		"rate limited":   {"example.com", one(answer(429, "slow")), core.IssueUnreachable, "slow down"},
		"another system": {"example.com", one(routes(map[string]http.HandlerFunc{"/": answer(200, "<html>shop</html>")})), core.IssueNotWordPress, "folder"},
		"unrelated JSON": {"example.com", one(answer(200, `{"hello":"world"}`)), core.IssueNotWordPress, ""},
		"REST for members only": {"example.com", one(routes(map[string]http.HandlerFunc{"/": wpPage,
			"/wp-json/": answer(401, `{"code":"rest_cannot_access","message":"Only authenticated users can access the REST API."}`)})), core.IssueRESTBlocked, "Only authenticated users"},
		"REST answers 404":     {"example.com", one(routes(map[string]http.HandlerFunc{"/": wpPage})), core.IssueRESTBlocked, "/wp-json/"},
		"wordfence block page": {"example.com", one(answer(503, "Your access has been limited. Generated by Wordfence")), core.IssueRESTBlocked, "Wordfence >"},
		"cloudflare challenge": {"example.com", one(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("cf-mitigated", "challenge")
			answer(403, "Just a moment...")(w, r)
		}), core.IssueRESTBlocked, "Cloudflare"},
		"forbidden": {"example.com", one(answer(403, "Forbidden")), core.IssueRESTBlocked, "refused"},
		"server password": {"example.com", one(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", "Basic")
			answer(401, "no")(w, r)
		}), core.IssueRESTBlocked, "extra password"},
		"only http":               {"example.com", web{"http://example.com": answer(200, "hi")}, core.IssueInsecure, "SSL"},
		"typed http, only http":   {"http://example.com", web{"http://example.com": answer(200, "hi")}, core.IssueInsecure, "SSL"},
		"private network http":    {"http://192.168.1.5", web{"http://192.168.1.5": answer(200, "hi")}, core.IssueInsecure, ""},
		"https goes back to http": {"example.com", web{"https://example.com": redirect("http://example.com/", 301), "http://example.com": answer(200, "hi")}, core.IssueInsecure, ""},
		"passwords disabled": {"example.com", one(routes(map[string]http.HandlerFunc{"/": wpPage,
			"/wp-json/": answer(200, indexJSON("https://example.com", "", false))})), core.IssueAppPasswordsOff, "Disable WordPress application passwords"},
		"passwords disabled on local http": {"http://news.test", web{"http://news.test": routes(map[string]http.HandlerFunc{
			"/wp-json/": answer(200, indexJSON("http://news.test", "", false))})}, core.IssueAppPasswordsOff, "WP_ENVIRONMENT_TYPE"},
		"WordPress 5.5": {"example.com", one(routes(map[string]http.HandlerFunc{"/": answer(200, pageHTML(`<meta name="generator" content="WordPress 5.5.9" />`)),
			"/wp-json/": answer(200, indexJSON("https://example.com", "", false))})), core.IssueOldWordPress, "5.5.9"},
		"WordPress 4.4": {"example.com", one(routes(map[string]http.HandlerFunc{"/": answer(200, pageHTML(`<meta name="generator" content="WordPress 4.4" />`))})), core.IssueOldWordPress, "4.4"},
		"old, version hidden": {"example.com", one(routes(map[string]http.HandlerFunc{
			"/wp-json/": answer(200, `{"name":"x","namespaces":["wp/v2"],"authentication":[],"routes":{"/wp/v2/posts":{}}}`)})), core.IssueOldWordPress, "5.6"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := clientFor(c.web).Check(t.Context(), c.typed)
			if err != nil || got.OK || len(got.Issues) != 1 {
				t.Fatalf("got %+v, %v", got, err)
			}
			i := got.Issues[0]
			if i.Code != c.code || i.Severity != "error" || i.Title == "" || i.Fix == "" || !strings.Contains(i.Title+i.Detail+i.Fix, c.text) {
				t.Errorf("got %+v", i)
			}
		})
	}
}

func TestCheckTLS(t *testing.T) {
	srv := httptest.NewTLSServer(answer(200, "hi"))
	defer srv.Close()
	srv.Config.ErrorLog = nil
	got, err := New(Options{}).Check(t.Context(), srv.URL)
	if err != nil || got.OK || len(got.Issues) != 1 || got.Issues[0].Code != core.IssueTLS {
		t.Errorf("got %+v, %v", got, err)
	}
	// A local plain-http port typed without a scheme.
	plainSrv := httptest.NewServer(nil)
	defer plainSrv.Close()
	plainSrv.Config.Handler = routes(map[string]http.HandlerFunc{"/wp-json/": answer(200, indexJSON(plainSrv.URL, "", true))})
	got, err = New(Options{}).Check(t.Context(), strings.TrimPrefix(plainSrv.URL, "http://"))
	if err != nil || !got.OK || got.RestURL != plainSrv.URL+"/wp-json/" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestCheckCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) { cancel(); answer(200, "x")(w, r) }})
	if _, err := c.Check(ctx, "example.com"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestAutoReturn(t *testing.T) {
	login := func(v string) string {
		return `<link rel='stylesheet' href='https://example.com/wp-admin/load-styles.php?c=0&amp;load=login&amp;ver=` + v + `' />`
	}
	for name, c := range map[string]struct {
		generator, login, routes string
		want                     bool
		version                  string
	}{
		"7.2":                              {"7.2", "", icons, true, "7.2"},
		"7.0":                              {"7.0", "", icons, true, "7.0"},
		"10.1":                             {"10.1", "", icons, true, "10.1"},
		"7.0 beta":                         {"7.0-beta2", "", icons, false, "7.0-beta2"},
		"6.9":                              {"6.9", "", "", false, "6.9"},
		"6.9 with the Gutenberg plugin":    {"6.9.1", "", icons, false, "6.9.1"},
		"false version number":             {"9.9", "", "", false, "9.9"},
		"hidden generator, 7.1":            {"", login("7.1.2"), icons, true, "7.1.2"},
		"hidden generator, 6.9, Gutenberg": {"", login("6.9"), icons, false, "6.9"},
		"everything hidden":                {"", "<html></html>", icons, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			head := ""
			if c.generator != "" {
				head = `<meta name="generator" content="WordPress ` + c.generator + `" />`
			}
			got, err := clientFor(web{"https://example.com": routes(map[string]http.HandlerFunc{
				"/": answer(200, pageHTML(head)), "/wp-login.php": answer(200, c.login), "/wp-json/": answer(200, indexJSON("https://example.com", c.routes, true))})}).Check(t.Context(), "example.com")
			if err != nil || !got.OK || got.AutoReturn != c.want || got.WPVersion != c.version {
				t.Errorf("got %+v, %v", got, err)
			}
		})
	}
}

func TestAuthorizeURL(t *testing.T) {
	c := New(Options{})
	const id = "6f9619ff-8b86-d011-b42d-00c04fc964ff"
	check := core.SiteCheck{AuthorizeURL: "https://example.com/wp-admin/authorize-application.php"}
	got, err := c.AuthorizeURL(check, "News Desk", strings.ToUpper(id), "")
	if err != nil || got != check.AuthorizeURL+"?app_id="+id+"&app_name=News+Desk" {
		t.Errorf("manual: %q, %v", got, err)
	}
	got, err = c.AuthorizeURL(check, "News Desk", id, "http://127.0.0.1:9/cb/s?a=1")
	u, _ := url.Parse(got)
	if q := u.Query(); err != nil || q.Get("success_url") != "http://127.0.0.1:9/cb/s?a=1" || q.Get("reject_url") != "http://127.0.0.1:9/cb/s?a=1&success=false" {
		t.Errorf("callback: %q, %v", got, err)
	}
	for _, bad := range [][3]string{{"x", "not-a-uuid", ""}, {" ", id, ""}, {"x", id, "nonsense"}} {
		if _, err := c.AuthorizeURL(check, bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	_, err = c.AuthorizeURL(core.SiteCheck{}, "x", id, "")
	wantIssue(t, err, core.IssueAppPasswordsOff)
	_, err = c.AuthorizeURL(core.SiteCheck{AuthorizeURL: "http://example.com/a"}, "x", id, "")
	wantIssue(t, err, core.IssueInsecure)
}

var cred = core.Credentials{RestURL: "https://example.com/wp-json/", Username: "asha", AppPassword: "abcd EFGH ijkl MNOP qrst 1234"}

const notLoggedIn = `{"code":"rest_not_logged_in","message":"You are not currently logged in.","data":{"status":401}}`

func TestMe(t *testing.T) {
	for name, c := range map[string]struct {
		body  string
		caps  map[string]bool
		roles []string
	}{
		"booleans": {`{"id":3,"username":"asha","name":"Asha &amp; Co","roles":["editor"],"capabilities":{"edit_posts":true,"x":false},"avatar_urls":{"24":"a","96":"b","48":"c"}}`,
			map[string]bool{"edit_posts": true, "x": false}, []string{"editor"}},
		"numbers and strings": {`{"id":3,"username":"asha","name":"Asha &amp; Co","roles":{"1":"editor"},"capabilities":{"a":1,"b":"1","c":0,"d":"","e":"false","f":null,"g":[]},"avatar_urls":{"96":"b"}}`,
			map[string]bool{"a": true, "b": true, "c": false, "d": false, "e": false, "f": false, "g": false}, []string{"editor"}},
		"missing": {`{"id":3,"name":"Asha &amp; Co","capabilities":[],"avatar_urls":{"96":"b"}}`, map[string]bool{}, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			u, err := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
				user, pass, _ := r.BasicAuth()
				if user != "asha" || pass != "abcdEFGHijklMNOPqrst1234" || r.URL.RequestURI() != "/wp-json/wp/v2/users/me?context=edit" || r.UserAgent() != "test" {
					t.Errorf("request %s as %q", r.URL, user)
				}
				answer(200, c.body)(w, r)
			}}).Me(t.Context(), cred)
			if err != nil || u.ID != 3 || u.Username != "asha" || u.DisplayName != "Asha & Co" || u.AvatarURL != "b" || !slices.Equal(u.Roles, c.roles) || fmt.Sprint(u.Capabilities) != fmt.Sprint(c.caps) {
				t.Errorf("got %+v, %v", u, err)
			}
		})
	}
}

func TestMeErrors(t *testing.T) {
	index := answer(200, indexJSON("https://example.com", "", true))
	const loginOK = `<?xml version="1.0"?><methodResponse><params><name>blogid</name></params></methodResponse>`
	const loginBad = `<?xml version="1.0"?><methodResponse><fault><int>403</int></fault></methodResponse>`
	for name, c := range map[string]struct {
		me, index, xmlrpc http.HandlerFunc
		password          string
		code, text        string
	}{
		"code says so":          {me: answer(401, `{"code":"incorrect_password","message":"<strong>Error</strong>: wrong"}`), code: core.IssueBadCredentials},
		"header stripped":       {me: answer(401, notLoggedIn), index: index, xmlrpc: answer(200, loginOK), code: core.IssueAuthHeaderStripped, text: "Authorization"},
		"wrong password":        {me: answer(401, notLoggedIn), index: index, xmlrpc: answer(200, loginBad), code: core.IssueBadCredentials},
		"cannot tell":           {me: answer(401, notLoggedIn), index: index, xmlrpc: answer(403, "Forbidden"), code: core.IssueAuthHeaderStripped, text: "Either"},
		"XML-RPC off":           {me: answer(401, notLoggedIn), index: index, xmlrpc: answer(200, strings.Replace(loginBad, "403", "405", 1)), code: core.IssueAuthHeaderStripped, text: "Either"},
		"account password":      {me: answer(401, notLoggedIn), index: index, password: "hunter2", code: core.IssueBadCredentials, text: "normal WordPress password"},
		"switched off":          {me: answer(401, notLoggedIn), index: answer(200, indexJSON("https://example.com", "", false)), code: core.IssueAppPasswordsOff, text: "Wordfence"},
		"switched off for user": {me: answer(401, `{"code":"application_passwords_disabled_for_user","message":"x"}`), code: core.IssueAppPasswordsOff},
		"wordfence page":        {me: answer(403, "<html>blocked by Wordfence</html>"), code: core.IssueRESTBlocked, text: "Live Traffic"},
		"some firewall page":    {me: answer(406, "<html>Not Acceptable</html>"), code: core.IssueRESTBlocked},
		"HTML with status 200":  {me: answer(200, "<html>login</html>"), code: core.IssueRESTBlocked},
		"route removed":         {me: answer(404, `{"code":"rest_no_route","message":"No route"}`), code: core.IssueRESTBlocked},
		"plugin says no":        {me: answer(403, `{"code":"itsec_blocked","message":"Go away"}`), code: core.IssueRESTBlocked, text: "Go away"},
		"gateway error":         {me: answer(502, "bad gateway"), code: core.IssueUnreachable},
		"moved to another host": {me: redirect("https://other.com/wp-json/wp/v2/users/me", 301), code: core.IssueRESTBlocked, text: "other.com"},
		"moved to plain http":   {me: redirect("http://example.com/wp-json/wp/v2/users/me", 301), code: core.IssueInsecure},
		"web server password": {me: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", "Basic")
			answer(401, "no")(w, r)
		}, code: core.IssueRESTBlocked, text: "extra password"},
	} {
		t.Run(name, func(t *testing.T) {
			m := map[string]http.HandlerFunc{"/wp-json/wp/v2/users/me": c.me}
			if c.index != nil {
				m["/wp-json/"] = c.index
			}
			asked := false
			m["/xmlrpc.php"] = func(w http.ResponseWriter, r *http.Request) {
				asked = true
				if c.xmlrpc != nil {
					c.xmlrpc(w, r)
				}
			}
			leak := func(w http.ResponseWriter, r *http.Request) { t.Errorf("request to %s", r.URL) }
			cr := cred
			if c.password != "" {
				cr.AppPassword = c.password
			}
			_, err := clientFor(web{"https://example.com": routes(m), "https://other.com": leak, "http://example.com": leak}).Me(t.Context(), cr)
			i := wantIssue(t, err, c.code)
			if !strings.Contains(i.Title+i.Detail+i.Fix, c.text) {
				t.Errorf("wording: %+v", i)
			}
			if asked != (c.xmlrpc != nil) {
				t.Errorf("XML-RPC asked = %v", asked)
			}
			if _, ok := errors.AsType[*APIError](err); !ok {
				t.Errorf("no APIError in %v", err)
			}
			if errors.Is(err, core.ErrOffline) != (c.code == core.IssueUnreachable) {
				t.Errorf("offline is wrong for %v", err)
			}
		})
	}
}

func TestExpiredSignInOnOtherCalls(t *testing.T) {
	c := clientFor(web{"https://example.com": routes(map[string]http.HandlerFunc{"/wp-json/": answer(200, indexJSON("https://example.com", "", true)),
		"/wp-json/wp/v2/posts": answer(400, `{"code":"rest_invalid_param","message":"Invalid parameter(s): status","data":{"status":400,"params":{"status":"Status is forbidden."},"details":{"status":{"code":"rest_forbidden_status","data":{"status":401}}}}}`)})})
	_, _, err := c.ListPosts(t.Context(), cred, core.RemoteQuery{})
	wantIssue(t, err, core.IssueBadCredentials)
}

func TestAccountIssues(t *testing.T) {
	for _, c := range []struct {
		caps map[string]bool
		code string
	}{{nil, core.IssueNoWrite}, {map[string]bool{"edit_posts": true}, core.IssueNoUpload}, {map[string]bool{"edit_posts": true, "upload_files": true}, ""}} {
		got := ""
		for _, i := range AccountIssues(core.RemoteUser{Capabilities: c.caps}) {
			got += i.Code
		}
		if got != c.code {
			t.Errorf("%v: %q", c.caps, got)
		}
	}
}

func TestPlainHTTPRefused(t *testing.T) {
	cr := cred
	cr.RestURL = "http://example.com/wp-json/"
	_, err := clientFor(web{"http://example.com": func(http.ResponseWriter, *http.Request) { t.Error("credentials sent over http") }}).Me(t.Context(), cr)
	wantIssue(t, err, core.IssueInsecure)
}

// TestRedirects checks where the Authorization header may travel.
func TestRedirects(t *testing.T) {
	for _, c := range []struct {
		from, to string
		follow   bool
	}{
		{"https://example.com", "https://example.com/wp-json/x", true},
		{"https://example.com", "https://sub.example.com/x", false},
		{"https://example.com", "https://example.com:8443/x", false},
		{"https://example.com", "http://example.com/x", false},
		{"https://example.com", "https://evil.com/x", false},
		{"https://a.test", "http://a.test/x", false},
		{"http://a.test", "https://a.test/x", true},
		{"http://a.test:81", "https://a.test/x", false},
	} {
		for _, method := range []string{"GET", "POST"} {
			reached := false
			to, _ := url.Parse(c.to)
			target := func(w http.ResponseWriter, r *http.Request) {
				reached = true
				answer(200, `{"id":1,"content":{"raw":""}}`)(w, r)
			}
			w := web{to.Scheme + "://" + to.Host: target}
			w[c.from] = func(rw http.ResponseWriter, r *http.Request) {
				if c.from == to.Scheme+"://"+to.Host && r.URL.Path == to.Path {
					target(rw, r)
					return
				}
				redirect(c.to, 307)(rw, r)
			}
			cr := cred
			cr.RestURL = c.from + "/wp-json/"
			var err error
			if method == "GET" {
				_, err = clientFor(w).GetPost(t.Context(), cr, 1)
			} else {
				_, err = clientFor(w).CreatePost(t.Context(), cr, core.PostWrite{})
			}
			if want := c.follow && method == "GET"; reached != want || (err == nil) != want {
				t.Errorf("%s %s -> %s: reached=%v err=%v", method, c.from, c.to, reached, err)
			}
		}
	}
	loop := clientFor(web{"https://example.com": redirect("/again", 302)})
	if _, err := loop.GetPost(t.Context(), cred, 1); err == nil {
		t.Error("redirect loop accepted")
	}
	if got, err := loop.Check(t.Context(), "example.com"); err != nil || got.OK {
		t.Errorf("redirect loop: %+v, %v", got, err)
	}
}

func TestRetries(t *testing.T) {
	for _, c := range []struct {
		method, after string
		status, calls int
	}{
		{"GET", "", 503, 2}, {"GET", "", 429, 2}, {"GET", "", 502, 2}, {"GET", "", 504, 2}, {"GET", "0", 503, 2},
		{"GET", "3600", 503, 1}, {"GET", "", 500, 1}, {"GET", "", 404, 1}, {"POST", "", 503, 1}, {"POST", "", 429, 1},
	} {
		calls := 0
		cl := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
			calls++
			if c.after != "" {
				w.Header().Set("Retry-After", c.after)
			}
			answer(c.status, "x")(w, r)
		}})
		var err error
		if c.method == "GET" {
			_, err = cl.GetPost(t.Context(), cred, 1)
		} else {
			_, err = cl.CreatePost(t.Context(), cred, core.PostWrite{})
		}
		e, ok := errors.AsType[*APIError](err)
		if calls != c.calls || !ok || e.Status != c.status || errors.Is(err, core.ErrOffline) != retryStatus(c.status) {
			t.Errorf("%+v: %d calls, %v", c, calls, err)
		}
		if c.after == "3600" && e.RetryAfter != time.Hour {
			t.Errorf("RetryAfter = %v", e.RetryAfter)
		}
	}
	calls := 0
	ok := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls == 1 {
			answer(503, "x")(w, r)
			return
		}
		answer(200, `{"id":1,"content":{"raw":"a"}}`)(w, r)
	}})
	if p, err := ok.GetPost(t.Context(), cred, 1); err != nil || p.Content != "a" {
		t.Errorf("second try: %+v, %v", p, err)
	}
	h := http.Header{"Retry-After": {time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)}}
	if d := retryAfter(h); d < 50*time.Second || d > time.Minute {
		t.Errorf("date form: %v", d)
	}
}

func TestOffline(t *testing.T) {
	_, err := clientFor(web{}).GetPost(t.Context(), cred, 1)
	wantIssue(t, err, core.IssueUnreachable)
	if !errors.Is(err, core.ErrOffline) {
		t.Errorf("DNS: %v", err)
	}

	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/2"): // breaks off in the middle
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, `{"id":`)
		case strings.HasSuffix(r.URL.Path, "/3"):
			_, _ = w.Write(bytes.Repeat([]byte(" "), maxJSON+2))
		default:
			<-release
		}
	}))
	defer srv.Close()
	defer close(release)
	cr := cred
	cr.RestURL = srv.URL + "/wp-json/"
	c := New(Options{})
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := c.GetPost(ctx, cr, 1); !errors.Is(err, core.ErrOffline) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("timeout: %v", err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := c.GetPost(ctx, cr, 1); !errors.Is(err, context.Canceled) || errors.Is(err, core.ErrOffline) {
		t.Errorf("cancelled: %v", err)
	}
	if _, err := c.GetPost(t.Context(), cr, 2); !errors.Is(err, core.ErrOffline) {
		t.Errorf("cut off: %v", err)
	}
	if _, err := c.GetPost(t.Context(), cr, 3); err == nil || errors.Is(err, core.ErrOffline) || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too large: %v", err)
	}
}

func TestSecretsStayOutOfErrors(t *testing.T) {
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		_, pass, _ := r.BasicAuth()
		b, _ := json.Marshal(map[string]string{"code": "echo", "message": "got " + r.Header.Get("Authorization") + " " + pass + " " + cred.AppPassword})
		answer(400, string(b))(w, r)
	}})
	_, err := c.GetPost(t.Context(), cred, 1)
	for _, secret := range []string{appPassword(cred), cred.AppPassword, basicToken(cred)} {
		if err == nil || strings.Contains(fmt.Sprintf("%v %+v", err, err), secret) {
			t.Errorf("leaked: %v", err)
		}
	}
	cr := cred
	cr.RestURL = "https://asha:topsecret@nowhere.example/wp-json/"
	if _, err := c.GetPost(t.Context(), cr, 1); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Errorf("leaked: %v", err)
	}
}

func TestErrorKinds(t *testing.T) {
	for _, c := range []struct {
		status   int
		body     string
		notFound bool
		issue    string
	}{
		{404, `{"code":"rest_post_invalid_id","message":"Invalid post ID."}`, true, ""},
		{404, `{"code":"rest_no_route","message":"x"}`, false, core.IssueRESTBlocked},
		{404, "<html>not found</html>", false, core.IssueRESTBlocked},
		{403, `{"code":"rest_cannot_edit","message":"Sorry"}`, false, core.IssueNoWrite},
		{500, `{"code":"internal_server_error","message":"critical"}`, false, ""},
		{500, "oops", false, ""},
		{413, "too large", false, ""},
	} {
		_, err := clientFor(web{"https://example.com": answer(c.status, c.body)}).GetPost(t.Context(), cred, 1)
		e, ok := errors.AsType[*APIError](err)
		if !ok || e.Status != c.status || errors.Is(err, core.ErrNotFound) != c.notFound || errors.Is(err, core.ErrOffline) {
			t.Errorf("%+v: %v", c, err)
		}
		got := ""
		if i, ok := errors.AsType[*core.IssueError](err); ok {
			got = i.Issue.Code
		}
		if got != c.issue {
			t.Errorf("%+v: issue %q", c, got)
		}
	}
	_, err := clientFor(web{"https://example.com": answer(403, `{"code":"rest_cannot_create","message":"Sorry"}`)}).CreatePost(t.Context(), cred, core.PostWrite{})
	wantIssue(t, err, core.IssueNoWrite)
}

func TestPostFields(t *testing.T) {
	var sent map[string]any
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		sent = nil
		_ = json.NewDecoder(r.Body).Decode(&sent)
		answer(200, `{"id":7,"title":{"raw":"T"},"content":{"raw":"<p>"},"excerpt":{"raw":""},"slug":"%e0%a4%9a%e0%a5%81","status":"draft","date_gmt":null,"modified_gmt":"2026-12-10T10:00:00"}`)(w, r)
	}})
	when := time.Date(2026, 12, 24, 9, 30, 0, 0, time.FixedZone("IST", 19800))
	var none []int64
	p, err := c.UpdatePost(t.Context(), cred, 7, core.PostWrite{Title: new("A <b>"), Date: &when, Tags: &none, Categories: &[]int64{2}, Format: new(""), Sticky: new(false), FeaturedMedia: new(int64(0)), Slug: new("\u095b a")})
	want := map[string]any{"title": "A <b>", "date_gmt": "2026-12-24T04:00:00", "tags": []any{}, "categories": []any{2.0}, "format": "standard", "sticky": false, "featured_media": 0.0, "slug": "\u091c\u093c-a"}
	if err != nil || fmt.Sprint(sent) != fmt.Sprint(want) {
		t.Errorf("sent %v, want %v, %v", sent, want, err)
	}
	if !p.Date.IsZero() || !p.Modified.Equal(time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)) || p.Slug != "चु" || p.Content != "<p>" {
		t.Errorf("got %+v", p)
	}
	if _, err := c.UpdatePost(t.Context(), cred, 7, core.PostWrite{Date: &time.Time{}}); err != nil || fmt.Sprint(sent) != "map[date_gmt:<nil>]" {
		t.Errorf("clearing the date sent %v, %v", sent, err)
	}
	if err := c.TrashPost(t.Context(), cred, 7); err == nil {
		t.Error("a delete that the server ignored counts as success")
	}
	if _, err := clientFor(web{"https://example.com": answer(200, `{"id":7,"content":{"rendered":"x"}}`)}).GetPost(t.Context(), cred, 7); err == nil {
		t.Error("a post without its raw text was accepted")
	}
	if err := clientFor(web{"https://example.com": answer(410, `{"code":"rest_already_trashed","message":"x"}`)}).TrashPost(t.Context(), cred, 7); err != nil {
		t.Errorf("already in the trash: %v", err)
	}
}

func TestParseGMT(t *testing.T) {
	for in, zero := range map[string]bool{"": true, "0000-00-00T00:00:00": true, "0000-00-00 00:00:00": true, "junk": true, "2026-01-02T03:04:05": false, "2026-01-02T03:04:05Z": false, "2026-01-02 03:04:05": false} {
		if got := parseGMT(&in); got.IsZero() != zero {
			t.Errorf("parseGMT(%q) = %v", in, got)
		}
	}
	if !parseGMT(nil).IsZero() {
		t.Error("null")
	}
}

func TestDecodeSlug(t *testing.T) {
	for in, want := range map[string]string{"plain-2": "plain-2", "%e0%a4%9a%e0%a5%81-x": "चु-x", "%e0%a4%9a%e0%a5": "च", "%e0%a4%9a%e0%a": "च", "%e0%a4%9a%": "च", "": ""} {
		if got := decodeSlug(in); got != want {
			t.Errorf("decodeSlug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestListPostsQuery(t *testing.T) {
	var q url.Values
	total := "41"
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		if total != "" {
			w.Header().Set("X-WP-Total", total)
		}
		if q.Get("page") == "9" {
			answer(400, `{"code":"rest_post_invalid_page_number","message":"x"}`)(w, r)
			return
		}
		answer(200, `[{"id":1,"content":{"raw":"a"}},{"id":2,"content":{"raw":"b"}}]`)(w, r)
	}})
	cr := cred
	cr.RestURL = "https://example.com/?rest_route=/"
	posts, n, err := c.ListPosts(t.Context(), cr, core.RemoteQuery{Statuses: []string{"draft", "trash"}, Page: 2, PerPage: 2, Slug: "a b", ModifiedAfter: time.Date(2026, 1, 1, 5, 30, 0, 0, time.FixedZone("", 19800))})
	if err != nil || len(posts) != 2 || n != 41 {
		t.Errorf("got %d of %d, %v", len(posts), n, err)
	}
	for k, want := range map[string]string{"rest_route": "/wp/v2/posts", "context": "edit", "status": "draft,trash", "page": "2", "per_page": "2", "slug": "a-b", "modified_after": "2026-01-01T00:00:00Z", "orderby": "modified", "order": "desc"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	total = ""
	if _, n, err = c.ListPosts(t.Context(), cr, core.RemoteQuery{PerPage: 2}); err != nil || n != 3 || q.Get("status") != "any" {
		t.Errorf("without headers: %d, %v, %v", n, q, err)
	}
	total = "41"
	if posts, n, err = c.ListPosts(t.Context(), cr, core.RemoteQuery{Page: 9}); err != nil || len(posts) != 0 || n != 41 {
		t.Errorf("past the end: %d of %d, %v", len(posts), n, err)
	}
}

func TestUpload(t *testing.T) {
	var mu sync.Mutex
	var fields map[string][]string
	var file, name, mime string
	var length int64
	mode := atomic.Value{}
	mode.Store("")
	resumes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/post-process") {
			if resumes++; resumes < 2 {
				answer(500, "memory")(w, r)
				return
			}
			answer(200, `{"id":5,"source_url":"u","slug":"s"}`)(w, r)
			return
		}
		switch mode.Load() {
		case "413":
			answer(413, "<html>too large</html>")(w, r)
			return
		case "resume":
			w.Header().Set("X-WP-Upload-Attachment-ID", "5")
			answer(500, "memory")(w, r)
			return
		}
		length = r.ContentLength
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			answer(400, "{}")(w, r)
			return
		}
		fields = r.MultipartForm.Value
		f, h, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		b, _ := io.ReadAll(f)
		file, name, mime = string(b), h.Filename, h.Header.Get("Content-Type")
		answer(201, `{"id":5,"source_url":"u","slug":"s"}`)(w, r)
	}))
	defer srv.Close()
	cr := cred
	cr.RestURL = srv.URL + "/wp-json/"
	c := New(Options{})
	up := func(m core.MediaUpload) (core.RemoteMedia, error) { return c.UploadMedia(t.Context(), cr, m) }

	m, err := up(core.MediaUpload{FileName: `C:\photos\चुनाव "रैली".jpg`, MIME: "image/jpeg", Size: 5, Body: strings.NewReader("bytes"), AltText: "वैकल्पिक", Caption: "c", Title: "t"})
	if err != nil || m != (core.RemoteMedia{ID: 5, SourceURL: "u", Slug: "s"}) {
		t.Fatalf("got %+v, %v", m, err)
	}
	if file != "bytes" || name != "चुनाव रैली.jpg" || mime != "image/jpeg" || length <= 5 || fields["alt_text"][0] != "वैकल्पिक" || fields["caption"][0] != "c" || fields["title"][0] != "t" || fields["slug"][0] != `चुनाव-"रैली"` {
		t.Errorf("sent %q %q %q %d %v", file, name, mime, length, fields)
	}
	if _, err = up(core.MediaUpload{MIME: "image/png", Body: strings.NewReader("streamed")}); err != nil || file != "streamed" || name != "image.png" || length != -1 {
		t.Errorf("unknown size: %v %q %q %d", err, file, name, length)
	}
	for _, size := range []int64{3, 50} {
		if _, err = up(core.MediaUpload{FileName: "a.png", Size: size, Body: strings.NewReader("changed")}); err == nil || errors.Is(err, core.ErrOffline) || !strings.Contains(err.Error(), "changed") {
			t.Errorf("wrong size %d: %v", size, err)
		}
	}
	if _, err = up(core.MediaUpload{FileName: "a.png", Size: 9, Body: readerFunc(func([]byte) (int, error) { return 0, errors.New("disk") })}); err == nil || errors.Is(err, core.ErrOffline) {
		t.Errorf("disk error: %v", err)
	}
	if _, err = up(core.MediaUpload{}); err == nil {
		t.Error("no body accepted")
	}
	mode.Store("413")
	if _, err = up(core.MediaUpload{FileName: "a.png", Size: 1, Body: strings.NewReader("a")}); err == nil || errors.Is(err, core.ErrOffline) || !strings.Contains(err.Error(), "upload limit") {
		t.Errorf("413: %v", err)
	}
	mode.Store("resume")
	if m, err = up(core.MediaUpload{FileName: "a.png", Size: 1, Body: strings.NewReader("a")}); err != nil || m.ID != 5 || resumes != 2 {
		t.Errorf("resume: %+v after %d, %v", m, resumes, err)
	}
	_, err = clientFor(web{"https://example.com": answer(403, `{"code":"rest_cannot_create","message":"x"}`)}).UploadMedia(t.Context(), cred, core.MediaUpload{FileName: "a.png", Body: strings.NewReader("a")})
	wantIssue(t, err, core.IssueNoUpload)
}

func TestTerms(t *testing.T) {
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-WP-TotalPages", "3")
		p := r.URL.Query().Get("page")
		answer(200, `[{"id":`+p+`,"name":"R&amp;D `+p+`","slug":"%e0%a4%9a","parent":9,"count":2}]`)(w, r)
	}})
	got, err := c.ListTerms(t.Context(), cred, "category")
	if err != nil || len(got) != 3 || got[2] != (core.Term{WPID: 3, Taxonomy: "category", Name: "R&D 3", Slug: "च", ParentID: 9, Count: 2}) {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := c.ListTerms(t.Context(), cred, "genre"); err == nil {
		t.Error("unknown taxonomy accepted")
	}
}

func TestEnsureTag(t *testing.T) {
	for name, c := range map[string]struct {
		tag, found, status string
		made               string
		want               int64
		posts              int
	}{
		"exact beats case":   {"Delhi", `[{"id":1,"name":"DELHI"},{"id":2,"name":"Delhi"}]`, "", "", 2, 0},
		"other case":         {"écoles", `[{"id":1,"name":"Écoles d'art"},{"id":3,"name":"ÉCOLES"}]`, "", "", 3, 0},
		"entities":           {"R&amp;D", `[{"id":4,"name":"R&amp;D"}]`, "", "", 4, 0},
		"one-character za":   {"\u095bila", `[{"id":6,"name":"\u091c\u093cila"}]`, "", "", 6, 0},
		"new":                {"चुनाव", `[{"id":4,"name":"चुनाव 2026"}]`, "201", `{"id":7}`, 7, 1},
		"exists after all":   {"Delhi", `[]`, "400", `{"code":"term_exists","message":"x","data":{"status":400,"term_id":8}}`, 8, 1},
		"exists, no details": {"Delhi", `[]`, "400", `{"code":"term_exists","message":"x"}`, 0, 1},
		"empty":              {" ", `[]`, "", "", 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			posts := 0
			id, err := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					posts++
					status := 201
					if c.status == "400" {
						status = 400
					}
					answer(status, c.made)(w, r)
					return
				}
				answer(200, c.found)(w, r)
			}}).EnsureTag(t.Context(), cred, c.tag)
			if id != c.want || posts != c.posts || (err == nil) != (c.want != 0) {
				t.Errorf("got %d after %d posts, %v", id, posts, err)
			}
		})
	}
}

func TestSiteVersion(t *testing.T) {
	const info, env = "/wp-json/wp-abilities/v1/abilities/core/get-site-info/run", "/wp-json/wp-abilities/v1/abilities/core/get-environment-info/run"
	denied := answer(403, `{"code":"rest_ability_cannot_execute","message":"x"}`)
	for name, c := range map[string]struct {
		info, env http.HandlerFunc
		want      string
		offline   bool
	}{
		"site info":   {answer(200, `{"version":"7.2"}`), nil, "7.2", false},
		"environment": {denied, answer(200, `{"wp_version":"6.9"}`), "6.9", false},
		"denied":      {denied, denied, "", false},
		"absent":      {answer(404, `{"code":"rest_no_route","message":"x"}`), answer(404, `{"code":"rest_no_route","message":"x"}`), "", false},
		"down":        {answer(502, "x"), nil, "", true},
	} {
		m := map[string]http.HandlerFunc{info: c.info}
		if c.env != nil {
			m[env] = c.env
		}
		got, err := clientFor(web{"https://example.com": routes(m)}).SiteVersion(t.Context(), cred)
		if got != c.want || errors.Is(err, core.ErrOffline) != c.offline || (err != nil) != c.offline {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestRevokeSelf(t *testing.T) {
	const id, path = "6f9619ff-8b86-d011-b42d-00c04fc964ff", "/wp-json/wp/v2/users/me/application-passwords/"
	deleted := ""
	c := clientFor(web{"https://example.com": routes(map[string]http.HandlerFunc{
		path + "introspect": answer(200, `{"uuid":"`+id+`"}`),
		path + id: func(w http.ResponseWriter, r *http.Request) {
			deleted = r.Method + r.Header.Get("X-HTTP-Method-Override")
			answer(200, `{"deleted":true}`)(w, r)
		}})})
	if err := c.RevokeSelf(t.Context(), cred); err != nil || deleted != "POSTDELETE" {
		t.Errorf("%q, %v", deleted, err)
	}
	if err := clientFor(web{"https://example.com": answer(200, `{"uuid":"../../posts/1"}`)}).RevokeSelf(t.Context(), cred); err == nil {
		t.Error("odd identifier accepted")
	}
}
