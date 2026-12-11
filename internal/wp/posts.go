package wp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"newsdesk/internal/core"
)

const (
	postsPath  = "wp/v2/posts"
	gmtLayout  = "2006-01-02T15:04:05"
	postFields = "id,title,content,excerpt,slug,status,date_gmt,modified_gmt,author,featured_media,categories,tags,format,sticky,link," + seoField
	seoField   = "newsdesk_seo" // added by the companion plugin
)

type rawText struct {
	Raw *string `json:"raw"`
}

func (r rawText) text() string {
	if r.Raw == nil {
		return ""
	}
	return *r.Raw
}

type wirePost struct {
	ID            int64   `json:"id"`
	Title         rawText `json:"title"`
	Content       rawText `json:"content"`
	Excerpt       rawText `json:"excerpt"`
	Slug          string  `json:"slug"`
	Status        string  `json:"status"`
	DateGMT       *string `json:"date_gmt"`
	ModifiedGMT   *string `json:"modified_gmt"`
	Author        int64   `json:"author"`
	FeaturedMedia int64   `json:"featured_media"`
	Categories    []int64 `json:"categories"`
	Tags          []int64 `json:"tags"`
	Format        string  `json:"format"`
	Sticky        bool    `json:"sticky"`
	Link          string  `json:"link"`
	SEO           *struct {
		Plugin       string `json:"plugin"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		FocusKeyword string `json:"focusKeyword"`
	} `json:"newsdesk_seo"`
}

func (w wirePost) post() (core.RemotePost, error) {
	if w.ID == 0 {
		return core.RemotePost{}, errors.New("the site sent an answer without a post")
	}
	if w.Content.Raw == nil {
		// Treating this as empty text could wipe the story on the next save.
		return core.RemotePost{}, fmt.Errorf("the site did not send the editable text of post %d", w.ID)
	}
	var seo *core.SEOFields
	if w.SEO != nil {
		seo = &core.SEOFields{Plugin: w.SEO.Plugin, Title: w.SEO.Title, Description: w.SEO.Description, FocusKeyword: w.SEO.FocusKeyword}
	}
	return core.RemotePost{
		ID: w.ID, Title: w.Title.text(), Content: w.Content.text(), Excerpt: w.Excerpt.text(),
		Slug: decodeSlug(w.Slug), Status: w.Status, Date: parseGMT(w.DateGMT), Modified: parseGMT(w.ModifiedGMT),
		AuthorID: w.Author, FeaturedMedia: w.FeaturedMedia, Categories: w.Categories, Tags: w.Tags,
		Format: w.Format, Sticky: w.Sticky, Link: w.Link, SEO: seo,
	}, nil
}

// parseGMT returns the zero time for null, "" and 0000-00-00, which drafts may have.
func parseGMT(s *string) time.Time {
	if s == nil || strings.HasPrefix(*s, "0000") {
		return time.Time{}
	}
	t, err := time.Parse(gmtLayout, strings.TrimSuffix(strings.Replace(*s, " ", "T", 1), "Z"))
	if err != nil {
		return time.Time{}
	}
	return t
}

// decodeSlug turns the percent-encoded form WordPress stores into readable text.
func decodeSlug(s string) string {
	for range 4 { // a cut in the middle of a character leaves at most 3 stray bytes
		if d, err := url.PathUnescape(s); err == nil && utf8.ValidString(d) {
			return d
		}
		i := strings.LastIndexByte(s, '%')
		if i < 0 {
			break
		}
		s = s[:i]
	}
	return s
}

// Hindi letters with a dot below exist as one character or as two that look the
// same, depending on the keyboard. This is the standard form (Unicode NFC), which
// WordPress uses in slugs.
var (
	hindiNFC = strings.NewReplacer(
		"\u0958", "\u0915\u093c", "\u0959", "\u0916\u093c", "\u095a", "\u0917\u093c", "\u095b", "\u091c\u093c",
		"\u095c", "\u0921\u093c", "\u095d", "\u0922\u093c", "\u095e", "\u092b\u093c", "\u095f", "\u092f\u093c",
		"\u0928\u093c", "\u0929", "\u0930\u093c", "\u0931", "\u0933\u093c", "\u0934")
	hindiSingle = strings.NewReplacer(
		"\u0915\u093c", "\u0958", "\u0916\u093c", "\u0959", "\u0917\u093c", "\u095a", "\u091c\u093c", "\u095b",
		"\u0921\u093c", "\u095c", "\u0922\u093c", "\u095d", "\u092b\u093c", "\u095e", "\u092f\u093c", "\u095f")
)

// slugText prepares a slug. WordPress reads spaces and commas in a slug filter as
// separators, and does not remove accents there as it does when saving. Accented
// Latin slugs are therefore found only in the form WordPress returned.
func slugText(s string) string {
	s = hindiNFC.Replace(s)
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }), "-")
}

// ListPosts returns one page. WordPress leaves out posts the account may not edit
// but still counts them, so a page can be short or empty before the last one.
// Without Statuses it returns every status except trash.
func (c *Client) ListPosts(ctx context.Context, cred core.Credentials, q core.RemoteQuery) ([]core.RemotePost, int, error) {
	page, per := max(q.Page, 1), q.PerPage
	if per < 1 || per > 100 {
		per = 100
	}
	v := url.Values{
		"context": {"edit"}, "status": {"any"}, "orderby": {"modified"}, "order": {"desc"},
		"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(per)}, "_fields": {postFields},
	}
	if len(q.Statuses) > 0 {
		v.Set("status", strings.Join(q.Statuses, ","))
	}
	if !q.ModifiedAfter.IsZero() {
		v.Set("modified_after", q.ModifiedAfter.UTC().Format(time.RFC3339))
	}
	if !q.ModifiedBefore.IsZero() {
		v.Set("modified_before", q.ModifiedBefore.UTC().Format(time.RFC3339))
	}
	if q.ByID {
		v.Set("orderby", "id")
	}
	if q.Slug != "" {
		v.Set("slug", slugText(q.Slug))
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		v.Set("search", s)
	}
	if q.AuthorID > 0 {
		v.Set("author", strconv.FormatInt(q.AuthorID, 10))
	}
	var wire []wirePost
	h, err := c.call(ctx, cred, http.MethodGet, postsPath, v, nil, &wire)
	if page > 1 && apiCode(err) == "rest_post_invalid_page_number" {
		// Past the end, for example because posts were removed meanwhile.
		v.Set("page", "1")
		v.Set("per_page", "1")
		h, err = c.call(ctx, cred, http.MethodGet, postsPath, v, nil, nil)
	}
	if err != nil {
		return nil, 0, err
	}
	posts := make([]core.RemotePost, 0, len(wire))
	for _, w := range wire {
		p, err := w.post()
		if err != nil {
			return nil, 0, err
		}
		posts = append(posts, p)
	}
	total, err := strconv.Atoi(h.Get("X-WP-Total"))
	if err != nil { // removed by some proxies
		total = (page-1)*per + len(posts)
		if len(posts) == per {
			total++ // there may be another page
		}
	}
	return posts, total, nil
}

// GetPost also returns posts in the trash.
func (c *Client) GetPost(ctx context.Context, cred core.Credentials, id int64) (core.RemotePost, error) {
	return c.post(ctx, cred, http.MethodGet, postPath(id), nil)
}

// GetPostReadOnly returns the part of a post an account may read but not edit.
// WordPress leaves such posts out of lists in the editable form, so this is how a
// writer learns that the desk published their story.
func (c *Client) GetPostReadOnly(ctx context.Context, cred core.Credentials, id int64) (core.RemotePost, error) {
	var w wirePost
	if _, err := c.call(ctx, cred, http.MethodGet, postPath(id), url.Values{"context": {"view"}}, nil, &w); err != nil {
		return core.RemotePost{}, err
	}
	if w.ID == 0 {
		return core.RemotePost{}, errors.New("the site sent an answer without a post")
	}
	return core.RemotePost{
		ID: w.ID, Slug: decodeSlug(w.Slug), Status: w.Status, Date: parseGMT(w.DateGMT), Modified: parseGMT(w.ModifiedGMT),
		AuthorID: w.Author, FeaturedMedia: w.FeaturedMedia, Categories: w.Categories, Tags: w.Tags,
		Format: w.Format, Sticky: w.Sticky, Link: w.Link, ReadOnly: true,
	}, nil
}

// CreatePost is never repeated automatically: after core.ErrOffline the post may exist.
func (c *Client) CreatePost(ctx context.Context, cred core.Credentials, w core.PostWrite) (core.RemotePost, error) {
	return c.post(ctx, cred, http.MethodPost, postsPath, fields(w))
}

// UpdatePost changes only the fields that are set.
func (c *Client) UpdatePost(ctx context.Context, cred core.Credentials, id int64, w core.PostWrite) (core.RemotePost, error) {
	return c.post(ctx, cred, http.MethodPost, postPath(id), fields(w))
}

// TrashPost succeeds when the post is already in the trash.
func (c *Client) TrashPost(ctx context.Context, cred core.Credentials, id int64) error {
	var out struct {
		Status string `json:"status"`
	}
	_, err := c.call(ctx, cred, http.MethodDelete, postPath(id), nil, nil, &out)
	if apiCode(err) == "rest_already_trashed" {
		return nil
	}
	if err == nil && out.Status != core.StatusTrash {
		return errors.New("the site did not move the post to the trash")
	}
	return err
}

func postPath(id int64) string { return postsPath + "/" + strconv.FormatInt(id, 10) }

func (c *Client) post(ctx context.Context, cred core.Credentials, method, path string, in map[string]any) (core.RemotePost, error) {
	var body any
	if in != nil {
		body = in
	}
	var w wirePost
	if _, err := c.call(ctx, cred, method, path, url.Values{"context": {"edit"}}, body, &w); err != nil {
		return core.RemotePost{}, err
	}
	return w.post()
}

// fields builds the request body. A zero Date clears the date of a draft, so that
// it gets the time of publishing.
func fields(w core.PostWrite) map[string]any {
	m := map[string]any{}
	set(m, "title", w.Title)
	set(m, "content", w.Content)
	set(m, "excerpt", w.Excerpt)
	if w.Slug != nil {
		m["slug"] = slugText(*w.Slug)
	}
	set(m, "status", w.Status)
	set(m, "featured_media", w.FeaturedMedia)
	set(m, "sticky", w.Sticky)
	if w.Date != nil {
		m["date_gmt"] = nil
		if !w.Date.IsZero() {
			m["date_gmt"] = w.Date.UTC().Format(gmtLayout)
		}
	}
	if w.Format != nil {
		m["format"] = *w.Format
		if *w.Format == "" {
			m["format"] = "standard"
		}
	}
	if w.SEO != nil { // the plugin field is chosen by the site
		m[seoField] = map[string]string{"title": w.SEO.Title, "description": w.SEO.Description, "focusKeyword": w.SEO.FocusKeyword}
	}
	for k, ids := range map[string]*[]int64{"categories": w.Categories, "tags": w.Tags} {
		if ids != nil {
			m[k] = append([]int64{}, *ids...) // never null
		}
	}
	return m
}

func set[T any](m map[string]any, key string, v *T) {
	if v != nil {
		m[key] = *v
	}
}
