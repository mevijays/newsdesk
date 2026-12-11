package syncer

import (
	"context"
	"errors"
	"mime"
	"path"
	"strings"

	"newsdesk/internal/core"
)

// upload puts an image on the site once. Its file name, and so its slug there,
// holds the media ID, so after a lost answer the upload is found instead of
// repeated. Two stories that share an image share the upload.
func (e *Engine) upload(ctx context.Context, s *site, cred core.Credentials, m core.Media) (core.RemoteMedia, error) {
	if m.WPID > 0 && m.RemoteURL != "" {
		return core.RemoteMedia{ID: m.WPID, SourceURL: m.RemoteURL}, nil
	}
	var r core.RemoteMedia
	var err error
	if m.WPID > 0 { // known from the site, but without its address
		r, err = e.wp.GetMedia(ctx, cred, m.WPID)
		e.note(s, err)
		if errors.Is(err, core.ErrNotFound) {
			return r, refuse(issueMediaMissing(m.FileName))
		}
	} else {
		slug := mediaSlug(m.ID)
		r, err = e.wp.FindMediaBySlug(ctx, cred, slug)
		e.note(s, err)
		if errors.Is(err, core.ErrNotFound) {
			r, err = e.sendFile(ctx, s, cred, m, slug)
		}
	}
	if err != nil {
		return r, err
	}
	_, err = e.store.PatchMedia(ctx, m.ID, func(x *core.Media) error {
		x.WPID, x.RemoteURL, x.UploadState = r.ID, r.SourceURL, "uploaded"
		return nil
	})
	e.bump(s.id)
	return r, err
}

func (e *Engine) sendFile(ctx context.Context, s *site, cred core.Credentials, m core.Media, slug string) (core.RemoteMedia, error) {
	f, size, err := e.files.Open(m)
	if errors.Is(err, core.ErrNotFound) {
		return core.RemoteMedia{}, refuse(issueMediaMissing(m.FileName))
	}
	if err != nil {
		return core.RemoteMedia{}, err
	}
	defer f.Close()
	ext := strings.ToLower(path.Ext(m.FileName))
	if exts, _ := mime.ExtensionsByType(m.MIME); ext == "" && len(exts) > 0 {
		ext = exts[0]
	}
	r, err := e.wp.UploadMedia(ctx, cred, core.MediaUpload{FileName: slug + ext, MIME: m.MIME, Size: size, Body: f,
		AltText: m.AltText, Caption: m.Caption, Title: strings.TrimSuffix(m.FileName, path.Ext(m.FileName))})
	e.note(s, err)
	if err == nil {
		e.log.Info("image uploaded", "profile", s.id, "media", m.ID, "wp", r.ID)
	}
	return r, err
}

// mediaRows makes sure every image ID of the site has a local Media row, so that
// a featured image survives the round trip. Images the account may not see get
// a row without details.
func (e *Engine) mediaRows(ctx context.Context, s *site, cred core.Credentials, ids []int64) error {
	var missing []int64
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, err := e.store.GetMediaByWPID(ctx, s.id, id); errors.Is(err, core.ErrNotFound) {
			missing = append(missing, id)
		} else if err != nil {
			return err
		}
	}
	if len(missing) == 0 {
		return nil
	}
	found, err := e.siteMedia(ctx, s, cred, missing)
	if err != nil {
		return err
	}
	for _, id := range missing {
		r, ok := found[id]
		if !ok {
			r = core.RemoteMedia{ID: id, FileName: "image"}
		}
		if _, err := e.mediaRow(ctx, s, r); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) siteMedia(ctx context.Context, s *site, cred core.Credentials, ids []int64) (map[int64]core.RemoteMedia, error) {
	type batcher interface {
		MediaByIDs(ctx context.Context, c core.Credentials, ids []int64) (map[int64]core.RemoteMedia, error)
	}
	if b, ok := e.wp.(batcher); ok {
		found, err := b.MediaByIDs(ctx, cred, ids)
		e.note(s, err)
		return found, err
	}
	found := map[int64]core.RemoteMedia{}
	for _, id := range ids {
		r, err := e.wp.GetMedia(ctx, cred, id)
		e.note(s, err)
		switch {
		case err == nil:
			found[id] = r
		case errors.Is(err, core.ErrNotFound), issueCode(err) != "" && !errors.Is(err, core.ErrOffline) && !isReconnect(err):
		default:
			return nil, err
		}
	}
	return found, nil
}

// mediaRow stores a site image as local Media without a file.
func (e *Engine) mediaRow(ctx context.Context, s *site, r core.RemoteMedia) (core.Media, error) {
	if m, err := e.store.GetMediaByWPID(ctx, s.id, r.ID); err == nil {
		return m, nil
	}
	m := core.Media{ID: newID(), ProfileID: s.id, WPID: r.ID, FileName: r.FileName, MIME: r.MIME, Width: r.Width, Height: r.Height,
		AltText: r.AltText, Caption: r.Caption, RemoteURL: r.SourceURL, UploadState: "uploaded", CreatedAt: e.now()}
	if m.FileName == "" {
		m.FileName = "image"
	}
	if err := e.store.SaveMedia(ctx, m); err != nil {
		if again, gerr := e.store.GetMediaByWPID(ctx, s.id, r.ID); gerr == nil { // added meanwhile
			return again, nil
		}
		return core.Media{}, err
	}
	e.bump(s.id)
	return m, nil
}
