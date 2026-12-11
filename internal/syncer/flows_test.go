package syncer

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"newsdesk/internal/core"
)

// published puts a story on the site and returns it as synced.
func (w *world) published(title, content string) core.Post {
	w.t.Helper()
	p := w.newPost(title, content)
	w.submit(p.ID, core.StatusPublish, nil)
	w.run()
	p = w.get(p.ID)
	if p.SyncState != core.SyncSynced || p.WPID == 0 {
		w.t.Fatalf("not published: %s %+v", p.SyncState, p.SyncIssue)
	}
	return p
}

func codeOfPost(p core.Post) string {
	if p.SyncIssue == nil {
		return ""
	}
	return p.SyncIssue.Code
}

func codeOf(err error) string {
	if ie, ok := errors.AsType[*core.IssueError](err); ok {
		return ie.Issue.Code
	}
	return ""
}

func (w *world) versions(id string) []core.PostVersion {
	w.t.Helper()
	list, err := w.db.ListPostVersions(context.Background(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	var out []core.PostVersion
	for _, v := range list {
		full, err := w.db.GetPostVersion(context.Background(), v.ID)
		if err != nil {
			w.t.Fatal(err)
		}
		out = append(out, full)
	}
	return out
}

func hasVersion(vs []core.PostVersion, text string) bool {
	for _, v := range vs {
		if strings.Contains(v.Content, text) || strings.Contains(v.Title, text) {
			return true
		}
	}
	return false
}

func TestPullTakesEditsFromTheSite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		p := w.published("Flood", para("water rising"))
		time.Sleep(time.Minute)
		w.site.edit(p.WPID, func(r *core.RemotePost) { r.Title, r.Content = "Flood update", para("water falling") })
		w.start()
		time.Sleep(6 * time.Minute)
		w.settle()
		w.stop()
		got := w.get(p.ID)
		if got.Title != "Flood update" || got.Content != para("water falling") || got.SyncState != core.SyncSynced || got.Base.Title != "Flood update" {
			t.Fatalf("%+v", got)
		}
		if !hasVersion(w.versions(p.ID), "water rising") {
			t.Error("the old text is not in the history")
		}
	})
}

func TestEditsOnBothSidesMerge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		p := w.published("Cricket", para("first innings"))
		w.site.edit(p.WPID, func(r *core.RemotePost) { r.Title = "Cricket: India win" })
		w.edit(p.ID, func(p *core.Post) { p.Content = para("second innings") })
		w.submit(p.ID, core.StatusPublish, nil)
		w.noPulls = true
		w.run()
		got, r := w.get(p.ID), w.site.post(p.WPID)
		if r.Title != "Cricket: India win" || r.Content != para("second innings") || got.Title != r.Title || got.SyncState != core.SyncSynced {
			t.Fatalf("site %+v\nlocal %+v", r, got)
		}
	})
}

func conflicted(t *testing.T, role string) (*world, core.Post) {
	w := newWorld(t, role)
	p := w.published("Verdict", para("court adjourned"))
	w.site.edit(p.WPID, func(r *core.RemotePost) { r.Content = para("verdict by the desk") })
	w.edit(p.ID, func(p *core.Post) { p.Content = para("verdict by the reporter") })
	w.submit(p.ID, core.StatusPublish, nil)
	w.noPulls = true
	w.run()
	got := w.get(p.ID)
	if got.SyncState != core.SyncConflict || codeOfPost(got) != core.IssueConflict || got.Theirs == nil || got.Theirs.Content != para("verdict by the desk") {
		t.Fatalf("no conflict: %s %+v", got.SyncState, got.SyncIssue)
	}
	if r := w.site.post(p.WPID); r.Content != para("verdict by the desk") {
		t.Fatal("the other writer's text was overwritten")
	}
	if _, err := w.engine().Submit(t.Context(), p.ID, core.SubmitRequest{Revision: got.Revision, Status: core.StatusPublish}); err == nil {
		t.Fatal("submit of a story in conflict was accepted")
	}
	w.noPulls = false
	return w, got
}

func TestConflictResolveMine(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := conflicted(t, "editor")
		if _, _, err := w.engine().Resolve(t.Context(), p.ID, core.ResolveMine); err != nil {
			t.Fatal(err)
		}
		w.run()
		got, r := w.get(p.ID), w.site.post(p.WPID)
		if r.Content != para("verdict by the reporter") || got.SyncState != core.SyncSynced || r.Status != core.StatusPublish {
			t.Fatalf("site %q local %s", r.Content, got.SyncState)
		}
		if !hasVersion(w.versions(p.ID), "verdict by the desk") {
			t.Error("their version is not kept in the history")
		}
	})
}

func TestConflictResolveTheirs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := conflicted(t, "author")
		got, _, err := w.engine().Resolve(t.Context(), p.ID, core.ResolveTheirs)
		if err != nil {
			t.Fatal(err)
		}
		if got.Content != para("verdict by the desk") || got.SyncState != core.SyncSynced || got.Theirs != nil {
			t.Fatalf("%+v", got)
		}
		if !hasVersion(w.versions(p.ID), "verdict by the reporter") {
			t.Error("my version is not kept in the history")
		}
		w.run()
		if r := w.site.post(p.WPID); r.Content != para("verdict by the desk") {
			t.Fatal("site changed")
		}
	})
}

func TestConflictResolveCopy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, p := conflicted(t, "editor")
		got, copyID, err := w.engine().Resolve(t.Context(), p.ID, core.ResolveCopy)
		if err != nil {
			t.Fatal(err)
		}
		c := w.get(copyID)
		if got.Content != para("verdict by the desk") || c.Content != para("verdict by the reporter") || c.WPID != 0 || c.SyncState != core.SyncLocal || c.Status != core.StatusDraft {
			t.Fatalf("original %+v\ncopy %+v", got, c)
		}
		w.run()
		if n := len(w.site.live()); n != 1 {
			t.Fatalf("%d stories on the site", n)
		}
	})
}

func TestPullFindsConflictWithUnsentEdit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		p := w.published("Storm", para("wind"))
		w.edit(p.ID, func(p *core.Post) { p.Content = para("wind and rain") })
		time.Sleep(time.Minute)
		w.site.edit(p.WPID, func(r *core.RemotePost) { r.Content = para("hail") })
		w.start()
		time.Sleep(6 * time.Minute)
		w.stop()
		got := w.get(p.ID)
		if got.Content != para("wind and rain") {
			t.Fatalf("unsent edit lost: %q", got.Content)
		}
		if got.SyncState != core.SyncConflict || got.Theirs == nil || got.Theirs.Content != para("hail") {
			t.Fatalf("%s %+v", got.SyncState, got.SyncIssue)
		}
	})
}

func TestTrashedAndDeletedOnTheSite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		clean := w.published("Clean", para("a"))
		dirty := w.published("Dirty", para("b"))
		gone := w.published("Gone", para("c"))
		w.edit(dirty.ID, func(p *core.Post) { p.Content = para("b, edited") })
		w.site.edit(clean.WPID, func(r *core.RemotePost) { r.Status = core.StatusTrash })
		w.site.edit(dirty.WPID, func(r *core.RemotePost) { r.Status = core.StatusTrash })
		w.site.mu.Lock()
		delete(w.site.posts, gone.WPID)
		w.site.mu.Unlock()
		w.start()
		time.Sleep(20 * time.Minute) // a few pulls, so the sweep reaches every story
		w.stop()
		if p := w.get(clean.ID); p.Status != core.StatusTrash {
			t.Errorf("clean story trashed on the site: %s %s", p.Status, p.SyncState)
		}
		if p := w.get(dirty.ID); p.Content != para("b, edited") || p.SyncState != core.SyncError || codeOfPost(p) != core.IssueRemoteGone {
			t.Errorf("edited story trashed on the site: %s %+v %q", p.SyncState, p.SyncIssue, p.Content)
		}
		if p := w.get(gone.ID); p.Status != core.StatusTrash || p.WPID != 0 {
			t.Errorf("story deleted on the site: %s wpid %d", p.Status, p.WPID)
		}
		// Sending the edited one again makes a new post.
		p := w.get(dirty.ID)
		w.submit(dirty.ID, core.StatusPublish, nil)
		w.run()
		if p = w.get(dirty.ID); p.SyncState != core.SyncSynced || w.site.post(p.WPID).Content != para("b, edited") {
			t.Errorf("resend: %s %+v", p.SyncState, p.SyncIssue)
		}
	})
}

func TestScheduleHeldUntilTheSiteTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "author")
		w.clock = -time.Hour // this computer is an hour slow; the site is right
		due := time.Now().Add(3 * time.Minute).Truncate(time.Second)
		p := w.newPost("Results at noon", para("counting"))
		w.site.setDown(true)
		w.submit(p.ID, core.StatusFuture, &due)
		w.start()
		time.Sleep(2*time.Minute + 20*time.Second) // under a minute before the time
		w.site.setDown(false)
		time.Sleep(20 * time.Second)
		if n := len(w.site.live()); n != 0 {
			t.Fatalf("sent %v before its time; WordPress would publish it at once", w.site.live()[0].Status)
		}
		w.settle()
		w.stop()
		got := w.get(p.ID)
		r := w.site.post(got.WPID)
		if r.Status != core.StatusPublish || got.Status != core.StatusPublish || got.SyncState != core.SyncSynced || time.Now().Before(due) {
			t.Fatalf("site %s local %s %s %+v", r.Status, got.Status, got.SyncState, got.SyncIssue)
		}
	})
}

func TestMissedSchedule(t *testing.T) {
	for _, setting := range []string{"ask", "publish"} {
		t.Run(setting, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t, "editor")
				s, _ := w.db.GetSettings(t.Context())
				s.MissedSchedule = setting
				w.db.SaveSettings(t.Context(), s)
				p := w.newPost("Morning bulletin", para("news"))
				w.site.setDown(true)
				w.submit(p.ID, core.StatusFuture, new(time.Now().Add(5*time.Minute)))
				w.start()
				time.Sleep(15 * time.Minute)
				w.site.setDown(false)
				w.settle()
				w.stop()
				got := w.get(p.ID)
				if setting == "ask" {
					if got.SyncState != core.SyncError || codeOfPost(got) != core.IssueMissedSchedule || len(w.site.live()) != 0 {
						t.Fatalf("%s %+v", got.SyncState, got.SyncIssue)
					}
					return
				}
				if got.SyncState != core.SyncSynced || got.Status != core.StatusPublish || codeOfPost(got) != core.IssueMissedSchedule || got.SyncIssue.Severity != "warning" {
					t.Fatalf("%s %+v", got.SyncState, got.SyncIssue)
				}
			})
		})
	}
}

func TestScheduleValidation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		w.clock = 2 * time.Hour // this computer is two hours fast
		p := w.newPost("Soon", para("x"))
		w.engine().site(w.prof.ID) // the clock is read from the site
		_, err := w.engine().Submit(t.Context(), p.ID, core.SubmitRequest{Revision: p.Revision, Status: core.StatusFuture, ScheduledAt: new(time.Now().Add(30 * time.Second))})
		if err == nil {
			t.Fatal("a time 30 seconds ahead was accepted")
		}
		// An hour ahead by the site, in the past by this computer's clock.
		w.submit(p.ID, core.StatusFuture, new(time.Now().Add(time.Hour)))
		w.run()
		got := w.get(p.ID)
		if got.WPID == 0 || w.site.post(got.WPID).Status != core.StatusFuture {
			t.Fatalf("%s %+v", got.SyncState, got.SyncIssue)
		}
	})
}

func TestScheduledStoryNotPublished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		w.site.noCron = true
		p := w.newPost("Late night", para("x"))
		w.submit(p.ID, core.StatusFuture, new(time.Now().Add(10*time.Minute)))
		w.run()
		w.start()
		time.Sleep(20 * time.Minute)
		got := w.get(p.ID)
		if codeOfPost(got) != core.IssueNotPublished || got.SyncIssue.Severity != "warning" {
			t.Fatalf("%s %+v", got.SyncState, got.SyncIssue)
		}
		w.site.mu.Lock()
		w.site.noCron = false
		w.site.mu.Unlock()
		time.Sleep(3 * time.Minute)
		w.stop()
		if got = w.get(p.ID); got.RemoteStatus != core.StatusPublish || got.Status != core.StatusPublish || got.SyncIssue != nil {
			t.Fatalf("%s %s %+v", got.RemoteStatus, got.SyncState, got.SyncIssue)
		}
	})
}

func TestOfflineThenBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		w.site.setDown(true)
		p := w.newPost("Offline story", para("typed on the train"))
		w.submit(p.ID, core.StatusPublish, nil)
		w.start()
		time.Sleep(30 * time.Minute)
		st, _ := w.eng.Status(t.Context(), w.prof.ID)
		if st.Online || st.Queued != 1 || w.get(p.ID).SyncState != core.SyncQueued {
			t.Fatalf("status %+v", st)
		}
		calls := w.site.callCount()
		time.Sleep(30 * time.Minute)
		if n := w.site.callCount() - calls; n > 40 {
			t.Errorf("%d requests in 30 minutes offline", n)
		}
		w.site.setDown(false)
		time.Sleep(3 * time.Minute)
		w.settle()
		st, _ = w.eng.Status(t.Context(), w.prof.ID)
		w.stop()
		if got := w.get(p.ID); got.SyncState != core.SyncSynced || !st.Online || st.Queued != 0 {
			t.Fatalf("%s %+v", got.SyncState, st)
		}
	})
}

func TestNeedsReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		w.site.mu.Lock()
		w.site.users["editor"].password = "revoked"
		w.site.mu.Unlock()
		p := w.newPost("Revoked", para("x"))
		w.submit(p.ID, core.StatusPublish, nil)
		w.start()
		time.Sleep(5 * time.Minute)
		prof, _ := w.db.GetProfile(t.Context(), w.prof.ID)
		if prof.Status != core.ProfileNeedsReconnect || w.get(p.ID).SyncState != core.SyncQueued {
			t.Fatalf("profile %s, post %s", prof.Status, w.get(p.ID).SyncState)
		}
		// The user connects again with a new password.
		w.site.mu.Lock()
		w.site.users["editor"].password = "new"
		w.site.mu.Unlock()
		w.secrets.Set(t.Context(), core.ProfileSecret(w.prof.ID), "new")
		w.db.PatchProfile(t.Context(), w.prof.ID, func(p *core.Profile) error { p.Status = core.ProfileConnected; return nil })
		w.eng.SyncNow(w.prof.ID)
		w.settle()
		w.stop()
		if got := w.get(p.ID); got.SyncState != core.SyncSynced {
			t.Fatalf("%s %+v", got.SyncState, got.SyncIssue)
		}
	})
}

func TestPermissions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "contributor")
		p := w.newPost("Letter", para("x"))
		if _, err := w.engine().Submit(t.Context(), p.ID, core.SubmitRequest{Revision: p.Revision, Status: core.StatusPublish}); codeOf(err) != core.IssueCannotPublish {
			t.Fatalf("contributor publish: %v", err)
		}
		e := newWorldOn(t, "editor", w.site, dbPath(t))
		other := e.published("Editor's story", para("y"))
		a := newWorldOn(t, "author", w.site, dbPath(t))
		if _, err := a.engine().ImportPost(t.Context(), a.prof.ID, other.WPID); err == nil {
			t.Fatal("an author imported another's story; WordPress refuses context=edit")
		}
		items, total, err := a.engine().SearchPosts(t.Context(), a.prof.ID, "", 1)
		if err != nil || total != 0 || len(items) != 0 {
			t.Fatalf("an author's search shows others' stories: %v %d", err, total)
		}
		theirs := core.Post{Title: "x", WPID: 9, AuthorID: 99, RemoteStatus: core.StatusDraft}
		if err := allowed(a.prof, theirs, core.StatusDraft); codeOf(err) == "" {
			t.Error("an author may not change another's draft")
		}
		theirs.AuthorID, theirs.RemoteStatus = a.user.id, core.StatusPublish
		if err := allowed(newWorldOn(t, "contributor", w.site, dbPath(t)).prof, theirs, core.StatusPending); codeOf(err) == "" {
			t.Error("a contributor may not change a published story")
		}
	})
}

func TestCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		p := w.published("Cancelled change", para("as published"))
		w.edit(p.ID, func(p *core.Post) { p.Content = para("half done") })
		w.submit(p.ID, core.StatusDraft, nil)
		got, err := w.engine().Cancel(t.Context(), p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != core.StatusPublish || got.Content != para("half done") || got.SyncState != core.SyncDirty {
			t.Fatalf("%+v", got)
		}
		w.run()
		if r := w.site.post(p.WPID); r.Status != core.StatusPublish || r.Content != para("as published") {
			t.Fatalf("%+v", r)
		}
		if _, err := w.engine().Cancel(t.Context(), p.ID); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("second cancel: %v", err)
		}
	})
}

func TestStatusAndChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		e := w.engine()
		st1, _ := e.Status(t.Context(), w.prof.ID)
		p := w.newPost("Count me", para("x"))
		e.Changed(w.prof.ID)
		st2, _ := e.Status(t.Context(), w.prof.ID)
		w.submit(p.ID, core.StatusPublish, nil)
		st3, _ := e.Status(t.Context(), w.prof.ID)
		if st1.Change == st2.Change || st2.Change == st3.Change || st3.Queued != 1 {
			t.Fatalf("%+v %+v %+v", st1, st2, st3)
		}
	})
}

func TestSearchAndImport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		a := newWorldOn(t, "author", w.site, dbPath(t))
		img := a.image("photo.jpg")
		ap := a.newPost("मौसम समाचार", para("बारिश")+"\n\n"+imageBlock(img))
		a.submit(ap.ID, core.StatusPublish, nil)
		a.run()
		items, total, err := w.engine().SearchPosts(t.Context(), w.prof.ID, "मौसम", 1)
		if err != nil || total != 1 || len(items) != 1 {
			t.Fatalf("%v %d %+v", err, total, items)
		}
		imp, err := w.engine().ImportPost(t.Context(), w.prof.ID, items[0].WPID)
		if err != nil || imp.Title != "मौसम समाचार" || imp.SyncState != core.SyncSynced {
			t.Fatalf("%v %+v", err, imp)
		}
		media, total, err := w.engine().SearchMedia(t.Context(), w.prof.ID, "", 1)
		if err != nil || total != 1 {
			t.Fatalf("%v %d", err, total)
		}
		m, err := w.engine().ImportMedia(t.Context(), w.prof.ID, media[0].ID)
		if err != nil || m.WPID != media[0].ID || m.RemoteURL == "" {
			t.Fatalf("%v %+v", err, m)
		}
		if n := w.site.mediaCount(); n != 1 {
			t.Fatalf("%d images", n)
		}
	})
}

func TestProfileDeletedWhileSending(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		p := w.newPost("Orphan", para("x"))
		w.submit(p.ID, core.StatusPublish, nil)
		w.site.setFault(func(name string) fault {
			if name == "CreatePost" {
				if err := w.db.DeleteProfile(context.Background(), w.prof.ID); err != nil {
					t.Error(err)
				}
			}
			return pass
		}, nil)
		w.start()
		time.Sleep(10 * time.Minute)
		w.stop()
		if _, err := w.db.GetPost(t.Context(), p.ID); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("post after profile deletion: %v", err)
		}
		if items, _ := w.db.ListOutbox(t.Context(), w.prof.ID); len(items) != 0 {
			t.Fatalf("outbox %+v", items)
		}
	})
}

func TestPullMergesSiteOnlyChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		p := w.published("Hockey", para("first half"))
		w.edit(p.ID, func(p *core.Post) { p.Content = para("second half") })
		time.Sleep(time.Minute)
		w.site.edit(p.WPID, func(r *core.RemotePost) { r.Title, r.Categories = "Hockey: final", []int64{3} })
		w.start()
		time.Sleep(6 * time.Minute)
		w.stop()
		got := w.get(p.ID)
		if got.Title != "Hockey: final" || got.Content != para("second half") || got.SyncState != core.SyncDirty || len(got.Categories) != 1 || got.Categories[0] != 3 {
			t.Fatalf("%s %q %q %v", got.SyncState, got.Title, got.Content, got.Categories)
		}
		w.submit(p.ID, core.StatusPublish, nil)
		w.run()
		if r := w.site.post(p.WPID); r.Title != "Hockey: final" || r.Content != para("second half") || r.Categories[0] != 3 || w.get(p.ID).SyncState != core.SyncSynced {
			t.Fatalf("%+v", r)
		}
	})
}

func TestStatusChangedOnTheSiteStaysWithWarning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "editor")
		p := w.published("Bridge", para("opened today"))
		w.site.edit(p.WPID, func(r *core.RemotePost) { r.Status = core.StatusDraft }) // the desk takes it down
		w.edit(p.ID, func(p *core.Post) { p.Content = para("opened today by the minister") })
		w.submit(p.ID, core.StatusPublish, nil)
		w.noPulls = true
		w.run()
		got, r := w.get(p.ID), w.site.post(p.WPID)
		if r.Status != core.StatusDraft || r.Content != para("opened today by the minister") {
			t.Fatalf("site %+v", r)
		}
		if got.SyncIssue == nil || got.SyncIssue.Code != core.IssueRejected || got.SyncIssue.Severity != "warning" || got.Status != core.StatusDraft {
			t.Fatalf("local %s %+v", got.Status, got.SyncIssue)
		}
	})
}

// A contributor may not edit their story once the desk publishes it, and
// WordPress then leaves it out of the lists the engine reads. The writer must
// still learn that it went live.
func TestWriterLearnsTheDeskPublishedTheirStory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, "contributor")
		p := w.newPost("Relief camp", para("300 people"))
		w.submit(p.ID, core.StatusPending, nil)
		w.run()
		p = w.get(p.ID)
		if p.RemoteStatus != core.StatusPending {
			t.Fatalf("not sent for review: %s %+v", p.RemoteStatus, p.SyncIssue)
		}
		w.site.edit(p.WPID, func(r *core.RemotePost) { // the desk edits and publishes
			r.Status, r.Content = core.StatusPublish, para("300 people, 120 children")
		})
		w.engine().SyncNow(w.prof.ID)
		w.run()
		got := w.get(p.ID)
		if got.RemoteStatus != core.StatusPublish || got.Status != core.StatusPublish || got.PublishedAt == nil || got.Link == "" {
			t.Fatalf("status not followed: %s/%s published %v", got.Status, got.RemoteStatus, got.PublishedAt)
		}
		if got.SyncIssue == nil || got.SyncIssue.Code != core.IssueNoWrite || got.SyncIssue.Severity != "warning" {
			t.Fatalf("issue %+v", got.SyncIssue)
		}
		if got.Content != para("300 people") || got.SyncState != core.SyncSynced {
			t.Fatalf("text or state changed: %s %q", got.SyncState, got.Content)
		}
		rev := got.Revision
		w.engine().SyncNow(w.prof.ID) // nothing new: nothing written
		w.run()
		if again := w.get(p.ID); again.Revision != rev || again.UpdatedAt != got.UpdatedAt {
			t.Fatalf("rewritten without a change")
		}
	})
}
