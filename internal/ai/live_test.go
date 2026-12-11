package ai

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
)

// Live tests against the Ollama of test/e2e/compose.yml (profile "ai"). They
// skip when it is not running. Small models give poor answers: these tests check
// that every answer is handled and placed correctly, and log what came back so
// that a person can judge the quality.

const liveBase = "http://localhost:11435/v1"

var liveModels = []string{"qwen2.5:1.5b", "llama3.2:1b"}

func liveUp(t *testing.T) {
	t.Helper()
	// Local models take minutes per answer on a busy machine, longer than go
	// test's default limit, so these run only when asked for:
	//   NEWSDESK_LIVE_AI=1 go test -run TestLive -timeout 40m ./internal/ai
	if os.Getenv("NEWSDESK_LIVE_AI") == "" {
		t.Skip("set NEWSDESK_LIVE_AI=1 to test against Ollama")
	}
	c := &http.Client{Timeout: 3 * time.Second}
	res, err := c.Get(liveBase + "/models")
	if err != nil {
		t.Skip("Ollama is not running at " + liveBase)
	}
	res.Body.Close()
}

var liveSamples = []struct {
	lang  string
	title string
	paras []string
}{
	{core.LangEnglish, "Goverment announces new bus sceme", []string{
		"The minister said the the city will get 120 new buses by March. Officials recieved the plan on Monday.",
		`"We are commited to clean air," she said.`,
	}},
	{core.LangHindi, "सरकार ने नई बस योजना की घोशणा की", []string{
		"मंत्री ने कहा कि शहर को मार्च तक 120 नई बसें मिलेंगी। अधिकारीयों ने सोमवार को योजना प्राप्त की।",
		"उन्होंने कहा, “हम साफ़ हवा के लिए प्रतिबद्ध हैं।”",
	}},
	{core.LangHinglish, "Sarkar ne nayi bus yojana ka elaan kiya", []string{
		"Mantri ne kaha ki sheher ko March tak 120 nayi buses milengi. Adhikariyon ne somvar ko plan recieve kiya.",
		"Unhone kaha, \"Hum saaf hawa ke liye committed hain.\"",
	}},
}

func TestLiveOllama(t *testing.T) {
	liveUp(t)
	for _, model := range liveModels {
		t.Run(model, func(t *testing.T) {
			h := newHarness(t, liveBase, model)
			ctx := context.Background()

			test, err := h.svc.Test(ctx, core.AIConfig{BaseURL: liveBase, Model: model})
			if err != nil || !test.OK {
				t.Fatalf("test: %+v %v", test, err)
			}
			t.Logf("test: reply %q in %d ms, models %v", test.Reply, test.Millis, test.Models)

			for _, s := range liveSamples {
				req := core.AIReviewRequest{Language: s.lang, Title: s.title}
				texts := map[string]string{"title": s.title}
				for i, p := range s.paras {
					key := string(rune('a' + i))
					req.Paragraphs = append(req.Paragraphs, core.AIParagraph{Key: key, Text: p})
					texts[key] = p
				}
				start := time.Now()
				review, err := h.svc.Review(ctx, req)
				if err != nil {
					// A small model may not manage the format; that must be a clear issue, not a crash.
					// On a busy computer a small model may also run out of time; either must be a clear issue.
					if ie := wantAnyIssue(t, err); ie.Issue.Code != core.IssueAIBadAnswer && ie.Issue.Code != core.IssueAITimeout {
						t.Fatal(err)
					}
					t.Logf("review %s: unusable answer (%v) in %s", s.lang, err, time.Since(start).Round(time.Millisecond))
				} else {
					t.Logf("review %s: %d suggestions, %d dropped, %s", s.lang, len(review.Suggestions), review.Dropped, time.Since(start).Round(time.Millisecond))
					for _, g := range review.Suggestions {
						if cut := slice16(texts[g.Key], g.Start, g.End); cut != g.Find {
							t.Errorf("offsets of %+v give %q", g, cut)
						}
						t.Logf("  %s %s: %q → %q (%s)", g.Key, g.Kind, g.Find, g.Replace, g.Reason)
					}
				}

				text := strings.Join(s.paras, "\n\n")
				var chunks int
				start = time.Now()
				rw, err := h.svc.Rewrite(ctx, core.AIRewriteRequest{Language: s.lang, Mode: core.RewriteShorter, Text: text}, func(string) { chunks++ })
				if err != nil {
					wantAnyIssue(t, err)
					t.Logf("rewrite %s: %v after %s", s.lang, err, time.Since(start).Round(time.Millisecond))
					continue
				}
				var warns []string
				for _, w := range rw.Warnings {
					warns = append(warns, w.Code+": "+w.Detail)
				}
				t.Logf("rewrite %s: %d chunks, %s\n  %q\n  warnings: %v", s.lang, chunks, time.Since(start).Round(time.Millisecond), rw.Text, warns)
			}
			hl, err := h.svc.Rewrite(ctx, core.AIRewriteRequest{Language: core.LangHindi, Mode: core.RewriteHeadlines, Text: strings.Join(liveSamples[1].paras, "\n\n")}, nil)
			if err != nil {
				wantAnyIssue(t, err)
				t.Logf("headlines hi: %v", err)
			} else {
				t.Logf("headlines hi: %q warnings %d", hl.Options, len(hl.Warnings))
			}
			u, _ := h.svc.Usage(ctx, time.Now().Add(-time.Hour))
			t.Logf("usage: %+v", u)
		})
	}
}

func wantAnyIssue(t *testing.T, err error) *core.IssueError {
	t.Helper()
	ie, ok := err.(*core.IssueError)
	if !ok || ie.Issue.Title == "" {
		t.Fatalf("not an explained issue: %v", err)
	}
	return ie
}
