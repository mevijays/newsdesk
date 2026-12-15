package core

import (
	"encoding/json"
	"time"
)

// Milestone 3: site health, statistics, the companion plugin and review.

// Issue codes added in milestone 3.
const (
	IssueNoCompanion   = "no_companion"    // the feature needs the NewsDesk plugin on the site
	IssueNotPermitted  = "not_permitted"   // the account may not see this; an admin can
	IssueNotSaved      = "not_on_site_yet" // the story must be on the site first
	IssueAIOff         = "ai_off"          // no AI endpoint in Settings
	IssueAIUnreachable = "ai_unreachable"
	IssueAIBadKey      = "ai_bad_key"
	IssueAINoModel     = "ai_model_missing"
	IssueAIRateLimited = "ai_rate_limited"
	IssueAITimeout     = "ai_timeout"
	IssueAIBadAnswer   = "ai_bad_answer" // the answer could not be used
	IssueAITooLong     = "ai_too_long"   // more text than the model takes
)

// SiteComponent is a plugin or theme.
type SiteComponent struct {
	Slug    string `json:"slug"` // plugin file such as "akismet/akismet", or theme folder
	Name    string `json:"name"`
	Version string `json:"version"`
	Active  bool   `json:"active"`
	Update  string `json:"update"` // newer version offered, "" when none or unknown
	// UpdateKnown tells whether Update can be trusted for this component: the
	// site's update check covered it lately, or wordpress.org knows it as the
	// same plugin or theme. Milestone 4.
	UpdateKnown bool `json:"updateKnown"`
	// Author is the theme's or plugin's author as WordPress shows it, when read
	// from core REST; used to tell a wordpress.org theme from one of the same
	// name. Milestone 4.
	Author string `json:"author,omitempty"`
}

// CompanionSite is GET /newsdesk/v1/site. Lists are nil when the account may not see them.
type CompanionSite struct {
	Version    string          `json:"version"` // of the plugin
	WPVersion  string          `json:"wpVersion"`
	WPUpdate   string          `json:"wpUpdate"` // newer core version offered, ""
	PHPVersion string          `json:"phpVersion"`
	Plugins    []SiteComponent `json:"plugins"`
	Themes     []SiteComponent `json:"themes"`
	// UpdatesCheckedAt is the oldest of WordPress's last update checks for core,
	// plugins and themes; nil when one never ran. Update fields are only as fresh.
	UpdatesCheckedAt *time.Time `json:"updatesCheckedAt"`
	// Features the plugin offers this account: notes, lock, seo, users, health, writer_role.
	Features []string `json:"features"`
}

// SiteUser is an account with a valid WordPress login session.
type SiteUser struct {
	ID          int64      `json:"id"`
	DisplayName string     `json:"displayName"`
	Roles       []string   `json:"roles"`
	AvatarURL   string     `json:"avatarUrl"`
	LastSeen    *time.Time `json:"lastSeen"` // last request the plugin saw, to the minute
	LoginAt     *time.Time `json:"loginAt"`  // newest session
	Sessions    int        `json:"sessions"` // devices signed in
}

// SiteHealth is what NewsDesk knows about a site's software as of TakenAt.
type SiteHealth struct {
	TakenAt    time.Time       `json:"takenAt"`
	Source     string          `json:"source"` // companion | rest
	WPVersion  string          `json:"wpVersion"`
	WPUpdate   string          `json:"wpUpdate"`
	PHPVersion string          `json:"phpVersion"`
	Plugins    []SiteComponent `json:"plugins"` // nil when not readable
	Themes     []SiteComponent `json:"themes"`
	// UpdatesKnown is false when Update fields cannot be trusted: no companion and
	// the wordpress.org check is off, or premium plugins wordpress.org does not know.
	// It is true only when the core version and every component are known; see
	// SiteComponent.UpdateKnown for each one.
	UpdatesKnown bool       `json:"updatesKnown"`
	Users        []SiteUser `json:"users"`  // nil when not readable
	Issues       []Issue    `json:"issues"` // what could not be read, and why
}

// Count is one bar of a chart.
type Count struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// DayCount is published stories on one day in the site's time zone.
type DayCount struct {
	Day   string `json:"day"` // 2026-12-11
	Count int    `json:"count"`
}

// SiteStats are counts read from the site as of TakenAt.
type SiteStats struct {
	TakenAt     time.Time      `json:"takenAt"`
	Days        int            `json:"days"`
	Totals      map[string]int `json:"totals"` // per status, all time; missing when not readable
	PerDay      []DayCount     `json:"perDay"` // every day of the period, zeros included
	PerAuthor   []Count        `json:"perAuthor"`
	PerCategory []Count        `json:"perCategory"`
	Partial     bool           `json:"partial"` // fewer stories read than published in the period
	Issues      []Issue        `json:"issues"`
}

// PostFact is the little the statistics need about one post.
type PostFact struct {
	ID         int64     `json:"id"`
	Status     string    `json:"status"`
	Date       time.Time `json:"date"` // UTC
	AuthorID   int64     `json:"authorId"`
	Categories []int64   `json:"categories"`
}

// FactsQuery selects posts for statistics. After and Before are exclusive.
type FactsQuery struct {
	Statuses []string
	After    time.Time
	Before   time.Time
	Page     int // from 1
	PerPage  int // max 100; 1 to read only the total
}

// PostLock is WordPress's "someone is editing this" mark, as the companion reports it.
type PostLock struct {
	Known  bool       `json:"known"`  // false without the companion or offline
	Held   bool       `json:"held"`   // by someone other than this account, recently
	UserID int64      `json:"userId"` //
	Name   string     `json:"name"`
	Since  *time.Time `json:"since"`
}

// SEOFields are the SEO plugin's fields of a post, through the companion.
type SEOFields struct {
	Plugin       string `json:"plugin"` // yoast | rankmath | none
	Title        string `json:"title"`
	Description  string `json:"description"`
	FocusKeyword string `json:"focusKeyword"`
}

// RemoteRevision is one of WordPress's stored revisions of a post (context=edit).
type RemoteRevision struct {
	ID       int64     `json:"id"`
	AuthorID int64     `json:"authorId"`
	Date     time.Time `json:"date"` // UTC
	Title    string    `json:"title"`
	Content  string    `json:"content"`
	Excerpt  string    `json:"excerpt"`
}

// RemoteNote is a review note as the companion stores it.
type RemoteNote struct {
	ID       int64     `json:"id"`
	PostID   int64     `json:"postId"` // WordPress ID
	AuthorID int64     `json:"authorId"`
	Author   string    `json:"author"`
	Kind     string    `json:"kind"`
	Body     string    `json:"body"`
	Date     time.Time `json:"date"`
}

// ReviewNote is a note between reviewer and writer, held locally.
type ReviewNote struct {
	ID         int64     `json:"id"`
	PostID     string    `json:"postId"`
	RemoteID   int64     `json:"remoteId"` // 0 until the site has it
	AuthorID   int64     `json:"authorId"`
	AuthorName string    `json:"authorName"`
	Kind       string    `json:"kind"` // note | returned | approved
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
}

// Review note kinds.
const (
	NoteNote     = "note"
	NoteReturned = "returned"
	NoteApproved = "approved"
)

// ReviewDecision approves or returns a story waiting for review, at Revision.
// Approve sends it with Status publish or future (with ScheduledAt); return sends
// it back as a draft. Note is optional for approve and required for return.
type ReviewDecision struct {
	Revision    int64      `json:"revision"`
	Approve     bool       `json:"approve"`
	Status      string     `json:"status"` // publish | future, when approving
	ScheduledAt *time.Time `json:"scheduledAt"`
	Note        string     `json:"note"`
}

// Snapshot is a stored copy of something read from the site, for offline use.
type Snapshot struct {
	Kind    string          `json:"kind"`
	Data    json.RawMessage `json:"data"`
	TakenAt time.Time       `json:"takenAt"`
}

// AIRun is one call to the AI endpoint, for the usage view.
type AIRun struct {
	ID           int64     `json:"id"`
	PostID       string    `json:"postId"`
	Action       string    `json:"action"` // test | review | rewrite:<mode>
	Model        string    `json:"model"`
	InputTokens  int       `json:"inputTokens"`
	OutputTokens int       `json:"outputTokens"`
	Millis       int64     `json:"millis"`
	Error        string    `json:"error"` // issue code, "" when it worked
	CreatedAt    time.Time `json:"createdAt"`
}

// AIUsage sums AIRuns since a time.
type AIUsage struct {
	Since        time.Time      `json:"since"`
	Runs         int            `json:"runs"`
	Failed       int            `json:"failed"`
	InputTokens  int            `json:"inputTokens"`
	OutputTokens int            `json:"outputTokens"`
	ByAction     map[string]int `json:"byAction"` // runs
}
