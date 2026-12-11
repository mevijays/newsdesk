package syncer

import (
	"slices"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestBaseSlug(t *testing.T) {
	for in, want := range map[string]string{"x": "x", "x__trashed": "x", "x__trashed-2": "x", "x__trashed-12": "x",
		"x-2": "x-2", "__trashed-x": "__trashed-x", "चुनाव-नतीजे__trashed-3": "चुनाव-नतीजे"} {
		if got := baseSlug(in); got != want {
			t.Errorf("baseSlug(%q) = %q", in, got)
		}
	}
}

func TestJudge(t *testing.T) {
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	base := core.RemotePost{ID: 1, Title: "A &amp; B", Content: "text", Slug: "a-b", Status: core.StatusPublish, Date: day, Categories: []int64{1}}
	with := func(change func(*core.RemotePost)) core.RemotePost {
		r := base
		r.Categories = slices.Clone(base.Categories)
		change(&r)
		return r
	}
	cases := []struct {
		name            string
		site, want      core.RemotePost
		attempt         *core.RemotePost
		conflict, their []field
		ours            bool
	}{
		{"nothing changed", base, base, nil, nil, nil, false},
		{"only here", base, with(func(r *core.RemotePost) { r.Content = "mine" }), nil, nil, nil, false},
		{"only there", with(func(r *core.RemotePost) { r.Title = "C" }), base, nil, nil, []field{fTitle}, false},
		{"both, other fields", with(func(r *core.RemotePost) { r.Title = "C" }), with(func(r *core.RemotePost) { r.Content = "mine" }), nil, nil, []field{fTitle}, false},
		{"both, same field", with(func(r *core.RemotePost) { r.Content = "theirs" }), with(func(r *core.RemotePost) { r.Content = "mine" }), nil, []field{fContent}, nil, false},
		{"both, same change", with(func(r *core.RemotePost) { r.Content = "same" }), with(func(r *core.RemotePost) { r.Content = "same" }), nil, nil, nil, false},
		{"our lost attempt, filtered", with(func(r *core.RemotePost) { r.Content = "<p>mine</p>" }), with(func(r *core.RemotePost) { r.Content = "<p>mine</p><script>x</script>" }),
			new(with(func(r *core.RemotePost) { r.Content = "<p>mine</p><script>x</script>" })), nil, nil, true},
		{"title escaped for authors", with(func(r *core.RemotePost) { r.Title = "A &amp; B" }), with(func(r *core.RemotePost) { r.Title = "A & B" }), nil, nil, nil, false},
		{"trashed suffix", with(func(r *core.RemotePost) { r.Slug = "a-b__trashed-2" }), base, nil, nil, nil, false},
		{"cron published it", with(func(r *core.RemotePost) { r.Status = core.StatusPublish }),
			with(func(r *core.RemotePost) { r.Status = core.StatusPublish }), nil, nil, nil, false},
	}
	future := base
	future.Status = core.StatusFuture
	for _, c := range cases {
		b := base
		if c.name == "cron published it" {
			b = future
		}
		v := judge(c.site, &b, c.attempt, c.want)
		if !slices.Equal(v.conflict, c.conflict) || !slices.Equal(v.theirs, c.their) || v.ours != c.ours {
			t.Errorf("%s: conflict %v theirs %v ours %v", c.name, names(v.conflict), names(v.theirs), v.ours)
		}
	}
}

func TestPlanNewStoryNeverPublishesUnderTheTemporarySlug(t *testing.T) {
	r := core.RemotePost{ID: 5, Slug: draftSlug("x"), Status: core.StatusDraft, Title: "T", Content: "c"}
	want := core.RemotePost{Title: "T", Content: "c", Status: core.StatusPublish}
	w, final := plan(r, want, map[field]bool{})
	if final || w.Status != nil || w.Slug == nil || *w.Slug != "" {
		t.Fatalf("first write %+v final %v", w, final)
	}
	r.Slug = ""
	w, final = plan(r, want, map[field]bool{fSlug: true})
	if !final || w.Status == nil || *w.Status != core.StatusPublish || w.Date == nil || !w.Date.IsZero() {
		t.Fatalf("second write %+v final %v", w, final)
	}
}
