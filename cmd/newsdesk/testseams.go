//go:build !e2etest

package main

import (
	"net/http"

	"newsdesk/internal/secrets"
)

// masterKeyStore is the OS keychain. Builds tagged e2etest keep the key in the
// data folder instead, so browser tests never touch the real keychain.
func masterKeyStore(dir string) secrets.KeyStore { return secrets.OSKeyStore() }

// siteHTTPClient is nil: the WordPress client and media library use their own.
func siteHTTPClient(dir string) *http.Client { return nil }

// updateAPIBase is "": the update check asks the real GitHub API.
func updateAPIBase(dir string) string { return "" }
