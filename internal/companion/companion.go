// Package companion is the part of the NewsDesk WordPress plugin the editor
// uses: the "someone is editing this" mark, and the plugin itself as a zip file.
package companion

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"sync"
	"time"

	plugin "newsdesk/companion"
	"newsdesk/internal/core"
)

var _ core.Companion = (*Service)(nil)

// lockTimeout keeps the story screen from waiting long on a slow site.
const lockTimeout = 15 * time.Second

// Deps are the parts the service uses.
type Deps struct {
	Store     core.Store
	Secrets   core.Secrets
	WordPress core.WordPress
	Log       *slog.Logger // nil discards
}

// Service implements core.Companion.
type Service struct {
	d       Deps
	zipOnce sync.Once
	zip     []byte
	zipErr  error
}

// New returns the service.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{d: d}
}

// Lock reports whether someone else has the story open on the site. Without the
// plugin, offline, or for a story not on the site, Known is false.
func (s *Service) Lock(ctx context.Context, postID string) (core.PostLock, error) {
	lock, err := s.lock(ctx, postID, s.d.WordPress.GetPostLock)
	if quiet(err) || errors.Is(err, errNotSaved) || issueCode(err) == core.IssueNoCompanion || issueCode(err) == core.IssueNotPermitted {
		return core.PostLock{}, nil
	}
	return lock, err
}

// TakeLock marks the story as edited by this account. Offline it changes
// nothing and returns Known false; without the plugin it says so.
func (s *Service) TakeLock(ctx context.Context, postID string) (core.PostLock, error) {
	lock, err := s.lock(ctx, postID, s.d.WordPress.TakePostLock)
	switch {
	case quiet(err):
		return core.PostLock{}, nil
	case errors.Is(err, errNotSaved):
		return core.PostLock{}, &core.IssueError{Issue: issueNotSaved(), Err: err}
	}
	return lock, err
}

var errNotSaved = errors.New("the story is not on the site yet")

type lockCall func(ctx context.Context, c core.Credentials, postID int64) (core.PostLock, error)

func (s *Service) lock(ctx context.Context, postID string, call lockCall) (core.PostLock, error) {
	post, err := s.d.Store.GetPost(ctx, postID)
	if err != nil {
		return core.PostLock{}, fmt.Errorf("%w: %w", errLocal, err)
	}
	if post.WPID == 0 {
		return core.PostLock{}, errNotSaved
	}
	prof, err := s.d.Store.GetProfile(ctx, post.ProfileID)
	if err != nil {
		return core.PostLock{}, err
	}
	if !prof.HasCompanion {
		return core.PostLock{}, &core.IssueError{Issue: issueNoCompanion()}
	}
	if prof.Status != core.ProfileConnected {
		return core.PostLock{}, errDisconnected
	}
	password, err := s.d.Secrets.Get(ctx, core.ProfileSecret(prof.ID))
	if errors.Is(err, core.ErrNotFound) {
		return core.PostLock{}, errDisconnected
	}
	if err != nil {
		return core.PostLock{}, err
	}
	cred := core.Credentials{RestURL: prof.RestURL, Username: prof.User.Username, AppPassword: password}
	ctx, cancel := context.WithTimeout(ctx, lockTimeout)
	defer cancel()
	lock, err := call(ctx, cred, post.WPID)
	if issueCode(err) == core.IssueNoCompanion {
		s.forget(ctx, prof.ID)
	}
	return lock, err
}

var (
	errDisconnected = errors.New("the profile needs to be connected again")
	errLocal        = errors.New("story on this computer")
)

// quiet reports failures after which the story screen simply shows nothing.
func quiet(err error) bool {
	return errors.Is(err, core.ErrOffline) || errors.Is(err, errDisconnected) || errors.Is(err, context.DeadlineExceeded) ||
		(errors.Is(err, core.ErrNotFound) && !errors.Is(err, errLocal)) // the post is gone from the site
}

// forget records that the plugin is no longer on the site, so that the app
// hides what needs it until the user refreshes the profile.
func (s *Service) forget(ctx context.Context, profileID string) {
	_, err := s.d.Store.PatchProfile(context.WithoutCancel(ctx), profileID, func(p *core.Profile) error {
		p.HasCompanion = false
		return nil
	})
	if err != nil {
		s.d.Log.Warn("mark profile without companion", "profile", profileID, "err", err)
		return
	}
	s.d.Log.Info("companion plugin no longer on the site", "profile", profileID)
}

func issueCode(err error) string {
	if ie, ok := errors.AsType[*core.IssueError](err); ok {
		return ie.Issue.Code
	}
	return ""
}

func issueNoCompanion() core.Issue {
	return core.Issue{Code: core.IssueNoCompanion, Severity: "warning", Title: "The NewsDesk plugin is not on this site",
		Detail: "This needs the free NewsDesk Companion plugin on the WordPress site. Everything else in NewsDesk works without it.",
		Fix:    "Ask your site admin to install and activate NewsDesk Companion, then choose Refresh on this site's profile."}
}

func issueNotSaved() core.Issue {
	return core.Issue{Code: core.IssueNotSaved, Severity: "warning", Title: "The story is not on the site yet",
		Detail: "Only stories that are on the site can be marked as being edited.",
		Fix:    "Save the story as a draft on the site first."}
}

// Package returns the plugin as a zip file with the folder newsdesk-companion,
// ready for Plugins > Add New > Upload Plugin.
func (s *Service) Package() (string, []byte, error) {
	s.zipOnce.Do(func() { s.zip, s.zipErr = buildZip(plugin.Files) })
	return plugin.Folder + ".zip", s.zip, s.zipErr
}

// buildZip writes every file under the plugin folder. Times are fixed so that the
// same plugin always gives the same bytes.
func buildZip(files fs.FS) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	stamp := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	err := fs.WalkDir(files, plugin.Folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		h := &zip.FileHeader{Name: path, Method: zip.Deflate, Modified: stamp}
		if d.IsDir() {
			h.Name, h.Method = path+"/", zip.Store
			h.SetMode(fs.ModeDir | 0o755)
			_, err := zw.CreateHeader(h)
			return err
		}
		h.SetMode(0o644)
		data, err := fs.ReadFile(files, path)
		if err != nil {
			return err
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
