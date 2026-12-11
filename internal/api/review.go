package api

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"newsdesk/internal/core"
)

// Approval and review notes, through core.Reviews. Without it the routes answer 404.

const maxNote = 2000 // characters; as review.MaxNote and the companion plugin

func (s *server) reviewPost(w http.ResponseWriter, r *http.Request) error {
	if s.Reviews == nil {
		return noRoute(w, r)
	}
	var in core.ReviewDecision
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case in.Revision <= 0:
		return invalid("The revision is missing.")
	case utf8.RuneCountInString(in.Note) > maxNote:
		return invalid("The note is too long. It can have up to 2,000 characters.")
	case !in.Approve && in.Note == "":
		return invalid("Write a note for the writer before returning the story.")
	case !in.Approve && (in.Status != "" || in.ScheduledAt != nil):
		return invalid("A returned story goes back as a draft; it has no status or time.")
	case in.Approve && in.Status != core.StatusPublish && in.Status != core.StatusFuture:
		return invalid("An approved story is published or scheduled.")
	case in.Status == core.StatusFuture && in.ScheduledAt == nil:
		return invalid("Choose when the story should appear.")
	case in.Status != core.StatusFuture && in.ScheduledAt != nil:
		return invalid("Only a scheduled story has a time. Choose schedule, or remove the time.")
	case in.ScheduledAt != nil && (in.ScheduledAt.Year() < 2000 || in.ScheduledAt.Year() > 9999):
		return invalid("The time is not valid.")
	}
	if in.ScheduledAt != nil {
		t := in.ScheduledAt.UTC()
		in.ScheduledAt = &t
	}
	return s.syncAction(w, r, func(ctx context.Context, id string) (core.Post, error) { return s.Reviews.Decide(ctx, id, in) })
}

// listNotes also asks for new notes from the site: the story or the queue is open.
func (s *server) listNotes(w http.ResponseWriter, r *http.Request) error {
	if s.Reviews == nil {
		return noRoute(w, r)
	}
	if _, err := query(r); err != nil {
		return err
	}
	p, err := s.Store.GetPost(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	notes, err := s.Reviews.Notes(r.Context(), p.ID)
	if err != nil {
		return err
	}
	s.Reviews.Refresh(p.ProfileID)
	return writeJSON(w, http.StatusOK, notes)
}

func (s *server) addNote(w http.ResponseWriter, r *http.Request) error {
	if s.Reviews == nil {
		return noRoute(w, r)
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Body = strings.TrimSpace(in.Body)
	switch {
	case in.Body == "":
		return invalid("The note is empty.")
	case utf8.RuneCountInString(in.Body) > maxNote:
		return invalid("The note is too long. It can have up to 2,000 characters.")
	}
	n, err := s.Reviews.AddNote(context.WithoutCancel(r.Context()), r.PathValue("id"), in.Body)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, n)
}

func (s *server) listRevisions(w http.ResponseWriter, r *http.Request) error {
	if s.Reviews == nil {
		return noRoute(w, r)
	}
	if _, err := query(r); err != nil {
		return err
	}
	revs, err := s.Reviews.Revisions(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, revs)
}
