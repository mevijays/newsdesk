package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"newsdesk/internal/core"
)

// Pictures from the sites are fetched without credentials or cookies. A
// story's text and a site's media list come from the site, so a hostile site
// chooses these addresses. The rules:
//   - http and https only, at every redirect, at most five of them.
//   - For /image (ownOnly) every hop must be on the profile's own host and port.
//   - Other hosts are reached only at public addresses, checked on the address
//     actually dialled, so DNS tricks cannot lead to this computer or its network.
//   - The profile's own host may be on a private network (a newsroom server), but
//     only over https or with a name that is local by definition: a certificate
//     check then stops a name that suddenly points somewhere else.
//   - The answer must be one of the four picture types and at most MaxUpload.
//   - One fetch per address at a time, four at most; failures are remembered,
//     and a host that does not answer is left alone for a while.

const (
	fetchTimeout = time.Minute
	hostPause    = 30 * time.Second // after a network failure
	missingPause = 10 * time.Minute // after an answer that is not a picture
)

var errPrivate = errors.New("the address is on a private network")

func clients(given *http.Client) (own, public *http.Client) {
	stop := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	transport := http.RoundTripper(&http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	})
	if given != nil && given.Transport != nil {
		transport = given.Transport
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !isPublic(ap.Addr()) {
			return errPrivate
		}
		return nil
	}}
	return &http.Client{Transport: transport, CheckRedirect: stop},
		&http.Client{CheckRedirect: stop, Transport: &http.Transport{
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
			MaxIdleConnsPerHost:   2,
			IdleConnTimeout:       30 * time.Second,
			ForceAttemptHTTP2:     true,
		}}
}

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("fec0::/10"),
}

func isPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	if nat64 := netip.MustParsePrefix("64:ff9b::/96"); nat64.Contains(ip) { // IPv6-only mobile networks
		b := ip.As16()
		return isPublic(netip.AddrFrom4([4]byte(b[12:])))
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// localName reports names that can only mean this computer or its network.
func localName(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().IsLoopback() || ip.Unmap().IsPrivate()
	}
	host = "." + strings.ToLower(strings.TrimSuffix(host, "."))
	for _, s := range []string{".localhost", ".local", ".test", ".internal", ".home.arpa"} {
		if strings.HasSuffix(host, s) {
			return true
		}
	}
	return false
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "http" {
		return "80"
	}
	return "443"
}

// owns reports whether u is on the site's host and port. http on port 80 and
// https on 443 count as the same, and u then takes the site's scheme.
func owns(site *url.URL, u *url.URL) bool {
	if !strings.EqualFold(strings.TrimSuffix(site.Hostname(), "."), strings.TrimSuffix(u.Hostname(), ".")) {
		return false
	}
	if port(site) == port(u) && site.Scheme == u.Scheme {
		return true
	}
	if u.Port() == "" && site.Port() == "" {
		u.Scheme = site.Scheme
		return true
	}
	return false
}

func webAddress(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || len(raw) > 4000 {
		return nil, fmt.Errorf("picture address: %w", core.ErrNotFound)
	}
	u.Fragment, u.RawFragment = "", ""
	return u, nil
}

// SiteImage opens a picture of the site, fetched once and kept. With ownOnly
// every address on the way must be on the profile's own host and port.
func (l *Library) SiteImage(ctx context.Context, site core.Profile, raw string, ownOnly, thumb bool) (*File, error) {
	path, err := l.fetch(ctx, site, raw, ownOnly)
	if err != nil {
		return nil, err
	}
	if thumb {
		path = l.thumb(ctx, path)
	}
	l.touch(path)
	return openFile(path)
}

func (l *Library) fetch(ctx context.Context, site core.Profile, raw string, ownOnly bool) (string, error) {
	dir, err := l.folder(site.ID)
	if err != nil {
		return "", err
	}
	home, err := url.Parse(site.SiteURL)
	if err != nil {
		return "", err
	}
	u, err := webAddress(raw)
	if err != nil || ownOnly && !owns(home, u) {
		return "", fmt.Errorf("picture address: %w", core.ErrNotFound)
	}
	sum := sha256.Sum256([]byte(u.String()))
	path := filepath.Join(dir, "cache", hex.EncodeToString(sum[:16]))
	if exists(path) {
		return path, nil
	}
	if err := l.failing(path); err != nil {
		return "", fmt.Errorf("failed recently: %w", err)
	}
	err = l.once(ctx, path, func() error {
		if exists(path) {
			return nil
		}
		err := l.download(home, u, ownOnly, path)
		if err != nil && !errors.Is(err, core.ErrOffline) {
			l.fail(path, missingPause, err)
		} else if err != nil {
			l.fail(path, hostPause, err)
		}
		return err
	})
	return path, err
}

func (l *Library) download(home, u *url.URL, ownOnly bool, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), l.timeout)
	defer cancel()
	l.fetches <- struct{}{}
	defer func() { <-l.fetches }()
	for range 6 {
		resp, err := l.get(ctx, home, u, ownOnly)
		if err != nil {
			return err
		}
		switch resp.StatusCode {
		case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
			resp.Body.Close()
			next, err := u.Parse(resp.Header.Get("Location"))
			if err != nil {
				return fmt.Errorf("bad redirect: %w", core.ErrNotFound)
			}
			if u, err = webAddress(next.String()); err != nil {
				return err
			}
			continue
		case http.StatusOK:
			defer resp.Body.Close()
			return l.keep(ctx, resp, path)
		}
		resp.Body.Close()
		return fmt.Errorf("the site answered %d: %w", resp.StatusCode, core.ErrNotFound)
	}
	return fmt.Errorf("too many redirects: %w", core.ErrNotFound)
}

func (l *Library) get(ctx context.Context, home, u *url.URL, ownOnly bool) (*http.Response, error) {
	own := owns(home, u)
	if ownOnly && !own {
		return nil, fmt.Errorf("redirect to another host: %w", core.ErrNotFound)
	}
	if err := l.failing("host:" + u.Host); err != nil {
		return nil, fmt.Errorf("%s did not answer recently: %w", u.Host, err)
	}
	client := l.public
	if own && (u.Scheme == "https" || localName(u.Hostname())) {
		client = l.own
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("picture address: %w", core.ErrNotFound)
	}
	req.Header.Set("User-Agent", "NewsDesk/"+core.Version)
	req.Header.Set("Accept", "image/jpeg,image/png,image/gif,image/webp")
	resp, err := client.Do(req)
	if errors.Is(err, errPrivate) {
		return nil, fmt.Errorf("%w: %w", errPrivate, core.ErrNotFound)
	}
	if err != nil {
		err = fmt.Errorf("%v: %w", err, core.ErrOffline)
		l.fail("host:"+u.Host, hostPause, err)
		return nil, err
	}
	return resp, nil
}

// keep stores the answer if it is a picture we know, as it came.
func (l *Library) keep(ctx context.Context, resp *http.Response, path string) error {
	if resp.ContentLength > MaxUpload {
		return fmt.Errorf("picture too large: %w", core.ErrNotFound)
	}
	f, err := os.CreateTemp(l.tmp, "fetch-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(resp.Body, MaxUpload+1))
	if err := errors.Join(err, finishFile(f)); err != nil {
		return fmt.Errorf("%v: %w", err, core.ErrOffline)
	}
	if n > MaxUpload {
		return fmt.Errorf("picture too large: %w", core.ErrNotFound)
	}
	return l.decoding(ctx, func() error {
		data, err := os.ReadFile(f.Name())
		if err != nil {
			return err
		}
		if _, err := inspect(data); err != nil {
			return fmt.Errorf("not a picture: %v: %w", err, core.ErrNotFound)
		}
		return l.place(f.Name(), path, n)
	})
}
