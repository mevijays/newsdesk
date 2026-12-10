package api

import (
	"context"
	"errors"
	"image"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"newsdesk/internal/core"
	"newsdesk/internal/media"
)

// pictureCSP makes a picture opened on its own harmless: nothing runs, nothing loads.
const pictureCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

func (s *server) listMedia(w http.ResponseWriter, r *http.Request) error {
	q, err := query(r, "search", "limit", "offset")
	if err != nil {
		return err
	}
	text, err := search(q)
	if err != nil {
		return err
	}
	limit, err := number(q, "limit", 1, 200, 50)
	if err != nil {
		return err
	}
	offset, err := number(q, "offset", 0, 1<<30, 0)
	if err != nil {
		return err
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	items, total, err := s.Store.ListMedia(r.Context(), p.ID, text, limit, offset)
	if err != nil {
		return err
	}
	if items == nil {
		items = []core.Media{}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// addMedia stores an upload. The same picture again gives the existing entry.
func (s *server) addMedia(w http.ResponseWriter, r *http.Request) error {
	q, err := query(r, "fileName")
	if err != nil {
		return err
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	up, err := s.Media.Receive(r.Body)
	if err != nil {
		return pictureError(err)
	}
	defer up.Discard()
	ctx := context.WithoutCancel(r.Context())
	m := core.Media{ID: newID(), ProfileID: p.ID, UploadState: "local", CreatedAt: s.Now().UTC()}
	old, kept, err := s.sameMedia(ctx, p.ID, up.SHA256)
	switch {
	case err != nil:
		return err
	case kept:
		return writeJSON(w, http.StatusOK, old)
	case old.ID != "":
		m = old // its file is gone, and this upload brings it back
	}
	info, err := s.Media.Add(ctx, p.ID, m.ID, up)
	if err != nil {
		return pictureError(err)
	}
	s.pictures.Lock()
	defer s.pictures.Unlock()
	if old.ID != "" {
		m, err = s.Store.PatchMedia(ctx, m.ID, func(m *core.Media) error { setInfo(m, info); return nil })
		return answerMedia(w, http.StatusOK, m, err)
	}
	if old, kept, err := s.sameMedia(ctx, p.ID, up.SHA256); err != nil || kept { // added meanwhile
		s.Media.Remove(m)
		return answerMedia(w, http.StatusOK, old, err)
	}
	m.FileName = fileName(q.Get("fileName"), info.MIME)
	setInfo(&m, info)
	if err := s.Store.SaveMedia(ctx, m); err != nil {
		s.Media.Remove(m)
		return err
	}
	s.Sync.Changed(p.ID)
	return answerMedia(w, http.StatusCreated, m, nil)
}

// sameMedia finds the entry of a picture uploaded before, and whether its
// picture is still at hand.
func (s *server) sameMedia(ctx context.Context, profileID, sha string) (m core.Media, kept bool, err error) {
	m, err = s.Store.FindMediaByHash(ctx, profileID, sha)
	if isNotFound(err) {
		return core.Media{}, false, nil
	}
	return m, err == nil && (s.Media.Has(m) || m.WPID != 0 || m.RemoteURL != ""), err
}

func setInfo(m *core.Media, info media.Info) {
	m.MIME, m.Width, m.Height, m.Size, m.SHA256 = info.MIME, info.Width, info.Height, info.Size, info.SHA256
}

func fileName(raw, mimeType string) string {
	name := media.BaseName(raw)
	if name == "" {
		name = "image"
	}
	return name + media.Extensions[mimeType]
}

func answerMedia(w http.ResponseWriter, status int, m core.Media, err error) error {
	if err != nil {
		return err
	}
	return writeJSON(w, status, m)
}

func pictureError(err error) error {
	var p *media.Problem
	switch {
	case errors.As(err, &p) && p.TooLarge:
		return &apiError{http.StatusRequestEntityTooLarge, "invalid", p.Message, nil}
	case errors.As(err, &p):
		return &apiError{http.StatusUnsupportedMediaType, "invalid", p.Message, nil}
	}
	return err
}

func (s *server) getMedia(w http.ResponseWriter, r *http.Request) error {
	m, err := s.Store.GetMedia(r.Context(), r.PathValue("id"))
	return answerMedia(w, http.StatusOK, m, err)
}

func (s *server) patchMedia(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		AltText  *string `json:"altText"`
		Caption  *string `json:"caption"`
		Credit   *string `json:"credit"`
		FileName *string `json:"fileName"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	for _, f := range []struct {
		v    *string
		max  int
		what string
	}{{in.AltText, 2000, "The description"}, {in.Caption, 5000, "The caption"}, {in.Credit, 500, "The credit"}} {
		if f.v != nil {
			*f.v = strings.TrimSpace(*f.v)
			if utf8.RuneCountInString(*f.v) > f.max {
				return invalid(f.what + " is too long.")
			}
		}
	}
	if in.FileName != nil && media.BaseName(*in.FileName) == "" {
		return invalid("Enter a file name.")
	}
	m, err := s.Store.PatchMedia(context.WithoutCancel(r.Context()), r.PathValue("id"), func(m *core.Media) error {
		if in.FileName != nil {
			if m.WPID != 0 || m.UploadState == "queued" || m.UploadState == "uploaded" {
				return &apiError{http.StatusConflict, "stale", "The file name cannot change once the picture is on its way to the site.", nil}
			}
			ext := media.Extensions[m.MIME]
			if i := strings.LastIndexByte(m.FileName, '.'); ext == "" && i > 0 {
				ext = m.FileName[i:]
			}
			m.FileName = media.BaseName(*in.FileName) + ext
		}
		set(&m.AltText, in.AltText)
		set(&m.Caption, in.Caption)
		set(&m.Credit, in.Credit)
		return nil
	})
	if err != nil {
		return err
	}
	s.Sync.Changed(m.ProfileID)
	return answerMedia(w, http.StatusOK, m, nil)
}

func (s *server) deleteMedia(w http.ResponseWriter, r *http.Request) error {
	ctx := context.WithoutCancel(r.Context())
	s.pictures.Lock()
	defer s.pictures.Unlock()
	m, err := s.Store.GetMedia(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	// A submitted story is sent as it was then, so its queued work may still need the picture.
	items, err := s.Store.ListOutbox(ctx, m.ProfileID)
	if err != nil {
		return err
	}
	for _, i := range items {
		if strings.Contains(string(i.Payload), m.ID) {
			return core.ErrInUse
		}
	}
	if err := s.Store.DeleteMedia(ctx, m.ID); err != nil {
		return err
	}
	if err := s.Media.Remove(m); err != nil {
		s.Log.Warn("picture file not removed", "err", err) // removed at the next start
	}
	s.Sync.Changed(m.ProfileID)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *server) mediaFile(w http.ResponseWriter, r *http.Request) error {
	q, err := query(r, "size")
	if err != nil {
		return err
	}
	size := q.Get("size")
	if size != "" && size != "thumb" && size != "full" {
		return invalid("The size must be thumb or full.")
	}
	m, err := s.Store.GetMedia(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	var site core.Profile
	if !s.Media.Has(m) {
		if site, err = s.Store.GetProfile(r.Context(), m.ProfileID); err != nil {
			return err
		}
	}
	f, err := s.Media.Picture(r.Context(), site, m, size == "thumb")
	if err != nil {
		return notKept(err)
	}
	defer f.Close()
	servePicture(w, r, f, m.FileName)
	return nil
}

// notKept: a picture that cannot be fetched now is simply not there (contract).
func notKept(err error) error {
	if errors.Is(err, core.ErrOffline) {
		return core.ErrNotFound
	}
	return err
}

func servePicture(w http.ResponseWriter, r *http.Request, f *media.File, name string) {
	h := w.Header()
	h.Set("Content-Type", f.MIME)
	h.Set("Content-Security-Policy", pictureCSP)
	h.Set("Cache-Control", "private, max-age=86400") // a media ID's picture does not change
	h.Set("ETag", f.ETag)
	if name != "" {
		h.Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	}
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (s *server) editMedia(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Rotate *int `json:"rotate"`
		Crop   *struct {
			X, Y, Width, Height *int
		} `json:"crop"`
		MaxSide *int `json:"maxSide"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var e media.Edit
	if in.Rotate != nil {
		if *in.Rotate%90 != 0 || *in.Rotate < 0 || *in.Rotate > 270 {
			return invalid("Turn by 0, 90, 180 or 270 degrees.")
		}
		e.Rotate = *in.Rotate
	}
	if c := in.Crop; c != nil {
		if c.X == nil || c.Y == nil || c.Width == nil || c.Height == nil {
			return invalid("A crop needs x, y, width and height.")
		}
		if *c.X < 0 || *c.Y < 0 || *c.Width < 1 || *c.Height < 1 || *c.Width > 1<<16 || *c.Height > 1<<16 || *c.X > 1<<16 || *c.Y > 1<<16 {
			return invalid("The crop must lie inside the picture.")
		}
		rect := image.Rect(*c.X, *c.Y, *c.X+*c.Width, *c.Y+*c.Height)
		e.Crop = &rect
	}
	if in.MaxSide != nil {
		if *in.MaxSide < 16 || *in.MaxSide > media.MaxSide {
			return invalid("The longest side must be from 16 to 2560 pixels.")
		}
		e.MaxSide = *in.MaxSide
	}
	if e.Rotate == 0 && e.Crop == nil && e.MaxSide == 0 {
		return invalid("Choose how to change the picture.")
	}
	ctx := context.WithoutCancel(r.Context())
	from, err := s.Store.GetMedia(ctx, r.PathValue("id"))
	if err != nil {
		return err
	}
	site, err := s.Store.GetProfile(ctx, from.ProfileID)
	if err != nil {
		return err
	}
	m := core.Media{ID: newID(), ProfileID: from.ProfileID, AltText: from.AltText, Caption: from.Caption, Credit: from.Credit,
		UploadState: "local", CreatedAt: s.Now().UTC()}
	info, err := s.Media.Edit(ctx, site, from, e, m.ID)
	var p *media.Problem
	if errors.As(err, &p) {
		return invalid(p.Message)
	}
	if err != nil {
		return err
	}
	base := from.FileName
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	m.FileName = fileName(base, info.MIME)
	setInfo(&m, info)
	if err := s.Store.SaveMedia(ctx, m); err != nil {
		s.Media.Remove(m)
		return err
	}
	s.Sync.Changed(m.ProfileID)
	return answerMedia(w, http.StatusCreated, m, nil)
}

func (s *server) searchSiteMedia(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel, text, page, err := s.siteSearch(r)
	if err != nil {
		return err
	}
	defer cancel()
	items, total, err := s.Sync.SearchMedia(ctx, r.PathValue("id"), text, page)
	if err != nil {
		return err
	}
	if items == nil {
		items = []core.SiteMedia{}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (s *server) importSiteMedia(w http.ResponseWriter, r *http.Request) error {
	wpID, err := pathID(r, "wpId")
	if err != nil {
		return err
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), siteTimeout)
	defer cancel()
	m, err := s.Sync.ImportMedia(ctx, p.ID, wpID)
	return answerMedia(w, http.StatusOK, m, err)
}

// siteImage shows a picture of the profile's own site found in a story.
func (s *server) siteImage(w http.ResponseWriter, r *http.Request) error {
	q, err := query(r, "url", "size")
	if err != nil {
		return err
	}
	if size := q.Get("size"); size != "" && size != "thumb" && size != "full" {
		return invalid("The size must be thumb or full.")
	}
	p, err := s.profile(r)
	if err != nil {
		return err
	}
	f, err := s.Media.SiteImage(r.Context(), p, q.Get("url"), true, q.Get("size") == "thumb")
	if err != nil {
		return notKept(err)
	}
	defer f.Close()
	servePicture(w, r, f, "")
	return nil
}
