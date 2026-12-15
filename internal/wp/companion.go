package wp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
// Plugin 1.1 tells for each component whether WordPress's last update check
// covered it; for 1.0 every component counts as covered once a check ran.
func (c *Client) CompanionSite(ctx context.Context, cred core.Credentials) (core.CompanionSite, error) {
	var raw json.RawMessage
	if err := c.companion(ctx, cred, http.MethodGet, "site", nil, nil, &raw); err != nil {
		return core.CompanionSite{}, err
	}
	var out core.CompanionSite
	var known struct{ Plugins, Themes []coveredFlag }
	if err := errors.Join(json.Unmarshal(raw, &out), json.Unmarshal(raw, &known)); err != nil {
		return core.CompanionSite{}, fmt.Errorf("the NewsDesk plugin's answer: %w", err)
	}
	checked := out.UpdatesCheckedAt != nil
	covered(out.Plugins, known.Plugins, checked)
	covered(out.Themes, known.Themes, checked)
	return out, nil
}

type coveredFlag struct {
	UpdateKnown *bool `json:"updateKnown"`
}

// covered fills in UpdateKnown where the plugin did not send it.
func covered(list []core.SiteComponent, flags []coveredFlag, checked bool) {
	for i := range list {
		if i >= len(flags) || flags[i].UpdateKnown == nil {
			list[i].UpdateKnown = checked
		}
	}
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
// (the second of since included), oldest first within each page. A zero since
// returns all. It reads every page; see ListNotesPage.
func (c *Client) ListNotes(ctx context.Context, cred core.Credentials, since time.Time) ([]core.RemoteNote, error) {
	out := []core.RemoteNote{}
	cursor := ""
	for range maxNotePages {
		notes, next, err := c.ListNotesPage(ctx, cred, since, cursor, 0)
		if err != nil {
			return nil, err
		}
		out = append(out, notes...)
		if next == "" {
			return out, nil
		}
		cursor = next
	}
	return nil, errors.New("the NewsDesk plugin keeps sending more pages of notes")
}

// maxNotePages bounds ListNotes: 100 posts a page.
const maxNotePages = 10_000

// ListNotesPage returns the notes of one page of posts, taken in the order of
// their newest note, and the cursor of the next page, "" after the last. An
// empty cursor asks for the first page; perPage 0 means the plugin's largest,
// 100 posts. Plugin 1.0 has no pages: it answers with one list of the notes of
// the 500 posts with the newest notes, and next is "".
func (c *Client) ListNotesPage(ctx context.Context, cred core.Credentials, since time.Time, cursor string, perPage int) (notes []core.RemoteNote, next string, err error) {
	q := url.Values{"cursor": {cmp.Or(cursor, "start")}}
	if !since.IsZero() {
		q.Set("since", since.UTC().Format(time.RFC3339))
	}
	if perPage > 0 {
		q.Set("per_page", strconv.Itoa(perPage))
	}
	var raw json.RawMessage
	if err := c.companion(ctx, cred, http.MethodGet, "notes", q, nil, &raw); err != nil {
		return nil, "", err
	}
	var page struct {
		Notes []core.RemoteNote `json:"notes"`
		Next  *string           `json:"next"`
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && trimmed[0] == '[' {
		err = json.Unmarshal(trimmed, &page.Notes)
	} else {
		err = json.Unmarshal(raw, &page)
	}
	if err != nil {
		return nil, "", fmt.Errorf("the NewsDesk plugin's notes: %w", err)
	}
	if page.Notes == nil {
		page.Notes = []core.RemoteNote{}
	}
	if page.Next != nil {
		next = *page.Next
		if next == "" || next == cursor {
			return nil, "", fmt.Errorf("the NewsDesk plugin's notes: the next page is %q after %q", next, cursor)
		}
	}
	return page.Notes, next, nil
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
