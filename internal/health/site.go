package health

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"newsdesk/internal/core"
)

// readHealth asks the NewsDesk plugin first, which knows the most, and core REST
// without it.
func (s *Service) readHealth(ctx context.Context, p core.Profile, cred core.Credentials) (core.SiteHealth, error) {
	h := core.SiteHealth{TakenAt: s.d.Now().UTC().Truncate(time.Millisecond), Issues: []core.Issue{}}
	settings, err := s.d.Store.GetSettings(ctx)
	if err != nil {
		return h, err
	}
	cs, err := s.d.WordPress.CompanionSite(ctx, cred)
	switch {
	case err == nil:
		return s.fromCompanion(ctx, p, cred, cs, settings.CheckWordPressOrg, h)
	case errors.Is(err, errors.ErrUnsupported) || hasCode(err, core.IssueNoCompanion, core.IssueNotPermitted):
		return s.fromREST(ctx, p, cred, settings.CheckWordPressOrg, h)
	}
	return h, err
}

func (s *Service) fromCompanion(ctx context.Context, p core.Profile, cred core.Credentials, cs core.CompanionSite, checkOrg bool, h core.SiteHealth) (core.SiteHealth, error) {
	h.Source = "companion"
	h.WPVersion, h.WPUpdate, h.PHPVersion = cs.WPVersion, cs.WPUpdate, cs.PHPVersion
	if cs.Plugins != nil || slices.Contains(cs.Features, "health") {
		h.Plugins, h.Themes = sorted(cs.Plugins), sorted(cs.Themes)
		// The site's own update data, paid plugins included, when WordPress checked
		// lately; hosts that block wordpress.org leave it empty or old. Plugins its
		// check did not cover, such as paid ones without an updater, are unknown.
		fresh := cs.UpdatesCheckedAt != nil && s.d.Now().Sub(*cs.UpdatesCheckedAt) < staleUpdates
		var unknown []string
		for _, list := range [][]core.SiteComponent{h.Plugins, h.Themes} {
			for i := range list {
				c := &list[i]
				c.UpdateKnown = fresh && (c.UpdateKnown || c.Update != "")
				if ownPlugin(c) {
					continue
				}
				if fresh && !c.UpdateKnown {
					unknown = append(unknown, c.Name)
				}
			}
		}
		h.UpdatesKnown = fresh && len(unknown) == 0
		switch {
		case !fresh:
			h.Issues = append(h.Issues, issueUpdatesNotChecked(cs.UpdatesCheckedAt))
		case len(unknown) > 0:
			h.Issues = append(h.Issues, issueSiteUpdatesUnknown(unknown))
		}
	} else {
		// The plugin, like WordPress, shows software to administrators only.
		if h.WPVersion == "" {
			h.WPVersion = p.WPVersion
		}
		themes, err := s.d.WordPress.ListThemes(ctx, cred) // the active one, when WordPress allows
		if errors.Is(err, core.ErrOffline) {
			return h, err
		}
		h.Themes = sorted(themes)
		h.Issues = append(h.Issues, issueAdminForSoftware())
		if checkOrg {
			h.UpdatesKnown = s.compareWithOrg(ctx, &h)
		}
	}
	if !slices.Contains(cs.Features, "users") {
		h.Issues = append(h.Issues, issueUsersNotPermitted())
		return h, nil
	}
	users, err := s.d.WordPress.CompanionUsers(ctx, cred)
	switch {
	case err == nil:
		h.Users = users
		if h.Users == nil {
			h.Users = []core.SiteUser{}
		}
	case errors.Is(err, core.ErrOffline):
		return h, err
	case hasCode(err, core.IssueNotPermitted):
		h.Issues = append(h.Issues, issueUsersNotPermitted())
	default:
		s.d.Log.Info("signed-in users not read", "err", err)
	}
	return h, nil
}

func (s *Service) fromREST(ctx context.Context, p core.Profile, cred core.Credentials, checkOrg bool, h core.SiteHealth) (core.SiteHealth, error) {
	h.Source = "rest"
	version, err := s.d.WordPress.SiteVersion(ctx, cred)
	if errors.Is(err, core.ErrOffline) {
		return h, err
	}
	if version == "" {
		version = p.WPVersion // read from the public pages when the profile was connected
	}
	h.WPVersion = version
	if version == "" {
		h.Issues = append(h.Issues, issueCoreVersionUnknown())
	}
	h.Issues = append(h.Issues, issueNoPHP())

	adminOnly := false
	if h.Plugins, err = s.d.WordPress.ListPlugins(ctx, cred); err != nil {
		if h.Issues, adminOnly, err = softwareProblem(h.Issues, err); err != nil {
			return h, err
		}
	}
	themes, err := s.d.WordPress.ListThemes(ctx, cred)
	if err != nil {
		var refused bool
		if h.Issues, refused, err = softwareProblem(h.Issues, err); err != nil {
			return h, err
		}
		adminOnly = adminOnly || refused
	}
	h.Plugins, h.Themes = sorted(h.Plugins), sorted(themes)
	if adminOnly {
		h.Issues = append(h.Issues, issueAdminForSoftware())
	}
	h.Issues = append(h.Issues, issueNoUsers())

	if !checkOrg {
		h.Issues = append(h.Issues, issueUpdatesOff())
		return h, nil
	}
	h.UpdatesKnown = s.compareWithOrg(ctx, &h)
	return h, nil
}

// softwareProblem notes why a list could not be read. Only a lost connection
// stops the whole reading.
func softwareProblem(issues []core.Issue, err error) ([]core.Issue, bool, error) {
	if errors.Is(err, core.ErrOffline) {
		return issues, false, err
	}
	if hasCode(err, core.IssueNotPermitted) {
		return issues, true, nil
	}
	if i, ok := issueOf(err); ok {
		i.Severity = "warning"
		return append(issues, i), false, nil
	}
	return issues, false, err
}

// compareWithOrg fills in updates from wordpress.org. It reports whether every
// version shown could be compared.
func (s *Service) compareWithOrg(ctx context.Context, h *core.SiteHealth) bool {
	known, failed := true, false
	if h.WPVersion == "" {
		known = false
	} else if up, err := s.orgCoreUpdate(ctx, h.WPVersion); err != nil {
		failed = true
		s.d.Log.Info("wordpress.org version check failed", "err", err)
	} else {
		h.WPUpdate = up
	}

	var unknown []string
	for i := range h.Plugins {
		ownPlugin(&h.Plugins[i])
	}
	for _, kind := range []string{"plugins", "themes"} {
		list, key := h.Plugins, pluginFile
		if kind == "themes" {
			list, key = h.Themes, func(slug string) string { return slug }
		}
		if len(list) == 0 {
			continue
		}
		versions := map[string]string{}
		for _, c := range list {
			versions[key(c.Slug)] = c.Version
		}
		found, err := s.orgUpdates(ctx, kind, versions)
		if err != nil {
			failed = true
			s.d.Log.Info("wordpress.org update check failed", "kind", kind, "err", err)
			continue
		}
		if kind == "themes" {
			if err := s.sameThemes(ctx, list, found); err != nil {
				failed = true
				s.d.Log.Info("wordpress.org theme check failed", "err", err)
			}
		}
		for i := range list {
			c := &list[i]
			if kind == "plugins" && c.Slug == ownSlug {
				continue // known from this app, see ownPlugin
			}
			up, ok := found[key(c.Slug)]
			if !ok {
				unknown = append(unknown, c.Name)
			}
			c.Update, c.UpdateKnown = up, ok
		}
	}
	if failed {
		h.Issues = append(h.Issues, issueOrgUnreachable())
	}
	if len(unknown) > 0 {
		h.Issues = append(h.Issues, issueUpdatesUnknown(unknown))
	}
	return known && !failed && len(unknown) == 0
}

// sameThemes drops from found the themes that only share their folder name with
// a wordpress.org theme: a theme made for one site, called "newsline" or even
// "twentytwentyfive", would otherwise show that theme's updates. A theme counts
// as the same when its author matches; without an author to compare, it does
// not count.
func (s *Service) sameThemes(ctx context.Context, themes []core.SiteComponent, found map[string]string) error {
	for _, t := range themes {
		if _, ok := found[t.Slug]; !ok {
			continue
		}
		if t.Author == "" {
			delete(found, t.Slug)
			continue
		}
		authors, err := s.orgThemeAuthors(ctx, t.Slug)
		if err != nil {
			delete(found, t.Slug)
			return err
		}
		if !slices.Contains(authors, sameName(t.Author)) {
			delete(found, t.Slug)
		}
	}
	return nil
}

// sameName makes author names comparable: case, spacing and an "by" prefix differ.
func sameName(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.TrimPrefix(s, "by ")
}

// ownSlug is NewsDesk's own plugin. It is not on wordpress.org; this app knows
// its newest version.
const ownSlug = "newsdesk-companion/newsdesk-companion"

// ownPlugin fills in the update of NewsDesk's plugin from the copy this app
// carries, and reports whether c is that plugin.
func ownPlugin(c *core.SiteComponent) bool {
	if c.Slug != ownSlug {
		return false
	}
	c.Update, c.UpdateKnown = "", true
	if v := bundledPlugin(); newer(v, c.Version) {
		c.Update = v
	}
	return true
}

// sorted puts active components first, then by name. nil stays nil: it means
// the list could not be read.
func sorted(list []core.SiteComponent) []core.SiteComponent {
	if list == nil {
		return nil
	}
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b core.SiteComponent) int {
		if a.Active != b.Active {
			if a.Active {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Slug, b.Slug))
	})
	return out
}
