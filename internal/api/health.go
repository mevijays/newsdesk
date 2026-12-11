package api

import "net/http"

// Owned by package K (dashboard and site health). Placeholders answer 404 until built.

func (s *server) siteHealth(w http.ResponseWriter, r *http.Request) error { return noRoute(w, r) }

func (s *server) siteStats(w http.ResponseWriter, r *http.Request) error { return noRoute(w, r) }

func (s *server) siteUsers(w http.ResponseWriter, r *http.Request) error { return noRoute(w, r) }
