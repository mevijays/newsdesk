package api

import "net/http"

// Owned by package I (companion plugin). Placeholders answer 404 until built.

func (s *server) getLock(w http.ResponseWriter, r *http.Request) error { return noRoute(w, r) }

func (s *server) takeLock(w http.ResponseWriter, r *http.Request) error { return noRoute(w, r) }

func (s *server) companionZip(w http.ResponseWriter, r *http.Request) error { return noRoute(w, r) }
