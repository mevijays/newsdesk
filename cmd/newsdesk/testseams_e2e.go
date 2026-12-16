//go:build e2etest

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"newsdesk/internal/core"
	"newsdesk/internal/secrets"
)

// masterKeyStore keeps the master key in a plain file in the data folder. Only
// for the browser-test build (make e2e-build): it gives no protection at all.
func masterKeyStore(dir string) secrets.KeyStore {
	return fileKeys(filepath.Join(dir, "TEST-ONLY-master-key"))
}

type fileKeys string

func (f fileKeys) Load() ([]byte, error) {
	b, err := os.ReadFile(string(f))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("test key file: %w", core.ErrNotFound)
	}
	return b, err
}

func (f fileKeys) Save(key []byte) error { return os.WriteFile(string(f), key, 0o600) }

// OfflineSwitch is the file whose presence makes every request to sites fail as
// if the network were down, so browser tests can work offline without stopping
// the shared WordPress test sites.
const OfflineSwitch = "TEST-ONLY-offline"

func siteHTTPClient(dir string) *http.Client {
	return &http.Client{Transport: offlineSwitch{path: filepath.Join(dir, OfflineSwitch), next: http.DefaultTransport.(*http.Transport).Clone()}}
}

type offlineSwitch struct {
	path string
	next *http.Transport
}

func (o offlineSwitch) RoundTrip(r *http.Request) (*http.Response, error) {
	if _, err := os.Stat(o.path); err == nil {
		if r.Body != nil {
			r.Body.Close()
		}
		o.next.CloseIdleConnections()
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	}
	return o.next.RoundTrip(r)
}

// UpdateAPISwitch is a file whose first line, an http:// address on this
// computer, replaces the GitHub API for the update check, so browser tests can
// answer with their own releases. It is read when the service starts. Without
// it the test build never reaches GitHub either.
const UpdateAPISwitch = "TEST-ONLY-update-api"

func updateAPIBase(dir string) string {
	const nowhere = "http://127.0.0.1:9" // the discard port: refused at once
	b, err := os.ReadFile(filepath.Join(dir, UpdateAPISwitch))
	if err != nil {
		return nowhere
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "http://127.0.0.1:") && !strings.HasPrefix(line, "http://localhost:") {
		return nowhere
	}
	return line
}
