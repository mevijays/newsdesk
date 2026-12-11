package wp

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	"newsdesk/internal/core"
)

// The view context works for every role; the edit context hides other people's
// images from authors and contributors.
const mediaFields = "id,source_url,slug,date_gmt,mime_type,alt_text,caption,media_details"

type wireLibraryItem struct {
	wireMedia
	DateGMT *string `json:"date_gmt"`
	MIME    string  `json:"mime_type"`
	AltText string  `json:"alt_text"`
	Caption struct {
		Rendered string `json:"rendered"`
	} `json:"caption"`
	Details struct {
		Width  int    `json:"width"`
		Height int    `json:"height"`
		File   string `json:"file"`
		Sizes  map[string]struct {
			SourceURL string `json:"source_url"`
		} `json:"sizes"`
	} `json:"media_details"`
}

func (w wireLibraryItem) media() (core.RemoteMedia, error) {
	m, err := w.wireMedia.media()
	if err != nil {
		return m, err
	}
	m.MIME, m.AltText, m.Width, m.Height = w.MIME, html.UnescapeString(w.AltText), w.Details.Width, w.Details.Height
	m.Caption = strings.TrimSpace(spaceRE.ReplaceAllString(html.UnescapeString(tagRE.ReplaceAllString(w.Caption.Rendered, " ")), " "))
	m.Date = parseGMT(w.DateGMT)
	m.FileName = path.Base(w.Details.File)
	if w.Details.File == "" {
		if u, err := url.Parse(m.SourceURL); err == nil {
			m.FileName = path.Base(u.Path)
		}
	}
	m.ThumbURL = m.SourceURL
	for _, size := range []string{"medium", "thumbnail"} {
		if s := w.Details.Sizes[size].SourceURL; s != "" {
			m.ThumbURL = s
			break
		}
	}
	return m, nil
}

// GetMedia returns core.ErrNotFound when the item does not exist.
func (c *Client) GetMedia(ctx context.Context, cred core.Credentials, id int64) (core.RemoteMedia, error) {
	var w wireLibraryItem
	if _, err := c.call(ctx, cred, http.MethodGet, fmt.Sprintf("%s/%d", mediaPath, id), url.Values{"_fields": {mediaFields}}, nil, &w); err != nil {
		return core.RemoteMedia{}, err
	}
	return w.media()
}

// ListMedia implements core.WordPress. Like ListPosts, a page past the end is
// empty rather than an error.
func (c *Client) ListMedia(ctx context.Context, cred core.Credentials, search string, page, perPage int) ([]core.RemoteMedia, int, error) {
	page = max(page, 1)
	if perPage < 1 || perPage > 100 {
		perPage = 100
	}
	v := url.Values{"media_type": {"image"}, "orderby": {"date"}, "order": {"desc"}, "_fields": {mediaFields},
		"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
	if s := strings.TrimSpace(search); s != "" {
		v.Set("search", s)
	}
	items, h, err := c.library(ctx, cred, v)
	if page > 1 && apiCode(err) == "rest_post_invalid_page_number" {
		v.Set("page", "1")
		v.Set("per_page", "1")
		_, h, err = c.library(ctx, cred, v)
		items = []core.RemoteMedia{}
	}
	if err != nil {
		return nil, 0, err
	}
	total, err := strconv.Atoi(h.Get("X-WP-Total"))
	if err != nil {
		total = (page-1)*perPage + len(items)
	}
	return items, total, nil
}

// MediaByIDs looks up many images in few requests. Items the account may not see
// are missing from the result. It is not part of core.WordPress; the sync engine
// uses it when available.
func (c *Client) MediaByIDs(ctx context.Context, cred core.Credentials, ids []int64) (map[int64]core.RemoteMedia, error) {
	out := map[int64]core.RemoteMedia{}
	for chunk := range slices.Chunk(uniqueIDs(ids), 100) {
		items, _, err := c.library(ctx, cred, url.Values{"include": {joinIDs(chunk)}, "per_page": {"100"}, "_fields": {mediaFields}})
		if err != nil {
			return nil, err
		}
		for _, m := range items {
			out[m.ID] = m
		}
	}
	return out, nil
}

func (c *Client) library(ctx context.Context, cred core.Credentials, v url.Values) ([]core.RemoteMedia, http.Header, error) {
	var wire []wireLibraryItem
	h, err := c.call(ctx, cred, http.MethodGet, mediaPath, v, nil, &wire)
	if err != nil {
		return nil, nil, err
	}
	items := make([]core.RemoteMedia, 0, len(wire))
	for _, w := range wire {
		m, err := w.media()
		if err != nil {
			return nil, nil, err
		}
		items = append(items, m)
	}
	return items, h, nil
}

// UserNames implements core.WordPress. Accounts without list_users see only
// people who have published something.
func (c *Client) UserNames(ctx context.Context, cred core.Credentials, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	for chunk := range slices.Chunk(uniqueIDs(ids), 100) {
		var wire []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		v := url.Values{"include": {joinIDs(chunk)}, "per_page": {"100"}, "_fields": {"id,name"}}
		if _, err := c.call(ctx, cred, http.MethodGet, "wp/v2/users", v, nil, &wire); err != nil {
			return nil, err
		}
		for _, u := range wire {
			out[u.ID] = plain(u.Name)
		}
	}
	return out, nil
}

func uniqueIDs(ids []int64) []int64 {
	out := slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return id <= 0 })
	slices.Sort(out)
	return slices.Compact(out)
}

func joinIDs(ids []int64) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(s, ",")
}
