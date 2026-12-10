package wp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"newsdesk/internal/core"
)

const tagsPath = "wp/v2/tags"

type wireTerm struct {
	ID     int64  `json:"id"`
	Count  int    `json:"count"`
	Name   string `json:"name"` // WordPress stores "R&D" as "R&amp;D"
	Slug   string `json:"slug"`
	Parent int64  `json:"parent"`
}

// ListTerms returns every category or post_tag. ProfileID is left empty.
func (c *Client) ListTerms(ctx context.Context, cred core.Credentials, taxonomy string) ([]core.Term, error) {
	path := tagsPath
	switch taxonomy {
	case "category":
		path = "wp/v2/categories"
	case "post_tag":
	default:
		return nil, fmt.Errorf("unknown taxonomy %q", taxonomy)
	}
	terms, seen := []core.Term{}, map[int64]bool{}
	for page := 1; ; page++ {
		var wire []wireTerm
		h, err := c.call(ctx, cred, http.MethodGet, path, url.Values{
			"per_page": {"100"}, "page": {strconv.Itoa(page)}, "orderby": {"id"}, "order": {"asc"}, "_fields": {"id,count,name,slug,parent"},
		}, nil, &wire)
		if err != nil {
			return nil, err
		}
		added := false
		for _, w := range wire {
			if seen[w.ID] {
				continue
			}
			seen[w.ID], added = true, true
			terms = append(terms, core.Term{WPID: w.ID, Taxonomy: taxonomy, Name: html.UnescapeString(w.Name), Slug: decodeSlug(w.Slug), ParentID: w.Parent, Count: w.Count})
		}
		pages, err := strconv.Atoi(h.Get("X-WP-TotalPages"))
		if !added || (err == nil && page >= pages) || (err != nil && len(wire) < 100) {
			return terms, nil
		}
	}
}

// EnsureTag implements core.WordPress.
func (c *Client) EnsureTag(ctx context.Context, cred core.Credentials, name string) (int64, error) {
	name = hindiNFC.Replace(strings.Join(strings.Fields(html.UnescapeString(name)), " "))
	if name == "" {
		return 0, errors.New("the tag has no name")
	}
	// The search runs on the stored form, where only & < > are escaped.
	stored := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(name)
	searches := []string{stored}
	if other := hindiSingle.Replace(stored); other != stored {
		searches = append(searches, other) // WordPress would create a second tag that looks the same
	}
	var found []wireTerm
	for _, s := range searches {
		var page []wireTerm
		if _, err := c.call(ctx, cred, http.MethodGet, tagsPath, url.Values{"search": {s}, "per_page": {"100"}, "_fields": {"id,name"}}, nil, &page); err != nil {
			return 0, err
		}
		found = append(found, page...)
	}
	var id int64
	for _, t := range found {
		n := hindiNFC.Replace(html.UnescapeString(t.Name))
		if n == name {
			return t.ID, nil
		}
		if id == 0 && strings.EqualFold(n, name) {
			id = t.ID
		}
	}
	if id != 0 {
		return id, nil
	}
	var made wireTerm
	_, err := c.call(ctx, cred, http.MethodPost, tagsPath, nil, map[string]string{"name": name}, &made)
	if e, ok := errors.AsType[*APIError](err); ok && e.Code == "term_exists" {
		// Created meanwhile, or missed by the search.
		var d struct {
			TermID int64 `json:"term_id"`
		}
		if json.Unmarshal(e.data, &d) == nil && d.TermID > 0 {
			return d.TermID, nil
		}
	}
	if err != nil {
		return 0, err
	}
	if made.ID == 0 {
		return 0, errors.New("the site did not create the tag")
	}
	return made.ID, nil
}
