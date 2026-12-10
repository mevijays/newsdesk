package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// Errors every implementation must return (wrapped is fine; callers use errors.Is).
var (
	ErrNotFound = errors.New("not found")
	ErrStale    = errors.New("changed since it was loaded") // Post.Revision mismatch
	ErrOffline  = errors.New("site not reachable")          // safe to retry later
)

// IssueError is a failure already explained for the user.
type IssueError struct {
	Issue Issue
	Err   error
}

func (e *IssueError) Error() string {
	if e.Err == nil {
		return e.Issue.Code + ": " + e.Issue.Title
	}
	return fmt.Sprintf("%s: %s: %v", e.Issue.Code, e.Issue.Title, e.Err)
}
func (e *IssueError) Unwrap() error { return e.Err }

// Store is the SQLite database. Implemented by internal/store.
type Store interface {
	ListProfiles(ctx context.Context) ([]Profile, error) // most recently used first
	GetProfile(ctx context.Context, id string) (Profile, error)
	// SaveProfile inserts or updates.
	SaveProfile(ctx context.Context, p Profile) error
	// DeleteProfile removes the profile, its secret and all of its local content.
	DeleteProfile(ctx context.Context, id string) error

	// SavePost inserts when Revision is 0, else updates only if the stored
	// revision equals p.Revision (ErrStale otherwise). It returns the stored post
	// with the new Revision and UpdatedAt, and keeps the search index current.
	SavePost(ctx context.Context, p Post) (Post, error)
	GetPost(ctx context.Context, id string) (Post, error)
	GetPostByWPID(ctx context.Context, profileID string, wpID int64) (Post, error)
	ListPosts(ctx context.Context, f PostFilter) (PostPage, error)
	// DeletePost removes the local copy only.
	DeletePost(ctx context.Context, id string) error
	// CountPosts returns the number of posts per status.
	CountPosts(ctx context.Context, profileID string) (map[string]int, error)

	AddPostVersion(ctx context.Context, v PostVersion) (int64, error)
	ListPostVersions(ctx context.Context, postID string) ([]PostVersion, error) // newest first, no Doc or Content
	GetPostVersion(ctx context.Context, id int64) (PostVersion, error)
	PruneAutosaves(ctx context.Context, before time.Time) (int64, error)

	SaveMedia(ctx context.Context, m Media) error
	GetMedia(ctx context.Context, id string) (Media, error)
	FindMediaByHash(ctx context.Context, profileID, sha256 string) (Media, error)
	ListMedia(ctx context.Context, profileID, search string, limit, offset int) ([]Media, int, error)
	DeleteMedia(ctx context.Context, id string) error

	// ReplaceTerms swaps the full cached set for one taxonomy in one transaction.
	ReplaceTerms(ctx context.Context, profileID, taxonomy string, terms []Term) error
	ListTerms(ctx context.Context, profileID, taxonomy string) ([]Term, error)

	EnqueueOutbox(ctx context.Context, items ...OutboxItem) ([]int64, error) // all or nothing
	// ClaimOutbox marks the next due item running and returns it. It skips posts
	// whose earlier item is not done. ErrNotFound when nothing is due.
	ClaimOutbox(ctx context.Context, now time.Time) (OutboxItem, error)
	UpdateOutbox(ctx context.Context, item OutboxItem) error
	ListOutbox(ctx context.Context, profileID string) ([]OutboxItem, error) // excludes done
	// ResetRunningOutbox returns items left running by a crash to the queue.
	ResetRunningOutbox(ctx context.Context) (int64, error)

	GetSettings(ctx context.Context) (Settings, error)
	SaveSettings(ctx context.Context, s Settings) error

	LogActivity(ctx context.Context, profileID, kind, message string) error

	Close() error
}

// Secrets stores encrypted values in the same database. Implemented by internal/secrets.
// Names: "profile:<id>" for application passwords, "ai:key" for the AI key.
type Secrets interface {
	Set(ctx context.Context, name, value string) error
	Get(ctx context.Context, name string) (string, error) // ErrNotFound when absent
	Delete(ctx context.Context, name string) error
}

// ProfileSecret is the Secrets name of a profile's application password.
func ProfileSecret(profileID string) string { return "profile:" + profileID }

// AISecret is the Secrets name of the AI endpoint key. It may be absent: local
// endpoints often need none.
const AISecret = "ai:key"

// Credentials identify one account on one site.
type Credentials struct {
	RestURL     string
	Username    string
	AppPassword string
}

// RemotePost is a post as WordPress returns it with context=edit. Times are UTC.
type RemotePost struct {
	ID            int64
	Title         string // raw
	Content       string // raw block markup
	Excerpt       string // raw
	Slug          string
	Status        string
	Date          time.Time
	Modified      time.Time
	AuthorID      int64
	FeaturedMedia int64
	Categories    []int64
	Tags          []int64
	Format        string
	Sticky        bool
	Link          string
}

// PostWrite holds fields to create or change; nil fields are not sent.
type PostWrite struct {
	Title         *string
	Content       *string
	Excerpt       *string
	Slug          *string
	Status        *string
	Date          *time.Time // sent as date_gmt
	FeaturedMedia *int64
	Categories    *[]int64
	Tags          *[]int64
	Format        *string
	Sticky        *bool
}

// RemoteQuery selects remote posts; results are ordered by modified, newest first.
type RemoteQuery struct {
	Statuses      []string
	ModifiedAfter time.Time
	Slug          string
	Page          int // from 1
	PerPage       int // max 100
}

// RemoteMedia is an uploaded attachment.
type RemoteMedia struct {
	ID        int64
	SourceURL string
	Slug      string
}

// MediaUpload describes a file to upload.
type MediaUpload struct {
	FileName string
	MIME     string
	Size     int64
	Body     io.Reader
	AltText  string
	Caption  string
	Title    string
}

// WordPress talks to one site per call. Implemented by internal/wp.
// Failures are *IssueError where the cause is known. Network failures also match ErrOffline.
type WordPress interface {
	// Check probes whatever the user typed ("example.com", a wp-admin link, ...).
	// Site problems are reported in SiteCheck.Issues, not as an error.
	Check(ctx context.Context, rawURL string) (SiteCheck, error)
	// AuthorizeURL builds the approval link. An empty callback gives the manual flow.
	AuthorizeURL(check SiteCheck, appName, appID, callback string) (string, error)
	// Me verifies credentials and returns the account with its capabilities.
	Me(ctx context.Context, c Credentials) (RemoteUser, error)
	// SiteVersion returns the core version if the account may see it, else "".
	SiteVersion(ctx context.Context, c Credentials) (string, error)
	// RevokeSelf deletes the application password used for this request.
	RevokeSelf(ctx context.Context, c Credentials) error

	ListPosts(ctx context.Context, c Credentials, q RemoteQuery) (posts []RemotePost, total int, err error)
	GetPost(ctx context.Context, c Credentials, id int64) (RemotePost, error)
	CreatePost(ctx context.Context, c Credentials, w PostWrite) (RemotePost, error)
	UpdatePost(ctx context.Context, c Credentials, id int64, w PostWrite) (RemotePost, error)
	TrashPost(ctx context.Context, c Credentials, id int64) error

	UploadMedia(ctx context.Context, c Credentials, m MediaUpload) (RemoteMedia, error)
	FindMediaBySlug(ctx context.Context, c Credentials, slug string) (RemoteMedia, error)

	ListTerms(ctx context.Context, c Credentials, taxonomy string) ([]Term, error)
	// EnsureTag returns the ID of the tag, creating it if needed.
	EnsureTag(ctx context.Context, c Credentials, name string) (int64, error)
}
