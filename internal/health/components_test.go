package health

import (
	"slices"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func byslug(h core.SiteHealth) map[string]core.SiteComponent {
	out := map[string]core.SiteComponent{}
	for _, c := range slices.Concat(h.Plugins, h.Themes) {
		out[c.Slug] = c
	}
	return out
}

// With the plugin, what WordPress's own check did not cover is unknown for that
// one component only; the others keep their answer.
func TestUpdateKnownPerComponentWithCompanion(t *testing.T) {
	w := newWorld(t, core.Profile{Timezone: "Asia/Kolkata"})
	w.wp.companion = &core.CompanionSite{Version: "1.1.0", WPVersion: "7.2", Features: []string{"health"},
		UpdatesCheckedAt: new(time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)),
		Plugins: []core.SiteComponent{
			{Slug: "akismet/akismet", Name: "Akismet", Version: "5.5", Update: "5.7.2", UpdateKnown: true},
			{Slug: "gold/gold", Name: "Gold Paywall", Version: "3.0", Active: true},
			{Slug: ownSlug, Name: "NewsDesk Companion", Version: "1.0.0", Active: true},
		},
		Themes: []core.SiteComponent{{Slug: "newsline", Name: "Newsline", Version: "2.3", Active: true, UpdateKnown: true}}}
	h := w.site(true)
	c := byslug(h)
	if h.UpdatesKnown || !c["akismet/akismet"].UpdateKnown || c["gold/gold"].UpdateKnown || !c["newsline"].UpdateKnown {
		t.Errorf("known: %v, components %+v", h.UpdatesKnown, c)
	}
	// NewsDesk's own plugin is not on wordpress.org; this app knows its version.
	if own := c[ownSlug]; !own.UpdateKnown || own.Update != bundledPlugin() || bundledPlugin() == "" {
		t.Errorf("own plugin %+v, bundled %q", own, bundledPlugin())
	}
	i := issueTitled(h.Issues, "Some updates are not known")
	if i == nil || !strings.Contains(i.Detail, "Gold Paywall") || strings.Contains(i.Detail, "Akismet") || strings.Contains(i.Detail, "NewsDesk") {
		t.Errorf("issues %+v", h.Issues)
	}

	// Without the paid plugin, everything is known.
	w.wp.companion.Plugins = slices.Delete(w.wp.companion.Plugins, 1, 2)
	w.wp.companion.Plugins[1].Version = bundledPlugin()
	h = w.site(true)
	if c = byslug(h); !h.UpdatesKnown || c[ownSlug].Update != "" || issueTitled(h.Issues, "Some updates are not known") != nil {
		t.Errorf("all known: %+v", h)
	}

	// A check that is old says nothing about any of them.
	w.wp.companion.UpdatesCheckedAt = new(time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC))
	h = w.site(true)
	for slug, comp := range byslug(h) {
		if comp.UpdateKnown && slug != ownSlug {
			t.Errorf("%s known from an old check", slug)
		}
	}
}

// A site's own theme can have the folder name of a wordpress.org theme. Its
// updates are taken only when the authors match.
func TestThemeWithAWordPressOrgNameIsNotUpdatedByMistake(t *testing.T) {
	w := newWorld(t, core.Profile{})
	w.wp.admin, w.wp.version = true, "7.2"
	w.wp.plugins = []core.SiteComponent{{Slug: "hello-dolly/hello", Name: "Hello Dolly", Version: "1.7.2"}}
	w.wp.themes = []core.SiteComponent{
		{Slug: "twentytwentyfive", Name: "Our Paper", Version: "1.0", Active: true, Author: "Local Web Agency"},
		{Slug: "twentytwentyfour", Name: "TT4", Version: "1.7", Author: "the WordPress team"},
	}
	w.checkOrg(true)
	h := w.site(true)
	c := byslug(h)
	if own := c["twentytwentyfive"]; own.Update != "" || own.UpdateKnown {
		t.Errorf("the site's own theme got wordpress.org's update: %+v", own)
	}
	if tt4 := c["twentytwentyfour"]; !tt4.UpdateKnown || tt4.Update != "" {
		t.Errorf("the real theme: %+v", tt4)
	}
	if i := issueTitled(h.Issues, "Some updates are not known"); i == nil || !strings.Contains(i.Detail, "Our Paper") || h.UpdatesKnown {
		t.Errorf("issues %+v", h.Issues)
	}

	// Same author: the update counts. No author to compare: not trusted.
	w.wp.themes[0].Author = "The WordPress Team"
	if tt5 := byslug(w.site(true))["twentytwentyfive"]; tt5.Update != "1.6" || !tt5.UpdateKnown {
		t.Errorf("same author: %+v", tt5)
	}
	w.wp.themes[0].Author = ""
	if tt5 := byslug(w.site(true))["twentytwentyfive"]; tt5.Update != "" || tt5.UpdateKnown {
		t.Errorf("no author: %+v", tt5)
	}
}
