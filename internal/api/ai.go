package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"newsdesk/internal/ai"
	"newsdesk/internal/core"
)

// AI routes. Story text reaches the endpoint only through review and rewrite,
// which the user starts with a button. Without an AI service every route is 404.

const maxAIKey = 4096

func (s *server) setAIKey(w http.ResponseWriter, r *http.Request) error {
	if s.AI == nil {
		return noRoute(w, r)
	}
	var in struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	key := strings.TrimSpace(in.Key)
	switch {
	case key == "":
		return invalid("Enter the key. To remove the stored key, use Remove.")
	case len(key) > maxAIKey || strings.ContainsAny(key, "\r\n\x00") || !utf8.ValidString(key):
		return invalid("This does not look like an AI key.")
	}
	s.data.Lock()
	defer s.data.Unlock()
	ctx := context.WithoutCancel(r.Context())
	settings, err := s.Store.GetSettings(ctx)
	if err != nil {
		return err
	}
	if settings.AIBaseURL == "" {
		return invalid("Save the AI address first, then the key.")
	}
	// The key is tied to the address it was entered for; see ai.SealKey.
	if err := s.setSecret(ctx, core.AISecret, ai.SealKey(settings.AIBaseURL, key)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) deleteAIKey(w http.ResponseWriter, r *http.Request) error {
	if s.AI == nil {
		return noRoute(w, r)
	}
	s.data.Lock()
	defer s.data.Unlock()
	if err := s.Secrets.Delete(context.WithoutCancel(r.Context()), core.AISecret); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) aiTest(w http.ResponseWriter, r *http.Request) error {
	if s.AI == nil {
		return noRoute(w, r)
	}
	var in struct {
		BaseURL string `json:"baseUrl"`
		Model   string `json:"model"`
		Key     string `json:"key"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	base, err := cleanAIBaseURL(in.BaseURL)
	if err != nil {
		return err
	}
	if base == "" {
		return invalid("Enter the AI address.")
	}
	if len(in.Model) > 200 || len(in.Key) > maxAIKey {
		return invalid("The model name or key is too long.")
	}
	keepReading(w)
	t, err := s.AI.Test(r.Context(), core.AIConfig{BaseURL: base, Model: strings.TrimSpace(in.Model), Key: strings.TrimSpace(in.Key)})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, t)
}

func (s *server) aiUsage(w http.ResponseWriter, r *http.Request) error {
	if s.AI == nil {
		return noRoute(w, r)
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 3650 {
			return invalid("Days must be between 1 and 3650.")
		}
		days = n
	}
	u, err := s.AI.Usage(r.Context(), s.Now().Add(-time.Duration(days)*24*time.Hour))
	if err != nil {
		return err
	}
	if u.ByAction == nil {
		u.ByAction = map[string]int{}
	}
	return writeJSON(w, http.StatusOK, u)
}

func validLanguage(l string) bool {
	switch l {
	case "", core.LangAuto, core.LangEnglish, core.LangHindi, core.LangHinglish:
		return true
	}
	return false
}

func (s *server) aiReview(w http.ResponseWriter, r *http.Request) error {
	if s.AI == nil {
		return noRoute(w, r)
	}
	var in core.AIReviewRequest
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if !validLanguage(in.Language) {
		return invalid("The language must be auto, en, hi or hinglish.")
	}
	if len(in.Paragraphs) > 5000 || len(in.PostID) > 100 {
		return invalid("The story has too many paragraphs.")
	}
	seen := map[string]bool{"title": true}
	for _, p := range in.Paragraphs {
		if p.Key == "" || len(p.Key) > 100 || seen[p.Key] {
			return invalid("Each paragraph needs its own key.")
		}
		seen[p.Key] = true
	}
	keepReading(w)
	out, err := s.AI.Review(r.Context(), in)
	if err != nil {
		return aiError(err)
	}
	return writeJSON(w, http.StatusOK, out)
}

// aiRewrite answers newline-delimited JSON: {"chunk"} lines as the text arrives,
// then {"done"} or {"error"}. Before the first line, errors are ordinary ones.
func (s *server) aiRewrite(w http.ResponseWriter, r *http.Request) error {
	if s.AI == nil {
		return noRoute(w, r)
	}
	var in core.AIRewriteRequest
	if err := readJSON(r, &in); err != nil {
		return err
	}
	switch {
	case !ai.ValidMode(in.Mode):
		return invalid("The rewrite mode is not known.")
	case !validLanguage(in.Language):
		return invalid("The language must be auto, en, hi or hinglish.")
	case strings.TrimSpace(in.Text) == "":
		return invalid("There is no text to rewrite.")
	case len(in.PostID) > 100:
		return invalid("The story ID is too long.")
	}
	keepReading(w)
	rc := http.NewResponseController(w)
	started := false
	line := func(v any) {
		if !started {
			started = true
			w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
			w.WriteHeader(http.StatusOK)
		}
		b, _ := json.Marshal(v)
		w.Write(append(b, '\n'))
		rc.Flush()
	}
	out, err := s.AI.Rewrite(r.Context(), in, func(text string) {
		if text != "" {
			line(map[string]string{"chunk": text})
		}
	})
	switch {
	case err == nil:
		line(map[string]core.AIRewrite{"done": out})
		return nil
	case !started:
		return aiError(err)
	case r.Context().Err() != nil:
		return nil // the page went away
	}
	e := toAPIError(aiError(err))
	if e.status == http.StatusInternalServerError {
		s.Log.Error("request failed", "route", r.Pattern, "err", err)
	}
	type body struct {
		Code    string      `json:"code"`
		Message string      `json:"message"`
		Issue   *core.Issue `json:"issue,omitempty"`
	}
	line(map[string]body{"error": {e.code, e.message, e.issue}})
	return nil
}

// aiError makes "no endpoint" a 409, as the contract says; other issues stay 422.
func aiError(err error) error {
	var ie *core.IssueError
	if errors.As(err, &ie) && ie.Issue.Code == core.IssueAIOff {
		i := ie.Issue
		return &apiError{http.StatusConflict, i.Code, issueText(i), &i}
	}
	return err
}

// keepReading lifts the server's read deadline. Answers from slow local models
// take minutes, and an expired read deadline would cancel the request.
func keepReading(w http.ResponseWriter) {
	http.NewResponseController(w).SetReadDeadline(time.Time{})
}
