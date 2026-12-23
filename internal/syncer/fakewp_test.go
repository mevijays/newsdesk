package syncer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

// fakeWP is a WordPress site in memory that behaves as measured on 6.8 and 7.2
// (see docs/PROGRESS.md and the report of package F): modified times in whole
// seconds, slug rules, dates of drafts, scheduling limits, capabilities, the
// trash, filtering of authors' HTML, and silently dropped terms and images.
// fault can cut the connection or stop the engine around any call.
type fakeWP struct {
	core.WordPress // milestone 3 methods the engine does not use; calling one panics
	mu             sync.Mutex
	offset         time.Duration // site clock minus this computer's
	users          map[string]*fakeUser
	posts          map[int64]*fakePost
	media          map[int64]*core.RemoteMedia
	cats           map[int64]string
	tags           map[int64]string
	nextID         int64
	oldSlugs       map[int64][]string // what WordPress keeps as _wp_old_slug
	calls          []string
	lists          int           // ListPosts calls, to order equal modified times differently each time as WordPress does
	noCron         bool          // scheduled posts stay scheduled until cron runs
	down           bool          // every call fails as offline
	localSkew      time.Duration // the engine's clock minus the true time
	seo            string        // SEO plugin behind the companion: "" without the companion, "none", "yoast"

	// fault is asked before each call. It may return cutBefore or cutAfter (the
	// connection breaks before or after the site acts) or killBefore, killAfter.
	fault func(call string) fault
	kill  func()
}

type fault int

const (
	pass fault = iota
	cutBefore
	cutAfter
	killBefore
	killAfter
)

type fakeUser struct {
	id       int64
	name     string
	password string
	caps     map[string]bool
}

type fakePost struct {
	core.RemotePost
	floating bool   // a draft's date that nobody chose
	desired  string // the slug asked for
}

var roleCaps = map[string][]string{
	"editor":      {"edit_posts", "publish_posts", "edit_published_posts", "edit_others_posts", "upload_files", "unfiltered_html", "delete_posts", "delete_published_posts", "delete_others_posts"},
	"author":      {"edit_posts", "publish_posts", "edit_published_posts", "upload_files", "delete_posts", "delete_published_posts"},
	"contributor": {"edit_posts", "delete_posts"},
}

func newFakeWP() *fakeWP {
	f := &fakeWP{users: map[string]*fakeUser{}, posts: map[int64]*fakePost{}, media: map[int64]*core.RemoteMedia{},
		cats: map[int64]string{1: "Uncategorized", 2: "Politics", 3: "Sport"}, tags: map[int64]string{},
		nextID: 100, oldSlugs: map[int64][]string{}}
	for i, role := range []string{"editor", "author", "contributor"} {
		u := &fakeUser{id: int64(i + 2), name: "Test " + role, password: "pw-" + role, caps: map[string]bool{}}
		for _, c := range roleCaps[role] {
			u.caps[c] = true
		}
		f.users[role] = u
	}
	return f
}

func (f *fakeWP) now() time.Time { return time.Now().Add(f.offset).UTC().Truncate(time.Second) }

func offline() error {
	return &core.IssueError{Issue: issueUnreachable(), Err: fmt.Errorf("%w: connection cut", core.ErrOffline)}
}

func apiErr(status int, code string) error {
	e := &wp.APIError{Status: status, Code: code, Message: code}
	switch {
	case code == "rest_post_invalid_id":
		return fmt.Errorf("%w (%w)", e, core.ErrNotFound)
	case code == "rest_cannot_publish":
		return &core.IssueError{Issue: core.Issue{Code: core.IssueCannotPublish, Title: "x"}, Err: e}
	case status == 403:
		return &core.IssueError{Issue: core.Issue{Code: core.IssueNoWrite, Title: "x"}, Err: e}
	}
	return e
}

// call runs one request: act is the site's work, done whatever happens after.
func (f *fakeWP) call(ctx context.Context, name string, c core.Credentials, act func(u *fakeUser) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.calls = append(f.calls, name)
	fl, down, kill := pass, f.down, f.kill
	if f.fault != nil {
		fl = f.fault(name)
	}
	f.mu.Unlock()
	if down {
		return offline()
	}
	switch fl {
	case cutBefore:
		return offline()
	case killBefore:
		kill()
		return context.Canceled
	}
	f.mu.Lock()
	err := func() error {
		u := f.users[c.Username]
		if u == nil || u.password != c.AppPassword {
			return &core.IssueError{Issue: core.Issue{Code: core.IssueBadCredentials, Title: "x"}, Err: &wp.APIError{Status: 401}}
		}
		if !f.noCron {
			f.cronLocked()
		}
		return act(u)
	}()
	f.mu.Unlock()
	switch fl {
	case cutAfter:
		return offline()
	case killAfter:
		kill()
		return context.Canceled
	}
	return err
}

func (f *fakeWP) cronLocked() {
	for _, p := range f.posts {
		if p.Status == core.StatusFuture && !p.Date.After(f.now()) {
			p.Status = core.StatusPublish
		}
	}
}

// canEdit is WordPress's edit_post: a contributor may not edit their own story
// once it is published or scheduled.
func canEdit(u *fakeUser, p *fakePost) bool {
	if p.AuthorID != u.id {
		return u.caps["edit_others_posts"]
	}
	switch p.Status {
	case core.StatusPublish, core.StatusFuture, core.StatusPrivate:
		return u.caps["edit_published_posts"]
	}
	return true
}

func (f *fakeWP) visible(u *fakeUser, p *fakePost) core.RemotePost {
	r := p.RemotePost
	r.Categories, r.Tags = slices.Clone(r.Categories), slices.Clone(r.Tags)
	if p.floating {
		r.Date = r.Modified
	}
	r.Link = fmt.Sprintf("https://site.test/?p=%d", p.ID)
	r.SEO = nil
	if f.seo != "" {
		v := core.SEOFields{Plugin: f.seo}
		if f.seo != seoNone && p.SEO != nil {
			v.Title, v.Description, v.FocusKeyword = p.SEO.Title, p.SEO.Description, p.SEO.FocusKeyword
		}
		r.SEO = &v
	}
	return r
}

func (f *fakeWP) Me(ctx context.Context, c core.Credentials) (u core.RemoteUser, err error) {
	err = f.call(ctx, "Me", c, func(x *fakeUser) error {
		u = core.RemoteUser{ID: x.id, Username: c.Username, DisplayName: x.name, Roles: []string{c.Username}, Capabilities: x.caps}
		return nil
	})
	return u, err
}

func (f *fakeWP) ListPosts(ctx context.Context, c core.Credentials, q core.RemoteQuery) (out []core.RemotePost, total int, err error) {
	err = f.call(ctx, "ListPosts", c, func(u *fakeUser) error {
		var all []*fakePost
		for _, p := range f.posts {
			switch {
			case len(q.Statuses) == 0 && p.Status == core.StatusTrash, len(q.Statuses) > 0 && !slices.Contains(q.Statuses, p.Status),
				q.Slug != "" && p.Slug != q.Slug, q.AuthorID != 0 && p.AuthorID != q.AuthorID,
				!q.ModifiedAfter.IsZero() && !p.Modified.After(q.ModifiedAfter.Truncate(time.Second)),
				!q.ModifiedBefore.IsZero() && !p.Modified.Truncate(time.Second).Before(q.ModifiedBefore),
				q.Search != "" && !strings.Contains(p.Title+p.Content, q.Search),
				!canEdit(u, p): // the editable form leaves out what the account may not edit
				continue
			}
			all = append(all, p)
		}
		f.lists++
		flip := f.lists%2 == 0
		slices.SortFunc(all, func(a, b *fakePost) int {
			if q.ByID {
				return int(b.ID - a.ID)
			}
			if c := b.Modified.Truncate(time.Second).Compare(a.Modified.Truncate(time.Second)); c != 0 {
				return c
			}
			if flip {
				return int(a.ID - b.ID)
			}
			return int(b.ID - a.ID)
		})
		per, page := max(q.PerPage, 1), max(q.Page, 1)
		total = len(all)
		for _, p := range all[min((page-1)*per, total):min(page*per, total)] {
			if canEdit(u, p) { // counted but not listed, as WordPress does
				out = append(out, f.visible(u, p))
			}
		}
		return nil
	})
	return out, total, err
}

func (f *fakeWP) GetPost(ctx context.Context, c core.Credentials, id int64) (r core.RemotePost, err error) {
	err = f.call(ctx, "GetPost", c, func(u *fakeUser) error {
		p := f.posts[id]
		if p == nil {
			return apiErr(404, "rest_post_invalid_id")
		}
		if !canEdit(u, p) {
			return apiErr(403, "rest_forbidden_context")
		}
		r = f.visible(u, p)
		return nil
	})
	return r, err
}

func (f *fakeWP) GetPostReadOnly(ctx context.Context, c core.Credentials, id int64) (r core.RemotePost, err error) {
	err = f.call(ctx, "GetPostReadOnly", c, func(u *fakeUser) error {
		p := f.posts[id]
		if p == nil || p.Status != core.StatusPublish && !canEdit(u, p) {
			return apiErr(404, "rest_post_invalid_id")
		}
		v := f.visible(u, p)
		r = core.RemotePost{ID: v.ID, Slug: v.Slug, Status: v.Status, Date: v.Date, Modified: v.Modified, AuthorID: v.AuthorID,
			FeaturedMedia: v.FeaturedMedia, Categories: v.Categories, Tags: v.Tags, Format: v.Format, Sticky: v.Sticky, Link: v.Link, ReadOnly: true}
		return nil
	})
	return r, err
}

func (f *fakeWP) CreatePost(ctx context.Context, c core.Credentials, w core.PostWrite) (r core.RemotePost, err error) {
	err = f.call(ctx, "CreatePost", c, func(u *fakeUser) error {
		p := &fakePost{RemotePost: core.RemotePost{Status: core.StatusDraft, AuthorID: u.id, Format: "standard"}, floating: true}
		if err := f.write(u, p, w, true); err != nil {
			return err
		}
		r = f.visible(u, p)
		return nil
	})
	return r, err
}

func (f *fakeWP) UpdatePost(ctx context.Context, c core.Credentials, id int64, w core.PostWrite) (r core.RemotePost, err error) {
	err = f.call(ctx, "UpdatePost", c, func(u *fakeUser) error {
		p := f.posts[id]
		if p == nil {
			return apiErr(404, "rest_post_invalid_id")
		}
		next := *p
		next.Categories, next.Tags = slices.Clone(p.Categories), slices.Clone(p.Tags)
		if err := f.write(u, &next, w, false); err != nil {
			return err
		}
		*p = next
		r = f.visible(u, p)
		return nil
	})
	return r, err
}

var (
	scriptOrFrame = regexp.MustCompile(`(?is)<script\b.*?</script\s*>|<iframe\b.*?</iframe\s*>`)
	ampOnly       = regexp.MustCompile(`&(#?[a-zA-Z0-9]+;)?`)
)

// write is WordPress's wp_insert_post as far as the engine can see it.
func (f *fakeWP) write(u *fakeUser, p *fakePost, w core.PostWrite, creating bool) error {
	before := *p
	status := p.Status
	if w.Status != nil {
		status = *w.Status
	}
	switch {
	case !creating && !canEdit(u, p):
		return apiErr(403, "rest_cannot_edit")
	case !creating && dated(p.Status) && !u.caps["edit_published_posts"]:
		return apiErr(403, "rest_cannot_edit")
	case status != before.Status && dated(status) && !u.caps["publish_posts"]:
		return apiErr(403, "rest_cannot_publish")
	case w.Sticky != nil && *w.Sticky && !u.caps["edit_others_posts"]:
		return apiErr(403, "rest_cannot_assign_sticky")
	}
	filter := func(s string) string { return s }
	if !u.caps["unfiltered_html"] {
		filter = func(s string) string { return scriptOrFrame.ReplaceAllString(s, "") }
	}
	if w.Title != nil {
		p.Title = *w.Title
		if !u.caps["unfiltered_html"] {
			p.Title = ampOnly.ReplaceAllStringFunc(strings.ReplaceAll(p.Title, "<", "&lt;"), func(m string) string {
				if m == "&" {
					return "&amp;"
				}
				return m
			})
		}
	}
	if w.Content != nil {
		p.Content = filter(*w.Content)
	}
	if w.Excerpt != nil {
		p.Excerpt = filter(*w.Excerpt)
	}
	if strings.TrimSpace(p.Title+p.Content+p.Excerpt) == "" {
		return apiErr(400, "empty_content")
	}
	if w.Date != nil {
		p.floating = w.Date.IsZero()
		if !p.floating {
			p.Date = w.Date.UTC().Truncate(time.Second)
		}
	}
	now := f.now()
	if status == core.StatusPublish && !p.floating && p.Date.After(now) {
		status = core.StatusFuture
	}
	if status == core.StatusFuture && (p.floating || p.Date.Sub(now) < time.Minute) {
		status = core.StatusPublish
	}
	if p.floating && dated(status) {
		p.Date, p.floating = now, false
	}
	if w.Slug != nil {
		p.desired = *w.Slug
	}
	if status == core.StatusPending && !u.caps["publish_posts"] {
		p.desired = ""
	}
	if w.FeaturedMedia != nil {
		p.FeaturedMedia = *w.FeaturedMedia
		if f.media[p.FeaturedMedia] == nil {
			p.FeaturedMedia = 0
		}
	}
	if w.Categories != nil {
		p.Categories = slices.DeleteFunc(slices.Clone(*w.Categories), func(id int64) bool { return f.cats[id] == "" })
	}
	if len(p.Categories) == 0 && dated(status) {
		p.Categories = []int64{1}
	}
	if w.Tags != nil {
		p.Tags = slices.DeleteFunc(slices.Clone(*w.Tags), func(id int64) bool { return f.tags[id] == "" })
	}
	if w.Format != nil {
		p.Format = *w.Format
	}
	if w.Sticky != nil {
		p.Sticky = *w.Sticky
	}
	if w.SEO != nil && f.seo != "" && f.seo != seoNone { // sanitize_text_field
		clean := func(s string) string { return strings.Join(strings.Fields(tagRE.ReplaceAllString(s, "")), " ") }
		p.SEO = &core.SEOFields{Title: clean(w.SEO.Title), Description: clean(w.SEO.Description), FocusKeyword: clean(w.SEO.FocusKeyword)}
	}
	p.Status = status
	if creating {
		f.nextID++
		p.ID = f.nextID
		f.posts[p.ID] = p
	}
	switch {
	case status == core.StatusTrash:
		p.Slug = f.unique(p.ID, baseSlug(p.Slug)+"__trashed")
	case p.desired == "" && !dated(status):
		p.Slug = ""
	case p.desired == "":
		if p.Slug == "" || isDraftSlug(p.Slug) || before.Status == core.StatusTrash {
			p.Slug = f.unique(p.ID, slugify(p.Title))
		}
	default:
		p.Slug = f.unique(p.ID, slugify(p.desired))
	}
	if status == core.StatusPublish && before.Slug != "" && before.Slug != p.Slug {
		f.oldSlugs[p.ID] = append(f.oldSlugs[p.ID], before.Slug)
	}
	p.Modified = now
	return nil
}

func slugify(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) {
			return unicode.ToLower(r)
		}
		return '-'
	}, s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return strings.Trim(s, "-")
}

func (f *fakeWP) unique(id int64, slug string) string {
	if slug == "" {
		slug = "post"
	}
	taken := func(s string) bool {
		for _, p := range f.posts {
			if p.ID != id && p.Slug == s { // a trashed post holds "x__trashed", not "x"
				return true
			}
		}
		for _, m := range f.media {
			if m.Slug == s {
				return true
			}
		}
		return false
	}
	out := slug
	for n := 2; taken(out); n++ {
		out = fmt.Sprintf("%s-%d", slug, n)
	}
	return out
}

func (f *fakeWP) TrashPost(ctx context.Context, c core.Credentials, id int64) error {
	return f.call(ctx, "TrashPost", c, func(u *fakeUser) error {
		p := f.posts[id]
		switch {
		case p == nil:
			return apiErr(404, "rest_post_invalid_id")
		case !canEdit(u, p):
			return apiErr(403, "rest_cannot_delete")
		case p.Status != core.StatusTrash:
			p.Status, p.Modified = core.StatusTrash, f.now()
			p.Slug = f.unique(p.ID, baseSlug(p.Slug)+"__trashed") // "x__trashed-2" when taken
		}
		return nil
	})
}

func (f *fakeWP) UploadMedia(ctx context.Context, c core.Credentials, m core.MediaUpload) (r core.RemoteMedia, err error) {
	body, rerr := io.ReadAll(m.Body)
	if rerr != nil {
		return r, rerr
	}
	err = f.call(ctx, "UploadMedia", c, func(u *fakeUser) error {
		if !u.caps["upload_files"] {
			return &core.IssueError{Issue: core.Issue{Code: core.IssueNoUpload, Title: "x"}, Err: &wp.APIError{Status: 403}}
		}
		f.nextID++
		slug := f.unique(0, slugify(strings.TrimSuffix(m.FileName, m.FileName[strings.LastIndex(m.FileName, "."):])))
		f.media[f.nextID] = &core.RemoteMedia{ID: f.nextID, Slug: slug, SourceURL: fmt.Sprintf("https://site.test/up/%s-%d.jpg", slug, len(body)),
			FileName: m.FileName, MIME: m.MIME, AltText: m.AltText, Caption: m.Caption}
		r = core.RemoteMedia{ID: f.nextID, SourceURL: f.media[f.nextID].SourceURL, Slug: slug}
		return nil
	})
	return r, err
}

func (f *fakeWP) FindMediaBySlug(ctx context.Context, c core.Credentials, slug string) (r core.RemoteMedia, err error) {
	err = f.call(ctx, "FindMediaBySlug", c, func(*fakeUser) error {
		for _, m := range f.media {
			if m.Slug == slug {
				r = core.RemoteMedia{ID: m.ID, SourceURL: m.SourceURL, Slug: m.Slug}
				return nil
			}
		}
		return core.ErrNotFound
	})
	return r, err
}

func (f *fakeWP) GetMedia(ctx context.Context, c core.Credentials, id int64) (r core.RemoteMedia, err error) {
	err = f.call(ctx, "GetMedia", c, func(*fakeUser) error {
		if m := f.media[id]; m != nil {
			r = *m
			return nil
		}
		return apiErr(404, "rest_post_invalid_id")
	})
	return r, err
}

func (f *fakeWP) ListMedia(ctx context.Context, c core.Credentials, search string, page, perPage int) (out []core.RemoteMedia, total int, err error) {
	err = f.call(ctx, "ListMedia", c, func(*fakeUser) error {
		var all []core.RemoteMedia
		for _, m := range f.media {
			if strings.Contains(m.AltText+m.FileName, search) {
				all = append(all, *m)
			}
		}
		slices.SortFunc(all, func(a, b core.RemoteMedia) int { return int(b.ID - a.ID) })
		total = len(all)
		out = all[min((page-1)*perPage, total):min(page*perPage, total)]
		return nil
	})
	return out, total, err
}

func (f *fakeWP) UserNames(ctx context.Context, c core.Credentials, ids []int64) (out map[int64]string, err error) {
	err = f.call(ctx, "UserNames", c, func(*fakeUser) error {
		out = map[int64]string{}
		for _, u := range f.users {
			if slices.Contains(ids, u.id) {
				out[u.id] = u.name
			}
		}
		return nil
	})
	return out, err
}

func (f *fakeWP) ListTerms(ctx context.Context, c core.Credentials, taxonomy string) (out []core.Term, err error) {
	err = f.call(ctx, "ListTerms", c, func(*fakeUser) error {
		m := f.tags
		if taxonomy == "category" {
			m = f.cats
		}
		for id, name := range m {
			out = append(out, core.Term{WPID: id, Taxonomy: taxonomy, Name: name, Slug: slugify(name)})
		}
		return nil
	})
	return out, err
}

func (f *fakeWP) TopTags(ctx context.Context, c core.Credentials, limit int) (out []core.Term, total int, err error) {
	err = f.call(ctx, "TopTags", c, func(*fakeUser) error {
		for id, name := range f.tags {
			out = append(out, core.Term{WPID: id, Taxonomy: "post_tag", Name: name, Slug: slugify(name)})
		}
		slices.SortFunc(out, func(a, b core.Term) int { return int(a.WPID - b.WPID) })
		total = len(out)
		out = out[:min(limit, len(out))]
		return nil
	})
	return out, total, err
}

func (f *fakeWP) TagsByID(ctx context.Context, c core.Credentials, ids []int64) (out []core.Term, err error) {
	err = f.call(ctx, "TagsByID", c, func(*fakeUser) error {
		for _, id := range ids {
			if name, ok := f.tags[id]; ok {
				out = append(out, core.Term{WPID: id, Taxonomy: "post_tag", Name: name, Slug: slugify(name)})
			}
		}
		return nil
	})
	return out, err
}

func (f *fakeWP) EnsureTag(ctx context.Context, c core.Credentials, name string) (id int64, err error) {
	err = f.call(ctx, "EnsureTag", c, func(*fakeUser) error {
		for tid, n := range f.tags {
			if strings.EqualFold(n, name) {
				id = tid
				return nil
			}
		}
		f.nextID++
		id = f.nextID
		f.tags[id] = name
		return nil
	})
	return id, err
}

func (f *fakeWP) ClockOffset(string) (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.offset - f.localSkew, true
}

var errUnused = errors.New("not used by the sync engine")

func (f *fakeWP) Check(context.Context, string) (core.SiteCheck, error) {
	return core.SiteCheck{}, errUnused
}
func (f *fakeWP) AuthorizeURL(core.SiteCheck, string, string, string) (string, error) {
	return "", errUnused
}
func (f *fakeWP) CodeSite(string) (string, bool) { return "", false }
func (f *fakeWP) Pair(context.Context, string, string) (core.SiteCheck, core.Credentials, error) {
	return core.SiteCheck{}, core.Credentials{}, errUnused
}
func (f *fakeWP) SiteInfo(context.Context, core.Credentials) (core.SiteCheck, error) {
	return core.SiteCheck{}, errUnused
}
func (f *fakeWP) TestConnection(context.Context, core.Credentials) ([]core.ConnectionCheck, error) {
	return nil, errUnused
}
func (f *fakeWP) ApprovalBlocked(context.Context, string, string) bool          { return false }
func (f *fakeWP) SiteVersion(context.Context, core.Credentials) (string, error) { return "", errUnused }
func (f *fakeWP) RevokeSelf(context.Context, core.Credentials) error            { return errUnused }

// Helpers for tests: another writer, and inspection.

// edit changes a post as another person on the site would.
func (f *fakeWP) edit(id int64, change func(p *core.RemotePost)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.posts[id]
	change(&p.RemotePost)
	p.Modified = f.now()
}

func (f *fakeWP) post(id int64) core.RemotePost {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.posts[id] == nil {
		return core.RemotePost{}
	}
	return f.visible(nil, f.posts[id])
}

// live returns the posts that are not in the trash.
func (f *fakeWP) live() []core.RemotePost {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []core.RemotePost
	for _, p := range f.posts {
		if p.Status != core.StatusTrash {
			out = append(out, f.visible(nil, p))
		}
	}
	slices.SortFunc(out, func(a, b core.RemotePost) int { return int(a.ID - b.ID) })
	return out
}

func (f *fakeWP) mediaCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.media)
}

func (f *fakeWP) setFault(fn func(string) fault, kill func()) {
	f.mu.Lock()
	f.fault, f.kill = fn, kill
	f.mu.Unlock()
}

func (f *fakeWP) setDown(down bool) {
	f.mu.Lock()
	f.down = down
	f.mu.Unlock()
}

func (f *fakeWP) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeWP) allPosts() []core.RemotePost {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []core.RemotePost
	for _, p := range f.posts {
		out = append(out, f.visible(nil, p))
	}
	return out
}
