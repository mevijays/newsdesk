// Package core holds the domain types and the interfaces between packages.
// It is the contract: it imports nothing else from this module, and JSON names
// here must match contracts/openapi.yaml and web/src/api/types.ts.
package core

import (
	"encoding/json"
	"time"
)

// Version is set at build time.
var Version = "dev"

// UpdateRepo is the GitHub repository ("owner/name") whose releases the update
// notice reads. Set at build time with -ldflags -X; empty turns the check off.
var UpdateRepo = ""

// Profile is one WordPress site plus the account used on it.
// It never carries the application password; see Secrets.
type Profile struct {
	ID           string     `json:"id"`
	Label        string     `json:"label"`
	Color        string     `json:"color"`
	SiteURL      string     `json:"siteUrl"` // public home URL, no trailing slash
	RestURL      string     `json:"restUrl"` // REST root, always ends in "/" or "rest_route=/"
	SiteName     string     `json:"siteName"`
	Timezone     string     `json:"timezone"`  // IANA name, or "" when the site uses a fixed offset
	GMTOffset    float64    `json:"gmtOffset"` // hours; used when Timezone is ""
	WPVersion    string     `json:"wpVersion"` // "" when unknown
	HasCompanion bool       `json:"hasCompanion"`
	User         RemoteUser `json:"user"`
	Status       string     `json:"status"`     // connected | needs_reconnect
	Connection   string     `json:"connection"` // plugin | password; set by the API, not stored
	CreatedAt    time.Time  `json:"createdAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt"`
	LastSyncAt   *time.Time `json:"lastSyncAt"`
}

const (
	ProfileConnected      = "connected"
	ProfileNeedsReconnect = "needs_reconnect"

	ConnectionPlugin   = "plugin"
	ConnectionPassword = "password"
)

// RemoteUser is the signed-in WordPress account. Decide what the UI offers from
// Capabilities, never from Roles, so custom roles work.
type RemoteUser struct {
	ID           int64           `json:"id"`
	Username     string          `json:"username"`
	DisplayName  string          `json:"displayName"`
	AvatarURL    string          `json:"avatarUrl"`
	Roles        []string        `json:"roles"`
	Capabilities map[string]bool `json:"capabilities"`
}

// Issue is a problem explained to a non-technical user.
type Issue struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // error | warning
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Fix      string `json:"fix"`
}

// Issue codes shared by the WordPress client, API and UI.
const (
	IssueUnreachable        = "unreachable"
	IssueNotWordPress       = "not_wordpress"
	IssueRESTBlocked        = "rest_blocked"
	IssueInsecure           = "insecure_http"
	IssueTLS                = "tls_invalid"
	IssueAppPasswordsOff    = "app_passwords_disabled"
	IssueAuthHeaderStripped = "auth_header_stripped"
	IssueBadCredentials     = "bad_credentials"
	IssueNoUpload           = "no_upload_capability"
	IssueNoWrite            = "no_edit_capability"
	IssueOldWordPress       = "wordpress_too_old"
	IssueDifferentUser      = "different_user"
	IssueDifferentSite      = "different_site"
	IssueBadCode            = "bad_code"   // a connection code that is wrong, used or too old
	IssueClock              = "clock"      // this computer's clock and the site's differ too much
	IssueOldPlugin          = "plugin_old" // the NewsDesk plugin on the site needs an update

	IssueCannotPublish  = "no_publish_capability"
	IssueConflict       = "conflict"        // changed here and on the site
	IssueRemoteGone     = "remote_gone"     // trashed or deleted on the site
	IssueMissedSchedule = "missed_schedule" // the time passed before it could be sent
	IssueNotPublished   = "not_published"   // WordPress did not publish at the set time
	IssueMediaMissing   = "media_missing"   // an image in the story has no file any more
	IssueRejected       = "rejected"        // WordPress refused the story or an image
)

// SiteCheck is the result of probing a URL before connecting.
type SiteCheck struct {
	OK           bool    `json:"ok"` // no issue with severity "error"
	SiteURL      string  `json:"siteUrl"`
	RestURL      string  `json:"restUrl"`
	SiteName     string  `json:"siteName"`
	Timezone     string  `json:"timezone"`
	GMTOffset    float64 `json:"gmtOffset"`
	WPVersion    string  `json:"wpVersion"`
	HasCompanion bool    `json:"hasCompanion"`
	AuthorizeURL string  `json:"authorizeUrl"` // authorize-application.php, without query
	AutoReturn   bool    `json:"autoReturn"`   // site will redirect to http://127.0.0.1
	PairURL      string  `json:"pairUrl"`      // page in wp-admin that gives connection codes; "" without the plugin
	Issues       []Issue `json:"issues"`
}

// ConnectionCheck is one part of the test of a connection through the plugin.
type ConnectionCheck struct {
	ID    string `json:"id"` // read | story | image
	OK    bool   `json:"ok"`
	Issue *Issue `json:"issue"`
}

// Post is a story held locally. WPID is 0 until it exists remotely.
//
// Two writers share a post, each with its own fields:
//   - the user, through Store.EditPost: Title, Content, Excerpt, Slug,
//     FeaturedMediaID, Categories, Tags, Format, Sticky, Meta. Raises Revision.
//   - the sync engine, through Store.SetPostSync and QueuePost: everything else,
//     including Status and ScheduledAt. Leaves Revision alone.
//
// Content is the only source of truth for the story text. Images that are not on
// the site yet are written in it as described in mediaref.go.
type Post struct {
	ID              string          `json:"id"`
	ProfileID       string          `json:"profileId"`
	WPID            int64           `json:"wpId"`
	Title           string          `json:"title"`
	Doc             json.RawMessage `json:"-"`                 // unused
	Content         string          `json:"content,omitempty"` // WordPress block markup
	Excerpt         string          `json:"excerpt"`
	Slug            string          `json:"slug"`
	Status          string          `json:"status"`       // status it has, or will have once queued work is sent
	RemoteStatus    string          `json:"remoteStatus"` // status on the site at the last sync; "" if never sent
	ScheduledAt     *time.Time      `json:"scheduledAt"`
	AuthorID        int64           `json:"authorId"`
	AuthorName      string          `json:"authorName"`
	FeaturedMediaID string          `json:"featuredMediaId"` // local media ID
	Categories      []int64         `json:"categories"`      // WordPress term IDs
	Tags            []string        `json:"tags"`            // names; created remotely when missing
	Format          string          `json:"format"`
	Sticky          bool            `json:"sticky"`
	Meta            json.RawMessage `json:"meta"` // SEO and other optional fields
	Link            string          `json:"link"`
	WordCount       int             `json:"wordCount"` // set by the store
	SyncState       string          `json:"syncState"`
	SyncIssue       *Issue          `json:"syncIssue"`      // set with conflict and error, and as a warning with other states
	RemoteModified  *time.Time      `json:"remoteModified"` // modified_gmt of the last synced copy
	PublishedAt     *time.Time      `json:"publishedAt"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
	Revision        int64           `json:"revision"` // increases when the user's fields change; optimistic lock

	// Not in lists. Base is the site's copy at the last sync, as WordPress returned
	// it. Theirs is the site's newer copy while SyncState is conflict.
	Base   *RemotePost `json:"-"`
	Theirs *RemotePost `json:"-"`
}

// WordPress post statuses.
const (
	StatusDraft   = "draft"
	StatusPending = "pending"
	StatusFuture  = "future"
	StatusPublish = "publish"
	StatusPrivate = "private"
	StatusTrash   = "trash"
)

// Sync states.
const (
	SyncLocal    = "local"    // never sent
	SyncDirty    = "dirty"    // changed since last sync
	SyncQueued   = "queued"   // in the outbox
	SyncSynced   = "synced"   // same as remote
	SyncConflict = "conflict" // changed on both sides
	SyncError    = "error"    // needs the user
)

// PostFilter selects posts for lists. Zero values mean "any".
type PostFilter struct {
	ProfileID      string
	Statuses       []string
	RemoteStatuses []string
	SyncStates     []string
	AuthorID       int64
	CategoryID     int64
	Search         string // full-text
	Sort           string // updated (default) | title | scheduled | published
	Asc            bool
	Limit          int // default 50, max 200
	Offset         int
}

// PostPage omits Content, Base and Theirs on its items.
type PostPage struct {
	Items []Post `json:"items"`
	Total int    `json:"total"`
}

// PostVersion is a local history entry.
type PostVersion struct {
	ID        int64           `json:"id"`
	PostID    string          `json:"postId"`
	Title     string          `json:"title"`
	Doc       json.RawMessage `json:"doc,omitempty"`
	Content   string          `json:"content,omitempty"`
	Reason    string          `json:"reason"` // autosave | manual | before_sync | before_ai | conflict
	CreatedAt time.Time       `json:"createdAt"`
}

// Media is an image held locally; the bytes live under DataDir/media.
type Media struct {
	ID          string    `json:"id"`
	ProfileID   string    `json:"profileId"`
	WPID        int64     `json:"wpId"`
	SHA256      string    `json:"sha256"`
	FileName    string    `json:"fileName"`
	MIME        string    `json:"mime"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Size        int64     `json:"size"`
	AltText     string    `json:"altText"`
	Caption     string    `json:"caption"`
	Credit      string    `json:"credit"`
	RemoteURL   string    `json:"remoteUrl"`
	UploadState string    `json:"uploadState"` // local | queued | uploaded | error
	CreatedAt   time.Time `json:"createdAt"`
}

// Term is a category or tag.
type Term struct {
	ProfileID string `json:"profileId"`
	WPID      int64  `json:"wpId"`
	Taxonomy  string `json:"taxonomy"` // category | post_tag
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	ParentID  int64  `json:"parentId"`
	Count     int    `json:"count"`
}

// OutboxItem is one queued remote action. Items for one post run in ID order.
type OutboxItem struct {
	ID            int64           `json:"id"`
	ProfileID     string          `json:"profileId"`
	PostID        string          `json:"postId"`
	Action        string          `json:"action"` // save_post | trash_post
	Payload       json.RawMessage `json:"-"`      // private to the sync engine
	State         string          `json:"state"`  // queued | running | blocked | done
	Attempts      int             `json:"attempts"`
	NextAttemptAt time.Time       `json:"nextAttemptAt"`
	LastError     string          `json:"lastError"`
	CreatedAt     time.Time       `json:"createdAt"`
}

// SubmitRequest asks to bring the story to the site as it is at Revision.
// Status is draft, pending, future, publish or private; future needs ScheduledAt.
// Updating a published story is a submit with status publish.
type SubmitRequest struct {
	Revision    int64      `json:"revision"`
	Status      string     `json:"status"`
	ScheduledAt *time.Time `json:"scheduledAt"`
}

// SyncStatus is polled by the UI every few seconds.
type SyncStatus struct {
	Online     bool       `json:"online"`     // the site answered the last request
	Syncing    bool       `json:"syncing"`    // a pull or a send is running
	LastSyncAt *time.Time `json:"lastSyncAt"` // last complete pull
	Queued     int        `json:"queued"`     // outbox items waiting or running
	Attention  int        `json:"attention"`  // posts in conflict or error
	Issue      *Issue     `json:"issue"`      // why the last pull failed
	// Change is different whenever posts, media, terms or the outbox of this profile
	// may have changed. Compare for equality only.
	Change string `json:"change"`
}

// How to settle a conflict.
const (
	ResolveMine   = "mine"   // send my version over theirs
	ResolveTheirs = "theirs" // take theirs; mine stays in the history
	ResolveCopy   = "copy"   // take theirs and keep mine as a new local draft
)

// SitePost is a post found on the site that may not be on this computer.
type SitePost struct {
	WPID     int64     `json:"wpId"`
	PostID   string    `json:"postId"` // local ID, "" if not here
	Title    string    `json:"title"`
	Status   string    `json:"status"`
	Date     time.Time `json:"date"`
	Modified time.Time `json:"modified"`
	Link     string    `json:"link"`
}

// SiteMedia is an image in the site's library that may not be on this computer.
type SiteMedia struct {
	RemoteMedia
	MediaID string `json:"mediaId"` // local ID, "" if not here
}

// Settings are per installation.
type Settings struct {
	Theme               string `json:"theme"`             // system | light | dark
	MissedSchedule      string `json:"missedSchedule"`    // ask | publish
	CheckWordPressOrg   bool   `json:"checkWordPressOrg"` // opt-in, see plan 2.2
	StartAtLogin        bool   `json:"startAtLogin"`
	ActiveProfileID     string `json:"activeProfileId"`
	AIBaseURL           string `json:"aiBaseUrl"` // OpenAI-compatible root such as https://host/v1; "" turns AI off
	AIModel             string `json:"aiModel"`   // model name the endpoint expects
	AIKeySet            bool   `json:"aiKeySet"`  // read-only
	AutosaveHistoryDays int    `json:"autosaveHistoryDays"`
	CheckUpdates        bool   `json:"checkUpdates"` // once a day, ask GitHub whether a newer NewsDesk exists; on by default
}

// DefaultSettings is what a first launch starts with.
func DefaultSettings() Settings {
	return Settings{
		Theme:               "system",
		MissedSchedule:      "ask",
		AutosaveHistoryDays: 30,
		CheckUpdates:        true,
	}
}
