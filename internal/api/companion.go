package api

import (
	"mime"
	"net/http"
	"strconv"
)

// Package I: the companion plugin. Without the service the routes answer 404.

func (s *server) getLock(w http.ResponseWriter, r *http.Request) error {
	if s.Companion == nil {
		return noRoute(w, r)
	}
	lock, err := s.Companion.Lock(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, lock)
}

func (s *server) takeLock(w http.ResponseWriter, r *http.Request) error {
	if s.Companion == nil {
		return noRoute(w, r)
	}
	lock, err := s.Companion.TakeLock(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, lock)
}

// companionZip hands the plugin to the user to pass on to the site admin.
func (s *server) companionZip(w http.ResponseWriter, r *http.Request) error {
	if s.Companion == nil {
		return noRoute(w, r)
	}
	name, data, err := s.Companion.Package()
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Content-Length", strconv.Itoa(len(data)))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) // a closed connection cannot be told anything
	return nil
}
