package syncer

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"newsdesk/internal/core"
)

// Housekeeping bounds each story's history: the newest 50 entries and the last
// of each day of the last 30 days stay.
func TestHousekeepingPrunesHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		ctx := context.Background()
		p := w.newPost("इतिहास", para("पहला"))
		for day := 89; day >= 0; day-- {
			for h := range 3 {
				at := time.Now().AddDate(0, 0, -day).Add(-time.Duration(3-h) * time.Hour)
				if _, err := w.db.AddPostVersion(ctx, core.PostVersion{PostID: p.ID, Title: "t", Content: "c", Reason: "manual", CreatedAt: at}); err != nil {
					t.Fatal(err)
				}
			}
		}
		w.run()
		vs, err := w.db.ListPostVersions(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		// 50 newest cover the last 17 days; one a day for the 13 or 14 days before.
		if len(vs) < 50+13 || len(vs) > 50+14 {
			t.Fatalf("%d entries kept", len(vs))
		}
		if oldest := vs[len(vs)-1].CreatedAt; time.Since(oldest) > 31*24*time.Hour {
			t.Errorf("an entry from %v was kept", oldest)
		}
	})
}
