package api

import (
	"slices"
	"strings"
	"testing"

	"newsdesk/internal/core"
)

const (
	annKey  = core.PluginSecretPrefix + "1.ann"
	annKey2 = core.PluginSecretPrefix + "2.ann"
	bobKey  = core.PluginSecretPrefix + "3.bob"
)

func newPairEnv(t *testing.T) *env {
	e := newEnv(t)
	e.wp.codes = map[string]pairing{"c-ann": {"https://news.example", annKey}, "c-ann2": {"https://news.example", annKey2},
		"c-bob": {"https://news.example", bobKey}, "c-other": {"https://other.example", annKey}}
	e.wp.users[annKey], e.wp.users[annKey2], e.wp.users[bobKey] = e.wp.users["goodpass"], e.wp.users["goodpass"], e.wp.users["bobpass"]
	return e
}

func TestPairSite(t *testing.T) {
	e := newPairEnv(t)
	var c connectionView
	e.api("POST", "/api/profiles/pair", `{"code":" c-\nann ","color":"blue"}`, 200, &c)
	p := e.store.profiles[c.Profile.ID]
	if c.State != complete || c.Profile.Connection != core.ConnectionPlugin || !c.Check.HasCompanion || p.User.Username != "ann" || p.Color != "blue" || p.RestURL != "https://news.example/?newsdesk-gateway=/" {
		t.Fatalf("%+v %+v", c, p)
	}
	if e.secrets.m[core.ProfileSecret(p.ID)] != annKey || e.wp.computer != "Desk 1" || !slices.Equal(e.sync.syncNow, []string{p.ID}) {
		t.Errorf("%v %q %v", e.secrets.m, e.wp.computer, e.sync.syncNow)
	}
	if strings.Contains(e.log.String(), annKey) || strings.Contains(e.log.String(), "c-ann") {
		t.Error("a secret is in the log")
	}
	e.fail("POST", "/api/profiles/pair", `{"code":"c-ann"}`, 422, core.IssueBadCode)
	e.fail("POST", "/api/profiles/pair", `{"code":"  "}`, 400, "invalid")

	var tested struct{ Checks []core.ConnectionCheck }
	e.api("POST", "/api/profiles/"+p.ID+"/test", "", 200, &tested)
	if len(tested.Checks) != 1 || !tested.Checks[0].OK {
		t.Errorf("%+v", tested)
	}
}

// A code for another site is refused before it is used up.
func TestPairAnotherSite(t *testing.T) {
	e := newPairEnv(t)
	e.addProfile()
	e.fail("POST", "/api/profiles/pair", `{"code":"c-other","url":"news.example"}`, 422, core.IssueDifferentSite)
	e.fail("POST", "/api/profiles/pair", `{"code":"c-other","url":"https://news.example/some/page"}`, 422, core.IssueDifferentSite)
	e.fail("POST", "/api/profiles/pair", `{"code":"c-other","profileId":"p1"}`, 422, core.IssueDifferentSite)
	if _, ok := e.wp.codes["c-other"]; !ok || e.secrets.m["profile:p1"] != "goodpass" {
		t.Error("the refused code was used")
	}
	var c connectionView
	e.api("POST", "/api/profiles/pair", `{"code":"c-ann","url":"www.news.example/wp-admin/"}`, 200, &c)
}

// Reconnecting moves a profile from its application password to the plugin.
func TestPairReplacesThePassword(t *testing.T) {
	e := newPairEnv(t)
	e.addProfile()
	e.fail("POST", "/api/profiles/pair", `{"code":"c-bob","profileId":"p1"}`, 422, core.IssueDifferentUser)
	if !slices.Equal(e.wp.revoked, []string{bobKey}) || e.secrets.m["profile:p1"] != "goodpass" {
		t.Fatalf("after a refusal: revoked %v, saved %v", e.wp.revoked, e.secrets.m)
	}
	var c connectionView
	e.api("POST", "/api/profiles/pair", `{"code":"c-ann","profileId":"p1"}`, 200, &c)
	if c.Profile.ID != "p1" || c.Profile.Label != "Mine" || e.secrets.m["profile:p1"] != annKey || e.wp.revoked[1] != "goodpass" {
		t.Fatalf("%+v %v %v", c.Profile, e.secrets.m, e.wp.revoked)
	}
	e.api("POST", "/api/profiles/pair", `{"code":"c-ann2","profileId":"p1"}`, 200, &c)
	if e.wp.revoked[2] != annKey || len(e.store.profiles) != 1 {
		t.Errorf("%v", e.wp.revoked)
	}
}

func TestRefreshPluginProfile(t *testing.T) {
	e := newPairEnv(t)
	var c connectionView
	e.api("POST", "/api/profiles/pair", `{"code":"c-ann"}`, 200, &c)
	path := "/api/profiles/" + c.Profile.ID + "/refresh"
	e.wp.checkErr = core.ErrOffline // the ordinary check must not be needed
	e.wp.info = core.SiteCheck{SiteURL: "https://news.example", RestURL: c.Profile.RestURL, SiteName: "New name", HasCompanion: true}
	var p core.Profile
	e.api("POST", path, "", 200, &p)
	if p.SiteName != "New name" || p.Connection != core.ConnectionPlugin || p.Status != core.ProfileConnected {
		t.Errorf("%+v", p)
	}
	e.wp.info.SiteURL, e.wp.info.SiteName = "https://evil.example", "Evil"
	if e.api("POST", path, "", 200, &p); p.SiteURL != "https://news.example" || p.SiteName != "New name" {
		t.Errorf("moved to another site: %+v", p)
	}
	delete(e.wp.users, annKey) // disconnected on the site
	if e.api("POST", path, "", 200, &p); p.Status != core.ProfileNeedsReconnect {
		t.Errorf("%+v", p)
	}
}

func TestOnlyPluginProfilesAreTested(t *testing.T) {
	e := newPairEnv(t)
	e.addProfile()
	e.fail("POST", "/api/profiles/p1/test", "", 400, "invalid")
}

// A site that claims the address of a connected one gets a profile of its own.
func TestForeignServerDoesNotTakeOverAProfile(t *testing.T) {
	e := newEnv(t)
	e.addProfile()
	e.wp.check.RestURL = "https://evil.example/wp-json/"
	c := e.start(`{"url":"evil.example"}`)
	e.wpReturns(approval("ann", "newpass"))
	if got := e.get(c.ID); got.State != complete || got.Profile.ID == "p1" || e.secrets.m["profile:p1"] != "goodpass" || len(e.wp.revoked) != 0 {
		t.Fatalf("%+v %v", got.Profile, e.wp.revoked)
	}
}
