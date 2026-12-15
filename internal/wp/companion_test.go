package wp

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestCompanionAnswers(t *testing.T) {
	var got *http.Request
	var body map[string]any
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		got, body = r, nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		routes(map[string]http.HandlerFunc{
			"/wp-json/newsdesk/v1/site": answer(200, `{"version":"1.0.0","wpVersion":"","plugins":null,"themes":null,"features":["notes","lock"]}`),
			"/wp-json/newsdesk/v1/users": answer(200, `[{"id":3,"displayName":"Ravi","roles":["author"],"avatarUrl":"",`+
				`"lastSeen":"2026-12-11T07:35:00Z","loginAt":null,"sessions":2}]`),
			"/wp-json/newsdesk/v1/posts/9/lock":  answer(200, `{"known":true,"held":true,"userId":3,"name":"Ravi","since":"2026-12-11T07:36:10Z"}`),
			"/wp-json/newsdesk/v1/notes":         answer(200, `[]`),
			"/wp-json/newsdesk/v1/posts/9/notes": answer(201, `{"id":41,"postId":9,"authorId":3,"author":"Ravi","kind":"returned","body":"फिर से","date":"2026-12-11T07:36:10Z"}`),
		})(w, r)
	}})
	ctx := t.Context()

	site, err := c.CompanionSite(ctx, cred)
	if err != nil || site.Version != "1.0.0" || site.Plugins != nil || fmt.Sprint(site.Features) != "[notes lock]" {
		t.Errorf("site %+v, %v", site, err)
	}
	users, err := c.CompanionUsers(ctx, cred)
	if err != nil || len(users) != 1 || users[0].LoginAt != nil || !users[0].LastSeen.Equal(time.Date(2026, 12, 11, 7, 35, 0, 0, time.UTC)) {
		t.Errorf("users %+v, %v", users, err)
	}
	lock, err := c.TakePostLock(ctx, cred, 9)
	if err != nil || got.Method != http.MethodPost || !lock.Known || !lock.Held || lock.Name != "Ravi" || lock.Since == nil {
		t.Errorf("lock %+v, %s, %v", lock, got.Method, err)
	}
	if lock, err = c.GetPostLock(ctx, cred, 9); err != nil || got.Method != http.MethodGet || !lock.Held {
		t.Errorf("get lock %+v, %v", lock, err)
	}
	since := time.Date(2026, 12, 11, 13, 0, 0, 0, time.FixedZone("IST", 19800))
	notes, err := c.ListNotes(ctx, cred, since)
	if err != nil || notes == nil || len(notes) != 0 || got.URL.Query().Get("since") != "2026-12-11T07:30:00Z" {
		t.Errorf("notes %v, query %s, %v", notes, got.URL.RawQuery, err)
	}
	if _, err = c.ListNotes(ctx, cred, time.Time{}); err != nil || got.URL.Query().Has("since") {
		t.Errorf("all notes asked with %s, %v", got.URL.RawQuery, err)
	}
	note, err := c.AddNote(ctx, cred, 9, core.NoteReturned, "फिर से")
	if err != nil || note.ID != 41 || note.PostID != 9 || note.Body != "फिर से" || fmt.Sprint(body) != "map[body:फिर से kind:returned]" {
		t.Errorf("note %+v sent %v, %v", note, body, err)
	}
}

func TestCompanionFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string // issue code, or "" for an error that is not an issue
		gone   bool
	}{
		{"plugin missing", 404, `{"code":"rest_no_route","message":"No route was found matching the URL and request method.","data":{"status":404}}`, core.IssueNoCompanion, false},
		{"refused by the plugin", 403, `{"code":"rest_forbidden","message":"Sorry, you are not allowed to see who is signed in.","data":{"status":403}}`, core.IssueNotPermitted, false},
		{"refused by a firewall", 403, `<html>Wordfence blocked this</html>`, core.IssueRESTBlocked, false},
		{"not signed in", 401, `{"code":"rest_forbidden","message":"Sorry.","data":{"status":401}}`, core.IssueBadCredentials, false},
		{"post gone", 404, `{"code":"rest_post_invalid_id","message":"Invalid post ID.","data":{"status":404}}`, "", true},
		{"site down", 503, `<html>maintenance</html>`, core.IssueUnreachable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := clientFor(web{"https://example.com": routes(map[string]http.HandlerFunc{
				"/wp-json/":                         answer(200, indexJSON("https://example.com", "", true)),
				"/wp-json/wp/v2/users/me":           answer(200, `{"id":1}`),
				"/wp-json/newsdesk/v1/users":        answer(tc.status, tc.body),
				"/wp-json/newsdesk/v1/posts/9/lock": answer(tc.status, tc.body),
			})})
			_, err := c.CompanionUsers(t.Context(), cred)
			_, err2 := c.GetPostLock(t.Context(), cred, 9)
			for _, err := range []error{err, err2} {
				if tc.code != "" {
					i := wantIssue(t, err, tc.code)
					if tc.code == core.IssueNotPermitted && i.Severity != "error" {
						t.Errorf("issue %+v", i)
					}
				}
				if errors.Is(err, core.ErrNotFound) != tc.gone {
					t.Errorf("not found = %v: %v", !tc.gone, err)
				}
			}
		})
	}
}

func TestSEOField(t *testing.T) {
	var sent map[string]any
	reply := `{"id":7,"title":{"raw":"T"},"content":{"raw":""},"excerpt":{"raw":""},"slug":"t","status":"draft",` +
		`"newsdesk_seo":{"plugin":"yoast","title":"शीर्षक %%sep%%","description":"D","focusKeyword":"k"}}`
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			sent = nil
			_ = json.NewDecoder(r.Body).Decode(&sent)
		}
		answer(200, reply)(w, r)
	}})
	p, err := c.UpdatePost(t.Context(), cred, 7, core.PostWrite{SEO: &core.SEOFields{Plugin: "rankmath", Title: "A", Description: "", FocusKeyword: "b"}})
	if err != nil || fmt.Sprint(sent) != "map[newsdesk_seo:map[description: focusKeyword:b title:A]]" {
		t.Errorf("sent %v, %v", sent, err)
	}
	if p.SEO == nil || *p.SEO != (core.SEOFields{Plugin: "yoast", Title: "शीर्षक %%sep%%", Description: "D", FocusKeyword: "k"}) {
		t.Errorf("read %+v", p.SEO)
	}
	if _, err := c.UpdatePost(t.Context(), cred, 7, core.PostWrite{Title: new("x")}); err != nil || sent["newsdesk_seo"] != nil {
		t.Errorf("SEO sent without being set: %v", sent)
	}
	reply = `{"id":7,"title":{"raw":"T"},"content":{"raw":""},"newsdesk_seo":null}`
	if p, err := c.GetPost(t.Context(), cred, 7); err != nil || p.SEO != nil {
		t.Errorf("null SEO read as %+v, %v", p.SEO, err)
	}
}

// Plugin 1.1 answers with pages; 1.0 ignores the cursor and sends one list.
func TestNotesArePaged(t *testing.T) {
	var asked []string
	pages := map[string]string{
		"start":        `{"notes":[{"id":1,"postId":9,"body":"a","date":"2026-12-11T07:00:00Z"}],"next":"1765436400-9"}`,
		"1765436400-9": `{"notes":[{"id":2,"postId":12,"body":"b","date":"2026-12-11T07:00:00Z"},{"id":3,"postId":12,"body":"c","date":"2026-12-11T08:00:00Z"}],"next":null}`,
	}
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		asked = append(asked, q.Get("cursor")+" "+q.Get("per_page"))
		routes(map[string]http.HandlerFunc{"/wp-json/newsdesk/v1/notes": answer(200, pages[q.Get("cursor")])})(w, r)
	}})
	notes, next, err := c.ListNotesPage(t.Context(), cred, time.Time{}, "", 7)
	if err != nil || len(notes) != 1 || next != "1765436400-9" || asked[0] != "start 7" {
		t.Fatalf("first page %+v, next %q, %v, asked %v", notes, next, err, asked)
	}
	all, err := c.ListNotes(t.Context(), cred, time.Time{})
	if err != nil || len(all) != 3 || all[2].ID != 3 || fmt.Sprint(asked[1:]) != "[start  1765436400-9 ]" {
		t.Fatalf("all %+v, %v, asked %v", all, err, asked)
	}

	// The old plugin: one list, no next page.
	pages["start"] = `[{"id":5,"postId":9,"body":"old","date":"2026-12-11T07:00:00Z"}]`
	if notes, next, err = c.ListNotesPage(t.Context(), cred, time.Time{}, "", 0); err != nil || len(notes) != 1 || next != "" {
		t.Errorf("old plugin %+v, next %q, %v", notes, next, err)
	}
	// A cursor that does not move would loop for ever.
	pages["start"] = `{"notes":[],"next":"start"}`
	if _, err = c.ListNotes(t.Context(), cred, time.Time{}); err == nil {
		t.Error("a page that points to itself was followed")
	}
}

func TestUpdateKnownPerComponent(t *testing.T) {
	body := ""
	c := clientFor(web{"https://example.com": routes(map[string]http.HandlerFunc{
		"/wp-json/newsdesk/v1/site": func(w http.ResponseWriter, r *http.Request) { answer(200, body)(w, r) },
	})})
	for _, tc := range []struct{ name, body, want string }{
		{"plugin 1.1", `{"version":"1.1.0","plugins":[{"slug":"a/a","updateKnown":true},{"slug":"paid/paid","updateKnown":false}],"themes":[{"slug":"t","updateKnown":true}],"updatesCheckedAt":"2026-12-11T07:00:00Z"}`, "[true false] [true]"},
		{"plugin 1.0, checked", `{"version":"1.0.0","plugins":[{"slug":"a/a"},{"slug":"b/b"}],"themes":[{"slug":"t"}],"updatesCheckedAt":"2026-12-11T07:00:00Z"}`, "[true true] [true]"},
		{"plugin 1.0, never checked", `{"version":"1.0.0","plugins":[{"slug":"a/a"}],"themes":[],"updatesCheckedAt":null}`, "[false] []"},
	} {
		body = tc.body
		site, err := c.CompanionSite(t.Context(), cred)
		var p, th []bool
		for _, x := range site.Plugins {
			p = append(p, x.UpdateKnown)
		}
		for _, x := range site.Themes {
			th = append(th, x.UpdateKnown)
		}
		if got := fmt.Sprint(p) + " " + fmt.Sprint(th); err != nil || got != tc.want {
			t.Errorf("%s: %s, %v", tc.name, got, err)
		}
	}
}
