package wp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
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

func (w wireTerm) term(taxonomy string) core.Term {
	return core.Term{WPID: w.ID, Taxonomy: taxonomy, Name: html.UnescapeString(w.Name), Slug: decodeSlug(w.Slug), ParentID: w.Parent, Count: w.Count}
}

// TopTags returns up to limit tags, most used first, and the site's tag count.
func (c *Client) TopTags(ctx context.Context, cred core.Credentials, limit int) ([]core.Term, int, error) {
	tags, seen, total := []core.Term{}, map[int64]bool{}, 0
	for page := 1; len(tags) < limit; page++ {
		var wire []wireTerm
		h, err := c.call(ctx, cred, http.MethodGet, tagsPath, url.Values{
			"per_page": {"100"}, "page": {strconv.Itoa(page)}, "orderby": {"count"}, "order": {"desc"}, "_fields": {"id,count,name,slug,parent"},
		}, nil, &wire)
		if err != nil {
			return nil, 0, err
		}
		for _, w := range wire {
			if !seen[w.ID] && len(tags) < limit { // equal counts can move between pages
				seen[w.ID] = true
				tags = append(tags, w.term("post_tag"))
			}
		}
		total, _ = strconv.Atoi(h.Get("X-WP-Total"))
		pages, err := strconv.Atoi(h.Get("X-WP-TotalPages"))
		if len(wire) == 0 || (err == nil && page >= pages) || (err != nil && len(wire) < 100) {
			break
		}
	}
	return tags, max(total, len(tags)), nil
}

// TagsByID returns the tags with these IDs, 100 to a request.
func (c *Client) TagsByID(ctx context.Context, cred core.Credentials, ids []int64) ([]core.Term, error) {
	tags := []core.Term{}
	for chunk := range slices.Chunk(ids, 100) {
		include := make([]string, len(chunk))
		for i, id := range chunk {
			include[i] = strconv.FormatInt(id, 10)
		}
		var wire []wireTerm
		if _, err := c.call(ctx, cred, http.MethodGet, tagsPath, url.Values{
			"per_page": {"100"}, "include": {strings.Join(include, ",")}, "_fields": {"id,count,name,slug,parent"},
		}, nil, &wire); err != nil {
			return nil, err
		}
		for _, w := range wire {
			tags = append(tags, w.term("post_tag"))
		}
	}
	return tags, nil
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
