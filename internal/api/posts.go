package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"hash/maphash"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"newsdesk/internal/core"
)

const (
	maxTitle   = 1000
	maxExcerpt = 10000
	maxTerms   = 100
	maxMeta    = 64 << 10
)

// postFields are the user's fields of a story; nil means not sent.
type postFields struct {
	Title           *string         `json:"title"`
	Content         *string         `json:"content"`
	Excerpt         *string         `json:"excerpt"`
	Slug            *string         `json:"slug"`
	FeaturedMediaID *string         `json:"featuredMediaId"`
	Categories      *[]int64        `json:"categories"`
	Tags            *[]string       `json:"tags"`
	Format          *string         `json:"format"`
	Sticky          *bool           `json:"sticky"`
	Meta            json.RawMessage `json:"meta"`
}

var postFormats = []string{"standard", "aside", "chat", "gallery", "link", "image", "quote", "status", "video", "audio"}

// check validates and normalises the fields.
func (f *postFields) check() error {
	if f.Title != nil && utf8.RuneCountInString(*f.Title) > maxTitle {
		return invalid("The headline can have at most 1000 characters.")
	}
	if f.Excerpt != nil && utf8.RuneCountInString(*f.Excerpt) > maxExcerpt {
		return invalid("The summary can have at most 10000 characters.")
	}
	if f.Slug != nil {
		*f.Slug = strings.TrimSpace(*f.Slug)
		if utf8.RuneCountInString(*f.Slug) > 200 {
			return invalid("The web address name can have at most 200 characters.")
		}
		if strings.ContainsFunc(*f.Slug, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("/?#", r) }) {
			return invalid("The web address name cannot contain spaces, /, ? or #. Use - between words.")
		}
	}
	if f.FeaturedMediaID != nil && len(*f.FeaturedMediaID) > 64 {
		return invalid("The featured image is not in this site's picture library.")
	}
	if f.Categories != nil {
		var out []int64
		for _, c := range *f.Categories {
			if c <= 0 {
				return invalid("A category is not valid.")
			}
			if !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
		if len(out) > maxTerms {
			return invalid("A story can have at most 100 categories.")
		}
		*f.Categories = append([]int64{}, out...)
	}
	if f.Tags != nil {
		out := []string{}
		for _, t := range *f.Tags {
			t = strings.Join(strings.Fields(t), " ")
			if utf8.RuneCountInString(t) > 200 {
				return invalid("A tag can have at most 200 characters.")
			}
			if t != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, t) }) {
				out = append(out, t)
			}
		}
		if len(out) > maxTerms {
			return invalid("A story can have at most 100 tags.")
		}
		*f.Tags = out
	}
	if f.Format != nil && !slices.Contains(postFormats, *f.Format) {
		return invalid("The format must be one of " + strings.Join(postFormats, ", ") + ".")
	}
	if len(f.Meta) > 0 && string(f.Meta) != "null" {
		var b bytes.Buffer
		if json.Compact(&b, f.Meta) != nil || b.Len() > maxMeta || b.Bytes()[0] != '{' {
			return invalid("The extra fields must be a JSON object of at most 64 KB.")
		}
		f.Meta = b.Bytes()
	} else {
		f.Meta = nil
	}
	return nil
}

func (f *postFields) apply(p *core.Post) {
	set(&p.Title, f.Title)
	set(&p.Content, f.Content)
	set(&p.Excerpt, f.Excerpt)
	set(&p.Slug, f.Slug)
	set(&p.FeaturedMediaID, f.FeaturedMediaID)
	set(&p.Categories, f.Categories)
	set(&p.Tags, f.Tags)
	set(&p.Format, f.Format)
	set(&p.Sticky, f.Sticky)
	if f.Meta != nil {
		p.Meta = f.Meta
	}
}

// featured returns the picture chosen as featured image, if one is. Callers hold
// s.pictures, so that it cannot be removed before the story is stored.
func (s *server) featured(ctx context.Context, f postFields) (core.Media, error) {
	if f.FeaturedMediaID == nil || *f.FeaturedMediaID == "" {
		return core.Media{}, nil
	}
	m, err := s.Store.GetMedia(ctx, *f.FeaturedMediaID)
	if isNotFound(err) {
		return m, errNotOwnPicture
	}
	return m, err
}

func isNotFound(err error) bool { return errors.Is(err, core.ErrNotFound) }

var errNotOwnPicture = invalid("The featured image is not in this site's picture library.")

// normalPost replaces nil collections, which the UI does not expect as null.
func normalPost(p core.Post) core.Post {
	if p.Categories == nil {
		p.Categories = []int64{}
	}
	if p.Tags == nil {
		p.Tags = []string{}
	}
	if len(p.Meta) == 0 || string(p.Meta) == "null" {
		p.Meta = json.RawMessage("{}")
	}
	return p
}

func normalRemote(p *core.RemotePost) *core.RemotePost {
	if p != nil {
		c := *p
		if c.Categories == nil {
			c.Categories = []int64{}
		}
		if c.Tags == nil {
			c.Tags = []int64{}
		}
		p = &c
	}
	return p
}

func newID() string { return strings.ToLower(rand.Text()) }

func (s *server) profile(r *http.Request) (core.Profile, error) {
	return s.Store.GetProfile(r.Context(), r.PathValue("id"))
}

// story returns the lock of a story, see server.stories.
func (s *server) story(id string) *sync.RWMutex {
	return &s.stories[maphash.String(s.seed, id)%uint64(len(s.stories))]
}

var postStatuses = []string{core.StatusDraft, core.StatusPending, core.StatusFuture, core.StatusPublish, core.StatusPrivate, core.StatusTrash}
var syncStates = []string{core.SyncLocal, core.SyncDirty, core.SyncQueued, core.SyncSynced, core.SyncConflict, core.SyncError}

func (s *server) listPosts(w http.ResponseWriter, r *http.Request) error {
	q, err := query(r, "status*", "sync*", "author", "category", "search", "sort", "asc", "limit", "offset")
	if err != nil {
		return err
	}
	f := core.PostFilter{ProfileID: r.PathValue("id"), Statuses: q["status"], SyncStates: q["sync"], Sort: q.Get("sort")}
	for _, v := range f.Statuses {
		if !slices.Contains(postStatuses, v) {
			return invalid("The status must be one of " + strings.Join(postStatuses, ", ") + ".")
		}
	}
	for _, v := range f.SyncStates {
		if !slices.Contains(syncStates, v) {
			return invalid("The sync state must be one of " + strings.Join(syncStates, ", ") + ".")
		}
	}
	if f.Sort != "" && !slices.Contains([]string{"updated", "title", "scheduled", "published"}, f.Sort) {
		return invalid("Sort must be updated, title, scheduled or published.")
	}
	asc, err := number(q, "asc", 0, 1, 0)
	if err != nil {
		return err
	}
	f.Asc = asc == 1
	author, err := number(q, "author", 1, 1<<53, 0)
	if err != nil {
		return err
	}
	category, err := number(q, "category", 1, 1<<53, 0)
	if err != nil {
		return err
	}
	f.AuthorID, f.CategoryID = int64(author), int64(category)
	if f.Limit, err = number(q, "limit", 1, 200, 50); err != nil {
		return err
	}
	if f.Offset, err = number(q, "offset", 0, 1<<30, 0); err != nil {
		return err
	}
	if f.Search, err = search(q); err != nil {
		return err
	}
	if _, err := s.profile(r); err != nil {
		return err
	}
	page, err := s.Store.ListPosts(r.Context(), f)
	if err != nil {
		return err
	}
	items := make([]core.Post, 0, len(page.Items))
	for _, p := range page.Items {
		items = append(items, normalPost(p))
	}
	return writeJSON(w, http.StatusOK, core.PostPage{Items: items, Total: page.Total})
}

func (s *server) countPosts(w http.ResponseWriter, r *http.Request) error {
	if _, err := query(r); err != nil {
		return err
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	status, err := s.Store.CountPosts(r.Context(), p.ID)
	if err != nil {
		return err
	}
	syncs, err := s.Store.CountSyncStates(r.Context(), p.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]map[string]int{"status": status, "sync": syncs})
}

func (s *server) createPost(w http.ResponseWriter, r *http.Request) error {
	var in postFields
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	ctx := context.WithoutCancel(r.Context())
	profile, err := s.profile(r)
	if err != nil {
		return err
	}
	s.pictures.Lock()
	defer s.pictures.Unlock()
	if m, err := s.featured(ctx, in); err != nil {
		return err
	} else if m.ID != "" && m.ProfileID != profile.ID {
		return errNotOwnPicture
	}
	p := core.Post{ID: newID(), ProfileID: profile.ID, Status: core.StatusDraft, SyncState: core.SyncLocal, Format: "standard",
		AuthorID: profile.User.ID, AuthorName: authorName(profile), CreatedAt: s.Now().UTC()}
	in.apply(&p)
	p, err = s.Store.SavePost(ctx, p)
	if err != nil {
		return err
	}
	s.Sync.Changed(p.ProfileID)
	return writeJSON(w, http.StatusCreated, normalPost(p))
}

func authorName(p core.Profile) string {
	if p.User.DisplayName != "" {
		return p.User.DisplayName
	}
	return p.User.Username
}

func (s *server) getPost(w http.ResponseWriter, r *http.Request) error {
	p, err := s.Store.GetPost(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, normalPost(p))
}

// patchPost runs every second while the user types.
func (s *server) patchPost(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		postFields
		Revision *int64 `json:"revision"`
		Reason   string `json:"reason"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Revision == nil {
		return invalid("The revision is missing.")
	}
	if in.Reason == "" {
		in.Reason = "autosave"
	}
	if in.Reason != "autosave" && in.Reason != "manual" && in.Reason != "before_ai" {
		return invalid("The reason must be autosave, manual or before_ai.")
	}
	if err := in.check(); err != nil {
		return err
	}
	ctx := context.WithoutCancel(r.Context()) // a save that started must finish
	id := r.PathValue("id")
	lock := s.story(id)
	lock.RLock()
	defer lock.RUnlock()
	var picture core.Media
	if in.FeaturedMediaID != nil && *in.FeaturedMediaID != "" {
		s.pictures.Lock()
		defer s.pictures.Unlock()
		var err error
		if picture, err = s.featured(ctx, in.postFields); err != nil {
			return err
		}
	}
	var before core.Post
	p, err := s.Store.EditPost(ctx, id, *in.Revision, func(p *core.Post) error {
		before = *p
		if picture.ID != "" && picture.ProfileID != p.ProfileID {
			return errNotOwnPicture
		}
		in.apply(p)
		return nil
	})
	if err != nil {
		return err
	}
	if p.Revision != before.Revision {
		s.Sync.Changed(p.ProfileID)
	}
	if err := s.keepVersion(ctx, before, p, in.Reason); err != nil {
		s.Log.Error("history entry not kept", "err", err) // the story itself is saved
	}
	return writeJSON(w, http.StatusOK, normalPost(p))
}

// deletePost removes a trashed story from this computer for good.
func (s *server) deletePost(w http.ResponseWriter, r *http.Request) error {
	ctx := context.WithoutCancel(r.Context())
	id := r.PathValue("id")
	lock := s.story(id)
	lock.Lock()
	defer lock.Unlock()
	p, err := s.Store.GetPost(ctx, id)
	if err != nil {
		return err
	}
	// The store checks again in its transaction: the sync engine does not take
	// the story lock and may restore or queue the story meanwhile.
	switch err := s.Store.DeleteTrashedPost(ctx, id); {
	case errors.Is(err, core.ErrStale):
		return &apiError{http.StatusConflict, "stale", "Only a story in the trash can be removed for good.", nil}
	case errors.Is(err, core.ErrBusy):
		return &apiError{http.StatusConflict, "stale", "This story is still on its way to the site. Remove it once that is done.", nil}
	case err != nil:
		return err
	}
	s.Sync.Changed(p.ProfileID)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) duplicatePost(w http.ResponseWriter, r *http.Request) error {
	ctx := context.WithoutCancel(r.Context())
	from, err := s.Store.GetPost(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	profile, err := s.Store.GetProfile(ctx, from.ProfileID)
	if err != nil {
		return err
	}
	p := core.Post{ID: newID(), ProfileID: from.ProfileID, Title: copyTitle(from.Title), Content: from.Content, Excerpt: from.Excerpt,
		FeaturedMediaID: from.FeaturedMediaID, Categories: from.Categories, Tags: from.Tags, Format: from.Format, Meta: from.Meta,
		Status: core.StatusDraft, SyncState: core.SyncLocal, AuthorID: profile.User.ID, AuthorName: authorName(profile), CreatedAt: s.Now().UTC()}
	if p, err = s.Store.SavePost(ctx, p); err != nil {
		return err
	}
	s.Sync.Changed(p.ProfileID)
	return writeJSON(w, http.StatusCreated, normalPost(p))
}

var copySuffix = regexp.MustCompile(` \((copy|कॉपी)(?: ([0-9]{1,6}))?\)$`)

// copyTitle marks a copy in the language of the headline: "Title (copy)",
// then "Title (copy 2)" for a copy of the copy.
func copyTitle(title string) string {
	if strings.TrimSpace(title) == "" {
		return title
	}
	word, n := "copy", 1
	var hindi, latin int
	for _, r := range title {
		switch {
		case unicode.Is(unicode.Devanagari, r):
			hindi++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	if hindi > latin {
		word = "कॉपी"
	}
	if m := copySuffix.FindStringSubmatch(title); m != nil {
		title, word, n = strings.TrimSuffix(title, m[0]), m[1], 2
		if m[2] != "" {
			n, _ = strconv.Atoi(m[2])
			n++
		}
	}
	suffix := " (" + word + ")"
	if n > 1 {
		suffix = " (" + word + " " + strconv.Itoa(n) + ")"
	}
	if room := maxTitle - utf8.RuneCountInString(suffix); utf8.RuneCountInString(title) > room {
		title = string([]rune(title)[:room])
	}
	return title + suffix
}

// listVersions defaults to 100 entries, more than the engine keeps, so that a
// client that does not page sees the whole history.
func (s *server) listVersions(w http.ResponseWriter, r *http.Request) error {
	q, err := query(r, "limit", "offset")
	if err != nil {
		return err
	}
	limit, err := number(q, "limit", 1, 200, 100)
	if err != nil {
		return err
	}
	offset, err := number(q, "offset", 0, 1<<30, 0)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if _, err := s.Store.GetPost(r.Context(), id); err != nil {
		return err
	}
	vs, total, err := s.Store.ListPostVersionsPage(r.Context(), id, limit, offset)
	if err != nil {
		return err
	}
	if vs == nil {
		vs = []core.PostVersion{}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": vs, "total": total})
}

func (s *server) getVersion(w http.ResponseWriter, r *http.Request) error {
	n, err := pathID(r, "version")
	if err != nil {
		return err
	}
	v, err := s.Store.GetPostVersion(r.Context(), n)
	if err != nil {
		return err
	}
	if v.PostID != r.PathValue("id") {
		return core.ErrNotFound
	}
	return writeJSON(w, http.StatusOK, v)
}

func (s *server) listTerms(w http.ResponseWriter, r *http.Request) error {
	q, err := query(r, "taxonomy")
	if err != nil {
		return err
	}
	taxonomy := q.Get("taxonomy")
	if taxonomy != "category" && taxonomy != "post_tag" {
		return invalid("The taxonomy must be category or post_tag.")
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	terms, err := s.Store.ListTerms(r.Context(), p.ID, taxonomy)
	if err != nil {
		return err
	}
	if terms == nil {
		terms = []core.Term{}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": terms})
}
