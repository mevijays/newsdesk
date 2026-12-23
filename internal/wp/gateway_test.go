package wp

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// codeFor makes the code the plugin shows for a site.
func codeFor(address, secret string) string {
	return codePrefix + "." + base64.RawURLEncoding.EncodeToString([]byte(address+"/")) + "." + secret
}

// fakePlugin answers like the plugin, and checks what it gets as strictly.
type fakePlugin struct {
	t       *testing.T
	srv     *httptest.Server
	key     ed25519.PublicKey
	offset  time.Duration // of the site's clock
	nonces  map[string]bool
	got     []envelope
	file    string
	cut     bool // an upload is expected to break off
	length  []int64
	answer  func(e envelope) (status int, headers map[string]string, body any)
	replace func(w http.ResponseWriter, r *http.Request) bool // a firewall in front
}

func newFakePlugin(t *testing.T) (*fakePlugin, core.Credentials) {
	public, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePlugin{t: t, key: public, nonces: map[string]bool{}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f, core.Credentials{RestURL: f.srv.URL + "/?newsdesk-gateway=/", Username: "ann", AppPassword: pluginSecret("dev1", key)}
}

func (f *fakePlugin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.replace != nil && f.replace(w, r) {
		return
	}
	reply := func(v map[string]any) {
		v["newsdesk"] = 1
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	if r.URL.Path != "/" || !r.URL.Query().Has(gatewayParam) {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		reply(map[string]any{"hello": true, "site": f.srv.URL + "/", "name": "Test", "pairUrl": f.srv.URL + "/wp-admin/admin.php?page=newsdesk"})
		return
	}
	if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
		f.t.Error("the request carries a password or cookie")
	}
	f.length = append(f.length, r.ContentLength)
	var text, signature, sum string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		form, err := r.MultipartReader()
		if err != nil {
			f.t.Fatal(err)
		}
		for {
			p, err := form.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				if !f.cut {
					f.t.Errorf("upload: %v", err)
				}
				return
			}
			b, _ := io.ReadAll(p)
			switch p.FormName() {
			case "file":
				s := sha256.Sum256(b)
				f.file, sum = string(b), hex.EncodeToString(s[:])
			case "envelope":
				text = string(b)
			case "signature":
				signature = string(b)
			}
		}
	} else {
		var in struct{ Envelope, Signature string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			f.t.Error(err)
		}
		text, signature = in.Envelope, in.Signature
	}
	var e envelope
	if err := json.Unmarshal([]byte(text), &e); err != nil {
		f.t.Errorf("envelope %q: %v", text, err)
	}
	now := time.Now().Add(f.offset)
	if now.Sub(time.Unix(e.Time, 0)).Abs() > 5*time.Minute {
		reply(map[string]any{"error": "clock", "message": "clock", "time": now.Unix()})
		return
	}
	key := f.key
	if e.Op == "pair" {
		raw, _ := base64.StdEncoding.DecodeString(e.Key)
		key = raw
	}
	sig, _ := base64.StdEncoding.DecodeString(signature)
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte("newsdesk-gateway-1\n"+text), sig) {
		f.t.Error("bad signature")
	}
	if len(e.Nonce) < 16 || f.nonces[e.Nonce] {
		f.t.Errorf("nonce %q used again", e.Nonce)
	}
	f.nonces[e.Nonce] = true
	if (e.File != nil) != (sum != "") || (e.File != nil && e.File.SHA256 != sum) {
		f.t.Errorf("file hash: %+v, want %s", e.File, sum)
	}
	f.got = append(f.got, e)
	status, headers, body := 200, map[string]string{}, any(map[string]any{})
	if f.answer != nil {
		status, headers, body = f.answer(e)
	}
	if code, ok := body.(gatewayFault); ok {
		reply(map[string]any{"error": string(code), "message": "why"})
		return
	}
	reply(map[string]any{"status": status, "headers": headers, "body": body})
}

type gatewayFault string

func TestGatewayRequest(t *testing.T) {
	f, cred := newFakePlugin(t)
	c := New(Options{})
	f.answer = func(e envelope) (int, map[string]string, any) {
		return 200, map[string]string{"X-WP-Total": "41"}, []map[string]any{{"id": 5}}
	}
	title := "हिन्दी <b>&amp;</b> \u2028 “x”"
	var out []struct{ ID int }
	h, err := c.call(t.Context(), cred, http.MethodPost, "wp/v2/posts", url.Values{"search": {"a&b=c हि"}, "_fields": {"id"}}, map[string]string{"title": title}, &out)
	if err != nil || len(out) != 1 || out[0].ID != 5 || h.Get("X-WP-Total") != "41" {
		t.Fatalf("%v %v %v", out, h, err)
	}
	e := f.got[0]
	q, _ := url.ParseQuery(e.Query)
	var body map[string]string
	_ = json.Unmarshal([]byte(e.Body), &body)
	if e.Op != "request" || e.Device != "dev1" || e.Method != "POST" || e.Route != "/wp/v2/posts" || q.Get("search") != "a&b=c हि" || q.Has(gatewayParam) || body["title"] != title {
		t.Errorf("envelope %+v", e)
	}
	if _, err := c.call(t.Context(), cred, http.MethodDelete, "wp/v2/posts/5", nil, nil, nil); err != nil || f.got[1].Method != "DELETE" || f.got[1].Route != "/wp/v2/posts/5" {
		t.Errorf("delete: %+v %v", f.got[1:], err)
	}
}

func TestGatewayUpload(t *testing.T) {
	f, cred := newFakePlugin(t)
	f.answer = func(e envelope) (int, map[string]string, any) {
		return 201, nil, map[string]any{"id": 9, "source_url": "https://x.example/a.png", "slug": "a"}
	}
	data := strings.Repeat("picture\x00\r\n--", 9000)
	for _, size := range []int64{int64(len(data)), 0} { // 0: not known
		m, err := New(Options{}).UploadMedia(t.Context(), cred, core.MediaUpload{FileName: `दिल्ली "1".png`, MIME: "image/png", AltText: "हिन्दी", Size: size, Body: strings.NewReader(data)})
		if err != nil || m.ID != 9 {
			t.Fatalf("size %d: %+v %v", size, m, err)
		}
		e := f.got[len(f.got)-1]
		if f.file != data || e.File.Name != `दिल्ली "1".png` || e.File.Type != "image/png" || e.Route != "/wp/v2/media" || !strings.Contains(e.Body, "हिन्दी") {
			t.Errorf("envelope %+v, %d bytes", e, len(f.file))
		}
	}
	if f.length[0] <= int64(len(data)) || f.length[1] != -1 {
		t.Errorf("lengths %v", f.length)
	}
	f.cut = true
	// A file that is shorter than announced is a local problem, not one of the site.
	_, err := New(Options{}).UploadMedia(t.Context(), cred, core.MediaUpload{FileName: "a.png", MIME: "image/png", Size: 50, Body: strings.NewReader("short")})
	if err == nil || errors.Is(err, core.ErrOffline) {
		t.Errorf("short file: %v", err)
	}
}

func TestGatewayClock(t *testing.T) {
	f, cred := newFakePlugin(t)
	f.offset = -3 * time.Hour
	c := New(Options{})
	for range 2 {
		if _, err := c.call(t.Context(), cred, http.MethodGet, "wp/v2/posts", nil, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.length) != 3 { // refused, repeated, right at once
		t.Errorf("%d requests", len(f.length))
	}
}

func TestGatewayRefusals(t *testing.T) {
	f, cred := newFakePlugin(t)
	c := New(Options{})
	for code, want := range map[string]struct {
		issue   string
		offline bool
	}{
		"unknown_device": {core.IssueBadCredentials, false},
		"not_allowed":    {core.IssueBadCredentials, false},
		"bad_signature":  {core.IssueRESTBlocked, false},
		"replayed":       {core.IssueUnreachable, true},
		"route":          {core.IssueOldPlugin, false},
		"too_many":       {core.IssueRejected, false},
		"internal":       {core.IssueRejected, false},
	} {
		f.answer = func(envelope) (int, map[string]string, any) { return 0, nil, gatewayFault(code) }
		_, err := c.call(t.Context(), cred, http.MethodPost, "wp/v2/posts", nil, map[string]string{}, nil)
		wantIssue(t, err, want.issue)
		if errors.Is(err, core.ErrOffline) != want.offline {
			t.Errorf("%s: offline = %v", code, !want.offline)
		}
	}
	// WordPress's own refusals look the same as without the plugin.
	f.answer = func(envelope) (int, map[string]string, any) {
		return 403, nil, map[string]any{"code": "rest_cannot_publish", "message": "Sorry"}
	}
	_, err := c.call(t.Context(), cred, http.MethodPost, "wp/v2/posts", nil, map[string]string{}, nil)
	wantIssue(t, err, core.IssueCannotPublish)
}

func TestGatewayBehindAFirewall(t *testing.T) {
	f, cred := newFakePlugin(t)
	c := New(Options{})
	for name, x := range map[string]struct {
		status  int
		header  [2]string
		body    string
		issue   string
		offline bool
	}{
		"block page":  {403, [2]string{"Server", "Caddy"}, "", core.IssueRESTBlocked, false},
		"not found":   {404, [2]string{}, "<h1>Not found</h1>", core.IssueRESTBlocked, false},
		"cloudflare":  {403, [2]string{"Cf-Mitigated", "challenge"}, "<title>Just a moment...</title>", core.IssueRESTBlocked, false},
		"maintenance": {503, [2]string{}, "<h1>Down</h1>", core.IssueUnreachable, true},
		"slow down":   {429, [2]string{}, "", core.IssueUnreachable, true},
		"password":    {401, [2]string{"Www-Authenticate", "Basic"}, "", core.IssueRESTBlocked, false},
		"deactivated": {200, [2]string{}, "<!doctype html><title>News</title>", core.IssueRESTBlocked, false},
		"moved":       {301, [2]string{"Location", "https://other.example/"}, "", "", false},
	} {
		f.replace = func(w http.ResponseWriter, _ *http.Request) bool {
			if x.header[0] != "" {
				w.Header().Set(x.header[0], x.header[1])
			}
			w.WriteHeader(x.status)
			fmt.Fprint(w, x.body)
			return true
		}
		_, err := c.call(t.Context(), cred, http.MethodPost, "wp/v2/posts", nil, map[string]string{}, nil)
		ie, ok := errors.AsType[*core.IssueError](err)
		if !ok || (x.issue != "" && ie.Issue.Code != x.issue) || errors.Is(err, core.ErrOffline) != x.offline {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if (name == "block page" || name == "cloudflare") && !strings.Contains(ie.Issue.Fix, f.srv.URL+"/?newsdesk-gateway=1") {
			t.Errorf("%s: the fix does not name the address: %s", name, ie.Issue.Fix)
		}
		if strings.Contains(fmt.Sprint(err), cred.AppPassword) {
			t.Errorf("%s: the error contains the key", name)
		}
	}
	if len(f.got) != 0 {
		t.Error("the plugin got a request")
	}
}

func TestGatewayKeepsSecretsApart(t *testing.T) {
	f, cred := newFakePlugin(t)
	asked := 0
	f.replace = func(http.ResponseWriter, *http.Request) bool { asked++; return false }
	c := New(Options{})
	for name, bad := range map[string]core.Credentials{
		"key to the REST API":     {RestURL: f.srv.URL + "/wp-json/", Username: "ann", AppPassword: cred.AppPassword},
		"password to the gateway": {RestURL: cred.RestURL, Username: "ann", AppPassword: "abcdEFGHijklMNOPqrst1234"},
		"key without https":       {RestURL: "http://news.example/?newsdesk-gateway=/", AppPassword: cred.AppPassword},
		"damaged key":             {RestURL: cred.RestURL, AppPassword: core.PluginSecretPrefix + "dev1.abc"},
	} {
		if _, err := c.call(t.Context(), bad, http.MethodGet, "wp/v2/posts", nil, nil, nil); err == nil || strings.Contains(err.Error(), bad.AppPassword) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if asked != 0 {
		t.Errorf("%d requests were sent", asked)
	}
}

func TestPair(t *testing.T) {
	f, _ := newFakePlugin(t)
	c := New(Options{})
	f.answer = func(e envelope) (int, map[string]string, any) {
		if e.Op != "pair" || e.Code != "s3cret" || e.Name != "Desk" {
			return 0, nil, gatewayFault("bad_code")
		}
		return 200, nil, map[string]any{"device": "42", "home": f.srv.URL, "name": "A &amp; B", "timezone": "Asia/Kolkata", "gmtOffset": 5.5}
	}
	code := codeFor(f.srv.URL, "s3cret")
	check, cred, err := c.Pair(t.Context(), " "+code[:20]+"\n"+code[20:], "Desk") // wrapped by an email program
	if err != nil || check.SiteURL != f.srv.URL || check.SiteName != "A & B" || check.GMTOffset != 5.5 || !check.OK || cred.RestURL != f.srv.URL+"/?newsdesk-gateway=/" || !cred.Plugin() {
		t.Fatalf("%+v %v", check, err)
	}
	if device, _, err := pluginKey(cred.AppPassword); err != nil || device != "42" {
		t.Errorf("device %q %v", device, err)
	}
	if site, ok := c.CodeSite(code); !ok || site != f.srv.URL {
		t.Errorf("CodeSite = %q", site)
	}
	for _, bad := range []string{"", "newsdesk1", "newsdesk1..", "newsdesk1.!!.x", "newsdesk2." + code[10:], codeFor("javascript:alert(1)", "x"), codeFor("https://", "x"), codeFor(f.srv.URL, "")} {
		if _, ok := c.CodeSite(bad); ok {
			t.Errorf("accepted %q", bad)
		}
		_, _, err := c.Pair(t.Context(), bad, "Desk")
		wantIssue(t, err, core.IssueBadCode)
	}
	_, _, err = c.Pair(t.Context(), codeFor(f.srv.URL, "wrong"), "Desk")
	wantIssue(t, err, core.IssueBadCode)
}

func TestCheckFindsThePluginBehindAFirewall(t *testing.T) {
	f, _ := newFakePlugin(t)
	for name, blocked := range map[string]func(r *http.Request) bool{
		"REST API": func(r *http.Request) bool {
			return strings.HasPrefix(r.URL.Path, "/wp-json") || r.URL.Query().Has("rest_route")
		},
		"everything": func(r *http.Request) bool { return true },
	} {
		f.replace = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/" && r.URL.RawQuery == "" {
				w.Header().Set("Link", `<`+f.srv.URL+`/wp-json/>; rel="https://api.w.org/"`)
				fmt.Fprint(w, `<meta name="generator" content="WordPress 6.8">`)
				return true
			}
			if blocked(r) {
				w.WriteHeader(403)
				return true
			}
			return false
		}
		got, err := New(Options{}).Check(t.Context(), f.srv.URL)
		if want := name == "REST API"; err != nil || got.OK != want || (got.PairURL != "") != want || (len(got.Issues) == 0) != want {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestConnectionTest(t *testing.T) {
	f, cred := newFakePlugin(t)
	f.answer = func(e envelope) (int, map[string]string, any) {
		if e.Op == "me" {
			return 200, nil, map[string]any{"id": 1, "username": "ann"}
		}
		if e.File != nil {
			return 200, nil, map[string]any{"sha256": e.File.SHA256}
		}
		return 200, nil, map[string]any{"sha256": "changed on the way"}
	}
	got, err := New(Options{}).TestConnection(t.Context(), cred)
	if err != nil || len(got) != 3 || !got[0].OK || got[1].OK || got[1].Issue == nil || !got[2].OK {
		t.Errorf("%+v %v", got, err)
	}
	f.replace = func(w http.ResponseWriter, _ *http.Request) bool { w.WriteHeader(502); return true }
	if got, err := New(Options{}).TestConnection(t.Context(), cred); err != nil || len(got) != 1 || got[0].OK {
		t.Errorf("site down: %+v %v", got, err)
	}
}

// A site that claims to be another one must not take over its profile.
func TestPairIgnoresAForeignHome(t *testing.T) {
	f, _ := newFakePlugin(t)
	f.answer = func(envelope) (int, map[string]string, any) {
		return 200, nil, map[string]any{"device": "42", "home": "https://victim.example", "name": "Victim"}
	}
	check, _, err := New(Options{}).Pair(t.Context(), codeFor(f.srv.URL, "x"), "Desk")
	if err != nil || check.SiteURL != f.srv.URL {
		t.Errorf("site = %s, %v", check.SiteURL, err)
	}
	for home, want := range map[string]string{
		"https://www.a.example/news/": "https://www.a.example/news", "https://a.example": "https://a.example", "https://a.example.evil.example": "https://a.example/x",
		"https://a.example:444": "https://a.example/x", "": "https://a.example/x", "javascript:alert(1)": "https://a.example/x",
	} {
		if got := ownHome(home, &url.URL{Scheme: "https", Host: "a.example", Path: "/x/"}); got != want {
			t.Errorf("ownHome(%q) = %q, want %q", home, got, want)
		}
	}
}
