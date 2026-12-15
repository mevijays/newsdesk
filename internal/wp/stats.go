package wp

import (
	"bytes"
	"context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// Statistics and site software through core REST (package K).

const factFields = "id,date_gmt,author,categories,status"

type wireFact struct {
	ID         int64   `json:"id"`
	DateGMT    *string `json:"date_gmt"`
	Author     int64   `json:"author"`
	Categories []int64 `json:"categories"`
	Status     string  `json:"status"`
}

// PostFacts implements core.WordPress. Posts come newest first by date. Without
// Statuses it lists published posts. Like ListPosts, a page past the end is empty.
func (c *Client) PostFacts(ctx context.Context, cred core.Credentials, q core.FactsQuery) ([]core.PostFact, int, error) {
	page, per := max(q.Page, 1), q.PerPage
	if per < 1 || per > 100 {
		per = 100
	}
	v := url.Values{
		"status": {core.StatusPublish}, "orderby": {"date"}, "order": {"desc"},
		"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(per)}, "_fields": {factFields},
	}
	if len(q.Statuses) > 0 {
		v.Set("status", strings.Join(q.Statuses, ","))
	}
	if !q.After.IsZero() {
		v.Set("after", q.After.UTC().Format(time.RFC3339))
	}
	if !q.Before.IsZero() {
		v.Set("before", q.Before.UTC().Format(time.RFC3339))
	}
	var wire []wireFact
	h, err := c.call(ctx, cred, http.MethodGet, postsPath, v, nil, &wire)
	if page > 1 && apiCode(err) == "rest_post_invalid_page_number" {
		v.Set("page", "1")
		v.Set("per_page", "1")
		wire = nil
		h, err = c.call(ctx, cred, http.MethodGet, postsPath, v, nil, nil)
	}
	if err != nil {
		return nil, 0, adminOnly(err)
	}
	facts := make([]core.PostFact, 0, len(wire))
	for _, w := range wire {
		if w.ID == 0 {
			continue
		}
		facts = append(facts, core.PostFact{ID: w.ID, Status: w.Status, Date: parseGMT(w.DateGMT), AuthorID: w.Author, Categories: w.Categories})
	}
	total, err := strconv.Atoi(h.Get("X-WP-Total"))
	if err != nil { // removed by some proxies
		total = (page-1)*per + len(facts)
		if len(facts) == per {
			total++
		}
	}
	return facts, total, nil
}

// ListPlugins implements core.WordPress. WordPress shows the list to administrators only.
func (c *Client) ListPlugins(ctx context.Context, cred core.Credentials) ([]core.SiteComponent, error) {
	var wire []struct {
		Plugin  string `json:"plugin"` // "akismet/akismet", or "hello" for hello.php
		Name    string `json:"name"`
		Version string `json:"version"`
		Status  string `json:"status"` // active | inactive | network-active
	}
	if _, err := c.call(ctx, cred, http.MethodGet, "wp/v2/plugins", url.Values{"_fields": {"plugin,name,version,status"}}, nil, &wire); err != nil {
		return nil, adminOnly(err)
	}
	out := make([]core.SiteComponent, 0, len(wire))
	for _, w := range wire {
		if w.Plugin == "" {
			continue
		}
		out = append(out, core.SiteComponent{
			Slug: w.Plugin, Name: componentName(w.Name, w.Plugin), Version: w.Version,
			Active: w.Status == "active" || w.Status == "network-active",
		})
	}
	return out, nil
}

// ListThemes implements core.WordPress. Accounts that may not see every theme,
// which is everyone but administrators, get only the active one.
func (c *Client) ListThemes(ctx context.Context, cred core.Credentials) ([]core.SiteComponent, error) {
	out, err := c.themes(ctx, cred, "")
	if e, ok := errors.AsType[*core.IssueError](err); ok && e.Issue.Code == core.IssueNotPermitted {
		if active, aerr := c.themes(ctx, cred, "active"); aerr == nil {
			return active, nil
		}
	}
	return out, err
}

func (c *Client) themes(ctx context.Context, cred core.Credentials, status string) ([]core.SiteComponent, error) {
	v := url.Values{"_fields": {"stylesheet,name,version,status,author"}, "per_page": {"100"}}
	if status != "" {
		v.Set("status", status)
	}
	var wire []struct {
		Stylesheet string `json:"stylesheet"`
		Name       struct {
			Raw      string `json:"raw"`
			Rendered string `json:"rendered"`
		} `json:"name"`
		Version string `json:"version"`
		Status  string `json:"status"`
		Author  struct {
			Raw      string `json:"raw"`
			Rendered string `json:"rendered"`
		} `json:"author"`
	}
	if _, err := c.call(ctx, cred, http.MethodGet, "wp/v2/themes", v, nil, &wire); err != nil {
		return nil, adminOnly(err)
	}
	out := make([]core.SiteComponent, 0, len(wire))
	for _, w := range wire {
		if w.Stylesheet == "" {
			continue
		}
		name := w.Name.Raw
		if name == "" {
			name = w.Name.Rendered
		}
		author := w.Author.Raw
		if author == "" {
			author = w.Author.Rendered
		}
		out = append(out, core.SiteComponent{Slug: w.Stylesheet, Name: componentName(name, w.Stylesheet), Version: w.Version,
			Active: w.Status == "active", Author: plain(html.UnescapeString(author))})
	}
	return out, nil
}

func componentName(name, slug string) string {
	if n := plain(html.UnescapeString(name)); n != "" {
		return n
	}
	return slug
}

// adminOnly turns WordPress's refusals into the code the contract promises.
// Network failures and other problems pass through unchanged.
func adminOnly(err error) error {
	e, ok := errors.AsType[*APIError](err)
	if !ok || errors.Is(err, core.ErrOffline) || e.Code == "" {
		return err
	}
	refused := e.Status == http.StatusForbidden && (strings.HasPrefix(e.Code, "rest_cannot_") || strings.HasPrefix(e.Code, "rest_forbidden"))
	// A status the account may not list ("Status is forbidden") comes as an invalid parameter.
	refused = refused || e.Code == "rest_invalid_param" && bytes.Contains(e.data, []byte("rest_forbidden_status"))
	if !refused {
		return err
	}
	return &core.IssueError{Issue: issueAdminOnly(e.Message), Err: err}
}

func issueAdminOnly(said string) core.Issue {
	i := core.Issue{Code: core.IssueNotPermitted, Severity: "warning", Title: "Your account may not see this",
		Detail: "WordPress shows this only to administrators.",
		Fix:    "Connect a profile with an administrator account to see it."}
	if said != "" {
		i.Detail += " The site said: \"" + said + "\""
	}
	return i
}
