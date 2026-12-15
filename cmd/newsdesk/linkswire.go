package main

import (
	"log/slog"

	"newsdesk/internal/core"
	"newsdesk/internal/links"
)

// newLinks checks a story's links from this computer (package M), with the
// proxy from the environment like the WordPress client. It never carries the
// site's sign-in.
func newLinks(_ *backend, _ *slog.Logger) core.Links {
	return links.New(links.Options{UserAgent: "NewsDesk/" + core.Version + " (link check)"})
}
