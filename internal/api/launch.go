package api

import (
	"crypto/rand"
	"net/http"
	"os"
	"strings"
	"time"
)

const launchTTL = time.Minute

// guardControl admits only the launcher, which reads the secret from run.json.
func (s *server) guardControl(r *http.Request) error {
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	// The launcher is not a browser, so it never sends Origin.
	if !equal(secret, s.ControlSecret) || !ok || r.Header.Get("Origin") != "" {
		return &apiError{http.StatusForbidden, "bad_origin", "Only the NewsDesk launcher may do this.", nil}
	}
	return nil
}

func (s *server) ping(w http.ResponseWriter, r *http.Request) error {
	return writeJSON(w, http.StatusOK, map[string]any{"version": s.Version, "pid": os.Getpid()})
}

func (s *server) launchToken(w http.ResponseWriter, r *http.Request) error {
	now := s.Now()
	token := rand.Text()
	s.mu.Lock()
	for t, expires := range s.launches {
		if !now.Before(expires) {
			delete(s.launches, t)
		}
	}
	s.launches[token] = now.Add(launchTTL)
	s.mu.Unlock()
	return writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// useLaunchToken removes the token whether or not it is still valid.
func (s *server) useLaunchToken(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	match := ""
	for t := range s.launches { // a map lookup would not be constant time
		if equal(t, token) {
			match = t
		}
	}
	expires, ok := s.launches[match]
	delete(s.launches, match)
	return ok && s.Now().Before(expires)
}

func (s *server) launch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !realVisit(w, r) {
		return
	}
	if s.useLaunchToken(r.URL.Query().Get("t")) {
		http.SetCookie(w, &http.Cookie{
			Name: sessionCookie, Value: s.session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		})
	} else if !s.hasSession(r) { // with a session this is only a reload
		s.page(w, http.StatusForbidden, page{Title: "Open NewsDesk again",
			Text: "This link has expired or was already used. Open NewsDesk from your applications to continue."})
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// realVisit keeps single-use links from being spent by HEAD requests and browser preloading.
func realVisit(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet && !strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch") && r.Header.Get("Purpose") != "prefetch" {
		return true
	}
	w.WriteHeader(http.StatusForbidden)
	return false
}
