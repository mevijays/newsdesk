// Package ai talks to the publisher's own OpenAI-compatible endpoint: Test
// connection, review suggestions and rewrites. Story text goes to the endpoint
// only through these calls, which the user starts. Neither story text nor the
// key is ever logged.
package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// Deps is what the service needs. HTTP, Log and Now are optional.
type Deps struct {
	Store   core.Store
	Secrets core.Secrets
	HTTP    *http.Client
	Log     *slog.Logger
	Now     func() time.Time
}

// Service implements core.AI.
type Service struct {
	store   core.Store
	secrets core.Secrets
	http    *http.Client
	log     *slog.Logger
	now     func() time.Time

	answerTimeout time.Duration // for one whole answer, streamed or not
	chunkTokens   int           // review text sent in one request
	maxTokens     int           // review or rewrite text in all
}

var _ core.AI = (*Service)(nil)

// New returns the service.
func New(d Deps) *Service {
	s := &Service{store: d.Store, secrets: d.Secrets, http: d.HTTP, log: d.Log, now: d.Now,
		answerTimeout: 3 * time.Minute, chunkTokens: 900, maxTokens: 40_000}
	if s.http == nil {
		s.http = newHTTPClient()
	}
	s.http = sameOriginOnly(s.http)
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// endpoint reads the settings and key, as they are now.
func (s *Service) endpoint(ctx context.Context) (endpoint, error) {
	st, err := s.store.GetSettings(ctx)
	if err != nil {
		return endpoint{}, err
	}
	if strings.TrimSpace(st.AIBaseURL) == "" {
		return endpoint{}, errOff
	}
	base, err := cleanBase(st.AIBaseURL)
	if err != nil {
		return endpoint{}, err
	}
	if strings.TrimSpace(st.AIModel) == "" {
		return endpoint{}, errNoModel()
	}
	ep := endpoint{base: base, model: strings.TrimSpace(st.AIModel)}
	ep.key, ep.otherHost, err = s.storedKey(ctx, base)
	return ep, err
}

func (s *Service) storedKey(ctx context.Context, base string) (string, bool, error) {
	v, err := s.secrets.Get(ctx, core.AISecret)
	switch {
	case errors.Is(err, core.ErrNotFound):
		return "", false, nil
	case err != nil:
		return "", false, errKeyUnreadable(err)
	}
	key, other := openKey(v, base)
	return key, other, nil
}

// run records one use of the endpoint for the usage view.
type run struct {
	s     *Service
	r     core.AIRun
	start time.Time
}

func (s *Service) begin(action, postID, model string) *run {
	return &run{s: s, r: core.AIRun{PostID: postID, Action: action, Model: model}, start: s.now()}
}

func (r *run) add(a answer) {
	r.r.InputTokens += a.input
	r.r.OutputTokens += a.output
	if a.model != "" {
		r.r.Model = a.model
	}
}

func (r *run) end(ctx context.Context, err error) {
	r.r.Millis = r.s.now().Sub(r.start).Milliseconds()
	r.r.CreatedAt = r.s.now().UTC()
	r.r.Error = errorCode(err)
	if err := r.s.store.AddAIRun(context.WithoutCancel(ctx), r.r); err != nil {
		r.s.log.Error("AI use not recorded", "err", err)
	}
	if r.r.Error != "" {
		r.s.log.Warn("AI request failed", "action", r.r.Action, "issue", r.r.Error, "ms", r.r.Millis)
	} else {
		r.s.log.Info("AI request", "action", r.r.Action, "model", r.r.Model, "ms", r.r.Millis, "in", r.r.InputTokens, "out", r.r.OutputTokens)
	}
}

func errorCode(err error) string {
	var ie *core.IssueError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &ie):
		return ie.Issue.Code
	case errors.Is(err, context.Canceled):
		return "cancelled"
	}
	return "internal"
}

// Test tries cfg without storing it. An empty key means the stored one, if it
// was saved for the same host.
func (s *Service) Test(ctx context.Context, cfg core.AIConfig) (core.AITest, error) {
	base, err := cleanBase(cfg.BaseURL)
	if err != nil {
		return failed(err)
	}
	ep := endpoint{base: base, model: strings.TrimSpace(cfg.Model), key: strings.TrimSpace(cfg.Key)}
	if ep.key == "" {
		if ep.key, ep.otherHost, err = s.storedKey(ctx, base); err != nil {
			return failed(err)
		}
	}
	models, err := s.models(ctx, ep)
	if err != nil {
		if ctx.Err() != nil {
			return core.AITest{}, ctx.Err()
		}
		return failed(err)
	}
	out := core.AITest{Models: models}
	if out.Models == nil {
		out.Models = []string{}
	}
	if ep.model == "" {
		if len(models) == 0 {
			return failed(errNoModel())
		}
		ep.model = models[0]
	}
	r := s.begin("test", "", ep.model)
	start := s.now()
	a, err := s.chat(ctx, ep, testMessages(), chatOptions{}, nil)
	r.add(a)
	r.end(ctx, err)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return core.AITest{}, err
		}
		t, err := failed(err)
		t.Models = out.Models
		return t, err
	}
	out.OK, out.Model, out.Millis = true, firstNonEmpty(a.model, ep.model), s.now().Sub(start).Milliseconds()
	out.Reply = shorten(strings.Join(strings.Fields(a.text), " "), 80)
	return out, nil
}

func failed(err error) (core.AITest, error) {
	var ie *core.IssueError
	if errors.As(err, &ie) {
		i := ie.Issue
		return core.AITest{Issue: &i, Models: []string{}}, nil
	}
	return core.AITest{}, err
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// answerBudget is the most tokens an answer may take: generous, since Devanagari
// takes more tokens than the estimate, but enough to stop a model that repeats
// itself without end.
func answerBudget(input, factor int) int {
	return max(1024, input*factor*2+256)
}

// estimateTokens guesses generously: Devanagari takes several tokens per word.
func estimateTokens(s string) int {
	latin, other := 0, 0
	for _, r := range s {
		if r < 0x250 {
			latin++
		} else {
			other++
		}
	}
	return latin/4 + other*2/3 + 1
}

// Review asks for suggestions, a chunk of paragraphs at a time, and keeps those
// that pass every check.
func (s *Service) Review(ctx context.Context, req core.AIReviewRequest) (core.AIReview, error) {
	ep, err := s.endpoint(ctx)
	if err != nil {
		return core.AIReview{}, err
	}
	items := reviewItems(req)
	var all strings.Builder
	total := 0
	for _, it := range items {
		all.WriteString(it.text + "\n")
		total += estimateTokens(it.text)
	}
	out := core.AIReview{Suggestions: []core.AISuggestion{}, Model: ep.model}
	if len(items) == 0 {
		return out, nil
	}
	if total > s.maxTokens {
		return out, errTooLong("The story is too long to check at once.")
	}
	lang := resolveLanguage(req.Language, all.String())

	r := s.begin("review", req.PostID, ep.model)
	unreadable := 0
	chunks := chunkItems(items, s.chunkTokens)
	for _, chunk := range chunks {
		size := 0
		for _, it := range chunk {
			size += estimateTokens(it.text)
		}
		a, err := s.chat(ctx, ep, reviewMessages(lang, chunk), chatOptions{temperature: 0.1, maxTokens: answerBudget(size, 3)}, nil)
		r.add(a)
		if err != nil {
			r.end(ctx, err)
			return out, err
		}
		raw, ok := parseSuggestions(a.text)
		if !ok {
			unreadable++
			continue
		}
		for _, rs := range raw {
			if rs.Find == rs.Replace {
				continue // small models answer "nothing to change" this way; not a suggestion left out
			}
			if sug, ok := place(chunk, rs, lang); ok {
				out.Suggestions = append(out.Suggestions, sug)
			} else {
				out.Dropped++
			}
		}
	}
	if unreadable == len(chunks) {
		err := errBadAnswer("The model did not answer with a list of suggestions.")
		r.end(ctx, err)
		return out, err
	}
	r.end(ctx, nil)
	out.Model = r.r.Model
	order := map[string]int{}
	for i, it := range items {
		order[it.key] = i
	}
	out.Suggestions, out.Dropped = withoutOverlaps(out.Suggestions, out.Dropped, order)
	for i := range out.Suggestions {
		out.Suggestions[i].ID = fmt.Sprintf("s%d", i+1)
	}
	return out, nil
}

// reviewItems numbers the headline 0 and the paragraphs from 1, leaving out
// those without letters.
func reviewItems(req core.AIReviewRequest) []reviewItem {
	var items []reviewItem
	if hasLetter(req.Title) {
		items = append(items, reviewItem{0, "title", req.Title})
	}
	for i, p := range req.Paragraphs {
		if hasLetter(p.Text) {
			items = append(items, reviewItem{i + 1, p.Key, p.Text})
		}
	}
	return items
}

// chunkItems groups paragraphs into requests of about budget tokens, in order.
func chunkItems(items []reviewItem, budget int) [][]reviewItem {
	var out [][]reviewItem
	var cur []reviewItem
	size := 0
	for _, it := range items {
		n := estimateTokens(it.text)
		if len(cur) > 0 && size+n > budget {
			out = append(out, cur)
			cur, size = nil, 0
		}
		cur = append(cur, it)
		size += n
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// place finds where a suggestion belongs and checks it.
func place(chunk []reviewItem, rs rawSuggestion, lang string) (core.AISuggestion, bool) {
	find := rs.Find
	if strings.TrimSpace(find) == "" {
		return core.AISuggestion{}, false
	}
	var candidates []reviewItem
	for _, it := range chunk {
		if _, _, ok := locate(it.text, find, rs.Context); ok && it.n == int(rs.P) {
			candidates = []reviewItem{it}
		}
	}
	if candidates == nil {
		// No number, or one whose paragraph lacks the text (small models often give
		// the headline's number for the first paragraph): accept a find that occurs
		// in one paragraph only.
		for _, it := range chunk {
			if _, _, ok := locate(it.text, find, rs.Context); ok {
				candidates = append(candidates, it)
			}
		}
		if len(candidates) != 1 {
			return core.AISuggestion{}, false
		}
	}
	it := candidates[0]
	start, end, ok := locate(it.text, find, rs.Context)
	if !ok {
		return core.AISuggestion{}, false
	}
	found := it.text[start:end]
	replace := rs.Replace
	if found != find { // matched in the other nukta form: answer in the paragraph's form
		if compose(found) == found {
			replace = compose(replace)
		} else {
			replace = decompose(replace)
		}
	}
	kind := kindOf(rs.Kind)
	if dropReason(it.text, start, end, found, replace, kind, lang) != "" {
		return core.AISuggestion{}, false
	}
	s16 := u16(it.text[:start])
	return core.AISuggestion{Key: it.key, Start: s16, End: s16 + u16(found), Find: found, Replace: replace, Kind: kind, Reason: reasonOf(rs.Reason, kind)}, true
}

// withoutOverlaps keeps the first of suggestions that touch the same text, and
// sorts them in story order.
func withoutOverlaps(in []core.AISuggestion, dropped int, order map[string]int) ([]core.AISuggestion, int) {
	out := []core.AISuggestion{}
	for _, s := range in {
		clash := false
		for _, o := range out {
			if o.Key == s.Key && s.Start < o.End && s.End > o.Start {
				clash = true
			}
		}
		if clash {
			dropped++
		} else {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b core.AISuggestion) int {
		if a.Key != b.Key {
			return order[a.Key] - order[b.Key]
		}
		return a.Start - b.Start
	})
	return out, dropped
}

var validModes = []string{core.RewriteShorter, core.RewriteLonger, core.RewriteSimpler, core.RewriteFormal, core.RewriteHeadlines, core.RewriteSummary}

// ValidMode reports whether mode is a rewrite mode.
func ValidMode(mode string) bool { return slices.Contains(validModes, mode) }

// Rewrite streams the new text to chunk, then returns it checked.
func (s *Service) Rewrite(ctx context.Context, req core.AIRewriteRequest, chunk func(string)) (core.AIRewrite, error) {
	if !ValidMode(req.Mode) {
		return core.AIRewrite{}, fmt.Errorf("ai: unknown rewrite mode %q", req.Mode)
	}
	ep, err := s.endpoint(ctx)
	if err != nil {
		return core.AIRewrite{}, err
	}
	text := normaliseParagraphs(req.Text)
	if !hasLetter(text) {
		return core.AIRewrite{}, errBadAnswer("There is no text to rewrite.")
	}
	limit := s.maxTokens / 4
	if estimateTokens(text) > limit {
		return core.AIRewrite{}, errTooLong("The text is too long to rewrite at once.")
	}
	rest := trimContext(strings.TrimSpace(req.Context), limit/3)
	lang := resolveLanguage(req.Language, text)

	r := s.begin("rewrite:"+req.Mode, req.PostID, ep.model)
	factor := map[string]int{core.RewriteLonger: 4, core.RewriteHeadlines: 1, core.RewriteSummary: 1}[req.Mode]
	a, err := s.chat(ctx, ep, rewriteMessages(req.Mode, lang, text, rest), chatOptions{stream: true, maxTokens: answerBudget(estimateTokens(text), max(factor, 2))}, chunk)
	r.add(a)
	out := core.AIRewrite{Model: firstNonEmpty(a.model, ep.model), Options: []string{}, Warnings: []core.Issue{}}
	if err == nil {
		if req.Mode == core.RewriteHeadlines {
			out.Options = parseOptions(a.text, 5)
			if len(out.Options) == 0 {
				err = errBadAnswer("The model did not answer with headlines.")
			}
			out.Warnings = rewriteWarnings(req.Mode, text, rest, out.Options)
		} else {
			out.Text = cleanRewrite(a.text, text)
			if !hasLetter(out.Text) {
				err = errBadAnswer("The model gave an empty answer.")
			}
			out.Warnings = rewriteWarnings(req.Mode, text, rest, []string{out.Text})
		}
		if a.cut {
			out.Warnings = append(out.Warnings, warning(warnCut, "The answer may be cut off", "The model stopped at its length limit."))
		}
	}
	r.end(ctx, err)
	if err != nil {
		return core.AIRewrite{}, err
	}
	return out, nil
}

// trimContext keeps the start of the rest of the story within budget tokens.
func trimContext(s string, budget int) string {
	if estimateTokens(s) <= budget {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if estimateTokens(string(r[:mid])) <= budget {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return strings.TrimSpace(string(r[:lo])) + " …"
}

// Usage sums the recorded calls since a time.
func (s *Service) Usage(ctx context.Context, since time.Time) (core.AIUsage, error) {
	return s.store.AIUsage(ctx, since)
}
