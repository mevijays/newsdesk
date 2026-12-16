package core

import (
	"context"
	"time"
)

// Milestone 5: a notice when a newer NewsDesk release exists on GitHub. Notice
// only: nothing is downloaded or installed. See UpdateRepo.

// UpdateStatus is what GET /api/updates returns. Latest, Name, URL and
// PublishedAt are set only while a release newer than Current is known.
type UpdateStatus struct {
	Enabled     bool       `json:"enabled"` // Settings.CheckUpdates
	Current     string     `json:"current"` // the running version
	Latest      string     `json:"latest,omitempty"`
	Name        string     `json:"name,omitempty"` // the release title as plain text, at most 80 letters
	URL         string     `json:"url,omitempty"`  // always https://github.com/<UpdateRepo>/releases/...
	PublishedAt *time.Time `json:"publishedAt,omitempty"`
	CheckedAt   *time.Time `json:"checkedAt,omitempty"` // last answer from GitHub, including "not changed"
	Dismissed   bool       `json:"dismissed"`           // the user chose "Not now" for Latest or a newer version
}

// UpdateRelease is the newest release GitHub named, already checked.
type UpdateRelease struct {
	Version     string     `json:"version"` // without a leading "v"
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	PublishedAt *time.Time `json:"publishedAt"`
}

// UpdateState is kept by the store between runs. Only internal/updates reads it.
type UpdateState struct {
	Release   *UpdateRelease `json:"release"`   // nil until GitHub named a usable release
	ETag      string         `json:"etag"`      // of the answer Release came from
	CheckedAt *time.Time     `json:"checkedAt"` // last answer from GitHub
	NextAt    *time.Time     `json:"nextAt"`    // no background request before this time
	Dismissed string         `json:"dismissed"` // version of the last "Not now"
	Failure   string         `json:"failure"`   // reason of the last failed check, logged once; "" after a success
}

// Updates reads GitHub releases. Implemented by internal/updates. It makes no
// request while Settings.CheckUpdates is false.
type Updates interface {
	Status(ctx context.Context) (UpdateStatus, error)
	// CheckNow asks GitHub at once. Failures to reach GitHub or to read its
	// answer wrap ErrOffline.
	CheckNow(ctx context.Context) (UpdateStatus, error)
	// Dismiss hides the notice for version and older ones. ErrNotFound when
	// version is not a release version.
	Dismiss(ctx context.Context, version string) (UpdateStatus, error)
	// Run checks in the background, at most once a day, until ctx ends.
	Run(ctx context.Context)
}
