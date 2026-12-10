package api

import (
	"crypto/rand"
	"errors"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const uiCSP = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; " +
	"font-src 'self' data:; connect-src 'self'; media-src 'self' blob:; worker-src 'self' blob:; frame-src 'self' blob:; " +
	"manifest-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

// The Windows registry can override Go's table, for example .js as text/plain,
// and nosniff would then stop the UI from loading.
var contentTypes = map[string]string{
	".css": "text/css; charset=utf-8", ".eot": "application/vnd.ms-fontobject", ".gif": "image/gif", ".ico": "image/x-icon", ".jpg": "image/jpeg",
	".js": "text/javascript; charset=utf-8", ".json": "application/json", ".map": "application/json",
	".mjs": "text/javascript; charset=utf-8", ".png": "image/png", ".svg": "image/svg+xml", ".ttf": "font/ttf",
	".wasm": "application/wasm", ".webmanifest": "application/manifest+json", ".webp": "image/webp",
	".woff": "font/woff", ".woff2": "font/woff2",
}

// ui serves the built files, and index.html for every other page address.
func (s *server) ui(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, &apiError{http.StatusMethodNotAllowed, "invalid", "This address can only be opened.", nil})
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	ctype, isFile := contentTypes[strings.ToLower(path.Ext(name))]
	if isFile || strings.HasPrefix(name, "assets/") {
		fi, err := fs.Stat(s.UI, name)
		if err != nil || fi.IsDir() {
			http.Error(w, "not found", http.StatusNotFound) // never index.html in place of a script
			return
		}
		if isFile {
			w.Header().Set("Content-Type", ctype)
		}
		w.Header().Set("Cache-Control", "no-cache")
		if strings.HasPrefix(name, "assets/") { // names contain a content hash
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, s.UI, name)
		return
	}

	if !s.hasSession(r) {
		s.page(w, http.StatusForbidden, page{Title: "Open NewsDesk again",
			Text: "For your security this page only works when NewsDesk opened it. Open NewsDesk from your applications. If it is already open in this browser, the button below is enough."})
		return
	}
	index, err := fs.ReadFile(s.UI, "index.html")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.Log.Error("read UI", "err", err)
		}
		s.page(w, http.StatusInternalServerError, page{Title: "NewsDesk is incomplete", Text: "This copy was built without its user interface. Install NewsDesk again."})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(index)
}

// page is a small standalone HTML page that needs neither the UI nor a session.
type page struct {
	Title, Text, Fix string
	Connect          bool // shown after WordPress, beside a NewsDesk tab that is still open
	Nonce            string
}

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} - NewsDesk</title>
<style nonce="{{.Nonce}}">
:root{color-scheme:light dark}
body{font:16px/1.5 system-ui,sans-serif;margin:0;min-height:100vh;display:grid;place-items:center}
main{max-width:28rem;padding:2rem;text-align:center}
h1{font-size:1.4rem}
.button{display:inline-block;margin-top:1rem;padding:.6rem 1.2rem;border-radius:.5rem;background:#1d4ed8;color:#fff;text-decoration:none}
</style></head>
<body><main><h1>{{.Title}}</h1><p>{{.Text}}</p>{{with .Fix}}<p>{{.}}</p>{{end}}
{{if .Connect}}<p>Return to your NewsDesk tab. You can close this one.</p><p>If you closed NewsDesk, <a href="/">open it here</a>.</p>
{{else}}<a class="button" href="/">Open NewsDesk</a>{{end}}</main>
{{if .Connect}}<script nonce="{{.Nonce}}">history.replaceState(null, "", "/")</script>{{end}}
</body></html>
`))

func (s *server) page(w http.ResponseWriter, status int, p page) {
	p.Nonce = rand.Text()
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+p.Nonce+"'; script-src 'nonce-"+p.Nonce+
		"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	if err := pageTemplate.Execute(w, p); err != nil {
		s.Log.Warn("write page", "err", err)
	}
}
