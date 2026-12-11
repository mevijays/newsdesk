package health

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"
	_ "time/tzdata" // Windows has no time zone files

	"newsdesk/internal/core"
)

const (
	factsPerPage = 100
	maxBars      = 25 // per author and per category; the dashboard shows 10
)

// Totals are read in this order. Each costs one small request.
var totalStatuses = []string{core.StatusPublish, core.StatusFuture, core.StatusDraft, core.StatusPending, core.StatusPrivate}

// readStats counts the site's stories. Totals are for all time; the charts cover
// the last days, today included, by the site's clock.
func (s *Service) readStats(ctx context.Context, p core.Profile, cred core.Credentials, days int) (core.SiteStats, error) {
	loc := location(p)
	now := s.d.Now()
	st := core.SiteStats{TakenAt: now.UTC().Truncate(time.Millisecond), Days: days, Totals: map[string]int{},
		PerDay: []core.DayCount{}, PerAuthor: []core.Count{}, PerCategory: []core.Count{}, Issues: []core.Issue{}}

	var hidden []string
	for _, status := range totalStatuses {
		if !mayCount(p.User, status) {
			hidden = append(hidden, statusWords[status])
			continue
		}
		_, n, err := s.d.WordPress.PostFacts(ctx, cred, core.FactsQuery{Statuses: []string{status}, Page: 1, PerPage: 1})
		if hasCode(err, core.IssueNotPermitted) {
			hidden = append(hidden, statusWords[status])
			continue
		}
		if err != nil {
			return st, err
		}
		st.Totals[status] = n
	}
	if len(hidden) > 0 {
		st.Issues = append(st.Issues, issueStatusesHidden(hidden))
	}

	y, m, d := now.In(loc).Date()
	start := time.Date(y, m, d-days+1, 0, 0, 0, 0, loc)
	end := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	facts, partial, err := s.published(ctx, cred, start, end)
	if err != nil {
		return st, err
	}
	st.Partial = partial

	perDay := map[string]int{}
	authors, categories := map[int64]int{}, map[int64]int{}
	for _, f := range facts {
		if f.Date.IsZero() || f.Date.Before(start) || !f.Date.Before(end) {
			continue
		}
		perDay[f.Date.In(loc).Format(time.DateOnly)]++
		authors[f.AuthorID]++
		for _, c := range slices.Compact(slices.Sorted(slices.Values(f.Categories))) {
			categories[c]++
		}
	}
	for i := range days {
		day := time.Date(y, m, d-days+1+i, 12, 0, 0, 0, loc).Format(time.DateOnly)
		st.PerDay = append(st.PerDay, core.DayCount{Day: day, Count: perDay[day]})
	}
	if st.PerAuthor, err = s.authorBars(ctx, cred, authors); err != nil {
		return st, err
	}
	if st.PerCategory, err = s.categoryBars(ctx, p, cred, categories); err != nil {
		return st, err
	}
	return st, nil
}

// published lists the facts of stories published between start and end, newest
// first, up to MaxFacts. The query reaches a day further on each side, so that a
// site that reads the limits in its own time zone still returns every story;
// the caller keeps only those inside.
func (s *Service) published(ctx context.Context, cred core.Credentials, start, end time.Time) (facts []core.PostFact, partial bool, err error) {
	q := core.FactsQuery{Statuses: []string{core.StatusPublish}, After: start.Add(-24 * time.Hour), Before: end.Add(24 * time.Hour), PerPage: factsPerPage}
	seen := map[int64]bool{}
	for page := 1; ; page++ {
		q.Page = page
		batch, total, err := s.d.WordPress.PostFacts(ctx, cred, q)
		if err != nil {
			return nil, false, err
		}
		for _, f := range batch {
			// A story published while paging moves the others one place down.
			if !seen[f.ID] {
				seen[f.ID] = true
				facts = append(facts, f)
			}
		}
		if len(batch) == 0 || page*factsPerPage >= total {
			return facts, false, nil
		}
		if len(facts) >= s.d.MaxFacts {
			return facts, true, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-time.After(s.d.PagePause):
		}
	}
}

func (s *Service) authorBars(ctx context.Context, cred core.Credentials, counts map[int64]int) ([]core.Count, error) {
	names := map[int64]string{}
	if len(counts) > 0 {
		found, err := s.d.WordPress.UserNames(ctx, cred, slices.Collect(maps.Keys(counts)))
		if errors.Is(err, core.ErrOffline) || ctx.Err() != nil {
			return nil, err
		}
		if err != nil {
			s.d.Log.Info("author names not read", "err", err)
		}
		names = found
	}
	return bars(counts, names, "Author %d"), nil
}

func (s *Service) categoryBars(ctx context.Context, p core.Profile, cred core.Credentials, counts map[int64]int) ([]core.Count, error) {
	names := map[int64]string{}
	terms, err := s.d.Store.ListTerms(ctx, p.ID, "category")
	if err != nil {
		return nil, err
	}
	for _, t := range terms {
		names[t.WPID] = t.Name
	}
	for id := range counts {
		if _, ok := names[id]; ok {
			continue
		}
		// A category made on the site since the last sync.
		fresh, err := s.d.WordPress.ListTerms(ctx, cred, "category")
		if errors.Is(err, core.ErrOffline) || ctx.Err() != nil {
			return nil, err
		}
		for _, t := range fresh {
			names[t.WPID] = t.Name
		}
		break
	}
	return bars(counts, names, "Category %d"), nil
}

// bars sorts the counts, largest first, and keeps the top ones.
func bars(counts map[int64]int, names map[int64]string, unnamed string) []core.Count {
	out := make([]core.Count, 0, len(counts))
	for id, n := range counts {
		name := names[id]
		if name == "" {
			name = fmt.Sprintf(unnamed, id)
		}
		out = append(out, core.Count{ID: id, Name: name, Count: n})
	}
	slices.SortFunc(out, func(a, b core.Count) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out[:min(len(out), maxBars)]
}

var statusWords = map[string]string{
	core.StatusPublish: "published", core.StatusFuture: "scheduled", core.StatusDraft: "draft",
	core.StatusPending: "pending", core.StatusPrivate: "private",
}

// mayCount reports whether WordPress counts stories of this status for the
// account. Others' drafts, pending and scheduled stories are counted for anyone
// who may write; private ones only for those who may read them. Profiles from
// before capabilities were stored are asked anyway.
func mayCount(u core.RemoteUser, status string) bool {
	if len(u.Capabilities) == 0 || status == core.StatusPublish {
		return true
	}
	if status == core.StatusPrivate {
		return u.Capabilities["read_private_posts"]
	}
	return u.Capabilities["edit_posts"]
}

// location is the site's time zone.
func location(p core.Profile) *time.Location {
	if p.Timezone != "" {
		if loc, err := time.LoadLocation(p.Timezone); err == nil {
			return loc
		}
	}
	return time.FixedZone(fmt.Sprintf("UTC%+g", p.GMTOffset), int(math.Round(p.GMTOffset*3600)))
}
