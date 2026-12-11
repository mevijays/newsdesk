package ai

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"newsdesk/internal/core"
)

// Checks of the model's answers. A review suggestion is kept only when it can be
// placed exactly and changes no number, quotation, script or language; rewrites
// get warnings instead, because the user compares them as a whole.

// u16 is the length of s in UTF-16 code units, as JavaScript counts.
func u16(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// joinsPrevious reports a rune that belongs to the letter before it: vowel signs,
// nuktas, viramas' partners, joiners, variation selectors and emoji modifiers.
func joinsPrevious(r rune) bool {
	return unicode.Is(unicode.M, r) || r == 0x200C || r == 0x200D || (r >= 0x1F3FB && r <= 0x1F3FF) || (r >= 0xE0020 && r <= 0xE007F)
}

// onBoundary reports whether text[start:end] starts and ends between whole
// letters, so that replacing it cannot split a Devanagari syllable or an emoji.
func onBoundary(text string, start, end int) bool {
	if start > 0 {
		if r, _ := utf8.DecodeRuneInString(text[start:]); joinsPrevious(r) {
			return false
		}
		if prev, _ := utf8.DecodeLastRuneInString(text[:start]); prev == 0x094D || prev == 0x200D { // virama or ZWJ joins the next letter
			return false
		}
	}
	if end < len(text) {
		if r, _ := utf8.DecodeRuneInString(text[end:]); joinsPrevious(r) {
			return false
		}
		if last, _ := utf8.DecodeLastRuneInString(text[:end]); last == 0x094D || last == 0x200D {
			return false
		}
	}
	return true
}

// occurrences returns the byte offsets of find in text that lie on letter boundaries.
func occurrences(text, find string) []int {
	var out []int
	for i := 0; find != "" && i <= len(text)-len(find); {
		j := strings.Index(text[i:], find)
		if j < 0 {
			break
		}
		at := i + j
		if onBoundary(text, at, at+len(find)) {
			out = append(out, at)
		}
		_, size := utf8.DecodeRuneInString(text[at:])
		i = at + size
	}
	return out
}

// Devanagari letters with a nukta come precomposed or as letter plus nukta.
var nuktaPairs = [][2]string{
	{"क़", "क़"}, {"ख़", "ख़"}, {"ग़", "ग़"}, {"ज़", "ज़"},
	{"ड़", "ड़"}, {"ढ़", "ढ़"}, {"फ़", "फ़"}, {"य़", "य़"},
	{"ऩ", "ऩ"}, {"ऱ", "ऱ"}, {"ऴ", "ऴ"},
}

func decompose(s string) string {
	for _, p := range nuktaPairs {
		s = strings.ReplaceAll(s, p[0], p[1])
	}
	return s
}

func compose(s string) string {
	for _, p := range nuktaPairs {
		s = strings.ReplaceAll(s, p[1], p[0])
	}
	return s
}

// locate finds the one place of find in text, using context to choose between
// several. It returns the byte range and the text found there, which can differ
// from find in how nuktas are written.
func locate(text, find, context string) (start, end int, ok bool) {
	for _, f := range uniq(find, compose(find), decompose(find)) {
		at := occurrences(text, f)
		switch {
		case len(at) == 1:
			return at[0], at[0] + len(f), true
		case len(at) > 1 && context != "":
			for _, c := range uniq(context, compose(context), decompose(context)) {
				cs := occurrences(text, c)
				inner := occurrences(c, f)
				if len(cs) == 1 && len(inner) == 1 {
					s := cs[0] + inner[0]
					return s, s + len(f), true
				}
			}
			return 0, 0, false
		}
	}
	return 0, 0, false
}

func uniq(v ...string) []string {
	var out []string
	for _, s := range v {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Scripts of letters.
const (
	scriptLatin = 1 << iota
	scriptDevanagari
	scriptOther
)

func isDevanagari(r rune) bool { return r >= 0x0900 && r <= 0x097F || r >= 0xA8E0 && r <= 0xA8FF }

func scripts(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case isDevanagari(r) && (unicode.IsLetter(r) || unicode.Is(unicode.M, r)):
			n |= scriptDevanagari
		case unicode.In(r, unicode.Latin):
			n |= scriptLatin
		case unicode.IsLetter(r):
			n |= scriptOther
		}
	}
	return n
}

// mainScript is the script most letters of s are in.
func mainScript(s string) int {
	latin, deva := 0, 0
	for _, r := range s {
		switch {
		case isDevanagari(r):
			deva++
		case unicode.In(r, unicode.Latin):
			latin++
		}
	}
	switch {
	case deva == 0 && latin == 0:
		return 0
	case deva >= latin:
		return scriptDevanagari
	}
	return scriptLatin
}

var digitRun = regexp.MustCompile(`\p{Nd}+`)

// numbersIn lists the numbers in s, with Devanagari digits written as 0-9, and
// the number words.
func numbersIn(s string) []string { return numbers(s, true) }

// numbers lists digit runs, as written unless asked to read them as 0-9, and
// number words.
func numbers(s string, asLatin bool) []string {
	var out []string
	for _, d := range digitRun.FindAllString(s, -1) {
		var b strings.Builder
		for _, r := range d {
			if asLatin && r >= '०' && r <= '९' {
				r = '0' + (r - '०')
			}
			b.WriteRune(r)
		}
		out = append(out, b.String())
	}
	for _, w := range words(strings.ToLower(decompose(s))) {
		if numberWords[strings.ReplaceAll(w, "़", "")] {
			out = append(out, w)
		}
	}
	slices.Sort(out)
	return out
}

var numberWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen
		eighteen nineteen twenty thirty forty fifty sixty seventy eighty ninety hundred thousand million billion trillion lakh lakhs crore crores
		half quarter dozen first second third fourth fifth once twice
		शून्य एक दो तीन चार पांच पाँच छह छः सात आठ नौ दस ग्यारह बारह बीस तीस चालीस पचास सौ हजार लाख करोड़ करोड अरब आधा आधी डेढ़ ढाई पहला दूसरा तीसरा
		ek teen chaar paanch panch saat aath nau das bees pachas sau hazaar hazar lakh crore karod`) {
		m[strings.ReplaceAll(w, "़", "")] = true
	}
	return m
}()

// words splits s into words of letters and marks.
func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.Is(unicode.M, r) && !unicode.IsDigit(r) })
}

var quotePairs = [][2]rune{{'“', '”'}, {'‘', '’'}, {'«', '»'}, {'„', '“'}, {'"', '"'}, {'〝', '〞'}, {'「', '」'}}

func isQuoteMark(r rune) bool {
	for _, p := range quotePairs {
		if r == p[0] || r == p[1] {
			return true
		}
	}
	return false
}

// quoted returns the byte ranges of quotations in text, marks included. A ’
// inside a word is an apostrophe, not the end of a quotation.
func quoted(text string) [][2]int {
	var out [][2]int
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		closeWith := rune(-1)
		for _, p := range quotePairs {
			if r == p[0] {
				closeWith = p[1]
				break
			}
		}
		if closeWith < 0 {
			i += size
			continue
		}
		end := -1
		for j := i + size; j < len(text); {
			c, cs := utf8.DecodeRuneInString(text[j:])
			if c == closeWith {
				next, _ := utf8.DecodeRuneInString(text[j+cs:])
				if closeWith != '’' || j+cs == len(text) || !unicode.IsLetter(next) {
					end = j + cs
					break
				}
			}
			j += cs
		}
		if end < 0 {
			i += size
			continue
		}
		out = append(out, [2]int{i, end})
		i = end
	}
	return out
}

// Common Hinglish words. Text with several of them is Hinglish, and a suggestion
// that removes one is translating, not correcting.
var hinglishWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`hai hain ho tha thi the thay ka ki ke ko se mein mai me par pe aur ya bhi nahi nahin na mat kya kyun kyon kaise
		kab kahan jab tab yeh ye woh wo voh vo unka unki unke uska uski uske inka inki hum ham tum aap main mujhe hamein humein unhe unhone
		usne isne kar karna karte karti kiya kiye ki gaya gayi gaye diya diye liya liye raha rahi rahe hoga hogi honge tha bahut bohot
		sabse sab log logon abhi phir lekin kyunki agar toh to wala wali wale apna apni apne jaise waise kuch koi kisi ab baad pehle saath
		liye wajah bhai ji haan accha acha achha achchha theek thik zyada jyada kam bada badi bade chhota chhoti naya nayi naye purana sarkar desh shahar
		gaon khabar baat log bola boli bole kaha kehna dekha dekho hua hui hue jaata jaati jaate hota hoti hote chahiye sakte sakta sakti`) {
		m[w] = true
	}
	return m
}()

// isHinglish is true for a Hinglish word that is not also a common English one.
func isHinglish(w string) bool {
	switch w {
	case "the", "to", "me", "main", "par", "log", "na", "ho", "ji", "bade", "kam", "hum", "sab":
		return false
	}
	return hinglishWords[w]
}

func hinglishCount(s string) int {
	n := 0
	for _, w := range words(strings.ToLower(s)) {
		if isHinglish(w) {
			n++
		}
	}
	return n
}

// detectLanguage chooses for Auto: Devanagari is Hindi; Latin text with several
// Hinglish words is Hinglish; otherwise English.
func detectLanguage(text string) string {
	if mainScript(text) == scriptDevanagari {
		return core.LangHindi
	}
	n, total := hinglishCount(text), len(words(text))
	if n >= 3 && n*12 >= total || n >= 2 && total < 15 {
		return core.LangHinglish
	}
	return core.LangEnglish
}

func resolveLanguage(asked, text string) string {
	switch asked {
	case core.LangEnglish, core.LangHindi, core.LangHinglish:
		return asked
	}
	return detectLanguage(text)
}

// dropReason says why a placed suggestion must not be offered, or "".
func dropReason(paragraph string, start, end int, find, replace, kind, lang string) string {
	if strings.TrimSpace(find) == "" || find == replace {
		return "empty"
	}
	if !slices.Equal(numbers(find, false), numbers(replace, false)) {
		return "numbers" // also ५०० to 500: the writer chose the digits
	}
	for _, q := range quoted(paragraph) {
		if start < q[1] && end > q[0] {
			return "quote"
		}
	}
	if strings.ContainsFunc(find, isQuoteMark) || strings.ContainsFunc(replace, isQuoteMark) {
		return "quote"
	}
	allowed := scripts(find)
	if allowed == 0 {
		allowed = scripts(paragraph)
	}
	if scripts(replace)&^allowed != 0 {
		return "script"
	}
	if lang == core.LangHinglish || detectLanguage(paragraph) == core.LangHinglish {
		kept := words(strings.ToLower(replace))
		for _, w := range words(strings.ToLower(find)) {
			if isHinglish(w) && !slices.Contains(kept, w) {
				return "hinglish"
			}
		}
	}
	if kind == "spelling" && scripts(find) == scriptLatin && len(words(find)) <= 2 && !closeSpelling(find, replace) {
		return "translation" // a different word, not a corrected one
	}
	if len([]rune(replace)) > 3*len([]rune(find))+40 {
		return "too much"
	}
	return ""
}

// closeSpelling reports whether b is a plausible correction of a: at most about
// half of the letters differ.
func closeSpelling(a, b string) bool {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	d := levenshtein(ra, rb)
	return d*2 <= max(len(ra), len(rb))+1
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

var kinds = map[string]string{
	"spelling": "spelling", "spell": "spelling", "typo": "spelling", "orthography": "spelling",
	"grammar": "grammar", "punctuation": "grammar", "agreement": "grammar", "tense": "grammar",
	"clarity": "clarity", "clear": "clarity", "readability": "clarity", "wording": "clarity",
	"style": "style", "tone": "style", "word choice": "style", "consistency": "style",
}

func kindOf(raw string) string {
	if k, ok := kinds[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return k
	}
	return "grammar"
}

var defaultReasons = map[string]string{
	"spelling": "Possible spelling mistake.",
	"grammar":  "Possible grammar mistake.",
	"clarity":  "Could be clearer.",
	"style":    "Suggested wording.",
}

func reasonOf(raw, kind string) string {
	r := strings.Join(strings.Fields(raw), " ")
	if r == "" {
		return defaultReasons[kind]
	}
	if rs := []rune(r); len(rs) > 300 {
		r = string(rs[:299]) + "…"
	}
	return r
}

// rewriteWarnings compares a rewrite with its source and the rest of the story.
func rewriteWarnings(mode, original, context string, results []string) []core.Issue {
	source := original + "\n" + context
	result := strings.Join(results, "\n")
	var out []core.Issue

	have := numbersIn(source)
	var added []string
	for _, n := range numbersIn(result) {
		if !slices.Contains(have, n) && !slices.Contains(added, n) {
			added = append(added, n)
		}
	}
	var missing []string
	if mode == core.RewriteSimpler || mode == core.RewriteFormal || mode == core.RewriteLonger {
		got := numbersIn(result)
		for _, n := range numbersIn(original) {
			if !slices.Contains(got, n) && !slices.Contains(missing, n) {
				missing = append(missing, n)
			}
		}
	}
	if len(added) > 0 {
		out = append(out, warning(warnNumbers, "Numbers differ from the original", "Not in the original: "+list(added)+"."))
	} else if len(missing) > 0 {
		out = append(out, warning(warnNumbers, "Numbers are missing", "Left out: "+list(missing)+"."))
	}

	var changed []string
	for _, q := range quoted(result) {
		inner := strings.TrimSpace(trimQuotes(result[q[0]:q[1]]))
		if inner != "" && !strings.Contains(source, inner) && !strings.Contains(decompose(source), decompose(inner)) {
			changed = append(changed, "“"+inner+"”")
		}
	}
	if len(changed) > 0 {
		out = append(out, warning(warnQuotes, "A quotation is worded differently", "Not found word for word in the original: "+list(changed)+"."))
	}

	if names := newNames(source, result); len(names) > 0 {
		out = append(out, warning(warnNames, "Names that are not in the original", "Check these: "+list(names)+"."))
	}

	if a, b := mainScript(original), mainScript(result); a != 0 && b != 0 && a != b {
		out = append(out, warning(warnScript, "The answer is in a different script",
			"The original is written in "+scriptName(a)+" letters, the answer in "+scriptName(b)+" letters."))
	}
	return out
}

func scriptName(s int) string {
	if s == scriptDevanagari {
		return "Devanagari"
	}
	return "Latin"
}

func list(v []string) string {
	if len(v) > 8 {
		v = append(v[:8:8], "and more")
	}
	return strings.Join(v, ", ")
}

var sentenceEnd = regexp.MustCompile(`[.!?।॥:]\s*$`)

// newNames lists capitalised words in result that are not in source, other than
// at the start of a sentence or line.
func newNames(source, result string) []string {
	known := map[string]bool{}
	for _, w := range words(strings.ToLower(source)) {
		known[w] = true
	}
	var out []string
	for _, line := range strings.Split(result, "\n") {
		start := true
		for _, tok := range strings.Fields(line) {
			w := strings.TrimFunc(tok, func(r rune) bool { return !unicode.IsLetter(r) })
			r, _ := utf8.DecodeRuneInString(w)
			if !start && unicode.IsUpper(r) && len([]rune(w)) > 1 && !known[strings.ToLower(w)] && !slices.Contains(out, w) {
				out = append(out, w)
			}
			start = sentenceEnd.MatchString(tok) || strings.IndexFunc(w, unicode.IsLetter) < 0 && start
		}
	}
	return out
}
