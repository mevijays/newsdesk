package store

import (
	"html"
	"strings"
	"unicode"
)

// Elements that do not separate words: <b>W</b>ord is one word, while
// <li>one</li><li>two</li> is two.
var inlineTags = func() map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields("a abbr b bdi bdo big cite code del dfn em font i ins kbd label mark q s samp small span strong sub sup time tt u var wbr") {
		m[t] = true
	}
	return m
}()

// plainText reduces block markup to the words a reader sees.
func plainText(s string) string {
	var b strings.Builder
	quotes := true
	for s != "" {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			break
		}
		b.WriteString(s[:i])
		s = s[i:]
		if strings.HasPrefix(s, "<!--") {
			// Block delimiters and their JSON attributes.
			_, rest, ok := strings.Cut(s, "-->")
			if !ok {
				s = ""
			} else {
				s = rest
			}
			continue
		}
		if !startsTag(s) { // a plain "<", as in "3 < 4"
			b.WriteByte('<')
			s = s[1:]
			continue
		}
		end := tagEnd(s, quotes)
		if end < 0 && quotes {
			// An unclosed quote. Ignore quotes from here on, which also keeps
			// broken markup from being scanned to its end again for every tag.
			quotes = false
			end = tagEnd(s, quotes)
		}
		if end < 0 {
			break
		}
		name := tagName(s[1:end])
		if !inlineTags[strings.TrimPrefix(name, "/")] {
			b.WriteByte(' ')
		}
		s = s[end:]
		if name == "script" || name == "style" {
			if j := indexFold(s, "</"+name); j >= 0 {
				s = s[j:]
			} else {
				s = ""
			}
		}
	}
	b.WriteString(s)
	return foldText(html.UnescapeString(b.String()))
}

func startsTag(s string) bool {
	return len(s) > 1 && (isASCIILetter(s[1]) || s[1] == '/' || s[1] == '!' || s[1] == '?')
}

// tagEnd returns the index after the ">" closing the tag at the start of s, or
// -1. With quotes set, a ">" inside a quoted attribute does not count.
func tagEnd(s string, quotes bool) int {
	var quote byte
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '>':
			return i + 1
		case quotes && (c == '"' || c == '\'') && s[i-1] == '=':
			quote = c
		}
	}
	return -1
}

func tagName(s string) string {
	i := 0
	if strings.HasPrefix(s, "/") {
		i = 1
	}
	for i < len(s) && (isASCIILetter(s[i]) || s[i] >= '0' && s[i] <= '9' || s[i] == '-') {
		i++
	}
	return strings.ToLower(s[:i])
}

func isASCIILetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }

// indexFold finds an ASCII lower-case needle regardless of case.
func indexFold(s, needle string) int {
	for i := 0; i+len(needle) <= len(s); i++ {
		if strings.EqualFold(s[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

// textFolder makes equal words compare equal where keyboards produce different
// code points. Invisible joiners and soft hyphens are dropped, and the Indic
// letters that exist both precomposed and as letter plus nukta are decomposed.
var textFolder = strings.NewReplacer(
	"\u00ad", "", "\u200c", "", "\u200d", "", "\u2060", "", "\ufeff", "",
	"\u0929", "\u0928\u093c", "\u0931", "\u0930\u093c", "\u0934", "\u0933\u093c",
	"\u0958", "\u0915\u093c", "\u0959", "\u0916\u093c", "\u095a", "\u0917\u093c", "\u095b", "\u091c\u093c",
	"\u095c", "\u0921\u093c", "\u095d", "\u0922\u093c", "\u095e", "\u092b\u093c", "\u095f", "\u092f\u093c",
	"\u09dc", "\u09a1\u09bc", "\u09dd", "\u09a2\u09bc", "\u09df", "\u09af\u09bc",
	"\u0a33", "\u0a32\u0a3c", "\u0a36", "\u0a38\u0a3c", "\u0a59", "\u0a16\u0a3c",
	"\u0a5a", "\u0a17\u0a3c", "\u0a5b", "\u0a1c\u0a3c", "\u0a5e", "\u0a2b\u0a3c",
)

func foldText(s string) string {
	s = textFolder.Replace(strings.ToValidUTF8(s, " "))
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) { // a NUL would end the text early inside FTS5
			return ' '
		}
		return r
	}, s)
}

// ftsQuery turns what the user typed into an FTS5 expression: every word must
// occur and the last one may be incomplete. Words are passed as quoted strings,
// so nothing is read as an operator, and FTS5 splits "covid-19" into a phrase by
// itself. It returns "" if there is no word to look for.
func ftsQuery(input string) string {
	const maxRunes, maxWords = 500, 32 // a pasted article must not become a huge query
	if r := []rune(input); len(r) > maxRunes {
		input = string(r[:maxRunes])
	}
	var words []string
	for _, w := range strings.Fields(foldText(input)) {
		if len(words) < maxWords && strings.ContainsFunc(w, isWordRune) {
			words = append(words, `"`+strings.ReplaceAll(w, `"`, `""`)+`"`)
		}
	}
	if len(words) == 0 {
		return ""
	}
	return strings.Join(words, " ") + " *"
}

// isWordRune matches the token categories of posts_fts.
func isWordRune(r rune) bool {
	return unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.Co)
}

// countWords counts runs of letters, marks and digits between spaces, so "covid-19"
// is one word and a lone dash is none.
func countWords(plain string) (n int) {
	for w := range strings.FieldsSeq(plain) {
		if strings.ContainsFunc(w, isWordRune) {
			n++
		}
	}
	return n
}
