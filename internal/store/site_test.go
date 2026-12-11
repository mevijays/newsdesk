package store

import (
	"encoding/json"
	"testing"
	"time"

	"newsdesk/internal/core"
)

func TestReviewNotes(t *testing.T) {
	d := testDB(t)
	p := must(d.SavePost(ctx, core.Post{ID: "p1", ProfileID: "a", WPID: 41, Title: "x", SyncState: core.SyncSynced}))(t)
	must(d.SavePost(ctx, core.Post{ID: "p2", ProfileID: "b", WPID: 41, Title: "y", SyncState: core.SyncSynced}))(t)

	local := must(d.AddReviewNote(ctx, core.ReviewNote{PostID: p.ID, AuthorID: 3, AuthorName: "Desk", Kind: core.NoteReturned, Body: "  Add a quote.  "}))(t)
	equal(t, local.Body, "Add a quote.")
	_, err := d.AddReviewNote(ctx, core.ReviewNote{PostID: "missing", Body: "x"})
	wantErr(t, err, core.ErrNotFound)

	unsent := must(d.UnsentReviewNotes(ctx, "a"))(t)
	equal(t, len(unsent), 1)
	equal(t, len(must(d.UnsentReviewNotes(ctx, "b"))(t)), 0)
	ok(t, d.MarkReviewNoteSent(ctx, local.ID, 900))
	equal(t, len(must(d.UnsentReviewNotes(ctx, "a"))(t)), 0)
	wantErr(t, d.MarkReviewNoteSent(ctx, 12345, 1), core.ErrNotFound)

	at := time.UnixMilli(time.Now().Add(time.Hour).UnixMilli()).UTC() // after the local note
	remote := []core.RemoteNote{
		{ID: 900, PostID: 41, Body: "Add a quote."}, // already here
		{ID: 901, PostID: 41, AuthorID: 7, Author: "रवि", Kind: core.NoteNote, Body: "हो गया", Date: at}, // new
		{ID: 902, PostID: 99, Body: "not on this computer"},
	}
	equal(t, must(d.MergeRemoteNotes(ctx, "a", remote))(t), 1)
	equal(t, must(d.MergeRemoteNotes(ctx, "a", remote))(t), 0)
	notes := must(d.ListReviewNotes(ctx, p.ID))(t)
	equal(t, len(notes), 2)
	equal(t, notes[1].AuthorName, "रवि")
	equal(t, notes[1].CreatedAt, at)
	equal(t, len(must(d.ListReviewNotes(ctx, "p2"))(t)), 0)

	ok(t, d.DeletePost(ctx, p.ID))
	equal(t, count(t, d, `SELECT count(*) FROM review_notes`), 0)
}

func TestSnapshotsKeepTheNewest(t *testing.T) {
	d := testDB(t)
	_, err := d.GetSnapshot(ctx, "a", "health")
	wantErr(t, err, core.ErrNotFound)
	t1 := time.Date(2026, 12, 11, 5, 0, 0, 0, time.UTC)
	ok(t, d.SaveSnapshot(ctx, "a", core.Snapshot{Kind: "health", Data: json.RawMessage(`{"n":1}`), TakenAt: t1}))
	ok(t, d.SaveSnapshot(ctx, "a", core.Snapshot{Kind: "health", Data: json.RawMessage(`{"n":2}`), TakenAt: t1.Add(time.Hour)}))
	ok(t, d.SaveSnapshot(ctx, "b", core.Snapshot{Kind: "health", Data: json.RawMessage(`{"n":3}`), TakenAt: t1}))
	s := must(d.GetSnapshot(ctx, "a", "health"))(t)
	equal(t, string(s.Data), `{"n":2}`)
	equal(t, s.TakenAt, t1.Add(time.Hour))
	equal(t, count(t, d, `SELECT count(*) FROM site_snapshots`), 2)
}

func TestAIUsage(t *testing.T) {
	d := testDB(t)
	old := time.Now().Add(-48 * time.Hour)
	ok(t, d.AddAIRun(ctx, core.AIRun{Action: "review", InputTokens: 100, OutputTokens: 20, CreatedAt: old}))
	ok(t, d.AddAIRun(ctx, core.AIRun{Action: "review", InputTokens: 10, OutputTokens: 2}))
	ok(t, d.AddAIRun(ctx, core.AIRun{Action: "rewrite:shorter", InputTokens: 5, OutputTokens: 5, Error: core.IssueAITimeout}))
	u := must(d.AIUsage(ctx, time.Now().Add(-24*time.Hour)))(t)
	equal(t, [5]int{u.Runs, u.Failed, u.InputTokens, u.OutputTokens, u.ByAction["review"]}, [5]int{2, 1, 15, 7, 1})
	equal(t, must(d.AIUsage(ctx, time.Now().Add(time.Hour)))(t).Runs, 0)
}
