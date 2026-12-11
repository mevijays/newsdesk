package syncer

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	pathpkg "path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"newsdesk/internal/core"
	"newsdesk/internal/store"
)

// Tests run in a synctest bubble: time is fake and moves only when every
// goroutine waits, and a goroutine left behind fails the test.

type world struct {
	t       *testing.T
	db      *store.DB
	site    *fakeWP
	files   *fakeFiles
	secrets *fakeSecrets
	prof    core.Profile
	user    *fakeUser
	eng     *Engine
	cancel  context.CancelFunc
	done    chan struct{}
	noPulls bool
	path    string
	clock   time.Duration // this computer's clock minus the true time
}

func newWorld(t *testing.T, role string) *world {
	return newWorldOn(t, role, newFakeWP(), pathpkg.Join(t.TempDir(), "newsdesk.db"))
}

func newWorldOn(t *testing.T, role string, site *fakeWP, path string) *world {
	t.Helper()
	db, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	u := site.users[role]
	w := &world{t: t, db: db, path: path, site: site, files: &fakeFiles{data: map[string][]byte{}}, secrets: &fakeSecrets{m: map[string]string{}}, user: u}
	w.prof = core.Profile{ID: "p" + role, Label: role, SiteURL: "https://site.test", RestURL: "https://site.test/wp-json/", Timezone: "Asia/Kolkata",
		User: core.RemoteUser{ID: u.id, Username: role, DisplayName: u.name, Capabilities: u.caps}, Status: core.ProfileConnected, CreatedAt: time.Now()}
	if err := db.SaveProfile(t.Context(), w.prof); err != nil && !strings.Contains(err.Error(), "already exists") {
		t.Fatal(err)
	}
	w.secrets.m[core.ProfileSecret(w.prof.ID)] = u.password
	s, _ := db.GetSettings(t.Context())
	s.ActiveProfileID = w.prof.ID
	if err := db.SaveSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) start() {
	w.t.Helper()
	if w.done != nil {
		w.t.Fatal("engine already running")
	}
	w.eng = w.newEngine()
	w.eng.pullsOff = w.noPulls
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel, w.done = cancel, make(chan struct{})
	go func(done chan struct{}) {
		w.eng.Run(ctx)
		close(done)
	}(w.done)
}

// restart stops the engine at once and opens the database again, as after a
// crash of the whole program.
func (w *world) restart() {
	w.t.Helper()
	w.stop()
	w.eng = nil
	w.db.Close()
	db, err := store.Open(context.Background(), w.path)
	if err != nil {
		w.t.Fatal(err)
	}
	w.db = db
	w.t.Cleanup(func() { db.Close() })
	w.start()
}

// kill stops the engine as a crash would: nothing is written after it.
func (w *world) kill() { w.cancel() }

func (w *world) stop() {
	if w.done == nil {
		return
	}
	w.cancel()
	<-w.done
	w.done = nil
}

// settle lets time pass until nothing waits in the outbox, or the engine stopped.
func (w *world) settle() {
	w.t.Helper()
	for range 400 {
		synctest.Wait()
		select {
		case <-w.done:
			w.done = nil
			return
		default:
		}
		if w.quiet() {
			return
		}
		time.Sleep(20 * time.Second)
	}
	items, _ := w.db.ListOutbox(context.Background(), w.prof.ID)
	w.t.Fatalf("the outbox does not empty: %+v", items)
}

func (w *world) quiet() bool {
	items, err := w.db.ListOutbox(context.Background(), w.prof.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, i := range items {
		if i.State == "queued" || i.State == "running" {
			return false
		}
	}
	return true
}

// run starts the engine, lets it finish its work and stops it.
func (w *world) run() {
	w.t.Helper()
	w.start()
	w.settle()
	w.stop()
}

func (w *world) newPost(title, content string, change ...func(*core.Post)) core.Post {
	w.t.Helper()
	p := core.Post{ID: newID(), ProfileID: w.prof.ID, Title: title, Content: content, Status: core.StatusDraft, SyncState: core.SyncLocal,
		AuthorID: w.user.id, AuthorName: w.user.name, CreatedAt: time.Now()}
	for _, c := range change {
		c(&p)
	}
	p, err := w.db.SavePost(context.Background(), p)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) image(name string) string {
	w.t.Helper()
	id := newID()
	data := []byte("image " + name)
	if err := w.db.SaveMedia(context.Background(), core.Media{ID: id, ProfileID: w.prof.ID, FileName: name, MIME: "image/jpeg",
		Size: int64(len(data)), AltText: "alt " + name, CreatedAt: time.Now()}); err != nil {
		w.t.Fatal(err)
	}
	w.files.put(id, data)
	return id
}

func imageBlock(mediaID string) string {
	return fmt.Sprintf(`<!-- wp:image {"id":"nd:%[1]s","sizeSlug":"full"} -->`+"\n"+
		`<figure class="wp-block-image size-full"><img src="newsdesk-media://%[1]s" alt="" class="wp-image-nd:%[1]s"/></figure>`+"\n<!-- /wp:image -->", mediaID)
}

func para(s string) string { return "<!-- wp:paragraph -->\n<p>" + s + "</p>\n<!-- /wp:paragraph -->" }

func (w *world) get(id string) core.Post {
	w.t.Helper()
	p, err := w.db.GetPost(context.Background(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) edit(id string, change func(*core.Post)) core.Post {
	w.t.Helper()
	for {
		p := w.get(id)
		p, err := w.db.EditPost(context.Background(), id, p.Revision, func(p *core.Post) error {
			change(p)
			return nil
		})
		if err == nil {
			return p
		}
		if !strings.Contains(err.Error(), core.ErrStale.Error()) {
			w.t.Fatal(err)
		}
	}
}

func (w *world) submit(id, status string, at *time.Time) core.Post {
	w.t.Helper()
	p, err := w.engine().Submit(context.Background(), id, core.SubmitRequest{Revision: w.get(id).Revision, Status: status, ScheduledAt: at})
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

// engine returns the running engine, or a stopped one for calls that need none.
func (w *world) engine() *Engine {
	if w.eng == nil {
		w.eng = w.newEngine()
	}
	return w.eng
}

func (w *world) newEngine() *Engine {
	w.site.mu.Lock()
	w.site.localSkew = w.clock
	w.site.mu.Unlock()
	clock := w.clock
	var log *slog.Logger
	if os.Getenv("SYNCER_LOG") != "" {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return New(Deps{Store: w.db, Secrets: w.secrets, WordPress: w.site, Files: w.files, Log: log, Now: func() time.Time { return time.Now().Add(clock) }})
}

func (w *world) posts() []core.Post {
	w.t.Helper()
	page, err := w.db.ListPosts(context.Background(), core.PostFilter{ProfileID: w.prof.ID, Limit: 200})
	if err != nil {
		w.t.Fatal(err)
	}
	return page.Items
}

// checkSite asserts what must always hold on the site: no story twice, no
// temporary slug, now or as an old address, and no image twice.
func (w *world) checkSite() {
	w.t.Helper()
	seen := map[string]bool{}
	for _, p := range w.site.live() {
		if isDraftSlug(p.Slug) {
			w.t.Errorf("temporary slug left on post %d (%s)", p.ID, p.Status)
		}
		if seen[p.Title] {
			w.t.Errorf("story %q is twice on the site", p.Title)
		}
		seen[p.Title] = true
		if strings.Contains(p.Content, "newsdesk-media") || strings.Contains(p.Content, "nd:") {
			w.t.Errorf("placeholder sent to the site: %s", p.Content)
		}
	}
	w.site.mu.Lock()
	defer w.site.mu.Unlock()
	for id, old := range w.site.oldSlugs {
		if slices.ContainsFunc(old, isDraftSlug) {
			w.t.Errorf("post %d keeps a redirect from its temporary slug", id)
		}
	}
	names := map[string]bool{}
	for _, m := range w.site.media {
		if names[m.AltText] {
			w.t.Errorf("image %q uploaded twice", m.AltText)
		}
		names[m.AltText] = true
	}
}

type fakeFiles struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (f *fakeFiles) put(id string, b []byte) {
	f.mu.Lock()
	f.data[id] = b
	f.mu.Unlock()
}

func (f *fakeFiles) Open(m core.Media) (io.ReadCloser, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.data[m.ID]
	if !ok {
		return nil, 0, core.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), nil
}

type fakeSecrets struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *fakeSecrets) Set(_ context.Context, name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[name] = value
	return nil
}

func (s *fakeSecrets) Get(_ context.Context, name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[name]
	if !ok {
		return "", core.ErrNotFound
	}
	return v, nil
}

func (s *fakeSecrets) Delete(_ context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, name)
	return nil
}

func dbPath(t *testing.T) string { return pathpkg.Join(t.TempDir(), "newsdesk.db") }
