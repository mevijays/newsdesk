package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"newsdesk/internal/ai"
	"newsdesk/internal/core"
)

// fakeAI implements core.AI for the routes.
type fakeAI struct {
	mu      sync.Mutex
	test    core.AIConfig
	review  func(context.Context, core.AIReviewRequest) (core.AIReview, error)
	rewrite func(context.Context, core.AIRewriteRequest, func(string)) (core.AIRewrite, error)
	since   time.Time
}

func (f *fakeAI) Test(_ context.Context, cfg core.AIConfig) (core.AITest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.test = cfg
	return core.AITest{OK: true, Model: cfg.Model, Reply: "OK", Models: []string{}}, nil
}

func (f *fakeAI) Review(ctx context.Context, r core.AIReviewRequest) (core.AIReview, error) {
	return f.review(ctx, r)
}

func (f *fakeAI) Rewrite(ctx context.Context, r core.AIRewriteRequest, chunk func(string)) (core.AIRewrite, error) {
	return f.rewrite(ctx, r, chunk)
}

func (f *fakeAI) Usage(_ context.Context, since time.Time) (core.AIUsage, error) {
	f.since = since
	return core.AIUsage{Since: since, Runs: 3}, nil
}

// runStore adds the AI usage the fake store lacks.
type runStore struct {
	*fakeStore
	mu   sync.Mutex
	runs []core.AIRun
}

func (s *runStore) AddAIRun(_ context.Context, r core.AIRun) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs = append(s.runs, r)
	return nil
}

// withAI rebuilds the env's handler with an AI service and opens a new session.
func withAI(e *env, svc core.AI) *env {
	e.h = New(Deps{
		Store: e.store, Secrets: e.secrets, WordPress: e.wp, Sync: e.sync, Media: e.media, AI: svc,
		Version: "1.2.3", Port: 47615, ControlSecret: testSecret,
		UI:         fstest.MapFS{"index.html": {Data: []byte("UI")}},
		SecretLost: func(err error) bool { return errors.Is(err, errLost) },
		Log:        slog.New(slog.NewTextHandler(e.log, nil)),
		Now:        func() time.Time { return e.now },
	})
	w := e.visit("/launch?t="+e.token(), nil)
	e.cookie = w.Result().Cookies()[0]
	return e
}

func TestAIRoutesWithoutService(t *testing.T) {
	e := newEnv(t)
	for _, c := range [][2]string{{"PUT", "/api/settings/ai-key"}, {"DELETE", "/api/settings/ai-key"}, {"POST", "/api/ai/test"}, {"GET", "/api/ai/usage"}, {"POST", "/api/ai/review"}, {"POST", "/api/ai/rewrite"}} {
		e.fail(c[0], c[1], "", 404, "not_found")
	}
}

func TestAIKey(t *testing.T) {
	e := withAI(newEnv(t), &fakeAI{})
	e.fail("PUT", "/api/settings/ai-key", `{"key":"sk-1"}`, 400, "invalid") // no address yet
	e.store.settings.AIBaseURL = "https://ai.example/v1"
	for _, body := range []string{`{"key":""}`, `{"key":"  "}`, `{"key":"a\nb"}`, `{"key":"` + strings.Repeat("k", maxAIKey+1) + `"}`, `{"other":1}`} {
		e.fail("PUT", "/api/settings/ai-key", body, 400, "invalid")
	}
	e.api("PUT", "/api/settings/ai-key", `{"key":" sk-secret "}`, 204, nil)
	stored := e.secrets.value(core.AISecret)
	if !strings.Contains(stored, "sk-secret") || !strings.Contains(stored, "https://ai.example:443") {
		t.Fatal(stored)
	}
	var s core.Settings
	e.api("GET", "/api/settings", "", 200, &s)
	if !s.AIKeySet {
		t.Fatal("aiKeySet false after storing")
	}
	e.api("DELETE", "/api/settings/ai-key", "", 204, nil)
	e.api("GET", "/api/settings", "", 200, &s)
	if s.AIKeySet {
		t.Fatal("aiKeySet true after removing")
	}
	if strings.Contains(e.log.String(), "sk-secret") {
		t.Fatal("the key was logged")
	}
}

func TestAITestRoute(t *testing.T) {
	f := &fakeAI{}
	e := withAI(newEnv(t), f)
	var got core.AITest
	e.api("POST", "/api/ai/test", `{"baseUrl":" http://localhost:11434/v1/ ","model":" qwen ","key":""}`, 200, &got)
	if !got.OK || f.test != (core.AIConfig{BaseURL: "http://localhost:11434/v1", Model: "qwen"}) {
		t.Fatalf("%+v %+v", got, f.test)
	}
	if e.store.settings.AIBaseURL != "" {
		t.Fatal("test stored the address")
	}
	for _, body := range []string{`{"baseUrl":""}`, `{"baseUrl":"http://api.example.com/v1"}`, `{"baseUrl":"https://a.example","model":"` + strings.Repeat("m", 201) + `"}`} {
		e.fail("POST", "/api/ai/test", body, 400, "invalid")
	}
}

func TestAIUsageRoute(t *testing.T) {
	f := &fakeAI{}
	e := withAI(newEnv(t), f)
	var u core.AIUsage
	e.api("GET", "/api/ai/usage", "", 200, &u)
	if u.Runs != 3 || !f.since.Equal(e.now.Add(-30*24*time.Hour)) || u.ByAction == nil {
		t.Fatalf("%+v %v", u, f.since)
	}
	e.api("GET", "/api/ai/usage?days=7", "", 200, &u)
	if !f.since.Equal(e.now.Add(-7 * 24 * time.Hour)) {
		t.Fatal(f.since)
	}
	e.fail("GET", "/api/ai/usage?days=0", "", 400, "invalid")
	e.fail("GET", "/api/ai/usage?days=x", "", 400, "invalid")
}

func TestAIReviewRoute(t *testing.T) {
	f := &fakeAI{review: func(_ context.Context, r core.AIReviewRequest) (core.AIReview, error) {
		return core.AIReview{Suggestions: []core.AISuggestion{{ID: "s1", Key: r.Paragraphs[0].Key, Start: 0, End: 3, Find: "Teh", Replace: "The", Kind: "spelling", Reason: "x"}}, Model: "m"}, nil
	}}
	e := withAI(newEnv(t), f)
	var got core.AIReview
	e.api("POST", "/api/ai/review", `{"postId":"p1","language":"hinglish","title":"T","paragraphs":[{"key":"b1","text":"Teh cat"}]}`, 200, &got)
	if len(got.Suggestions) != 1 || got.Suggestions[0].Key != "b1" {
		t.Fatalf("%+v", got)
	}
	for _, body := range []string{
		`{"language":"fr","paragraphs":[]}`,
		`{"paragraphs":[{"key":"","text":"x"}]}`,
		`{"paragraphs":[{"key":"a","text":"x"},{"key":"a","text":"y"}]}`,
		`{"paragraphs":[{"key":"title","text":"x"}]}`,
		`{"paragraphs":[],"extra":1}`,
	} {
		e.fail("POST", "/api/ai/review", body, 400, "invalid")
	}

	f.review = func(context.Context, core.AIReviewRequest) (core.AIReview, error) {
		return core.AIReview{}, &core.IssueError{Issue: core.Issue{Code: core.IssueAIOff, Severity: "error", Title: "AI is not set up", Detail: "No address."}}
	}
	if b := e.fail("POST", "/api/ai/review", `{"paragraphs":[]}`, 409, core.IssueAIOff); b.Issue == nil || b.Issue.Code != core.IssueAIOff {
		t.Fatalf("%+v", b)
	}
	f.review = func(context.Context, core.AIReviewRequest) (core.AIReview, error) {
		return core.AIReview{}, &core.IssueError{Issue: core.Issue{Code: core.IssueAIRateLimited, Severity: "error", Title: "Busy"}}
	}
	e.fail("POST", "/api/ai/review", `{"paragraphs":[]}`, 422, core.IssueAIRateLimited)
}

// ndjson reads the lines of a rewrite answer.
func ndjson(t *testing.T, body io.Reader) []map[string]json.RawMessage {
	t.Helper()
	var out []map[string]json.RawMessage
	sc := bufio.NewScanner(body)
	for sc.Scan() {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil || len(m) != 1 {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, m)
	}
	return out
}

func TestAIRewriteRoute(t *testing.T) {
	f := &fakeAI{rewrite: func(_ context.Context, r core.AIRewriteRequest, chunk func(string)) (core.AIRewrite, error) {
		chunk("Short")
		chunk("")
		chunk("er text.")
		return core.AIRewrite{Text: "Shorter text.", Model: "m", Options: []string{}, Warnings: []core.Issue{}}, nil
	}}
	e := withAI(newEnv(t), f)
	w := e.do(e.apiRequest("POST", "/api/ai/rewrite", `{"postId":"p1","language":"en","mode":"shorter","text":"A longer text.","context":""}`))
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/x-ndjson") {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	lines := ndjson(t, w.Body)
	if len(lines) != 3 || string(lines[0]["chunk"]) != `"Short"` || string(lines[1]["chunk"]) != `"er text."` {
		t.Fatalf("%s", lines)
	}
	var done core.AIRewrite
	json.Unmarshal(lines[2]["done"], &done)
	if done.Text != "Shorter text." {
		t.Fatalf("%s", lines[2])
	}

	for _, body := range []string{`{"mode":"poem","text":"x"}`, `{"mode":"shorter","text":"  "}`, `{"mode":"shorter","text":"x","language":"de"}`} {
		e.fail("POST", "/api/ai/rewrite", body, 400, "invalid")
	}

	// Before any text: an ordinary error.
	f.rewrite = func(context.Context, core.AIRewriteRequest, func(string)) (core.AIRewrite, error) {
		return core.AIRewrite{}, &core.IssueError{Issue: core.Issue{Code: core.IssueAIOff, Severity: "error", Title: "AI is not set up"}}
	}
	e.fail("POST", "/api/ai/rewrite", `{"mode":"shorter","text":"x"}`, 409, core.IssueAIOff)

	// After some text: an error line.
	f.rewrite = func(_ context.Context, _ core.AIRewriteRequest, chunk func(string)) (core.AIRewrite, error) {
		chunk("Half")
		return core.AIRewrite{}, &core.IssueError{Issue: core.Issue{Code: core.IssueAITimeout, Severity: "error", Title: "Too slow", Detail: "No answer."}}
	}
	w = e.do(e.apiRequest("POST", "/api/ai/rewrite", `{"mode":"shorter","text":"x"}`))
	lines = ndjson(t, w.Body)
	var errLine errorBody
	json.Unmarshal(lines[1]["error"], &errLine)
	if w.Code != 200 || len(lines) != 2 || errLine.Code != core.IssueAITimeout || errLine.Issue == nil || errLine.Message != "No answer." {
		t.Fatalf("%d %s", w.Code, lines)
	}
}

// The server's read deadline must not cut a long answer short.
func TestAISlowAnswerOutlivesReadTimeout(t *testing.T) {
	cancelled := make(chan bool, 1)
	f := &fakeAI{review: func(ctx context.Context, _ core.AIReviewRequest) (core.AIReview, error) {
		select {
		case <-ctx.Done():
			cancelled <- true
		case <-time.After(600 * time.Millisecond):
			cancelled <- false
		}
		return core.AIReview{Suggestions: []core.AISuggestion{}}, nil
	}}
	e := withAI(newEnv(t), f)
	srv := httptest.NewUnstartedServer(e.h)
	srv.Config.ReadTimeout = 150 * time.Millisecond
	srv.Start()
	defer srv.Close()
	r := e.apiRequest("POST", srv.URL+"/api/ai/review", `{"paragraphs":[]}`)
	r.RequestURI = ""
	res, err := srv.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if <-cancelled || res.StatusCode != 200 {
		t.Fatalf("the request was cancelled by the read deadline (%d)", res.StatusCode)
	}
}

// The real service behind the routes: the key entered in Settings goes to the
// endpoint, and closing the request stops the endpoint call.
func TestAIRoutesWithService(t *testing.T) {
	var mu sync.Mutex
	var auth []string
	left := make(chan struct{})
	release := make(chan struct{})
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.Header.Get("Authorization"))
		mu.Unlock()
		var req struct{ Messages []struct{ Content string } }
		json.NewDecoder(r.Body).Decode(&req)
		if strings.Contains(req.Messages[len(req.Messages)-1].Content, "wait") {
			select {
			case <-r.Context().Done():
				close(left)
			case <-release:
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, piece := range []string{"Council ", "approves ", "buses."} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", piece)
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer endpoint.Close()
	defer close(release)

	e := newEnv(t)
	runs := &runStore{fakeStore: e.store}
	e = withAI(e, ai.New(ai.Deps{Store: runs, Secrets: e.secrets}))
	e.api("PATCH", "/api/settings", `{"aiBaseUrl":"`+endpoint.URL+`/v1","aiModel":"m"}`, 200, nil)
	e.api("PUT", "/api/settings/ai-key", `{"key":"sk-live"}`, 204, nil)

	srv := httptest.NewServer(e.h)
	defer srv.Close()
	post := func(ctx context.Context, body string) (*http.Response, error) {
		r := e.apiRequest("POST", srv.URL+"/api/ai/rewrite", body).WithContext(ctx)
		r.RequestURI = ""
		return srv.Client().Do(r)
	}
	res, err := post(context.Background(), `{"mode":"shorter","text":"The council met and approved buses."}`)
	if err != nil {
		t.Fatal(err)
	}
	lines := ndjson(t, res.Body)
	res.Body.Close()
	if len(lines) != 4 || !strings.Contains(string(lines[3]["done"]), "Council approves buses.") {
		t.Fatalf("%s", lines)
	}
	if auth[0] != "Bearer sk-live" {
		t.Fatal(auth)
	}
	runs.mu.Lock()
	if len(runs.runs) != 1 || runs.runs[0].Action != "rewrite:shorter" {
		t.Fatalf("%+v", runs.runs)
	}
	runs.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	post(ctx, `{"mode":"shorter","text":"please wait"}`)
	<-left // the endpoint saw the request go away

	// A new address does not get the old key.
	e.api("PATCH", "/api/settings", `{"aiBaseUrl":"`+strings.Replace(endpoint.URL, "127.0.0.1", "localhost", 1)+`/v1"}`, 200, nil)
	w := e.do(e.apiRequest("POST", "/api/ai/rewrite", `{"mode":"shorter","text":"The council met."}`))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	mu.Lock()
	defer mu.Unlock()
	if last := auth[len(auth)-1]; last != "" {
		t.Fatal("the key went to a new address")
	}
}

// Accepting AI text first saves with reason before_ai, which keeps the text as it was.
func TestHistoryBeforeAI(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"T","content":"<p>mine</p>"}`)
	p = e.patch(p, `,"reason":"before_ai"`)
	p = e.patch(p, `,"reason":"before_ai"`) // a second accept of the same text adds nothing
	vs := e.versions(p.ID)
	if len(vs) != 1 || vs[0].Reason != "before_ai" {
		t.Fatalf("%+v", vs)
	}
	var v core.PostVersion
	e.api("GET", fmt.Sprintf("/api/posts/%s/versions/%d", p.ID, vs[0].ID), "", 200, &v)
	if v.Content != "<p>mine</p>" || v.Title != "T" {
		t.Fatalf("%+v", v)
	}
	// With fields, the text before them is kept.
	e.now = e.now.Add(time.Second)
	p = e.patch(p, `,"content":"<p>AI text</p>","reason":"before_ai"`)
	if vs = e.versions(p.ID); len(vs) != 1 || p.Content != "<p>AI text</p>" {
		t.Fatalf("%+v", vs) // the same text as the newest entry
	}
	e.now = e.now.Add(time.Second)
	e.patch(p, `,"content":"<p>more AI</p>","reason":"before_ai"`)
	if vs = e.versions(p.ID); len(vs) != 2 || vs[0].Reason != "before_ai" {
		t.Fatalf("%+v", vs)
	}
}
