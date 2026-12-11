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
		// lately; hosts that block wordpress.org leave it empty or old.
		if at := cs.UpdatesCheckedAt; at != nil && s.d.Now().Sub(*at) < staleUpdates {
			h.UpdatesKnown = true
		} else {
			h.Issues = append(h.Issues, issueUpdatesNotChecked(at))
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
		for i := range list {
			up, ok := found[key(list[i].Slug)]
			if !ok {
				unknown = append(unknown, list[i].Name)
			}
			list[i].Update = up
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
