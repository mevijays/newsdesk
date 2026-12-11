package wp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"newsdesk/internal/core"
)

const revisionFields = "id,author,date_gmt,title,content,excerpt"

type wireRevision struct {
	ID      int64   `json:"id"`
	Author  int64   `json:"author"`
	DateGMT *string `json:"date_gmt"`
	Title   rawText `json:"title"`
	Content rawText `json:"content"`
	Excerpt rawText `json:"excerpt"`
}

// ListRevisions returns up to 20 revisions of a post, newest first, with raw
// content. Since WordPress 3.6 the newest revision is the post as it is now.
func (c *Client) ListRevisions(ctx context.Context, cred core.Credentials, postID int64) ([]core.RemoteRevision, error) {
	v := url.Values{
		"context": {"edit"}, "per_page": {"20"}, "page": {"1"}, "orderby": {"date"}, "order": {"desc"}, "_fields": {revisionFields},
	}
	var wire []wireRevision
	_, err := c.call(ctx, cred, http.MethodGet, postPath(postID)+"/revisions", v, nil, &wire)
	if err != nil {
		return nil, revisionError(err)
	}
	out := make([]core.RemoteRevision, 0, len(wire))
	for _, w := range wire {
		if w.ID == 0 || w.Content.Raw == nil {
			return nil, errors.New("the site did not send the editable text of the story's revisions")
		}
		out = append(out, core.RemoteRevision{ID: w.ID, AuthorID: w.Author, Date: parseGMT(w.DateGMT),
			Title: w.Title.text(), Content: w.Content.text(), Excerpt: w.Excerpt.text()})
	}
	return out, nil
}

// revisionError explains a refusal as "may not see this": WordPress shows
// revisions only to accounts that may edit the story.
func revisionError(err error) error {
	e, ok := errors.AsType[*APIError](err)
	switch {
	case !ok:
		return err
	case e.Code == "rest_post_invalid_parent":
		return fmt.Errorf("%w: %w", core.ErrNotFound, err)
	case e.Status != http.StatusForbidden || !strings.HasPrefix(e.Code, "rest_cannot_") && !strings.HasPrefix(e.Code, "rest_forbidden"):
		return err // not WordPress's refusal: a firewall, or a sign-in problem explained already
	}
	return &core.IssueError{Issue: errorIssue(core.IssueNotPermitted, "You may not see this story's earlier versions",
		"WordPress shows a story's earlier versions only to accounts that may edit it.",
		"Ask an editor to compare the versions, or ask your site admin for a role that may edit this story."), Err: e}
}
