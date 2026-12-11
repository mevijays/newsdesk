package syncer

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"newsdesk/internal/core"
)

// SEO fields live in Post.Meta "seo" and reach the site through the companion
// plugin, only for profiles that found it.

// seoWorld is a world whose site has the companion with the given SEO plugin
// ("" for none at all) and whose profile knows it when known is set.
func seoWorld(t *testing.T, role, plugin string, known bool) *world {
	w := newWorld(t, role)
	w.site.seo = plugin
	var err error
	if w.prof, err = w.db.PatchProfile(t.Context(), w.prof.ID, func(p *core.Profile) error {
		p.HasCompanion = known
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return w
}

func seoMeta(title, desc, key string) func(*core.Post) {
	return func(p *core.Post) {
		p.Meta = json.RawMessage(`{"language":"hi","seo":{"title":"` + title + `","description":"` + desc + `","focusKeyword":"` + key + `"}}`)
	}
}

func (w *world) setSEO(id string, title string) {
	w.edit(id, func(p *core.Post) {
		seo := seoOf(p.Meta)
		if seo == nil {
			seo = &core.SEOFields{}
		}
		seo.Title = title
		p.Meta = withSEO(p.Meta, seo)
	})
}

func (w *world) publishedSEO(title string) core.Post {
	w.t.Helper()
	p := w.newPost(title, para("text"), seoMeta("चुनाव नतीजे", "Aaj ke results", "chunav"))
	w.submit(p.ID, core.StatusPublish, nil)
	w.run()
	p = w.get(p.ID)
	if p.SyncState != core.SyncSynced {
		w.t.Fatalf("not published: %s %+v", p.SyncState, p.SyncIssue)
	}
	return p
}

func TestSEOSentWithCompanion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := seoWorld(t, "author", "yoast", true)
		p := w.publishedSEO("Results")
		r := w.site.post(p.WPID)
		if r.SEO == nil || *r.SEO != (core.SEOFields{Plugin: "yoast", Title: "चुनाव नतीजे", Description: "Aaj ke results", FocusKeyword: "chunav"}) {
			t.Fatalf("site SEO %+v", r.SEO)
		}
		var meta struct {
			Language string         `json:"language"`
			SEO      core.SEOFields `json:"seo"`
		}
		if err := json.Unmarshal(p.Meta, &meta); err != nil || meta.Language != "hi" || meta.SEO.Plugin != "yoast" || meta.SEO.Title != "चुनाव नतीजे" {
			t.Fatalf("meta %s, %v", p.Meta, err)
		}

		// A change of the SEO fields alone is sent, and only that.
		w.setSEO(p.ID, "<b>Final</b>   results")
		calls := w.site.callCount()
		w.submit(p.ID, core.StatusPublish, nil)
		w.run()
		got := w.get(p.ID)
		if r := w.site.post(p.WPID); r.SEO.Title != "Final results" || got.SyncState != core.SyncSynced || seoOf(got.Meta).Title != "Final results" {
			t.Fatalf("site %+v local %s %s", r.SEO, got.SyncState, got.Meta)
		}
		if w.site.callCount() == calls {
			t.Error("nothing was sent")
		}
	})
}

func TestSEOWithoutCompanion(t *testing.T) {
	for _, tc := range []struct {
		name   string
		plugin string
		known  bool
	}{
		{"profile does not know the plugin", "yoast", false},
		{"site has no companion", "", true},
		{"site has no SEO plugin", "none", true},
		{"neither", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := seoWorld(t, "editor", tc.plugin, tc.known)
				p := w.publishedSEO("Quiet")
				r := w.site.post(p.WPID)
				if r.SEO != nil && (r.SEO.Title != "" || r.SEO.Description != "") {
					t.Fatalf("SEO reached the site: %+v", r.SEO)
				}
				if seo := seoOf(p.Meta); seo == nil || seo.Title != "चुनाव नतीजे" {
					t.Fatalf("the writer's SEO fields were lost: %s", p.Meta)
				}
				// Changing them is not a reason to send, and gives no endless retries.
				w.setSEO(p.ID, "other")
				w.submit(p.ID, core.StatusPublish, nil)
				w.run()
				if got := w.get(p.ID); got.SyncState != core.SyncSynced || got.SyncIssue != nil {
					t.Fatalf("%s %+v", got.SyncState, got.SyncIssue)
				}
			})
		})
	}
}

// seoChangedOnSite publishes a story, then has the desk change its SEO title on
// the site while the writer changes it here.
func seoChangedOnSite(t *testing.T, mine func(w *world, id string)) (*world, core.Post) {
	w := seoWorld(t, "editor", "yoast", true)
	p := w.publishedSEO("Budget")
	time.Sleep(time.Minute)
	w.site.edit(p.WPID, func(r *core.RemotePost) {
		r.SEO = &core.SEOFields{Title: "Desk title", Description: "Aaj ke results", FocusKeyword: "chunav"}
	})
	mine(w, p.ID)
	w.submit(p.ID, core.StatusPublish, nil)
	w.run()
	return w, w.get(p.ID)
}

func TestSEOConflictAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := seoChangedOnSite(t, func(w *world, id string) { w.setSEO(id, "Reporter title") })
		if p.SyncState != core.SyncConflict || p.Theirs == nil || p.Theirs.SEO.Title != "Desk title" {
			t.Fatalf("%s %+v", p.SyncState, p.SyncIssue)
		}
		if !slices.Contains([]string{p.SyncIssue.Detail}, issueConflict([]string{"SEO fields"}).Detail) {
			t.Errorf("issue %+v", p.SyncIssue)
		}
		if r := w.site.post(p.WPID); r.SEO.Title != "Desk title" {
			t.Fatalf("site overwritten: %+v", r.SEO)
		}
		got, _, err := w.engine().Resolve(context.Background(), p.ID, core.ResolveMine)
		if err != nil {
			t.Fatal(err)
		}
		w.run()
		got = w.get(got.ID)
		if r := w.site.post(p.WPID); r.SEO.Title != "Reporter title" || got.SyncState != core.SyncSynced {
			t.Fatalf("resolve mine: site %+v local %s", r.SEO, got.SyncState)
		}
	})
}

func TestSEOConflictResolveTheirs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := seoChangedOnSite(t, func(w *world, id string) { w.setSEO(id, "Reporter title") })
		got, _, err := w.engine().Resolve(context.Background(), p.ID, core.ResolveTheirs)
		if err != nil {
			t.Fatal(err)
		}
		if seo := seoOf(got.Meta); seo == nil || seo.Title != "Desk title" || got.SyncState != core.SyncSynced {
			t.Fatalf("%s %s", got.Meta, got.SyncState)
		}
	})
}

func TestSEOChangedOnlyOnSite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := seoChangedOnSite(t, func(w *world, id string) {
			w.edit(id, func(p *core.Post) { p.Content = para("new text") })
		})
		r := w.site.post(p.WPID)
		if p.SyncState != core.SyncSynced || r.Content != para("new text") || r.SEO.Title != "Desk title" || seoOf(p.Meta).Title != "Desk title" {
			t.Fatalf("local %s %s, site %q %+v", p.SyncState, p.Meta, r.Content, r.SEO)
		}
	})
}

func TestSEOPulled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := seoWorld(t, "editor", "yoast", true)
		p := w.publishedSEO("Weather")
		time.Sleep(time.Minute)
		w.site.edit(p.WPID, func(r *core.RemotePost) {
			r.SEO = &core.SEOFields{Title: "Monsoon", Description: "Barish", FocusKeyword: "monsoon"}
		})
		w.start()
		time.Sleep(6 * time.Minute)
		w.settle()
		w.stop()
		got := w.get(p.ID)
		if seo := seoOf(got.Meta); seo == nil || *seo != (core.SEOFields{Plugin: "yoast", Title: "Monsoon", Description: "Barish", FocusKeyword: "monsoon"}) || got.SyncState != core.SyncSynced {
			t.Fatalf("%s %s", got.Meta, got.SyncState)
		}
		var meta map[string]any
		if json.Unmarshal(got.Meta, &meta) != nil || meta["language"] != "hi" {
			t.Errorf("other meta lost: %s", got.Meta)
		}
	})
}

func TestSEOJudge(t *testing.T) {
	seo := func(title string) *core.SEOFields { return &core.SEOFields{Plugin: "yoast", Title: title} }
	base := core.RemotePost{Title: "T", SEO: seo("a")}
	for _, tc := range []struct {
		name           string
		site, want     *core.SEOFields
		conflict, keep bool
	}{
		{"unchanged", seo("a"), seo("b"), false, false},
		{"both changed", seo("c"), seo("b"), true, false},
		{"site only", seo("c"), seo("a"), false, true},
		{"same change", seo("b"), seo("b"), false, false},
		{"no companion now", nil, seo("b"), false, false},
		{"nothing asked", seo("c"), nil, false, false},
		{"no SEO plugin", &core.SEOFields{Plugin: seoNone}, seo("b"), false, false},
	} {
		r, want := base, base
		r.SEO, want.SEO = tc.site, tc.want
		v := judge(r, &base, nil, want)
		if (len(v.conflict) > 0) != tc.conflict || (len(v.theirs) > 0) != tc.keep {
			t.Errorf("%s: %+v", tc.name, v)
		}
	}
	// A lost write of ours that the plugin cleaned is recognised as ours.
	r, attempt := base, base
	r.SEO, attempt.SEO = seo("Final results"), seo("<b>Final</b> results")
	if v := judge(r, &base, &attempt, attempt); len(v.conflict) > 0 || !v.ours {
		t.Errorf("cleaned attempt: %+v", v)
	}
}
