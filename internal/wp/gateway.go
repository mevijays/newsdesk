package wp

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// The gateway is the address of the NewsDesk plugin, used instead of the REST
// API when a site has the plugin. docs/PLUGIN_CONNECTION.md describes the protocol.
//
// A profile connected this way has a RestURL like "https://site/?newsdesk-gateway=/"
// and a signing key in place of the application password. The rest of the client
// builds its requests as for the REST API; once sends them through here.

const (
	gatewayParam   = "newsdesk-gateway"
	gatewayContext = "newsdesk-gateway-1\n"
	codePrefix     = "newsdesk1"
)

type envelope struct {
	Op     string        `json:"op"`
	Device string        `json:"device,omitempty"`
	Time   int64         `json:"time"`
	Nonce  string        `json:"nonce"`
	Method string        `json:"method,omitempty"`
	Route  string        `json:"route,omitempty"`
	Query  string        `json:"query,omitempty"`
	Body   string        `json:"body,omitempty"`
	File   *envelopeFile `json:"file,omitempty"`
	Code   string        `json:"code,omitempty"`
	Key    string        `json:"key,omitempty"`
	Name   string        `json:"name,omitempty"`
}

type envelopeFile struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	SHA256 string `json:"sha256"`
}

type gatewayReply struct {
	Newsdesk int               `json:"newsdesk"`
	Error    string            `json:"error"`
	Message  string            `json:"message"`
	Time     int64             `json:"time"`
	Status   int               `json:"status"`
	Headers  map[string]string `json:"headers"`
	Body     json.RawMessage   `json:"body"`

	Hello   bool   `json:"hello"`
	Site    string `json:"site"`
	Name    string `json:"name"`
	PairURL string `json:"pairUrl"`
}

func parseReply(resp *response) (gatewayReply, bool) {
	var r gatewayReply
	body, ok := jsonPart(resp.body)
	return r, ok && resp.status == http.StatusOK && json.Unmarshal(body, &r) == nil && r.Newsdesk == 1
}

func isGateway(u *url.URL) bool { return u.Query().Has(gatewayParam) }

// IsPluginRoot reports whether a RestURL is the plugin's address.
func IsPluginRoot(restURL string) bool {
	u, err := url.Parse(restURL)
	return err == nil && isGateway(u)
}

// pluginKey reads the device ID and the private key from the stored secret.
func pluginKey(secret string) (device string, key ed25519.PrivateKey, err error) {
	device, seed64, ok := strings.Cut(strings.TrimPrefix(secret, core.PluginSecretPrefix), ".")
	seed, derr := base64.RawURLEncoding.DecodeString(seed64)
	if !ok || derr != nil || len(seed) != ed25519.SeedSize || device == "" {
		return "", nil, errors.New("the saved key of this connection is damaged")
	}
	return device, ed25519.NewKeyFromSeed(seed), nil
}

func pluginSecret(device string, key ed25519.PrivateKey) string {
	return core.PluginSecretPrefix + device + "." + base64.RawURLEncoding.EncodeToString(key.Seed())
}

// seal turns the envelope into its text and signature.
func seal(e envelope, key ed25519.PrivateKey) (text, signature string, err error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		return "", "", err
	}
	text = strings.TrimSuffix(b.String(), "\n")
	return text, base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(gatewayContext+text))), nil
}

// gatewayFile is a file to send with an envelope.
type gatewayFile struct {
	name, mime string
	body       io.Reader
	size       int64 // -1 when unknown
}

// viaGateway sends a signed-in request through the plugin. The response is the
// one WordPress gave inside, so callers need not know the difference.
func (c *Client) viaGateway(parent context.Context, r request) (*response, error) {
	device, key, err := pluginKey(r.cred.AppPassword)
	if err != nil {
		return nil, &core.IssueError{Issue: issueDisconnected(), Err: err}
	}
	u, err := url.Parse(r.url)
	if err != nil || !isGateway(u) {
		return nil, errors.New("a plugin key belongs to the plugin's address only")
	}
	e := envelope{Op: r.op, Device: device, Body: string(r.body)}
	if e.Op == "" {
		q := u.Query()
		e.Op, e.Route = "request", q.Get(gatewayParam)
		q.Del(gatewayParam)
		e.Query, e.Method = q.Encode(), r.method
		if m := r.header.Get("X-HTTP-Method-Override"); m != "" {
			e.Method = m
		}
	}
	return c.toGateway(parent, u, key, e, r.file, r.timeout)
}

// toGateway signs and sends one envelope to the gateway at u.
func (c *Client) toGateway(parent context.Context, u *url.URL, key ed25519.PrivateKey, e envelope, file *gatewayFile, timeout time.Duration) (*response, error) {
	if u.Scheme != "https" && !isLocalHost(u.Hostname()) {
		return nil, &core.IssueError{Issue: issueInsecure(u.Hostname())}
	}
	address := gatewayAddress(u)
	origin := u.Scheme + "://" + u.Host
	for attempt := 0; ; attempt++ {
		sign := func(e envelope) (string, string, error) {
			offset, _ := c.gatewayClocks.Load(origin)
			d, _ := offset.(time.Duration)
			e.Time, e.Nonce = time.Now().Add(d).Unix(), rand.Text()
			return seal(e, key)
		}
		req := request{method: http.MethodPost, url: address, first: true, timeout: timeout, header: http.Header{"Accept": {"application/json"}}}
		if file == nil {
			text, signature, err := sign(e)
			if err != nil {
				return nil, err
			}
			var b bytes.Buffer
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(map[string]string{"envelope": text, "signature": signature}); err != nil {
				return nil, err
			}
			req.body = b.Bytes()
			req.header.Set("Content-Type", "application/json")
		} else {
			contentType, stream, size, err := gatewayForm(e, *file, sign)
			if err != nil {
				return nil, err
			}
			req.stream, req.size = stream, size
			req.header.Set("Content-Type", contentType)
		}
		resp, err := c.once(parent, req)
		if err != nil {
			return nil, err
		}
		reply, ok := parseReply(resp)
		if !ok {
			return notGateway(resp, address)
		}
		if reply.Error == "clock" && reply.Time > 0 {
			c.gatewayClocks.Store(origin, time.Until(time.Unix(reply.Time, 0)))
			if attempt == 0 && file == nil { // a file can only be read once
				continue
			}
		}
		if reply.Error != "" {
			return nil, gatewayError(reply)
		}
		h := http.Header{}
		for _, name := range []string{"Date", "X-Wp-Upload-Attachment-Id"} {
			if v := resp.header.Get(name); v != "" {
				h.Set(name, v)
			}
		}
		for k, v := range reply.Headers {
			h.Set(k, v)
		}
		return &response{status: reply.Status, header: h, body: reply.Body, url: resp.url}, nil
	}
}

// gatewayForm is the body of an upload. The signed envelope comes after the file,
// because it holds the file's hash and the time the upload ended.
func gatewayForm(e envelope, file gatewayFile, sign func(envelope) (string, string, error)) (contentType string, body io.Reader, size int64, err error) {
	var head bytes.Buffer
	form := multipart.NewWriter(&head)
	_, _ = form.CreatePart(textproto.MIMEHeader{ // a bytes.Buffer does not fail
		"Content-Disposition": {`form-data; name="file"; filename="` + strings.ReplaceAll(file.name, `"`, "") + `"`},
		"Content-Type":        {file.mime},
	})
	tail := func(sum string) (string, error) {
		e.File = &envelopeFile{Name: file.name, Type: file.mime, SHA256: sum}
		text, signature, err := sign(e)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, f := range [][2]string{{"envelope", text}, {"signature", signature}} {
			b.WriteString("\r\n--" + form.Boundary() + "\r\nContent-Disposition: form-data; name=\"" + f[0] + "\"\r\n\r\n" + f[1])
		}
		b.WriteString("\r\n--" + form.Boundary() + "--\r\n")
		return b.String(), nil
	}
	size = -1
	if file.size >= 0 {
		// Hash, time, nonce and signature always have the same length.
		sample, err := tail(strings.Repeat("0", 2*sha256.Size))
		if err != nil {
			return "", nil, 0, err
		}
		size = int64(head.Len()) + file.size + int64(len(sample))
	}
	sum := sha256.New()
	return form.FormDataContentType(), io.MultiReader(&head, io.TeeReader(file.body, sum), &lazyReader{make: func() (string, error) { return tail(hexSum(sum)) }}), size, nil
}

func hexSum(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }

// lazyReader makes its content when it is first read.
type lazyReader struct {
	make func() (string, error)
	r    *strings.Reader
}

func (l *lazyReader) Read(p []byte) (int, error) {
	if l.r == nil {
		s, err := l.make()
		if err != nil {
			return 0, err
		}
		l.r = strings.NewReader(s)
	}
	return l.r.Read(p)
}

// gatewayAddress is the one address the plugin answers at.
func gatewayAddress(u *url.URL) string {
	a := url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimRight(u.Path, "/") + "/", RawQuery: gatewayParam + "=1"}
	return a.String()
}

// notGateway handles an answer that is not from the plugin. Problems of the
// server itself are returned as they are and explained like those of the REST API.
func notGateway(resp *response, address string) (*response, error) {
	explain := func(i core.Issue) (*response, error) {
		return nil, &core.IssueError{Issue: i, Err: parseAPIError(resp)}
	}
	switch {
	case resp.status >= 300 && resp.status < 400:
		return explain(issueMoved(resp))
	case firewall(resp) != "":
		return explain(issueGatewayBlocked(firewall(resp), address))
	case isTemporary(resp.status) || resp.status >= 500 || resp.status == http.StatusRequestEntityTooLarge:
		return resp, nil
	case resp.status == 401 && resp.header.Get("Www-Authenticate") != "":
		return explain(issueServerPassword())
	case resp.status >= 400:
		return explain(issueGatewayBlocked("", address))
	}
	return explain(issueGatewaySilent())
}

func gatewayError(r gatewayReply) error {
	e := &APIError{Status: http.StatusForbidden, Code: "newsdesk_" + r.Error, Message: plain(r.Message)}
	explain := func(i core.Issue) error { return &core.IssueError{Issue: i, Err: e} }
	switch r.Error {
	case "unknown_device":
		return explain(issueDisconnected())
	case "not_allowed":
		return explain(issueAccountNotAllowed())
	case "bad_code":
		return explain(issueBadCode())
	case "bad_signature":
		return explain(issueAltered())
	case "clock":
		// The offset is known now, so the next attempt works, unless something in between answers from a cache.
		e.kind = core.ErrOffline
		return explain(issueClock())
	case "replayed":
		// Something repeated the request. The first one may have worked, as after a lost answer.
		e.kind = core.ErrOffline
		return explain(issueBusy(http.StatusServiceUnavailable))
	case "route":
		return explain(issueOldPlugin())
	case "too_many":
		return explain(issueTooManyComputers())
	}
	return explain(issueGatewayFailed(e.Message))
}

// op runs one of the plugin's own operations.
func (c *Client) op(ctx context.Context, cred core.Credentials, op string, out any) error {
	resp, err := c.send(ctx, request{method: http.MethodGet, url: cred.RestURL, cred: &cred, op: op})
	if err != nil {
		return err
	}
	return c.decode(ctx, cred, op, resp, out)
}

// hello asks whether the plugin answers at a site address. The answer's URL is
// where it was found, after redirects.
func (c *Client) hello(ctx context.Context, base string) (gatewayReply, *url.URL, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return gatewayReply{}, nil, errors.New("invalid address")
	}
	address := gatewayAddress(u) + "&t=" + rand.Text() // past any cache
	resp, err := c.once(ctx, request{method: http.MethodGet, url: address, page: true, timeout: probeTimeout, header: http.Header{"Accept": {"application/json"}}})
	if err != nil {
		return gatewayReply{}, nil, err
	}
	r, ok := parseReply(resp)
	if !ok || !r.Hello {
		if _, err := notGateway(resp, gatewayAddress(u)); err != nil {
			return gatewayReply{}, nil, err
		}
		return gatewayReply{}, nil, &core.IssueError{Issue: issueBusy(resp.status), Err: parseAPIError(resp)}
	}
	return r, resp.url, nil
}

// addGateway looks for the plugin and, when it answers, makes it the way to
// connect: what is wrong with the REST API then no longer matters.
func (c *Client) addGateway(ctx context.Context, out *core.SiteCheck, bases []string) {
	for _, base := range bases {
		r, at, err := c.hello(ctx, base)
		pair := secureURL(r.PairURL)
		if err != nil || pair == "" {
			continue
		}
		out.PairURL, out.HasCompanion = pair, true
		out.SiteURL = ownHome(r.Site, at)
		if out.SiteName == "" {
			out.SiteName = plain(r.Name)
		}
		isError := func(i core.Issue) bool { return i.Severity == "error" }
		if slices.ContainsFunc(out.Issues, isError) {
			out.Issues, out.AuthorizeURL, out.AutoReturn = slices.DeleteFunc(out.Issues, isError), "", false // only the plugin works
		}
		return
	}
}

// parseCode splits a connection code from the plugin's page into the site's
// address and the secret.
func parseCode(code string) (site *url.URL, secret string, ok bool) {
	parts := strings.Split(strings.Join(strings.Fields(code), ""), ".")
	if len(parts) != 3 || parts[0] != codePrefix || parts[2] == "" {
		return nil, "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, "", false
	}
	u, err := url.Parse(secureURL(string(raw)))
	if err != nil || u.Host == "" {
		return nil, "", false
	}
	return u, parts[2], true
}

// CodeSite implements core.WordPress.
func (c *Client) CodeSite(code string) (string, bool) {
	u, _, ok := parseCode(code)
	if !ok {
		return "", false
	}
	return strings.TrimRight(u.String(), "/"), true
}

type gatewayInfo struct {
	Device    string  `json:"device"`
	Home      string  `json:"home"`
	Name      string  `json:"name"`
	Timezone  string  `json:"timezone"`
	GMTOffset float64 `json:"gmtOffset"`
}

func (i gatewayInfo) check(restURL string) core.SiteCheck {
	out := core.SiteCheck{OK: true, RestURL: restURL, SiteName: plain(i.Name), Timezone: i.Timezone, GMTOffset: i.GMTOffset, HasCompanion: true, Issues: []core.Issue{}}
	u, _ := url.Parse(restURL)
	out.SiteURL = ownHome(i.Home, u)
	return out
}

// ownHome is the home address a site reports, if it is on the host that
// answered, with or without www. Otherwise it is the address that answered: a
// site must not pass for another one, whose profile it could take over.
func ownHome(home string, at *url.URL) string {
	h, err := url.Parse(secureURL(home))
	bare := func(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Host), "www.") }
	if err != nil || h.Host == "" || bare(h) != bare(at) {
		h = &url.URL{Scheme: at.Scheme, Host: at.Host, Path: at.Path}
	}
	return strings.TrimRight(h.Scheme+"://"+h.Host+h.Path, "/")
}

// Pair implements core.WordPress.
func (c *Client) Pair(ctx context.Context, code, computer string) (core.SiteCheck, core.Credentials, error) {
	fail := func(err error) (core.SiteCheck, core.Credentials, error) {
		return core.SiteCheck{}, core.Credentials{}, err
	}
	site, secret, ok := parseCode(code)
	if !ok {
		return fail(&core.IssueError{Issue: issueBadCode()})
	}
	_, at, err := c.hello(ctx, site.String()) // finds the address behind redirects before the code is sent
	if err != nil {
		return fail(err)
	}
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fail(err)
	}
	resp, err := c.toGateway(ctx, at, key, envelope{Op: "pair", Code: secret, Key: base64.StdEncoding.EncodeToString(public), Name: computer}, nil, writeTimeout)
	if err != nil {
		return fail(err)
	}
	var info gatewayInfo
	if err := c.decode(ctx, core.Credentials{}, "pair", resp, &info); err != nil {
		return fail(err)
	}
	if info.Device == "" {
		return fail(errors.New("the site did not confirm the connection"))
	}
	root := restRoot(at)
	return info.check(root), core.Credentials{RestURL: root, AppPassword: pluginSecret(info.Device, key)}, nil
}

// SiteInfo implements core.WordPress.
func (c *Client) SiteInfo(ctx context.Context, cred core.Credentials) (core.SiteCheck, error) {
	var info gatewayInfo
	if err := c.op(ctx, cred, "info", &info); err != nil {
		return core.SiteCheck{}, err
	}
	return info.check(cred.RestURL), nil
}

// sampleStory has what firewalls look for in a story: markup, links, an embed and Hindi.
const sampleStory = `{"title":"NewsDesk connection test","content":"<!-- wp:paragraph --><p>A test with a <a href=\"https://example.com/?a=1&b=2\">link</a>, “quotes” and हिन्दी.</p><!-- /wp:paragraph -->` +
	`<!-- wp:embed {\"url\":\"https://www.youtube.com/watch?v=test\"} --><figure class=\"wp-block-embed\"><iframe src=\"https://www.youtube.com/embed/test\"></iframe></figure><!-- /wp:embed -->"}`

// TestConnection implements core.WordPress.
func (c *Client) TestConnection(ctx context.Context, cred core.Credentials) ([]core.ConnectionCheck, error) {
	if !cred.Plugin() {
		return nil, errors.New("only connections through the plugin can be tested")
	}
	picture, err := samplePicture()
	if err != nil {
		return nil, err
	}
	echo := func(body []byte, file *gatewayFile, want string) error {
		resp, err := c.once(ctx, request{method: http.MethodPost, url: cred.RestURL, cred: &cred, op: "echo", body: body, file: file, timeout: probeTimeout})
		if err != nil {
			return err
		}
		var got struct {
			SHA256 string `json:"sha256"`
		}
		if err := c.decode(ctx, cred, "echo", resp, &got); err != nil {
			return err
		}
		if got.SHA256 != want {
			return &core.IssueError{Issue: issueAltered()}
		}
		return nil
	}
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	out := []core.ConnectionCheck{}
	for _, t := range []struct {
		id  string
		run func() error
	}{
		{"read", func() error { _, err := c.Me(ctx, cred); return err }},
		{"story", func() error { return echo([]byte(sampleStory), nil, sum([]byte(sampleStory))) }},
		{"image", func() error {
			return echo(nil, &gatewayFile{name: "newsdesk-test.png", mime: "image/png", body: bytes.NewReader(picture), size: int64(len(picture))}, sum(picture))
		}},
	} {
		err := t.run()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		check := core.ConnectionCheck{ID: t.id, OK: err == nil}
		if err != nil {
			i := testIssue(err)
			check.Issue = &i
		}
		out = append(out, check)
		if err != nil && (issueOf(err).Code == core.IssueUnreachable || issueOf(err).Code == core.IssueBadCredentials) {
			break // the others would fail the same way
		}
	}
	return out, nil
}

func testIssue(err error) core.Issue {
	if e, ok := errors.AsType[*core.IssueError](err); ok {
		return e.Issue
	}
	return errorIssue(core.IssueRejected, "The site answered with an error", fmt.Sprint(err)+".", "Ask your site admin to look for this error on the site.")
}

// samplePicture is a small picture with some detail.
func samplePicture() ([]byte, error) {
	img := image.NewGray(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = byte(i * i >> 3)
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}
