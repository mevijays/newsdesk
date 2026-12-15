package ai

import (
	"testing"

	"newsdesk/internal/core"
)

// Small models often number the headline 0 and then quote the first paragraph.
// The suggestion must still land, in the paragraph that has the text.
func TestPlaceWithAWrongParagraphNumber(t *testing.T) {
	chunk := []reviewItem{
		{n: 0, key: "title", text: "Farm policy"},
		{n: 1, key: "p1", text: "The goverment anounced a new polcy for farmers."},
		{n: 2, key: "p2", text: "The goverment said more later."},
	}
	for _, tc := range []struct {
		name string
		rs   rawSuggestion
		key  string
		ok   bool
	}{
		{"right number", rawSuggestion{P: 1, Find: "anounced", Replace: "announced", Kind: "spelling"}, "p1", true},
		{"headline's number, text from paragraph 1", rawSuggestion{P: 0, Find: "polcy", Replace: "policy", Kind: "spelling"}, "p1", true},
		{"number out of range", rawSuggestion{P: 9, Find: "anounced", Replace: "announced", Kind: "spelling"}, "p1", true},
		{"right number, text in two paragraphs", rawSuggestion{P: 2, Find: "goverment", Replace: "government", Kind: "spelling"}, "p2", true},
		{"wrong number, text in two paragraphs", rawSuggestion{P: 0, Find: "goverment", Replace: "government", Kind: "spelling"}, "", false},
		{"text nowhere", rawSuggestion{P: 1, Find: "tractor", Replace: "tractors", Kind: "spelling"}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := place(chunk, tc.rs, core.LangEnglish)
			if ok != tc.ok || ok && got.Key != tc.key {
				t.Fatalf("placed %v in %q, want %v in %q", ok, got.Key, tc.ok, tc.key)
			}
		})
	}
}
