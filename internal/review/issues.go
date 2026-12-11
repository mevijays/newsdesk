package review

import "newsdesk/internal/core"

// Everything here is shown to reviewers and writers: plain words, and a fix they can do.

// Codes of this package only; the UI shows the issue's words and needs no action for them.
const (
	issueNotPending = "not_pending" // the story is not waiting for review
	issueInvalid    = "invalid_note"
)

func problem(code, title, detail, fix string) core.Issue {
	return core.Issue{Code: code, Severity: "error", Title: title, Detail: detail, Fix: fix}
}

func refuse(i core.Issue) error { return &core.IssueError{Issue: i} }

func issueCannotReview() core.Issue {
	return problem(core.IssueCannotPublish, "Your account cannot approve stories",
		"WordPress does not let this account publish, so it cannot approve stories either.",
		"Ask an editor to review the story, or ask your site admin for the Editor role.")
}

func issueNotYours() core.Issue {
	return problem(core.IssueNoWrite, "Your account cannot review other people's stories",
		"WordPress does not let this account change stories written by someone else, so it cannot approve or return them.",
		"Ask an editor to review the story, or ask your site admin for the Editor role.")
}

func issueNotWaiting(p core.Post) core.Issue {
	detail := "This story is not waiting for review any more. Someone may have decided about it already."
	switch {
	case p.WPID == 0:
		detail = "This story is only on this computer. It must be submitted for review on the site first."
	case p.Status != p.RemoteStatus && p.SyncState == core.SyncQueued:
		detail = "A decision about this story is already waiting to be sent."
	}
	return problem(issueNotPending, "This story is not waiting for review", detail,
		"Open the story list to see its present state. A waiting decision can be taken back from the story.")
}

func issueBadDecision() core.Issue {
	return problem(issueInvalid, "Choose how to approve the story",
		"An approved story is either published now, or scheduled for a time.",
		"Choose Approve and publish, or Approve and schedule with a time.")
}

func issueNoteNeeded() core.Issue {
	return problem(issueInvalid, "Say why the story goes back",
		"A returned story needs a note, so that the writer knows what to change.",
		"Write a short note, then return the story.")
}

func issueEmptyNote() core.Issue {
	return problem(issueInvalid, "The note is empty", "There is nothing to send.", "Write a note first.")
}

func issueNoteTooLong() core.Issue {
	return problem(issueInvalid, "The note is too long",
		"A note can have up to 2,000 characters.",
		"Shorten the note. Longer comments belong in the story's text or in an email.")
}

func issueNotOnSite() core.Issue {
	return problem(core.IssueNotSaved, "This story is not on the site yet",
		"The site keeps earlier versions only of stories it has received.",
		"Send the story to the site first. Its earlier versions on this computer are in History.")
}

func issueReconnect() core.Issue {
	return problem(core.IssueBadCredentials, "NewsDesk is not signed in to this site",
		"The connection to the site has to be made again before NewsDesk can read from it.",
		"Open the profile settings and connect to the site again.")
}
