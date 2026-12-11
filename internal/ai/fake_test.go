package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// memStore is the part of core.Store the service uses.
type memStore struct {
	core.Store
	mu       sync.Mutex
	settings core.Settings
	runs     []core.AIRun
}

func (m *memStore) GetSettings(context.Context) (core.Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.settings, nil
}

func (m *memStore) AddAIRun(_ context.Context, r core.AIRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs = append(m.runs, r)
	return nil
}

func (m *memStore) AIUsage(_ context.Context, since time.Time) (core.AIUsage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := core.AIUsage{Since: since, ByAction: map[string]int{}}
	for _, r := range m.runs {
		u.Runs++
		u.InputTokens += r.InputTokens
		u.OutputTokens += r.OutputTokens
		u.ByAction[r.Action]++
		if r.Error != "" {
			u.Failed++
		}
	}
	return u, nil
}

func (m *memStore) lastRun(t *testing.T) core.AIRun {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.runs) == 0 {
		t.Fatal("no run recorded")
	}
	return m.runs[len(m.runs)-1]
}

type memSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSecrets) Set(_ context.Context, name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[name] = value
	return nil
}

func (s *memSecrets) Get(_ context.Context, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[name]
	if !ok {
		return "", core.ErrNotFound
	}
	return v, nil
}

func (s *memSecrets) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, name)
	return nil
}

// Styles of fake endpoint.
const (
	styleOpenAI = "openai" // strict: SSE with a usage chunk, usage in JSON answers
	styleOllama = "ollama" // SSE without usage, role in every delta, finish_reason
	styleProse  = "prose"  // ignores stream; wraps answers in prose, fences and a think block; no /models
)

type chatReq struct {
	Model       string    `json:"model"`
	Messages    []message `json:"messages"`
	Stream      bool      `json:"stream"`
	Temperature *float64  `json:"temperature"`
}

func (r chatReq) system() string {
	if len(r.Messages) > 1 {
		return r.Messages[0].Content
	}
	return ""
}

func (r chatReq) user() string { return r.Messages[len(r.Messages)-1].Content }

// fakeAI is an OpenAI-compatible server.
type fakeAI struct {
	*httptest.Server
	style  string
	answer func(chatReq) string // the content to send
	// fail, when set, answers instead with this status and body.
	fail     func(chatReq) (int, string)
	block    chan struct{} // when set, chat waits for it or for the client to leave
	left     chan struct{} // closed when a blocked request was given up by the client
	mu       sync.Mutex
	requests []chatReq
	auth     []string
}

func newFake(t *testing.T, style string, answer func(chatReq) string) *fakeAI {
	f := &fakeAI{style: style, answer: answer, left: make(chan struct{})}
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
		f.record(r, nil)
		if f.style == styleProse {
			http.NotFound(w, r)
			return
		}
		if code, body := f.failure(chatReq{}); code == http.StatusUnauthorized {
			http.Error(w, body, code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"object":"list","data":[{"id":"small:1b","object":"model"},{"id":"big:7b","object":"model"}]}`)
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req chatReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		f.record(r, &req)
		if f.block != nil {
			select {
			case <-f.block:
			case <-r.Context().Done():
				once.Do(func() { close(f.left) })
				return
			}
		}
		if code, body := f.failure(req); code != 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			fmt.Fprint(w, body)
			return
		}
		f.reply(w, req)
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(func() {
		if f.block != nil {
			select {
			case <-f.block:
			default:
				close(f.block)
			}
		}
		f.Close()
	})
	return f
}

func (f *fakeAI) failure(req chatReq) (int, string) {
	if f.fail == nil {
		return 0, ""
	}
	return f.fail(req)
}

func (f *fakeAI) record(r *http.Request, req *chatReq) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if req != nil {
		f.requests = append(f.requests, *req)
	}
}

func (f *fakeAI) chats() []chatReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]chatReq(nil), f.requests...)
}

func (f *fakeAI) base() string { return f.URL + "/v1" }

func (f *fakeAI) reply(w http.ResponseWriter, req chatReq) {
	content := f.answer(req)
	model := req.Model
	switch {
	case f.style == styleProse:
		if strings.Contains(req.system(), "copy editor") {
			content = "Sure! Here are my corrections:\n```json\n" + content + "\n```\nI hope this helps."
		} else if strings.Contains(req.system(), "rewrite") {
			content = "Here is the rewritten text:\n\n" + content
		}
		content = "<think>The user wants me to check this. Let me think about { and [ carefully.</think>\n" + content
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"model":   model,
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": content, "reasoning_content": "hidden {"}}},
		})
	case !req.Stream:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"model":   model,
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": content}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 11, "completion_tokens": 7, "total_tokens": 18},
		})
	default:
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		runes := []rune(content)
		for i := 0; i < len(runes); i += 4 {
			piece := string(runes[i:min(i+4, len(runes))])
			delta := map[string]any{"content": piece}
			if f.style == styleOllama {
				delta["role"] = "assistant"
			}
			b, _ := json.Marshal(map[string]any{"model": model, "object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
			fl.Flush()
		}
		if f.style == styleOpenAI {
			fmt.Fprint(w, `data: {"model":"`+model+`","choices":[],"usage":{"prompt_tokens":21,"completion_tokens":9}}`+"\n\n")
		} else {
			fmt.Fprint(w, `data: {"model":"`+model+`","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":"stop"}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}
}

type harness struct {
	svc     *Service
	store   *memStore
	secrets *memSecrets
}

func newHarness(t *testing.T, base, model string) *harness {
	t.Setenv("NEWSDESK_HOME", t.TempDir())
	h := &harness{store: &memStore{settings: core.Settings{AIBaseURL: base, AIModel: model}}, secrets: &memSecrets{m: map[string]string{}}}
	h.svc = New(Deps{Store: h.store, Secrets: h.secrets})
	return h
}

func (h *harness) setKey(base, key string) { h.secrets.m[core.AISecret] = SealKey(base, key) }

func wantIssue(t *testing.T, err error, code string) *core.IssueError {
	t.Helper()
	ie, ok := err.(*core.IssueError)
	if !ok || ie.Issue.Code != code || ie.Issue.Title == "" || ie.Issue.Fix == "" {
		t.Fatalf("got %v, want issue %s", err, code)
	}
	return ie
}
