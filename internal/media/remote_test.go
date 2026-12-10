package media

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"newsdesk/internal/core"
)

type site struct {
	*httptest.Server
	hits atomic.Int32
	mux  *http.ServeMux
}

func newSite(t *testing.T, jpg []byte) *site {
	s := &site{mux: http.NewServeMux()}
	s.mux.HandleFunc("/a.jpg", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
			t.Error("credentials sent")
		}
		time.Sleep(20 * time.Millisecond)
		w.Write(jpg)
	})
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		s.mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func profileOf(s *site) core.Profile { return core.Profile{ID: "p1", SiteURL: s.URL} }

func TestSiteImageIsFetchedOnce(t *testing.T) {
	jpg := encJPEG(t, quadrants(900, 600))
	s, l := newSite(t, jpg), newLibrary(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			f, err := l.SiteImage(context.Background(), profileOf(s), s.URL+"/a.jpg#x", true, false)
			if err != nil {
				t.Error(err)
				return
			}
			f.Close()
		})
	}
	wg.Wait()
	if s.hits.Load() != 1 {
		t.Fatalf("%d requests for one picture", s.hits.Load())
	}
	s.Close() // offline now: kept copies still work, thumbnails too
	f, err := l.SiteImage(context.Background(), profileOf(s), s.URL+"/a.jpg", true, true)
	if err != nil || f.Size == int64(len(jpg)) {
		t.Fatalf("thumbnail offline: %v", err)
	}
	f.Close()
	if _, err := l.SiteImage(context.Background(), profileOf(s), s.URL+"/other.jpg", true, false); !errors.Is(err, core.ErrOffline) {
		t.Fatalf("offline: %v", err)
	}
}

func TestOwnHostOnly(t *testing.T) {
	jpg := encJPEG(t, quadrants(90, 60))
	s, other, l := newSite(t, jpg), newSite(t, jpg), newLibrary(t)
	redirect := func(path, to string) {
		s.mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, http.StatusFound) })
	}
	redirect("/to-other", other.URL+"/a.jpg")
	redirect("/to-loopback", "http://127.0.0.1:1/a.jpg")
	redirect("/to-file", "file:///etc/passwd")
	redirect("/to-same", "/a.jpg")
	redirect("/loop", "/loop")
	for _, u := range []string{other.URL + "/a.jpg", s.URL + "/to-other", s.URL + "/to-loopback", s.URL + "/to-file", s.URL + "/loop",
		"ftp://" + s.Listener.Addr().String() + "/a.jpg", "http://user:pw@" + s.Listener.Addr().String() + "/a.jpg", "javascript:alert(1)", "/a.jpg",
		strings.Replace(s.URL, "127.0.0.1", "localhost", 1) + "/a.jpg"} {
		if _, err := l.SiteImage(context.Background(), profileOf(s), u, true, false); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s: %v", u, err)
		}
	}
	if other.hits.Load() != 0 {
		t.Fatal("another host was contacted")
	}
	if f, err := l.SiteImage(context.Background(), profileOf(s), s.URL+"/to-same", true, false); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
}

// Pictures of media entries may be on other hosts, but never at private addresses.
func TestRemoteMediaReachesOnlyPublicAddresses(t *testing.T) {
	jpg := encJPEG(t, quadrants(90, 60))
	s, inside, l := newSite(t, jpg), newSite(t, jpg), newLibrary(t)
	s.mux.HandleFunc("/to-inside", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, inside.URL+"/a.jpg", http.StatusFound)
	})
	s.mux.HandleFunc("/to-metadata", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	for _, u := range []string{inside.URL + "/a.jpg", s.URL + "/to-inside", s.URL + "/to-metadata", "http://10.0.0.1/a.jpg", "http://[::1]:9/a.jpg", "http://0.0.0.0:" + inside.URL[len("http://127.0.0.1:"):] + "/a.jpg"} {
		m := core.Media{ID: "r1", ProfileID: "p1", RemoteURL: u}
		start := time.Now()
		if _, err := l.Picture(context.Background(), profileOf(s), m, false); !errors.Is(err, core.ErrNotFound) || time.Since(start) > 3*time.Second {
			t.Errorf("%s: %v after %v", u, err, time.Since(start))
		}
	}
	if inside.hits.Load() != 0 {
		t.Fatal("a private address was contacted")
	}
	// The same rules with a public host: simulated by letting the public client dial loopback.
	l2 := newLibrary(t)
	l2.public = l2.own
	m := core.Media{ID: "r1", ProfileID: "p1", RemoteURL: inside.URL + "/a.jpg"}
	if f, err := l2.Picture(context.Background(), profileOf(s), m, false); err != nil || f.MIME != typeJPEG {
		t.Fatal(err)
	} else {
		f.Close()
	}
}

func TestOnlyPicturesAreKept(t *testing.T) {
	s, l := newSite(t, nil), newLibrary(t)
	l.timeout = 2 * time.Second
	s.mux.HandleFunc("/page.jpg", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html><script>alert(1)</script>") })
	s.mux.HandleFunc("/x.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	})
	s.mux.HandleFunc("/big.jpg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "60000000")
		w.Write([]byte{0xff, 0xd8, 0xff})
	})
	s.mux.HandleFunc("/endless.jpg", func(w http.ResponseWriter, r *http.Request) {
		chunk := make([]byte, 1<<20)
		copy(chunk, []byte{0xff, 0xd8, 0xff})
		for r.Context().Err() == nil {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	})
	s.mux.HandleFunc("/drip.jpg", func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			w.Write([]byte{0xff})
			w.(http.Flusher).Flush()
			time.Sleep(100 * time.Millisecond)
		}
	})
	s.mux.HandleFunc("/gone.jpg", http.NotFound)
	for _, path := range []string{"/page.jpg", "/x.svg", "/big.jpg", "/endless.jpg", "/drip.jpg", "/gone.jpg"} {
		start := time.Now()
		if _, err := l.SiteImage(context.Background(), profileOf(s), s.URL+path, true, false); err == nil || time.Since(start) > 5*time.Second {
			t.Errorf("%s: %v after %v", path, err, time.Since(start))
		}
	}
	// Not asked again on every render.
	hits := s.hits.Load()
	for range 10 {
		l.SiteImage(context.Background(), profileOf(s), s.URL+"/gone.jpg", true, false)
	}
	if s.hits.Load() != hits {
		t.Fatal("a failed picture was fetched again at once")
	}
}

func TestOfflineDoesNotWaitFor50Pictures(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	go func() { // accepts and never answers, like a dead link
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	defer ln.Close()
	l := newLibrary(t)
	l.own.Transport.(*http.Transport).ResponseHeaderTimeout = 500 * time.Millisecond
	p := core.Profile{ID: "p1", SiteURL: "http://" + addr}
	start := time.Now()
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			l.SiteImage(context.Background(), p, "http://"+addr+"/"+string(rune('a'+i%26))+string(rune('a'+i/26))+".jpg", true, false)
		})
	}
	wg.Wait()
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("50 pictures offline took %v", d)
	}
}

func TestCacheDropsLeastRecentlyUsed(t *testing.T) {
	jpg := encJPEG(t, quadrants(300, 200))
	s, l := newSite(t, jpg), newLibrary(t)
	for _, p := range []string{"/1.jpg", "/2.jpg", "/3.jpg"} {
		s.mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) { w.Write(jpg) })
	}
	if _, _, err := add(t, l, jpg); err != nil { // a local upload, never dropped
		t.Fatal(err)
	}
	l.limit = int64(2*len(jpg) + 10)
	get := func(path string) {
		f, err := l.SiteImage(context.Background(), profileOf(s), s.URL+path, true, false)
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		time.Sleep(5 * time.Millisecond)
	}
	get("/1.jpg")
	get("/2.jpg")
	get("/1.jpg")
	get("/3.jpg") // drops 2
	hits := s.hits.Load()
	get("/1.jpg")
	get("/3.jpg")
	if s.hits.Load() != hits {
		t.Fatal("a recently used picture was dropped")
	}
	get("/2.jpg")
	if s.hits.Load() != hits+1 || !l.Has(core.Media{ID: "m1", ProfileID: "p1"}) {
		t.Fatal("wrong picture dropped")
	}
}

func TestPublicAddresses(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "2606:4700::1111": true, "64:ff9b::808:808": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false, "100.64.0.1": false,
		"0.0.0.0": false, "::1": false, "fe80::1": false, "fd00::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false,
		"64:ff9b::a00:1": false, "224.0.0.1": false, "255.255.255.255": false, "2002:7f00:1::": false,
	} {
		if got := isPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: %v", addr, got)
		}
	}
}
