// Package wp talks to WordPress sites through the core REST API.
package wp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"newsdesk/internal/core"
)

var _ core.WordPress = (*Client)(nil)

const (
	maxJSON       = 32 << 20
	maxPage       = 1 << 20
	readTimeout   = 45 * time.Second
	writeTimeout  = 90 * time.Second // WordPress plugins do slow work while saving
	maxRetryAfter = 10 * time.Second
)

// Options configure a Client. Both fields are optional.
type Options struct {
	HTTPClient *http.Client // its Transport and Timeout are used; redirects and cookies are handled here
	UserAgent  string
}

// Client implements core.WordPress. It is safe for concurrent use.
type Client struct {
	anon      *http.Client // follows redirects, never carries credentials
	first     *http.Client // like anon, but returns the first answer
	signed    *http.Client // carries credentials, stays on one origin
	userAgent string
	retryWait time.Duration
	clocks    sync.Map // origin -> time.Duration, see clock.go

	gatewayClocks sync.Map // origin -> time.Duration, learned when the plugin refuses the time
}

// New returns a client.
func New(o Options) *Client {
	base := http.Client{}
	if o.HTTPClient != nil {
		base = *o.HTTPClient
	}
	if base.Transport == nil {
		base.Transport = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			MaxIdleConnsPerHost:   4,
			IdleConnTimeout:       60 * time.Second,
			ExpectContinueTimeout: time.Second,
		}
	}
	base.Jar = nil // a WordPress login cookie would switch REST to cookie authentication
	anon, signed, first := base, base, base
	anon.CheckRedirect = followAnonymous
	signed.CheckRedirect = followSigned
	first.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ua := o.UserAgent
	if ua == "" {
		ua = "NewsDesk/" + core.Version
	}
	return &Client{anon: &anon, signed: &signed, first: &first, userAgent: ua, retryWait: time.Second}
}

var errDowngrade = errors.New("the site redirects from https to http")

func followAnonymous(req *http.Request, via []*http.Request) error {
	if len(via) > 5 {
		return errors.New("too many redirects")
	}
	if req.URL.Scheme != "https" && !isLocalHost(req.URL.Hostname()) {
		return errDowngrade
	}
	return nil
}

// followSigned only follows reads on the same origin. net/http would keep the
// Authorization header for sub-domains, other ports and https to http, and would
// turn a redirected POST into a GET that looks like a success.
func followSigned(req *http.Request, via []*http.Request) error {
	first := via[0]
	if len(via) > 3 || first.Method != http.MethodGet || !sameOrigin(first.URL, req.URL) {
		return http.ErrUseLastResponse
	}
	return nil
}

// sameOrigin also accepts an upgrade from http to https on the default ports.
func sameOrigin(from, to *url.URL) bool {
	if !strings.EqualFold(from.Hostname(), to.Hostname()) {
		return false
	}
	if from.Scheme == to.Scheme {
		return port(from) == port(to)
	}
	return from.Scheme == "http" && to.Scheme == "https" && port(from) == "80" && port(to) == "443"
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

// isLocalHost reports hosts where plain http is acceptable.
func isLocalHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" {
		return true
	}
	for _, s := range []string{".localhost", ".local", ".test"} {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// endpoint joins a REST root, a path such as "wp/v2/posts" and a query, for both
// ".../wp-json/", "...?rest_route=/" and "...?newsdesk-gateway=/" roots.
func endpoint(root, path string, q url.Values) (string, error) {
	u, err := url.Parse(root)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("invalid REST address")
	}
	s := restRoot(u) + path
	if len(q) == 0 {
		return s, nil
	}
	sep := "?"
	if strings.Contains(s, "?") {
		sep = "&"
	}
	return s + sep + q.Encode(), nil
}

// restRoot normalises a REST root so that it ends in "/", "rest_route=/" or "newsdesk-gateway=/".
// Extra parameters, such as a language added by a translation plugin, are dropped.
func restRoot(u *url.URL) string {
	r := url.URL{Scheme: strings.ToLower(u.Scheme), Host: strings.ToLower(u.Host), Path: u.Path, RawPath: u.RawPath}
	for _, param := range []string{gatewayParam, "rest_route"} {
		if u.Query().Has(param) {
			if r.Path == "" {
				r.Path = "/"
			}
			return r.String() + "?" + param + "=/"
		}
	}
	return strings.TrimRight(r.String(), "/") + "/"
}

type response struct {
	status int
	header http.Header
	body   []byte
	url    *url.URL // after redirects
}

// request is one HTTP exchange. Bodies that can only be read once use stream.
type request struct {
	method  string
	url     string
	cred    *core.Credentials
	header  http.Header
	body    []byte
	stream  io.Reader
	size    int64 // of stream; -1 when unknown
	timeout time.Duration
	page    bool // only the first maxPage bytes matter
	first   bool // answer with the first response, without following a redirect

	// Only for the plugin's gateway.
	op   string // an operation of the plugin, instead of the REST request in url
	file *gatewayFile
}

// send performs the request. The error covers transport problems only.
func (c *Client) send(ctx context.Context, r request) (*response, error) {
	if r.timeout == 0 {
		r.timeout = readTimeout
		if r.method != http.MethodGet {
			r.timeout = writeTimeout
		}
	}
	for attempt := 0; ; attempt++ {
		resp, err := c.once(ctx, r)
		if err != nil || r.method != http.MethodGet || attempt > 0 || !retryStatus(resp.status) {
			return resp, err
		}
		wait := retryAfter(resp.header)
		if wait > maxRetryAfter {
			return resp, nil
		}
		select {
		case <-time.After(max(wait, c.retryWait)):
		case <-ctx.Done():
			return nil, transportError(ctx, ctx.Err())
		}
	}
}

func (c *Client) once(parent context.Context, r request) (*response, error) {
	if r.cred != nil && r.cred.Plugin() {
		return c.viaGateway(parent, r)
	}
	ctx, cancel := context.WithTimeout(parent, r.timeout)
	defer cancel()
	var body io.Reader
	switch {
	case r.stream != nil:
		body = r.stream
	case r.body != nil:
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return nil, errors.New("invalid address")
	}
	if r.stream != nil {
		req.ContentLength = r.size
	}
	for k, v := range r.header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", c.userAgent)
	client := c.anon
	if r.first {
		client = c.first
	}
	if r.cred != nil {
		if req.URL.Scheme != "https" && !isLocalHost(req.URL.Hostname()) {
			return nil, &core.IssueError{Issue: issueInsecure(req.URL.Hostname())}
		}
		if isGateway(req.URL) {
			return nil, errors.New("the plugin does not take application passwords")
		}
		client = c.signed
		req.Header.Set("Authorization", "Basic "+basicToken(*r.cred))
	}
	sent := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, transportError(parent, err)
	}
	defer resp.Body.Close()
	c.noteClock(req.URL, resp.Header, sent, time.Now())
	limit := int64(maxJSON)
	if r.page {
		limit = maxPage
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		if !r.page {
			return nil, fmt.Errorf("the site sent more than %d MB in one answer", limit>>20)
		}
		data, err = data[:limit], nil
	}
	if err != nil {
		return nil, transportError(parent, err)
	}
	return &response{status: resp.StatusCode, header: resp.Header, body: data, url: resp.Request.URL}, nil
}

func retryStatus(s int) bool { return s == 429 || s == 502 || s == 503 || s == 504 }

func retryAfter(h http.Header) time.Duration {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(min(n, 7*24*3600)) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

// call sends JSON with credentials and decodes the JSON answer into out.
func (c *Client) call(ctx context.Context, cred core.Credentials, method, path string, q url.Values, in, out any) (http.Header, error) {
	u, err := endpoint(cred.RestURL, path, q)
	if err != nil {
		return nil, err
	}
	r := request{method: method, url: u, cred: &cred, header: http.Header{"Accept": {"application/json"}}}
	if method == http.MethodDelete {
		// Many hosts block DELETE, so WordPress's own editor sends it this way too.
		r.method = http.MethodPost
		r.header.Set("X-HTTP-Method-Override", http.MethodDelete)
	}
	if in != nil {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(in); err != nil {
			return nil, err
		}
		r.body = b.Bytes()
		r.header.Set("Content-Type", "application/json")
	}
	resp, err := c.send(ctx, r)
	if err != nil {
		return nil, err
	}
	return resp.header, c.decode(ctx, cred, path, resp, out)
}

func (c *Client) decode(ctx context.Context, cred core.Credentials, path string, resp *response, out any) error {
	if resp.status < 200 || resp.status > 299 {
		return c.httpError(ctx, cred, path, resp)
	}
	body, ok := jsonPart(resp.body)
	if !ok {
		return c.httpError(ctx, cred, path, resp)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("the site sent an answer this app does not understand: %w", err)
	}
	return nil
}

// jsonPart returns the JSON in a body, skipping a byte order mark or the PHP
// notices that badly configured sites print before it.
func jsonPart(b []byte) ([]byte, bool) {
	b = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(b), []byte("\xef\xbb\xbf")))
	if json.Valid(b) {
		return b, len(b) > 0
	}
	for _, start := range []string{`{"`, `[{"`} {
		if i := bytes.Index(b, []byte(start)); i > 0 && json.Valid(b[i:]) {
			return b[i:], true
		}
	}
	return nil, false
}

// appPassword drops the spaces WordPress shows between groups, including the
// non-breaking ones that come along with copy and paste.
func appPassword(c core.Credentials) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, c.AppPassword)
}

func basicToken(c core.Credentials) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(c.Username) + ":" + appPassword(c)))
}

// redact removes credentials that a server echoed back.
func redact(c core.Credentials, s string) string {
	for _, secret := range []string{basicToken(c), strings.TrimSpace(c.AppPassword), appPassword(c)} {
		if len(secret) > 3 {
			s = strings.ReplaceAll(s, secret, "[hidden]")
		}
	}
	return s
}
