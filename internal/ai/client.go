package ai

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// The endpoint is called with the chat completions request and GET /models only:
// no JSON mode, tools or other features that "OpenAI-compatible" services differ on.

const (
	maxAnswer   = 4 << 20  // bytes of one answer
	maxErrorMsg = 64 << 10 // bytes read of an error answer
)

type endpoint struct {
	base      string // no trailing slash
	model     string
	key       string
	otherHost bool // a key is stored, but for another host, so none is sent
}

func (e endpoint) host() string { return hostOf(e.base) }

type chatOptions struct {
	stream      bool
	temperature float64 // 0 leaves it out
	// maxTokens caps the answer, so that a small model caught repeating itself
	// stops; 0 leaves it out.
	maxTokens int
}

type answer struct {
	cut    bool   // the answer reached the length limit
	text   string // the content, with any thinking removed
	model  string
	input  int
	output int
}

// newHTTPClient connects within about 10 seconds; the whole answer has its own,
// longer limit (Service.answerTimeout).
func newHTTPClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	t.TLSHandshakeTimeout = 10 * time.Second
	return &http.Client{Transport: t}
}

// sameOriginOnly keeps the key and story with the configured host: a redirect to
// any other origin is not followed.
func sameOriginOnly(c *http.Client) *http.Client {
	cc := *c
	cc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || origin(req.URL.String()) != origin(via[0].URL.String()) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return &cc
}

var (
	errAnswerTimeout = errors.New("ai: no complete answer in time")
	errTemperature   = errors.New("ai: the model refuses temperature or max_tokens")
)

// call sends one request and classifies failures. The caller closes the body.
func (s *Service) call(ctx context.Context, ep endpoint, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, ep.base+path, rd)
	if err != nil {
		return nil, errUnreachable(ep.host(), err)
	}
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "NewsDesk/"+core.Version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if ep.key != "" {
		req.Header.Set("Authorization", "Bearer "+ep.key)
	}
	res, err := s.http.Do(req)
	if err != nil {
		return nil, s.netError(ctx, ep, err)
	}
	if res.StatusCode >= 300 {
		defer res.Body.Close()
		msg, _ := io.ReadAll(io.LimitReader(res.Body, maxErrorMsg))
		return nil, statusError(ep, res, errorMessage(msg))
	}
	return res, nil
}

// netError explains a failure to get an answer. Cancellation by the caller is
// returned as it is, so that the API can stay quiet about it.
func (s *Service) netError(ctx context.Context, ep endpoint, err error) error {
	if ctx.Err() != nil {
		if errors.Is(context.Cause(ctx), errAnswerTimeout) {
			return withCause(errTimeout(s.timeoutText()), err)
		}
		return ctx.Err()
	}
	var certErr *tls.CertificateVerificationError
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &certErr) || errors.As(err, &unknownAuthority) || errors.As(err, &hostname) || errors.As(err, &invalid) {
		return errCertificate(ep.host(), err)
	}
	return errUnreachable(ep.host(), err)
}

func (s *Service) timeoutText() string {
	if s.answerTimeout >= time.Minute {
		return fmt.Sprintf("%d minutes", int(s.answerTimeout.Minutes()))
	}
	return s.answerTimeout.String()
}

// errorMessage reads the message of an error answer, in the forms services use.
// It is used to classify only, never shown or logged.
func errorMessage(b []byte) string {
	var v struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Detail  string          `json:"detail"`
	}
	if json.Unmarshal(b, &v) != nil {
		return string(b)
	}
	var inner struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
		Type    string `json:"type"`
	}
	var text string
	if json.Unmarshal(v.Error, &inner) == nil {
		text = fmt.Sprint(inner.Message, " ", inner.Code, " ", inner.Type)
	} else if json.Unmarshal(v.Error, &text) != nil {
		text = string(v.Error)
	}
	return text + " " + v.Message + " " + v.Detail
}

func statusError(ep endpoint, res *http.Response, msg string) error {
	low := strings.ToLower(msg)
	host := ep.host()
	tooLong := strings.Contains(low, "context") && (strings.Contains(low, "length") || strings.Contains(low, "window") || strings.Contains(low, "exceed")) ||
		strings.Contains(low, "too many tokens") || strings.Contains(low, "too long") || strings.Contains(low, "maximum") && strings.Contains(low, "token")
	switch status := res.StatusCode; {
	case status >= 300 && status < 400:
		return errMoved(host)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		switch {
		case ep.key != "":
			return errKeyRefused(host)
		case ep.otherHost:
			return errKeyOtherHost(host)
		}
		return errKeyNeeded(host)
	case status == http.StatusTooManyRequests:
		if strings.Contains(low, "context") || strings.Contains(low, "token") && strings.Contains(low, "request too large") {
			return errTooLong("The text is more than this model takes at once.")
		}
		return errRateLimited()
	case status == http.StatusRequestEntityTooLarge || tooLong:
		return errTooLong("The text is more than this model takes at once.")
	case status == http.StatusBadRequest && (strings.Contains(low, "temperature") || strings.Contains(low, "max_tokens")):
		return errTemperature
	case status == http.StatusNotFound || status == http.StatusBadRequest:
		if strings.Contains(low, "model") {
			return errModelMissing(ep.model)
		}
		if status == http.StatusNotFound {
			return errNotOpenAI(host)
		}
		return errBadAnswer(fmt.Sprintf("The AI service refused the request (error %d).", status))
	case status >= 500:
		return errServer(host, status)
	}
	return errBadAnswer(fmt.Sprintf("The AI service answered with error %d.", res.StatusCode))
}

type chatChoice struct {
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	Delta struct {
		Content json.RawMessage `json:"content"`
	} `json:"delta"`
	Text         string `json:"text"` // some servers answer in the old completions form
	FinishReason string `json:"finish_reason"`
}

type chatChunk struct {
	Model   string          `json:"model"`
	Choices []chatChoice    `json:"choices"`
	Usage   *usage          `json:"usage"`
	Error   json.RawMessage `json:"error"`
}

type usage struct {
	Prompt     int `json:"prompt_tokens"`
	Completion int `json:"completion_tokens"`
}

// contentText reads a content that is a string or a list of parts.
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Text string `json:"text"`
	}
	json.Unmarshal(raw, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// chat asks the model and returns its answer. With opts.stream, text goes to
// onText as it arrives (thinking left out); services that ignore stream send it
// all at once. onText runs on the calling goroutine.
func (s *Service) chat(ctx context.Context, ep endpoint, msgs []message, opts chatOptions, onText func(string)) (answer, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, s.answerTimeout, errAnswerTimeout)
	defer cancel()
	body := map[string]any{"model": ep.model, "messages": msgs}
	if opts.stream {
		body["stream"] = true
	}
	if opts.temperature > 0 {
		body["temperature"] = opts.temperature
	}
	if opts.maxTokens > 0 {
		body["max_tokens"] = opts.maxTokens
	}
	res, err := s.call(ctx, ep, http.MethodPost, "/chat/completions", body)
	if errors.Is(err, errTemperature) {
		// A few models accept neither. Ask once more without them.
		delete(body, "temperature")
		delete(body, "max_tokens")
		res, err = s.call(ctx, ep, http.MethodPost, "/chat/completions", body)
	}
	if errors.Is(err, errTemperature) {
		err = errBadAnswer("The AI service refused the request (error 400).")
	}
	if err != nil {
		return answer{}, err
	}
	defer res.Body.Close()
	a, err := readAnswer(io.LimitReader(res.Body, maxAnswer+1), ep.model, onText)
	if err != nil {
		if ctx.Err() != nil {
			return a, s.netError(ctx, ep, err)
		}
		return a, err
	}
	if strings.TrimSpace(a.text) == "" {
		return a, errBadAnswer("The model gave an empty answer.")
	}
	return a, nil
}

// readAnswer reads a server-sent event stream or a single JSON answer, whichever
// arrives: the Content-Type is not always right.
func readAnswer(r io.Reader, model string, onText func(string)) (answer, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	first, err := firstByte(br)
	if err != nil {
		return answer{model: model}, err
	}
	if first == '{' || first == '[' {
		return readJSONAnswer(br, model, onText)
	}
	return readStream(br, model, onText)
}

func firstByte(br *bufio.Reader) (byte, error) {
	for {
		b, err := br.Peek(1)
		if err != nil {
			if err == io.EOF {
				return 0, errBadAnswer("The AI service sent an empty answer.")
			}
			return 0, err
		}
		if bom, _ := br.Peek(3); string(bom) == "\ufeff" {
			br.Discard(3)
			continue
		}
		if !strings.ContainsRune(" \t\r\n", rune(b[0])) {
			return b[0], nil
		}
		br.Discard(1)
	}
}

func readJSONAnswer(r io.Reader, model string, onText func(string)) (answer, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return answer{model: model}, err
	}
	if len(b) > maxAnswer {
		return answer{model: model}, errBadAnswer("The answer was far longer than expected.")
	}
	var c chatChunk
	if json.Unmarshal(b, &c) != nil || (len(c.Choices) == 0 && len(c.Error) == 0) {
		return answer{model: model}, errBadAnswer("The AI service answered in a form NewsDesk does not know.")
	}
	if len(c.Error) > 0 && string(c.Error) != "null" {
		return answer{model: model}, streamError(c.Error)
	}
	a := answer{model: firstNonEmpty(c.Model, model)}
	ch := c.Choices[0]
	a.text = stripThinking(firstNonEmpty(contentText(ch.Message.Content), contentText(ch.Delta.Content), ch.Text))
	a.cut = ch.FinishReason == "length"
	if c.Usage != nil {
		a.input, a.output = c.Usage.Prompt, c.Usage.Completion
	}
	if onText != nil && a.text != "" {
		onText(a.text)
	}
	return a, nil
}

// readStream reads "data: {...}" lines until "data: [DONE]" or the end.
func readStream(r io.Reader, model string, onText func(string)) (answer, error) {
	a := answer{model: model}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), maxAnswer)
	var raw strings.Builder
	var think thinkFilter
	events := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue // event names, ids, comments
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var c chatChunk
		if json.Unmarshal([]byte(data), &c) != nil {
			continue
		}
		events++
		if len(c.Error) > 0 && string(c.Error) != "null" {
			return a, streamError(c.Error)
		}
		if c.Model != "" {
			a.model = c.Model
		}
		if c.Usage != nil {
			a.input, a.output = c.Usage.Prompt, c.Usage.Completion
		}
		for _, ch := range c.Choices[:min(1, len(c.Choices))] {
			a.cut = a.cut || ch.FinishReason == "length"
			piece := firstNonEmpty(contentText(ch.Delta.Content), contentText(ch.Message.Content), ch.Text)
			raw.WriteString(piece)
			if raw.Len() > maxAnswer {
				return a, errBadAnswer("The answer was far longer than expected.")
			}
			if out := think.write(piece); out != "" && onText != nil {
				onText(out)
			}
		}
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return a, errBadAnswer("The answer was far longer than expected.")
		}
		return a, err
	}
	if events == 0 {
		return a, errBadAnswer("The AI service answered in a form NewsDesk does not know.")
	}
	a.text = stripThinking(raw.String())
	return a, nil
}

func streamError(raw json.RawMessage) error {
	msg := strings.ToLower(errorMessage([]byte(`{"error":` + string(raw) + `}`)))
	switch {
	case strings.Contains(msg, "rate") || strings.Contains(msg, "quota"):
		return errRateLimited()
	case strings.Contains(msg, "context") || strings.Contains(msg, "too long"):
		return errTooLong("The text is more than this model takes at once.")
	}
	return errBadAnswer("The AI service stopped with an error while answering.")
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// models lists the endpoint's models. Services that do not offer the list
// answer nil without error.
func (s *Service) models(ctx context.Context, ep endpoint) ([]string, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, 30*time.Second, errAnswerTimeout)
	defer cancel()
	res, err := s.call(ctx, ep, http.MethodGet, "/models", nil)
	if err != nil {
		var ie *core.IssueError
		if errors.As(err, &ie) && (ie.Issue.Code == core.IssueAIBadKey || ie.Issue.Code == core.IssueAIUnreachable && ie.Err != nil) {
			return nil, err // a wrong key or no connection: the chat would fail the same way
		}
		if ctx.Err() != nil && !errors.Is(context.Cause(ctx), errAnswerTimeout) {
			return nil, ctx.Err()
		}
		return nil, nil
	}
	defer res.Body.Close()
	var v struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
		Models []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, maxAnswer)).Decode(&v) != nil {
		return nil, nil
	}
	var out []string
	for _, m := range append(v.Data, v.Models...) {
		if id := strings.TrimSpace(firstNonEmpty(m.ID, m.Name)); id != "" && len(id) <= 200 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out, nil
}

// cleanBase trims a base address for use.
func cleanBase(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	u, err := url.Parse(raw)
	if raw == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errOff
	}
	return raw, nil
}
