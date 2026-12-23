package wp

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"newsdesk/internal/core"
)

const (
	apiRel       = "https://api.w.org/"
	companionNS  = "newsdesk/v1"
	checkTimeout = 90 * time.Second
	probeTimeout = 20 * time.Second
)

var (
	schemeRE    = regexp.MustCompile(`^(?i)([a-z][a-z0-9+.-]*):/*`)
	webSchemeRE = regexp.MustCompile(`^(?i)(https?)(:/*|//+)`)
	hostPortRE  = regexp.MustCompile(`^[^/:]+:\d+(/|$)`)
	wpPathRE    = regexp.MustCompile(`(?i)/(wp-admin|wp-login\.php|wp-json|wp-content|wp-includes|index\.php|xmlrpc\.php)(/|$)`)
	linkHeadRE  = regexp.MustCompile(`<([^>]*)>\s*;[^,]*rel="?` + regexp.QuoteMeta(apiRel) + `"?`)
	linkTagRE   = regexp.MustCompile(`(?i)<link\s[^>]*>`)
	relRE       = regexp.MustCompile(`(?i)\srel\s*=\s*["']?` + regexp.QuoteMeta(apiRel) + `["'\s>]`)
	hrefRE      = regexp.MustCompile(`(?i)\shref\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	generatorRE = regexp.MustCompile(`(?i)<meta\s[^>]*generator[^>]*WordPress (\d+\.\d+[0-9A-Za-z.-]*)`)
	loginVerRE  = regexp.MustCompile(`/wp-admin/[^"'\s]*[?&;]ver=(\d+\.\d+[0-9A-Za-z.-]*)["']`)
)

// index is the part of the REST index that the client uses.
type index struct {
	Name           string          `json:"name"`
	Home           string          `json:"home"`
	URL            string          `json:"url"`
	GMTOffset      any             `json:"gmt_offset"` // number, or string on older versions
	Timezone       string          `json:"timezone_string"`
	Namespaces     []string        `json:"namespaces"`
	Authentication json.RawMessage `json:"authentication"` // [] when empty
	Routes         json.RawMessage `json:"routes"`
}

func (i *index) authorizeURL() string {
	var a struct {
		AP struct {
			Endpoints struct {
				Authorization string `json:"authorization"`
			} `json:"endpoints"`
		} `json:"application-passwords"`
	}
	_ = json.Unmarshal(i.Authentication, &a)
	return a.AP.Endpoints.Authorization
}

// parseSite reads what people type. scheme is "" when they left it out.
func parseSite(raw string) (u *url.URL, scheme string, ok bool) {
	s := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, raw)
	s = strings.ReplaceAll(strings.Trim(s, `<>"'`), `\`, "/")
	s = strings.TrimRight(s, ".,;")
	if m := webSchemeRE.FindString(s); m != "" {
		scheme, s = "http", s[len(m):]
		if strings.HasPrefix(strings.ToLower(m), "https") {
			scheme = "https"
		}
	} else if schemeRE.MatchString(s) && !hostPortRE.MatchString(s) {
		return nil, "", false
	}
	u, err := url.Parse("https://" + strings.TrimLeft(s, "/"))
	if err != nil || strings.Trim(u.Hostname(), ".") == "" {
		return nil, "", false
	}
	path := u.Path
	if m := wpPathRE.FindStringIndex(path); m != nil {
		path = path[:m[0]]
	}
	return &url.URL{Scheme: "https", Host: strings.ToLower(u.Host), Path: strings.TrimRight(path, "/")}, scheme, true
}

// site is a REST root that answered.
type site struct {
	idx     index
	restURL string
	base    string // fallback for a missing home address
	version string
}

// Check implements core.WordPress.
func (c *Client) Check(parent context.Context, rawURL string) (core.SiteCheck, error) {
	out := core.SiteCheck{Issues: []core.Issue{}}
	u, scheme, ok := parseSite(rawURL)
	if !ok {
		out.Issues = append(out.Issues, issueNotAnAddress())
		return out, nil
	}
	ctx, cancel := context.WithTimeout(parent, checkTimeout)
	defer cancel()

	local := isLocalHost(u.Hostname())
	plainURL := *u
	plainURL.Scheme = "http"
	if local && scheme == "http" {
		u = &plainURL
	} else if scheme == "http" && u.Port() == "80" {
		u.Host = strings.TrimSuffix(u.Host, ":80")
	}
	out.SiteURL = u.String()
	s, issue, err := c.discover(ctx, u)
	badCert := err != nil && issueOf(err).Code == core.IssueTLS && !errors.Is(err, http.ErrSchemeMismatch)
	if s == nil && local && scheme == "" && parent.Err() == nil {
		s2, i2, err2 := c.discover(ctx, &plainURL)
		if s2 != nil || (err != nil && err2 == nil && !badCert) {
			s, issue, err = s2, i2, nil
			out.SiteURL = plainURL.String()
		}
	} else if err != nil && !local && !badCert && parent.Err() == nil {
		// Nothing secret is sent; this only tells "no https" from "no site".
		_, perr := c.once(ctx, request{method: http.MethodGet, url: plainURL.String(), page: true, timeout: probeTimeout})
		if perr == nil || errors.Is(perr, errDowngrade) {
			i := issueInsecure(u.Hostname())
			issue, err = &i, nil
		}
	}
	if parent.Err() != nil {
		return out, parent.Err()
	}
	if err != nil {
		i := issueOf(err)
		issue = &i
	}
	hasError := func(i core.Issue) bool { return i.Severity == "error" }
	if issue != nil {
		out.Issues = append(out.Issues, *issue)
		if reached := issue.Code != core.IssueUnreachable && issue.Code != core.IssueInsecure && issue.Code != core.IssueTLS; reached {
			site, _ := url.Parse(out.SiteURL)
			var bases []string
			for _, p := range sitePaths(site.Path) {
				base := *site
				base.Path = p
				bases = append(bases, base.String())
			}
			c.addGateway(ctx, &out, bases)
		}
	} else {
		c.fill(ctx, &out, s)
		if out.HasCompanion || slices.ContainsFunc(out.Issues, hasError) {
			c.addGateway(ctx, &out, []string{out.SiteURL})
		}
	}
	if parent.Err() != nil {
		return out, parent.Err()
	}
	out.OK = !slices.ContainsFunc(out.Issues, hasError)
	return out, nil
}

func issueOf(err error) core.Issue {
	if e, ok := errors.AsType[*core.IssueError](err); ok {
		return e.Issue
	}
	return issueUnreachable(err)
}

// evidence collects what failed probes say about an address.
type evidence struct {
	wordpress bool
	version   string
	worst     *core.Issue // a specific explanation, the first one wins
	down      *core.Issue
	refused   bool // an ordinary page was forbidden
	answered  bool // something other than a gateway error
}

func (ev *evidence) note(resp *response) {
	e := parseAPIError(resp)
	product := firewall(resp)
	set := func(i core.Issue) {
		if ev.worst == nil {
			ev.worst = &i
		}
	}
	switch {
	case errors.Is(e, core.ErrOffline):
		i := issueBusy(resp.status)
		ev.down = &i
		return
	case product != "":
		set(issueRESTBlocked(product, nil))
	case resp.status == 401 && resp.header.Get("Www-Authenticate") != "":
		set(issueServerPassword())
	case strings.HasPrefix(e.Code, "rest_") || (e.Code != "" && (resp.status == 401 || resp.status == 403)):
		ev.wordpress = true
		set(issueRESTBlocked("", e))
	}
	ev.answered = true
}

// sitePaths are the places to look for WordPress: the typed page, its first folder
// and the root. That is enough for story links and for WordPress in a folder.
func sitePaths(typed string) []string {
	paths := []string{typed}
	if seg := strings.Split(typed, "/"); len(seg) > 2 {
		paths = append(paths, "/"+seg[1])
	}
	if typed != "" {
		paths = append(paths, "")
	}
	return paths
}

// discover finds the REST root for an address. A nil site comes with an issue, or
// with an error when the host could not be reached at all.
func (c *Client) discover(ctx context.Context, u *url.URL) (*site, *core.Issue, error) {
	paths := sitePaths(u.Path)
	var ev evidence
	tried := map[string]bool{}
	try := func(root, base string) *site {
		if tried[root] || ctx.Err() != nil {
			return nil
		}
		tried[root] = true
		idx, resp, err := c.index(ctx, root)
		if err == nil {
			return &site{idx: *idx, restURL: restRoot(resp.url), base: base, version: ev.version}
		}
		if resp != nil {
			ev.note(resp)
		} else if ev.worst == nil {
			i := issueOf(err)
			ev.worst = &i
		}
		return nil
	}
	for _, p := range paths {
		page := *u
		page.Path = p + "/"
		resp, err := c.send(ctx, request{method: http.MethodGet, url: page.String(), page: true, timeout: probeTimeout, header: http.Header{"Accept": {"text/html,*/*;q=0.8"}}})
		if err != nil {
			return nil, nil, err
		}
		if resp.status >= 400 && resp.status != 404 {
			ev.note(resp)
			ev.refused = ev.refused || resp.status == 401 || resp.status == 403
		} else {
			ev.answered = true
		}
		body := string(resp.body)
		if m := generatorRE.FindStringSubmatch(body); m != nil {
			ev.version = m[1]
		}
		if ev.version != "" || strings.Contains(body, "/wp-content/") || strings.Contains(body, "/wp-includes/") {
			ev.wordpress = true
		}
		if root := restLink(resp); root != nil {
			ev.wordpress = true
			if root.Scheme != "https" && !isLocalHost(root.Hostname()) {
				root.Scheme = "https" // many sites moved to https without changing their settings
			}
			if s := try(restRoot(root), u.Scheme+"://"+u.Host+p); s != nil {
				return s, nil, nil
			}
		}
	}
	for _, p := range paths {
		base := u.Scheme + "://" + u.Host + (&url.URL{Path: p}).EscapedPath()
		for _, root := range []string{base + "/wp-json/", base + "/?rest_route=/"} {
			if s := try(root, base); s != nil {
				return s, nil, nil
			}
		}
	}
	var i core.Issue
	switch {
	case ctx.Err() != nil:
		return nil, nil, transportError(ctx, ctx.Err())
	case ev.version != "" && olderThan(ev.version, 4, 7): // no wp/v2 before 4.7
		i = issueOldWordPress(ev.version)
	case ev.worst != nil:
		i = *ev.worst
	case ev.down != nil && (!ev.answered || ev.wordpress):
		i = *ev.down
	case ev.wordpress:
		i = issueRESTBlocked("", nil)
	case ev.refused:
		i = issueRefused()
	default:
		i = issueNotWordPress()
	}
	return nil, &i, nil
}

// index fetches a REST index without credentials. resp is nil when nothing answered.
func (c *Client) index(ctx context.Context, root string) (*index, *response, error) {
	u, err := endpoint(root, "", nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := c.send(ctx, request{method: http.MethodGet, url: u, timeout: probeTimeout, header: http.Header{"Accept": {"application/json"}}})
	if err != nil {
		return nil, nil, err
	}
	body, ok := jsonPart(resp.body)
	var idx index
	if resp.status != http.StatusOK || !ok || json.Unmarshal(body, &idx) != nil || !slices.Contains(idx.Namespaces, "wp/v2") {
		return nil, resp, parseAPIError(resp)
	}
	return &idx, resp, nil
}

// restLink finds the REST root a page announces, in its headers or its HTML.
func restLink(resp *response) *url.URL {
	href := ""
	if m := linkHeadRE.FindStringSubmatch(strings.Join(resp.header.Values("Link"), ", ")); m != nil {
		href = m[1]
	} else {
		for _, tag := range linkTagRE.FindAllString(string(resp.body), -1) {
			if h := hrefRE.FindStringSubmatch(tag); h != nil && relRE.MatchString(tag) {
				href = html.UnescapeString(h[1] + h[2] + h[3])
				break
			}
		}
	}
	u, err := url.Parse(href)
	if href == "" || err != nil {
		return nil
	}
	u = resp.url.ResolveReference(u)
	if u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	return u
}

func (c *Client) fill(ctx context.Context, out *core.SiteCheck, s *site) {
	idx := s.idx
	out.RestURL = s.restURL
	out.SiteURL = secureURL(idx.Home)
	if out.SiteURL == "" {
		out.SiteURL = s.base
	}
	out.SiteURL = strings.TrimRight(out.SiteURL, "/")
	out.SiteName = plain(idx.Name)
	out.Timezone = idx.Timezone
	switch v := idx.GMTOffset.(type) {
	case float64:
		out.GMTOffset = v
	case string:
		out.GMTOffset, _ = strconv.ParseFloat(v, 64)
	}
	out.HasCompanion = slices.Contains(idx.Namespaces, companionNS)
	out.AuthorizeURL = secureURL(idx.authorizeURL())
	out.WPVersion = s.version

	routes := looseMap(idx.Routes)
	_, icons := routes["/wp/v2/icons"]
	if out.WPVersion == "" && icons {
		out.WPVersion = c.loginVersion(ctx, idx.URL, s.restURL)
	}
	if out.AuthorizeURL == "" {
		hasRoute := false
		for r := range routes {
			hasRoute = hasRoute || strings.HasSuffix(r, "/application-passwords")
		}
		if (out.WPVersion != "" && olderThan(out.WPVersion, 5, 6)) || (out.WPVersion == "" && !hasRoute) {
			out.Issues = append(out.Issues, issueOldWordPress(out.WPVersion))
		} else {
			out.Issues = append(out.Issues, issueAppPasswordsOff(strings.HasPrefix(s.restURL, "http:")))
		}
		return
	}
	// Core accepts a callback to http://127.0.0.1 from 7.0. The icons route also
	// appeared in 7.0, but the Gutenberg plugin adds it to 6.8 and 6.9, so the
	// version must agree. Older "local" sites accept it too, but that setting
	// cannot be seen without signing in.
	out.AutoReturn = icons && out.WPVersion != "" && !olderThan(out.WPVersion, 7, 0)
}

// loginVersion reads the version from the style sheets of the login page, for
// sites that hide the generator tag.
func (c *Client) loginVersion(ctx context.Context, siteURL, restURL string) string {
	u, err := url.Parse(secureURL(siteURL))
	rest, err2 := url.Parse(restURL)
	if err != nil || err2 != nil || !sameOrigin(u, rest) {
		return ""
	}
	resp, err := c.once(ctx, request{method: http.MethodGet, url: u.JoinPath("wp-login.php").String(), page: true, timeout: probeTimeout})
	if err != nil || resp.status != http.StatusOK {
		return ""
	}
	if m := loginVerRE.FindStringSubmatch(html.UnescapeString(string(resp.body))); m != nil {
		return m[1]
	}
	return ""
}

// secureURL upgrades http to https except on local hosts, and drops anything
// that is not a web address.
func secureURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	if u.Scheme == "http" && !isLocalHost(u.Hostname()) {
		u.Scheme = "https"
	}
	u.User = nil
	return u.String()
}

// olderThan compares "7.0.1" or "7.0-beta2" with major.minor. A pre-release
// counts as older than its release.
func olderThan(version string, major, minor int) bool {
	num, pre, _ := strings.Cut(version, "-")
	p := strings.SplitN(num, ".", 3)
	maj, err := strconv.Atoi(p[0])
	if err != nil || len(p) < 2 {
		return true
	}
	mnr, err := strconv.Atoi(p[1])
	if err != nil {
		return true
	}
	if maj != major {
		return maj < major
	}
	return mnr < minor || (mnr == minor && pre != "" && len(p) < 3)
}
