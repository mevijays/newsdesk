package core

import "context"

// Milestone 4: links in a story, checked from this computer before publishing.

// MaxLinkCheck is the most links one check takes.
const MaxLinkCheck = 50

// Link problems, in LinkCheck.Problem.
const (
	LinkNotFound  = "not_found" // 404 or 410
	LinkBroken    = "server"    // 5xx
	LinkNoAnswer  = "no_answer" // timeout, refused, DNS failure, TLS error
	LinkBadURL    = "bad_url"   // not an absolute http(s) URL
	LinkUnchecked = "unchecked" // the site refuses checks (401, 403, 429): may still work for readers
)

// LinkCheck is the result for one URL. OK means a reader would most likely
// reach the page; Unchecked is not OK but is not shown as broken either.
type LinkCheck struct {
	URL      string `json:"url"` // as given
	OK       bool   `json:"ok"`
	Status   int    `json:"status"`   // last HTTP status, 0 when none came
	Problem  string `json:"problem"`  // "" when OK, else one of the Link* codes
	FinalURL string `json:"finalUrl"` // after redirects; "" when the same as URL
}

// Links checks links. Implemented by internal/links.
type Links interface {
	// Check returns one result per URL, in the same order. Duplicates are
	// checked once. ErrOffline when this computer has no connection at all.
	Check(ctx context.Context, urls []string) ([]LinkCheck, error)
}
