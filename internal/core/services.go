package core

import (
	"context"
	"time"
)

// Milestone 3 services. The API depends on these interfaces only.

// AIConfig is an OpenAI-compatible endpoint. BaseURL is a root such as
// https://host/v1, to which the client appends /chat/completions and /models.
type AIConfig struct {
	BaseURL string
	Model   string
	Key     string // may be "": local endpoints often need none
}

// AITest is the result of the Test connection button.
type AITest struct {
	OK     bool     `json:"ok"`
	Model  string   `json:"model"`  // as the endpoint named it
	Reply  string   `json:"reply"`  // a few words, to show it answered
	Millis int64    `json:"millis"` // time to the whole answer
	Models []string `json:"models"` // from GET /models when offered, else empty
	Issue  *Issue   `json:"issue"`  // set when !OK
}

// AIParagraph is one block of the story as plain text, as the editor shows it.
// Key is chosen by the editor and returned unchanged.
type AIParagraph struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

// Story languages, in Post.Meta "language".
const (
	LangAuto     = "auto"
	LangEnglish  = "en"
	LangHindi    = "hi"
	LangHinglish = "hinglish"
)

// AIReviewRequest asks for spelling, grammar and clarity suggestions.
type AIReviewRequest struct {
	PostID     string        `json:"postId"` // for usage only; may be ""
	Language   string        `json:"language"`
	Title      string        `json:"title"`
	Paragraphs []AIParagraph `json:"paragraphs"` // in story order; the title is not among them
}

// AISuggestion replaces Find, which is exactly the text from Start to End in the
// paragraph named by Key. Offsets count UTF-16 code units, as JavaScript strings
// do. Key "title" means the headline.
type AISuggestion struct {
	ID      string `json:"id"`
	Key     string `json:"key"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Find    string `json:"find"`
	Replace string `json:"replace"`
	Kind    string `json:"kind"` // spelling | grammar | clarity | style
	Reason  string `json:"reason"`
}

// AIReview is the checked answer. Suggestions that could not be placed, change
// numbers, names in quotes or the script, or translate, are dropped and counted.
type AIReview struct {
	Suggestions []AISuggestion `json:"suggestions"`
	Dropped     int            `json:"dropped"`
	Model       string         `json:"model"`
}

// Rewrite modes.
const (
	RewriteShorter   = "shorter"
	RewriteLonger    = "longer"
	RewriteSimpler   = "simpler"
	RewriteFormal    = "formal"
	RewriteHeadlines = "headlines"
	RewriteSummary   = "summary"
)

// AIRewriteRequest rewrites Text, which is a selection or the whole story as
// plain text with paragraphs separated by a blank line. Context is the rest of
// the story for a selection, to keep facts and tone; it is not rewritten.
type AIRewriteRequest struct {
	PostID   string `json:"postId"`
	Language string `json:"language"`
	Mode     string `json:"mode"`
	Text     string `json:"text"`
	Context  string `json:"context"`
}

// AIRewrite is the new text. For headlines, Options holds several and Text is "".
// Warnings name numbers, quotes or names that differ from the original.
type AIRewrite struct {
	Text     string   `json:"text"`
	Options  []string `json:"options"`
	Warnings []Issue  `json:"warnings"`
	Model    string   `json:"model"`
}

// AI talks to the publisher's endpoint. Implemented by internal/ai. It reads the
// endpoint from Settings and the key from Secrets on every call. Failures are
// *IssueError with one of the ai_* codes.
type AI interface {
	// Test tries cfg without storing it. An empty Key in cfg means the stored key.
	Test(ctx context.Context, cfg AIConfig) (AITest, error)
	Review(ctx context.Context, r AIReviewRequest) (AIReview, error)
	// Rewrite calls chunk with text as it arrives, then returns the checked result.
	Rewrite(ctx context.Context, r AIRewriteRequest, chunk func(string)) (AIRewrite, error)
	Usage(ctx context.Context, since time.Time) (AIUsage, error)
}

// Reviews runs approval. Implemented by internal/review. Deciding goes through
// Syncer.Submit, so it works offline and WordPress still checks the capability.
type Reviews interface {
	// Decide approves or returns a story. The note is stored and sent with it.
	Decide(ctx context.Context, postID string, d ReviewDecision) (Post, error)
	// Notes lists a story's notes, oldest first, from this computer.
	Notes(ctx context.Context, postID string) ([]ReviewNote, error)
	// AddNote stores a note and sends it when the site answers.
	AddNote(ctx context.Context, postID, body string) (ReviewNote, error)
	// Revisions lists the site's revisions of a story, newest first. ErrOffline offline.
	Revisions(ctx context.Context, postID string) ([]RemoteRevision, error)
	// Refresh fetches new notes from the site and sends unsent ones. It does not wait.
	Refresh(profileID string)
	// Run sends and fetches notes in the background until ctx ends.
	Run(ctx context.Context)
}

// Health reads site health and statistics, and keeps the last copy for offline
// use. Implemented by internal/health.
type Health interface {
	// Site returns the stored health, read again first when refresh is set or it
	// is older than an hour and the site answers. Offline it returns the stored
	// copy, or ErrOffline when there is none.
	Site(ctx context.Context, profileID string, refresh bool) (SiteHealth, error)
	// Stats is the same for statistics over the last days (7, 30 or 90).
	Stats(ctx context.Context, profileID string, days int, refresh bool) (SiteStats, error)
	// Users lists signed-in accounts; always read from the site. Needs the companion.
	Users(ctx context.Context, profileID string) ([]SiteUser, error)
}

// Companion is the parts of the NewsDesk plugin the editor uses. Implemented by
// internal/companion. Without the plugin the methods return an *IssueError with
// IssueNoCompanion, except Lock, which returns PostLock{Known: false}.
type Companion interface {
	// Lock reports whether someone else has the story open on the site.
	Lock(ctx context.Context, postID string) (PostLock, error)
	// TakeLock marks the story as being edited by this account, for the site's
	// editor to show. Call it about once a minute while the story is open.
	TakeLock(ctx context.Context, postID string) (PostLock, error)
	// Package returns the plugin as a zip file for the user to install.
	Package() (name string, zip []byte, err error)
}
