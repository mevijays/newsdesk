package review

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"newsdesk/internal/core"
)

const (
	every         = 5 * time.Minute  // all profiles
	fetchGap      = 30 * time.Second // between fetches asked for by Refresh
	overlap       = 10 * time.Minute // of the cursor, for notes stored within the same second or late
	skew          = time.Hour        // allowed between this computer's clock and the site's
	recheckPlugin = 6 * time.Hour    // a site without the companion is asked again after this
	retryRefused  = time.Hour        // a note the site refused is sent again after this
	cursorKind    = "notes_cursor"
)

// site is what the loop remembers about one profile. Guarded by Service.mu.
type site struct {
	wanted    bool // Refresh asked for a round
	running   bool
	fetchedAt time.Time
	noPlugin  time.Time           // when the site last said it has no companion
	lastErr   string              // logged already
	refused   map[int64]time.Time // note ID -> next attempt, after the site refused it
	warned    map[int64]bool      // notes whose refusal is logged already
}

func (s *Service) siteLocked(id string) *site {
	st := s.sites[id]
	if st == nil {
		st = &site{refused: map[int64]time.Time{}, warned: map[int64]bool{}}
		s.sites[id] = st
	}
	return st
}

// Refresh implements core.Reviews.
func (s *Service) Refresh(profileID string) {
	s.mu.Lock()
	s.siteLocked(profileID).wanted = true
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run implements core.Reviews. It returns when ctx ends and running rounds have stopped.
func (s *Service) Run(ctx context.Context) {
	var working sync.WaitGroup
	defer working.Wait()
	tick := time.NewTicker(every)
	defer tick.Stop()
	s.rounds(ctx, &working, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.rounds(ctx, &working, true)
		case <-s.wake:
			s.rounds(ctx, &working, false)
		}
	}
}

// rounds starts a round for every connected profile, or for those that asked.
func (s *Service) rounds(ctx context.Context, working *sync.WaitGroup, all bool) {
	profiles, err := s.store.ListProfiles(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("list profiles", "err", err)
		}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range profiles {
		st := s.siteLocked(p.ID)
		if p.Status != core.ProfileConnected || st.running || !all && !st.wanted {
			continue
		}
		fetch := all || s.now().Sub(st.fetchedAt) >= fetchGap
		st.running, st.wanted = true, false
		working.Go(func() {
			s.round(ctx, p.ID, fetch)
			s.mu.Lock()
			st.running = false
			again := st.wanted
			s.mu.Unlock()
			if again {
				s.Refresh(p.ID) // asked for while this round ran
			}
		})
	}
}

// round fetches new notes from the site and sends the unsent ones.
func (s *Service) round(ctx context.Context, profileID string, fetch bool) {
	prof, cred, err := s.account(ctx, profileID)
	if err != nil {
		return // the sync engine tells the user about sign-in problems
	}
	s.mu.Lock()
	st := s.siteLocked(profileID)
	skip := !prof.HasCompanion && !st.noPlugin.IsZero() && s.now().Sub(st.noPlugin) < recheckPlugin
	s.mu.Unlock()
	if skip {
		return
	}
	changed := 0
	if fetch {
		n, err := s.fetch(ctx, prof, cred)
		if s.outcome(ctx, &prof, err, true) {
			return
		}
		changed += n
		s.mu.Lock()
		st.fetchedAt = s.now()
		s.mu.Unlock()
	}
	n, called, err := s.send(ctx, prof, cred)
	if changed+n > 0 {
		s.sync.Changed(profileID)
	}
	s.outcome(ctx, &prof, err, called)
}

// outcome learns from a round whether the site has the companion, when the
// round asked it, and reports whether the round must stop.
func (s *Service) outcome(ctx context.Context, prof *core.Profile, err error, asked bool) bool {
	switch {
	case err == nil:
		if asked {
			s.hasPlugin(ctx, prof, true)
			s.mu.Lock()
			s.siteLocked(prof.ID).lastErr = ""
			s.mu.Unlock()
		}
		return false
	case noPlugin(err):
		s.mu.Lock()
		s.siteLocked(prof.ID).noPlugin = s.now()
		s.mu.Unlock()
		s.hasPlugin(ctx, prof, false)
	case errors.Is(err, core.ErrOffline) || ctx.Err() != nil:
	default:
		s.mu.Lock()
		st := s.siteLocked(prof.ID)
		repeat := st.lastErr == err.Error()
		st.lastErr = err.Error()
		s.mu.Unlock()
		if !repeat {
			s.log.Warn("review notes not exchanged", "profile", prof.ID, "err", err)
		}
	}
	return true
}

// hasPlugin keeps the profile's companion flag true to what the site answered,
// so that the UI says when notes cannot reach other people.
func (s *Service) hasPlugin(ctx context.Context, prof *core.Profile, has bool) {
	if prof.HasCompanion == has {
		return
	}
	if has {
		s.mu.Lock()
		s.siteLocked(prof.ID).noPlugin = time.Time{}
		s.mu.Unlock()
	}
	if _, err := s.store.PatchProfile(ctx, prof.ID, func(p *core.Profile) error {
		p.HasCompanion = has
		return nil
	}); err != nil && ctx.Err() == nil {
		s.log.Warn("profile not updated", "profile", prof.ID, "err", err)
	}
	prof.HasCompanion = has
	s.sync.Changed(prof.ID)
}

func noPlugin(err error) bool {
	if ie, ok := errors.AsType[*core.IssueError](err); ok && ie.Issue.Code == core.IssueNoCompanion {
		return true
	}
	return errors.Is(err, errors.ErrUnsupported)
}

type cursor struct {
	Since time.Time `json:"since"`
}

// firstFetch is how far back a profile's first fetch reaches. Older notes
// belong to stories long finished.
const firstFetch = 30 * 24 * time.Hour

// notePager is wp.Client's paged listing. Without it, the one ListNotes call
// reads every page at once.
type notePager interface {
	ListNotesPage(ctx context.Context, c core.Credentials, since time.Time, cursor string, perPage int) ([]core.RemoteNote, string, error)
}

// fetch merges the site's notes changed since the last fetch, page by page, and
// returns how many are new here. The cursor moves only once every page is in,
// so a fetch cut short starts again from the same time.
func (s *Service) fetch(ctx context.Context, prof core.Profile, cred core.Credentials) (int, error) {
	var c cursor
	if snap, err := s.store.GetSnapshot(ctx, prof.ID, cursorKind); err == nil {
		_ = json.Unmarshal(snap.Data, &c)
	} else if !errors.Is(err, core.ErrNotFound) {
		return 0, err
	}
	since := s.now().Add(-firstFetch)
	if !c.Since.IsZero() {
		since = c.Since.Add(-overlap)
	}
	added, newest := 0, c.Since
	err := s.eachPage(ctx, cred, since, func(remote []core.RemoteNote) error {
		if err := s.claim(ctx, prof.ID, remote); err != nil {
			return err
		}
		n, err := s.store.MergeRemoteNotes(ctx, prof.ID, remote)
		added += n
		for _, r := range remote {
			if r.Date.After(newest) {
				newest = r.Date
			}
		}
		return err
	})
	if err != nil {
		return added, err
	}
	if newest.After(c.Since) {
		data, _ := json.Marshal(cursor{Since: newest.UTC()})
		if err := s.store.SaveSnapshot(ctx, prof.ID, core.Snapshot{Kind: cursorKind, Data: data, TakenAt: s.now()}); err != nil {
			return added, err
		}
	}
	return added, nil
}

// maxPages bounds one fetch: 100 stories a page.
const maxPages = 10_000

func (s *Service) eachPage(ctx context.Context, cred core.Credentials, since time.Time, merge func([]core.RemoteNote) error) error {
	pager, ok := s.wp.(notePager)
	if !ok {
		remote, err := s.wp.ListNotes(ctx, cred, since)
		if err != nil {
			return err
		}
		return merge(remote)
	}
	next := ""
	for range maxPages {
		remote, after, err := pager.ListNotesPage(ctx, cred, since, next, 0)
		if err != nil {
			return err
		}
		if err := merge(remote); err != nil {
			return err
		}
		if after == "" {
			return nil
		}
		next = after
	}
	return errors.New("the site keeps sending more pages of notes")
}

// claim marks unsent notes that the site has already, because the answer to
// sending them was lost, so that they are neither sent again nor shown twice.
func (s *Service) claim(ctx context.Context, profileID string, remote []core.RemoteNote) error {
	if len(remote) == 0 {
		return nil
	}
	unsent, err := s.store.UnsentReviewNotes(ctx, profileID)
	if err != nil || len(unsent) == 0 {
		return err
	}
	wpIDs := map[string]int64{}
	known := map[string]map[int64]bool{} // post -> remote IDs here
	taken := map[int64]bool{}
	for _, u := range unsent {
		if _, ok := wpIDs[u.PostID]; !ok {
			p, err := s.store.GetPost(ctx, u.PostID)
			if err != nil {
				return err
			}
			wpIDs[u.PostID] = p.WPID
			notes, err := s.store.ListReviewNotes(ctx, u.PostID)
			if err != nil {
				return err
			}
			known[u.PostID] = map[int64]bool{}
			for _, n := range notes {
				known[u.PostID][n.RemoteID] = true
			}
		}
		for _, r := range remote {
			if taken[r.ID] || known[u.PostID][r.ID] || r.PostID != wpIDs[u.PostID] || r.AuthorID != u.AuthorID ||
				r.Kind != u.Kind || strings.TrimSpace(r.Body) != u.Body || r.Date.Before(u.CreatedAt.Add(-skew)) {
				continue
			}
			if err := s.store.MarkReviewNoteSent(ctx, u.ID, r.ID); err != nil {
				return err
			}
			taken[r.ID] = true
			break
		}
	}
	return nil
}

// send sends the unsent notes of stories that are on the site, oldest first,
// and returns how many went and whether the site was asked. A note the site
// refuses waits an hour; the others still go.
func (s *Service) send(ctx context.Context, prof core.Profile, cred core.Credentials) (sent int, asked bool, err error) {
	unsent, err := s.store.UnsentReviewNotes(ctx, prof.ID)
	if err != nil {
		return 0, false, err
	}
	for _, n := range unsent {
		s.mu.Lock()
		st := s.siteLocked(prof.ID)
		wait := s.now().Before(st.refused[n.ID])
		s.mu.Unlock()
		if wait {
			continue
		}
		post, err := s.store.GetPost(ctx, n.PostID)
		if err != nil {
			return sent, asked, err
		}
		if post.WPID == 0 {
			continue // goes once the story is on the site
		}
		asked = true
		r, err := s.wp.AddNote(ctx, cred, post.WPID, n.Kind, n.Body)
		if noPlugin(err) || errors.Is(err, core.ErrOffline) || ctx.Err() != nil {
			return sent, asked, err
		}
		if err != nil {
			s.mu.Lock()
			st.refused[n.ID] = s.now().Add(retryRefused)
			first := !st.warned[n.ID]
			st.warned[n.ID] = true
			s.mu.Unlock()
			if first {
				s.log.Warn("review note refused by the site", "profile", prof.ID, "post", n.PostID, "note", n.ID, "err", err)
			}
			continue
		}
		if err := s.store.MarkReviewNoteSent(ctx, n.ID, r.ID); err != nil {
			return sent, asked, err
		}
		sent++
	}
	return sent, asked, nil
}
