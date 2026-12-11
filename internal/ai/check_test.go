package ai

import (
	"slices"
	"strings"
	"testing"

	"newsdesk/internal/core"
)

func TestUTF16Length(t *testing.T) {
	for s, want := range map[string]int{"": 0, "abc": 3, "नमस्ते": 6, "😀": 2, "👍🏽": 4, "👨‍👩‍👧": 8, "₹": 1, "\u0958": 1, "\u0915\u093c": 2} {
		if got := u16(s); got != want {
			t.Errorf("%q: %d, want %d", s, got, want)
		}
	}
}

func TestOccurrencesKeepLettersWhole(t *testing.T) {
	cases := []struct {
		text, find string
		want       []int
	}{
		{"कि कहा", "क", []int{7}},   // not the क of कि, which has a vowel sign after it
		{"किताब", "कि", []int{0}},   // a whole syllable is fine
		{"क्षेत्र", "क", nil},       // क followed by virama joins the next letter
		{"क्षेत्र", "्ष", nil},      // nor may a find start after a virama
		{"फ़िल्म", "फ", nil},        // nukta belongs to the letter
		{"👍🏽 ok 👍", "👍", []int{12}}, // not the thumb with a skin tone
		{"a👨‍👩‍👧b", "👨", nil},       // part of a family emoji
		{"the the", "the", []int{0, 4}},
	}
	for _, c := range cases {
		if got := occurrences(c.text, c.find); !slices.Equal(got, c.want) {
			t.Errorf("%q in %q: %v, want %v", c.find, c.text, got, c.want)
		}
	}
}

func TestLocateNuktaForms(t *testing.T) {
	text := "यह ज़रूरी है"
	start, end, ok := locate(text, "ज़रूरी", "")
	if !ok || text[start:end] != "ज़रूरी" {
		t.Fatal(start, end, ok)
	}
	if _, _, ok := locate("a b a", "a", ""); ok {
		t.Fatal("ambiguous find placed without context")
	}
	if s, _, ok := locate("a b a c", "a", "a c"); !ok || s != 4 {
		t.Fatal(s, ok)
	}
}

func TestQuoted(t *testing.T) {
	text := `He said “yes” and ‘no’, didn’t he? "Fine." «ok» उन्होंने कहा, “हम तैयार हैं।”`
	var got []string
	for _, q := range quoted(text) {
		got = append(got, text[q[0]:q[1]])
	}
	want := []string{"“yes”", "‘no’", `"Fine."`, "«ok»", "“हम तैयार हैं।”"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	if q := quoted("It’s the writer’s story"); len(q) != 0 {
		t.Fatal("apostrophes read as quotes")
	}
}

func TestDropReasons(t *testing.T) {
	cases := []struct {
		para, find, replace, kind, lang, want string
	}{
		{"Teh cat", "Teh", "The", "spelling", core.LangEnglish, ""},
		{"cost 5 lakh", "5 lakh", "500,000", "style", core.LangEnglish, "numbers"},
		{"cost five lakh", "five", "six", "grammar", core.LangEnglish, "numbers"},
		{"कुल ५ लोग", "५", "5", "style", core.LangHindi, "numbers"},
		{"He said “we won” today", "won", "win", "grammar", core.LangEnglish, "quote"},
		{"It's here", "It's", "It is", "style", core.LangEnglish, ""},
		{"Mantri ne kaha", "kaha", "कहा", "spelling", core.LangHinglish, "script"},
		{"रिपोर्ट आई", "रिपोर्ट", "report", "style", core.LangHindi, "script"},
		{"Yeh bahut accha hai", "bahut accha", "very good", "clarity", core.LangHinglish, "hinglish"},
		{"Yeh bahut accha hai", "hai", "he", "spelling", core.LangAuto, "hinglish"},
		{"The match was on Monday", "Monday", "Somvar", "spelling", core.LangEnglish, "translation"},
		{"The goverment said", "goverment", "government", "spelling", core.LangEnglish, ""},
		{"Short", "Short", strings.Repeat("long ", 30), "clarity", core.LangEnglish, "too much"},
		{"Same", "Same", "Same", "style", core.LangEnglish, "empty"},
	}
	for _, c := range cases {
		start := strings.Index(c.para, c.find)
		if got := dropReason(c.para, start, start+len(c.find), c.find, c.replace, c.kind, c.lang); got != c.want {
			t.Errorf("%q→%q: %q, want %q", c.find, c.replace, got, c.want)
		}
	}
}

func TestDetectLanguage(t *testing.T) {
	for text, want := range map[string]string{
		"सरकार ने नई योजना की घोषणा की":                                                        core.LangHindi,
		"Sarkar ne nayi yojana ka elaan kiya hai":                                              core.LangHinglish,
		"Kya aap aaj aa rahe ho?":                                                              core.LangHinglish,
		"The government announced a new scheme on Monday.":                                     core.LangEnglish,
		"Main road par traffic jam was reported to the police by the residents of the colony.": core.LangEnglish,
	} {
		if got := detectLanguage(text); got != want {
			t.Errorf("%q: %s, want %s", text, got, want)
		}
	}
}

func TestThinkFilter(t *testing.T) {
	for _, pieces := range [][]string{
		{"<thi", "nk>secret", " more</th", "ink>\n\nHello", " world"},
		{"  <think>", "x</think>Hello world"},
		{"Hello", " world"},
		{"<", "Hello world"[0:0], "Hello world"},
	} {
		var f thinkFilter
		var out strings.Builder
		for _, p := range pieces {
			out.WriteString(f.write(p))
		}
		want := "Hello world"
		if pieces[0] == "<" {
			want = "<Hello world"
		}
		if out.String() != want {
			t.Errorf("%q: %q", pieces, out.String())
		}
	}
}

func TestParseOptions(t *testing.T) {
	got := parseOptions("<think>x</think>Headline 1: \"First one\"\n\n१. दूसरा शीर्षक\n“Third”\nFirst one\n## Fourth line", 5)
	if want := []string{"First one", "दूसरा शीर्षक", "Third", "Fourth line"}; !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestSealedKey(t *testing.T) {
	sealed := SealKey("https://API.example.com/v1", "sk-1")
	for base, want := range map[string]string{
		"https://api.example.com/v2":     "sk-1",
		"https://api.example.com:443/v1": "sk-1",
		"http://api.example.com/v1":      "",
		"https://api.example.com:8443":   "",
		"https://evil.example/v1":        "",
	} {
		if got, _ := openKey(sealed, base); got != want {
			t.Errorf("%s: %q", base, got)
		}
	}
	if k, other := openKey("plain-old-value", "https://x"); k != "" || !other {
		t.Fatal("an unsealed value was used")
	}
	if strings.Contains(sealed, "API.example") {
		t.Fatal(sealed)
	}
}
