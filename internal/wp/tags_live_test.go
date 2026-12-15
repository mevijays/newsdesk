package wp

import (
	"slices"
	"testing"

	"newsdesk/internal/core"
)

// TopTags and TagsByID read only what they are asked for, and agree with the
// full list. Read only: nothing is created on the sites.
func TestLiveTopTagsAndTagsByID(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		cred := l.cred("editor")
		all, err := l.client.ListTerms(t.Context(), cred, "post_tag")
		if err != nil || len(all) < 3 {
			t.Fatalf("all tags: %d %v", len(all), err)
		}
		top, total, err := l.client.TopTags(t.Context(), cred, 2)
		if err != nil || len(top) != 2 || total != len(all) {
			t.Fatalf("top 2: %d of %d (site has %d) %v", len(top), total, len(all), err)
		}
		if top[0].Count < top[1].Count {
			t.Errorf("not most used first: %+v", top)
		}
		whole, total, err := l.client.TopTags(t.Context(), cred, 100000)
		if err != nil || len(whole) != len(all) || total != len(all) {
			t.Fatalf("all through TopTags: %d of %d %v", len(whole), total, err)
		}
		ids := []int64{all[len(all)-1].WPID, all[0].WPID, 999999999}
		got, err := l.client.TagsByID(t.Context(), cred, ids)
		if err != nil || len(got) != 2 {
			t.Fatalf("by ID: %+v %v", got, err)
		}
		for _, g := range got {
			i := slices.IndexFunc(all, func(a core.Term) bool { return a.WPID == g.WPID })
			if i < 0 || all[i].Name != g.Name {
				t.Errorf("tag %d: %q is not as in the full list", g.WPID, g.Name)
			}
		}
	})
}
