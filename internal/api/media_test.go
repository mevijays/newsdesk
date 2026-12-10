package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"newsdesk/internal/core"
)

func testJPEG(t testing.TB, w, h int, seed uint8) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x) ^ seed, uint8(y), seed * 40, 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func (e *env) uploadRequest(profile, name string, data []byte) *http.Request {
	r := e.apiRequest("POST", "/api/profiles/"+profile+"/media?fileName="+url.QueryEscape(name), "")
	r.Body = httpBody(data)
	r.ContentLength = int64(len(data))
	r.Header.Set("Content-Type", "application/octet-stream")
	return r
}

func httpBody(b []byte) *readCloser { return &readCloser{bytes.NewReader(b)} }

type readCloser struct{ *bytes.Reader }

func (readCloser) Close() error { return nil }

func (e *env) upload(profile, name string, data []byte) core.Media {
	e.t.Helper()
	w := e.do(e.uploadRequest(profile, name, data))
	var m core.Media
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &m) != nil {
		e.t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	return m
}

func TestUpload(t *testing.T) {
	e := newStoryEnv(t)
	jpg := testJPEG(t, 3000, 1000, 1)
	m := e.upload("p1", "C:\\फ़ोटो\\संसद भवन.JPG", jpg)
	if m.FileName != "संसद भवन.jpg" || m.MIME != "image/jpeg" || m.Width != 2560 || m.Height != 853 || m.UploadState != "local" || m.SHA256 == "" || m.ProfileID != "p1" {
		t.Fatalf("%+v", m)
	}
	// The same picture again gives the same entry, in this profile only.
	w := e.do(e.uploadRequest("p1", "again.jpg", jpg))
	var again core.Media
	json.Unmarshal(w.Body.Bytes(), &again)
	if w.Code != 200 || again.ID != m.ID {
		t.Fatalf("%d %+v", w.Code, again)
	}
	if other := e.upload("p2", "x.jpg", jpg); other.ID == m.ID {
		t.Fatal("shared between profiles")
	}
	// A lost file is brought back by the same upload, under the same entry.
	e.media.Remove(m)
	w = e.do(e.uploadRequest("p1", "again.jpg", jpg))
	if json.Unmarshal(w.Body.Bytes(), &again); w.Code != 200 || again.ID != m.ID || !e.media.Has(m) {
		t.Fatalf("repair: %d %s", w.Code, w.Body)
	}

	wantError(t, e.do(e.uploadRequest("p1", "x.jpg", []byte("<svg/>"))), 415, "invalid")
	wantError(t, e.do(e.uploadRequest("p1", "x.heic", []byte("\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic"))), 415, "invalid")
	wantError(t, e.do(e.uploadRequest("p1", "x.jpg", make([]byte, 50<<20+2))), 413, "invalid")
	wantError(t, e.do(e.uploadRequest("none", "x.jpg", jpg)), 404, "not_found")
	r := e.uploadRequest("p1", "x.jpg", jpg)
	r.URL.RawQuery = "fileName=a&fileName=b"
	wantError(t, e.do(r), 400, "invalid")

	var list struct {
		Items []core.Media
		Total int
	}
	e.api("GET", "/api/profiles/p1/media?search=संसद&limit=5", "", 200, &list)
	if list.Total != 1 || list.Items[0].ID != m.ID {
		t.Fatalf("%+v", list)
	}
	if b := e.do(e.apiRequest("GET", "/api/profiles/p1/media?search=nothing", "")).Body.String(); !strings.HasPrefix(b, `{"items":[]`) {
		t.Fatal(b)
	}
	e.fail("GET", "/api/profiles/p1/media?limit=1000", "", 400, "invalid")
}

func TestConcurrentUploads(t *testing.T) {
	e := newStoryEnv(t)
	same := testJPEG(t, 800, 600, 9)
	ids := make([]string, 16)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			data := same
			if i%2 == 0 {
				data = testJPEG(t, 800, 600, uint8(i))
			}
			w := e.do(e.uploadRequest("p1", fmt.Sprint(i, ".jpg"), data))
			var m core.Media
			json.Unmarshal(w.Body.Bytes(), &m)
			if w.Code != 200 && w.Code != 201 {
				t.Errorf("%d %s", w.Code, w.Body)
			}
			ids[i] = m.ID
		})
	}
	wg.Wait()
	var list struct{ Total int }
	e.api("GET", "/api/profiles/p1/media", "", 200, &list)
	if list.Total != 9 {
		t.Fatalf("%d entries for 9 different pictures", list.Total)
	}
	for i := 3; i < len(ids); i += 2 {
		if ids[i] != ids[1] {
			t.Fatal("the same picture got two entries")
		}
	}
}

func TestMediaChangesAndDelete(t *testing.T) {
	e := newStoryEnv(t)
	m := e.upload("p1", "a.jpg", testJPEG(t, 300, 200, 1))
	var got core.Media
	e.api("PATCH", "/api/media/"+m.ID, `{"altText":" संसद भवन ","caption":"c","credit":"PTI","fileName":"नया नाम.png"}`, 200, &got)
	if got.AltText != "संसद भवन" || got.FileName != "नया नाम.jpg" || got.Credit != "PTI" {
		t.Fatalf("%+v", got)
	}
	for _, body := range []string{`{"fileName":"  "}`, `{"altText":"` + strings.Repeat("a", 2001) + `"}`, `{"mime":"text/html"}`} {
		e.fail("PATCH", "/api/media/"+m.ID, body, 400, "invalid")
	}
	e.db.PatchMedia(t.Context(), m.ID, func(m *core.Media) error { m.WPID, m.UploadState = 5, "uploaded"; return nil })
	e.fail("PATCH", "/api/media/"+m.ID, `{"fileName":"x"}`, 409, "stale")
	e.api("PATCH", "/api/media/"+m.ID, `{"altText":"after upload"}`, 200, nil)

	// In use as featured image, in a story's text, or by queued work.
	n := e.upload("p1", "b.jpg", testJPEG(t, 300, 200, 2))
	p := e.newPost("p1", `{"featuredMediaId":"`+n.ID+`"}`)
	e.fail("DELETE", "/api/media/"+n.ID, "", 409, "in_use")
	p = e.patch(p, `,"featuredMediaId":"","content":"<img src=\"newsdesk-media://`+n.ID+`\">"`)
	e.fail("DELETE", "/api/media/"+n.ID, "", 409, "in_use")
	e.api("POST", "/api/posts/"+p.ID+"/submit", fmt.Sprintf(`{"revision":%d,"status":"draft"}`, p.Revision), 200, nil)
	e.patch(p, `,"content":""`)
	e.fail("DELETE", "/api/media/"+n.ID, "", 409, "in_use") // the submitted copy still shows it
	e.api("POST", "/api/posts/"+p.ID+"/cancel", "", 200, nil)
	e.api("DELETE", "/api/media/"+n.ID, "", 204, nil)
	if e.media.Has(n) {
		t.Fatal("file left")
	}
	e.fail("GET", "/api/media/"+n.ID, "", 404, "not_found")
	e.fail("GET", "/api/media/"+n.ID+"/file", "", 404, "not_found")
}

func TestPictureServing(t *testing.T) {
	e := newStoryEnv(t)
	m := e.upload("p1", "संसद.jpg", testJPEG(t, 1200, 800, 3))
	for _, size := range []string{"", "?size=full", "?size=thumb"} {
		r := e.apiRequest("GET", "/api/media/"+m.ID+"/file"+size, "")
		r.Header.Del("Origin") // as an <img> sends it, also inside a srcdoc iframe
		r.Header.Set("Sec-Fetch-Dest", "image")
		w := e.do(r)
		h := w.Header()
		if w.Code != 200 || h.Get("Content-Type") != "image/jpeg" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") ||
			h.Get("ETag") == "" || !strings.HasPrefix(h.Get("Cache-Control"), "private") || !strings.Contains(h.Get("Content-Disposition"), "filename*=utf-8''") {
			t.Fatalf("%s: %d %v", size, w.Code, h)
		}
		if thumb := size == "?size=thumb"; thumb != (w.Body.Len() < 30000) {
			t.Errorf("%s: %d bytes", size, w.Body.Len())
		}
		r2 := e.apiRequest("GET", "/api/media/"+m.ID+"/file"+size, "")
		r2.Header.Set("If-None-Match", h.Get("ETag"))
		if w := e.do(r2); w.Code != 304 {
			t.Fatalf("revalidation: %d", w.Code)
		}
		r2 = e.apiRequest("GET", "/api/media/"+m.ID+"/file"+size, "")
		r2.Header.Set("Range", "bytes=0-9")
		if w := e.do(r2); w.Code != 206 || w.Body.Len() != 10 {
			t.Fatalf("range: %d", w.Code)
		}
	}
	e.fail("GET", "/api/media/"+m.ID+"/file?size=huge", "", 400, "invalid")
	for name, change := range map[string]func(*http.Request){
		"other local port": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"other site":       func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"no session":       func(r *http.Request) { r.Header.Del("Cookie") },
	} {
		r := e.apiRequest("GET", "/api/media/"+m.ID+"/file", "")
		r.Header.Del("Origin")
		change(r)
		if w := e.do(r); w.Code < 400 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
}

func TestEditMedia(t *testing.T) {
	e := newStoryEnv(t)
	m := e.upload("p1", "photo.jpg", testJPEG(t, 400, 200, 1))
	e.api("PATCH", "/api/media/"+m.ID, `{"altText":"alt","caption":"cap","credit":"cred"}`, 200, nil)
	var n core.Media
	e.api("POST", "/api/media/"+m.ID+"/edit", `{"rotate":90,"crop":{"x":0,"y":0,"width":200,"height":300},"maxSide":150}`, 201, &n)
	if n.ID == m.ID || n.Width != 100 || n.Height != 150 || n.AltText != "alt" || n.Caption != "cap" || n.Credit != "cred" || n.FileName != "photo.jpg" || n.WPID != 0 {
		t.Fatalf("%+v", n)
	}
	for _, body := range []string{`{}`, `{"rotate":45}`, `{"rotate":360}`, `{"crop":{"x":0,"y":0,"width":0,"height":5}}`, `{"crop":{"x":-1,"y":0,"width":5,"height":5}}`,
		`{"crop":{"x":0,"y":0}}`, `{"maxSide":8}`, `{"maxSide":9000}`, `{"crop":{"x":300,"y":0,"width":200,"height":10}}`, `{"crop":{"x":0,"y":0,"width":2147483647,"height":1}}`} {
		e.fail("POST", "/api/media/"+m.ID+"/edit", body, 400, "invalid")
	}
	e.fail("POST", "/api/media/none/edit", `{"rotate":90}`, 404, "not_found")
}

func TestSiteImages(t *testing.T) {
	e := newStoryEnv(t)
	jpg := testJPEG(t, 600, 400, 4)
	hits := 0
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/wp-content/a.jpg" {
			w.Write(jpg)
			return
		}
		http.NotFound(w, r)
	}))
	defer site.Close()
	e.db.PatchProfile(t.Context(), "p1", func(p *core.Profile) error { p.SiteURL = site.URL; return nil })

	path := "/api/profiles/p1/image?url=" + url.QueryEscape(site.URL+"/wp-content/a.jpg")
	w := e.do(e.apiRequest("GET", path, ""))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || !bytes.Equal(w.Body.Bytes(), jpg) {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	e.api("GET", path+"&size=thumb", "", 200, nil)
	for _, u := range []string{"https://evil.example/a.jpg", "http://127.0.0.1:1/a.jpg", "file:///etc/passwd", site.URL + "/missing.jpg", ""} {
		e.fail("GET", "/api/profiles/p1/image?url="+url.QueryEscape(u), "", 404, "not_found")
	}
	e.fail("GET", "/api/profiles/p2/image?url="+url.QueryEscape(site.URL+"/wp-content/a.jpg"), "", 404, "not_found")
	site.Close()
	if w := e.do(e.apiRequest("GET", path, "")); w.Code != 200 || hits != 2 {
		t.Fatalf("offline copy: %d, %d requests", w.Code, hits)
	}
	e.fail("GET", "/api/profiles/p1/image?url="+url.QueryEscape(site.URL+"/wp-content/b.jpg"), "", 404, "not_found")

	// A site image in the library: kept on first view; while offline and not kept, 404.
	var m core.Media
	e.api("POST", "/api/profiles/p1/site-media/31/import", "", 200, &m)
	if m.WPID != 31 {
		t.Fatal(m)
	}
	e.fail("GET", "/api/media/"+m.ID+"/file", "", 404, "not_found")
	e.fail("POST", "/api/media/"+m.ID+"/edit", `{"rotate":90}`, 503, "offline")
}
