package review

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
	"newsdesk/internal/syncer"
	"newsdesk/internal/wp"
)

// The live tests run approval against the Docker sites of test/e2e with the
// real store, sync engine and WordPress client: one "computer" per account.
// Every story they make is deleted for good afterwards, with its notes.

type liveSite struct {
	TLSURL       string            `json:"tlsUrl"`
	Version      string            `json:"version"`
	AppPasswords map[string]string `json:"appPasswords"`
}

type live struct {
	t       *testing.T
	site    liveSite
	client  *wp.Client
	http    *http.Client
	restURL string
	tag     string
	made    []int64 // WordPress IDs to delete
}

func (l *live) cred(user string) core.Credentials {
	return core.Credentials{RestURL: l.restURL, Username: user, AppPassword: l.site.AppPasswords[user]}
}

func onLive(t *testing.T, sites []string, f func(t *testing.T, l *live)) {
	_, file, _, _ := runtime.Caller(0)
	state := filepath.Join(filepath.Dir(file), "..", "..", "test", "e2e", ".state")
	raw, err := os.ReadFile(filepath.Join(state, "sites.json"))
	if errors.Is(err, os.ErrNotExist) || testing.Short() {
		t.Skip("test sites are not set up; run test/e2e/seed.sh")
	}
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]liveSite
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal("sites.json does not parse")
	}
	ca, err := os.ReadFile(filepath.Join(state, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: time.Minute}
	client := wp.New(wp.Options{HTTPClient: hc})
	for _, name := range sites {
		s, ok := all[name]
		if !ok {
			continue
		}
		t.Run(name, func(t *testing.T) {
			check, err := client.Check(t.Context(), s.TLSURL)
			if err != nil || !check.OK {
				t.Skipf("site %s does not answer: %v", name, err)
			}
			b := make([]byte, 4)
			rand.Read(b)
			l := &live{t: t, site: s, client: client, http: hc, restURL: check.RestURL, tag: "ndrev" + hex.EncodeToString(b)}
			t.Cleanup(l.cleanUp)
			f(t, l)
		})
	}
}

// cleanUp deletes the stories made here, which takes their notes and revisions too.
func (l *live) cleanUp() {
	for _, id := range l.made {
		r, err := l.client.GetPost(context.Background(), l.cred("admin"), id)
		if errors.Is(err, core.ErrNotFound) {
			continue
		}
		if err != nil || !strings.Contains(r.Title, l.tag) {
			l.t.Errorf("not deleting post %d: %v", id, err)
			continue
		}
		req, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%swp/v2/posts/%d?force=true", l.restURL, id), nil)
		c := l.cred("admin")
		req.SetBasicAuth(c.Username, c.AppPassword)
		resp, err := l.http.Do(req)
		if err != nil {
			l.t.Errorf("delete post %d: %v", id, err)
			continue
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			l.t.Errorf("delete post %d: HTTP %d", id, resp.StatusCode)
		}
	}
}

// desk is one computer signed in as one account, with its engine and approval running.
type desk struct {
	*live
	user string
	db   *store.DB
	prof core.Profile
	eng  *syncer.Engine
	rev  *Service
}

type noFiles struct{}

func (noFiles) Open(core.Media) (io.ReadCloser, int64, error) { return nil, 0, core.ErrNotFound }

type liveSecrets struct{ m map[string]string }

func (s liveSecrets) Set(context.Context, string, string) error { return nil }
func (s liveSecrets) Delete(context.Context, string) error      { return nil }
func (s liveSecrets) Get(_ context.Context, k string) (string, error) {
	if v, ok := s.m[k]; ok {
		return v, nil
	}
	return "", core.ErrNotFound
}

func (l *live) desk(user string) *desk {
	t := l.t
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), user+".db"))
	if err != nil {
		t.Fatal(err)
	}
	cred := l.cred(user)
	me, err := l.client.Me(t.Context(), cred)
	if err != nil {
		t.Fatalf("sign in as %s: %v", user, err)
	}
	prof := core.Profile{ID: "p" + user, Label: user, SiteURL: l.site.TLSURL, RestURL: l.restURL, Timezone: "UTC", User: me,
		HasCompanion: true, Status: core.ProfileConnected, CreatedAt: time.Now()}
	if err := db.SaveProfile(t.Context(), prof); err != nil {
		t.Fatal(err)
	}
	secrets := liveSecrets{m: map[string]string{core.ProfileSecret(prof.ID): cred.AppPassword}}
	eng := syncer.New(syncer.Deps{Store: db, Secrets: secrets, WordPress: l.client, Files: noFiles{}})
	rev := New(Deps{Store: db, Secrets: secrets, WordPress: l.client, Sync: eng})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	go func() { eng.Run(ctx); done <- struct{}{} }()
	go func() { rev.Run(ctx); done <- struct{}{} }()
	t.Cleanup(func() {
		cancel()
		<-done
		<-done
		db.Close()
	})
	return &desk{live: l, user: user, db: db, prof: prof, eng: eng, rev: rev}
}

func (d *desk) get(id string) core.Post {
	d.t.Helper()
	p, err := d.db.GetPost(context.Background(), id)
	if err != nil {
		d.t.Fatal(err)
	}
	return p
}

// until polls with a generous limit: the machine and the sites are shared.
func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Minute); !cond(); time.Sleep(500 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
	}
}

// write makes a story here and submits it for review; it returns once the site has it.
func (d *desk) write(title, text string) core.Post {
	d.t.Helper()
	p, err := d.db.SavePost(context.Background(), core.Post{ID: d.tag + strings.ReplaceAll(title, " ", ""), ProfileID: d.prof.ID,
		Title: title + " " + d.tag, Content: "<!-- wp:paragraph -->\n<p>" + text + "</p>\n<!-- /wp:paragraph -->",
		Status: core.StatusDraft, SyncState: core.SyncLocal, AuthorID: d.prof.User.ID, CreatedAt: time.Now()})
	if err != nil {
		d.t.Fatal(err)
	}
	d.submit(p.ID, core.StatusPending)
	p = d.get(p.ID)
	d.made = append(d.made, p.WPID)
	return p
}

func (d *desk) submit(id, status string) {
	d.t.Helper()
	if _, err := d.eng.Submit(context.Background(), id, core.SubmitRequest{Revision: d.get(id).Revision, Status: status}); err != nil {
		d.t.Fatalf("submit: %v", err)
	}
	until(d.t, "sent", func() bool { p := d.get(id); return p.SyncState == core.SyncSynced && p.RemoteStatus == status })
}

// open brings a story of someone else to this computer, as opening it from a pull would.
func (d *desk) open(wpID int64) core.Post {
	d.t.Helper()
	p, err := d.eng.ImportPost(context.Background(), d.prof.ID, wpID)
	if err != nil {
		d.t.Fatalf("%s opens %d: %v", d.user, wpID, err)
	}
	return p
}

func (d *desk) decide(id string, dec core.ReviewDecision) (core.Post, error) {
	dec.Revision = d.get(id).Revision
	return d.rev.Decide(context.Background(), id, dec)
}

func (l *live) onSite(wpID int64) core.RemotePost {
	l.t.Helper()
	r, err := l.client.GetPost(context.Background(), l.cred("admin"), wpID)
	if err != nil {
		l.t.Fatal(err)
	}
	return r
}

func (d *desk) unsent() int {
	n, err := d.db.UnsentReviewNotes(context.Background(), d.prof.ID)
	if err != nil {
		d.t.Fatal(err)
	}
	return len(n)
}

func (d *desk) notes(id string) []core.ReviewNote {
	d.t.Helper()
	n, err := d.rev.Notes(context.Background(), id)
	if err != nil {
		d.t.Fatal(err)
	}
	return n
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if ie, ok := errors.AsType[*core.IssueError](err); !ok || ie.Issue.Code != code {
		t.Fatalf("got %v, want %s", err, code)
	}
}

// TestLiveApproval: a contributor submits; the custom desk_chief role returns
// with a note; the contributor sees it, answers and submits again; the editor
// approves; the admin approves and schedules another; an author may not
// approve, here or on the site.
func TestLiveApproval(t *testing.T) {
	onLive(t, []string{"wp72"}, func(t *testing.T, l *live) {
		writer := l.desk("contributor")
		chief, editor, admin, author := l.desk("chief"), l.desk("editor"), l.desk("admin"), l.desk("author")
		if !chief.prof.User.Capabilities["edit_others_posts"] || slices.Contains(chief.prof.User.Roles, "editor") {
			t.Fatalf("chief is not the custom role: %v", chief.prof.User.Roles)
		}
		ctx := context.Background()

		a := writer.write("Mandi rates", "Aaj mandi mein pyaaz ke daam 20 rupaye gir gaye.")
		b := writer.write("बजट", "नगर निगम ने बजट पास किया।")
		c := writer.write("Ferry", "The ferry runs all night.")
		_, err := writer.decide(a.ID, core.ReviewDecision{Approve: true, Status: core.StatusPublish})
		wantCode(t, err, core.IssueCannotPublish)

		// The chief returns a with a note.
		ca := chief.open(a.WPID)
		if ca.Status != core.StatusPending || ca.AuthorID != writer.prof.User.ID {
			t.Fatalf("chief's copy: %+v", ca)
		}
		revs, err := chief.rev.Revisions(ctx, ca.ID)
		if err != nil || len(revs) == 0 || revs[0].AuthorID != writer.prof.User.ID {
			t.Fatalf("revisions: %+v, %v", revs, err)
		}
		if _, err := chief.decide(ca.ID, core.ReviewDecision{Note: "Thoda aur detail chahiye: kaunsi mandi?"}); err != nil {
			t.Fatal(err)
		}
		until(t, "returned on the site", func() bool { return l.onSite(a.WPID).Status == core.StatusDraft })
		until(t, "the note sent", func() bool { chief.rev.Refresh(chief.prof.ID); return chief.unsent() == 0 })

		// The writer gets the status and the note, answers, and submits again.
		until(t, "the writer sees it", func() bool {
			writer.eng.SyncNow(writer.prof.ID)
			writer.rev.Refresh(writer.prof.ID)
			n := writer.notes(a.ID)
			return writer.get(a.ID).Status == core.StatusDraft && len(n) == 1 && n[0].Kind == core.NoteReturned
		})
		if n := writer.notes(a.ID)[0]; n.Body != "Thoda aur detail chahiye: kaunsi mandi?" || n.AuthorID != chief.prof.User.ID || n.AuthorName == "" {
			t.Errorf("returned note: %+v", n)
		}
		if _, err := writer.rev.AddNote(ctx, a.ID, "Azadpur mandi, ab likh diya."); err != nil {
			t.Fatal(err)
		}
		writer.submit(a.ID, core.StatusPending)
		until(t, "the answer sent", func() bool { writer.rev.Refresh(writer.prof.ID); return writer.unsent() == 0 })

		// The editor sees both notes and approves.
		ea := editor.open(a.WPID)
		until(t, "the editor has the notes", func() bool { editor.rev.Refresh(editor.prof.ID); return len(editor.notes(ea.ID)) == 2 })
		if _, err := editor.decide(ea.ID, core.ReviewDecision{Approve: true, Status: core.StatusPublish, Note: "Theek hai, chhap raha hoon."}); err != nil {
			t.Fatal(err)
		}
		until(t, "published", func() bool { return l.onSite(a.WPID).Status == core.StatusPublish })
		until(t, "the approval note sent", func() bool { editor.rev.Refresh(editor.prof.ID); return editor.unsent() == 0 })

		// The admin approves b for later.
		ab := admin.open(b.WPID)
		at := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
		if _, err := admin.decide(ab.ID, core.ReviewDecision{Approve: true, Status: core.StatusFuture, ScheduledAt: &at}); err != nil {
			t.Fatal(err)
		}
		until(t, "scheduled", func() bool { r := l.onSite(b.WPID); return r.Status == core.StatusFuture && r.Date.Equal(at) })
		if n := admin.notes(ab.ID); len(n) != 0 {
			t.Errorf("an approval without words left a note: %+v", n)
		}

		// The editor returns c.
		ec := editor.open(c.WPID)
		if _, err := editor.decide(ec.ID, core.ReviewDecision{Note: "Which ferry? Add the operator's name."}); err != nil {
			t.Fatal(err)
		}
		until(t, "returned", func() bool { return l.onSite(c.WPID).Status == core.StatusDraft })

		// The author has publish_posts but not edit_others_posts.
		d := writer.write("Market", "Sabzi mandi kal band rahegi.")
		mine, err := author.db.SavePost(ctx, core.Post{ID: "copy", ProfileID: author.prof.ID, WPID: d.WPID, Title: d.Title, Content: d.Content,
			Status: core.StatusPending, RemoteStatus: core.StatusPending, AuthorID: writer.prof.User.ID, SyncState: core.SyncSynced, CreatedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		_, err = author.decide(mine.ID, core.ReviewDecision{Approve: true, Status: core.StatusPublish})
		wantCode(t, err, core.IssueNoWrite)
		if _, err := author.rev.Revisions(ctx, mine.ID); err == nil {
			t.Error("the author read someone else's revisions")
		}
		// Even if NewsDesk did not know the account's capabilities, WordPress refuses.
		if _, err := author.db.PatchProfile(ctx, author.prof.ID, func(p *core.Profile) error { p.User.Capabilities = nil; return nil }); err != nil {
			t.Fatal(err)
		}
		if _, err := author.decide(mine.ID, core.ReviewDecision{Approve: true, Status: core.StatusPublish, Note: "trying"}); err != nil {
			t.Fatal(err)
		}
		until(t, "WordPress refuses", func() bool {
			p := author.get(mine.ID)
			return p.SyncState == core.SyncError || p.SyncState == core.SyncConflict
		})
		if r := l.onSite(d.WPID); r.Status != core.StatusPending {
			t.Errorf("the author's approval reached the site: %s", r.Status)
		}
		t.Logf("WordPress refused the author: %+v", author.get(mine.ID).SyncIssue)
	})
}

// TestLiveApproveOn68: one approval on the older site. Its note travels when the
// site has the companion plugin, and otherwise stays here, quietly.
func TestLiveApproveOn68(t *testing.T) {
	onLive(t, []string{"wp68"}, func(t *testing.T, l *live) {
		_, err := l.client.ListNotes(t.Context(), l.cred("editor"), time.Now())
		plugin := !noPlugin(err)
		writer, editor := l.desk("contributor"), l.desk("editor")
		a := writer.write("Barish", "मौसम विभाग ने ऑरेंज अलर्ट जारी किया।")
		ea := editor.open(a.WPID)
		if _, err := editor.decide(ea.ID, core.ReviewDecision{Approve: true, Status: core.StatusPublish, Note: "Approved"}); err != nil {
			t.Fatal(err)
		}
		until(t, "published", func() bool { return l.onSite(a.WPID).Status == core.StatusPublish })
		if plugin {
			until(t, "the note sent", func() bool { editor.rev.Refresh(editor.prof.ID); return editor.unsent() == 0 })
			return
		}
		until(t, "the missing plugin noticed", func() bool {
			editor.rev.Refresh(editor.prof.ID)
			p, err := editor.db.GetProfile(context.Background(), editor.prof.ID)
			return err == nil && !p.HasCompanion
		})
		if editor.unsent() != 1 {
			t.Error("the note must stay on this computer")
		}
		t.Log("6.8 has no companion routes: the note stayed on this computer")
	})
}
