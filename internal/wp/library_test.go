package wp

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"newsdesk/internal/core"
)

const libraryItem = `{"id":%d,"source_url":"https://example.com/up/a.jpg","slug":"a","date_gmt":"2026-12-10T16:43:12","mime_type":"image/jpeg",
	"alt_text":"R&amp;D","caption":{"rendered":"<p>Photo: &#8220;Staff&#8221;</p>\n"},
	"media_details":{"width":1600,"height":900,"file":"2026/12/a.jpg","sizes":{"thumbnail":{"source_url":"t.jpg"},"medium":{"source_url":"m.jpg"}}}}`

func TestLibrary(t *testing.T) {
	var q url.Values
	var path string
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		q, path = r.URL.Query(), r.URL.Path
		w.Header().Set("X-WP-Total", "41")
		switch {
		case q.Get("page") == "9":
			answer(400, `{"code":"rest_post_invalid_page_number","message":"x"}`)(w, r)
		case path == "/wp-json/wp/v2/media/7":
			answer(200, fmt.Sprintf(libraryItem, 7))(w, r)
		case path == "/wp-json/wp/v2/media/8":
			answer(404, `{"code":"rest_post_invalid_id","message":"x"}`)(w, r)
		case path == "/wp-json/wp/v2/users":
			answer(200, `[{"id":2,"name":"Ram &amp; Shyam"},{"id":5,"name":"संपादक"}]`)(w, r)
		default:
			answer(200, "["+fmt.Sprintf(libraryItem, 7)+","+fmt.Sprintf(libraryItem, 9)+"]")(w, r)
		}
	}})
	m, err := c.GetMedia(t.Context(), cred, 7)
	want := core.RemoteMedia{ID: 7, SourceURL: "https://example.com/up/a.jpg", Slug: "a", ThumbURL: "m.jpg", FileName: "a.jpg", MIME: "image/jpeg",
		Width: 1600, Height: 900, AltText: "R&D", Caption: "Photo: “Staff”", Date: time.Date(2026, 12, 10, 16, 43, 12, 0, time.UTC)}
	if err != nil || m != want || q.Get("context") != "" {
		t.Errorf("got %+v, %v, %v", m, err, q)
	}
	if _, err := c.GetMedia(t.Context(), cred, 8); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	items, total, err := c.ListMedia(t.Context(), cred, " rally ", 2, 40)
	if err != nil || len(items) != 2 || total != 41 || items[1].ID != 9 {
		t.Errorf("list: %d of %d, %v", len(items), total, err)
	}
	for k, v := range map[string]string{"media_type": "image", "search": "rally", "page": "2", "per_page": "40", "orderby": "date"} {
		if q.Get(k) != v {
			t.Errorf("%s = %q", k, q.Get(k))
		}
	}
	if items, total, err = c.ListMedia(t.Context(), cred, "", 9, 40); err != nil || len(items) != 0 || total != 41 {
		t.Errorf("past the end: %d of %d, %v", len(items), total, err)
	}
	byID, err := c.MediaByIDs(t.Context(), cred, []int64{9, 7, 7, 0})
	if err != nil || len(byID) != 2 || byID[9].ID != 9 || q.Get("include") != "7,9" {
		t.Errorf("by IDs: %v, %v, %v", byID, err, q)
	}
	names, err := c.UserNames(t.Context(), cred, []int64{5, 2, 3})
	if err != nil || names[2] != "Ram & Shyam" || names[5] != "संपादक" || len(names) != 2 || q.Get("include") != "2,3,5" {
		t.Errorf("names: %v, %v, %v", names, err, q)
	}
	if got, err := c.UserNames(t.Context(), cred, nil); err != nil || len(got) != 0 {
		t.Errorf("no IDs: %v %v", got, err)
	}
}

func TestListPostsSearchAndAuthor(t *testing.T) {
	var q url.Values
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		q = r.URL.Query()
		answer(200, `[]`)(w, r)
	}})
	if _, _, err := c.ListPosts(t.Context(), cred, core.RemoteQuery{Search: " चुनाव ", AuthorID: 4}); err != nil || q.Get("search") != "चुनाव" || q.Get("author") != "4" {
		t.Errorf("%v %v", q, err)
	}
	if _, _, err := c.ListPosts(t.Context(), cred, core.RemoteQuery{}); err != nil || q.Has("search") || q.Has("author") {
		t.Errorf("%v %v", q, err)
	}
}

func TestCannotPublish(t *testing.T) {
	_, err := clientFor(web{"https://example.com": answer(403, `{"code":"rest_cannot_publish","message":"Sorry"}`)}).UpdatePost(t.Context(), cred, 3, core.PostWrite{Status: new("publish")})
	wantIssue(t, err, core.IssueCannotPublish)
}

func TestClockOffset(t *testing.T) {
	ahead := 90 * time.Second
	c := clientFor(web{"https://example.com": func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(ahead).UTC().Format(http.TimeFormat))
		if r.URL.Query().Get("cached") != "" {
			w.Header().Set("Date", "Mon, 02 Jan 2006 15:04:05 GMT")
			w.Header().Set("Age", "100")
		}
		answer(200, `[]`)(w, r)
	}})
	if _, ok := c.ClockOffset(cred.RestURL); ok {
		t.Fatal("offset before any answer")
	}
	if _, _, err := c.ListPosts(t.Context(), cred, core.RemoteQuery{}); err != nil {
		t.Fatal(err)
	}
	d, ok := c.ClockOffset("https://example.com/?rest_route=/")
	if !ok || (d-ahead).Abs() > 1500*time.Millisecond {
		t.Errorf("offset %v, %v", d, ok)
	}
	if _, ok := c.ClockOffset("https://other.example.com/wp-json/"); ok {
		t.Error("offset of another site")
	}
	c2 := clientFor(web{"https://example.com": answer(200, `[]`)})
	if _, _, err := c2.ListPosts(t.Context(), cred, core.RemoteQuery{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c2.ClockOffset(cred.RestURL); ok {
		t.Error("offset without a Date header")
	}
}
