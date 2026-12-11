package wp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"newsdesk/internal/core"
)

// The NewsDesk companion plugin, namespace newsdesk/v1 (companion/ in this
// repository). Without it every call returns *core.IssueError with
// core.IssueNoCompanion; a refusal by the plugin's permission checks is
// core.IssueNotPermitted.

const companionPath = companionNS + "/"

// CompanionSite returns the plugin version, the features this account may use
// and, for accounts that may activate plugins, versions and stored updates.
func (c *Client) CompanionSite(ctx context.Context, cred core.Credentials) (core.CompanionSite, error) {
	var out core.CompanionSite
	err := c.companion(ctx, cred, http.MethodGet, "site", nil, nil, &out)
	return out, err
}

// CompanionUsers lists accounts with a valid login session. Needs list_users.
func (c *Client) CompanionUsers(ctx context.Context, cred core.Credentials) ([]core.SiteUser, error) {
	var out []core.SiteUser
	if err := c.companion(ctx, cred, http.MethodGet, "users", nil, nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []core.SiteUser{}
	}
	return out, nil
}

// GetPostLock tells whether another account has the post open in WordPress.
func (c *Client) GetPostLock(ctx context.Context, cred core.Credentials, postID int64) (core.PostLock, error) {
	var out core.PostLock
	err := c.companion(ctx, cred, http.MethodGet, companionPost(postID, "lock"), nil, nil, &out)
	return out, err
}

// TakePostLock marks the post as edited by this account, unless another account
// holds it; the answer then names that account.
func (c *Client) TakePostLock(ctx context.Context, cred core.Credentials, postID int64) (core.PostLock, error) {
	var out core.PostLock
	err := c.companion(ctx, cred, http.MethodPost, companionPost(postID, "lock"), nil, nil, &out)
	return out, err
}

// ListNotes returns review notes on posts this account may edit, from since on
// (the second of since included), oldest first. A zero since returns all.
func (c *Client) ListNotes(ctx context.Context, cred core.Credentials, since time.Time) ([]core.RemoteNote, error) {
	q := url.Values{}
	if !since.IsZero() {
		q.Set("since", since.UTC().Format(time.RFC3339))
	}
	var out []core.RemoteNote
	if err := c.companion(ctx, cred, http.MethodGet, "notes", q, nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []core.RemoteNote{}
	}
	return out, nil
}

// AddNote adds a note of kind note, returned or approved. Returned and approved
// need publish_posts and edit_others_posts. The plugin answers a repeat of the
// same note by the same account within ten minutes with the first one, so a
// request whose answer was lost may be sent again.
func (c *Client) AddNote(ctx context.Context, cred core.Credentials, postID int64, kind, body string) (core.RemoteNote, error) {
	var out core.RemoteNote
	in := map[string]string{"kind": kind, "body": body}
	err := c.companion(ctx, cred, http.MethodPost, companionPost(postID, "notes"), nil, in, &out)
	return out, err
}

func companionPost(id int64, what string) string {
	return "posts/" + strconv.FormatInt(id, 10) + "/" + what
}

// companion calls a route of the plugin and explains its two own failures.
func (c *Client) companion(ctx context.Context, cred core.Credentials, method, path string, q url.Values, in, out any) error {
	_, err := c.call(ctx, cred, method, companionPath+path, q, in, out)
	e, ok := errors.AsType[*APIError](err)
	switch {
	case !ok:
		return err
	case e.Code == "rest_no_route":
		return &core.IssueError{Issue: issueNoCompanion(), Err: e}
	case e.Status == http.StatusForbidden && e.Code != "" && !e.anonymous: // a firewall's block page has no code
		return &core.IssueError{Issue: issueNotPermitted(e), Err: e}
	}
	return err
}

func issueNoCompanion() core.Issue {
	return core.Issue{Code: core.IssueNoCompanion, Severity: "warning", Title: "The NewsDesk plugin is not on this site",
		Detail: "This needs the free NewsDesk Companion plugin on the WordPress site. Everything else in NewsDesk works without it.",
		Fix:    "Ask your site admin to install and activate NewsDesk Companion. NewsDesk can give you the plugin file to pass on, under Profiles. Afterwards choose Refresh on this site's profile."}
}

func issueNotPermitted(e *APIError) core.Issue {
	i := errorIssue(core.IssueNotPermitted, "Your account may not see this",
		"WordPress does not let this account see or change this.",
		"Ask your site admin, or someone with a role that allows it.")
	if e.Message != "" {
		i.Detail += " The site said: \"" + e.Message + "\""
	}
	return i
}
