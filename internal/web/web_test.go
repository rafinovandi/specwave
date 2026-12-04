package web

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// wantCSP is spelled out here, not taken from CSP, so a change to the
// constant fails this test (dashboard-shell: Content Security Policy).
const wantCSP = "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

var testFS = fstest.MapFS{
	"index.html":                 {Data: []byte("<!doctype html><title>t</title>")},
	"assets/index-abc123.js":     {Data: []byte("console.log(1)")},
	"assets/style-abc123.css":    {Data: []byte("body{}")},
	"assets/mark-abc123.svg":     {Data: []byte("<svg/>")},
	"fonts/inter.woff2":          {Data: []byte("wOF2")},
	"fonts/OFL-Inter.txt":        {Data: []byte("licence")},
	"assets/nested/deep/file.js": {Data: []byte("1")},
}

func get(t *testing.T, h http.Handler, method, target string, hdr map[string]string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result()
}

func assertSecurityHeaders(t *testing.T, res *http.Response) {
	t.Helper()
	if got := res.Header.Values("Content-Security-Policy"); len(got) != 1 || got[0] != wantCSP {
		t.Errorf("Content-Security-Policy = %q, want exactly [%q]", got, wantCSP)
	}
	if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := res.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want none (SEC-03)", got)
	}
}

func TestCSPConstant(t *testing.T) {
	if CSP != wantCSP {
		t.Fatalf("CSP = %q, want %q", CSP, wantCSP)
	}
}

// dashboard-shell: Dashboard cannot be framed. Every response, an unknown
// path and a refused method included, says no page may embed the dashboard.
func TestCSPForbidsFraming(t *testing.T) {
	h := NewHandler(testFS)
	for _, tt := range []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/assets/index-abc123.js"},
		{http.MethodGet, "/nope"},
		{http.MethodPost, "/"},
	} {
		res := get(t, h, tt.method, tt.path, nil)
		res.Body.Close()
		got := res.Header.Values("Content-Security-Policy")
		if len(got) != 1 || !strings.HasSuffix(got[0], "; frame-ancestors 'none'") {
			t.Errorf("%s %s: Content-Security-Policy = %q, want it to end with frame-ancestors 'none'", tt.method, tt.path, got)
		}
		if res.Header.Get("X-Frame-Options") != "" {
			t.Errorf("%s %s: X-Frame-Options set; frame-ancestors is the one rule", tt.method, tt.path)
		}
	}
}

// Task 4.2: exact CSP on / and on an asset, plus nosniff and Referrer-Policy.
func TestHandlerServesFilesWithHeaders(t *testing.T) {
	h := NewHandler(testFS)
	tests := []struct {
		path, wantType, wantBody, wantCache string
	}{
		{"/", "text/html; charset=utf-8", "<!doctype html><title>t</title>", "no-cache"},
		{"/index.html", "text/html; charset=utf-8", "<!doctype html><title>t</title>", "no-cache"},
		{"/assets/index-abc123.js", "text/javascript; charset=utf-8", "console.log(1)", "public, max-age=31536000, immutable"},
		{"/assets/style-abc123.css", "text/css; charset=utf-8", "body{}", "public, max-age=31536000, immutable"},
		{"/assets/mark-abc123.svg", "image/svg+xml", "<svg/>", "public, max-age=31536000, immutable"},
		{"/fonts/inter.woff2", "font/woff2", "wOF2", "no-cache"},
		{"/fonts/OFL-Inter.txt", "text/plain; charset=utf-8", "licence", "no-cache"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			res := get(t, h, http.MethodGet, tt.path, nil)
			defer res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", res.StatusCode)
			}
			assertSecurityHeaders(t, res)
			if got := res.Header.Get("Content-Type"); got != tt.wantType {
				t.Errorf("Content-Type = %q, want %q", got, tt.wantType)
			}
			if got := res.Header.Get("Cache-Control"); got != tt.wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, tt.wantCache)
			}
			body, _ := io.ReadAll(res.Body)
			if string(body) != tt.wantBody {
				t.Errorf("body = %q, want %q", body, tt.wantBody)
			}
		})
	}
}

func TestHandlerRejects(t *testing.T) {
	h := NewHandler(testFS)
	tests := []struct {
		name, method, path string
		want               int
	}{
		{"missing file", http.MethodGet, "/nope.js", http.StatusNotFound},
		{"directory is not listed", http.MethodGet, "/assets/", http.StatusNotFound},
		{"directory without slash", http.MethodGet, "/assets", http.StatusNotFound},
		{"nested directory", http.MethodGet, "/assets/nested", http.StatusNotFound},
		{"parent traversal", http.MethodGet, "/../web.go", http.StatusNotFound},
		{"encoded traversal", http.MethodGet, "/assets/..%2f..%2fweb.go", http.StatusNotFound},
		{"POST", http.MethodPost, "/", http.StatusMethodNotAllowed},
		{"DELETE asset", http.MethodDelete, "/assets/index-abc123.js", http.StatusMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := get(t, h, tt.method, tt.path, nil)
			defer res.Body.Close()
			if res.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.want)
			}
			assertSecurityHeaders(t, res)
			if tt.want == http.StatusMethodNotAllowed && res.Header.Get("Allow") != "GET, HEAD" {
				t.Errorf("Allow = %q, want GET, HEAD", res.Header.Get("Allow"))
			}
		})
	}
}

func TestHandlerHeadAndConditional(t *testing.T) {
	h := NewHandler(testFS)

	head := get(t, h, http.MethodHead, "/", nil)
	defer head.Body.Close()
	if head.StatusCode != http.StatusOK {
		t.Fatalf("HEAD status = %d", head.StatusCode)
	}
	assertSecurityHeaders(t, head)
	if b, _ := io.ReadAll(head.Body); len(b) != 0 {
		t.Errorf("HEAD body has %d bytes, want 0", len(b))
	}
	etag := head.Header.Get("ETag")
	if !strings.HasPrefix(etag, `"`) || len(etag) < 10 {
		t.Fatalf("ETag = %q, want a quoted hash", etag)
	}

	res := get(t, h, http.MethodGet, "/", map[string]string{"If-None-Match": etag})
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotModified {
		t.Fatalf("conditional GET status = %d, want 304", res.StatusCode)
	}
	assertSecurityHeaders(t, res)
}

// The embedded bundle (placeholder on a clean checkout, the real UI after
// pnpm --dir web build) is served at / with the exact CSP, and so is an
// asset referenced by its index.html.
func TestEmbeddedBundle(t *testing.T) {
	fsys, built := Assets()
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		t.Fatalf("embedded index.html: %v", err)
	}
	t.Logf("built UI embedded: %v", built)

	h := Handler()
	res := get(t, h, http.MethodGet, "/", nil)
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d", res.StatusCode)
	}
	assertSecurityHeaders(t, res)
	body, _ := io.ReadAll(res.Body)
	if string(body) != string(index) {
		t.Errorf("GET / did not return the embedded index.html")
	}

	asset := firstAsset(t, fsys, built)
	res2 := get(t, h, http.MethodGet, "/"+asset, nil)
	defer res2.Body.Close()
	if res2.StatusCode != http.StatusOK {
		t.Fatalf("GET /%s status = %d", asset, res2.StatusCode)
	}
	assertSecurityHeaders(t, res2)

	// The page must not need anything the CSP forbids.
	html := strings.ToLower(string(index))
	for _, bad := range []string{"<style", " onload=", " onclick=", " style=", "javascript:", "fonts.googleapis", "http://", "https://"} {
		if strings.Contains(html, bad) {
			t.Errorf("embedded index.html contains %q", bad)
		}
	}
}

func firstAsset(t *testing.T, fsys fs.FS, built bool) string {
	t.Helper()
	if !built {
		return "placeholder.css"
	}
	entries, err := fs.ReadDir(fsys, "assets")
	if err != nil || len(entries) == 0 {
		t.Fatalf("built bundle has no assets/: %v", err)
	}
	return "assets/" + entries[0].Name()
}

func TestPlaceholderAlwaysEmbedded(t *testing.T) {
	sub, err := fs.Sub(bundle, placeholderDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "placeholder.css"} {
		if _, err := fs.Stat(sub, name); err != nil {
			t.Errorf("placeholder %s: %v", name, err)
		}
	}
}

func TestContentTypeFallback(t *testing.T) {
	if got := contentType("x.unknown"); got != "application/octet-stream" {
		t.Errorf("contentType(unknown) = %q", got)
	}
}
