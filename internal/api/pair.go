package api

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

// pairSite connects a site with a code from the NewsDesk plugin's page.
func (s *server) pairSite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code      string `json:"code"`
		URL       string `json:"url"` // the site the user meant, when known
		Label     string `json:"label"`
		Color     string `json:"color"`
		ProfileID string `json:"profileId"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := checkLook(&in.Label, &in.Color); err != nil {
		return err
	}
	in.Code = withoutSpaces(in.Code)
	if in.Code == "" {
		return invalid("Enter the connection code.")
	}
	want, same := strings.TrimSpace(in.URL), typedFor
	if in.ProfileID != "" {
		old, err := s.Store.GetProfile(r.Context(), in.ProfileID)
		if err != nil {
			return err
		}
		want, same = old.SiteURL, movedWithin
	}
	// Before the code is used up: it says itself which site it is for.
	if site, ok := s.WordPress.CodeSite(in.Code); ok && want != "" && !same(want, site) {
		if in.ProfileID != "" {
			return otherSite(want, site)
		}
		return refused(core.Issue{Code: core.IssueDifferentSite, Severity: "error", Title: "This code is for a different site",
			Detail: "The code belongs to " + site + ", not " + want + ".", Fix: "Create the code on the site you want to connect, or go back and enter " + site + "."})
	}

	// Goes on if the user closes the page: the code works only once.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*siteTimeout)
	defer cancel()
	check, cred, err := s.WordPress.Pair(ctx, in.Code, s.Computer)
	if err != nil {
		return err
	}
	view, err := s.savePair(ctx, in.ProfileID, in.Label, in.Color, want, check, cred)
	if err != nil {
		s.revoke(context.WithoutCancel(ctx), cred) // nothing will use this key again
		return err
	}
	return writeJSON(w, http.StatusOK, view)
}

// typedFor reports whether an address as a user types it, such as
// "www.example.com/wp-admin/", can mean the site.
func typedFor(typed, site string) bool {
	if !strings.Contains(typed, "://") {
		typed = "https://" + typed
	}
	t, s := strings.TrimPrefix(siteKey(typed), "www."), strings.TrimPrefix(siteKey(site), "www.")
	return s != "" && (t == s || strings.HasPrefix(t, s+"/"))
}

func (s *server) savePair(ctx context.Context, profileID, label, color, want string, check core.SiteCheck, cred core.Credentials) (connectionView, error) {
	// The site's own answer counts more than the code.
	if profileID != "" && !movedWithin(want, check.SiteURL) {
		return connectionView{}, otherSite(want, check.SiteURL)
	}
	c := &connection{profileID: profileID, label: label, color: color, check: check, expires: s.Now().Add(connectTTL)}
	c.view = connectionView{ID: rand.Text(), State: pending, Mode: "plugin", Check: &check}
	if err := s.finish(ctx, c, "", cred.AppPassword); err != nil {
		return connectionView{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return c.view, nil
}

// refreshPlugin reads a site connected through the plugin again.
func (s *server) refreshPlugin(ctx context.Context, w http.ResponseWriter, r *http.Request, p core.Profile, secret string) error {
	cred := credentials(p, secret)
	user, err := s.WordPress.Me(ctx, cred)
	if ie, ok := errors.AsType[*core.IssueError](err); ok && !errors.Is(err, core.ErrOffline) && ie.Issue.Code == core.IssueBadCredentials {
		return s.needsReconnect(w, r, p.ID, secret)
	}
	if err != nil {
		return err
	}
	info, infoErr := s.WordPress.SiteInfo(ctx, cred)
	if infoErr == nil && !movedWithin(info.SiteURL, p.SiteURL) {
		infoErr = errors.New("the site reports another address")
	}
	if infoErr != nil {
		s.Log.Warn("site details not read", "profile", p.ID, "err", infoErr)
	}
	version, _ := s.WordPress.SiteVersion(ctx, cred) // not every account may see it
	p, err = s.updateProfile(ctx, p.ID, func(p *core.Profile) {
		if !wp.IsPluginRoot(p.RestURL) {
			return // connected in another way meanwhile
		}
		p.User, p.Status = user, core.ProfileConnected
		if infoErr == nil {
			applyCheck(p, info)
		}
		if version != "" {
			p.WPVersion = version
		}
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, p)
}

// testProfile checks which kinds of request reach the plugin.
func (s *server) testProfile(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 2*siteTimeout)
	defer cancel()
	p, err := s.Store.GetProfile(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	secret, err := s.Secrets.Get(ctx, core.ProfileSecret(p.ID))
	if err != nil && !errors.Is(err, core.ErrNotFound) {
		return err
	}
	cred := credentials(p, secret)
	if !cred.Plugin() {
		return invalid("Only sites connected through the NewsDesk plugin can be tested.")
	}
	checks, err := s.WordPress.TestConnection(ctx, cred)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"checks": checks})
}
