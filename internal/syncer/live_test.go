package syncer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
	"newsdesk/internal/wp"
)

// The live tests drive the engine against the Docker sites of test/e2e. They
// name everything they make with a random word, and trash or delete it after.

type liveSite struct {
	URL          string            `json:"url"`
	TLSURL       string            `json:"tlsUrl"`
	Version      string            `json:"version"`
	AppPasswords map[string]string `json:"appPasswords"`
}

type liveRun struct {
	t       *testing.T
	site    liveSite
	client  *wp.Client
	http    *http.Client
	restURL string
	admin   core.Credentials // an application password, for cleaning up what the plugin does not allow
	tag     string           // in every name made here
	root    *testing.T
}

func (l *liveRun) cred(user string) core.Credentials {
	return core.Credentials{RestURL: l.restURL, Username: user, AppPassword: l.site.AppPasswords[user]}
}

func onLive(t *testing.T, f func(t *testing.T, l *liveRun)) {
	_, file, _, _ := runtime.Caller(0)
	state := filepath.Join(filepath.Dir(file), "..", "..", "test", "e2e", ".state")
	raw, err := os.ReadFile(filepath.Join(state, "sites.json"))
	if errors.Is(err, os.ErrNotExist) || testing.Short() {
		t.Skip("test sites are not set up; run test/e2e/seed.sh")
	}
	if err != nil {
		t.Fatal(err)
	}
	var sites map[string]liveSite
	if err := json.Unmarshal(raw, &sites); err != nil {
		t.Fatal("sites.json does not parse")
	}
	ca, err := os.ReadFile(filepath.Join(state, "ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}, Timeout: 30 * time.Second}
	client := wp.New(wp.Options{HTTPClient: hc})
	for _, name := range []string{"wp72", "wp68"} {
		s, ok := sites[name]
		if !ok {
			continue
		}
		t.Run(name, func(t *testing.T) {
			check, err := client.Check(t.Context(), s.TLSURL)
			if err != nil || !check.OK {
				t.Skipf("site %s does not answer: %v", name, err)
			}
			run := func(t *testing.T, s liveSite, restURL string) {
				b := make([]byte, 4)
				rand.Read(b)
				admin := core.Credentials{RestURL: check.RestURL, Username: "admin", AppPassword: sites[name].AppPasswords["admin"]}
				f(t, &liveRun{t: t, site: s, client: client, http: hc, restURL: restURL, admin: admin, tag: "ndsync" + hex.EncodeToString(b), root: t})
			}
			t.Run("password", func(t *testing.T) { run(t, s, check.RestURL) })
			if check.PairURL != "" {
				t.Run("plugin", func(t *testing.T) {
					s, restURL := paired(t, client, s)
					run(t, s, restURL)
				})
			}
		})
	}
}

// paired connects every account of a site through the NewsDesk plugin.
func paired(t *testing.T, client *wp.Client, s liveSite) (liveSite, string) {
	t.Helper()
	keys, restURL := map[string]string{}, ""
	for user := range s.AppPasswords {
		out, err := exec.CommandContext(t.Context(), "docker", "exec", "newsdesk-e2e-tool"+strings.ReplaceAll(s.Version, ".", ""), "wp", "--path=/var/www/html", "eval",
			fmt.Sprintf(`echo NewsDesk_Companion_Devices::create_code( get_user_by( "login", "%s" )->ID );`, user)).Output()
		parts := strings.Split(strings.TrimSpace(string(out)), ".")
		if err != nil || len(parts) != 3 {
			t.Fatalf("no connection code for %s: %v", user, err)
		}
		parts[1] = base64.RawURLEncoding.EncodeToString([]byte(s.TLSURL + "/"))
		_, cred, err := client.Pair(t.Context(), strings.Join(parts, "."), "Sync test")
		if err != nil {
			t.Fatalf("pair %s: %v", user, err)
		}
		t.Cleanup(func() {
			if err := client.RevokeSelf(context.Background(), cred); err != nil {
				t.Errorf("disconnect %s: %v", user, err)
			}
		})
		keys[user], restURL = cred.AppPassword, cred.RestURL
	}
	s.AppPasswords = keys
	return s, restURL
}

// liveWorld is one computer signed in as user, with its engine running.
type liveWorld struct {
	*liveRun
	db     *store.DB
	files  *fakeFiles
	prof   core.Profile
	eng    *Engine
	stop   func()
	made   []string // local IDs of the stories this test wrote
	images []string
}

func (l *liveRun) world(user string) *liveWorld {
	t := l.t
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "newsdesk.db"))
	if err != nil {
		t.Fatal(err)
	}
	cred := l.cred(user)
	me, err := l.client.Me(t.Context(), cred)
	if err != nil {
		t.Fatalf("sign in as %s: %v", user, err)
	}
	prof := core.Profile{ID: "p" + user, Label: user, SiteURL: l.site.TLSURL, RestURL: l.restURL, Timezone: "UTC", User: me,
		Status: core.ProfileConnected, CreatedAt: time.Now()}
	if err := db.SaveProfile(t.Context(), prof); err != nil {
		t.Fatal(err)
	}
	secrets := &fakeSecrets{m: map[string]string{core.ProfileSecret(prof.ID): cred.AppPassword}}
	w := &liveWorld{liveRun: l, db: db, files: &fakeFiles{data: map[string][]byte{}}, prof: prof}
	var log *slog.Logger
	if os.Getenv("SYNCER_LOG") != "" {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	var site core.WordPress = l.client
	if os.Getenv("SYNCER_LOG") != "" {
		site = loggingWP{l.client, l.tag}
	}
	w.eng = New(Deps{Store: db, Secrets: secrets, WordPress: site, Files: w.files, Log: log})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.eng.Run(ctx); close(done) }()
	w.stop = func() { cancel(); <-done }
	t.Cleanup(func() {
		w.stop()
		w.cleanUp()
		db.Close()
	})
	return w
}

// cleanUp trashes the stories this test wrote and deletes its images. It never
// touches what a pull brought: only what carries this run's tag.
func (w *liveWorld) cleanUp() {
	ctx := context.Background()
	for _, id := range w.made {
		p, err := w.db.GetPost(ctx, id)
		if err != nil || p.WPID == 0 {
			continue
		}
		r, err := w.client.GetPost(ctx, w.cred("admin"), p.WPID)
		if err != nil || !strings.Contains(r.Title, w.tag) {
			w.t.Errorf("not cleaning up post %d: %v", p.WPID, err)
			continue
		}
		if r.Status != core.StatusTrash {
			if err := w.client.TrashPost(ctx, w.cred("admin"), p.WPID); err != nil {
				w.t.Errorf("clean up post %d: %v", p.WPID, err)
			}
		}
	}
	for _, id := range w.images {
		m, err := w.db.GetMedia(ctx, id)
		if err != nil || m.WPID == 0 {
			continue
		}
		r, err := w.client.GetMedia(ctx, w.cred("admin"), m.WPID)
		if err != nil || !strings.Contains(r.AltText, w.tag) {
			w.t.Errorf("not cleaning up image %d: %v", m.WPID, err)
			continue
		}
		w.delete("media", m.WPID)
	}
}

// delete removes a media item or tag for good; they have no trash.
func (l *liveRun) delete(kind string, id int64) {
	c := l.admin
	req, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%swp/v2/%s/%d?force=true", c.RestURL, kind, id), nil)
	req.SetBasicAuth(c.Username, c.AppPassword)
	resp, err := l.http.Do(req)
	if err != nil {
		l.t.Errorf("delete %s %d: %v", kind, id, err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		l.t.Errorf("delete %s %d: HTTP %d", kind, id, resp.StatusCode)
	}
}

// deleteTags removes the tags made by this run, by their names.
func (l *liveRun) deleteTags() {
	l.t = l.root
	tags, err := l.client.ListTerms(context.Background(), l.cred("admin"), "post_tag")
	if err != nil {
		l.t.Errorf("list tags: %v", err)
		return
	}
	for _, tg := range tags {
		if strings.Contains(tg.Name, l.tag) {
			l.delete("tags", tg.WPID)
		}
	}
}

func (w *liveWorld) image(name string) string {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for i := range img.Pix {
		img.Pix[i] = byte(len(name) * i)
	}
	img.Set(0, 0, color.RGBA{R: name[0], A: 255})
	var buf bytes.Buffer
	png.Encode(&buf, img)
	id := newID()
	if err := w.db.SaveMedia(context.Background(), core.Media{ID: id, ProfileID: w.prof.ID, FileName: name, MIME: "image/png",
		Size: int64(buf.Len()), AltText: w.tag + " " + name, CreatedAt: time.Now()}); err != nil {
		w.t.Fatal(err)
	}
	w.files.put(id, buf.Bytes())
	w.images = append(w.images, id)
	return id
}

func (w *liveWorld) newPost(title, content string, change ...func(*core.Post)) core.Post {
	p := core.Post{ID: newID(), ProfileID: w.prof.ID, Title: title + " " + w.tag, Content: content, Status: core.StatusDraft,
		SyncState: core.SyncLocal, AuthorID: w.prof.User.ID, CreatedAt: time.Now()}
	for _, c := range change {
		c(&p)
	}
	p, err := w.db.SavePost(context.Background(), p)
	if err != nil {
		w.t.Fatal(err)
	}
	w.made = append(w.made, p.ID)
	return p
}

func (w *liveWorld) get(id string) core.Post {
	p, err := w.db.GetPost(context.Background(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *liveWorld) submit(id, status string, at *time.Time) {
	w.t.Helper()
	if _, err := w.eng.Submit(context.Background(), id, core.SubmitRequest{Revision: w.get(id).Revision, Status: status, ScheduledAt: at}); err != nil {
		w.t.Fatalf("submit %s: %v", status, err)
	}
}

// wait returns the post once it is no longer queued.
func (w *liveWorld) wait(id string) core.Post {
	w.t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		p := w.get(id)
		if p.SyncState != core.SyncQueued {
			return p
		}
		time.Sleep(100 * time.Millisecond)
	}
	w.t.Fatal("still queued after 90 seconds")
	return core.Post{}
}

func (w *liveWorld) want(p core.Post, state string) core.RemotePost {
	w.t.Helper()
	r, err := w.client.GetPost(context.Background(), w.cred("admin"), p.WPID)
	if err != nil {
		w.t.Fatal(err)
	}
	if p.SyncState != state {
		local := w.eng.local(context.Background(), w.eng.site(w.prof.ID), p)
		var diff []string
		for _, f := range differs(r, local) {
			diff = append(diff, fmt.Sprintf("%s: site %v here %v", fieldNames[f], fieldValue(f, r), fieldValue(f, local)))
		}
		w.t.Fatalf("%s, want %s: %+v %v", p.SyncState, state, p.SyncIssue, diff)
	}
	if isDraftSlug(r.Slug) {
		w.t.Errorf("temporary slug %s on the site", r.Slug)
	}
	return r
}

func TestLiveSync(t *testing.T) {
	onLive(t, func(t *testing.T, l *liveRun) {
		t.Cleanup(l.deleteTags)
		for _, user := range []string{"editor", "author"} {
			t.Run(user, func(t *testing.T) {
				l.t = t
				w := l.world(user)
				// A new story with two images, a Hindi headline and tags.
				a, b := w.image("a.png"), w.image("b.png")
				p := w.newPost("चुनाव & नतीजे", para("पहला पैराग्राफ")+"\n\n"+imageBlock(a)+"\n\n"+imageBlock(b), func(p *core.Post) {
					p.Tags, p.FeaturedMediaID = []string{"चुनाव " + w.tag, "delhi " + w.tag}, a
				})
				w.submit(p.ID, core.StatusPublish, nil)
				p = w.wait(p.ID)
				r := w.want(p, core.SyncSynced)
				if r.Status != core.StatusPublish || len(r.Tags) != 2 || r.FeaturedMedia == 0 || strings.Contains(r.Content, "newsdesk-media") ||
					!strings.Contains(r.Content, "/wp-content/uploads/") || p.Content != r.Content || readable(r.Title) != p.Title {
					t.Fatalf("site %+v\nlocal %+v", r, p)
				}
				for _, id := range []string{a, b} {
					if found, _, err := w.client.ListMedia(t.Context(), w.cred("admin"), mediaSlug(id), 1, 20); err != nil || len(found) != 1 {
						t.Errorf("image %s is %d times on the site (%v)", id, len(found), err)
					}
				}

				// An update.
				w.edit(p.ID, func(p *core.Post) { p.Content += "\n\n" + para("दूसरा पैराग्राफ") })
				w.submit(p.ID, core.StatusPublish, nil)
				p = w.wait(p.ID)
				if r = w.want(p, core.SyncSynced); !strings.Contains(r.Content, "दूसरा") || r.Slug != p.Slug {
					t.Fatalf("update: %+v", r)
				}

				// The desk edits the text on the site while this computer does.
				desk := para("the desk's text")
				if _, err := w.client.UpdatePost(t.Context(), w.cred("chief"), p.WPID, core.PostWrite{Content: &desk}); err != nil {
					t.Fatal(err)
				}
				w.edit(p.ID, func(p *core.Post) { p.Content = para("the reporter's text") })
				// A pull in between may find the conflict first; then Submit refuses.
				if _, err := w.eng.Submit(context.Background(), p.ID, core.SubmitRequest{Revision: w.get(p.ID).Revision, Status: core.StatusPublish}); err != nil && codeOf(err) != core.IssueConflict {
					t.Fatal(err)
				}
				p = w.wait(p.ID)
				if p.SyncState != core.SyncConflict || p.Theirs == nil || !strings.Contains(p.Theirs.Content, "the desk") {
					t.Fatalf("no conflict: %s %+v", p.SyncState, p.SyncIssue)
				}
				if _, _, err := w.eng.Resolve(t.Context(), p.ID, core.ResolveMine); err != nil {
					t.Fatal(err)
				}
				p = w.wait(p.ID)
				if r = w.want(p, core.SyncSynced); !strings.Contains(r.Content, "the reporter") {
					t.Fatalf("resolve mine: %q", r.Content)
				}

				// A story scheduled for tomorrow, with its own address.
				at := time.Now().Add(24 * time.Hour).Truncate(time.Second).UTC()
				q := w.newPost("Tomorrow", para("later"), func(p *core.Post) { p.Slug = "tomorrow-" + w.tag })
				w.submit(q.ID, core.StatusFuture, &at)
				q = w.wait(q.ID)
				if r = w.want(q, core.SyncSynced); r.Status != core.StatusFuture || !r.Date.Equal(at) || r.Slug != q.Slug {
					t.Fatalf("schedule: %s %v %s", r.Status, r.Date, r.Slug)
				}

				// Both go to the trash.
				for _, id := range []string{p.ID, q.ID} {
					if _, err := w.eng.Trash(t.Context(), id); err != nil {
						t.Fatal(err)
					}
					got := w.wait(id)
					if r = w.want(got, core.SyncSynced); r.Status != core.StatusTrash || got.Status != core.StatusTrash {
						t.Fatalf("trash: %s %s", r.Status, got.Status)
					}
				}
			})
		}
		t.Run("contributor", func(t *testing.T) {
			l.t = t
			w := l.world("contributor")
			p := w.newPost("Letter", para("Dear editor"))
			if _, err := w.eng.Submit(t.Context(), p.ID, core.SubmitRequest{Revision: p.Revision, Status: core.StatusPublish}); codeOf(err) != core.IssueCannotPublish {
				t.Fatalf("contributor publish: %v", err)
			}
			w.submit(p.ID, core.StatusPending, nil)
			p = w.wait(p.ID)
			if r := w.want(p, core.SyncSynced); r.Status != core.StatusPending || p.Status != core.StatusPending {
				t.Fatalf("%s %s", r.Status, p.Status)
			}
			w.edit(p.ID, func(p *core.Post) { p.Content += para("PS") })
			w.submit(p.ID, core.StatusPending, nil)
			if p = w.wait(p.ID); !strings.Contains(w.want(p, core.SyncSynced).Content, "PS") {
				t.Fatal("update of a pending story")
			}
			if _, err := w.eng.Trash(t.Context(), p.ID); err != nil {
				t.Fatal(err)
			}
			if p = w.wait(p.ID); w.want(p, core.SyncSynced).Status != core.StatusTrash {
				t.Fatal("trash")
			}
		})
		t.Run("pull", func(t *testing.T) {
			l.t = t
			w := l.world("editor")
			// The first pull brings the seeded stories; a story made on the site
			// afterwards arrives with the next.
			deadline := time.Now().Add(2 * time.Minute)
			for {
				st, _ := w.eng.Status(t.Context(), w.prof.ID)
				if st.LastSyncAt != nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("no pull: %+v", st)
				}
				time.Sleep(200 * time.Millisecond)
			}
			title := "From the desk " + w.tag
			content := para("desk")
			status := core.StatusDraft
			r, err := w.client.CreatePost(t.Context(), w.cred("chief"), core.PostWrite{Title: &title, Content: &content, Status: &status})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { w.client.TrashPost(context.Background(), w.cred("admin"), r.ID) })
			w.eng.SyncNow(w.prof.ID)
			for {
				if p, err := w.db.GetPostByWPID(t.Context(), w.prof.ID, r.ID); err == nil {
					if p.Title != title || p.SyncState != core.SyncSynced {
						t.Fatalf("%+v", p)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the desk's story did not arrive")
				}
				time.Sleep(200 * time.Millisecond)
			}
			page, _ := w.db.ListPosts(t.Context(), core.PostFilter{ProfileID: w.prof.ID, Limit: 200})
			if len(page.Items) < 10 || slices.ContainsFunc(page.Items, func(p core.Post) bool { return p.SyncState != core.SyncSynced }) {
				t.Errorf("first pull: %d posts", len(page.Items))
			}
		})
	})
}

func (w *liveWorld) edit(id string, change func(*core.Post)) {
	w.t.Helper()
	p := w.get(id)
	if _, err := w.db.EditPost(context.Background(), id, p.Revision, func(p *core.Post) error { change(p); return nil }); err != nil {
		w.t.Fatal(err)
	}
}

func fieldValue(f field, r core.RemotePost) any {
	v := core.RemotePost{}
	copyField(f, &v, r)
	switch f {
	case fTitle:
		return v.Title
	case fContent:
		return v.Content
	case fExcerpt:
		return v.Excerpt
	case fSlug:
		return v.Slug
	case fStatus:
		return v.Status
	case fDate:
		return v.Date
	case fFeatured:
		return v.FeaturedMedia
	case fCategories:
		return v.Categories
	case fTags:
		return v.Tags
	case fFormat:
		return v.Format
	}
	return v.Sticky
}
