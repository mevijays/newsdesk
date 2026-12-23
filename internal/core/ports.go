package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Errors every implementation must return (wrapped is fine; callers use errors.Is).
var (
	ErrNotFound = errors.New("not found")
	ErrStale    = errors.New("changed since it was loaded") // Post.Revision mismatch
	ErrOffline  = errors.New("site not reachable")          // safe to retry later
	ErrBusy     = errors.New("being sent right now")
	ErrInUse    = errors.New("still used by a story")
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
	// PatchProfile changes the stored profile in one transaction. Use it, not
	// SaveProfile, for every change to an existing profile.
	PatchProfile(ctx context.Context, id string, change func(*Profile) error) (Profile, error)
	// DeleteProfile removes the profile, its secret and all of its local content.
	DeleteProfile(ctx context.Context, id string) error

	// SavePost inserts when Revision is 0, else updates only if the stored
	// revision equals p.Revision (ErrStale otherwise). It returns the stored post
	// with the new Revision and UpdatedAt, and keeps the search index current.
	// It writes every field: use it to create a post, and in the sync engine to
	// replace the text with the site's. Otherwise use the three methods below. An
	// error from their change function is returned and nothing is stored.
	SavePost(ctx context.Context, p Post) (Post, error)
	// EditPost changes the user's fields (see Post), ErrStale on another revision.
	// A synced post becomes dirty; other sync states stay. If no field differs,
	// nothing is written and the revision stays.
	EditPost(ctx context.Context, id string, revision int64, change func(*Post) error) (Post, error)
	// SetPostSync changes the sync engine's fields. Compare Revision inside change
	// to learn whether the user has edited meanwhile.
	SetPostSync(ctx context.Context, id string, change func(*Post) error) (Post, error)
	// QueuePost is SetPostSync at a given revision (ErrStale otherwise) that also
	// replaces the post's waiting outbox items with the returned one. A running
	// item stays and finishes first.
	QueuePost(ctx context.Context, id string, revision int64, change func(*Post) (OutboxItem, error)) (Post, error)
	// UnqueuePost is SetPostSync that also removes the post's waiting items. ErrBusy
	// when one is running, ErrNotFound when there are none.
	UnqueuePost(ctx context.Context, id string, change func(*Post) error) (Post, error)
	GetPost(ctx context.Context, id string) (Post, error)
	GetPostByWPID(ctx context.Context, profileID string, wpID int64) (Post, error)
	ListPosts(ctx context.Context, f PostFilter) (PostPage, error)
	// DeletePost removes the local copy only.
	DeletePost(ctx context.Context, id string) error
	// DeleteTrashedPost is DeletePost in one transaction with its condition: the
	// post is in the trash (ErrStale otherwise) and has no unfinished outbox work
	// (ErrBusy otherwise), so the sync engine cannot change it in between.
	DeleteTrashedPost(ctx context.Context, id string) error
	// CountPosts returns the number of posts per status.
	CountPosts(ctx context.Context, profileID string) (map[string]int, error)
	// CountSyncStates returns the number of posts per sync state.
	CountSyncStates(ctx context.Context, profileID string) (map[string]int, error)

	AddPostVersion(ctx context.Context, v PostVersion) (int64, error)
	ListPostVersions(ctx context.Context, postID string) ([]PostVersion, error) // newest first, no Doc or Content
	// ListPostVersionsPage is one page of ListPostVersions and the number of all.
	// Limits are those of PostFilter.
	ListPostVersionsPage(ctx context.Context, postID string, limit, offset int) ([]PostVersion, int, error)
	GetPostVersion(ctx context.Context, id int64) (PostVersion, error)
	PruneAutosaves(ctx context.Context, before time.Time) (int64, error)
	// PrunePostVersions keeps, per post, the newest keepNewest versions and the
	// newest one of each UTC day of the last keepDays days before now, and
	// removes the rest. It returns how many it removed.
	PrunePostVersions(ctx context.Context, now time.Time, keepNewest, keepDays int) (int64, error)

	SaveMedia(ctx context.Context, m Media) error
	// PatchMedia changes the stored media in one transaction.
	PatchMedia(ctx context.Context, id string, change func(*Media) error) (Media, error)
	GetMedia(ctx context.Context, id string) (Media, error)
	GetMediaByWPID(ctx context.Context, profileID string, wpID int64) (Media, error)
	FindMediaByHash(ctx context.Context, profileID, sha256 string) (Media, error)
	ListMedia(ctx context.Context, profileID, search string, limit, offset int) ([]Media, int, error)
	// DeleteMedia returns ErrInUse while a post shows the image: as featured image,
	// or in its text while it is not on the site yet, or while unfinished outbox
	// work names it. It does not remove the file.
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
	// WakeOutbox makes waiting items due now. With a postID it also releases that
	// post's blocked items; without, it wakes the queued ones of the profile.
	WakeOutbox(ctx context.Context, profileID, postID string) (int64, error)
	// PruneOutbox removes done items created before the given time.
	PruneOutbox(ctx context.Context, before time.Time) (int64, error)
	// ResetRunningOutbox returns items left running by a crash to the queue.
	ResetRunningOutbox(ctx context.Context) (int64, error)

	GetSettings(ctx context.Context) (Settings, error)
	SaveSettings(ctx context.Context, s Settings) error

	LogActivity(ctx context.Context, profileID, kind, message string) error

	// Review notes. AddReviewNote stores a note with RemoteID 0 unless set.
	AddReviewNote(ctx context.Context, n ReviewNote) (ReviewNote, error)
	ListReviewNotes(ctx context.Context, postID string) ([]ReviewNote, error) // oldest first
	// UnsentReviewNotes lists notes of the profile's posts with RemoteID 0, oldest first.
	UnsentReviewNotes(ctx context.Context, profileID string) ([]ReviewNote, error)
	MarkReviewNoteSent(ctx context.Context, id, remoteID int64) error
	// MergeRemoteNotes adds notes from the site that are not here yet, matched by
	// RemoteID, to the local post with that WordPress ID. Notes of posts not on
	// this computer are skipped. Returns how many were added.
	MergeRemoteNotes(ctx context.Context, profileID string, notes []RemoteNote) (int, error)

	// Snapshots keep the newest copy per profile and kind; saving replaces it.
	SaveSnapshot(ctx context.Context, profileID string, s Snapshot) error
	GetSnapshot(ctx context.Context, profileID, kind string) (Snapshot, error) // ErrNotFound

	AddAIRun(ctx context.Context, r AIRun) error
	AIUsage(ctx context.Context, since time.Time) (AIUsage, error)

	Close() error
}

// Secrets stores encrypted values in the same database. Implemented by internal/secrets.
// Names: "profile:<id>" for what a profile signs in with, "ai:key" for the AI key.
type Secrets interface {
	Set(ctx context.Context, name, value string) error
	Get(ctx context.Context, name string) (string, error) // ErrNotFound when absent
	Delete(ctx context.Context, name string) error
}

// ProfileSecret is the Secrets name of a profile's application password, or of
// its key when it is connected through the plugin.
func ProfileSecret(profileID string) string { return "profile:" + profileID }

// AISecret is the Secrets name of the AI endpoint key. It may be absent: local
// endpoints often need none.
const AISecret = "ai:key"

// Credentials identify one account on one site. AppPassword is an application
// password, or a key of the NewsDesk plugin; only internal/wp needs to know which.
type Credentials struct {
	RestURL     string
	Username    string
	AppPassword string
}

// PluginSecretPrefix starts the stored key of a connection through the plugin.
// Application passwords have only letters and digits.
const PluginSecretPrefix = "newsdesk-device."

// Plugin reports whether the credentials are for the NewsDesk plugin.
func (c Credentials) Plugin() bool { return strings.HasPrefix(c.AppPassword, PluginSecretPrefix) }

// RemotePost is a post as WordPress returns it with context=edit. Times are UTC.
type RemotePost struct {
	ID            int64     `json:"id"`
	Title         string    `json:"title"`   // raw
	Content       string    `json:"content"` // raw block markup
	Excerpt       string    `json:"excerpt"` // raw
	Slug          string    `json:"slug"`
	Status        string    `json:"status"`
	Date          time.Time `json:"date"`
	Modified      time.Time `json:"modified"`
	AuthorID      int64     `json:"authorId"`
	FeaturedMedia int64     `json:"featuredMedia"`
	Categories    []int64   `json:"categories"`
	Tags          []int64   `json:"tags"`
	Format        string    `json:"format"`
	Sticky        bool      `json:"sticky"`
	Link          string    `json:"link"`
	// SEO is the SEO plugin's fields through the companion; nil when the site has
	// no companion or the plugin offers no SEO.
	SEO *SEOFields `json:"seo,omitempty"`
	// ReadOnly is set when the account may read the post but no longer edit it,
	// such as a contributor's story once published. Only the fields from Slug to
	// Link are filled; Title, Content and Excerpt are empty, not the site's text.
	ReadOnly bool `json:"readOnly,omitempty"`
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
	SEO           *SEOFields // sent only to sites with the companion; Plugin is ignored
}

// RemoteQuery selects remote posts; results are ordered by modified, newest first.
type RemoteQuery struct {
	Statuses      []string
	ModifiedAfter time.Time
	// ModifiedBefore and ModifiedAfter are exclusive, to the second.
	ModifiedBefore time.Time
	// ByID lists the newest ID first, a stable order. Otherwise the most recently
	// modified come first, and WordPress orders equal times differently from call
	// to call, so paging can skip posts that share a time.
	ByID     bool
	Slug     string
	Search   string
	AuthorID int64 // 0 means anyone
	Page     int   // from 1
	PerPage  int   // max 100
}

// RemoteMedia is an attachment in the site's library. Upload and slug lookup may
// leave the fields after Slug empty.
type RemoteMedia struct {
	ID        int64     `json:"wpId"`
	SourceURL string    `json:"sourceUrl"`
	Slug      string    `json:"slug"`
	ThumbURL  string    `json:"thumbUrl"` // a small size, or SourceURL
	FileName  string    `json:"fileName"`
	MIME      string    `json:"mime"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	AltText   string    `json:"altText"`
	Caption   string    `json:"caption"` // plain text
	Date      time.Time `json:"date"`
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
	// ApprovalBlocked reports whether the site refuses the approval link with a
	// callback (link) but accepts it without one (plain). Network failures give false.
	ApprovalBlocked(ctx context.Context, link, plain string) bool
	// CodeSite returns the site address inside a connection code of the plugin.
	CodeSite(code string) (site string, ok bool)
	// Pair uses a connection code up and connects this computer through the plugin.
	Pair(ctx context.Context, code, computer string) (SiteCheck, Credentials, error)
	// SiteInfo reads the site's name and settings through the plugin.
	SiteInfo(ctx context.Context, c Credentials) (SiteCheck, error)
	// TestConnection sends the kinds of request NewsDesk needs through the plugin
	// and reports which arrive. It changes nothing on the site.
	TestConnection(ctx context.Context, c Credentials) ([]ConnectionCheck, error)
	// Me verifies credentials and returns the account with its capabilities.
	Me(ctx context.Context, c Credentials) (RemoteUser, error)
	// SiteVersion returns the core version if the account may see it, else "".
	SiteVersion(ctx context.Context, c Credentials) (string, error)
	// RevokeSelf deletes the application password, or disconnects this computer
	// from the plugin.
	RevokeSelf(ctx context.Context, c Credentials) error

	ListPosts(ctx context.Context, c Credentials, q RemoteQuery) (posts []RemotePost, total int, err error)
	GetPost(ctx context.Context, c Credentials, id int64) (RemotePost, error)
	// GetPostReadOnly reads a post the account may see but not edit (ReadOnly set).
	GetPostReadOnly(ctx context.Context, c Credentials, id int64) (RemotePost, error)
	CreatePost(ctx context.Context, c Credentials, w PostWrite) (RemotePost, error)
	UpdatePost(ctx context.Context, c Credentials, id int64, w PostWrite) (RemotePost, error)
	TrashPost(ctx context.Context, c Credentials, id int64) error

	UploadMedia(ctx context.Context, c Credentials, m MediaUpload) (RemoteMedia, error)
	FindMediaBySlug(ctx context.Context, c Credentials, slug string) (RemoteMedia, error)
	GetMedia(ctx context.Context, c Credentials, id int64) (RemoteMedia, error)
	// ListMedia returns one page of images, newest first.
	ListMedia(ctx context.Context, c Credentials, search string, page, perPage int) (items []RemoteMedia, total int, err error)
	// UserNames returns display names by ID. Accounts the user may not see are missing.
	UserNames(ctx context.Context, c Credentials, ids []int64) (map[int64]string, error)

	ListTerms(ctx context.Context, c Credentials, taxonomy string) ([]Term, error)
	// TopTags returns up to limit tags, most used first, and how many the site has.
	// News sites can have tens of thousands of tags; this keeps the download small.
	TopTags(ctx context.Context, c Credentials, limit int) (tags []Term, total int, err error)
	// TagsByID returns the tags with these IDs. Deleted ones are missing.
	TagsByID(ctx context.Context, c Credentials, ids []int64) ([]Term, error)
	// EnsureTag returns the ID of the tag, creating it if needed.
	EnsureTag(ctx context.Context, c Credentials, name string) (int64, error)

	// Milestone 3, core REST. Permission failures are *IssueError with IssueNotPermitted.

	// PostFacts lists posts with only the fields statistics need. total counts all matches.
	PostFacts(ctx context.Context, c Credentials, q FactsQuery) (facts []PostFact, total int, err error)
	ListPlugins(ctx context.Context, c Credentials) ([]SiteComponent, error) // Update is ""
	ListThemes(ctx context.Context, c Credentials) ([]SiteComponent, error)  // Update is ""
	// ListRevisions returns up to 20 revisions, newest first, with raw content.
	ListRevisions(ctx context.Context, c Credentials, postID int64) ([]RemoteRevision, error)

	// Milestone 3, the companion plugin (namespace newsdesk/v1). Without it, these
	// return *IssueError with IssueNoCompanion.

	CompanionSite(ctx context.Context, c Credentials) (CompanionSite, error)
	CompanionUsers(ctx context.Context, c Credentials) ([]SiteUser, error)
	GetPostLock(ctx context.Context, c Credentials, postID int64) (PostLock, error)
	TakePostLock(ctx context.Context, c Credentials, postID int64) (PostLock, error)
	// ListNotes returns notes on posts this account may edit, changed after since.
	ListNotes(ctx context.Context, c Credentials, since time.Time) ([]RemoteNote, error)
	AddNote(ctx context.Context, c Credentials, postID int64, kind, body string) (RemoteNote, error)
}

// MediaFiles gives the sync engine the image bytes. Implemented by internal/media.
type MediaFiles interface {
	// Open returns ErrNotFound when the media has no file on this computer.
	Open(m Media) (file io.ReadCloser, size int64, err error)
}

// Syncer is the only thing that changes posts on the site. Implemented by
// internal/syncer. Methods with a post return it as stored afterwards. Refusals
// the user can act on are *IssueError.
type Syncer interface {
	// Submit queues the story and returns at once, also offline.
	Submit(ctx context.Context, postID string, r SubmitRequest) (Post, error)
	// Cancel takes a waiting submit back. ErrBusy once sending has started.
	Cancel(ctx context.Context, postID string) (Post, error)
	// Retry sends a waiting or stopped story now.
	Retry(ctx context.Context, postID string) (Post, error)
	// Resolve settles a conflict. With copy, the new draft has the returned copyID.
	Resolve(ctx context.Context, postID, choice string) (p Post, copyID string, err error)
	// Trash moves a story to the trash, on the site too if it is there.
	Trash(ctx context.Context, postID string) (Post, error)

	// SyncNow starts a pull and wakes the outbox. It does not wait.
	SyncNow(profileID string)
	Status(ctx context.Context, profileID string) (SyncStatus, error)
	// Changed tells the engine that the API changed local data, for SyncStatus.Change.
	Changed(profileID string)

	// The next four need the site and return ErrOffline without it.
	SearchPosts(ctx context.Context, profileID, search string, page int) (items []SitePost, total int, err error)
	ImportPost(ctx context.Context, profileID string, wpID int64) (Post, error)
	SearchMedia(ctx context.Context, profileID, search string, page int) (items []SiteMedia, total int, err error)
	ImportMedia(ctx context.Context, profileID string, wpID int64) (Media, error)
}
