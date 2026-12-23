package wp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"os/exec"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// pairingCode makes a connection code on a test site, as its NewsDesk page does.
func pairingCode(t *testing.T, version, user, address string) string {
	t.Helper()
	tool := "newsdesk-e2e-tool" + strings.ReplaceAll(version, ".", "")
	out, err := exec.CommandContext(t.Context(), "docker", "exec", tool, "wp", "--path=/var/www/html", "eval",
		fmt.Sprintf(`echo NewsDesk_Companion_Devices::create_code( get_user_by( "login", "%s" )->ID );`, user)).Output()
	parts := strings.Split(strings.TrimSpace(string(out)), ".")
	if err != nil || len(parts) != 3 {
		t.Fatalf("no connection code for %s: %v", user, err)
	}
	return codeFor(address, parts[2]) // the test sites have two addresses
}

// onBothWays runs f with application passwords and, where the site has the
// plugin, again with every account connected through the plugin.
func onBothWays(t *testing.T, f func(t *testing.T, l live)) {
	onLiveSites(t, func(t *testing.T, l live) {
		t.Run("password", func(t *testing.T) { f(t, l) })
		if l.check.PairURL == "" {
			return
		}
		t.Run("plugin", func(t *testing.T) { f(t, l.paired(t)) })
	})
}

func (l live) paired(t *testing.T) live {
	t.Helper()
	keys := map[string]string{}
	for user := range l.site.AppPasswords {
		check, cred, err := l.client.Pair(t.Context(), pairingCode(t, l.site.Version, user, l.check.SiteURL), "Test computer")
		if err != nil {
			t.Fatalf("pair %s: %v", user, err)
		}
		keys[user] = cred.AppPassword
		t.Cleanup(func() {
			if err := l.client.RevokeSelf(context.Background(), cred); err != nil {
				t.Errorf("disconnect %s: %v", user, err)
			}
		})
		l.check.RestURL = check.RestURL
	}
	l.site.AppPasswords = keys
	return l
}

func TestLivePair(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		if l.check.PairURL == "" {
			t.Skip("no plugin on this site")
		}
		ctx, c := t.Context(), l.client
		if l.check.PairURL != l.check.SiteURL+"/wp-admin/admin.php?page=newsdesk" {
			t.Errorf("page for codes: %s", l.check.PairURL)
		}
		old := pairingCode(t, l.site.Version, "author", l.check.SiteURL)
		code := pairingCode(t, l.site.Version, "author", l.check.SiteURL)
		_, _, err := c.Pair(ctx, old, "Test computer")
		wantIssue(t, err, core.IssueBadCode) // replaced by the newer one

		check, cred, err := c.Pair(ctx, code, "Test computer")
		if err != nil {
			t.Fatal(err)
		}
		if check.SiteURL != l.check.SiteURL || check.SiteName != l.check.SiteName || check.Timezone != "Asia/Kolkata" || check.GMTOffset != 5.5 || !check.OK || !check.HasCompanion {
			t.Errorf("%+v", check)
		}
		if info, err := c.SiteInfo(ctx, cred); err != nil || info.SiteURL != check.SiteURL || info.RestURL != check.RestURL {
			t.Errorf("%+v %v", info, err)
		}
		_, _, err = c.Pair(ctx, code, "Test computer")
		wantIssue(t, err, core.IssueBadCode) // works once

		mine, err := c.Me(ctx, cred)
		if err != nil {
			t.Fatal(err)
		}
		if other, err := c.Me(ctx, l.cred("author")); err != nil || mine.ID != other.ID || mine.Username != "author" || mine.DisplayName != other.DisplayName ||
			mine.AvatarURL != other.AvatarURL || fmt.Sprint(mine.Roles, mine.Capabilities) != fmt.Sprint(other.Roles, other.Capabilities) {
			t.Errorf("the account differs from WordPress's own answer: %+v %+v %v", mine, other, err)
		}
		tests, err := c.TestConnection(ctx, cred)
		if err != nil || len(tests) != 3 {
			t.Errorf("%+v %v", tests, err)
		}
		for _, x := range tests {
			if !x.OK {
				t.Errorf("%s: %+v", x.ID, x.Issue)
			}
		}
		if err := c.RevokeSelf(ctx, cred); err != nil {
			t.Fatal(err)
		}
		_, err = c.Me(ctx, cred)
		wantIssue(t, err, core.IssueBadCredentials)
	})
}

// attacker sends envelopes to a real plugin as they are, right or wrong.
type attacker struct {
	t    *testing.T
	l    live
	id   string
	key  ed25519.PrivateKey
	site string
}

func (a attacker) envelope(change func(e *envelope)) envelope {
	e := envelope{Op: "me", Device: a.id, Time: time.Now().Unix(), Nonce: "test-" + unique() + unique()}
	if change != nil {
		change(&e)
	}
	return e
}

func (a attacker) post(contentType string, body []byte) gatewayReply {
	a.t.Helper()
	resp, err := a.l.client.anon.Post(a.site+"/?newsdesk-gateway=1", contentType, bytes.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	var r gatewayReply
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil || resp.StatusCode != 200 || r.Newsdesk != 1 {
		a.t.Fatalf("answer: HTTP %d, %v", resp.StatusCode, err)
	}
	return r
}

func (a attacker) send(text, signature string) gatewayReply {
	a.t.Helper()
	b, _ := json.Marshal(map[string]string{"envelope": text, "signature": signature})
	return a.post("application/json", b)
}

func (a attacker) signed(e envelope) (string, string) {
	a.t.Helper()
	text, signature, err := seal(e, a.key)
	if err != nil {
		a.t.Fatal(err)
	}
	return text, signature
}

func siteEval(t *testing.T, version, code string) {
	t.Helper()
	if out, err := exec.Command("docker", "exec", "newsdesk-e2e-tool"+strings.ReplaceAll(version, ".", ""), "wp", "--path=/var/www/html", "eval", code).CombinedOutput(); err != nil {
		t.Fatalf("wp eval: %v %s", err, out)
	}
}

func TestLiveGatewayAttacks(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		if l.check.PairURL == "" {
			t.Skip("no plugin on this site")
		}
		ctx, c := t.Context(), l.client
		_, cred, err := c.Pair(ctx, pairingCode(t, l.site.Version, "admin", l.check.SiteURL), "Attack test")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.RevokeSelf(context.Background(), cred) })
		id, key, err := pluginKey(cred.AppPassword)
		if err != nil {
			t.Fatal(err)
		}
		a := attacker{t, l, id, key, l.check.SiteURL}
		want := func(name string, r gatewayReply, code string) {
			t.Helper()
			if r.Error != code {
				t.Errorf("%s: error %q, want %q (status %d)", name, r.Error, code, r.Status)
			}
		}

		text, signature := a.signed(a.envelope(nil))
		want("good request", a.send(text, signature), "")
		want("replay", a.send(text, signature), "replayed")

		text, signature = a.signed(a.envelope(nil))
		want("changed text", a.send(strings.Replace(text, `"me"`, `"info"`, 1), signature), "bad_signature")
		want("no signature", a.send(text, ""), "bad_signature")
		_, other, _ := ed25519.GenerateKey(nil)
		text, signature, _ = seal(a.envelope(nil), other)
		want("another key", a.send(text, signature), "bad_signature")
		text, _ = a.signed(a.envelope(nil))
		want("signature without the context", a.send(text, base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(text)))), "bad_signature")

		for name, x := range map[string]struct {
			change func(e *envelope)
			code   string
		}{
			"old":              {func(e *envelope) { e.Time -= 400 }, "clock"},
			"future":           {func(e *envelope) { e.Time += 400 }, "clock"},
			"short nonce":      {func(e *envelope) { e.Nonce = "x" }, "invalid"},
			"unknown computer": {func(e *envelope) { e.Device = strings.Repeat("0", 32) }, "unknown_device"},
			"odd computer":     {func(e *envelope) { e.Device = "' OR 1=1 -- " }, "unknown_device"},
			"unknown action":   {func(e *envelope) { e.Op = "eval" }, "invalid"},
			"bad code":         {func(e *envelope) { e.Op, e.Code, e.Key = "pair", "guess", "AAAA" }, "bad_code"},
			"empty code":       {func(e *envelope) { e.Op = "pair" }, "bad_code"},
		} {
			text, signature := a.signed(a.envelope(x.change))
			want(name, a.send(text, signature), x.code)
		}

		// Even an administrator's computer reaches only what NewsDesk needs.
		for _, r := range [][2]string{
			{"POST", "/wp/v2/users"}, {"GET", "/wp/v2/users/me/application-passwords"}, {"POST", "/wp/v2/users/1"}, {"GET", "/wp/v2/settings"}, {"POST", "/wp/v2/settings"},
			{"POST", "/wp/v2/plugins"}, {"DELETE", "/wp/v2/media/1"}, {"POST", "/batch/v1"}, {"GET", "/"}, {"GET", "/wp/v2/posts/1/../../users"}, {"GET", "/wp/v2/posts\n"},
			{"PUT", "/wp/v2/posts/1"}, {"get", "/wp/v2/posts"}, {"POST", "/wp/v2/pages"}, {"GET", "wp/v2/posts"},
		} {
			text, signature := a.signed(a.envelope(func(e *envelope) { e.Op, e.Method, e.Route = "request", r[0], r[1] }))
			want(r[0]+" "+r[1], a.send(text, signature), "route")
		}

		// A picture swapped on the way.
		text, signature = a.signed(a.envelope(func(e *envelope) {
			e.Op, e.File = "echo", &envelopeFile{Name: "a.png", Type: "image/png", SHA256: strings.Repeat("0", 64)}
		}))
		var form bytes.Buffer
		w := multipart.NewWriter(&form)
		part, _ := w.CreateFormFile("file", "a.png")
		_, _ = part.Write([]byte("other"))
		_ = w.WriteField("envelope", text)
		_ = w.WriteField("signature", signature)
		_ = w.Close()
		want("swapped picture", a.post(w.FormDataContentType(), form.Bytes()), "bad_signature")

		// An expired code.
		code := pairingCode(t, l.site.Version, "editor", l.check.SiteURL)
		siteEval(t, l.site.Version, `global $wpdb; $wpdb->query( "UPDATE {$wpdb->prefix}newsdesk_once SET expires = 1 WHERE user_id > 0" );`)
		_, _, err = c.Pair(ctx, code, "Attack test")
		wantIssue(t, err, core.IssueBadCode)

		// The admin takes the role away: the connected computer stops at once.
		siteEval(t, l.site.Version, `update_option( "newsdesk_companion_allowed_roles", array( "author" ) );`)
		defer siteEval(t, l.site.Version, `delete_option( "newsdesk_companion_allowed_roles" );`)
		_, err = c.Me(ctx, cred)
		wantIssue(t, err, core.IssueBadCredentials)
		_, _, err = c.Pair(ctx, pairingCode(t, l.site.Version, "admin", l.check.SiteURL), "Attack test")
		wantIssue(t, err, core.IssueBadCredentials)
	})
}
