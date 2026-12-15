package api

import (
	"errors"
	"fmt"
	"net/http"

	"newsdesk/internal/core"
)

// Links of a story, checked from this computer before publishing (package M).

// portExcluder is implemented by internal/links: links to NewsDesk's own
// address are never requested.
type portExcluder interface{ ExcludePort(port int) }

func (s *server) checkLinks(w http.ResponseWriter, r *http.Request) error {
	if s.Links == nil {
		return noRoute(w, r)
	}
	var body struct {
		URLs []string `json:"urls"`
	}
	if err := readJSON(r, &body); err != nil {
		return err
	}
	if len(body.URLs) == 0 {
		return invalid("Send at least one link to check.")
	}
	if len(body.URLs) > core.MaxLinkCheck {
		return invalid(fmt.Sprintf("Check at most %d links at a time.", core.MaxLinkCheck))
	}
	if p, ok := s.Links.(portExcluder); ok {
		p.ExcludePort(s.Port)
	}
	out, err := s.Links.Check(r.Context(), body.URLs)
	if errors.Is(err, core.ErrOffline) {
		return &apiError{http.StatusServiceUnavailable, "offline", "This computer has no internet connection, so the links were not checked.", nil}
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, out)
}
