package wp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"newsdesk/internal/core"
)

type liveSite struct {
	URL          string            `json:"url"`
	TLSURL       string            `json:"tlsUrl"`
	Version      string            `json:"version"`
	Password     string            `json:"password"`
	AppPasswords map[string]string `json:"appPasswords"`
}

// live is one test site over one scheme.
type live struct {
	site   liveSite
	client *Client
	check  core.SiteCheck
	secure bool
	admin  core.Credentials // an application password, for cleaning up what the plugin does not allow
}

func (l live) cred(user string) core.Credentials {
	return core.Credentials{RestURL: l.check.RestURL, Username: user, AppPassword: l.site.AppPasswords[user]}
}

// onLiveSites runs f against the Docker sites from test/e2e.
func onLiveSites(t *testing.T, f func(t *testing.T, l live)) {
	_, file, _, _ := runtime.Caller(0)
	state := filepath.Join(filepath.Dir(file), "..", "..", "test", "e2e", ".state")
	raw, err := os.ReadFile(filepath.Join(state, "sites.json"))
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
	ca, err := os.ReadFile(filepath.Join(state, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		t.Fatal("no CA certificate")
	}
	client := New(Options{HTTPClient: &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}})
	for name, s := range sites {
		for _, u := range []string{s.URL, s.TLSURL} {
			secure := strings.HasPrefix(u, "https")
			t.Run(fmt.Sprintf("%s/https=%v", name, secure), func(t *testing.T) {
				check, err := client.Check(t.Context(), u)
				if err != nil || !check.OK {
					t.Fatalf("check %s: %v %+v", u, err, check.Issues)
				}
				l := live{site: s, client: client, check: check, secure: secure}
				l.admin = l.cred("admin")
				f(t, l)
			})
		}
	}
}

func unique() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (l live) create(t *testing.T, user string, w core.PostWrite) core.RemotePost {
	t.Helper()
	p, err := l.client.CreatePost(t.Context(), l.cred(user), w)
	if err != nil {
		t.Fatalf("create as %s: %v", user, err)
	}
	t.Cleanup(func() {
		if err := l.client.TrashPost(context.Background(), l.cred("admin"), p.ID); err != nil {
			t.Errorf("clean up post %d: %v", p.ID, err)
		}
	})
	return p
}

// remove deletes a media item or tag, which have no trash.
func (l live) remove(t *testing.T, path string, id int64) {
	t.Cleanup(func() {
		if _, err := l.client.call(context.Background(), l.admin, http.MethodDelete, fmt.Sprintf("%s/%d", path, id), url.Values{"force": {"true"}}, nil, nil); err != nil {
			t.Errorf("clean up %s/%d: %v", path, id, err)
		}
	})
}

func wantIssue(t *testing.T, err error, code string) core.Issue {
	t.Helper()
	e, ok := errors.AsType[*core.IssueError](err)
	if !ok || e.Issue.Code != code {
		t.Fatalf("got %v, want issue %s", err, code)
	}
	if e.Issue.Title == "" || e.Issue.Detail == "" || e.Issue.Fix == "" {
		t.Errorf("incomplete issue %+v", e.Issue)
	}
	return e.Issue
}

func TestLiveCheck(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		c := l.check
		base := l.site.URL
		if l.secure {
			base = l.site.TLSURL
		}
		if c.SiteURL != base || c.RestURL != base+"/wp-json/" || c.AuthorizeURL != base+"/wp-admin/authorize-application.php" {
			t.Errorf("addresses: %+v", c)
		}
		if c.SiteName != "NewsDesk Test "+l.site.Version || c.Timezone != "Asia/Kolkata" || c.GMTOffset != 5.5 || !strings.HasPrefix(c.WPVersion, l.site.Version) {
			t.Errorf("details: %+v", c)
		}
		if want := l.site.Version == "7.2"; c.AutoReturn != want {
			t.Errorf("AutoReturn = %v, want %v", c.AutoReturn, want)
		}
		if v := l.client.loginVersion(t.Context(), c.SiteURL, c.RestURL); v != c.WPVersion {
			t.Errorf("version from the login page = %q, from the generator tag = %q", v, c.WPVersion)
		}
		host := strings.SplitN(base, "//", 2)[1]
		for _, typed := range []string{" " + host + "/wp-admin/post.php?post=1 ", strings.ToUpper(host) + "/wp-login.php", host + "/seed-story-1/", host + "/no/such/page"} {
			got, err := l.client.Check(t.Context(), typed)
			if err != nil || !got.OK || got.RestURL != c.RestURL {
				t.Errorf("Check(%q) = %+v, %v", typed, got, err)
			}
		}
		// The plain-permalink form of the same API.
		rr := l.cred("editor")
		rr.RestURL = c.SiteURL + "/?rest_route=/"
		if posts, total, err := l.client.ListPosts(t.Context(), rr, core.RemoteQuery{PerPage: 2, Page: 2}); err != nil || len(posts) != 2 || total < 12 {
			t.Errorf("rest_route list: %d of %d, %v", len(posts), total, err)
		}
	})
}

// TestLiveAuthorizePage opens the approval page as a browser would and checks that
// AutoReturn agrees with what WordPress decides about the callback.
func TestLiveAuthorizePage(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		jar, _ := cookiejar.New(nil)
		browser := &http.Client{Transport: l.client.anon.Transport, Jar: jar, Timeout: time.Minute}
		read := func(resp *http.Response, err error) string {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		login := l.check.SiteURL + "/wp-login.php"
		read(browser.Get(login)) // sets the test cookie
		read(browser.PostForm(login, url.Values{"log": {"author"}, "pwd": {l.site.Password}, "testcookie": {"1"}}))
		for _, callback := range []string{"", "http://127.0.0.1:49152/connect/callback/abc?x=1"} {
			u, err := l.client.AuthorizeURL(l.check, "NewsDesk हिन्दी", "6F9619FF-8B86-D011-B42D-00C04FC964FF", callback)
			if err != nil {
				t.Fatal(err)
			}
			page := read(browser.Get(u))
			accepted := strings.Contains(page, `name="approve"`) || strings.Contains(page, `id="approve"`)
			if !accepted && !strings.Contains(page, "secure connection") {
				t.Fatalf("unexpected page for %s", u)
			}
			// 6.8 in the "local" environment accepts it too, which Check cannot see.
			if want := callback == "" || l.site.Version == "7.2" || !l.secure; accepted != want {
				t.Errorf("callback %q accepted = %v, want %v", callback, accepted, want)
			}
			if callback != "" && l.check.AutoReturn && !accepted {
				t.Error("AutoReturn is true but WordPress refuses the callback")
			}
		}
	})
}

func TestLiveUntrustedCertificate(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		if !l.secure {
			return
		}
		got, err := New(Options{}).Check(t.Context(), l.site.TLSURL)
		if err != nil || got.OK || len(got.Issues) != 1 || got.Issues[0].Code != core.IssueTLS {
			t.Errorf("got %+v, %v", got, err)
		}
	})
}

func TestLiveAccounts(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		for user, want := range map[string]struct {
			role                   string
			publish, upload, admin bool
			issues                 int
		}{
			"admin": {"administrator", true, true, true, 0}, "editor": {"editor", true, true, false, 0}, "author": {"author", true, true, false, 0},
			"contributor": {"contributor", false, false, false, 1}, "chief": {"desk_chief", true, true, false, 0},
		} {
			u, err := l.client.Me(t.Context(), l.cred(user))
			if err != nil {
				t.Errorf("%s: %v", user, err)
				continue
			}
			c := u.Capabilities
			if u.ID == 0 || u.Username != user || u.DisplayName == "" || u.AvatarURL == "" || !slices.Equal(u.Roles, []string{want.role}) ||
				!c["edit_posts"] || c["publish_posts"] != want.publish || c["upload_files"] != want.upload || len(AccountIssues(u)) != want.issues {
				t.Errorf("%s: %+v", user, u)
			}
			v, err := l.client.SiteVersion(t.Context(), l.cred(user))
			wantVersion := ""
			if want.admin && l.site.Version == "7.2" {
				wantVersion = "7.2"
			}
			if err != nil || v != wantVersion {
				t.Errorf("SiteVersion as %s = %q, %v; want %q", user, v, err, wantVersion)
			}
		}
		bad := l.cred("author")
		bad.AppPassword = "abcd EFGH ijkl MNOP qrst 1234"
		_, err := l.client.Me(t.Context(), bad)
		wantIssue(t, err, core.IssueBadCredentials)
		_, _, err = l.client.ListPosts(t.Context(), bad, core.RemoteQuery{})
		wantIssue(t, err, core.IssueBadCredentials)
		bad.AppPassword = "my normal password"
		_, err = l.client.Me(t.Context(), bad)
		wantIssue(t, err, core.IssueBadCredentials)
		// The XML-RPC question that separates the two causes of a 401.
		if valid, known := l.client.passwordValid(t.Context(), l.cred("author"), l.check.SiteURL); !valid || !known {
			t.Errorf("passwordValid = %v, %v", valid, known)
		}
	})
}

func TestLiveRevokeSelf(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		var made struct {
			Password string `json:"password"`
			UUID     string `json:"uuid"`
		}
		if _, err := l.client.call(t.Context(), l.cred("author"), http.MethodPost, mePath+"/application-passwords", nil, map[string]string{"name": "revoke-me-" + unique()}, &made); err != nil {
			t.Fatal(err)
		}
		temp := l.cred("author")
		temp.AppPassword = made.Password
		if made.Password == "" || made.Password == l.site.AppPasswords["author"] {
			t.Fatal("no separate password")
		}
		if _, err := l.client.Me(t.Context(), temp); err != nil {
			t.Fatal(err)
		}
		if err := l.client.RevokeSelf(t.Context(), temp); err != nil {
			t.Fatal(err)
		}
		_, err := l.client.Me(t.Context(), temp)
		wantIssue(t, err, core.IssueBadCredentials)
		if _, err := l.client.Me(t.Context(), l.cred("author")); err != nil {
			t.Errorf("the shared password must still work: %v", err)
		}
	})
}

func TestLivePosts(t *testing.T) {
	onBothWays(t, func(t *testing.T, l live) {
		ctx, c, author := t.Context(), l.client, l.cred("author")
		slug := "newsdesk-tmp-" + unique()
		body := "<!-- wp:paragraph -->\n<p>Tom &amp; \"Jerry\" \\ 100% <strong>bold</strong> 😀</p>\n<!-- /wp:paragraph -->"
		p := l.create(t, "author", core.PostWrite{Title: new("A & B <b>"), Content: &body, Excerpt: new("Short"), Slug: &slug, Status: new(core.StatusDraft)})
		if p.Status != core.StatusDraft || p.Slug != slug || p.Content != body || p.Excerpt != "Short" || p.AuthorID == 0 || p.Modified.IsZero() {
			t.Errorf("draft: %+v", p)
		}
		t.Logf("draft date %v, title %q", p.Date, p.Title)

		found, total, err := c.ListPosts(ctx, author, core.RemoteQuery{Slug: slug})
		if err != nil || total != 1 || len(found) != 1 || found[0].ID != p.ID || found[0].Content != body {
			t.Errorf("slug lookup: %+v %d %v", found, total, err)
		}

		// A future date must come back as the same moment from a UTC+5:30 site.
		at := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Second)
		kolkata := at.In(time.FixedZone("", 19800))
		s, err := c.UpdatePost(ctx, author, p.ID, core.PostWrite{Status: new(core.StatusFuture), Date: &kolkata})
		if err != nil || s.Status != core.StatusFuture || !s.Date.Equal(at) || s.Content != body {
			t.Errorf("schedule for %v: %+v, %v", at, s, err)
		}
		if s, err = c.GetPost(ctx, author, p.ID); err != nil || !s.Date.Equal(at) {
			t.Errorf("scheduled copy: %v, %v", s.Date, err)
		}
		// "publish" alone keeps the future date, so WordPress leaves it scheduled.
		if s, err = c.UpdatePost(ctx, author, p.ID, core.PostWrite{Status: new(core.StatusPublish)}); err != nil || s.Status != core.StatusFuture {
			t.Errorf("publish without a date: %s, %v", s.Status, err)
		}
		now := time.Now().UTC().Truncate(time.Second)
		if s, err = c.UpdatePost(ctx, author, p.ID, core.PostWrite{Status: new(core.StatusPublish), Date: &now}); err != nil || s.Status != core.StatusPublish || !s.Date.Equal(now) {
			t.Errorf("publish now: %s %v, %v", s.Status, s.Date, err)
		}
		recent, _, err := c.ListPosts(ctx, author, core.RemoteQuery{ModifiedAfter: s.Modified.Add(-time.Second), PerPage: 100})
		if err != nil || !slices.ContainsFunc(recent, func(x core.RemotePost) bool { return x.ID == p.ID }) {
			t.Errorf("modified after: %d posts, %v", len(recent), err)
		}
		exact, _, err := c.ListPosts(ctx, author, core.RemoteQuery{Slug: slug, ModifiedAfter: s.Modified})
		if err != nil || len(exact) != 0 {
			t.Errorf("ModifiedAfter should exclude the exact second: %d, %v", len(exact), err)
		}
		// A post created with a date gets that date as its modified time too, so
		// "modified" can lie in the future or far in the past.
		for _, d := range []time.Duration{72 * time.Hour, -72 * time.Hour} {
			date := time.Now().UTC().Add(d).Truncate(time.Second)
			direct := l.create(t, "author", core.PostWrite{Title: new("Dated"), Content: new("x"), Status: new(core.StatusFuture), Date: &date})
			if !direct.Date.Equal(date) || !direct.Modified.Equal(date) {
				t.Errorf("created with date %v: date %v, modified %v", date, direct.Date, direct.Modified)
			}
			again, err := c.UpdatePost(ctx, author, direct.ID, core.PostWrite{Title: new("Dated 2")})
			if err != nil || time.Since(again.Modified).Abs() > time.Minute {
				t.Errorf("after an update: modified %v, %v", again.Modified, err)
			}
		}

		if err := c.TrashPost(ctx, author, p.ID); err != nil {
			t.Fatal(err)
		}
		if err := c.TrashPost(ctx, author, p.ID); err != nil {
			t.Errorf("trash twice: %v", err)
		}
		gone, err := c.GetPost(ctx, author, p.ID)
		if err != nil || gone.Status != core.StatusTrash || gone.Slug != slug+"__trashed" {
			t.Errorf("trashed: %s %q %v", gone.Status, gone.Slug, err)
		}
		if found, _, err = c.ListPosts(ctx, author, core.RemoteQuery{Slug: slug}); err != nil || len(found) != 0 {
			t.Errorf("trashed post found by slug: %v %v", found, err)
		}
		if _, err = c.GetPost(ctx, author, 99999999); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("missing post: %v", err)
		}
		all, n, err := c.ListPosts(ctx, l.cred("editor"), core.RemoteQuery{Page: 5000})
		if err != nil || len(all) != 0 || n < 12 {
			t.Errorf("page past the end: %d of %d, %v", len(all), n, err)
		}
	})
}

func TestLivePermissions(t *testing.T) {
	onBothWays(t, func(t *testing.T, l live) {
		ctx, c, contributor := t.Context(), l.client, l.cred("contributor")
		slug := "newsdesk-tmp-" + unique()
		p := l.create(t, "contributor", core.PostWrite{Title: new("Contributor story"), Content: new("<p>x</p>"), Slug: &slug, Status: new(core.StatusDraft)})
		_, err := c.UpdatePost(ctx, contributor, p.ID, core.PostWrite{Status: new(core.StatusPublish)})
		if i := wantIssue(t, err, core.IssueCannotPublish); !strings.Contains(i.Title, "publish") {
			t.Errorf("wording: %+v", i)
		}
		if e, ok := errors.AsType[*APIError](err); !ok || e.Status != 403 || e.Code != "rest_cannot_publish" || errors.Is(err, core.ErrOffline) {
			t.Errorf("refusal: %v", err)
		}
		pending, err := c.UpdatePost(ctx, contributor, p.ID, core.PostWrite{Status: new(core.StatusPending)})
		if err != nil || pending.Status != core.StatusPending {
			t.Fatalf("submit: %+v, %v", pending, err)
		}
		if pending.Slug != "" {
			t.Errorf("WordPress used to drop a contributor's slug on submit; now it keeps %q", pending.Slug)
		}
		done, err := c.UpdatePost(ctx, l.cred("editor"), p.ID, core.PostWrite{Status: new(core.StatusPublish)})
		if err != nil || done.Status != core.StatusPublish {
			t.Errorf("editor publishes: %+v, %v", done, err)
		}
		_, err = c.UpdatePost(ctx, contributor, p.ID, core.PostWrite{Title: new("Changed")})
		wantIssue(t, err, core.IssueNoWrite)

		visible, total, err := c.ListPosts(ctx, contributor, core.RemoteQuery{})
		if err != nil || total <= len(visible) {
			t.Errorf("expected the total to count posts that are left out: %d of %d, %v", len(visible), total, err)
		}
	})
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 400, 300))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type mediaTexts struct {
	Alt     string  `json:"alt_text"`
	Caption rawText `json:"caption"`
	Title   rawText `json:"title"`
}

func TestLiveMedia(t *testing.T) {
	onBothWays(t, func(t *testing.T, l live) {
		ctx, c, author, img := t.Context(), l.client, l.cred("author"), testPNG(t)
		for _, stem := range []string{"Photo one-", "चुनाव की तस्वीर-", "Café \"ümlaut\", 東京-"} {
			name := stem + unique()
			up := core.MediaUpload{FileName: name + ".png", MIME: "image/png", Size: int64(len(img)), Body: bytes.NewReader(img),
				AltText: "मुख्यमंत्री मंच पर & \"जनता\"", Caption: "दिल्ली में रैली, शुक्रवार", Title: "रैली"}
			m, err := c.UploadMedia(ctx, author, up)
			if err != nil {
				t.Fatalf("upload %q: %v", name, err)
			}
			l.remove(t, mediaPath, m.ID)
			t.Logf("%q: slug %q, url %s", name, m.Slug, m.SourceURL)
			var got mediaTexts
			if _, err := c.call(ctx, author, http.MethodGet, fmt.Sprintf("%s/%d", mediaPath, m.ID), url.Values{"context": {"edit"}}, nil, &got); err != nil {
				t.Fatal(err)
			}
			if got.Alt != up.AltText || got.Caption.text() != up.Caption || got.Title.text() != up.Title {
				t.Errorf("texts: %q %q %q", got.Alt, got.Caption.text(), got.Title.text())
			}
			lookups := []string{m.Slug, name}
			if strings.HasPrefix(stem, "Café") {
				lookups = lookups[:1] // see slugText
			}
			for _, s := range lookups {
				if f, err := c.FindMediaBySlug(ctx, author, s); err != nil || f != m {
					t.Errorf("find %q: %+v, %v", s, f, err)
				}
			}
			resp, err := c.send(ctx, request{method: http.MethodGet, url: m.SourceURL})
			if err != nil || resp.status != 200 || !bytes.Equal(resp.body, img) {
				t.Errorf("download %s: %v", m.SourceURL, err)
			}
		}
		_, err := c.UploadMedia(ctx, l.cred("contributor"), core.MediaUpload{FileName: "x.png", MIME: "image/png", Size: int64(len(img)), Body: bytes.NewReader(img)})
		wantIssue(t, err, core.IssueNoUpload)
		if _, err = c.FindMediaBySlug(ctx, author, "nothing-"+unique()); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("missing media: %v", err)
		}
	})
}

func TestLiveTerms(t *testing.T) {
	onBothWays(t, func(t *testing.T, l live) {
		ctx, c, author := t.Context(), l.client, l.cred("author")
		cats, err := c.ListTerms(ctx, author, "category")
		for _, want := range []string{"Politics", "Sport", "Business"} {
			if !slices.ContainsFunc(cats, func(t core.Term) bool { return t.Name == want && t.WPID > 0 && t.Taxonomy == "category" }) {
				t.Errorf("category %s missing: %+v %v", want, cats, err)
			}
		}
		u := unique()
		for _, name := range []string{"Research & Development " + u, "लोकसभा चुनाव " + u, "ज़िला क्षेत्र " + u, "ÉCOLE " + u, "Chunav ki खबर " + u, "it's \"quoted\" " + u} {
			id, err := c.EnsureTag(ctx, author, name)
			if err != nil || id == 0 {
				t.Fatalf("EnsureTag(%q): %v", name, err)
			}
			l.remove(t, tagsPath, id)
			for _, again := range []string{name, strings.ToLower(name), "  " + strings.ReplaceAll(name, "&", "&amp;") + " "} {
				if id2, err := c.EnsureTag(ctx, l.cred("contributor"), again); err != nil || id2 != id {
					t.Errorf("EnsureTag(%q) = %d, %v; want %d", again, id2, err, id)
				}
			}
			tags, err := c.ListTerms(ctx, author, "post_tag")
			if err != nil || !slices.ContainsFunc(tags, func(t core.Term) bool { return t.WPID == id && t.Name == name }) {
				t.Errorf("tag %q not listed under its name: %v %+v", name, err, tags)
			}
		}
		// Both ways to type the letter za must give one tag, whichever was stored first.
		for _, pair := range [][2]string{{"\u095bila ", "\u091c\u093cila "}, {"\u091c\u093cila-2 ", "\u095bila-2 "}} {
			var stored wireTerm
			if _, err := c.call(ctx, author, http.MethodPost, tagsPath, nil, map[string]string{"name": pair[0] + u}, &stored); err != nil {
				t.Fatal(err)
			}
			l.remove(t, tagsPath, stored.ID)
			for _, name := range pair {
				if id, err := c.EnsureTag(ctx, author, name+u); err != nil || id != stored.ID {
					t.Errorf("EnsureTag(%+q) = %d, %v; want %d", name, id, err, stored.ID)
				}
			}
			// The shape EnsureTag relies on when another writer was faster.
			_, err := c.call(ctx, author, http.MethodPost, tagsPath, nil, map[string]string{"name": pair[0] + u}, nil)
			if e, ok := errors.AsType[*APIError](err); !ok || e.Code != "term_exists" || !strings.Contains(string(e.data), fmt.Sprintf(`"term_id":%d`, stored.ID)) {
				t.Errorf("term_exists answer: %v", err)
			}
		}
	})
}

func TestLiveHindi(t *testing.T) {
	onBothWays(t, func(t *testing.T, l live) {
		ctx, c, author, u := t.Context(), l.client, l.cred("author"), unique()
		title := "प्रधानमंत्री ने ज़िले में की “बड़ी” घोषणा: ₹500 करोड़ ki yojana"
		body := "<!-- wp:paragraph -->\n<p>नई दिल्ली। क्‍या यह सच है? Yeh khabar ज़रूरी है — १२३ ॐ।</p>\n<!-- /wp:paragraph -->"
		excerpt := "सरकार ने कहा, “काम जल्द शुरू होगा।”"
		slug := "दिल्ली-चुनाव-2026-" + u
		p := l.create(t, "author", core.PostWrite{Title: &title, Content: &body, Excerpt: &excerpt, Slug: &slug, Status: new(core.StatusDraft)})
		got, err := c.GetPost(ctx, author, p.ID)
		if err != nil || got.Title != title || got.Content != body || got.Excerpt != excerpt || got.Slug != slug {
			t.Errorf("round trip: %+v, %v", got, err)
		}
		found, n, err := c.ListPosts(ctx, author, core.RemoteQuery{Slug: slug})
		if err != nil || n != 1 || len(found) != 1 || found[0].ID != p.ID || found[0].Slug != slug {
			t.Errorf("slug lookup: %+v %d %v", found, n, err)
		}

		za := l.create(t, "author", core.PostWrite{Title: new("\u095bila"), Content: new("\u095bila"), Slug: new("\u095bila-" + u)})
		if found, _, err = c.ListPosts(ctx, author, core.RemoteQuery{Slug: "\u095bila-" + u}); err != nil || len(found) != 1 || found[0].ID != za.ID || za.Title != "\u095bila" || za.Content != "\u095bila" {
			t.Errorf("za in one character: %+q found %d, %v", za.Slug, len(found), err)
		}

		long := u + "-" + strings.Repeat("समाचार-", 12) + "अंत"
		a := l.create(t, "author", core.PostWrite{Title: new("लंबा"), Content: new("x"), Slug: &long, Status: new(core.StatusDraft)})
		b := l.create(t, "author", core.PostWrite{Title: new("लंबा"), Content: new("x"), Slug: &long, Status: new(core.StatusDraft)})
		t.Logf("sent %d characters; stored %d characters = %d encoded bytes: %q", utf8.RuneCountInString(long), utf8.RuneCountInString(a.Slug), len(url.PathEscape(a.Slug)), a.Slug)
		t.Logf("same slug again: %d characters = %d encoded bytes: %q", utf8.RuneCountInString(b.Slug), len(url.PathEscape(b.Slug)), b.Slug)
		if !strings.HasPrefix(long, a.Slug) || len(url.PathEscape(a.Slug)) > 200 || a.Slug == b.Slug || !utf8.ValidString(b.Slug) {
			t.Errorf("long slugs: %q and %q", a.Slug, b.Slug)
		}
		// The text that was sent and the text that came back must both find it.
		for _, s := range []string{long, a.Slug} {
			found, _, err = c.ListPosts(ctx, author, core.RemoteQuery{Slug: s})
			if err != nil || len(found) != 1 || found[0].ID != a.ID {
				t.Errorf("long slug lookup %q: %d found, %v", s, len(found), err)
			}
		}
		// Saving the decoded slug again must not change it.
		same, err := c.UpdatePost(ctx, author, a.ID, core.PostWrite{Slug: &a.Slug})
		if err != nil || same.Slug != a.Slug {
			t.Errorf("saved again: %q, %v", same.Slug, err)
		}
		auto := l.create(t, "author", core.PostWrite{Title: new(strings.Repeat("मुख्यमंत्री ", 12) + u), Content: new("x"), Status: new(core.StatusPublish)})
		t.Logf("slug made from a long title: %d characters = %d encoded bytes: %q", utf8.RuneCountInString(auto.Slug), len(url.PathEscape(auto.Slug)), auto.Slug)
	})
}

func TestLiveLibraryAndUsers(t *testing.T) {
	onBothWays(t, func(t *testing.T, l live) {
		ctx, c := t.Context(), l.client
		for _, user := range []string{"editor", "author", "contributor"} {
			items, total, err := c.ListMedia(ctx, l.cred(user), "", 1, 40)
			if err != nil || len(items) < 10 || total < 10 {
				t.Fatalf("list as %s: %d of %d, %v", user, len(items), total, err)
			}
			// Other tests and manual runs add images without texts; the sample ones have them.
			i := slices.IndexFunc(items, func(m core.RemoteMedia) bool { return m.AltText != "" && m.Caption != "" })
			if i < 0 {
				t.Fatalf("as %s: no sample image among %d", user, len(items))
			}
			m := items[i]
			if m.ID == 0 || m.SourceURL == "" || m.ThumbURL == m.SourceURL || m.Width == 0 || m.MIME != "image/jpeg" || m.AltText == "" || m.Caption == "" || m.Date.IsZero() || m.FileName == "" {
				t.Errorf("as %s: %+v", user, m)
			}
			if one, err := c.GetMedia(ctx, l.cred(user), m.ID); err != nil || one != m {
				t.Errorf("get as %s: %+v, %v", user, one, err)
			}
			byID, err := c.MediaByIDs(ctx, l.cred(user), []int64{items[0].ID, items[3].ID})
			if err != nil || len(byID) != 2 || byID[items[3].ID] != items[3] {
				t.Errorf("by IDs as %s: %v, %v", user, byID, err)
			}
		}
		hindi, n, err := c.ListMedia(ctx, l.cred("author"), "समाचार", 1, 40)
		if err != nil || n == 0 || len(hindi) != n {
			t.Errorf("Hindi search: %d of %d, %v", len(hindi), n, err)
		}
		if _, err := c.GetMedia(ctx, l.cred("author"), 99999999); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("missing image: %v", err)
		}

		me, err := c.Me(ctx, l.cred("editor"))
		if err != nil {
			t.Fatal(err)
		}
		for _, user := range []string{"editor", "contributor"} {
			names, err := c.UserNames(ctx, l.cred(user), []int64{1, me.ID, 99999})
			if err != nil || names[1] == "" || names[me.ID] != "Test editor" || names[99999] != "" {
				t.Errorf("names as %s: %v, %v", user, names, err)
			}
		}

		author, err := c.Me(ctx, l.cred("author"))
		if err != nil {
			t.Fatal(err)
		}
		mine, _, err := c.ListPosts(ctx, l.cred("editor"), core.RemoteQuery{Search: "Seed story", AuthorID: author.ID, PerPage: 100})
		if err != nil || len(mine) == 0 || slices.ContainsFunc(mine, func(p core.RemotePost) bool { return p.AuthorID != author.ID || !strings.Contains(p.Title, "Seed") }) {
			t.Errorf("search by author: %d, %v", len(mine), err)
		}
		if d, ok := c.ClockOffset(l.check.RestURL); !ok || d.Abs() > 5*time.Second {
			t.Errorf("clock offset of a container on this computer: %v %v", d, ok)
		}
	})
}
