package api

import (
	"errors"
	"net/http"
	"regexp"
	"time"

	"newsdesk/internal/core"
)

// The notice of a newer NewsDesk release (milestone 5). Without core.Updates,
// in builds that name no repository and in development builds, every route
// answers 404 and the page shows nothing.

// checkGap is the least time between two Check now presses.
const checkGap = time.Minute

var releaseVersion = regexp.MustCompile(`^v?[0-9]{1,9}\.[0-9]{1,9}(\.[0-9]{1,9})?$`)

func (s *server) getUpdates(w http.ResponseWriter, r *http.Request) error {
	if s.Updates == nil {
		return noRoute(w, r)
	}
	out, err := s.Updates.Status(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}

func (s *server) checkUpdates(w http.ResponseWriter, r *http.Request) error {
	if s.Updates == nil {
		return noRoute(w, r)
	}
	settings, err := s.Store.GetSettings(r.Context())
	if err != nil {
		return err
	}
	if !settings.CheckUpdates {
		return &apiError{http.StatusConflict, "updates_off", "Checking for new versions is turned off. Turn it on first.", nil}
	}
	now := s.Now()
	s.mu.Lock()
	tooSoon := !s.updateCheckAt.IsZero() && now.Sub(s.updateCheckAt) < checkGap && now.After(s.updateCheckAt.Add(-checkGap))
	if !tooSoon {
		s.updateCheckAt = now
	}
	s.mu.Unlock()
	if tooSoon {
		return &apiError{http.StatusTooManyRequests, "too_soon", "NewsDesk checked a moment ago. Try again in a minute.", nil}
	}
	out, err := s.Updates.CheckNow(r.Context())
	if errors.Is(err, core.ErrOffline) {
		return &apiError{http.StatusServiceUnavailable, "offline", "NewsDesk could not check for a new version just now. It will try again tomorrow.", nil}
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}

func (s *server) dismissUpdate(w http.ResponseWriter, r *http.Request) error {
	if s.Updates == nil {
		return noRoute(w, r)
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := readJSON(r, &body); err != nil {
		return err
	}
	if !releaseVersion.MatchString(body.Version) {
		return invalid("The version is not valid.")
	}
	out, err := s.Updates.Dismiss(r.Context(), body.Version)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}
