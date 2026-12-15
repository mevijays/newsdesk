package links

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func online() bool  { return true }
func offline() bool { return false }

func newChecker(o Options) *Checker {
	if o.HasNetwork == nil {
		o.HasNetwork = online
	}
	o.Proxy = noProxy(o.Proxy)
	return New(o)
}

// noProxy keeps the machine's proxy settings out of tests unless one is given.
func noProxy(p func(*http.Request) (*url.URL, error)) func(*http.Request) (*url.URL, error) {
	if p != nil {
		return p
	}
	return func(*http.Request) (*url.URL, error) { return nil, nil }
}

func check(t *testing.T, c *Checker, urls ...string) []core.LinkCheck {
	t.Helper()
	out, err := c.Check(t.Context(), urls)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(out) != len(urls) {
		t.Fatalf("got %d results for %d links", len(out), len(urls))
	}
	return out
}

func want(t *testing.T, got core.LinkCheck, ok bool, status int, problem string) {
	t.Helper()
	if got.OK != ok || got.Status != status || got.Problem != problem {
		t.Errorf("%s: got ok=%v status=%d problem=%q, want ok=%v status=%d problem=%q", got.URL, got.OK, got.Status, got.Problem, ok, status, problem)
	}
}

// site answers each path with the status in its name, such as /404, and counts requests.
type site struct {
	*httptest.Server
	mu      sync.Mutex
	hits    map[string]int
	methods []string
	headers []http.Header
}

func newSite(t *testing.T, extra func(w http.ResponseWriter, r *http.Request) bool) *site {
	s := &site{hits: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits[r.URL.Path]++
		s.methods = append(s.methods, r.Method+" "+r.URL.Path)
		s.headers = append(s.headers, r.Header.Clone())
		s.mu.Unlock()
		if extra != nil && extra(w, r) {
			return
		}
		code, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/"))
		if err != nil {
			code = http.StatusOK
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[path]
}

func TestStatuses(t *testing.T) {
	s := newSite(t, nil)
	c := newChecker(Options{})
	cases := []struct {
		path    string
		ok      bool
		problem string
	}{
		{"/200", true, ""},
		{"/204", true, ""},
		{"/404", false, core.LinkNotFound},
		{"/410", false, core.LinkNotFound},
		{"/500", false, core.LinkBroken},
		{"/503", false, core.LinkBroken},
		{"/401", false, core.LinkUnchecked},
		{"/403", false, core.LinkUnchecked},
		{"/429", false, core.LinkUnchecked},
		{"/999", false, core.LinkUnchecked},
		{"/400", false, core.LinkUnchecked},
	}
	var urls []string
	for _, tc := range cases {
		urls = append(urls, s.URL+tc.path)
	}
	out := check(t, c, urls...)
	for i, tc := range cases {
		status, _ := strconv.Atoi(tc.path[1:])
		want(t, out[i], tc.ok, status, tc.problem)
		if out[i].URL != urls[i] || out[i].FinalURL != "" {
			t.Errorf("%s: url %q final %q", tc.path, out[i].URL, out[i].FinalURL)
		}
	}
}

func TestHeadThenGet(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == "/no-head" && r.Method == http.MethodHead:
			w.WriteHeader(http.StatusMethodNotAllowed)
		case r.URL.Path == "/not-impl" && r.Method == http.MethodHead:
			w.WriteHeader(http.StatusNotImplemented)
		case r.URL.Path == "/gone-on-get" && r.Method == http.MethodHead:
			w.WriteHeader(http.StatusMethodNotAllowed)
		case r.URL.Path == "/gone-on-get":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodGet:
			w.Write([]byte(big)) // only the first 64 kB are read
		default:
			return false
		}
		return true
	})
	c := newChecker(Options{})
	out := check(t, c, s.URL+"/no-head", s.URL+"/not-impl", s.URL+"/gone-on-get", s.URL+"/plain")
	want(t, out[0], true, 200, "")
	want(t, out[1], true, 200, "")
	want(t, out[2], false, 404, core.LinkNotFound)
	want(t, out[3], true, 200, "")
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.methods {
		if m == "GET /plain" {
			t.Error("GET sent for a link that answered HEAD")
		}
	}
	for _, h := range s.headers {
		if got := h.Get("User-Agent"); !strings.HasPrefix(got, "NewsDesk/") || !strings.HasSuffix(got, "(link check)") {
			t.Errorf("User-Agent %q", got)
		}
	}
}

func TestRedirects(t *testing.T) {
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) bool {
		p := r.URL.Path
		switch {
		case p == "/moved":
			http.SetCookie(w, &http.Cookie{Name: "track", Value: "1"})
			http.Redirect(w, r, "/moved-again", http.StatusMovedPermanently)
		case p == "/moved-again":
			http.Redirect(w, r, "/200", http.StatusFound)
		case p == "/to-missing":
			http.Redirect(w, r, "/404", http.StatusFound)
		case strings.HasPrefix(p, "/hop/"):
			n, _ := strconv.Atoi(strings.TrimPrefix(p, "/hop/"))
			if n == 0 {
				w.WriteHeader(http.StatusOK)
			} else {
				http.Redirect(w, r, "/hop/"+strconv.Itoa(n-1), http.StatusFound)
			}
		case p == "/to-login":
			http.Redirect(w, r, "http://reader:secret@"+r.Host+"/200", http.StatusFound)
		case p == "/to-mail":
			http.Redirect(w, r, "mailto:desk@example.com", http.StatusFound)
		default:
			return false
		}
		return true
	})
	c := newChecker(Options{})
	out := check(t, c, s.URL+"/moved", s.URL+"/to-missing", s.URL+"/hop/5", s.URL+"/hop/6", s.URL+"/to-login", s.URL+"/to-mail")
	want(t, out[0], true, 200, "")
	if out[0].FinalURL != s.URL+"/200" {
		t.Errorf("final URL %q", out[0].FinalURL)
	}
	want(t, out[1], false, 404, core.LinkNotFound)
	want(t, out[2], true, 200, "") // five redirects are followed
	want(t, out[3], false, 302, core.LinkNoAnswer)
	want(t, out[4], false, 302, core.LinkNoAnswer)
	want(t, out[5], false, 302, core.LinkNoAnswer)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.headers {
		if h.Get("Cookie") != "" || h.Get("Authorization") != "" {
			t.Errorf("sent cookie %q or credentials %q", h.Get("Cookie"), h.Get("Authorization"))
		}
	}
}

func TestBadURLs(t *testing.T) {
	c := newChecker(Options{HasNetwork: offline})
	bad := []string{"", "/news/today", "news.example/today", "ftp://news.example/file", "mailto:desk@example.com", "http://", "https://:443/",
		"http://reader:secret@news.example/", " http://news.example/", "javascript:alert(1)", "http://news.example/" + strings.Repeat("a", maxURL)}
	out := check(t, c, bad...)
	for _, r := range out {
		want(t, r, false, 0, core.LinkBadURL)
	}
}

func TestDuplicatesOnceInOrder(t *testing.T) {
	s := newSite(t, nil)
	c := newChecker(Options{})
	a, b := s.URL+"/200", s.URL+"/404"
	out := check(t, c, a, b, a, "nope", a)
	for i, u := range []string{a, b, a, "nope", a} {
		if out[i].URL != u {
			t.Errorf("result %d is for %q, want %q", i, out[i].URL, u)
		}
	}
	want(t, out[4], true, 200, "")
	want(t, out[1], false, 404, core.LinkNotFound)
	if n := s.count("/200"); n != 1 {
		t.Errorf("%d requests for a link given three times", n)
	}
}

func TestNoAnswer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + ln.Addr().String() + "/"
	ln.Close()
	tlsSite := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	tlsSite.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused certificate is expected
	tlsSite.StartTLS()
	defer tlsSite.Close()
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer slow.Close()
	defer close(release)

	c := newChecker(Options{PerLink: 300 * time.Millisecond})
	out := check(t, c, closed, tlsSite.URL+"/", slow.URL+"/")
	for _, r := range out {
		want(t, r, false, 0, core.LinkNoAnswer)
	}
}

func TestWholeCheckTimeLimit(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer slow.Close()
	defer close(release)
	c := newChecker(Options{PerLink: time.Hour, Total: 300 * time.Millisecond})
	var urls []string
	for i := range 20 {
		urls = append(urls, slow.URL+"/"+strconv.Itoa(i))
	}
	start := time.Now()
	out := check(t, c, urls...)
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("took %v", d)
	}
	for _, r := range out {
		want(t, r, false, 0, core.LinkUnchecked) // ran out of time: not shown as broken
	}
}

func TestAtMostSixAtATime(t *testing.T) {
	var now, peak atomic.Int32
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) bool {
		n := now.Add(1)
		defer now.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		return false
	})
	c := newChecker(Options{})
	var urls []string
	for i := range core.MaxLinkCheck {
		urls = append(urls, s.URL+"/"+strconv.Itoa(200)+"?n="+strconv.Itoa(i))
	}
	for _, r := range check(t, c, urls...) {
		want(t, r, true, 200, "")
	}
	if p := peak.Load(); p > parallel || p < 2 {
		t.Errorf("at most %d at once, want 2 to %d", p, parallel)
	}
}

func TestTooMany(t *testing.T) {
	c := newChecker(Options{})
	if _, err := c.Check(t.Context(), make([]string, core.MaxLinkCheck+1)); err == nil {
		t.Error("51 links accepted")
	}
}

func TestOffline(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := "http://" + ln.Addr().String() + "/"
	ln.Close()
	s := newSite(t, nil)

	// A computer without any network: everything fails to connect.
	if _, err := newChecker(Options{HasNetwork: offline}).Check(t.Context(), []string{refused, refused + "x"}); !errors.Is(err, core.ErrOffline) {
		t.Errorf("no network: got %v, want ErrOffline", err)
	}
	// One answer is enough to know the computer is online.
	out := check(t, newChecker(Options{HasNetwork: offline}), refused, s.URL+"/200")
	want(t, out[1], true, 200, "")
	// Online, a dead site is just a dead link.
	out = check(t, newChecker(Options{}), refused)
	want(t, out[0], false, 0, core.LinkNoAnswer)
	// Nothing was requested: nothing to say about the network.
	out = check(t, newChecker(Options{HasNetwork: offline}), "not a link")
	want(t, out[0], false, 0, core.LinkBadURL)
}

func TestNetworkDownErrors(t *testing.T) {
	dial := func(errno syscall.Errno) error {
		return &url.Error{Op: "Head", URL: "https://news.example/", Err: &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", errno)}}
	}
	cases := []struct {
		name string
		err  error
		down bool
	}{
		{"no route", dial(syscall.ENETUNREACH), true},
		{"network down", dial(syscall.ENETDOWN), true},
		{"refused", dial(syscall.ECONNREFUSED), false},
		{"name server silent", &net.DNSError{Err: "i/o timeout", Name: "news.example", IsTimeout: true}, true},
		{"name server failing", &net.DNSError{Err: "server misbehaving", Name: "news.example", IsTemporary: true}, true},
		{"no such name", &net.DNSError{Err: "no such host", Name: "news.example", IsNotFound: true}, false},
		{"timeout", &url.Error{Op: "Head", URL: "https://news.example/", Err: context.DeadlineExceeded}, false},
		{"cut off", &url.Error{Op: "Head", URL: "https://news.example/", Err: errors.New("EOF")}, false},
	}
	for _, tc := range cases {
		if got := networkDown(tc.err); got != tc.down {
			t.Errorf("%s: networkDown %v", tc.name, got)
		}
	}
	// A computer whose every link says "no route" is offline even if it has an address.
	c := newChecker(Options{})
	if !c.offline([]result{{tried: true, netDown: true}, {tried: true, netDown: true}}) || c.offline([]result{{tried: true, netDown: true}, {tried: true}}) {
		t.Error("offline from failures")
	}
}

func TestNeverRequestsItself(t *testing.T) {
	self := newSite(t, nil)
	port := self.Listener.Addr().(*net.TCPAddr).Port
	other := newSite(t, func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, "http://localhost:"+strconv.Itoa(port)+"/api/app/quit", http.StatusFound)
		return true
	})
	c := newChecker(Options{})
	c.ExcludePort(port)
	p := strconv.Itoa(port)
	out := check(t, c, self.URL+"/200", "http://localhost:"+p+"/", "http://app.localhost:"+p+"/", "http://[::1]:"+p+"/", other.URL+"/away")
	for _, r := range out {
		want(t, r, false, r.Status, core.LinkUnchecked)
	}
	if out[4].Status != http.StatusFound {
		t.Errorf("redirect status %d", out[4].Status)
	}
	self.mu.Lock()
	n := len(self.methods)
	self.mu.Unlock()
	if n != 0 {
		t.Errorf("NewsDesk's own address was requested %d times", n)
	}
	// Names that resolve to this computer are stopped when connecting.
	for _, addr := range []string{"127.0.0.1:" + p, "[::1]:" + p, "0.0.0.0:" + p, "[::ffff:127.0.0.1]:" + p} {
		if err := c.refuseSelf("tcp", addr, nil); !errors.Is(err, errSelf) {
			t.Errorf("%s: %v", addr, err)
		}
	}
	for _, addr := range []string{"127.0.0.1:8172", "192.168.1.10:" + p} {
		if err := c.refuseSelf("tcp", addr, nil); err != nil {
			t.Errorf("%s refused: %v", addr, err)
		}
	}
	// Other ports on this computer are checked like any site (the test sites are there).
	want(t, check(t, c, other.URL+"/")[0], false, 302, core.LinkUnchecked)
	want(t, check(t, New(Options{HasNetwork: online, Proxy: noProxy(nil)}), self.URL+"/200")[0], true, 200, "")
}

func TestUsesProxy(t *testing.T) {
	var seen atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store(r.URL.String())
		w.WriteHeader(http.StatusOK)
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	c := newChecker(Options{Proxy: http.ProxyURL(pu)})
	want(t, check(t, c, "http://news.invalid/story")[0], true, 200, "")
	if seen.Load() != "http://news.invalid/story" {
		t.Errorf("proxy saw %v", seen.Load())
	}
}

func TestCancelled(t *testing.T) {
	started := make(chan struct{}, core.MaxLinkCheck)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer slow.Close()
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		<-started
		cancel()
	}()
	c := newChecker(Options{PerLink: time.Hour, Total: time.Hour})
	done := make(chan error, 1)
	go func() {
		_, err := c.Check(ctx, []string{slow.URL + "/a", slow.URL + "/b", slow.URL + "/c"})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("got %v, want context.Canceled", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Check did not stop when cancelled")
	}
}
