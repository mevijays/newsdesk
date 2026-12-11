package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"newsdesk/internal/core"
)

var styles = []string{styleOpenAI, styleOllama, styleProse}

// slice16 cuts s by UTF-16 offsets, as the browser will.
func slice16(s string, start, end int) string {
	u := utf16.Encode([]rune(s))
	if start < 0 || end > len(u) || start > end {
		return "<out of range>"
	}
	return string(utf16.Decode(u[start:end]))
}

func TestTestConnection(t *testing.T) {
	for _, style := range styles {
		t.Run(style, func(t *testing.T) {
			f := newFake(t, style, func(chatReq) string { return "OK" })
			h := newHarness(t, "", "")
			got, err := h.svc.Test(context.Background(), core.AIConfig{BaseURL: f.base() + "/", Model: "big:7b", Key: "sk-test"})
			if err != nil || !got.OK || got.Reply != "OK" || got.Model != "big:7b" || got.Issue != nil {
				t.Fatalf("%+v %v", got, err)
			}
			if style == styleProse && len(got.Models) != 0 || style != styleProse && !slices.Equal(got.Models, []string{"big:7b", "small:1b"}) {
				t.Fatalf("models %v", got.Models)
			}
			if f.auth[len(f.auth)-1] != "Bearer sk-test" {
				t.Fatal("key not sent")
			}
			if r := h.store.lastRun(t); r.Action != "test" || r.Error != "" {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestTestPicksAModelAndExplainsProblems(t *testing.T) {
	f := newFake(t, styleOllama, func(chatReq) string { return "OK." })
	h := newHarness(t, "", "")
	got, _ := h.svc.Test(context.Background(), core.AIConfig{BaseURL: f.base()})
	if !got.OK || got.Model != "big:7b" {
		t.Fatalf("%+v", got)
	}
	if f.auth[0] != "" {
		t.Fatal("a key was sent although none is stored")
	}

	got, err := h.svc.Test(context.Background(), core.AIConfig{BaseURL: ""})
	if err != nil || got.OK || got.Issue.Code != core.IssueAIOff {
		t.Fatalf("%+v %v", got, err)
	}

	f.fail = func(r chatReq) (int, string) {
		return 404, `{"error":{"message":"model \"nope\" not found, try pulling it first","type":"api_error"}}`
	}
	got, _ = h.svc.Test(context.Background(), core.AIConfig{BaseURL: f.base(), Model: "nope"})
	if got.OK || got.Issue.Code != core.IssueAINoModel || len(got.Models) != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestNotConfigured(t *testing.T) {
	h := newHarness(t, "", "m")
	_, err := h.svc.Review(context.Background(), core.AIReviewRequest{Title: "A headline"})
	wantIssue(t, err, core.IssueAIOff)
	_, err = h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Some text"}, nil)
	wantIssue(t, err, core.IssueAIOff)

	h.store.settings = core.Settings{AIBaseURL: "http://127.0.0.1:1/v1"}
	_, err = h.svc.Review(context.Background(), core.AIReviewRequest{Title: "A headline"})
	wantIssue(t, err, core.IssueAINoModel)
	if len(h.store.runs) != 0 {
		t.Fatal("a call that was never made was recorded")
	}
}

func TestStatusErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		key    bool
		code   string
	}{
		{401, `{"error":{"message":"Incorrect API key provided: sk-abc***"}}`, true, core.IssueAIBadKey},
		{401, `{"error":"unauthorized"}`, false, core.IssueAIBadKey},
		{403, `forbidden`, true, core.IssueAIBadKey},
		{404, `{"error":{"message":"The model 'x' does not exist","code":"model_not_found"}}`, true, core.IssueAINoModel},
		{400, `{"error":{"message":"invalid model ID"}}`, true, core.IssueAINoModel},
		{404, `404 page not found`, true, core.IssueAIUnreachable},
		{429, `{"error":{"message":"Rate limit reached"}}`, true, core.IssueAIRateLimited},
		{400, `{"error":{"message":"This model's maximum context length is 4096 tokens"}}`, true, core.IssueAITooLong},
		{413, `too large`, true, core.IssueAITooLong},
		{500, `{"error":"llama runner process has terminated"}`, true, core.IssueAIUnreachable},
		{502, `bad gateway`, false, core.IssueAIUnreachable},
		{422, `{"detail":"weird"}`, false, core.IssueAIBadAnswer},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.status, c.code), func(t *testing.T) {
			f := newFake(t, styleOpenAI, func(chatReq) string { return "" })
			f.fail = func(chatReq) (int, string) { return c.status, c.body }
			h := newHarness(t, f.base(), "x")
			if c.key {
				h.setKey(f.base(), "sk-abcdef")
			}
			_, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Some text here."}, nil)
			ie := wantIssue(t, err, c.code)
			if strings.Contains(ie.Error(), "sk-abc") || strings.Contains(ie.Issue.Detail, "Incorrect") {
				t.Fatal("the endpoint's message was passed on")
			}
			if r := h.store.lastRun(t); r.Error != c.code || r.Action != "rewrite:shorter" {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestTemperatureRefused(t *testing.T) {
	f := newFake(t, styleOpenAI, func(chatReq) string { return "[]" })
	f.fail = func(r chatReq) (int, string) {
		if r.Temperature != nil {
			return 400, `{"error":{"message":"Unsupported value: 'temperature' does not support 0.1 with this model."}}`
		}
		return 0, ""
	}
	h := newHarness(t, f.base(), "o-model")
	got, err := h.svc.Review(context.Background(), core.AIReviewRequest{Paragraphs: []core.AIParagraph{{Key: "a", Text: "Fine text."}}})
	if err != nil || len(got.Suggestions) != 0 || len(f.chats()) != 2 {
		t.Fatalf("%+v %v %d", got, err, len(f.chats()))
	}
}

func TestKeyGoesOnlyToItsHost(t *testing.T) {
	f := newFake(t, styleOpenAI, func(chatReq) string { return "Short." })
	f.fail = func(chatReq) (int, string) { return 401, `{"error":"no key"}` }
	h := newHarness(t, f.base(), "m")
	h.setKey("https://old.example/v1", "sk-old")
	_, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Some text."}, nil)
	if ie := wantIssue(t, err, core.IssueAIBadKey); !strings.Contains(ie.Issue.Title, "another address") {
		t.Fatal(ie.Issue.Title)
	}
	for _, a := range f.auth {
		if a != "" {
			t.Fatal("the key of another host was sent")
		}
	}

	// The same host with another path keeps the key.
	h.setKey(strings.Replace(f.base(), "/v1", "/other", 1), "sk-right")
	f.fail = nil
	if _, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Some text."}, nil); err != nil {
		t.Fatal(err)
	}
	if f.auth[len(f.auth)-1] != "Bearer sk-right" {
		t.Fatal(f.auth)
	}

	// Test with an empty key uses the stored one only for its host.
	other := newFake(t, styleOpenAI, func(chatReq) string { return "OK" })
	other.fail = func(chatReq) (int, string) { return 401, "{}" }
	got, _ := h.svc.Test(context.Background(), core.AIConfig{BaseURL: other.base(), Model: "m"})
	if got.OK || got.Issue.Code != core.IssueAIBadKey || slices.ContainsFunc(other.auth, func(a string) bool { return a != "" }) {
		t.Fatalf("%+v %v", got, other.auth)
	}
}

func TestRedirectToAnotherHostIsNotFollowed(t *testing.T) {
	target := newFake(t, styleOpenAI, func(chatReq) string { return "stolen" })
	mover := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer mover.Close()
	h := newHarness(t, mover.URL+"/v1", "m")
	h.setKey(mover.URL+"/v1", "sk-secret")
	_, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Secret story."}, nil)
	wantIssue(t, err, core.IssueAIUnreachable)
	if len(target.chats()) != 0 || len(target.auth) != 0 {
		t.Fatal("the request followed the redirect")
	}
}

func TestUnreachable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	h := newHarness(t, "http://"+addr+"/v1", "m")
	_, err = h.svc.Review(context.Background(), core.AIReviewRequest{Title: "Headline here"})
	if ie := wantIssue(t, err, core.IssueAIUnreachable); !strings.Contains(ie.Issue.Detail, addr) {
		t.Fatal(ie.Issue.Detail)
	}
	got, err := h.svc.Test(context.Background(), core.AIConfig{BaseURL: "http://" + addr + "/v1", Model: "m"})
	if err != nil || got.OK || got.Issue.Code != core.IssueAIUnreachable {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestTimeout(t *testing.T) {
	f := newFake(t, styleOpenAI, func(chatReq) string { return "late" })
	f.block = make(chan struct{})
	h := newHarness(t, f.base(), "m")
	h.svc.answerTimeout = 100 * time.Millisecond
	_, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Some text."}, nil)
	wantIssue(t, err, core.IssueAITimeout)
	<-f.left // the endpoint call was given up
	if r := h.store.lastRun(t); r.Error != core.IssueAITimeout {
		t.Fatalf("%+v", r)
	}
}

func TestTimeoutWhileStreaming(t *testing.T) {
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Half a sen"}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	defer srv.Close()
	defer close(stop)
	h := newHarness(t, srv.URL+"/v1", "m")
	h.svc.answerTimeout = 200 * time.Millisecond
	var got []string
	_, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Some text."}, func(s string) { got = append(got, s) })
	wantIssue(t, err, core.IssueAITimeout)
	if strings.Join(got, "") != "Half a sen" {
		t.Fatal(got)
	}
}

func TestCancelStopsTheEndpointCall(t *testing.T) {
	f := newFake(t, styleOllama, func(chatReq) string { return "never" })
	f.block = make(chan struct{})
	h := newHarness(t, f.base(), "m")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := h.svc.Review(ctx, core.AIReviewRequest{Title: "Some headline"})
		done <- err
	}()
	for len(f.chats()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	<-f.left
	if r := h.store.lastRun(t); r.Error != "cancelled" {
		t.Fatalf("%+v", r)
	}
}

// reviewAnswer is what a good model would answer for the samples below, and
// some of what a bad one adds.
const (
	enTitle = "Goverment announces new scheme"
	enP1    = "The minister said the the plan will cost ₹500 crore. 😀 Officials recieved the report on Monday."
	enP2    = `He said, "We are commited to this." The comittee will meet again.`
	enP3    = "The report was late. The report was wrong."
	enP4    = "The report was late. The report was wrong. Again."

	hiTitle = "सरकार ने नई योजना की घोशणा की"
	hiP1    = "मंत्री ने कहा कि योजना पर ५०० करोड़ रुपये खर्च होंगे। 👍🏽 अधिकारीयों ने रिपोर्ट दी।"
	hiP2    = "उन्होंने कहा, “हम तैयार हैं।” यह बहुत ज़रूरी है।" // ज़ precomposed

	hgTitle = "Sarkar ne nayi yojana ka elaan kiya"
	hgP1    = "Mantri ne kaha ki yeh plan bahut zaruri hai aur iska budget 500 crore hai. Logon ne isko achha bataya. Their is no dout about it."
)

func sampleAnswer(r chatReq) string {
	u := r.user()
	switch {
	case strings.Contains(u, "Goverment"):
		return `[
  {"p": 0, "find": "Goverment", "replace": "Government", "kind": "spelling", "reason": "Misspelt word."},
  {"p": 1, "find": "the the", "replace": "the", "kind": "grammar", "reason": "Repeated word."},
  {"p": 1, "find": "recieved", "replace": "received", "kind": "Spelling", "reason": "i before e."},
  {"p": 1, "find": "₹500 crore", "replace": "₹5 billion", "kind": "style", "reason": "International units."},
  {"p": 1, "find": "Monday", "replace": "Somvar", "kind": "spelling", "reason": "x"},
  {"p": 2, "find": "commited", "replace": "committed", "kind": "spelling", "reason": "Inside a quote."},
  {"p": 2, "find": "comittee", "replace": "committee", "kind": "spelling", "reason": ""},
  {"p": 2, "find": "meet again", "replace": "मिलेंगे", "kind": "style", "reason": "x"},
  {"p": 2, "find": "not in the text", "replace": "x", "kind": "grammar"},
  {"p": 3, "find": "report was", "replace": "report is", "kind": "grammar"},
  {"p": 4, "find": "report was", "replace": "report is", "kind": "grammar", "context": "The report was wrong"},
  {"find": "Again", "replace": "Yet again", "kind": "clarity", "reason": "no paragraph number"},
  {"p": 9, "find": "comittee", "replace": "committee", "kind": "spelling", "reason": "duplicate under a wrong number"},
]`
	case strings.Contains(u, "घोशणा"):
		return `{"p":0,"find":"घोशणा","replace":"घोषणा","kind":"spelling","reason":"Correct spelling."}
{"p":1,"find":"अधिकारीयों","replace":"अधिकारियों","kind":"spelling","reason":"Plural form."}
{"p":1,"find":"५०० करोड़","replace":"500 करोड़","kind":"style","reason":"Digits."}
{"p":1,"find":"रिपोर्ट","replace":"report","kind":"style","reason":"English."}
{"p":2,"find":"तैयार","replace":"तत्पर","kind":"style","reason":"Inside the quote."}
{"p":2,"find":"बहुत ` + "\u091c\u093c" + `रूरी","replace":"अत्यंत ` + "\u091c\u093c" + `रूरी","kind":"style","reason":"Decomposed nukta in the answer."}`
	case strings.Contains(u, "Sarkar"):
		return "```json\n" + `{"suggestions": [
  {"p": 1, "find": "bahut zaruri", "replace": "very important", "kind": "clarity", "reason": "English is clearer."},
  {"p": 1, "find": "achha", "replace": "accha", "kind": "spelling", "reason": "Common spelling."},
  {"p": 1, "find": "Their is", "replace": "There is", "kind": "grammar", "reason": "Their is possessive.",},
  {"p": 1, "find": "dout", "replace": "doubt", "kind": "spelling", "reason": "Misspelt."},
  {"p": 1, "find": "500 crore", "replace": "५०० करोड़", "kind": "style", "reason": "Hindi."},
]}` + "\n```"
	}
	return "[]"
}

func TestReviewPlacesSuggestions(t *testing.T) {
	type want struct{ key, find, replace, kind string }
	cases := []struct {
		name    string
		lang    string
		title   string
		paras   []string
		want    []want
		dropped int
	}{
		{"english", core.LangEnglish, enTitle, []string{enP1, enP2, enP3, enP4}, []want{
			{"title", "Goverment", "Government", "spelling"},
			{"k1", "the the", "the", "grammar"},
			{"k1", "recieved", "received", "spelling"},
			{"k2", "comittee", "committee", "spelling"},
			{"k4", "report was", "report is", "grammar"},
			{"k4", "Again", "Yet again", "clarity"},
		}, 7},
		{"hindi", core.LangAuto, hiTitle, []string{hiP1, hiP2}, []want{
			{"title", "घोशणा", "घोषणा", "spelling"},
			{"k1", "अधिकारीयों", "अधिकारियों", "spelling"},
			{"k2", "बहुत ज़रूरी", "अत्यंत ज़रूरी", "style"},
		}, 3},
		{"hinglish", core.LangAuto, hgTitle, []string{hgP1}, []want{
			{"k1", "Their is", "There is", "grammar"},
			{"k1", "dout", "doubt", "spelling"},
		}, 3},
	}
	for _, c := range cases {
		for _, style := range styles {
			t.Run(c.name+"/"+style, func(t *testing.T) {
				f := newFake(t, style, sampleAnswer)
				h := newHarness(t, f.base(), "m")
				req := core.AIReviewRequest{PostID: "p1", Language: c.lang, Title: c.title}
				texts := map[string]string{"title": c.title}
				for i, p := range c.paras {
					key := fmt.Sprintf("k%d", i+1)
					req.Paragraphs = append(req.Paragraphs, core.AIParagraph{Key: key, Text: p})
					texts[key] = p
				}
				got, err := h.svc.Review(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				var have []want
				for _, s := range got.Suggestions {
					have = append(have, want{s.Key, s.Find, s.Replace, s.Kind})
					if cut := slice16(texts[s.Key], s.Start, s.End); cut != s.Find {
						t.Errorf("%s: offsets %d-%d give %q, not %q", s.ID, s.Start, s.End, cut, s.Find)
					}
					if s.Reason == "" || s.ID == "" {
						t.Errorf("%+v", s)
					}
				}
				if !slices.Equal(have, c.want) || got.Dropped != c.dropped {
					t.Fatalf("got %v dropped %d\nwant %v dropped %d", have, got.Dropped, c.want, c.dropped)
				}
				r := h.store.lastRun(t)
				if r.Action != "review" || r.PostID != "p1" || r.Error != "" {
					t.Fatalf("%+v", r)
				}
				if style == styleProse && (r.InputTokens != 0 || r.OutputTokens != 0) || style != styleProse && r.InputTokens != 11 {
					t.Fatalf("tokens %+v", r)
				}
				sys := f.chats()[0].system()
				if !strings.Contains(sys, "Never translate") || !strings.Contains(sys, "names, numbers") {
					t.Fatal("the prompt lost its rules")
				}
			})
		}
	}
}

func TestReviewLanguageInPrompt(t *testing.T) {
	f := newFake(t, styleOpenAI, func(chatReq) string { return "No mistakes found." })
	h := newHarness(t, f.base(), "m")
	for text, want := range map[string]string{hgP1: "Hinglish", hiP1: "Devanagari", "A plain English sentence about a match.": "English"} {
		got, err := h.svc.Review(context.Background(), core.AIReviewRequest{Language: core.LangAuto, Paragraphs: []core.AIParagraph{{Key: "a", Text: text}}})
		if err != nil || len(got.Suggestions) != 0 {
			t.Fatal(got, err)
		}
		chats := f.chats()
		if sys := chats[len(chats)-1].system(); !strings.Contains(sys, "The text is "+want) && !strings.Contains(sys, "The text is Hindi written in "+want) {
			t.Errorf("%s: %s", want, sys)
		}
	}
}

func TestReviewChunksLongStories(t *testing.T) {
	f := newFake(t, styleOpenAI, func(r chatReq) string {
		return `[{"p": 0, "find": "Teh", "replace": "The", "kind": "spelling"}]`
	})
	h := newHarness(t, f.base(), "m")
	h.svc.chunkTokens = 60
	req := core.AIReviewRequest{Title: "Teh headline"}
	for i := range 12 {
		req.Paragraphs = append(req.Paragraphs, core.AIParagraph{Key: fmt.Sprint(i), Text: fmt.Sprintf("Paragraph %d has some words in it so that the chunks fill up.", i)})
	}
	req.Paragraphs = append(req.Paragraphs, core.AIParagraph{Key: "empty", Text: "  "}, core.AIParagraph{Key: "image", Text: "￼"})
	got, err := h.svc.Review(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	chats := f.chats()
	if len(chats) < 3 {
		t.Fatalf("%d requests", len(chats))
	}
	// Only the first chunk has the headline, so its suggestion is placed once and the others are dropped.
	if len(got.Suggestions) != 1 || got.Dropped != len(chats)-1 || !strings.Contains(chats[0].user(), "[0] (headline) Teh headline") {
		t.Fatalf("%+v", got)
	}
	last := chats[len(chats)-1].user()
	if !strings.Contains(last, "[12] Paragraph 11") || strings.Contains(last, "￼") {
		t.Fatal(last)
	}
	if r := h.store.lastRun(t); r.InputTokens != 11*len(chats) || len(h.store.runs) != 1 {
		t.Fatalf("%+v", h.store.runs)
	}

	h.svc.maxTokens = 50
	_, err = h.svc.Review(context.Background(), req)
	wantIssue(t, err, core.IssueAITooLong)
}

func TestMalformedReviewAnswers(t *testing.T) {
	para := "Teh cat sat."
	cases := map[string]struct {
		answer string
		n      int
		code   string
	}{
		"prose only":        {"I could not find anything wrong.", 0, ""},
		"broken json":       {`[{"p": 1, "find": "Teh", "replace": `, 0, core.IssueAIBadAnswer},
		"rambling":          {strings.Repeat("The text looks fine to me overall. ", 20), 0, core.IssueAIBadAnswer},
		"json lines":        {`{"p":1,"find":"Teh","replace":"The","kind":"spelling"}` + "\n" + `{"p":1,"find":"sat","replace":"sits","kind":"grammar"}`, 2, ""},
		"trailing commas":   {`[{"p":1,"find":"Teh","replace":"The",},]`, 1, ""},
		"think first":       {"<think>maybe [ or {</think>\n[{\"p\":1,\"find\":\"Teh\",\"replace\":\"The\"}]", 1, ""},
		"unclosed think":    {"<think>I am still thinking about [", 0, core.IssueAIBadAnswer},
		"fenced with prose": {"Here you go:\n```json\n[{\"P\":\"[1]\",\"Find\":\"Teh\",\"Replace\":\"The\",\"Kind\":\"typo\"}]\n```", 1, ""},
		"wrapped object":    {`{"corrections": [{"paragraph": 1, "find": "Teh", "replace": "The"}]}`, 1, ""},
		"empty list":        {"[]", 0, ""},
		"string numbers":    {`[{"p":"1","find":"Teh","replace":"The"}]`, 1, ""},
		"line break inside": {"[{\"p\":1,\"find\":\"Teh\",\"replace\":\"The\",\"reason\":\"two\nlines\"}]", 1, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, styleOllama, func(chatReq) string { return c.answer })
			h := newHarness(t, f.base(), "m")
			got, err := h.svc.Review(context.Background(), core.AIReviewRequest{Paragraphs: []core.AIParagraph{{Key: "a", Text: para}}})
			if c.code != "" {
				wantIssue(t, err, c.code)
				return
			}
			if err != nil || len(got.Suggestions) != c.n {
				t.Fatalf("%+v %v", got, err)
			}
		})
	}
}

func TestMalformedHTTPAnswers(t *testing.T) {
	for name, body := range map[string]string{
		"html":          "<html>hello</html>",
		"empty":         "",
		"no choices":    `{"object":"chat.completion"}`,
		"empty content": `{"choices":[{"message":{"content":""}}]}`,
		"null content":  `{"choices":[{"message":{"content":null}}]}`,
		"error in 200":  `{"error":{"message":"something broke"}}`,
		"sse no data":   "event: ping\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
			defer srv.Close()
			h := newHarness(t, srv.URL, "m")
			_, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Some text."}, nil)
			wantIssue(t, err, core.IssueAIBadAnswer)
		})
	}
}

func TestRewriteStreams(t *testing.T) {
	const original = "The council met on Tuesday. It approved 12 new buses for the city."
	const result = "On Tuesday the council approved 12 new buses."
	for _, style := range styles {
		t.Run(style, func(t *testing.T) {
			f := newFake(t, style, func(chatReq) string { return result })
			h := newHarness(t, f.base(), "m")
			var chunks []string
			got, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{PostID: "p9", Language: core.LangEnglish, Mode: core.RewriteShorter, Text: original, Context: "Earlier paragraph."},
				func(s string) { chunks = append(chunks, s) })
			if err != nil || got.Text != result || len(got.Warnings) != 0 || got.Model != "m" {
				t.Fatalf("%+v %v", got, err)
			}
			req := f.chats()[0]
			if !req.Stream || !strings.Contains(req.user(), "Earlier paragraph.") || !strings.Contains(req.user(), original) {
				t.Fatalf("%+v", req)
			}
			joined := strings.Join(chunks, "")
			switch style {
			case styleProse: // stream ignored: one piece, thinking left out
				if len(chunks) != 1 || strings.Contains(joined, "think") {
					t.Fatal(chunks)
				}
			default:
				if len(chunks) < 5 || joined != result {
					t.Fatal(chunks)
				}
			}
			r := h.store.lastRun(t)
			wantIn := map[string]int{styleOpenAI: 21, styleOllama: 0, styleProse: 0}[style]
			if r.Action != "rewrite:shorter" || r.PostID != "p9" || r.InputTokens != wantIn {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestRewriteHeadlines(t *testing.T) {
	answer := "Here are 5 headlines:\n1. \"Council approves 12 new buses\"\n2) **City gets 12 buses**\n- Buses for the city\n* Council says yes to buses\n• Twelve new buses on Tuesday\n6. One too many"
	f := newFake(t, styleOllama, func(chatReq) string { return answer })
	h := newHarness(t, f.base(), "m")
	got, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteHeadlines, Text: "The council met on Tuesday. It approved 12 new buses for the city."}, nil)
	want := []string{"Council approves 12 new buses", "City gets 12 buses", "Buses for the city", "Council says yes to buses", "Twelve new buses on Tuesday"}
	if err != nil || !slices.Equal(got.Options, want) || got.Text != "" {
		t.Fatalf("%q %v", got.Options, err)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != warnNumbers || !strings.Contains(got.Warnings[0].Detail, "twelve") {
		t.Fatalf("%+v", got.Warnings) // "Twelve" is a number word the text does not have
	}

	f.answer = func(chatReq) string { return "Sorry, I cannot help with that." }
	_, err = h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteHeadlines, Text: "Some text."}, nil)
	wantIssue(t, err, core.IssueAIBadAnswer)
}

func TestRewriteWarnings(t *testing.T) {
	cases := []struct {
		name, mode, lang, original, result string
		want                               []string
	}{
		{"kept", core.RewriteSimpler, core.LangEnglish, `Ravi Kumar said "we will win" after 3 goals.`, `Ravi Kumar said "we will win" after 3 goals.`, nil},
		{"changed number", core.RewriteShorter, core.LangEnglish, "Prices rose 4 percent in March.", "Prices rose 5 percent in March.", []string{warnNumbers}},
		{"dropped number", core.RewriteFormal, core.LangEnglish, "Prices rose 4 percent in March.", "Prices rose in March.", []string{warnNumbers}},
		{"quote changed", core.RewriteFormal, core.LangEnglish, `She said “the plan is ready”.`, `She stated: “the plan is complete”.`, []string{warnQuotes}},
		{"new name", core.RewriteLonger, core.LangEnglish, "The minister spoke in Delhi.", "The minister, Amit Shah, spoke in Delhi.", []string{warnNames}},
		{"hindi digits same", core.RewriteSimpler, core.LangHindi, "५०० लोग आए।", "५०० लोग पहुँचे।", nil},
		{"hindi to english", core.RewriteSimpler, core.LangHindi, "५०० लोग आए।", "500 people came.", []string{warnScript}},
		{"hindi quote", core.RewriteShorter, core.LangHindi, "उन्होंने कहा, “हम तैयार हैं।”", "उन्होंने कहा, “हम तैयार नहीं हैं।”", []string{warnQuotes}},
		{"hinglish kept", core.RewriteSimpler, core.LangHinglish, "Mantri ne kaha ki budget 500 crore hai.", "Mantri ne bataya ki budget 500 crore hai.", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t, styleOpenAI, func(chatReq) string { return c.result })
			h := newHarness(t, f.base(), "m")
			got, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: c.mode, Language: c.lang, Text: c.original}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var codes []string
			for _, w := range got.Warnings {
				codes = append(codes, w.Code)
				if w.Severity != "warning" || w.Title == "" {
					t.Error(w)
				}
			}
			if !slices.Equal(codes, c.want) {
				t.Fatalf("got %v %+v, want %v", codes, got.Warnings, c.want)
			}
		})
	}
}

func TestRewriteCleansAnswer(t *testing.T) {
	for answer, want := range map[string]string{
		"Here is the shorter version:\n\nThe council approved buses.": "The council approved buses.",
		"<<<\nThe council approved buses.\n>>>":                       "The council approved buses.",
		"\"The council approved buses.\"":                             "The council approved buses.",
		"```\nThe council approved buses.\n```":                       "The council approved buses.",
		"<think>hm</think>First.\n\n\n\nSecond.":                      "First.\n\nSecond.",
		"Sure! The council approved buses.\n\nMore here.":             "The council approved buses.\n\nMore here.",
	} {
		if got := cleanRewrite(answer, "The council met. It approved buses."); got != want {
			t.Errorf("%q: got %q", answer, got)
		}
	}
}

func TestRewriteLimits(t *testing.T) {
	f := newFake(t, styleOpenAI, func(chatReq) string { return "x" })
	h := newHarness(t, f.base(), "m")
	h.svc.maxTokens = 400
	_, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: strings.Repeat("word ", 200)}, nil)
	wantIssue(t, err, core.IssueAITooLong)
	// A long context is cut, not refused.
	if _, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "Short text.", Context: strings.Repeat("context ", 2000)}, nil); err != nil {
		t.Fatal(err)
	}
	if n := len(f.chats()[0].user()); n > 2000 {
		t.Fatalf("context not cut: %d", n)
	}
	if _, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: "poem", Text: "x"}, nil); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

func TestUsage(t *testing.T) {
	f := newFake(t, styleOpenAI, func(chatReq) string { return "OK" })
	h := newHarness(t, f.base(), "m")
	h.svc.Test(context.Background(), core.AIConfig{BaseURL: f.base(), Model: "m"})
	h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteSummary, Text: "Some text."}, nil)
	u, err := h.svc.Usage(context.Background(), time.Now().Add(-time.Hour))
	if err != nil || u.Runs != 2 || u.ByAction["test"] != 1 || u.ByAction["rewrite:summary"] != 1 || u.InputTokens != 11+21 {
		t.Fatalf("%+v %v", u, err)
	}
}

func TestAnswerLengthIsCapped(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"A shorter text that goes on and"},"finish_reason":"length"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	h := newHarness(t, srv.URL, "m")
	got, err := h.svc.Rewrite(context.Background(), core.AIRewriteRequest{Mode: core.RewriteShorter, Text: "A text."}, nil)
	if err != nil || len(got.Warnings) != 1 || got.Warnings[0].Code != warnCut {
		t.Fatalf("%+v %v", got, err)
	}
	if n, ok := body["max_tokens"].(float64); !ok || n < 1024 {
		t.Fatalf("max_tokens %v", body["max_tokens"])
	}
}
