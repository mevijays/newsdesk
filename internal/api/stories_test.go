package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

// newStoryEnv uses the real store with two profiles: p1 (ann) and p2 (bob).
func newStoryEnv(t *testing.T) *env {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "newsdesk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	e := newEnvWith(t, db)
	for _, p := range []core.Profile{
		{ID: "p1", Label: "One", SiteURL: "https://news.example", RestURL: "https://news.example/wp-json/", User: core.RemoteUser{ID: 7, Username: "ann", DisplayName: "Ann"}},
		{ID: "p2", Label: "Two", SiteURL: "https://other.example", RestURL: "https://other.example/wp-json/", User: core.RemoteUser{ID: 8, Username: "bob"}},
	} {
		if err := db.SaveProfile(t.Context(), p); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *env) newPost(profile, body string) core.Post {
	e.t.Helper()
	var p core.Post
	e.api("POST", "/api/profiles/"+profile+"/posts", body, 201, &p)
	return p
}

func (e *env) patch(p core.Post, fields string) core.Post {
	e.t.Helper()
	var out core.Post
	e.api("PATCH", "/api/posts/"+p.ID, fmt.Sprintf(`{"revision":%d%s}`, p.Revision, fields), 200, &out)
	return out
}

func (e *env) versions(id string) []core.PostVersion {
	e.t.Helper()
	var out struct{ Items []core.PostVersion }
	e.api("GET", "/api/posts/"+id+"/versions", "", 200, &out)
	return out.Items
}

// The contract and the registered routes must list the same /api routes.
func TestRoutesMatchContract(t *testing.T) {
	b, err := os.ReadFile("../../contracts/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var contract []string
	path := ""
	for _, line := range strings.Split(string(b), "\n") {
		if m := regexp.MustCompile(`^  (/api/\S+):(.*)$`).FindStringSubmatch(line); m != nil {
			path = m[1]
			line = m[2]
		} else if !strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "      ") {
			if !strings.HasPrefix(line, "    ") {
				path = ""
			}
			continue
		}
		for _, m := range regexp.MustCompile(`(?:^ {4}|[{,] )(get|post|put|patch|delete):`).FindAllStringSubmatch(line, -1) {
			if path != "" {
				contract = append(contract, strings.ToUpper(m[1])+" "+wildcard.ReplaceAllString(path, "x"))
			}
		}
	}
	var registered []string
	for _, r := range apiRoutes {
		if !strings.HasSuffix(r, "unknown") {
			registered = append(registered, r)
		}
	}
	slices.Sort(contract)
	if !slices.Equal(contract, registered) {
		t.Fatalf("contract:\n%s\nregistered:\n%s", strings.Join(contract, "\n"), strings.Join(registered, "\n"))
	}
}

func TestCreateAndList(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"पहली ख़बर","content":"<!-- wp:paragraph --><p>नमस्ते दुनिया</p><!-- /wp:paragraph -->","tags":[" a ","A","b",""],"categories":[3,3,4],"meta":{ "language" : "hi" }}`)
	if p.Status != "draft" || p.SyncState != "local" || p.AuthorID != 7 || p.AuthorName != "Ann" || p.Revision < 1 || p.WPID != 0 ||
		!slices.Equal(p.Tags, []string{"a", "b"}) || !slices.Equal(p.Categories, []int64{3, 4}) || string(p.Meta) != `{"language":"hi"}` || p.Format != "standard" {
		t.Fatalf("%+v", p)
	}
	empty := e.newPost("p1", `{}`)
	if w := e.do(e.apiRequest("GET", "/api/posts/"+empty.ID, "")); !strings.Contains(w.Body.String(), `"categories":[],"tags":[]`) || !strings.Contains(w.Body.String(), `"meta":{}`) {
		t.Fatal(w.Body)
	}
	e.newPost("p2", `{"title":"Bob's"}`)
	if e.sync.changes("p1") != 2 || e.sync.changes("p2") != 1 {
		t.Fatalf("changes %v", e.sync.changed)
	}

	var page core.PostPage
	e.api("GET", "/api/profiles/p1/posts?status=draft&status=pending&sync=local&search=नमस्ते&sort=title&asc=1&limit=10&offset=0", "", 200, &page)
	if page.Total != 1 || page.Items[0].ID != p.ID || page.Items[0].Content != "" {
		t.Fatalf("%+v", page)
	}
	e.api("GET", "/api/profiles/p2/posts", "", 200, &page)
	if page.Total != 1 || page.Items[0].ProfileID != "p2" {
		t.Fatal("profiles mixed")
	}
	if b := e.do(e.apiRequest("GET", "/api/profiles/p1/posts?search=zzzz", "")).Body.String(); !strings.Contains(b, `"items":[]`) {
		t.Fatal(b)
	}
	for _, q := range []string{"status=gone", "sync=x", "sort=random", "asc=2", "limit=0", "limit=201", "offset=-1", "author=x", "category=0",
		"limit=1&limit=2", "unknown=1", "search=" + strings.Repeat("x", 201), "%zz"} {
		e.fail("GET", "/api/profiles/p1/posts?"+q, "", 400, "invalid")
	}
	e.fail("GET", "/api/profiles/none/posts", "", 404, "not_found")
	e.fail("POST", "/api/profiles/none/posts", `{}`, 404, "not_found")

	var counts struct{ Status, Sync map[string]int }
	e.api("GET", "/api/profiles/p1/posts/counts", "", 200, &counts)
	if counts.Status["draft"] != 2 || counts.Sync["local"] != 2 {
		t.Fatalf("%+v", counts)
	}
}

func TestPatchValidation(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"A"}`)
	for _, body := range []string{
		`{}`, `{"revision":"1"}`, `{"revision":1,"reason":"later"}`, `{"revision":1,"title":"` + strings.Repeat("ख", 1001) + `"}`,
		`{"revision":1,"slug":"a b"}`, `{"revision":1,"slug":"a/b"}`, `{"revision":1,"categories":[-1]}`, `{"revision":1,"format":"poem"}`,
		`{"revision":1,"meta":[1]}`, `{"revision":1,"meta":"x"}`, `{"revision":1,"tags":["` + strings.Repeat("t", 201) + `"]}`,
		`{"revision":1,"status":"publish"}`, `{"revision":1,"wpId":5}`, `{"revision":1,"excerpt":"` + strings.Repeat("e", 10001) + `"}`,
	} {
		e.fail("PATCH", "/api/posts/"+p.ID, body, 400, "invalid")
	}
	tags := make([]string, 101)
	for i := range tags {
		tags[i] = fmt.Sprint("t", i)
	}
	b, _ := json.Marshal(tags)
	e.fail("PATCH", "/api/posts/"+p.ID, `{"revision":1,"tags":`+string(b)+`}`, 400, "invalid")
	e.fail("PATCH", "/api/posts/"+p.ID, fmt.Sprintf(`{"revision":%d,"title":"x"}`, p.Revision+1), 409, "stale")
	e.fail("PATCH", "/api/posts/none", `{"revision":1,"title":"x"}`, 404, "not_found")

	// Only what was sent changes.
	q := e.patch(p, `,"excerpt":"Short","sticky":true,"slug":" my-story "`)
	if q.Title != "A" || q.Excerpt != "Short" || !q.Sticky || q.Slug != "my-story" || q.Revision != p.Revision+1 {
		t.Fatalf("%+v", q)
	}
	// No change: same revision, no history, no notice to the engine.
	before := e.sync.changes("p1")
	r := e.patch(q, `,"excerpt":"Short","meta":{}`)
	if r.Revision != q.Revision || e.sync.changes("p1") != before || len(e.versions(p.ID)) != 0 {
		t.Fatalf("an unchanged save counted: %d", r.Revision)
	}

	// Story texts up to 8 MiB.
	big := strings.Repeat("x", 7<<20)
	r = e.patch(r, `,"content":"`+big+`"`)
	if len(r.Content) != len(big) {
		t.Fatal("large story not kept")
	}
	e.fail("PATCH", "/api/posts/"+p.ID, fmt.Sprintf(`{"revision":%d,"content":"%s"}`, r.Revision, strings.Repeat("x", 9<<20)), 413, "invalid")
	e.fail("POST", "/api/profiles/check", `{"url":"`+strings.Repeat("x", 2<<20)+`"}`, 413, "invalid") // 1 MiB elsewhere
}

func TestFeaturedImageMustBeOwn(t *testing.T) {
	e := newStoryEnv(t)
	mine, theirs := e.upload("p1", "a.jpg", testJPEG(t, 300, 200, 1)), e.upload("p2", "b.jpg", testJPEG(t, 300, 200, 2))
	p := e.newPost("p1", `{"featuredMediaId":"`+mine.ID+`"}`)
	if p.FeaturedMediaID != mine.ID {
		t.Fatal(p.FeaturedMediaID)
	}
	e.fail("POST", "/api/profiles/p1/posts", `{"featuredMediaId":"`+theirs.ID+`"}`, 400, "invalid")
	e.fail("PATCH", "/api/posts/"+p.ID, fmt.Sprintf(`{"revision":%d,"featuredMediaId":"%s"}`, p.Revision, theirs.ID), 400, "invalid")
	e.fail("PATCH", "/api/posts/"+p.ID, fmt.Sprintf(`{"revision":%d,"featuredMediaId":"none"}`, p.Revision), 400, "invalid")
	p = e.patch(p, `,"featuredMediaId":""`)
	if p.FeaturedMediaID != "" {
		t.Fatal("not cleared")
	}
}

func TestHistory(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"T"}`)
	// 500 autosaves, one a second, as when typing for eight minutes.
	for i := range 500 {
		e.now = e.now.Add(time.Second)
		p = e.patch(p, fmt.Sprintf(`,"content":"%d"`, i))
	}
	vs := e.versions(p.ID)
	if len(vs) != 2 || vs[0].Reason != "autosave" {
		t.Fatalf("%d entries: %+v", len(vs), vs)
	}
	var older core.PostVersion
	e.api("GET", fmt.Sprintf("/api/posts/%s/versions/%d", p.ID, vs[1].ID), "", 200, &older)
	if older.Content != "" || older.Title != "T" { // the text before the first autosave
		t.Fatalf("%+v", older)
	}
	var newer core.PostVersion
	e.api("GET", fmt.Sprintf("/api/posts/%s/versions/%d", p.ID, vs[0].ID), "", 200, &newer)
	if newer.Content != "299" || !newer.CreatedAt.Equal(e.now.Add(-199*time.Second)) { // before the save at 5 minutes
		t.Fatalf("%+v at %v", newer, newer.CreatedAt)
	}

	// A manual save keeps the text after it, once.
	p = e.patch(p, `,"content":"final","reason":"manual"`)
	p = e.patch(p, `,"reason":"manual"`)
	vs = e.versions(p.ID)
	if len(vs) != 3 || vs[0].Reason != "manual" {
		t.Fatalf("%+v", vs)
	}
	e.api("GET", fmt.Sprintf("/api/posts/%s/versions/%d", p.ID, vs[0].ID), "", 200, &newer)
	if newer.Content != "final" {
		t.Fatal(newer.Content)
	}
	// The engine's entries count as the newest too.
	e.now = e.now.Add(10 * time.Minute)
	e.db.AddPostVersion(t.Context(), core.PostVersion{PostID: p.ID, Title: "T", Content: "final", Reason: "before_sync", CreatedAt: e.now})
	e.patch(p, `,"content":"after sync"`)
	if vs = e.versions(p.ID); len(vs) != 4 || vs[0].Reason != "before_sync" {
		t.Fatalf("%+v", vs)
	}

	other := e.newPost("p1", `{}`)
	e.fail("GET", fmt.Sprintf("/api/posts/%s/versions/%d", other.ID, vs[0].ID), "", 404, "not_found")
	e.fail("GET", "/api/posts/"+other.ID+"/versions/x", "", 404, "not_found")
	e.fail("GET", "/api/posts/none/versions", "", 404, "not_found")
	if b := e.do(e.apiRequest("GET", "/api/posts/"+other.ID+"/versions", "")).Body.String(); b != `{"items":[],"total":0}` {
		t.Fatal(b)
	}
}

func TestConcurrentPatches(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"T"}`)
	var wg sync.WaitGroup
	codes := make([]int, 20)
	for i := range codes {
		wg.Go(func() {
			w := e.do(e.apiRequest("PATCH", "/api/posts/"+p.ID, fmt.Sprintf(`{"revision":%d,"content":"writer %d"}`, p.Revision, i)))
			codes[i] = w.Code
		})
	}
	wg.Wait()
	if n := countOf(codes, 200); n != 1 || countOf(codes, 409) != 19 {
		t.Fatalf("%v", codes)
	}
	// Different stories at once all succeed.
	ids := make([]core.Post, 10)
	for i := range ids {
		ids[i] = e.newPost("p1", `{}`)
	}
	for i := range ids {
		wg.Go(func() {
			for j := range 20 {
				w := e.do(e.apiRequest("PATCH", "/api/posts/"+ids[i].ID, fmt.Sprintf(`{"revision":%d,"content":"%d"}`, ids[i].Revision+int64(j), j)))
				if w.Code != 200 {
					t.Errorf("%d: %s", w.Code, w.Body)
				}
			}
		})
	}
	wg.Wait()
}

func countOf(codes []int, code int) int {
	n := 0
	for _, c := range codes {
		if c == code {
			n++
		}
	}
	return n
}

func TestSubmitAndQueue(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"T"}`)
	path := "/api/posts/" + p.ID
	rev := fmt.Sprint(p.Revision)
	for _, body := range []string{`{"status":"draft"}`, `{"revision":` + rev + `,"status":"trash"}`, `{"revision":` + rev + `,"status":"future"}`,
		`{"revision":` + rev + `,"status":"publish","scheduledAt":"2027-01-01T10:00:00Z"}`, `{"revision":` + rev + `,"status":"future","scheduledAt":"0001-01-01T00:00:00Z"}`} {
		e.fail("POST", path+"/submit", body, 400, "invalid")
	}
	e.fail("POST", path+"/cancel", "", 409, "stale") // nothing waiting
	e.fail("POST", path+"/retry", "", 409, "stale")
	e.fail("POST", "/api/posts/none/cancel", "", 404, "not_found")

	var q core.Post
	e.api("POST", path+"/submit", `{"revision":`+rev+`,"status":"future","scheduledAt":"2027-01-01T10:00:00+05:30"}`, 200, &q)
	if q.SyncState != core.SyncQueued || q.Status != core.StatusFuture || !q.ScheduledAt.Equal(time.Date(2027, 1, 1, 4, 30, 0, 0, time.UTC)) {
		t.Fatalf("%+v", q)
	}
	e.fail("POST", path+"/submit", `{"revision":`+rev+`9,"status":"publish"}`, 409, "stale")
	e.api("POST", path+"/retry", "", 200, &q)
	e.api("POST", path+"/cancel", "", 200, &q)
	if q.SyncState != core.SyncLocal {
		t.Fatalf("%+v", q)
	}

	e.sync.err = core.ErrBusy
	e.fail("POST", path+"/cancel", "", 409, "busy")
	e.sync.err = &core.IssueError{Issue: core.Issue{Code: core.IssueCannotPublish, Severity: "error", Title: "No", Detail: "You may not publish."}}
	e.fail("POST", path+"/submit", `{"revision":`+rev+`,"status":"publish"}`, 422, core.IssueCannotPublish)
	e.sync.err = nil
}

func TestTrashRestoreDelete(t *testing.T) {
	e := newStoryEnv(t)
	local := e.newPost("p1", `{"title":"Here only"}`)
	e.fail("POST", "/api/posts/"+local.ID+"/restore", "", 409, "stale")
	e.fail("DELETE", "/api/posts/"+local.ID, "", 409, "stale")
	var p core.Post
	e.api("POST", "/api/posts/"+local.ID+"/trash", "", 200, &p)
	e.api("POST", "/api/posts/"+local.ID+"/restore", "", 200, &p)
	if p.Status != core.StatusDraft || p.SyncState != core.SyncLocal || len(e.sync.submits) != 0 {
		t.Fatalf("%+v", p)
	}

	// On the site: trash and restore are queued work.
	site, _ := e.db.SetPostSync(t.Context(), local.ID, func(p *core.Post) error {
		p.WPID, p.RemoteStatus, p.SyncState = 41, "publish", core.SyncSynced
		return nil
	})
	e.api("POST", "/api/posts/"+site.ID+"/trash", "", 200, &p)
	e.fail("DELETE", "/api/posts/"+site.ID, "", 409, "stale") // trash not sent yet
	e.api("POST", "/api/posts/"+site.ID+"/restore", "", 200, &p)
	if p.Status != core.StatusDraft || len(e.sync.submits) != 1 || e.sync.submits[0].Status != "draft" {
		t.Fatalf("%+v %v", p, e.sync.submits)
	}

	gone := e.newPost("p1", `{}`)
	e.api("POST", "/api/posts/"+gone.ID+"/trash", "", 200, nil)
	e.api("DELETE", "/api/posts/"+gone.ID, "", 204, nil)
	e.fail("GET", "/api/posts/"+gone.ID, "", 404, "not_found")
	e.fail("DELETE", "/api/posts/"+gone.ID, "", 404, "not_found")

	// Removal and restore at once: never both succeed.
	for range 30 {
		p := e.newPost("p1", `{}`)
		e.api("POST", "/api/posts/"+p.ID+"/trash", "", 200, nil)
		var del, res int
		var wg sync.WaitGroup
		wg.Go(func() { del = e.do(e.apiRequest("DELETE", "/api/posts/"+p.ID, "")).Code })
		wg.Go(func() { res = e.do(e.apiRequest("POST", "/api/posts/"+p.ID+"/restore", "")).Code })
		wg.Wait()
		if del == 204 && res == 200 || del != 204 && res != 200 {
			t.Fatalf("delete %d, restore %d", del, res)
		}
	}
}

func TestDuplicate(t *testing.T) {
	e := newStoryEnv(t)
	m := e.upload("p1", "a.jpg", testJPEG(t, 100, 100, 1))
	p := e.newPost("p1", `{"title":"Budget 2027","content":"<p>x</p>","excerpt":"e","tags":["a"],"categories":[5],"featuredMediaId":"`+m.ID+`","slug":"budget","sticky":true}`)
	e.db.SetPostSync(t.Context(), p.ID, func(p *core.Post) error { p.WPID, p.Status, p.SyncState = 9, "publish", core.SyncSynced; return nil })
	var c core.Post
	e.api("POST", "/api/posts/"+p.ID+"/duplicate", "", 201, &c)
	if c.ID == p.ID || c.Title != "Budget 2027 (copy)" || c.Content != "<p>x</p>" || c.WPID != 0 || c.Slug != "" || c.Status != "draft" || c.SyncState != "local" ||
		c.FeaturedMediaID != m.ID || !slices.Equal(c.Tags, []string{"a"}) || !slices.Equal(c.Categories, []int64{5}) || c.Sticky || c.AuthorID != 7 {
		t.Fatalf("%+v", c)
	}
	e.fail("POST", "/api/posts/none/duplicate", "", 404, "not_found")
	for in, want := range map[string]string{
		"":                       "",
		"Budget (copy)":          "Budget (copy 2)",
		"Budget (copy 2)":        "Budget (copy 3)",
		"बजट 2027 पेश":           "बजट 2027 पेश (कॉपी)",
		"बजट (कॉपी)":             "बजट (कॉपी 2)",
		"Modi ji ne kaha":        "Modi ji ne kaha (copy)",
		strings.Repeat("ख", 999): strings.Repeat("ख", 993) + " (कॉपी)",
	} {
		if got := copyTitle(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestConflict(t *testing.T) {
	e := newStoryEnv(t)
	p := e.newPost("p1", `{"title":"Mine"}`)
	e.fail("GET", "/api/posts/"+p.ID+"/conflict", "", 404, "not_found")
	e.db.SetPostSync(t.Context(), p.ID, func(p *core.Post) error {
		p.SyncState, p.Theirs = core.SyncConflict, &core.RemotePost{ID: 3, Title: "Theirs"}
		return nil
	})
	w := e.do(e.apiRequest("GET", "/api/posts/"+p.ID+"/conflict", ""))
	if b := w.Body.String(); w.Code != 200 || !strings.Contains(b, `"base":null`) || !strings.Contains(b, `"title":"Theirs"`) || !strings.Contains(b, `"tags":[]`) {
		t.Fatal(b)
	}
	e.fail("POST", "/api/posts/"+p.ID+"/conflict", `{"choice":"both"}`, 400, "invalid")
	var out struct {
		Post   core.Post
		CopyID string
	}
	e.api("POST", "/api/posts/"+p.ID+"/conflict", `{"choice":"copy"}`, 200, &out)
	if out.CopyID != "copy1" || out.Post.SyncState != core.SyncSynced {
		t.Fatalf("%+v", out)
	}
}

func TestTermsSyncAndSite(t *testing.T) {
	e := newStoryEnv(t)
	e.db.ReplaceTerms(t.Context(), "p1", "category", []core.Term{{WPID: 5, Name: "राजनीति"}})
	var terms struct{ Items []core.Term }
	e.api("GET", "/api/profiles/p1/terms?taxonomy=category", "", 200, &terms)
	if len(terms.Items) != 1 || terms.Items[0].Name != "राजनीति" {
		t.Fatal(terms)
	}
	if b := e.do(e.apiRequest("GET", "/api/profiles/p2/terms?taxonomy=post_tag", "")).Body.String(); b != `{"items":[]}` {
		t.Fatal(b)
	}
	e.fail("GET", "/api/profiles/p1/terms", "", 400, "invalid")
	e.fail("GET", "/api/profiles/p1/terms?taxonomy=x", "", 400, "invalid")

	var status core.SyncStatus
	e.api("GET", "/api/profiles/p1/sync", "", 200, &status)
	e.api("POST", "/api/profiles/p1/sync", "", 202, nil)
	if !slices.Equal(e.sync.syncNow, []string{"p1"}) {
		t.Fatal(e.sync.syncNow)
	}
	e.fail("POST", "/api/profiles/none/sync", "", 404, "not_found")

	// Outbox entries carry their story as in lists, or null once it is gone.
	p := e.newPost("p1", `{"title":"Sent","content":"long text"}`)
	e.db.SetPostSync(t.Context(), p.ID, func(p *core.Post) error { p.WPID = 77; return nil })
	e.api("POST", "/api/posts/"+p.ID+"/trash", "", 200, nil)
	e.db.EnqueueOutbox(t.Context(), core.OutboxItem{ProfileID: "p1", PostID: "removed", Action: "trash_post"})
	var outbox struct {
		Items []struct {
			core.OutboxItem
			Post *core.Post
		}
	}
	e.api("GET", "/api/profiles/p1/outbox", "", 200, &outbox)
	if len(outbox.Items) != 2 || outbox.Items[0].Post == nil || outbox.Items[0].Post.Content != "" || outbox.Items[0].Post.Title != "Sent" || outbox.Items[1].Post != nil {
		t.Fatalf("%+v", outbox)
	}
	if b := e.do(e.apiRequest("GET", "/api/profiles/p2/outbox", "")).Body.String(); b != `{"items":[]}` {
		t.Fatal(b)
	}

	if b := e.do(e.apiRequest("GET", "/api/profiles/p1/site-posts?search=x&page=2", "")).Body.String(); b != `{"items":[],"total":0}` {
		t.Fatal(b)
	}
	e.fail("GET", "/api/profiles/p1/site-posts?page=0", "", 400, "invalid")
	var imported core.Post
	e.api("POST", "/api/profiles/p1/site-posts/12/import", "", 200, &imported)
	if imported.WPID != 12 {
		t.Fatal(imported)
	}
	e.fail("POST", "/api/profiles/p1/site-posts/x/import", "", 404, "not_found")
	e.sync.err = core.ErrOffline
	e.fail("GET", "/api/profiles/p1/site-posts", "", 503, "offline")
	e.fail("POST", "/api/profiles/p1/site-posts/13/import", "", 503, "offline")
	e.fail("GET", "/api/profiles/p1/site-media?search=a", "", 503, "offline")
	e.sync.err = nil
	if b := e.do(e.apiRequest("GET", "/api/profiles/p1/site-media", "")).Body.String(); b != `{"items":[],"total":0}` {
		t.Fatal(b)
	}
}

func TestDeleteProfileRemovesPictures(t *testing.T) {
	e := newStoryEnv(t)
	m := e.upload("p1", "a.jpg", testJPEG(t, 600, 400, 1))
	if !e.media.Has(m) {
		t.Fatal("no file")
	}
	e.secrets.m["profile:p1"] = "goodpass"
	e.api("DELETE", "/api/profiles/p1", "", 200, nil)
	if _, err := os.Stat(filepath.Join(e.dir, "media", "p1")); !os.IsNotExist(err) {
		t.Fatal("picture folder left")
	}
	e.fail("GET", "/api/profiles/p1/posts", "", 404, "not_found")
}
