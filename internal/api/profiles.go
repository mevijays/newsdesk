package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

const (
	siteTimeout   = 45 * time.Second // a full check or sign-in on a slow site
	revokeTimeout = 5 * time.Second
)

func (s *server) profiles(ctx context.Context) ([]core.Profile, error) {
	ps, err := s.Store.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]core.Profile, 0, len(ps))
	for _, p := range ps {
		out = append(out, normal(p))
	}
	return out, nil
}

// normal fills in what is not stored, and replaces nil collections, which the UI
// does not expect as null.
func normal(p core.Profile) core.Profile {
	p.Connection = core.ConnectionPassword
	if wp.IsPluginRoot(p.RestURL) {
		p.Connection = core.ConnectionPlugin
	}
	if p.User.Roles == nil {
		p.User.Roles = []string{}
	}
	if p.User.Capabilities == nil {
		p.User.Capabilities = map[string]bool{}
	}
	return p
}

func (s *server) listProfiles(w http.ResponseWriter, r *http.Request) error {
	ps, err := s.profiles(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": ps})
}

func (s *server) checkSite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	check, err := s.check(r.Context(), in.URL)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, check)
}

func (s *server) check(ctx context.Context, rawURL string) (core.SiteCheck, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || len(rawURL) > 2000 {
		return core.SiteCheck{}, invalid("Enter the address of the site.")
	}
	ctx, cancel := context.WithTimeout(ctx, siteTimeout)
	defer cancel()
	check, err := s.WordPress.Check(ctx, rawURL)
	if check.Issues == nil {
		check.Issues = []core.Issue{}
	}
	return check, err
}

var colorPattern = regexp.MustCompile(`^[#a-zA-Z0-9-]{0,32}$`)

// checkLook validates the parts of a profile the user chooses, trimming the label.
func checkLook(label, color *string) error {
	if label != nil {
		*label = strings.TrimSpace(*label)
		if utf8.RuneCountInString(*label) > 100 {
			return invalid("The name can have at most 100 characters.")
		}
	}
	if color != nil && !colorPattern.MatchString(*color) {
		return invalid("The colour is not valid.")
	}
	return nil
}

func (s *server) patchProfile(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Label *string `json:"label"`
		Color *string `json:"color"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := checkLook(in.Label, in.Color); err != nil {
		return err
	}
	if in.Label != nil && *in.Label == "" {
		return invalid("Enter a name.")
	}
	p, err := s.updateProfile(r.Context(), r.PathValue("id"), func(p *core.Profile) {
		set(&p.Label, in.Label)
		set(&p.Color, in.Color)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, p)
}

// updateProfile changes the profile as it is now, so that a slow request cannot
// undo another change or bring back a deleted profile.
func (s *server) updateProfile(ctx context.Context, id string, change func(*core.Profile)) (core.Profile, error) {
	p, err := s.Store.PatchProfile(ctx, id, func(p *core.Profile) error {
		change(p)
		return nil
	})
	return normal(p), err
}

func (s *server) deleteProfile(w http.ResponseWriter, r *http.Request) error {
	ctx := context.WithoutCancel(r.Context())
	p, password, err := func() (core.Profile, string, error) {
		s.data.Lock()
		defer s.data.Unlock()
		p, err := s.Store.GetProfile(ctx, r.PathValue("id"))
		if err != nil {
			return p, "", err
		}
		// Without the password there is nothing to revoke with; removal goes on.
		password, _ := s.Secrets.Get(ctx, core.ProfileSecret(p.ID))
		return p, password, s.Store.DeleteProfile(ctx, p.ID)
	}()
	if err != nil {
		return err
	}
	if err := s.Media.RemoveProfile(p.ID); err != nil {
		s.Log.Warn("picture files not removed", "err", err) // removed at the next start
	}
	// Last, so that a failed removal does not leave a profile that cannot sign in.
	revoked := password != "" && s.revoke(ctx, credentials(p, password))
	return writeJSON(w, http.StatusOK, map[string]bool{"revoked": revoked})
}

func credentials(p core.Profile, password string) core.Credentials {
	return core.Credentials{RestURL: p.RestURL, Username: p.User.Username, AppPassword: password}
}

func (s *server) revoke(ctx context.Context, c core.Credentials) bool {
	ctx, cancel := context.WithTimeout(ctx, revokeTimeout)
	defer cancel()
	err := s.WordPress.RevokeSelf(ctx, c)
	if err != nil {
		s.Log.Warn("connection not removed from the site", "err", err)
	}
	return err == nil
}

func (s *server) activateProfile(w http.ResponseWriter, r *http.Request) error {
	ctx := context.WithoutCancel(r.Context())
	s.data.Lock()
	defer s.data.Unlock()
	now := s.Now().UTC()
	p, err := s.updateProfile(ctx, r.PathValue("id"), func(p *core.Profile) { p.LastUsedAt = &now })
	if err != nil {
		return err
	}
	if err := s.setActive(ctx, p.ID); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, p)
}

// setActive needs s.data.
func (s *server) setActive(ctx context.Context, id string) error {
	settings, err := s.Store.GetSettings(ctx)
	if err != nil || settings.ActiveProfileID == id {
		return err
	}
	settings.ActiveProfileID = id
	return s.Store.SaveSettings(ctx, settings)
}

func (s *server) refreshProfile(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 2*siteTimeout)
	defer cancel()
	id := r.PathValue("id")
	p, err := s.Store.GetProfile(ctx, id)
	if err != nil {
		return err
	}
	password, err := s.Secrets.Get(ctx, core.ProfileSecret(id))
	if errors.Is(err, core.ErrNotFound) || (err != nil && s.SecretLost(err)) {
		return s.needsReconnect(w, r, id, "")
	}
	if err != nil {
		s.Log.Error("read password", "err", err)
		return &apiError{http.StatusInternalServerError, "internal", "NewsDesk could not read the saved password. Unlock the keychain of this computer and try again.", nil}
	}

	if credentials(p, password).Plugin() {
		return s.refreshPlugin(ctx, w, r, p, password)
	}
	check, checkErr := s.check(ctx, p.SiteURL)
	if errors.Is(checkErr, core.ErrOffline) {
		return checkErr
	}
	for _, i := range check.Issues {
		if i.Code == core.IssueUnreachable {
			return &core.IssueError{Issue: i, Err: core.ErrOffline}
		}
	}
	// The password is only ever sent to the origin it was made for.
	useCheck := checkErr == nil && check.OK && siteKey(check.SiteURL) == siteKey(p.SiteURL) && sameOrigin(check.RestURL, p.RestURL)
	creds := credentials(p, password)
	if useCheck {
		creds.RestURL = check.RestURL
	}
	user, err := s.WordPress.Me(ctx, creds)
	var ie *core.IssueError
	if !errors.Is(err, core.ErrOffline) && errors.As(err, &ie) && ie.Issue.Code == core.IssueBadCredentials {
		return s.needsReconnect(w, r, id, password)
	}
	if err != nil {
		return err
	}
	version, _ := s.WordPress.SiteVersion(ctx, creds) // not every account may see it
	companion, companionKnown := s.hasCompanion(ctx, creds)

	p, err = s.updateProfile(ctx, id, func(p *core.Profile) {
		if user.Username == "" {
			user.Username = p.User.Username
		}
		p.User = user
		p.Status = core.ProfileConnected
		if useCheck {
			applyCheck(p, check)
		}
		if version != "" {
			p.WPVersion = version
		}
		if companionKnown {
			p.HasCompanion = companion
		}
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, p)
}

// hasCompanion asks the NewsDesk plugin itself, signed in, because some sites
// hide the list of REST namespaces that Check reads. known is false when the
// answer says nothing either way.
func (s *server) hasCompanion(ctx context.Context, c core.Credentials) (has, known bool) {
	_, err := s.WordPress.CompanionSite(ctx, c)
	var ie *core.IssueError
	switch {
	case err == nil:
		return true, true
	case errors.As(err, &ie) && ie.Issue.Code == core.IssueNoCompanion:
		return false, true
	}
	return false, false
}

// needsReconnect marks the profile unless its password was replaced meanwhile.
func (s *server) needsReconnect(w http.ResponseWriter, r *http.Request, id, refused string) error {
	ctx := r.Context()
	s.data.Lock() // held by every change of the password
	defer s.data.Unlock()
	now, getErr := s.Secrets.Get(ctx, core.ProfileSecret(id))
	p, err := s.updateProfile(ctx, id, func(p *core.Profile) {
		if getErr != nil || now == refused {
			p.Status = core.ProfileNeedsReconnect
		}
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, p)
}

func applyCheck(p *core.Profile, c core.SiteCheck) {
	p.SiteURL, p.RestURL = c.SiteURL, c.RestURL
	p.Timezone, p.GMTOffset, p.HasCompanion = c.Timezone, c.GMTOffset, c.HasCompanion
	if c.SiteName != "" {
		p.SiteName = c.SiteName
	}
	if c.WPVersion != "" {
		p.WPVersion = c.WPVersion
	}
}

// siteKey identifies a site by host, port and path. The scheme is ignored:
// WordPress behind a proxy often reports http for an https site.
func siteKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return ""
	}
	key := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if port := u.Port(); port != "" && port != "80" && port != "443" {
		key += ":" + port
	}
	return key + strings.TrimRight(u.Path, "/")
}

// sameServer compares hosts and ports, with or without www. The path is ignored:
// the REST API and the plugin have different ones.
func sameServer(a, b string) bool {
	host := func(raw string) string {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(siteKey(u.Scheme+"://"+u.Host), "www.")
	}
	return host(a) != "" && host(a) == host(b)
}

func sameOrigin(a, b string) bool {
	ua, err1 := url.Parse(a)
	ub, err2 := url.Parse(b)
	return err1 == nil && err2 == nil && ua.Host != "" && ua.Scheme == ub.Scheme && strings.EqualFold(ua.Host, ub.Host)
}
