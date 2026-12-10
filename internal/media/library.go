// Package media keeps the image files of NewsDesk: uploads, edits, thumbnails
// and copies of pictures from the sites. Their descriptions live in the store.
package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sync"
	"time"

	"newsdesk/internal/core"
)

const (
	MaxUpload  = 50 << 20
	MaxSide    = 2560
	ThumbSide  = 400
	jpegHigh   = 85
	jpegThumb  = 80
	cacheLimit = 1 << 30
)

var _ core.MediaFiles = (*Library)(nil)

// Library implements core.MediaFiles. Files are named by us from media IDs:
//
//	DIR/tmp/...                    unfinished files, removed at start
//	DIR/PROFILE/MEDIAID            a picture added on this computer, never dropped
//	DIR/PROFILE/MEDIAID.thumb      its thumbnail, if it is larger than one
//	DIR/PROFILE/cache/KEY(.thumb)  a picture from the site, dropped when the cache is full
type Library struct {
	dir, tmp string
	opened   time.Time
	work     chan struct{} // decoding slots; bounds memory
	fetches  chan struct{}
	own      *http.Client // the profile's site, as the WordPress client reaches it
	public   *http.Client // any other host: public addresses only
	limit    int64        // of the cache
	timeout  time.Duration

	mu      sync.Mutex
	running map[string]*flight
	failed  map[string]failure // fetches and thumbnails not to try again soon
	cached  map[string]*entry  // by path
	size    int64              // of cached
	gone    map[string]bool    // profiles removed in this run
}

type failure struct {
	until time.Time
	err   error
}

type flight struct {
	done chan struct{}
	err  error
}

var idPattern = regexp.MustCompile(`^[a-z0-9]{1,64}$`)

// Open prepares dir and forgets unfinished files. client reaches the profiles'
// own sites; nil means a default one.
func Open(dir string, client *http.Client) (*Library, error) {
	l := &Library{
		dir: dir, tmp: filepath.Join(dir, "tmp"), opened: time.Now(),
		work: make(chan struct{}, 1), fetches: make(chan struct{}, 4), limit: cacheLimit, timeout: fetchTimeout,
		running: map[string]*flight{}, failed: map[string]failure{}, cached: map[string]*entry{}, gone: map[string]bool{},
	}
	l.own, l.public = clients(client)
	if err := os.RemoveAll(l.tmp); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(l.tmp, 0o700); err != nil {
		return nil, err
	}
	return l, l.loadCache()
}

func (l *Library) folder(profileID string) (string, error) {
	if !idPattern.MatchString(profileID) {
		return "", fmt.Errorf("profile %q: %w", profileID, core.ErrNotFound)
	}
	return filepath.Join(l.dir, profileID), nil
}

func (l *Library) path(m core.Media) (string, error) {
	dir, err := l.folder(m.ProfileID)
	if err != nil || !idPattern.MatchString(m.ID) {
		return "", fmt.Errorf("media %q: %w", m.ID, core.ErrNotFound)
	}
	return filepath.Join(dir, m.ID), nil
}

// Open returns the file of a picture added on this computer.
func (l *Library) Open(m core.Media) (io.ReadCloser, int64, error) {
	path, err := l.path(m)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, fmt.Errorf("file of media %s: %w", m.ID, core.ErrNotFound)
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, fi.Size(), nil
}

// Has reports whether a picture has its file on this computer.
func (l *Library) Has(m core.Media) bool {
	path, err := l.path(m)
	return err == nil && exists(path)
}

// Upload is a received file, kept aside until it is added or discarded.
type Upload struct {
	SHA256 string
	path   string
}

// Receive copies an upload to a temporary file. It reads at most MaxUpload bytes.
func (l *Library) Receive(body io.Reader) (*Upload, error) {
	f, err := os.CreateTemp(l.tmp, "upload-*")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	up := &Upload{path: f.Name()}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(body, MaxUpload+1))
	var tooLarge *http.MaxBytesError
	switch {
	case n > MaxUpload || errors.As(err, &tooLarge):
		err = &Problem{TooLarge: true, Message: "This picture is larger than 50 MB. Make it smaller in a picture program and add it again."}
	case err == nil && n == 0:
		err = &Problem{Message: "The file is empty."}
	}
	if err != nil {
		up.Discard()
		return nil, err
	}
	up.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return up, nil
}

// Discard removes the temporary file; it may be called more than once.
func (u *Upload) Discard() { os.Remove(u.path) }

// Info describes a stored picture.
type Info struct {
	MIME          string
	Width, Height int
	Size          int64
	SHA256        string
}

// Add stores an upload as the picture of mediaID: upright, at most MaxSide
// pixels, without hidden data.
func (l *Library) Add(ctx context.Context, profileID, mediaID string, up *Upload) (Info, error) {
	var info Info
	err := l.decoding(ctx, func() error {
		data, err := os.ReadFile(up.path)
		if err != nil {
			return err
		}
		p, err := inspect(data)
		if err != nil {
			return err
		}
		data = nil
		img, err := p.decode()
		if err != nil {
			return err
		}
		out, mime, err := p.cleaned(img)
		if err != nil {
			return err
		}
		upright := turn(shrink(img, MaxSide), p.orientation)
		info = Info{MIME: mime, Width: upright.Bounds().Dx(), Height: upright.Bounds().Dy(), Size: int64(len(out)), SHA256: up.SHA256}
		return l.save(core.Media{ID: mediaID, ProfileID: profileID}, out, upright, p.icc)
	})
	return info, err
}

// cleaned returns the file to keep: the original without metadata when that is
// enough, else img made upright and small enough.
func (p *picture) cleaned(img image.Image) ([]byte, string, error) {
	_, cmyk := img.(*image.CMYK)
	small := max(p.width, p.height) <= MaxSide && p.orientation == 1 && !cmyk
	switch {
	case p.animated && p.mime == typeGIF:
		return p.data, p.mime, nil // contract: animated GIFs stay as they are
	case p.animated:
		return p.data, p.mime, nil // turning or shrinking would lose the animation
	case small && p.mime == typeJPEG, small && p.mime == typeWebP:
		return p.data, p.mime, nil
	case small && p.mime == typeGIF:
		out, err := cleanGIF(p.data)
		return out, typeGIF, err
	case small && p.mime == typePNG:
		return pickPNG(img, p.data, p.icc)
	}
	return pack(turn(shrink(img, MaxSide), p.orientation), p.mime, p.icc)
}

// pack encodes a new picture. JPEG and opaque WebP become JPEG; the rest PNG,
// unless the picture is a photo that JPEG stores in far fewer bytes.
func pack(img image.Image, from string, icc []byte) ([]byte, string, error) {
	if from == typeJPEG || from == typeWebP && opaque(img) {
		out, err := encodeJPEG(img, jpegHigh, icc)
		return out, typeJPEG, err
	}
	out, err := encodePNG(img, icc)
	if err != nil {
		return nil, "", err
	}
	return pickPNG(img, out, icc)
}

func pickPNG(img image.Image, png, icc []byte) ([]byte, string, error) {
	if len(png) > 300<<10 && opaque(img) {
		out, err := encodeJPEG(shrink(img, MaxSide), jpegHigh, icc)
		if err == nil && 4*len(out) < len(png) {
			return out, typeJPEG, nil
		}
	}
	return png, typePNG, nil
}

// Edit says how to change a picture: turn clockwise, then crop, then shrink.
type Edit struct {
	Rotate  int
	Crop    *image.Rectangle
	MaxSide int
}

// Edit stores a changed copy of m as newID, in the same profile.
func (l *Library) Edit(ctx context.Context, site core.Profile, m core.Media, e Edit, newID string) (Info, error) {
	source, err := l.source(ctx, site, m)
	if err != nil {
		return Info{}, err
	}
	var info Info
	err = l.decoding(ctx, func() error {
		data, err := os.ReadFile(source)
		if err != nil {
			return err
		}
		p, err := inspect(data)
		if err != nil {
			return err
		}
		if p.animated {
			return &Problem{Message: "Moving pictures cannot be cropped or turned here."}
		}
		img, err := p.decode()
		if err != nil {
			return err
		}
		img = turn(shrink(img, max(p.width, p.height)), p.orientation)
		img = turn(img, map[int]int{90: 6, 180: 3, 270: 8}[e.Rotate])
		if e.Crop != nil {
			if !e.Crop.In(img.Bounds()) || e.Crop.Empty() {
				return &Problem{Message: fmt.Sprintf("The crop must lie inside the picture, which is %d × %d pixels after turning.", img.Bounds().Dx(), img.Bounds().Dy())}
			}
			img = img.(interface {
				SubImage(image.Rectangle) image.Image
			}).SubImage(*e.Crop)
		}
		side := MaxSide
		if e.MaxSide > 0 {
			side = min(side, e.MaxSide)
		}
		img = shrink(img, side)
		out, mime, err := pack(img, p.mime, p.icc)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(out)
		info = Info{MIME: mime, Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Size: int64(len(out)), SHA256: hex.EncodeToString(sum[:])}
		return l.save(core.Media{ID: newID, ProfileID: m.ProfileID}, out, img, p.icc)
	})
	return info, err
}

// save writes the thumbnail first: the picture's file is what marks it complete.
func (l *Library) save(m core.Media, data []byte, upright image.Image, icc []byte) error {
	path, err := l.path(m)
	if err != nil {
		return err
	}
	if b := upright.Bounds(); max(b.Dx(), b.Dy()) > ThumbSide {
		thumb, err := thumbnail(upright, icc)
		if err != nil {
			return err
		}
		if err := l.write(path+".thumb", thumb); err != nil {
			return err
		}
	}
	return l.write(path, data)
}

func thumbnail(upright image.Image, icc []byte) ([]byte, error) {
	small := shrink(upright, ThumbSide)
	if opaque(upright) {
		return encodeJPEG(small, jpegThumb, icc)
	}
	return encodePNG(small, icc)
}

// decoding runs work in a decoding slot, which bounds memory however many
// pictures arrive at once.
func (l *Library) decoding(ctx context.Context, work func() error) (err error) {
	select {
	case l.work <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() {
		if v := recover(); v != nil { // decoders read hostile files
			err = errDamaged
		}
		debug.FreeOSMemory() // the service idles most of the time
		<-l.work
	}()
	return work()
}

// write replaces path so that it never holds part of a file.
func (l *Library) write(path string, data []byte) error {
	f, err := os.CreateTemp(l.tmp, "file-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // fails after the rename, which is fine
	_, err = f.Write(data)
	if err := errors.Join(err, finishFile(f)); err != nil {
		return err
	}
	return l.place(f.Name(), path, int64(len(data)))
}

func finishFile(f *os.File) error { return errors.Join(f.Sync(), f.Close()) }

// place moves a complete temporary file to path.
func (l *Library) place(tmp, path string, size int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir := filepath.Dir(path)
	if filepath.Base(dir) == "cache" {
		dir = filepath.Dir(dir)
	}
	if profile := filepath.Base(dir); l.gone[profile] {
		return fmt.Errorf("profile %s: %w", profile, core.ErrNotFound)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	l.remember(path, size)
	return nil
}

// Remove deletes the files of a picture added on this computer. A copy of a
// site picture stays in the cache, where stories may show it too.
func (l *Library) Remove(m core.Media) error {
	path, err := l.path(m)
	if err != nil {
		return nil
	}
	return errors.Join(removeFile(path+".thumb"), removeFile(path))
}

// RemoveProfile deletes every file of a profile.
func (l *Library) RemoveProfile(profileID string) error {
	dir, err := l.folder(profileID)
	if err != nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone[profileID] = true
	for path, e := range l.cached {
		if filepath.Dir(filepath.Dir(path)) == dir {
			delete(l.cached, path)
			l.size -= e.size
		}
	}
	return os.RemoveAll(dir)
}

// RemoveOrphans deletes the files of profiles and media the store does not know.
// Files made since Open are left alone: their entry may be on its way. With no
// profile at all it does nothing, as the database may have been replaced.
func (l *Library) RemoveOrphans(ctx context.Context, store core.Store) error {
	profiles, err := store.ListProfiles(ctx)
	if err != nil || len(profiles) == 0 {
		return err
	}
	dirs, err := os.ReadDir(l.dir)
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || !idPattern.MatchString(d.Name()) {
			continue
		}
		_, err := store.GetProfile(ctx, d.Name())
		if errors.Is(err, core.ErrNotFound) {
			if !l.recent(d) { // else perhaps a profile being added
				if err := l.RemoveProfile(d.Name()); err != nil {
					return err
				}
			}
			continue
		}
		if err != nil {
			return err
		}
		files, err := os.ReadDir(filepath.Join(l.dir, d.Name()))
		if err != nil {
			return err
		}
		for _, f := range files {
			id := trimSuffix(f.Name(), ".thumb")
			if f.IsDir() || !idPattern.MatchString(id) || l.recent(f) {
				continue
			}
			if _, err := store.GetMedia(ctx, id); errors.Is(err, core.ErrNotFound) {
				removeFile(filepath.Join(l.dir, d.Name(), f.Name()))
			} else if err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *Library) recent(d fs.DirEntry) bool {
	fi, err := d.Info()
	return err != nil || fi.ModTime().After(l.opened.Add(-time.Second))
}

func trimSuffix(s, suffix string) string {
	if len(s) > len(suffix) && s[len(s)-len(suffix):] == suffix {
		return s[:len(s)-len(suffix)]
	}
	return s
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// File is a picture ready to be served.
type File struct {
	*os.File
	MIME string
	ETag string
	Size int64
}

func openFile(path string) (*File, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("picture: %w", core.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	fi, err := f.Stat()
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	mime := sniff(head[:n])
	if err != nil || mime == "" {
		f.Close()
		return nil, errors.Join(err, fmt.Errorf("picture of unknown type: %w", core.ErrNotFound))
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %d %d", filepath.Base(path), fi.Size(), fi.ModTime().UnixNano()))
	return &File{File: f, MIME: mime, Size: fi.Size(), ETag: `"` + hex.EncodeToString(sum[:12]) + `"`}, nil
}

// Picture opens the picture of m, or its thumbnail. A site picture without a
// local file is fetched once and kept. While offline that fails with
// core.ErrOffline.
func (l *Library) Picture(ctx context.Context, site core.Profile, m core.Media, thumb bool) (*File, error) {
	path, err := l.path(m)
	if err != nil {
		return nil, err
	}
	if !exists(path) {
		if m.RemoteURL == "" {
			return nil, fmt.Errorf("file of media %s: %w", m.ID, core.ErrNotFound)
		}
		return l.SiteImage(ctx, site, m.RemoteURL, false, thumb)
	}
	if thumb {
		path = l.thumb(ctx, path)
	}
	return openFile(path)
}

// source returns the path of the picture of m, fetching it if needed.
func (l *Library) source(ctx context.Context, site core.Profile, m core.Media) (string, error) {
	path, err := l.path(m)
	if err != nil || exists(path) {
		return path, err
	}
	if m.RemoteURL == "" {
		return "", fmt.Errorf("file of media %s: %w", m.ID, core.ErrNotFound)
	}
	return l.fetch(ctx, site, m.RemoteURL, false)
}

// thumb returns the thumbnail of the picture at full, made on first use, or
// full itself when it is small or cannot be decoded.
func (l *Library) thumb(ctx context.Context, full string) string {
	small := full + ".thumb"
	if exists(small) || l.failing(small) != nil {
		return pick(small, full)
	}
	l.once(ctx, small, func() error {
		if exists(small) {
			return nil
		}
		return l.decoding(context.Background(), func() error {
			data, err := os.ReadFile(full)
			if err != nil {
				return err
			}
			p, err := inspect(data)
			if err == nil && max(p.width, p.height) > ThumbSide {
				var img image.Image
				if img, err = p.decode(); err == nil {
					var out []byte
					if out, err = thumbnail(turn(shrink(img, ThumbSide), p.orientation), p.icc); err == nil {
						return l.write(small, out)
					}
				}
			}
			l.fail(small, time.Hour, errDamaged) // nothing to make, or nothing that works
			return err
		})
	})
	return pick(small, full)
}

func pick(first, second string) string {
	if exists(first) {
		return first
	}
	return second
}

// once runs work for key unless it is running already, and waits for it. The
// work goes on when the caller gives up, so that it is done once for everyone.
func (l *Library) once(ctx context.Context, key string, work func() error) error {
	l.mu.Lock()
	f := l.running[key]
	if f == nil {
		f = &flight{done: make(chan struct{})}
		l.running[key] = f
		go func() {
			defer func() {
				if v := recover(); v != nil {
					f.err = errDamaged
				}
				l.mu.Lock()
				delete(l.running, key)
				l.mu.Unlock()
				close(f.done)
			}()
			f.err = work()
		}()
	}
	l.mu.Unlock()
	select {
	case <-f.done:
		return f.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *Library) fail(key string, d time.Duration, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.failed) > 1000 {
		for k, f := range l.failed {
			if now.After(f.until) {
				delete(l.failed, k)
			}
		}
	}
	l.failed[key] = failure{now.Add(d), err}
}

// failing returns the error of a recent failure, or nil.
func (l *Library) failing(key string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f, ok := l.failed[key]; ok && time.Now().Before(f.until) {
		return f.err
	}
	return nil
}
