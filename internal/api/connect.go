package api

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

const (
	connectTTL = 15 * time.Minute
	appName    = "NewsDesk"
	appID      = "6f0b1c2e-5a0d-4c39-9d0e-3b7a51c8e4d2" // lets WordPress group our passwords

)

// Connection states.
const (
	pending  = "pending"
	complete = "complete"
	rejected = "rejected"
	failed   = "failed"
	expired  = "expired"
)

type connection struct {
	// work is held while credentials are verified, so that a paste and a callback
	// cannot both finish. Lock it before server.data and server.mu.
	work sync.Mutex

	// Fixed after creation.
	profileID    string // set when reconnecting
	label, color string
	check        core.SiteCheck
	expires      time.Time

	view connectionView // guarded by server.mu
}

type connectionView struct {
	ID            string          `json:"id"`
	State         string          `json:"state"`
	Mode          string          `json:"mode"`
	AuthorizeURL  string          `json:"authorizeUrl"`
	ManualURL     string          `json:"manualUrl"`               // without a callback, for pasting
	ReturnBlocked bool            `json:"returnBlocked,omitempty"` // the site refused the link with a callback
	Check         *core.SiteCheck `json:"check,omitempty"`
	Profile       *core.Profile   `json:"profile,omitempty"`
	Issue         *core.Issue     `json:"issue,omitempty"`
}

var errNotPending = &apiError{http.StatusConflict, "stale", "This connection is no longer waiting. Start again.", nil}

func (s *server) startConnection(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		URL       string `json:"url"`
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
	var old core.Profile
	if in.ProfileID != "" {
		var err error
		if old, err = s.Store.GetProfile(r.Context(), in.ProfileID); err != nil {
			return err
		}
	}
	check, err := s.check(r.Context(), in.URL)
	if err != nil {
		return err
	}
	for _, i := range check.Issues {
		if i.Severity == "error" {
			return refused(i)
		}
	}
	if !check.OK {
		return refused(core.Issue{Code: core.IssueNotWordPress, Severity: "error", Title: "This site cannot be connected",
			Detail: "NewsDesk could not find a usable WordPress site at this address."})
	}
	if in.ProfileID != "" && !movedWithin(old.SiteURL, check.SiteURL) {
		return otherSite(old.SiteURL, check.SiteURL)
	}
	if check.AuthorizeURL == "" {
		return refused(core.Issue{Code: core.IssueAppPasswordsOff, Severity: "error", Title: "This site connects with a connection code",
			Detail: "WordPress on this site does not offer application passwords to NewsDesk.", Fix: "Create a connection code on the NewsDesk page in WordPress and paste it here."})
	}

	now := s.Now()
	c := &connection{profileID: in.ProfileID, label: in.Label, color: in.Color, check: check, expires: now.Add(connectTTL)}
	c.view = connectionView{ID: rand.Text(), State: pending, Mode: "manual", Check: &check}
	state, callback := "", ""
	if check.AutoReturn {
		// 127.0.0.1 also because WordPress does not accept "localhost".
		c.view.Mode, state = "auto", rand.Text()
		callback = s.origin + "/connect/callback/" + state
	}
	if c.view.ManualURL, err = s.WordPress.AuthorizeURL(check, appName, appID, ""); err != nil {
		return err
	}
	c.view.AuthorizeURL = c.view.ManualURL
	if callback != "" {
		if c.view.AuthorizeURL, err = s.WordPress.AuthorizeURL(check, appName, appID, callback); err != nil {
			return err
		}
		// A firewall in front of the site may refuse links that contain a local
		// address. The user would see only an error page, so paste instead.
		if s.WordPress.ApprovalBlocked(r.Context(), c.view.AuthorizeURL, c.view.ManualURL) {
			s.Log.Info("connect: the site refuses approval links that return to NewsDesk; using the paste flow")
			c.view.Mode, c.view.AuthorizeURL, c.view.ReturnBlocked, state = "manual", c.view.ManualURL, true, ""
		}
	}

	s.mu.Lock()
	for id, other := range s.connections { // finished ones stay readable for a while
		if now.After(other.expires.Add(connectTTL)) {
			delete(s.connections, id)
		}
	}
	for k, other := range s.callbacks {
		if now.After(other.expires) {
			delete(s.callbacks, k)
		}
	}
	s.connections[c.view.ID] = c
	if state != "" {
		s.callbacks[state] = c
	}
	view := c.view
	s.mu.Unlock()
	return writeJSON(w, http.StatusOK, view)
}

// otherSite refuses to connect a profile to another site: its local stories belong
// to one site, and sending them to another would be a serious mistake.
func otherSite(want, got string) error {
	return refused(core.Issue{Code: core.IssueDifferentSite, Severity: "error", Title: "This is a different site",
		Detail: "This profile belongs to " + want + ", not " + got + ".", Fix: "Add the other site as a new profile."})
}

// movedWithin accepts the same site with or without www.
func movedWithin(a, b string) bool {
	ka, kb := strings.TrimPrefix(siteKey(a), "www."), strings.TrimPrefix(siteKey(b), "www.")
	return ka != "" && ka == kb
}

func (s *server) connection(id string) (*connection, connectionView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.connections[id]
	if !ok {
		return nil, connectionView{}, false
	}
	if c.view.State == pending && !s.Now().Before(c.expires) {
		c.view.State = expired
	}
	return c, c.view, true
}

func (s *server) getConnection(w http.ResponseWriter, r *http.Request) error {
	_, view, ok := s.connection(r.PathValue("id"))
	if !ok {
		return core.ErrNotFound
	}
	return writeJSON(w, http.StatusOK, view)
}

func (s *server) cancelConnection(w http.ResponseWriter, r *http.Request) error {
	// With data held, saving has either finished or will see the cancellation.
	s.data.Lock()
	defer s.data.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.connections[r.PathValue("id")]
	if !ok {
		return core.ErrNotFound
	}
	delete(s.connections, c.view.ID)
	for k, other := range s.callbacks {
		if other == c {
			delete(s.callbacks, k)
		}
	}
	if c.view.State == pending {
		c.view.State = rejected
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) manualConnection(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username    string `json:"username"`
		AppPassword string `json:"appPassword"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Username, in.AppPassword = strings.TrimSpace(in.Username), withoutSpaces(in.AppPassword)
	if in.Username == "" || in.AppPassword == "" {
		return invalid("Enter the username and the application password.")
	}
	c, _, ok := s.connection(r.PathValue("id"))
	if !ok {
		return core.ErrNotFound
	}
	c.work.Lock()
	defer c.work.Unlock()
	if _, view, ok := s.connection(c.view.ID); !ok || view.State != pending {
		return errNotPending
	}
	// Not revoked on failure: the user can correct a mistake and try again.
	if err := s.finish(context.WithoutCancel(r.Context()), c, in.Username, in.AppPassword); err != nil {
		return err
	}
	s.mu.Lock()
	view := c.view
	s.mu.Unlock()
	return writeJSON(w, http.StatusOK, view)
}

// withoutSpaces also drops the no-break spaces that come with copied text.
func withoutSpaces(s string) string { return strings.Join(strings.Fields(s), "") }

// callback takes the password WordPress puts in the query string. It answers with
// a redirect, so that no page is ever shown at, or remembered under, that address.
func (s *server) callback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	if !realVisit(w, r) {
		return
	}
	s.mu.Lock()
	var c *connection
	for state, other := range s.callbacks {
		if equal(state, r.PathValue("state")) {
			c = other
			delete(s.callbacks, state)
		}
	}
	s.mu.Unlock()
	if c == nil {
		http.Redirect(w, r, "/connect/done/unknown", http.StatusSeeOther)
		return
	}

	c.work.Lock()
	defer c.work.Unlock()
	if _, view, ok := s.connection(c.view.ID); ok && view.State == pending {
		// Goes on if the user closes the tab: WordPress shows this password only once.
		s.handleReturn(context.WithoutCancel(r.Context()), c, r.URL.Query())
	}
	http.Redirect(w, r, "/connect/done/"+c.view.ID, http.StatusSeeOther)
}

func (s *server) handleReturn(ctx context.Context, c *connection, q url.Values) {
	username, password := strings.TrimSpace(q.Get("user_login")), withoutSpaces(q.Get("password"))
	switch {
	case q.Get("error") == "disabled":
		s.end(c, failed, core.Issue{Code: core.IssueAppPasswordsOff, Severity: "error", Title: "Application passwords are not available",
			Detail: "The site does not allow application passwords.", Fix: "Ask the site administrator to enable them."})
	case q.Get("success") == "false":
		s.end(c, rejected, core.Issue{})
	case !ownSite(q.Get("site_url"), c.check):
		s.end(c, failed, core.Issue{Code: core.IssueDifferentSite, Severity: "error", Title: "The answer came from a different site",
			Detail: "The approval did not come from " + c.check.SiteURL + ", so NewsDesk ignored it.", Fix: "Start again and approve NewsDesk on the right site."})
	case username == "" || password == "":
		s.end(c, failed, core.Issue{Code: core.IssueBadCredentials, Severity: "error", Title: "The site did not send a password",
			Detail: "WordPress returned without the application password.", Fix: "Start again."})
	default:
		err := s.finish(ctx, c, username, password)
		if err == nil {
			return
		}
		e := toAPIError(err)
		issue := core.Issue{Code: e.code, Severity: "error", Title: "The site could not be connected", Detail: e.message, Fix: "Start again."}
		if e.issue != nil {
			issue = *e.issue
		}
		if e.status == http.StatusInternalServerError {
			s.Log.Error("connect", "err", err)
		}
		s.end(c, failed, issue)
		// Nothing will use this password again, so do not leave it on the site.
		s.revoke(ctx, core.Credentials{RestURL: c.check.RestURL, Username: username, AppPassword: password})
	}
}

// ownSite reports whether the site_url WordPress returned is the pending site.
// That is the WordPress address, which can differ from the public one
// (example.com/wp and example.com) but is also where the approval page lives.
func ownSite(returned string, c core.SiteCheck) bool {
	key := siteKey(returned)
	if key == "" {
		return false
	}
	if key == siteKey(c.SiteURL) {
		return true
	}
	root, _, ok := strings.Cut(c.AuthorizeURL, "/wp-admin/")
	return ok && key == siteKey(root)
}

func (s *server) end(c *connection, state string, issue core.Issue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.view.State != pending {
		return
	}
	c.view.State = state
	if state == failed {
		c.view.Issue = &issue
	}
}

// finish verifies the credentials, stores them with their profile and completes
// the connection. On an error nothing is stored and the connection stays pending.
func (s *server) finish(ctx context.Context, c *connection, username, password string) error {
	ctx, cancel := context.WithTimeout(ctx, siteTimeout)
	defer cancel()
	creds := core.Credentials{RestURL: c.check.RestURL, Username: username, AppPassword: password}
	user, err := s.WordPress.Me(ctx, creds)
	if err != nil {
		return err
	}
	if user.Username == "" {
		user.Username = username
	}
	version, _ := s.WordPress.SiteVersion(ctx, creds) // not every account may see it
	ctx = context.WithoutCancel(ctx)                  // local work must not stop halfway

	old, err := s.saveConnection(ctx, c, user, version, password)
	if err != nil {
		return err
	}
	s.mu.Lock()
	id := c.view.Profile.ID
	s.mu.Unlock()
	s.Sync.SyncNow(id) // a new profile, or one that may have waited for a reconnect
	if old.AppPassword != "" && old.AppPassword != password {
		s.revoke(ctx, old) // it has been replaced and nobody would remember to remove it
	}
	return nil
}

// saveConnection returns the credentials that were replaced, if any.
func (s *server) saveConnection(ctx context.Context, c *connection, user core.RemoteUser, version, password string) (old core.Credentials, err error) {
	s.data.Lock()
	defer s.data.Unlock()
	s.mu.Lock()
	state := c.view.State
	s.mu.Unlock()
	if state != pending && state != expired { // cancelled; expiry during verification is fine
		return old, errNotPending
	}

	p, exists, err := s.target(ctx, c, user)
	if err != nil {
		return old, err
	}
	oldCreds := credentials(p, "")
	fill := func(p *core.Profile) error {
		p.User, p.Status = user, core.ProfileConnected
		applyCheck(p, c.check)
		if version != "" {
			p.WPVersion = version
		}
		if c.label != "" {
			p.Label = c.label
		}
		if c.color != "" {
			p.Color = c.color
		}
		if p.Label == "" {
			p.Label = p.SiteName
		}
		if p.Label == "" {
			p.Label = siteKey(p.SiteURL)
		}
		return nil
	}
	if !exists {
		p.ID, p.CreatedAt = strings.ToLower(rand.Text()), s.Now().UTC()
	}

	// Secret first: a crash in between leaves an unused secret, not a broken profile.
	name := core.ProfileSecret(p.ID)
	oldPassword, oldErr := s.Secrets.Get(ctx, name)
	if err := s.setSecret(ctx, name, password); err != nil {
		return old, err
	}
	if exists {
		p, err = s.Store.PatchProfile(ctx, p.ID, fill)
	} else {
		fill(&p)
		err = s.Store.SaveProfile(ctx, p)
	}
	if err != nil {
		var undo error
		if oldErr == nil {
			undo = s.Secrets.Set(ctx, name, oldPassword)
		} else {
			undo = s.Secrets.Delete(ctx, name)
		}
		if undo != nil {
			s.Log.Error("restore password", "err", undo)
		}
		return old, err
	}
	// The connection is saved; failing to select it is not worth an error.
	if settings, err := s.Store.GetSettings(ctx); err == nil && settings.ActiveProfileID == "" {
		if err := s.setActive(ctx, p.ID); err != nil {
			s.Log.Error("select profile", "err", err)
		}
	}

	p = normal(p)
	check := c.check
	check.Issues = append(append([]core.Issue{}, check.Issues...), wp.AccountIssues(user)...)
	s.mu.Lock()
	c.view.State, c.view.Profile, c.view.Check = complete, &p, &check
	s.mu.Unlock()
	if exists && oldErr == nil {
		oldCreds.AppPassword = oldPassword
	}
	return oldCreds, nil
}

// target finds the profile to update: the one being reconnected, or one with the
// same site and username. Needs s.data.
func (s *server) target(ctx context.Context, c *connection, user core.RemoteUser) (p core.Profile, exists bool, err error) {
	if c.profileID != "" {
		p, err := s.Store.GetProfile(ctx, c.profileID)
		if err != nil {
			return p, false, err
		}
		same := strings.EqualFold(p.User.Username, user.Username)
		if p.User.ID != 0 && user.ID != 0 {
			same = p.User.ID == user.ID
		}
		if !same {
			return p, false, refused(core.Issue{Code: core.IssueDifferentUser, Severity: "error", Title: "This is a different WordPress user",
				Detail: "This profile belongs to " + p.User.Username + ", but you signed in as " + user.Username + ".",
				Fix:    "Sign in to WordPress as " + p.User.Username + ", or add " + user.Username + " as a new profile."})
		}
		return p, true, nil
	}
	ps, err := s.Store.ListProfiles(ctx)
	if err != nil {
		return p, false, err
	}
	for _, p := range ps {
		// The server too: a site may claim any home address, and must not take over the profile of another.
		if siteKey(p.SiteURL) == siteKey(c.check.SiteURL) && sameServer(p.RestURL, c.check.RestURL) && strings.EqualFold(p.User.Username, user.Username) {
			return p, true, nil
		}
	}
	return p, false, nil
}

// setSecret stores a value. If the keychain has lost the key, every stored value
// is unreadable for good and blocks a new key, so they are removed first.
func (s *server) setSecret(ctx context.Context, name, value string) error {
	err := s.Secrets.Set(ctx, name, value)
	if err == nil || !s.SecretLost(err) {
		return err
	}
	s.Log.Warn("the keychain key is gone; all profiles must reconnect")
	ps, err := s.Store.ListProfiles(ctx)
	if err != nil {
		return err
	}
	for _, p := range ps {
		_, err := s.Store.PatchProfile(ctx, p.ID, func(p *core.Profile) error {
			p.Status = core.ProfileNeedsReconnect
			return nil
		})
		if err := errors.Join(err, s.Secrets.Delete(ctx, core.ProfileSecret(p.ID))); err != nil {
			return err
		}
	}
	if err := s.Secrets.Delete(ctx, core.AISecret); err != nil {
		return err
	}
	return s.Secrets.Set(ctx, name, value)
}

// connectDone is the page after the callback. The ID is random and the page
// shows only the outcome, so it needs no session: the Strict cookie is not sent here.
func (s *server) connectDone(w http.ResponseWriter, r *http.Request) {
	_, view, ok := s.connection(r.PathValue("id"))
	p := page{Title: "This link is no longer valid", Text: "It was already used or has expired. If the site is not connected, start again in NewsDesk."}
	if ok {
		switch view.State {
		case complete:
			p = page{Title: "Connected", Text: view.Profile.SiteName + " is connected."}
		case rejected:
			p = page{Title: "Not connected", Text: "The request was declined in WordPress. Nothing was saved."}
		case failed:
			p = page{Title: view.Issue.Title, Text: view.Issue.Detail, Fix: view.Issue.Fix}
		case pending:
			p = page{Title: "Waiting for approval", Text: "Approve NewsDesk on your WordPress site to continue."}
		}
	}
	p.Connect = true
	s.page(w, http.StatusOK, p)
}
