package wp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestListRevisions(t *testing.T) {
	var q url.Values
	var path string
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		q, path = r.URL.Query(), r.URL.Path
		answer(200, `[{"id":31,"author":4,"date_gmt":"2026-12-10T10:00:00","title":{"raw":"नया"},"content":{"raw":"<p>b</p>"},"excerpt":{"raw":""}},
			{"id":30,"author":9,"date_gmt":"2026-12-09T08:00:00","title":{"raw":"Old"},"content":{"raw":"<p>a</p>"},"excerpt":{"raw":"x"}}]`)(w, r)
	}})
	revs, err := c.ListRevisions(t.Context(), cred, 12)
	if err != nil || len(revs) != 2 {
		t.Fatalf("got %+v, %v", revs, err)
	}
	if path != "/wp-json/wp/v2/posts/12/revisions" {
		t.Errorf("path %s", path)
	}
	for k, want := range map[string]string{"context": "edit", "per_page": "20", "orderby": "date", "order": "desc"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	want := core.RemoteRevision{ID: 31, AuthorID: 4, Date: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC), Title: "नया", Content: "<p>b</p>"}
	if revs[0] != want || revs[1].Excerpt != "x" || revs[1].AuthorID != 9 {
		t.Errorf("got %+v", revs)
	}
}

func TestListRevisionsErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		check  func(error) bool
	}{
		{403, `{"code":"rest_cannot_read","message":"Sorry, you are not allowed to view revisions of this post."}`, func(err error) bool {
			e, ok := errors.AsType[*core.IssueError](err)
			return ok && e.Issue.Code == core.IssueNotPermitted && e.Issue.Fix != ""
		}},
		{404, `{"code":"rest_post_invalid_parent","message":"Invalid post parent ID."}`, func(err error) bool { return errors.Is(err, core.ErrNotFound) }},
		{503, `<html>busy</html>`, func(err error) bool { return errors.Is(err, core.ErrOffline) }},
		{403, `<html>Blocked by the firewall</html>`, func(err error) bool {
			e, ok := errors.AsType[*core.IssueError](err)
			return ok && e.Issue.Code != core.IssueNotPermitted
		}},
		{200, `[{"id":3,"content":{"rendered":"x"}}]`, func(err error) bool { return err != nil }},
	} {
		c := clientFor(web{"https://example.com": answer(tc.status, tc.body)})
		if _, err := c.ListRevisions(t.Context(), cred, 12); !tc.check(err) {
			t.Errorf("%d %s: got %v", tc.status, tc.body, err)
		}
	}
}

// TestLiveRevisions: WordPress keeps a revision per change of the text, with its
// author; contributors may read their own story's revisions but not others'.
func TestLiveRevisions(t *testing.T) {
	onLiveSites(t, func(t *testing.T, l live) {
		if !l.secure {
			t.Skip("once per site is enough")
		}
		ctx := t.Context()
		p, err := l.client.CreatePost(ctx, l.cred("contributor"), core.PostWrite{Title: new("Rev " + unique()), Content: new("<p>पहला</p>"), Status: new("draft")})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := l.client.call(context.Background(), l.cred("admin"), http.MethodDelete, postPath(p.ID), url.Values{"force": {"true"}}, nil, nil); err != nil {
				t.Errorf("delete post %d: %v", p.ID, err)
			}
		})
		if _, err := l.client.UpdatePost(ctx, l.cred("contributor"), p.ID, core.PostWrite{Content: new("<p>दूसरा</p>"), Status: new("pending")}); err != nil {
			t.Fatal(err)
		}
		if _, err := l.client.UpdatePost(ctx, l.cred("editor"), p.ID, core.PostWrite{Content: new("<p>third, by the desk</p>")}); err != nil {
			t.Fatal(err)
		}
		editor, err := l.client.Me(ctx, l.cred("editor"))
		if err != nil {
			t.Fatal(err)
		}
		revs, err := l.client.ListRevisions(ctx, l.cred("editor"), p.ID)
		if err != nil || len(revs) < 2 {
			t.Fatalf("got %d revisions, %v", len(revs), err)
		}
		if revs[0].Content != "<p>third, by the desk</p>" || revs[0].AuthorID != editor.ID || revs[1].Content != "<p>दूसरा</p>" || revs[1].AuthorID == editor.ID {
			t.Errorf("newest first, with authors: %+v", revs[:2])
		}
		if !revs[0].Date.After(time.Now().Add(-time.Hour)) || revs[0].Date.After(time.Now().Add(time.Hour)) {
			t.Errorf("date %v", revs[0].Date)
		}
		if _, err := l.client.ListRevisions(ctx, l.cred("author"), p.ID); err == nil {
			t.Error("an author read the revisions of someone else's story")
		} else if e, ok := errors.AsType[*core.IssueError](err); !ok || e.Issue.Code != core.IssueNotPermitted {
			t.Errorf("author: %v", err)
		}
		if _, err := l.client.ListRevisions(ctx, l.cred("editor"), 99999999); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("missing post: %v", fmt.Sprint(err))
		}
	})
}
