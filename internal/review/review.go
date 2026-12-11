// Package review runs approval: a reviewer approves or returns a story that is
// waiting for review, and reviewer and writer exchange notes about it. Deciding
// goes through the sync engine, so it is queued offline and WordPress still
// checks the account's capabilities. Notes travel through the NewsDesk companion
// plugin; without it they stay on this computer.
package review

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"newsdesk/internal/core"
)

var _ core.Reviews = (*Service)(nil)

// Deps are the service's collaborators. Log and Now are optional.
type Deps struct {
	Store     core.Store
	Secrets   core.Secrets
	WordPress core.WordPress
	Sync      core.Syncer
	Log       *slog.Logger
	Now       func() time.Time
}

// Service implements core.Reviews. Call Run to send and fetch notes.
type Service struct {
	store   core.Store
	secrets core.Secrets
	wp      core.WordPress
	sync    core.Syncer
	log     *slog.Logger
	clock   func() time.Time

	wake chan struct{}
	mu   sync.Mutex // guards sites
	// sites holds what the loop remembers per profile.
	sites map[string]*site
}

// MaxNote is the longest note, in characters, as the companion plugin takes them.
const MaxNote = 2000

// New returns the service. Notes move only while Run runs.
func New(d Deps) *Service {
	s := &Service{store: d.Store, secrets: d.Secrets, wp: d.WordPress, sync: d.Sync, log: d.Log, clock: d.Now,
		wake: make(chan struct{}, 1), sites: map[string]*site{}}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.clock == nil {
		s.clock = time.Now
	}
	return s
}

func (s *Service) now() time.Time { return s.clock().UTC().Round(0) }

// Decide implements core.Reviews.
func (s *Service) Decide(ctx context.Context, postID string, d core.ReviewDecision) (core.Post, error) {
	post, err := s.store.GetPost(ctx, postID)
	if err != nil {
		return post, err
	}
	prof, err := s.store.GetProfile(ctx, post.ProfileID)
	if err != nil {
		return post, err
	}
	body := strings.TrimSpace(d.Note)
	req := core.SubmitRequest{Revision: d.Revision, Status: core.StatusDraft}
	kind := core.NoteReturned
	if d.Approve {
		if d.Status != core.StatusPublish && d.Status != core.StatusFuture || (d.Status == core.StatusFuture) != (d.ScheduledAt != nil) {
			return post, refuse(issueBadDecision())
		}
		req.Status, req.ScheduledAt, kind = d.Status, d.ScheduledAt, core.NoteApproved
	} else if body == "" {
		return post, refuse(issueNoteNeeded())
	}
	if utf8.RuneCountInString(body) > MaxNote {
		return post, refuse(issueNoteTooLong())
	}
	if err := mayReview(prof, post); err != nil {
		return post, err
	}
	if post.WPID == 0 || post.Status != core.StatusPending || post.RemoteStatus != core.StatusPending {
		return post, refuse(issueNotWaiting(post))
	}
	if post.Revision != d.Revision {
		return post, core.ErrStale
	}
	out, err := s.sync.Submit(ctx, postID, req)
	if err != nil {
		return out, err
	}
	s.log.Info("story reviewed", "profile", prof.ID, "post", postID, "decision", kind, "status", req.Status)
	// An approval without words needs no note: the writer sees the story go live.
	// The decision stands even if its note cannot be kept: the story is queued already.
	if body != "" {
		if _, err := s.store.AddReviewNote(ctx, core.ReviewNote{PostID: postID, AuthorID: prof.User.ID, AuthorName: displayName(prof),
			Kind: kind, Body: body, CreatedAt: s.now()}); err != nil {
			s.log.Error("review note not stored", "post", postID, "err", err)
		} else {
			s.Refresh(prof.ID)
		}
	}
	return out, nil
}

// mayReview checks what WordPress would refuse anyway, so that the reviewer
// learns it now and not after going online. Unknown capabilities: WordPress decides.
func mayReview(prof core.Profile, post core.Post) error {
	caps := prof.User.Capabilities
	if len(caps) == 0 {
		return nil
	}
	if !caps["publish_posts"] {
		return refuse(issueCannotReview())
	}
	if post.AuthorID != 0 && post.AuthorID != prof.User.ID && !caps["edit_others_posts"] {
		return refuse(issueNotYours())
	}
	return nil
}

// Notes implements core.Reviews.
func (s *Service) Notes(ctx context.Context, postID string) ([]core.ReviewNote, error) {
	if _, err := s.store.GetPost(ctx, postID); err != nil {
		return nil, err
	}
	notes, err := s.store.ListReviewNotes(ctx, postID)
	if notes == nil {
		notes = []core.ReviewNote{}
	}
	return notes, err
}

// AddNote implements core.Reviews.
func (s *Service) AddNote(ctx context.Context, postID, body string) (core.ReviewNote, error) {
	body = strings.TrimSpace(body)
	switch {
	case body == "":
		return core.ReviewNote{}, refuse(issueEmptyNote())
	case utf8.RuneCountInString(body) > MaxNote:
		return core.ReviewNote{}, refuse(issueNoteTooLong())
	}
	post, err := s.store.GetPost(ctx, postID)
	if err != nil {
		return core.ReviewNote{}, err
	}
	prof, err := s.store.GetProfile(ctx, post.ProfileID)
	if err != nil {
		return core.ReviewNote{}, err
	}
	n, err := s.store.AddReviewNote(ctx, core.ReviewNote{PostID: postID, AuthorID: prof.User.ID, AuthorName: displayName(prof),
		Kind: core.NoteNote, Body: body, CreatedAt: s.now()})
	if err == nil {
		s.Refresh(prof.ID)
	}
	return n, err
}

// Revisions implements core.Reviews.
func (s *Service) Revisions(ctx context.Context, postID string) ([]core.RemoteRevision, error) {
	post, err := s.store.GetPost(ctx, postID)
	if err != nil {
		return nil, err
	}
	if post.WPID == 0 {
		return nil, refuse(issueNotOnSite())
	}
	_, cred, err := s.account(ctx, post.ProfileID)
	if err != nil {
		return nil, err
	}
	revs, err := s.wp.ListRevisions(ctx, cred, post.WPID)
	if revs == nil && err == nil {
		revs = []core.RemoteRevision{}
	}
	return revs, err
}

// account returns the profile and its credentials.
func (s *Service) account(ctx context.Context, profileID string) (core.Profile, core.Credentials, error) {
	p, err := s.store.GetProfile(ctx, profileID)
	if err != nil {
		return p, core.Credentials{}, err
	}
	if p.Status != core.ProfileConnected {
		return p, core.Credentials{}, refuse(issueReconnect())
	}
	password, err := s.secrets.Get(ctx, core.ProfileSecret(p.ID))
	if errors.Is(err, core.ErrNotFound) {
		return p, core.Credentials{}, &core.IssueError{Issue: issueReconnect(), Err: err}
	}
	if err != nil {
		return p, core.Credentials{}, err
	}
	return p, core.Credentials{RestURL: p.RestURL, Username: p.User.Username, AppPassword: password}, nil
}

func displayName(p core.Profile) string {
	if p.User.DisplayName != "" {
		return p.User.DisplayName
	}
	return p.User.Username
}
