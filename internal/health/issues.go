package health

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"newsdesk/internal/core"
)

func warning(code, title, detail, fix string) core.Issue {
	return core.Issue{Code: code, Severity: "warning", Title: title, Detail: detail, Fix: fix}
}

const getPlugin = "An administrator of the site can install the NewsDesk plugin. Download it from NewsDesk under Site health, then in WordPress go to Plugins > Add New > Upload Plugin."

func issueReconnect() core.Issue {
	return core.Issue{Code: core.IssueBadCredentials, Severity: "error", Title: "Connect to this site again",
		Detail: "NewsDesk cannot sign in to this site with the password it has.",
		Fix:    "Open the profile settings and connect again."}
}

// staleIssue explains why the stored copy is shown instead of fresh figures.
func staleIssue(err error) core.Issue {
	const old = " What you see was read earlier; the time is shown."
	if errors.Is(err, core.ErrOffline) {
		return warning(core.IssueUnreachable, "The site did not answer",
			"NewsDesk could not reach the site just now."+old, "Check the internet connection, then press Refresh.")
	}
	if i, ok := issueOf(err); ok {
		i.Detail = strings.TrimSpace(i.Detail + old)
		return i
	}
	return warning(core.IssueUnreachable, "The site did not send fresh figures",
		"The site answered, but not in a way NewsDesk understands."+old, "Press Refresh in a minute. If it keeps happening, the log has the details.")
}

func issueNoUsers() core.Issue {
	return warning(core.IssueNoCompanion, "Who is signed in needs the NewsDesk plugin",
		"WordPress itself does not tell apps who is signed in. The free NewsDesk plugin adds this.", getPlugin)
}

func issueUsersNotPermitted() core.Issue {
	return warning(core.IssueNotPermitted, "Your account may not see who is signed in",
		"The NewsDesk plugin shows this only to accounts that may manage users, usually administrators.",
		"Ask an administrator, or connect a profile with an administrator account.")
}

func issueAdminForSoftware() core.Issue {
	return warning(core.IssueNotPermitted, "Plugins and themes need an administrator account",
		"WordPress shows the list of plugins and themes, and their updates, only to administrators. Your account can write and publish, which is all NewsDesk needs. The active theme is shown when WordPress allows it.",
		"To see them here, connect a second profile to this site with an administrator account.")
}

func issueNoPHP() core.Issue {
	return warning(core.IssueNoCompanion, "PHP version not known",
		"WordPress does not tell apps which PHP version the site runs. The NewsDesk plugin does.", getPlugin)
}

func issueCoreVersionUnknown() core.Issue {
	return warning(core.IssueNotPermitted, "WordPress version not known",
		"WordPress tells apps its version only from version 6.9 on, and only to administrators. The NewsDesk plugin tells it on every version.",
		getPlugin)
}

func issueUpdatesOff() core.Issue {
	return warning(core.IssueNoCompanion, "Updates are not checked",
		"Without the NewsDesk plugin, NewsDesk can compare versions with wordpress.org, but that sends the names of your plugins there, so it is off.",
		"Install the NewsDesk plugin (it also sees updates for paid plugins), or turn on \"Check wordpress.org for updates\" in Settings.")
}

func issueUpdatesUnknown(names []string) core.Issue {
	what := "1 plugin or theme is"
	if len(names) != 1 {
		what = strconv.Itoa(len(names)) + " plugins or themes are"
	}
	return warning(core.IssueNoCompanion, "Some updates are not known",
		what+" not on wordpress.org, often because they are paid ones: "+strings.Join(names, ", ")+". NewsDesk cannot tell whether they have updates.",
		"The NewsDesk plugin reads the site's own update list, which includes paid plugins. "+getPlugin)
}

func issueSiteUpdatesUnknown(names []string) core.Issue {
	what := "1 plugin or theme"
	if len(names) != 1 {
		what = strconv.Itoa(len(names)) + " plugins or themes"
	}
	return warning(core.IssueRejected, "Some updates are not known",
		"WordPress's last update check did not cover "+what+": "+strings.Join(names, ", ")+". Paid plugins and themes often check for updates only with a licence key, or on their own page.",
		"Ask your site admin to look at these in WordPress, under Dashboard, then Updates, or on the plugin's own settings page.")
}

func issueOrgUnreachable() core.Issue {
	return warning(core.IssueUnreachable, "wordpress.org did not answer",
		"NewsDesk could not compare versions with wordpress.org, so updates are not known right now.",
		"Press Refresh later.")
}

func issueStatusesHidden(names []string) core.Issue {
	return warning(core.IssueNotPermitted, "Some totals are not shown",
		"Your account may not count "+strings.Join(names, " or ")+" stories on this site, so those totals are left out.",
		"An editor or administrator account sees every total.")
}

// staleUpdates is how old WordPress's last update check may be before its
// "no update" stops meaning "up to date". WordPress checks twice a day.
const staleUpdates = 3 * 24 * time.Hour

func issueUpdatesNotChecked(at *time.Time) core.Issue {
	when := "has never checked"
	if at != nil {
		when = "last checked on " + at.Format("2 Jan 2006")
	}
	return warning(core.IssueRejected, "Updates are not known",
		"WordPress "+when+" for updates, so NewsDesk cannot tell whether plugins, themes or WordPress itself need updating. This often means the host blocks connections to wordpress.org, or the site's scheduled tasks do not run.",
		"Ask your site admin to open Dashboard, then Updates, in WordPress, and to check that the site can reach wordpress.org.")
}
