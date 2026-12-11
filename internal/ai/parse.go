package ai

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Models wrap their answers in many ways: code fences, a sentence before the
// JSON, one JSON object per line, trailing commas, a <think> block first. The
// readers here accept all of these and take nothing on trust.

var thinkBlock = regexp.MustCompile(`(?s)^\s*<think>.*?(</think>|$)`)

// stripThinking removes a reasoning block at the start of an answer.
func stripThinking(s string) string {
	return strings.TrimSpace(thinkBlock.ReplaceAllString(s, ""))
}

// thinkFilter removes a <think> block from the start of a stream.
type thinkFilter struct {
	buf   strings.Builder
	state int // 0 deciding, 1 inside the block, 2 passing through
}

func (f *thinkFilter) write(s string) string {
	if f.state == 2 {
		return s
	}
	f.buf.WriteString(s)
	all := f.buf.String()
	if f.state == 0 {
		t := strings.TrimLeft(all, " \t\r\n")
		switch {
		case t == "" || strings.HasPrefix("<think>", t):
			return "" // not decided yet
		case !strings.HasPrefix(t, "<think>"):
			f.state = 2
			f.buf.Reset()
			return t
		}
		f.state = 1
	}
	_, after, ok := strings.Cut(all, "</think>")
	if !ok {
		return ""
	}
	f.state = 2
	f.buf.Reset()
	return strings.TrimLeft(after, " \t\r\n")
}

var fence = regexp.MustCompile("(?s)```[a-zA-Z]*[ \t]*\r?\n?(.*?)```")

// unfence returns the inside of code fences, or the text when there are none.
func unfence(s string) string {
	m := fence.FindAllStringSubmatch(s, -1)
	if m == nil {
		if i := strings.Index(s, "```"); i >= 0 { // an opened fence that was never closed
			_, after, _ := strings.Cut(s[i+3:], "\n")
			return after
		}
		return s
	}
	var parts []string
	for _, x := range m {
		parts = append(parts, x[1])
	}
	return strings.Join(parts, "\n")
}

// rawSuggestion is a suggestion as the model wrote it.
type rawSuggestion struct {
	P       flexInt `json:"p"`
	Find    string  `json:"find"`
	Replace string  `json:"replace"`
	Kind    string  `json:"kind"`
	Reason  string  `json:"reason"`
	Context string  `json:"context"`
}

// flexInt reads 2, "2", "[2]" or "P2".
type flexInt int

func (n *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"[]() pP#`)
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		*n = -1
		return nil
	}
	*n = flexInt(v)
	return nil
}

// parseSuggestions finds the suggestions in an answer. ok is false when the
// answer holds no readable JSON at all and does not say there are none.
func parseSuggestions(answer string) (out []rawSuggestion, ok bool) {
	text := stripThinking(answer) // fences and prose hold no brackets, so they need no removing
	found := false
	for _, v := range jsonValues(text) {
		found = true
		out = append(out, suggestionsIn(v)...)
	}
	if found {
		return out, true
	}
	// "No mistakes found." and the like.
	return nil, !strings.ContainsAny(text, "{[") && len([]rune(text)) < 200
}

func suggestionsIn(v any) []rawSuggestion {
	switch x := v.(type) {
	case []any:
		var out []rawSuggestion
		for _, e := range x {
			out = append(out, suggestionsIn(e)...)
		}
		return out
	case map[string]any:
		if _, has := lookup(x, "find"); has {
			b, _ := json.Marshal(lowerKeys(x))
			var s rawSuggestion
			if json.Unmarshal(b, &s) == nil {
				if _, hasP := lookup(x, "p"); !hasP {
					s.P = paragraphField(x)
				}
				return []rawSuggestion{s}
			}
			return nil
		}
		for _, k := range []string{"suggestions", "corrections", "mistakes", "changes", "errors", "items"} {
			if inner, has := lookup(x, k); has {
				return suggestionsIn(inner)
			}
		}
	}
	return nil
}

func lookup(m map[string]any, key string) (any, bool) {
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

func lowerKeys(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if s, isNum := v.(float64); isNum && !strings.EqualFold(k, "p") {
			v = strconv.FormatFloat(s, 'f', -1, 64)
		}
		out[strings.ToLower(k)] = v
	}
	return out
}

// paragraphField reads the paragraph number under the other names models use.
func paragraphField(m map[string]any) flexInt {
	for _, k := range []string{"paragraph", "para", "index", "id", "n"} {
		if v, has := lookup(m, k); has {
			b, _ := json.Marshal(v)
			var n flexInt
			n.UnmarshalJSON(b)
			return n
		}
	}
	return -1
}

// jsonValues returns every top-level JSON object or array in text, read leniently.
func jsonValues(text string) []any {
	var out []any
	for i := 0; i < len(text); {
		c := text[i]
		if c != '{' && c != '[' {
			i++
			continue
		}
		end := matching(text, i)
		if end < 0 {
			i++
			continue
		}
		var v any
		if json.Unmarshal([]byte(lenient(text[i:end+1])), &v) == nil {
			out = append(out, v)
			i = end + 1
		} else {
			i++
		}
	}
	return out
}

// matching finds the bracket that closes the one at i, skipping strings.
func matching(s string, i int) int {
	depth, inString, escaped := 0, false, false
	for j := i; j < len(s); j++ {
		c := s[j]
		switch {
		case inString:
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

var trailingComma = regexp.MustCompile(`,(\s*[}\]])`)

// lenient repairs what models often get wrong: trailing commas, and curly
// quotes or raw line breaks around and inside JSON strings.
func lenient(s string) string {
	var b strings.Builder
	inString, escaped := false, false
	for _, r := range s {
		switch {
		case inString:
			switch {
			case escaped:
				escaped = false
			case r == '\\':
				escaped = true
			case r == '"':
				inString = false
			case r == '\n':
				b.WriteString(`\n`)
				continue
			case r == '\t':
				b.WriteString(`\t`)
				continue
			}
		case r == '"':
			inString = true
		}
		b.WriteRune(r)
	}
	return trailingComma.ReplaceAllString(b.String(), "$1")
}

var listMark = regexp.MustCompile(`^\s*(?:[-*•·]+|\(?\d{1,2}[.):]|[०-९]{1,2}[.)]|#+)\s*`)

// parseOptions reads headline options, one per line.
func parseOptions(answer string, want int) []string {
	text := unfence(stripThinking(answer))
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = listMark.ReplaceAllString(strings.TrimSpace(line), "")
		line = strings.TrimSpace(strings.ReplaceAll(line, "**", ""))
		line = trimQuotes(line)
		if label, rest, ok := strings.Cut(line, ":"); ok && strings.Contains(strings.ToLower(label), "headline") && len([]rune(label)) < 20 {
			line = trimQuotes(strings.TrimSpace(rest)) // "Headline 1: ..."
		}
		if line == "" || strings.HasSuffix(line, ":") || len([]rune(line)) > 250 || !hasLetter(line) {
			continue
		}
		if isPreamble(line) {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || strings.EqualFold(o, line)
		}
		if !dup {
			out = append(out, line)
		}
		if len(out) == want {
			break
		}
	}
	return out
}

func hasLetter(s string) bool {
	return strings.IndexFunc(s, unicode.IsLetter) >= 0
}

var (
	preamble  = regexp.MustCompile(`(?i)^(here (are|is)|sure|certainly|of course|okay|ok[,!. ]|below (are|is)|these are|i hope|note:|let me know|sorry|i cannot|i can't|as an ai)`)
	assent    = regexp.MustCompile(`(?i)^(sure|certainly|of course|okay|ok|alright)\b[!,.]*\s*`)
	hereIsThe = regexp.MustCompile(`(?i)^(here (is|are)|below (is|are))\b`)
)

func isPreamble(line string) bool { return preamble.MatchString(line) }

// trimQuotes removes quotation marks around the whole line.
func trimQuotes(s string) string {
	for _, p := range [][2]string{{`"`, `"`}, {"“", "”"}, {"'", "'"}, {"‘", "’"}, {"«", "»"}} {
		if len(s) > len(p[0])+len(p[1]) && strings.HasPrefix(s, p[0]) && strings.HasSuffix(s, p[1]) &&
			!strings.Contains(s[len(p[0]):len(s)-len(p[1])], p[0]) {
			return strings.TrimSpace(s[len(p[0]) : len(s)-len(p[1])])
		}
	}
	return s
}

// cleanRewrite removes what is around the rewritten text: fences, a first line
// such as "Here is the shorter version:", our own <<< >>> markers, and quotation
// marks around the whole answer that the original did not have.
func cleanRewrite(answer, original string) string {
	text := strings.TrimSpace(unfence(stripThinking(answer)))
	lines := strings.Split(text, "\n")
	lines[0] = assent.ReplaceAllString(strings.TrimSpace(lines[0]), "") // "Sure! The council ..."
	for len(lines) > 1 {
		first := strings.TrimSpace(lines[0])
		if first == "" || first == "<<<" || hereIsThe.MatchString(first) && (strings.HasSuffix(first, ":") || len([]rune(first)) < 80) ||
			strings.HasSuffix(first, ":") && len([]rune(first)) < 60 && !strings.HasSuffix(strings.TrimSpace(original), ":") {
			lines = lines[1:]
			continue
		}
		break
	}
	for len(lines) > 1 {
		last := strings.TrimSpace(lines[len(lines)-1])
		if last == "" || last == ">>>" {
			lines = lines[:len(lines)-1]
			continue
		}
		break
	}
	text = strings.TrimSpace(strings.Join(lines, "\n"))
	text = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(text, "<<<"), ">>>"))
	if t := trimQuotes(text); t != text && trimQuotes(strings.TrimSpace(original)) == strings.TrimSpace(original) {
		text = t
	}
	return normaliseParagraphs(text)
}

var blankLines = regexp.MustCompile(`\n[ \t]*\n\s*`)

// normaliseParagraphs makes paragraphs end in exactly one blank line.
func normaliseParagraphs(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(blankLines.ReplaceAllString(s, "\n\n"))
}
