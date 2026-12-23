package wp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"newsdesk/internal/core"
)

const mediaPath = "wp/v2/media"

var extensions = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif", "image/webp": ".webp", "image/avif": ".avif",
}

type wireMedia struct {
	ID        int64  `json:"id"`
	SourceURL string `json:"source_url"`
	Slug      string `json:"slug"`
}

func (w wireMedia) media() (core.RemoteMedia, error) {
	if w.ID == 0 {
		return core.RemoteMedia{}, errors.New("the site sent an answer without a media item")
	}
	return core.RemoteMedia{ID: w.ID, SourceURL: w.SourceURL, Slug: decodeSlug(w.Slug)}, nil
}

// uploadForm is the body of an upload to the REST API. size is -1 when the file's is unknown.
// Multipart, because WordPress ignores the standard encoding for non-ASCII names
// in a Content-Disposition request header.
func uploadForm(name, mime string, texts map[string]string, fileSize int64, file io.Reader) (contentType string, body io.Reader, size int64) {
	var head bytes.Buffer
	form := multipart.NewWriter(&head)
	for _, field := range slices.Sorted(maps.Keys(texts)) {
		_ = form.WriteField(field, texts[field]) // a bytes.Buffer does not fail
	}
	_, _ = form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="` + strings.ReplaceAll(name, `"`, "") + `"`},
		"Content-Type":        {mime},
	})
	tail := "\r\n--" + form.Boundary() + "--\r\n"
	size = -1
	if fileSize > 0 {
		size = int64(head.Len()) + fileSize + int64(len(tail))
	}
	return form.FormDataContentType(), io.MultiReader(&head, file, strings.NewReader(tail)), size
}

// UploadMedia streams the file. Texts travel in the same request, so an image never
// exists without its alt text. The slug is the file name without its extension:
// after a lost connection FindMediaBySlug can find it if the name is unique.
// Body is not read any more once UploadMedia returns.
func (c *Client) UploadMedia(ctx context.Context, cred core.Credentials, m core.MediaUpload) (core.RemoteMedia, error) {
	if m.Body == nil {
		return core.RemoteMedia{}, errors.New("no file to upload")
	}
	u, err := endpoint(cred.RestURL, mediaPath, nil)
	if err != nil {
		return core.RemoteMedia{}, err
	}
	name := uploadName(m.FileName, m.MIME)
	texts := map[string]string{}
	for _, f := range [][2]string{{"slug", slugText(strings.TrimSuffix(name, path.Ext(name)))}, {"title", m.Title}, {"alt_text", m.AltText}, {"caption", m.Caption}} {
		if f[1] != "" {
			texts[f[0]] = f[1]
		}
	}
	mime := m.MIME
	if mime == "" {
		mime = "application/octet-stream"
	}
	mime = strings.Map(dropControl, mime)
	body := &uploadBody{file: m.Body, want: m.Size}
	req := request{
		method: http.MethodPost, url: u, cred: &cred,
		timeout: 3*time.Minute + time.Duration(max(m.Size, 0)/(32<<10))*time.Second,
	}
	if cred.Plugin() {
		if req.body, err = json.Marshal(texts); err != nil {
			return core.RemoteMedia{}, err
		}
		body.all = readerFunc(body.readFile)
		req.file = &gatewayFile{name: name, mime: mime, body: body, size: -1}
		if m.Size > 0 {
			req.file.size = m.Size
		}
	} else {
		req.header = http.Header{"Accept": {"application/json"}}
		var contentType string
		contentType, body.all, req.size = uploadForm(name, mime, texts, m.Size, readerFunc(body.readFile))
		req.header.Set("Content-Type", contentType)
		req.stream = body
	}
	resp, err := c.send(ctx, req)
	if fileErr := body.finish(); fileErr != nil {
		return core.RemoteMedia{}, fileErr
	}
	if err != nil {
		return core.RemoteMedia{}, err
	}
	var w wireMedia
	err = c.decode(ctx, cred, mediaPath, resp, &w)
	if id, _ := strconv.ParseInt(resp.header.Get("X-WP-Upload-Attachment-ID"), 10, 64); err != nil && resp.status >= 500 && id > 0 {
		// The file arrived, but the server ran out of time or memory while resizing.
		// Each call continues where the last one stopped, as in WordPress's editor.
		for range 4 {
			w = wireMedia{}
			if _, again := c.call(ctx, cred, http.MethodPost, fmt.Sprintf("%s/%d/post-process", mediaPath, id), nil, map[string]string{"action": "create-image-subsizes"}, &w); again == nil {
				return w.media()
			}
		}
	}
	if err != nil {
		return core.RemoteMedia{}, err
	}
	return w.media()
}

// FindMediaBySlug returns core.ErrNotFound when there is none.
func (c *Client) FindMediaBySlug(ctx context.Context, cred core.Credentials, slug string) (core.RemoteMedia, error) {
	slug = slugText(slug)
	if slug == "" {
		return core.RemoteMedia{}, core.ErrNotFound
	}
	var wire []wireMedia
	if _, err := c.call(ctx, cred, http.MethodGet, mediaPath, url.Values{"slug": {slug}, "_fields": {"id,source_url,slug"}}, nil, &wire); err != nil {
		return core.RemoteMedia{}, err
	}
	if len(wire) == 0 {
		return core.RemoteMedia{}, fmt.Errorf("media %q: %w", slug, core.ErrNotFound)
	}
	return wire[0].media()
}

func dropControl(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

// uploadName keeps the name but removes folders and characters that break headers,
// and adds the extension WordPress needs to accept the file.
func uploadName(name, mime string) string {
	name = strings.Map(dropControl, strings.ToValidUTF8(name, ""))
	name = strings.TrimSpace(name[strings.LastIndexAny(name, `/\`)+1:])
	if strings.Trim(name, ".") == "" {
		name = "image"
	}
	if path.Ext(name) == "" {
		name += extensions[mime]
	}
	return name
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// uploadBody remembers problems with the local file, which net/http would
// otherwise report like a network failure.
type uploadBody struct {
	all  io.Reader
	file io.Reader
	want int64 // 0 when unknown
	read int64
	err  error
	mu   sync.Mutex
	done bool
}

func (b *uploadBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done {
		return 0, io.ErrClosedPipe
	}
	return b.all.Read(p)
}

func (b *uploadBody) readFile(p []byte) (int, error) {
	n, err := b.file.Read(p)
	b.read += int64(n)
	if err != nil && err != io.EOF {
		b.err = fmt.Errorf("reading the file: %w", err)
	} else if b.want > 0 && (b.read > b.want || (err == io.EOF && b.read < b.want)) {
		b.err = errors.New("the file changed while it was being uploaded")
	}
	if b.err != nil {
		return 0, b.err
	}
	return n, err
}

func (b *uploadBody) Close() error { return nil }

// finish stops net/http from reading the file after the answer arrived.
func (b *uploadBody) finish() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.done = true
	return b.err
}
