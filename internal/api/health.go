package api

import (
	"net/http"
	"strconv"

	"newsdesk/internal/core"
)

// Site health and statistics (package K). Offline the service gives its stored
// copy, or ErrOffline, which answers 503 offline.

func (s *server) siteHealth(w http.ResponseWriter, r *http.Request) error {
	if s.Health == nil {
		return noRoute(w, r)
	}
	h, err := s.Health.Site(r.Context(), r.PathValue("id"), wantRefresh(r))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, h)
}

func (s *server) siteStats(w http.ResponseWriter, r *http.Request) error {
	if s.Health == nil {
		return noRoute(w, r)
	}
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || (n != 7 && n != 30 && n != 90) {
			return invalid("Choose 7, 30 or 90 days.")
		}
		days = n
	}
	st, err := s.Health.Stats(r.Context(), r.PathValue("id"), days, wantRefresh(r))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, st)
}

func (s *server) siteUsers(w http.ResponseWriter, r *http.Request) error {
	if s.Health == nil {
		return noRoute(w, r)
	}
	users, err := s.Health.Users(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	if users == nil {
		users = []core.SiteUser{}
	}
	return writeJSON(w, http.StatusOK, users)
}

func wantRefresh(r *http.Request) bool {
	v := r.URL.Query().Get("refresh")
	return v == "1" || v == "true"
}
