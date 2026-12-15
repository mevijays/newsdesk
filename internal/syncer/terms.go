package syncer

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"newsdesk/internal/core"
)

// termCache keeps the site's categories and tags in memory, filled from the
// store and refreshed from the site. A site can have tens of thousands of tags,
// so only the most used ones are fetched every few hours, and others by ID
// when a story from the site has them.
type termCache struct {
	mu       sync.Mutex
	loaded   bool
	cats     map[int64]bool
	tags     []core.Term
	tagName  map[int64]string
	tagID    map[string]int64 // exact and lower-case names
	tagsAt   time.Time        // last fetched from the site; zero when only from the store
	catsSeen time.Time
}

const (
	tagsEvery = 6 * time.Hour
	topTags   = 1000 // all tags of most sites; ten requests on large ones
)

var errUnknownTag = errors.New("a tag of the post is not known here")

func (t *termCache) load(ctx context.Context, st core.Store, profileID string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.loaded {
		return nil
	}
	cats, err := st.ListTerms(ctx, profileID, "category")
	if err != nil {
		return err
	}
	tags, err := st.ListTerms(ctx, profileID, "post_tag")
	if err != nil {
		return err
	}
	t.setCats(cats)
	t.setTags(tags)
	t.loaded = true
	return nil
}

func (t *termCache) setCats(cats []core.Term) {
	t.cats = map[int64]bool{}
	for _, c := range cats {
		t.cats[c.WPID] = true
	}
}

func (t *termCache) setTags(tags []core.Term) {
	t.tags, t.tagName, t.tagID = tags, map[int64]string{}, map[string]int64{}
	for _, tag := range tags {
		t.addLocked(tag.WPID, tag.Name)
	}
}

func (t *termCache) addLocked(id int64, name string) {
	t.tagName[id] = name
	t.tagID[name] = id
	if _, ok := t.tagID[strings.ToLower(name)]; !ok {
		t.tagID[strings.ToLower(name)] = id
	}
}

// ids returns the tag IDs for names; unknown names get -1, which never matches.
func (t *termCache) ids(names []string) []int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []int64{}
	for _, n := range names {
		id, ok := t.tagID[n]
		if !ok {
			id, ok = t.tagID[strings.ToLower(n)]
		}
		if !ok {
			id = -1
		}
		if !slices.Contains(out, id) || id == -1 {
			out = append(out, id)
		}
	}
	return out
}

// names returns the names of tag IDs, or false when one is unknown.
func (t *termCache) names(ids []int64) ([]string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []string{}
	for _, id := range ids {
		n, ok := t.tagName[id]
		if !ok {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

func (t *termCache) knowsTags(ids []int64) bool {
	_, ok := t.names(ids)
	return ok
}

func (t *termCache) hasCategory(id int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.cats[id]
}

// refreshTerms reads categories, and tags when they are old or force is set.
func (e *Engine) refreshTerms(ctx context.Context, s *site, cred core.Credentials, forceTags bool) error {
	if err := s.terms.load(ctx, e.store, s.id); err != nil {
		return err
	}
	cats, err := e.wp.ListTerms(ctx, cred, "category")
	e.note(s, err)
	if err != nil {
		return err
	}
	if err := e.store.ReplaceTerms(ctx, s.id, "category", cats); err != nil {
		return err
	}
	s.terms.mu.Lock()
	s.terms.setCats(cats)
	stale := forceTags || e.now().Sub(s.terms.tagsAt) >= tagsEvery
	s.terms.mu.Unlock()
	if !stale {
		return nil
	}
	tags, total, err := e.wp.TopTags(ctx, cred, topTags)
	e.note(s, err)
	if err != nil {
		return err
	}
	if total <= len(tags) { // the whole list: tags deleted on the site go too
		if err := e.store.ReplaceTerms(ctx, s.id, "post_tag", tags); err != nil {
			return err
		}
		s.terms.mu.Lock()
		s.terms.setTags(tags)
		s.terms.mu.Unlock()
	} else if err := e.rememberTags(ctx, s, tags); err != nil {
		return err
	}
	s.terms.mu.Lock()
	s.terms.tagsAt = e.now()
	s.terms.mu.Unlock()
	e.bump(s.id)
	return nil
}

// learnTags looks up the tags of stories from the site that are not known here.
func (e *Engine) learnTags(ctx context.Context, s *site, cred core.Credentials, ids []int64) error {
	var unknown []int64
	for _, id := range ids {
		if !s.terms.knowsTags([]int64{id}) && !slices.Contains(unknown, id) {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	tags, err := e.wp.TagsByID(ctx, cred, unknown)
	e.note(s, err)
	if err != nil {
		return err
	}
	return e.rememberTags(ctx, s, tags)
}

// tagIDs returns the IDs of the named tags, creating missing ones on the site.
func (e *Engine) tagIDs(ctx context.Context, s *site, cred core.Credentials, names []string) ([]int64, error) {
	if err := s.terms.load(ctx, e.store, s.id); err != nil {
		return nil, err
	}
	out := []int64{}
	for i, id := range s.terms.ids(names) {
		if id == -1 {
			var err error
			id, err = e.wp.EnsureTag(ctx, cred, names[i])
			e.note(s, err)
			if err != nil {
				return nil, err
			}
			if err := e.rememberTag(ctx, s, id, names[i]); err != nil {
				return nil, err
			}
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (e *Engine) rememberTag(ctx context.Context, s *site, id int64, name string) error {
	return e.rememberTags(ctx, s, []core.Term{{WPID: id, Taxonomy: "post_tag", Name: name}})
}

// rememberTags adds tags to those known here, replacing known ones by ID.
func (e *Engine) rememberTags(ctx context.Context, s *site, add []core.Term) error {
	if len(add) == 0 {
		return nil
	}
	s.terms.mu.Lock()
	for _, t := range add {
		if i := slices.IndexFunc(s.terms.tags, func(k core.Term) bool { return k.WPID == t.WPID }); i >= 0 {
			s.terms.tags[i] = t
		} else {
			s.terms.tags = append(s.terms.tags, t)
		}
	}
	s.terms.setTags(s.terms.tags)
	tags := slices.Clone(s.terms.tags)
	s.terms.mu.Unlock()
	defer e.bump(s.id)
	return e.store.ReplaceTerms(ctx, s.id, "post_tag", tags)
}

// checkCategories refuses categories the site no longer has. WordPress would
// drop them without a word.
func (e *Engine) checkCategories(ctx context.Context, s *site, cred core.Credentials, ids []int64) error {
	if err := s.terms.load(ctx, e.store, s.id); err != nil {
		return err
	}
	known := func() bool {
		return !slices.ContainsFunc(ids, func(id int64) bool { return !s.terms.hasCategory(id) })
	}
	if known() {
		return nil
	}
	if err := e.refreshTerms(ctx, s, cred, false); err != nil {
		return err
	}
	if !known() {
		return refuse(issueCategoryGone())
	}
	return nil
}
