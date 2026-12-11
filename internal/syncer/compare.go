package syncer

import (
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// The parts of a story a writer could lose. Modified time, link and author are
// not among them.
type field int

const (
	fTitle field = iota
	fContent
	fExcerpt
	fSlug
	fStatus
	fDate
	fFeatured
	fCategories
	fTags
	fFormat
	fSticky
	fSEO // through the companion plugin; see sameSEO
	nFields
)

var fieldNames = [nFields]string{"headline", "text", "excerpt", "web address", "status", "date", "featured image",
	"categories", "tags", "format", "sticky setting", "SEO fields"}

const draftPrefix = "newsdesk-draft-"

// draftSlug is the temporary slug of a new story while it is created, so that a
// creation whose answer was lost can be found.
func draftSlug(postID string) string { return draftPrefix + postID }

func isDraftSlug(s string) bool { return strings.HasPrefix(s, draftPrefix) }

func mediaSlug(mediaID string) string { return "newsdesk-image-" + mediaID }

// baseSlug drops the suffix WordPress adds in the trash: "__trashed", or
// "__trashed-2" and so on when another trashed post has the same slug.
func baseSlug(s string) string { return trashedRE.ReplaceAllString(s, "") }

var trashedRE = regexp.MustCompile(`__trashed(-[0-9]+)?$`)

func dated(status string) bool {
	return status == core.StatusFuture || status == core.StatusPublish || status == core.StatusPrivate
}

// same compares two copies of a story as WordPress stores them.
func same(f field, a, b core.RemotePost) bool {
	switch f {
	case fTitle:
		return readable(a.Title) == readable(b.Title)
	case fContent:
		return a.Content == b.Content
	case fExcerpt:
		return a.Excerpt == b.Excerpt
	case fSlug:
		return baseSlug(a.Slug) == baseSlug(b.Slug)
	case fStatus:
		return a.Status == b.Status
	case fDate: // a draft's date is not chosen by anyone, see PROGRESS.md
		return !dated(a.Status) || !dated(b.Status) || a.Date.Equal(b.Date)
	case fFeatured:
		return a.FeaturedMedia == b.FeaturedMedia
	case fCategories:
		return sameSet(a.Categories, b.Categories)
	case fTags:
		return sameSet(a.Tags, b.Tags)
	case fFormat:
		return format(a.Format) == format(b.Format)
	case fSticky:
		return a.Sticky == b.Sticky
	case fSEO:
		return sameSEO(a.SEO, b.SEO)
	}
	return true
}

// matches tells whether the site's copy r already has field f as want asks.
// An empty slug leaves the choice to WordPress, a missing date means "now",
// and WordPress gives a post without categories its default one.
func matches(f field, r, want core.RemotePost) bool {
	switch f {
	case fSlug:
		if want.Slug == "" {
			return !isDraftSlug(r.Slug)
		}
	case fDate:
		return want.Status != core.StatusFuture || r.Date.Equal(want.Date)
	case fCategories:
		if len(want.Categories) == 0 && len(r.Categories) <= 1 {
			return true
		}
	case fSEO:
		// Nothing is asked for, or the site has nowhere to keep it.
		if want.SEO == nil || r.SEO == nil || r.SEO.Plugin == seoNone {
			return true
		}
	}
	return same(f, r, want)
}

// like tells whether r could be the result of WordPress saving attempt a: it may
// remove markup and code, choose slugs and dates, publish a story that was due,
// and drop terms and images that no longer exist.
func like(f field, r, a core.RemotePost) bool {
	if matches(f, r, a) {
		return true
	}
	switch f {
	case fTitle:
		return looseText(r.Title, a.Title)
	case fContent:
		return looseText(r.Content, a.Content)
	case fExcerpt:
		return looseText(r.Excerpt, a.Excerpt)
	case fSlug, fDate:
		return true
	case fStatus:
		return a.Status == core.StatusFuture && r.Status == core.StatusPublish
	case fFeatured:
		return r.FeaturedMedia == 0
	case fCategories:
		return subset(r.Categories, a.Categories) || len(a.Categories) == 0 && len(r.Categories) <= 1
	case fTags:
		return subset(r.Tags, a.Tags)
	case fSEO: // the SEO plugin keeps plain text on one line
		return a.SEO != nil && r.SEO != nil && looseText(r.SEO.Title, a.SEO.Title) &&
			looseText(r.SEO.Description, a.SEO.Description) && looseText(r.SEO.FocusKeyword, a.SEO.FocusKeyword)
	}
	return false
}

// published reports WordPress itself publishing a scheduled story.
func published(f field, r, base core.RemotePost) bool {
	return (f == fStatus || f == fDate) && base.Status == core.StatusFuture && r.Status == core.StatusPublish && r.Date.Equal(base.Date)
}

type verdict struct {
	conflict []field // changed on the site and here, differently
	theirs   []field // changed on the site only: the site's value stays
	ours     bool    // an earlier attempt of ours reached the site
}

// judge compares the site's copy r with the last synced copy base, the attempt
// whose answer was lost (or nil) and what we want the site to have. A field the
// site changed is a conflict unless it already is what we want or what we tried,
// or we did not change it (theirs).
func judge(r core.RemotePost, base, attempt *core.RemotePost, want core.RemotePost) verdict {
	var v verdict
	for f := range nFields {
		switch {
		case base != nil && same(f, r, *base), matches(f, r, want):
		case attempt != nil && like(f, r, *attempt):
			v.ours = true
		case base != nil && published(f, r, *base):
		case base != nil && matches(f, *base, want):
			v.theirs = append(v.theirs, f)
		default:
			v.conflict = append(v.conflict, f)
		}
	}
	return v
}

// copyField sets field f of dst to src's.
func copyField(f field, dst *core.RemotePost, src core.RemotePost) {
	switch f {
	case fTitle:
		dst.Title = readable(src.Title)
	case fContent:
		dst.Content = src.Content
	case fExcerpt:
		dst.Excerpt = src.Excerpt
	case fSlug:
		dst.Slug = baseSlug(src.Slug)
	case fStatus:
		dst.Status = src.Status
	case fDate:
		dst.Date = src.Date
	case fFeatured:
		dst.FeaturedMedia = src.FeaturedMedia
	case fCategories:
		dst.Categories = slices.Clone(src.Categories)
	case fTags:
		dst.Tags = slices.Clone(src.Tags)
	case fFormat:
		dst.Format = src.Format
	case fSticky:
		dst.Sticky = src.Sticky
	case fSEO:
		dst.SEO = cloneSEO(src.SEO)
	}
}

// differs lists the fields where r is not as want asks.
func differs(r, want core.RemotePost) []field {
	var out []field
	for f := range nFields {
		if !matches(f, r, want) {
			out = append(out, f)
		}
	}
	return out
}

func names(fs []field) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = fieldNames[f]
	}
	return out
}

const seoNone = "none" // the companion plugin found no SEO plugin

// sameSEO compares what the writer sees of the SEO fields. nil, a site or copy
// without the companion plugin, is not known and so never differs.
func sameSEO(a, b *core.SEOFields) bool {
	return a == nil || b == nil || a.Title == b.Title && a.Description == b.Description && a.FocusKeyword == b.FocusKeyword
}

func cloneSEO(s *core.SEOFields) *core.SEOFields {
	if s == nil {
		return nil
	}
	c := *s
	return &c
}

// seoOf reads Post.Meta "seo"; nil when the story has none.
func seoOf(meta json.RawMessage) *core.SEOFields {
	var m struct {
		SEO *core.SEOFields `json:"seo"`
	}
	if len(meta) == 0 || json.Unmarshal(meta, &m) != nil {
		return nil
	}
	return m.SEO
}

// withSEO returns meta with "seo" set, keeping the other keys.
func withSEO(meta json.RawMessage, seo *core.SEOFields) json.RawMessage {
	m := map[string]json.RawMessage{}
	if len(meta) > 0 && json.Unmarshal(meta, &m) != nil {
		m = map[string]json.RawMessage{} // not an object: only the UI writes meta, and it writes objects
	}
	b, _ := json.Marshal(seo)
	m["seo"] = b
	out, _ := json.Marshal(m)
	return out
}

func format(s string) string {
	if s == "" {
		return "standard"
	}
	return s
}

func sameSet(a, b []int64) bool { return subset(a, b) && subset(b, a) }

func subset(a, b []int64) bool {
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}

// readable undoes WordPress's escaping of "&" in titles saved by accounts that
// may not post HTML. Other entities stay as they are.
var ampRE = regexp.MustCompile(`&amp;(#?[a-zA-Z0-9]+;)?`)

func readable(title string) string {
	return ampRE.ReplaceAllStringFunc(title, func(m string) string {
		if len(m) > len("&amp;") {
			return m
		}
		return "&"
	})
}

var (
	commentRE = regexp.MustCompile(`(?s)<!--.*?-->`)
	scriptRE  = regexp.MustCompile(`(?is)<script\b.*?</script\s*>`)
	styleRE   = regexp.MustCompile(`(?is)<style\b.*?</style\s*>`)
	tagRE     = regexp.MustCompile(`<[^>]*>`)
	spaceRE   = regexp.MustCompile(`\s+`)
)

// looseText compares the words of two texts. WordPress 6.8 keeps the content of
// a script it removes, later versions drop it.
func looseText(a, b string) bool {
	return words(a, false) == words(b, false) || words(a, true) == words(b, true)
}

func words(s string, dropCode bool) string {
	s = commentRE.ReplaceAllString(s, " ")
	if dropCode {
		s = styleRE.ReplaceAllString(scriptRE.ReplaceAllString(s, " "), " ")
	}
	return spaceRE.ReplaceAllString(html.UnescapeString(tagRE.ReplaceAllString(s, " ")), "")
}

// story is what the user wrote: the fields of core.Post that EditPost changes.
// Of Meta only "seo" goes to the site; the rest stays on this computer.
type story struct {
	Title           string          `json:"title"`
	Content         string          `json:"content"`
	Excerpt         string          `json:"excerpt"`
	Slug            string          `json:"slug"`
	FeaturedMediaID string          `json:"featuredMediaId"`
	Categories      []int64         `json:"categories"`
	Tags            []string        `json:"tags"`
	Format          string          `json:"format"`
	Sticky          bool            `json:"sticky"`
	SEO             *core.SEOFields `json:"seo,omitempty"`
}

func storyOf(p core.Post) story {
	return story{Title: p.Title, Content: p.Content, Excerpt: p.Excerpt, Slug: p.Slug, FeaturedMediaID: p.FeaturedMediaID,
		Categories: slices.Clone(p.Categories), Tags: slices.Clone(p.Tags), Format: p.Format, Sticky: p.Sticky, SEO: seoOf(p.Meta)}
}

func emptyStory(st story) bool {
	return strings.TrimSpace(st.Title) == "" && strings.TrimSpace(words(st.Content, false)) == "" &&
		!strings.Contains(st.Content, "<img") && strings.TrimSpace(st.Excerpt) == ""
}

// desired is the status and date a post asks for, as a RemotePost has them.
func desired(status string, scheduled *time.Time) (string, time.Time) {
	if status == core.StatusFuture && scheduled != nil {
		return status, scheduled.UTC()
	}
	return status, time.Time{}
}
