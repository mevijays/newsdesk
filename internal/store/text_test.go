package store

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"newsdesk/internal/core"
)

func TestPlainText(t *testing.T) {
	for in, want := range map[string]string{
		`<!-- wp:paragraph {"className":"secret>"} --><p>One</p><!-- /wp:paragraph --><p>Two</p>`: "One Two",
		`<strong>W</strong>ord<br>next`:                       "Word next",
		`AT&amp;T &lt;b&gt; caf&eacute;&nbsp;&#8220;x&#8221;`: "AT&T <b> café “x”",
		`<img alt="a > b" src='x'>after`:                      "after",
		`3 < 4 and 5 > 4`:                                     "3 < 4 and 5 > 4",
		`a<SCRIPT>var x = "<p>hidden</p>"</Script>b`:          "a b",
		`a<style>p{}`:                                         "a",
		`end <!-- never closed <p>x</p>`:                      "end",
		`tail <b`:                                             "tail <b",
		`<a href="broken>link</a> text`:                       "link text",
		`co&shy;operate`:                                      "cooperate",
		"":                                                    "",
	} {
		if got := strings.Join(strings.Fields(plainText(in)), " "); got != want {
			t.Errorf("plainText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlainTextIsLinearOnBrokenMarkup(t *testing.T) {
	start := time.Now()
	for _, s := range []string{"<a", `<a b="`, `<a b=">`, "<", "<!--", "<script>", "</"} {
		plainText(strings.Repeat(s, 1<<20/len(s)))
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestSearch(t *testing.T) {
	d := testDB(t)
	for id, p := range map[string]core.Post{
		"covid":  {Title: "COVID-19 cases rise", Content: `<!-- wp:paragraph {"dropCap":true} --><p>Hospitals in <em>Pune</em>&nbsp;are full &amp; tired</p><!-- /wp:paragraph -->`},
		"hindi":  {Title: "दिल्ली में भारी बारिश", Content: "<p>स\u0921\u093cकों पर पानी</p>"}, // ड + nukta
		"tamil":  {Title: "சென்னையில் மழை"},
		"arabic": {Title: "أخبار اليوم", Tags: []string{"سياسة"}},
		"french": {Title: "Élections à l'Assemblée", Tags: []string{"Emmanuel Macron", "R&D"}},
		"ops":    {Title: `He said "NOT AND OR NEAR" today`},
	} {
		p.ID, p.ProfileID = id, "a"
		must(d.SavePost(ctx, p))(t)
	}
	for q, want := range map[string]string{
		"covid":        "covid",
		"covid-19":     "covid",
		"19-covid":     "", // a hyphenated word is a phrase
		"cases cov":    "covid",
		"cov cases":    "", // only the last word may be incomplete
		"pune":         "covid",
		"dropCap":      "",
		"paragraph":    "",
		"amp":          "",
		"nbsp":         "",
		"दिल्ली":       "hindi",
		"दिल":          "hindi",
		"बारिश दिल्ली": "hindi",
		"दल":           "",      // vowel signs matter
		"स\u095cक":     "hindi", // precomposed
		"दिल्\u200dली": "hindi", // with a joiner
		"சென்னை":       "tamil",
		"اليوم":        "arabic",
		"سياسة":        "arabic",
		"elections":    "french",
		"e\u0301lec":   "french", // decomposed accent
		"assemblee":    "french",
		"macron":       "french",
		"R&D":          "french",
		`"NOT`:         "ops",
		"NOT AND OR":   "ops",
		"NEAR(a b)":    "",
		`said "not`:    "ops",
		"title:covid":  "",
		`"`:            "",
		"***":          "",
		"-":            "",
	} {
		ids := []string{}
		p := must(d.ListPosts(ctx, core.PostFilter{Search: q}))(t)
		for _, i := range p.Items {
			ids = append(ids, i.ID)
		}
		if got := strings.Join(ids, " "); got != want || p.Total != len(ids) || p.Items == nil {
			t.Errorf("search %q: got %q, want %q", q, got, want)
		}
	}
	equal(t, must(d.ListPosts(ctx, core.PostFilter{Search: " \t"}))(t).Total, 6)
}

func TestSearchHindiAndHinglish(t *testing.T) {
	d := testDB(t)
	for id, p := range map[string]core.Post{
		"hindi": {Title: "प्रधानमंत्री ने किया उद्घाटन", Content: "<!-- wp:paragraph --><p>नई दिल्ली।&nbsp;किसानों की <strong>माँ</strong>ग पूरी हुई।</p><!-- /wp:paragraph -->", Tags: []string{"राजनीति"}},
		"mixed": {Title: "IPL 2026: मुंबई ने जीता Final मैच", Content: "<p>Wankhede स्टेडियम में COVID-19 के नियम</p>"},
		"latin": {Title: "Kisan andolan ka naya mod", Content: "<p>Sarkar ne kaha ki baat-cheet jaari hai</p>"},
	} {
		p.ID, p.ProfileID = id, "a"
		must(d.SavePost(ctx, p))(t)
	}
	for q, want := range map[string]string{
		// whole words
		"प्रधानमंत्री": "hindi",
		"दिल्ली":       "hindi", // followed by a danda
		"माँग":         "hindi", // across an inline tag
		"राजनीति":      "hindi",
		// the last word may be incomplete, at any vowel sign or virama
		"प्र":      "hindi",
		"प्रधानमं": "hindi",
		"नई दि":    "hindi",
		"उद्घाटन प्रधान": "hindi",
		"मुं": "mixed",
		// but an earlier one may not, and letters inside a word are not words
		"प्रधान उद्घाटन": "",
		"धानमंत्री":      "",
		"मबई":            "",
		// Devanagari and Latin together
		"IPL मुंबई":       "mixed",
		"मुंबई fin":       "mixed",
		"final मै":        "mixed",
		"wankhede स्टेडि": "mixed",
		"covid-19 नियम":   "mixed",
		"IPL दिल्ली":      "",
		// Hindi in Latin letters
		"kisan ando":  "latin",
		"baat-cheet":  "latin",
		"SARKAR kaha": "latin",
	} {
		ids := []string{}
		for _, i := range must(d.ListPosts(ctx, core.PostFilter{Search: q}))(t).Items {
			ids = append(ids, i.ID)
		}
		if got := strings.Join(ids, " "); got != want {
			t.Errorf("search %q: got %q, want %q", q, got, want)
		}
	}
}

func TestSearchNeverFailsOnOddInput(t *testing.T) {
	d := testDB(t)
	must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a", Title: "x"}))(t)
	inputs := []string{"\x00", "a\x00b", "\xff\xfe", `""""`, `a"b"c"`, "a* b*", "^a", "{title}: a", "a + b", "-a", "(", "a)", "'; DROP TABLE posts; --",
		"\u0301", "\u200d", "😀", "1²", "\U0001E900\U0001E922", "\U00016EA0", "\ue000",
		strings.Repeat("a ", 5000), strings.Repeat("a-", 5000), strings.Repeat("a", 100000), strings.Repeat(`"`, 5000)}
	// The first character of every range that counts as part of a word, including
	// ranges newer than SQLite's own tables.
	for _, table := range []*unicode.RangeTable{unicode.L, unicode.M, unicode.N, unicode.Co} {
		for _, r := range table.R16 {
			inputs = append(inputs, string(rune(r.Lo)))
		}
		for _, r := range table.R32 {
			inputs = append(inputs, "x "+string(rune(r.Lo))+" x")
		}
	}
	for _, in := range inputs {
		if _, err := d.ListPosts(ctx, core.PostFilter{Search: in}); err != nil {
			t.Errorf("search %.40q: %v", in, err)
		}
	}
}

func TestSearchIndexFollowsThePost(t *testing.T) {
	d := testDB(t)
	find := func(q string, want int) {
		t.Helper()
		if n := must(d.ListPosts(ctx, core.PostFilter{Search: q}))(t).Total; n != want {
			t.Errorf("%q: %d results, want %d", q, n, want)
		}
	}
	p := must(d.SavePost(ctx, core.Post{ID: "p", ProfileID: "a", Title: "alpha"}))(t)
	stale := p
	p.Title = "beta"
	must(d.SavePost(ctx, p))(t)
	stale.Title = "gamma"
	_, err := d.SavePost(ctx, stale)
	wantErr(t, err, core.ErrStale)
	find("alpha", 0)
	find("beta", 1)
	find("gamma", 0)
	if n := count(t, d, `SELECT count(*) FROM posts_fts`); n != 1 {
		t.Errorf("%d index rows for one post", n)
	}
	// A failing index update must undo the save.
	must(d.db.Exec(`ALTER TABLE posts_fts RENAME TO hidden`))(t)
	if _, err := d.SavePost(ctx, core.Post{ID: "q", ProfileID: "a", Title: "delta"}); err == nil {
		t.Fatal("saved without index")
	}
	_, err = d.GetPost(ctx, "q")
	wantErr(t, err, core.ErrNotFound)
}

func TestSearchStillMatchesAfterVacuum(t *testing.T) {
	d := testDB(t)
	for i := range 20 {
		must(d.SavePost(ctx, core.Post{ID: fmt.Sprint(i), ProfileID: "a", Title: fmt.Sprintf("story%02d", i)}))(t)
	}
	for i := range 10 {
		ok(t, d.DeletePost(ctx, fmt.Sprint(i)))
	}
	must(d.db.Exec(`VACUUM`))(t)
	equal(t, must(d.ListPosts(ctx, core.PostFilter{Search: "story15"}))(t).Items[0].ID, "15")
}
