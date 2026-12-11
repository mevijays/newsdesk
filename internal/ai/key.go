package ai

import (
	"encoding/json"
	"net"
	"net/url"
	"strings"
)

// storedKey is the form of the key in Secrets. It remembers the address the key
// was entered for, so that changing the address never sends the key to a new host.
type storedKey struct {
	Origin string `json:"origin"`
	Key    string `json:"key"`
}

// SealKey returns the value to store under core.AISecret for a key entered while
// baseURL was the AI address.
func SealKey(baseURL, key string) string {
	b, _ := json.Marshal(storedKey{Origin: origin(baseURL), Key: key})
	return string(b)
}

// openKey returns the stored key when it was entered for the host of baseURL.
// otherHost is true when a key is stored, but for another host.
func openKey(stored, baseURL string) (key string, otherHost bool) {
	var k storedKey
	if json.Unmarshal([]byte(stored), &k) != nil || k.Key == "" {
		return "", stored != ""
	}
	if k.Origin == "" || k.Origin != origin(baseURL) {
		return "", true
	}
	return k.Key, false
}

// origin is scheme, host and port, in lower case and with the default port written out.
func origin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[scheme]
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")), port)
}

// hostOf is the host and port to name in messages.
func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}
