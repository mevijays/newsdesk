package syncer

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // Windows has no time zone files

	"newsdesk/internal/core"
	"newsdesk/internal/wp"
)

// Everything here is shown to writers: plain words, and always a fix they can do.

func problem(code, title, detail, fix string) core.Issue {
	return core.Issue{Code: code, Severity: "error", Title: title, Detail: detail, Fix: fix}
}

func warning(code, title, detail, fix string) *core.Issue {
	return &core.Issue{Code: code, Severity: "warning", Title: title, Detail: detail, Fix: fix}
}

func refuse(i core.Issue) error { return &core.IssueError{Issue: i} }

func issueUnreachable() core.Issue {
	return problem(core.IssueUnreachable, "The site cannot be reached",
		"This computer is offline, or the site does not answer.",
		"Nothing is lost. NewsDesk keeps your work and sends it as soon as the site answers again.")
}

func issueNoPassword() core.Issue {
	return problem(core.IssueBadCredentials, "NewsDesk has no password for this site",
		"The application password for this profile is missing on this computer.",
		"Open the profile settings and connect to the site again.")
}

func issueConflict(fields []string) core.Issue {
	what := "it"
	if len(fields) > 0 {
		what = "its " + strings.Join(fields, ", ")
	}
	return problem(core.IssueConflict, "Changed here and on the site",
		"Someone changed "+what+" on the site after your last sync, and the story was changed here too. Nothing has been overwritten.",
		"Compare the two versions, then keep yours, take the site's, or keep both as separate stories.")
}

func issueTrashedThere() core.Issue {
	return problem(core.IssueRemoteGone, "The story was moved to the trash on the site",
		"Someone moved this story to the trash on the site. Your changes here are kept.",
		"Send the story again to bring it back from the trash, or move it to the trash here as well.")
}

func issueDeletedThere() core.Issue {
	return problem(core.IssueRemoteGone, "The story was deleted on the site",
		"The story no longer exists on the site. Your text is kept here.",
		"Send the story again to put it on the site as a new story, or move it to the trash here.")
}

func whenText(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("2 Jan 2006, 15:04 MST")
}

func clockNote(known bool) string {
	if known {
		return " Times were compared with the site's own clock."
	}
	return " NewsDesk could not read the site's clock and used this computer's clock; if that clock is wrong, check the time in your system settings."
}

func issueMissedSchedule(due time.Time, loc *time.Location, clockKnown bool) core.Issue {
	return problem(core.IssueMissedSchedule, "The publishing time has passed",
		"This story was to go live at "+whenText(due, loc)+", but the site could not be reached until after that time. Nothing was published."+clockNote(clockKnown),
		"Choose Publish now, or set a new time and schedule the story again.")
}

func warnPublishedLate(due time.Time, loc *time.Location) *core.Issue {
	return warning(core.IssueMissedSchedule, "Published later than planned",
		"This story was to go live at "+whenText(due, loc)+". The site could not be reached in time, so it was published as soon as possible, as your settings say.",
		"Nothing to do. To be asked next time instead, change \"Missed schedule\" in Settings.")
}

func issueTooSoon(clockKnown bool) core.Issue {
	return problem(core.IssueMissedSchedule, "That time is too close",
		"A story can only be scheduled at least one minute ahead."+clockNote(clockKnown),
		"Pick a later time, or choose Publish now.")
}

func issueNotPublished(due time.Time, loc *time.Location) *core.Issue {
	return warning(core.IssueNotPublished, "WordPress has not published this story yet",
		"It was due at "+whenText(due, loc)+". WordPress publishes scheduled stories only when its scheduler (WP-Cron) runs, which usually happens when someone visits the site. On a quiet site, or one with WP-Cron switched off, this can be late.",
		"Choose Publish now to put it live at once. To stop this from happening, ask your site admin to run WordPress's cron from a real server cron job.")
}

func issueMediaMissing(name string) core.Issue {
	if name == "" {
		name = "An image"
	} else {
		name = "The image \"" + name + "\""
	}
	return problem(core.IssueMediaMissing, "An image in this story is missing",
		name+" is no longer on this computer, so it cannot be sent to the site.",
		"Open the story, remove that image or add it again, and send the story again.")
}

func issueCategoryGone() core.Issue {
	return problem(core.IssueRejected, "A category no longer exists",
		"One of the categories chosen for this story has been removed from the site.",
		"Open the story, choose its categories again, and send it again.")
}

func issueEmpty() core.Issue {
	return problem(core.IssueRejected, "The story is empty",
		"WordPress does not accept a story without a title, text or excerpt.",
		"Write a headline or some text first.")
}

func issueCannotPublish() core.Issue {
	return problem(core.IssueCannotPublish, "Your account cannot publish",
		"WordPress does not let this account publish, schedule or make stories private.",
		"Submit the story for review instead, or ask your site admin for the Author or Editor role.")
}

func issueCannotEditPublished() core.Issue {
	return problem(core.IssueNoWrite, "Your account cannot change published stories",
		"This story is live on the site, and WordPress does not let this account change live stories.",
		"Ask an editor to make the change, or ask your site admin for the Author or Editor role.")
}

func issueCannotEditOthers() core.Issue {
	return problem(core.IssueNoWrite, "This story belongs to someone else",
		"WordPress does not let this account change other people's stories.",
		"Ask an editor to make the change, or make a copy and send that as your own story.")
}

func issueRejected(err error) core.Issue {
	said := ""
	if e, ok := errors.AsType[*wp.APIError](err); ok && e.Message != "" {
		said = " The site said: \"" + e.Message + "\""
	}
	return problem(core.IssueRejected, "The site refused the story",
		"WordPress did not accept this story."+said,
		"Check the story for anything unusual, such as a very large image, and send it again. If it keeps happening, tell your site admin.")
}

func issueServerFailed(err error) core.Issue {
	i := issueRejected(err)
	i.Title = "The site keeps failing"
	i.Detail = "The site had an error several times while receiving this story. " + i.Detail
	i.Fix = "Try again later with Retry. If it keeps happening, tell your site admin; the cause is usually in the site's PHP error log."
	return i
}

func warnStatus(want, got string) *core.Issue {
	return warning(core.IssueRejected, "The site saved the story with another status",
		fmt.Sprintf("NewsDesk asked for \"%s\", but the site saved it as \"%s\". A plugin or the site's settings may do this.", statusName(want), statusName(got)),
		"Check the story on the site. Ask your site admin if this is not expected.")
}

// warnStatusKept: someone changed the status on the site after the last sync,
// for example the desk took the story down. Their decision stays.
func warnStatusKept(want, got string) *core.Issue {
	return warning(core.IssueRejected, "Someone changed the status on the site",
		fmt.Sprintf("Your changes were sent, but the story stays \"%s\": someone set that on the site after your last sync, and NewsDesk does not undo it by itself.", statusName(got)),
		fmt.Sprintf("If it should be %s, check with your desk, then choose that again and send it.", statusName(want)))
}

func warnDropped(what string) *core.Issue {
	return warning(core.IssueRejected, "The site left out the "+what,
		"The story was saved, but WordPress did not accept its "+what+". It may have been removed from the site meanwhile.",
		"Open the story, choose the "+what+" again, and send it again.")
}

func warnStuck() *core.Issue {
	return warning(core.IssueUnreachable, "The site keeps breaking off",
		"The site answers, but the connection breaks every time this story is sent. Very large images are a common cause.",
		"NewsDesk keeps trying. If it does not get through, make the images smaller, or ask your site admin about upload limits and time limits.")
}

func statusName(s string) string {
	switch s {
	case core.StatusPublish:
		return "published"
	case core.StatusFuture:
		return "scheduled"
	case core.StatusPending:
		return "pending review"
	}
	return s
}

// location is the site's time zone, for times in messages.
func location(p core.Profile) *time.Location {
	if p.Timezone != "" {
		if loc, err := time.LoadLocation(p.Timezone); err == nil {
			return loc
		}
	}
	return time.FixedZone(fmt.Sprintf("UTC%+g", p.GMTOffset), int(p.GMTOffset*3600))
}

// warnReadOnly: the site has the story in a state this account may not edit,
// such as a contributor's story the desk published.
func warnReadOnly(status string) *core.Issue {
	return warning(core.IssueNoWrite, "Your account can no longer edit this story",
		fmt.Sprintf("It is \"%s\" on the site now, and WordPress lets only editors change it. The text here is your last version; the desk may have changed it on the site.", statusName(status)),
		"Ask an editor if something needs changing.")
}
