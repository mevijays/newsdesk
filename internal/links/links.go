// Package links checks the links of a story from this computer, before it is
// published. It implements core.Links.
package links

import (
	"context"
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
	"sync/atomic"
	"syscall"
	"time"

	"newsdesk/internal/core"
)

var _ core.Links = (*Checker)(nil)

const (
	perLink      = 8 * time.Second
	total        = 30 * time.Second
	parallel     = 6
	maxRedirects = 5
	maxBody      = 64 << 10
	maxURL       = 8 << 10
)

// Options configure a Checker. All fields are optional.
type Options struct {
	UserAgent string
	// Proxy picks the proxy for a request; http.ProxyFromEnvironment by default,
	// as for the WordPress client.
	Proxy func(*http.Request) (*url.URL, error)
	// HasNetwork reports whether this computer has a network connection at all.
	// By default: an interface that is up, not loopback, with a routable address.
	HasNetwork func() bool
	// For tests: shorter limits.
	PerLink, Total time.Duration
}

// Checker checks links. It is safe for concurrent use.
type Checker struct {
	client     *http.Client
	userAgent  string
	hasNetwork func() bool
	perLink    time.Duration
	total      time.Duration
	ownPort    atomic.Int32 // NewsDesk's own port on 127.0.0.1, never requested
}

var (
	errSelf         = errors.New("NewsDesk's own address")
	errTooMany      = errors.New("too many redirects")
	errCredentials  = errors.New("a redirect asks to sign in")
	errNotWebScheme = errors.New("a redirect leaves the web")
)

// New returns a checker.
func New(o Options) *Checker {
	c := &Checker{userAgent: o.UserAgent, hasNetwork: o.HasNetwork, perLink: o.PerLink, total: o.Total}
	if c.userAgent == "" {
		c.userAgent = "NewsDesk/" + core.Version + " (link check)"
	}
	if c.hasNetwork == nil {
		c.hasNetwork = hasNetwork
	}
	if c.perLink <= 0 {
		c.perLink = perLink
	}
	if c.total <= 0 {
		c.total = total
	}
	proxy := o.Proxy
	if proxy == nil {
		proxy = http.ProxyFromEnvironment
	}
	dialer := &net.Dialer{Timeout: c.perLink, KeepAlive: 30 * time.Second, Control: c.refuseSelf}
	c.client = &http.Client{
		Transport: &http.Transport{
			Proxy:                 proxy,
			DialContext:           dialer.DialContext,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   c.perLink,
			MaxIdleConnsPerHost:   2,
			IdleConnTimeout:       30 * time.Second,
			ExpectContinueTimeout: time.Second,
		},
		CheckRedirect: c.followRedirect,
		// No Jar: no cookies are kept or sent.
	}
	return c
}

// ExcludePort sets the port NewsDesk listens on, so that a story's link to
// NewsDesk itself is never requested. The API calls it before each check.
func (c *Checker) ExcludePort(port int) { c.ownPort.Store(int32(port)) }

// result is a check with what it says about the network.
type result struct {
	core.LinkCheck
	tried   bool // a request was attempted
	contact bool // an HTTP answer came
	netDown bool // the failure says this computer has no route to anywhere
}

// Check implements core.Links.
func (c *Checker) Check(ctx context.Context, urls []string) ([]core.LinkCheck, error) {
	if len(urls) > core.MaxLinkCheck {
		return nil, fmt.Errorf("links: %d links, at most %d", len(urls), core.MaxLinkCheck)
	}
	all, cancel := context.WithTimeout(ctx, c.total)
	defer cancel()

	first := map[string]int{} // URL -> index in unique
	var unique []string
	for _, u := range urls {
		if _, ok := first[u]; !ok {
			first[u] = len(unique)
			unique = append(unique, u)
		}
	}
	results := make([]result, len(unique))
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, u := range unique {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				results[i] = c.one(all, u)
			case <-all.Done():
				results[i] = unchecked(u)
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.offline(results) {
		return nil, fmt.Errorf("links: no connection: %w", core.ErrOffline)
	}
	out := make([]core.LinkCheck, len(urls))
	for i, u := range urls {
		out[i] = results[first[u]].LinkCheck
	}
	return out, nil
}

// offline is true when no request got an HTTP answer, and either every failure
// or the computer's interfaces say it has no connection. A dead site on a
// working connection must not look like a lost connection.
func (c *Checker) offline(results []result) bool {
	tried, down := 0, 0
	for _, r := range results {
		if !r.tried {
			continue
		}
		if r.contact {
			return false
		}
		tried++
		if r.netDown {
			down++
		}
	}
	return tried > 0 && (down == tried || !c.hasNetwork())
}

func unchecked(raw string) result {
	return result{LinkCheck: core.LinkCheck{URL: raw, Problem: core.LinkUnchecked}}
}

// one checks one link: HEAD first, GET when the site does not take HEAD.
func (c *Checker) one(all context.Context, raw string) result {
	r := result{LinkCheck: core.LinkCheck{URL: raw}}
	u, ok := parse(raw)
	if !ok {
		r.Problem = core.LinkBadURL
		return r
	}
	if c.isSelf(u) {
		return unchecked(raw)
	}
	if all.Err() != nil {
		return unchecked(raw)
	}
	ctx, cancel := context.WithTimeout(all, c.perLink)
	defer cancel()
	r.tried = true
	resp, err := c.request(ctx, http.MethodHead, u)
	if err == nil && (resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented) {
		resp, err = c.request(ctx, http.MethodGet, u)
	}
	if resp != nil {
		r.Status = resp.StatusCode
		r.contact = true
		if final := resp.Request.URL.String(); final != u.String() {
			r.FinalURL = final
		}
	}
	switch {
	case err == nil:
		r.Problem = problemOf(resp.StatusCode)
	case errors.Is(err, errSelf):
		r.Problem = core.LinkUnchecked
	case all.Err() != nil:
		// The whole check ran out of time while this link was still going: not its fault.
		r.Problem = core.LinkUnchecked
	default:
		r.Problem = core.LinkNoAnswer
		r.netDown = resp == nil && networkDown(err)
	}
	r.OK = r.Problem == ""
	return r
}

// request sends one request and reads at most maxBody of the answer.
func (c *Checker) request(ctx context.Context, method string, u *url.URL) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	resp, err := c.client.Do(req)
	if resp != nil {
		if method == http.MethodGet && err == nil {
			io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		}
		resp.Body.Close()
	}
	return resp, err
}

func problemOf(status int) string {
	switch {
	case status >= 200 && status < 300:
		return ""
	case status == http.StatusNotFound || status == http.StatusGone:
		return core.LinkNotFound
	case status >= 500 && status < 600:
		return core.LinkBroken
	case status >= 400 && status < 500, status == 999:
		// 401, 403 and 429 are sites refusing checks; other 4xx answers to a
		// checker say little about what a reader gets. Not shown as broken.
		return core.LinkUnchecked
	}
	return core.LinkNoAnswer // a redirect that went nowhere, or a status that is not HTTP
}

// parse accepts absolute http and https URLs with a host and no user name or password.
func parse(raw string) (*url.URL, bool) {
	if len(raw) > maxURL || strings.TrimSpace(raw) != raw {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return nil, false
	}
	return u, true
}

func (c *Checker) followRedirect(req *http.Request, via []*http.Request) error {
	switch {
	case len(via) > maxRedirects:
		return errTooMany
	case req.URL.User != nil:
		return errCredentials
	case req.URL.Scheme != "http" && req.URL.Scheme != "https":
		return errNotWebScheme
	case c.isSelf(req.URL):
		return errSelf
	}
	return nil
}

// isSelf is true for loopback addresses on NewsDesk's own port, as written in the URL.
func (c *Checker) isSelf(u *url.URL) bool {
	own := int(c.ownPort.Load())
	if own == 0 || portOf(u) != own {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && local(ip)
}

// refuseSelf stops a connection to NewsDesk's own port, wherever the name
// resolved to. It runs for every connection the transport makes.
func (c *Checker) refuseSelf(_, address string, _ syscall.RawConn) error {
	own := int(c.ownPort.Load())
	ap, err := netip.ParseAddrPort(address)
	if own != 0 && err == nil && int(ap.Port()) == own && local(ap.Addr()) {
		return errSelf
	}
	return nil
}

func local(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsUnspecified()
}

func portOf(u *url.URL) int {
	if p := u.Port(); p != "" {
		n, _ := strconv.Atoi(p)
		return n
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

// networkDown is true for failures that mean no route to anywhere, or no name
// server answering.
func networkDown(err error) bool {
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.ENETDOWN) {
		return true
	}
	dns, ok := errors.AsType[*net.DNSError](err)
	return ok && !dns.IsNotFound && (dns.IsTimeout || dns.IsTemporary)
}

// hasNetwork is true when an interface is up with an address beyond this computer.
func hasNetwork() bool {
	ifs, err := net.Interfaces()
	if err != nil {
		return true // unknown: let the link results speak
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsGlobalUnicast() {
				return true
			}
		}
	}
	return false
}
