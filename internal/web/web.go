package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// bundle holds bundle/placeholder (committed) and, after a web build,
// bundle/dist (a git-ignored copy of web/dist made by
// web/scripts/stage-embed.mjs). go:embed cannot reach ../../web/dist.
//
//go:embed all:bundle
var bundle embed.FS

const (
	distDir        = "bundle/dist"
	placeholderDir = "bundle/placeholder"
	// The export page (add-html-export): bundle/export/dist/export.html is
	// written by web/scripts/build-export.mjs (git-ignored);
	// bundle/export/placeholder/export.html is committed.
	exportBuilt       = "bundle/export/dist/export.html"
	exportPlaceholder = "bundle/export/placeholder/export.html"
)

// CSP is the Content-Security-Policy every dashboard response carries
// (SEC-08, ARCHITECTURE §11). frame-ancestors is honoured only in a header,
// so it is here and not in the export page's meta policy (ADR-061).
const CSP = "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

// Assets returns the embedded dashboard files: the built UI when one was
// staged into the binary, otherwise the placeholder page. built reports which.
func Assets() (fsys fs.FS, built bool) {
	if sub, err := fs.Sub(bundle, distDir); err == nil {
		if _, err := fs.Stat(sub, "index.html"); err == nil {
			return sub, true
		}
	}
	sub, err := fs.Sub(bundle, placeholderDir)
	if err != nil {
		panic("web: placeholder bundle missing: " + err.Error()) // committed file; cannot happen in a valid build
	}
	return sub, false
}

// ExportTemplate returns the export page template (FR-70, ADR-061): the
// dashboard bundle with its one script and its styles inline and a
// Content-Security-Policy meta tag that allows that script by hash. It
// holds internal/export.DataMarker once, where the events go. Without a
// web build it is the committed placeholder, a script-free page that says
// the events are in the .events.jsonl file; built reports which.
func ExportTemplate() (tmpl []byte, built bool) {
	if b, err := bundle.ReadFile(exportBuilt); err == nil {
		return b, true
	}
	b, err := bundle.ReadFile(exportPlaceholder)
	if err != nil {
		panic("web: export placeholder missing: " + err.Error()) // committed file; cannot happen in a valid build
	}
	return b, false
}

// Handler serves the embedded dashboard. See NewHandler.
func Handler() http.Handler {
	fsys, _ := Assets()
	return NewHandler(fsys)
}

// NewHandler serves the files in fsys: "/" maps to index.html, any other
// path to the file of that name. Directories are never listed. Every
// response, including 404s, carries the CSP, nosniff, and no-referrer
// headers. Hashed files under assets/ are cached as immutable; everything
// else is revalidated by ETag.
func NewHandler(fsys fs.FS) http.Handler {
	return &handler{fsys: fsys, etags: etags(fsys)}
}

type handler struct {
	fsys  fs.FS
	etags map[string]string
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	SetHeaders(w.Header())
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	etag, ok := h.etags[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	body, err := fs.ReadFile(h.fsys, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", contentType(name))
	hd.Set("ETag", etag)
	if strings.HasPrefix(name, "assets/") {
		hd.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		hd.Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
}

// SetHeaders sets the dashboard's security headers (SEC-08, ARCHITECTURE §11).
func SetHeaders(h http.Header) {
	h.Set("Content-Security-Policy", CSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
}

// etags hashes every regular file once, so only files that exist are served
// and conditional requests get 304s.
func etags(fsys fs.FS) map[string]string {
	out := map[string]string{}
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		f, err := fsys.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		sum := sha256.New()
		if _, err := io.Copy(sum, f); err != nil {
			return nil
		}
		out[p] = `"` + hex.EncodeToString(sum.Sum(nil)[:12]) + `"`
		return nil
	})
	return out
}

// contentType is a fixed table so responses do not depend on the host's
// MIME database; nosniff makes the declared type binding.
func contentType(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".woff2":
		return "font/woff2"
	case ".json":
		return "application/json"
	case ".txt", ".md":
		return "text/plain; charset=utf-8"
	case ".png":
		return "image/png"
	case ".ico":
		return "image/x-icon"
	case ".webmanifest":
		return "application/manifest+json"
	default:
		return "application/octet-stream"
	}
}
