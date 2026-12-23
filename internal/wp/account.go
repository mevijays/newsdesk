package wp

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"newsdesk/internal/core"
)

var (
	uuidRE        = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	appPasswordRE = regexp.MustCompile(`^[A-Za-z0-9]{24}$`)
)

// AuthorizeURL builds the approval link. After approval WordPress adds site_url,
// user_login and password to the callback; after a refusal it adds success=false.
func (c *Client) AuthorizeURL(check core.SiteCheck, appName, appID, callback string) (string, error) {
	if check.AuthorizeURL == "" {
		return "", &core.IssueError{Issue: issueAppPasswordsOff(false)}
	}
	u, err := url.Parse(check.AuthorizeURL)
	if err != nil || u.Host == "" {
		return "", errors.New("invalid authorize address")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLocalHost(u.Hostname())) {
		return "", &core.IssueError{Issue: issueInsecure(u.Hostname())}
	}
	appID = strings.ToLower(appID) // WordPress accepts lower case only
	if !uuidRE.MatchString(appID) {
		return "", errors.New("the app ID must be a UUID")
	}
	if strings.TrimSpace(appName) == "" {
		return "", errors.New("the app name is missing")
	}
	q := u.Query()
	q.Set("app_name", appName)
	q.Set("app_id", appID)
	if callback != "" {
		cb, err := url.Parse(callback)
		if err != nil || cb.Scheme == "" || cb.Host == "" {
			return "", errors.New("invalid callback address")
		}
		q.Set("success_url", callback)
		cq := cb.Query()
		cq.Set("success", "false")
		cb.RawQuery = cq.Encode()
		q.Set("reject_url", cb.String())
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// ApprovalBlocked reports whether the site refuses the approval link with a
// callback while it accepts the same link without one. Firewall rules against
// server-side request forgery refuse links that contain a local address, and
// 127.0.0.1 is the only callback WordPress accepts over http. Only the first
// answer counts: without a sign-in WordPress redirects to the login page, which
// some sites move or hide. A network failure gives false.
func (c *Client) ApprovalBlocked(ctx context.Context, link, plain string) bool {
	refused := func(u string) (refused, answered bool) {
		resp, err := c.once(ctx, request{method: http.MethodGet, url: u, page: true, first: true, timeout: probeTimeout})
		if err != nil {
			return false, false
		}
		return resp.status >= 400, true
	}
	if r, ok := refused(link); !ok || !r {
		return false
	}
	r, ok := refused(plain)
	return ok && !r
}

// Me returns the signed-in account.
func (c *Client) Me(ctx context.Context, cred core.Credentials) (core.RemoteUser, error) {
	var w struct {
		ID           int64           `json:"id"`
		Username     string          `json:"username"`
		Name         string          `json:"name"`
		Avatars      json.RawMessage `json:"avatar_urls"`
		Roles        json.RawMessage `json:"roles"`
		Capabilities json.RawMessage `json:"capabilities"`
	}
	var err error
	if cred.Plugin() {
		err = c.op(ctx, cred, "me", &w)
	} else {
		_, err = c.call(ctx, cred, http.MethodGet, mePath, url.Values{"context": {"edit"}}, nil, &w)
	}
	if err != nil {
		return core.RemoteUser{}, err
	}
	if w.ID == 0 {
		return core.RemoteUser{}, errors.New("the site did not say who is signed in")
	}
	u := core.RemoteUser{ID: w.ID, Username: w.Username, DisplayName: plain(w.Name), Roles: []string{}, Capabilities: map[string]bool{}}
	if u.Username == "" {
		u.Username = strings.TrimSpace(cred.Username)
	}
	// PHP sends [] for an empty map, and a map for a list with gaps.
	for _, v := range looseMap(w.Roles) {
		if s, ok := v.(string); ok {
			u.Roles = append(u.Roles, s)
		}
	}
	for k, v := range looseMap(w.Capabilities) {
		u.Capabilities[k] = truthy(v)
	}
	best := -1
	for k, v := range looseMap(w.Avatars) {
		size, _ := strconv.Atoi(k)
		if s, ok := v.(string); ok && size > best {
			best, u.AvatarURL = size, s
		}
	}
	return u, nil
}

const mePath = "wp/v2/users/me"

func looseMap(raw json.RawMessage) map[string]any {
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		return m
	}
	var l []any
	_ = json.Unmarshal(raw, &l) // anything else counts as empty
	m = map[string]any{}
	for i, v := range l {
		m[strconv.Itoa(i)] = v
	}
	return m
}

func truthy(v any) bool {
	switch v := v.(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != "" && v != "0" && !strings.EqualFold(v, "false")
	}
	return false
}

// signInError explains a 401 from WordPress. Current WordPress (seen on 6.8 and
// 7.2) answers a wrong password exactly like a missing Authorization header, so
// the code alone does not tell them apart.
func (c *Client) signInError(ctx context.Context, cred core.Credentials, path string, e *APIError) error {
	explain := func(i core.Issue) error { return &core.IssueError{Issue: i, Err: e} }
	if !strings.HasPrefix(e.Code, "rest_") {
		return explain(issueBadCredentials(false)) // incorrect_password, invalid_username, ...
	}
	idx, _, err := c.index(ctx, cred.RestURL)
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}
	if err == nil && idx.authorizeURL() == "" {
		u, _ := url.Parse(cred.RestURL)
		return explain(issueAppPasswordsOff(u != nil && u.Scheme == "http"))
	}
	if !appPasswordRE.MatchString(appPassword(cred)) {
		return explain(issueBadCredentials(true))
	}
	if path != mePath {
		// The profile worked before, so a revoked password is the likely cause.
		return explain(issueBadCredentials(false))
	}
	if err == nil {
		if valid, known := c.passwordValid(ctx, cred, idx.URL); known && valid {
			return explain(issueAuthHeaderStripped(true))
		} else if known {
			return explain(issueBadCredentials(false))
		}
	}
	return explain(issueAuthHeaderStripped(false))
}

// passwordValid asks XML-RPC, which takes the same application password in the
// request body, where no server strips it. known is false when XML-RPC is blocked.
// Never call it with anything but an application password: XML-RPC also accepts
// the account password.
func (c *Client) passwordValid(ctx context.Context, cred core.Credentials, siteURL string) (valid, known bool) {
	rest, err1 := url.Parse(cred.RestURL)
	site, err2 := url.Parse(siteURL)
	if err1 != nil || err2 != nil || !sameOrigin(site, rest) {
		return false, false
	}
	site.Scheme, site.Host = rest.Scheme, rest.Host
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0"?><methodCall><methodName>wp.getUsersBlogs</methodName><params>`)
	for _, s := range []string{strings.TrimSpace(cred.Username), appPassword(cred)} {
		b.WriteString("<param><value><string>")
		_ = xml.EscapeText(&b, []byte(s))
		b.WriteString("</string></value></param>")
	}
	b.WriteString("</params></methodCall>")
	resp, err := c.send(ctx, request{
		method: http.MethodPost, url: site.JoinPath("xmlrpc.php").String(), cred: &cred, body: b.Bytes(),
		header: http.Header{"Content-Type": {"text/xml"}}, timeout: readTimeout,
	})
	if err != nil || resp.status != http.StatusOK || !bytes.Contains(resp.body, []byte("<methodResponse>")) {
		return false, false
	}
	if bytes.Contains(resp.body, []byte("<fault>")) {
		return false, bytes.Contains(resp.body, []byte("<int>403</int>"))
	}
	return true, bytes.Contains(resp.body, []byte("blogid"))
}

// SiteVersion asks the abilities API, which exists from WordPress 6.9.
func (c *Client) SiteVersion(ctx context.Context, cred core.Credentials) (string, error) {
	for _, a := range [][2]string{{"core/get-site-info", "version"}, {"core/get-environment-info", "wp_version"}} {
		var out map[string]any
		_, err := c.call(ctx, cred, http.MethodGet, "wp-abilities/v1/abilities/"+a[0]+"/run", nil, nil, &out)
		if v, ok := out[a[1]].(string); ok && err == nil {
			return v, nil
		}
		if e, ok := errors.AsType[*APIError](err); ok && e.Code != "" && e.Status != 401 && !errors.Is(err, core.ErrOffline) {
			continue // not permitted or absent
		}
		if err != nil {
			return "", err
		}
	}
	return "", nil
}

// RevokeSelf deletes the application password it signs in with, or disconnects
// this computer from the plugin.
func (c *Client) RevokeSelf(ctx context.Context, cred core.Credentials) error {
	if cred.Plugin() {
		var out struct {
			Disconnected bool `json:"disconnected"`
		}
		if err := c.op(ctx, cred, "disconnect", &out); err != nil {
			return err
		}
		if !out.Disconnected {
			return errors.New("the site did not disconnect this computer")
		}
		return nil
	}
	const path = mePath + "/application-passwords/"
	var self struct {
		UUID string `json:"uuid"`
	}
	if _, err := c.call(ctx, cred, http.MethodGet, path+"introspect", nil, nil, &self); err != nil {
		return err
	}
	if !uuidRE.MatchString(self.UUID) {
		return errors.New("the site did not identify the application password")
	}
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if _, err := c.call(ctx, cred, http.MethodDelete, path+self.UUID, nil, nil, &out); err != nil {
		return err
	}
	if !out.Deleted {
		return errors.New("the site did not delete the application password")
	}
	return nil
}
