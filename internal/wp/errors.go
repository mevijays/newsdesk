package wp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"newsdesk/internal/core"
)

// APIError is an error answer from the site. It matches core.ErrOffline when the
// request can be repeated later and core.ErrNotFound when the item does not exist.
type APIError struct {
	Status     int
	Code       string // WordPress error code, "" when the answer was not from WordPress
	Message    string // plain text
	RetryAfter time.Duration

	kind      error
	anonymous bool // WordPress did not see a signed-in user
	data      json.RawMessage
}

func (e *APIError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("HTTP %d %s: %s", e.Status, e.Code, e.Message)
}

func (e *APIError) Unwrap() error { return e.kind }

// apiCode returns the WordPress error code inside err, or "".
func apiCode(err error) string {
	if e, ok := errors.AsType[*APIError](err); ok {
		return e.Code
	}
	return ""
}

// transportError explains a request that got no complete answer. parent is the
// caller's context, so its cancellation is not mistaken for a network problem.
func transportError(parent context.Context, err error) error {
	if errors.Is(parent.Err(), context.Canceled) {
		return parent.Err()
	}
	if errors.Is(err, errDowngrade) {
		return &core.IssueError{Issue: issueInsecure(""), Err: err}
	}
	if isTLSError(err) {
		return &core.IssueError{Issue: issueTLS(err), Err: err}
	}
	return &core.IssueError{Issue: issueUnreachable(err), Err: fmt.Errorf("%w: %w", core.ErrOffline, err)}
}

func isTLSError(err error) bool {
	if errors.Is(err, http.ErrSchemeMismatch) {
		return true
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return true
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return true
	}
	if _, ok := errors.AsType[tls.AlertError](err); ok {
		return true
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return true
	}
	if _, ok := errors.AsType[x509.HostnameError](err); ok {
		return true
	}
	if _, ok := errors.AsType[x509.CertificateInvalidError](err); ok {
		return true
	}
	return strings.Contains(err.Error(), "remote error: tls:")
}

var (
	tagRE   = regexp.MustCompile(`<[^>]*>`)
	spaceRE = regexp.MustCompile(`\s+`)
)

func plain(s string) string {
	s = strings.TrimSpace(spaceRE.ReplaceAllString(html.UnescapeString(tagRE.ReplaceAllString(s, " ")), " "))
	if len(s) > 400 {
		s = s[:400]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
		s += "..."
	}
	return s
}

// parseAPIError reads the status and, when the body is a WordPress error, its details.
func parseAPIError(resp *response) *APIError {
	e := &APIError{Status: resp.status, RetryAfter: retryAfter(resp.header)}
	body, isJSON := jsonPart(resp.body)
	var w struct {
		Code    any             `json:"code"` // some plugins send numbers
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if isJSON && json.Unmarshal(body, &w) == nil && w.Code != nil {
		e.anonymous = resp.status == http.StatusUnauthorized
		e.Code, e.Message, e.data = fmt.Sprint(w.Code), plain(w.Message), w.Data
		var d struct {
			Params  map[string]any `json:"params"`
			Details map[string]struct {
				Data struct {
					Status int `json:"status"`
				} `json:"data"`
			} `json:"details"`
		}
		if json.Unmarshal(w.Data, &d) == nil {
			for _, x := range d.Details {
				// A list of drafts without sign-in gives "400 invalid status", with the 401 inside.
				e.anonymous = e.anonymous || x.Data.Status == http.StatusUnauthorized
			}
			var parts []string
			for k, v := range d.Params {
				parts = append(parts, plain(fmt.Sprintf("%s: %v", k, v)))
			}
			slices.Sort(parts)
			if len(parts) > 0 {
				e.Message += " (" + strings.Join(parts, "; ") + ")"
			}
		}
	}
	if e.Message == "" {
		e.Message = http.StatusText(resp.status)
		if resp.status < 400 {
			e.Message = "the answer was not from the WordPress REST API"
		}
	}
	switch {
	case isTemporary(resp.status) && firewall(resp) == "":
		e.kind = core.ErrOffline
	case slices.Contains([]string{"rest_post_invalid_id", "rest_term_invalid", "rest_application_password_not_found"}, e.Code):
		// Only these mean "gone": a 404 from a firewall or a missing route must not
		// look like a deleted story.
		e.kind = core.ErrNotFound
	}
	return e
}

func isTemporary(status int) bool {
	return retryStatus(status) || status == 408 || (status >= 520 && status <= 530) // 52x: Cloudflare cannot reach the site
}

// firewall names the product behind a block page, or returns "".
func firewall(resp *response) string {
	if resp.header.Get("Cf-Mitigated") != "" {
		return "Cloudflare"
	}
	if _, isJSON := jsonPart(resp.body); isJSON || resp.status < 400 {
		return ""
	}
	body := bytes.ToLower(resp.body[:min(len(resp.body), 64<<10)])
	for _, p := range [][2]string{
		{"wordfence", "Wordfence"}, {"sucuri", "Sucuri"}, {"cf-error-details", "Cloudflare"},
		{"attention required! | cloudflare", "Cloudflare"}, {"imunify360", "Imunify360"},
		{"mod_security", "ModSecurity"}, {"incapsula", "Imperva"},
	} {
		// Cloudflare uses the same error page for 52x, when the site itself is down.
		if bytes.Contains(body, []byte(p[0])) && (p[1] != "Cloudflare" || resp.status == 403 || resp.status == 429) {
			return p[1]
		}
	}
	return ""
}

// httpError turns an error answer to a signed-in request into the best explanation.
func (c *Client) httpError(ctx context.Context, cred core.Credentials, path string, resp *response) error {
	e := parseAPIError(resp)
	e.Message = redact(cred, e.Message)
	explain := func(i core.Issue) error { return &core.IssueError{Issue: i, Err: e} }
	switch {
	case resp.status >= 300 && resp.status < 400:
		e.Message = "the site redirected the request"
		return explain(issueMoved(resp))
	case errors.Is(e, core.ErrOffline):
		return explain(issueBusy(resp.status))
	case e.Code == "application_passwords_disabled" || e.Code == "application_passwords_disabled_for_user":
		return explain(issueAppPasswordsOff(false))
	case e.Code == "rest_no_route":
		return explain(issueRESTBlocked("", e))
	case e.anonymous && cred.Plugin():
		return explain(issueDisconnected())
	case e.anonymous:
		return c.signInError(ctx, cred, path, e)
	case e.Code != "" && resp.status == 403:
		if i, ok := issuePermission(path, e); ok {
			return explain(i)
		}
		return explain(issueRESTBlocked("", e))
	case e.Code != "":
		return e
	case resp.status == 401 && resp.header.Get("Www-Authenticate") != "":
		return explain(issueServerPassword())
	case resp.status == 413:
		e.Message = "the file or story is larger than the web server accepts; ask the site admin to raise the upload limit"
		return e
	case resp.status >= 500 && firewall(resp) == "":
		e.Message = "the site had an internal error; its admin can find the cause in the PHP error log"
		return e
	}
	return explain(issueRESTBlocked(firewall(resp), nil))
}
