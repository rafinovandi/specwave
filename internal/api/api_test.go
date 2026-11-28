package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthz(t *testing.T) {
	h := NewHandler(Options{Version: "1.2.3", PID: 4242})

	tests := []struct {
		name       string
		method     string
		path       string
		header     map[string]string
		wantStatus int
		wantBody   bool
	}{
		{name: "GET without credentials", method: http.MethodGet, path: "/healthz", wantStatus: http.StatusOK, wantBody: true},
		{name: "GET with unrelated auth header", method: http.MethodGet, path: "/healthz",
			header: map[string]string{"Authorization": "Bearer wrong"}, wantStatus: http.StatusOK, wantBody: true},
		{name: "HEAD", method: http.MethodHead, path: "/healthz", wantStatus: http.StatusOK},
		{name: "POST not allowed", method: http.MethodPost, path: "/healthz", wantStatus: http.StatusMethodNotAllowed},
		{name: "unknown path", method: http.MethodGet, path: "/nope", wantStatus: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			for k, v := range tt.header {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			res := rec.Result()
			defer res.Body.Close()

			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if !tt.wantBody {
				return
			}
			if ct := res.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			raw, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			const want = `{"ok":true,"version":"1.2.3","pid":4242}`
			if string(raw) != want {
				t.Errorf("body = %s, want %s", raw, want)
			}
			var got map[string]any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("body is not a JSON object: %v", err)
			}
			if len(got) != 3 {
				t.Errorf("body has %d fields, want exactly ok, version, pid", len(got))
			}
		})
	}
}

// The dashboard is served at / with the CSP (SEC-08) and does not shadow
// /healthz, which keeps its JSON body. Requests to dashboard paths with
// other methods are answered by the web handler, not the mux, so the 405
// carries the same security headers.
func TestDashboardRoute(t *testing.T) {
	h := NewHandler(Options{Version: "1.2.3", PID: 4242})
	const wantCSP = "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'"

	tests := []struct {
		method, path string
		wantStatus   int
		wantType     string
	}{
		{http.MethodGet, "/", http.StatusOK, "text/html; charset=utf-8"},
		{http.MethodHead, "/", http.StatusOK, "text/html; charset=utf-8"},
		{http.MethodGet, "/nope", http.StatusNotFound, "text/plain; charset=utf-8"},
		{http.MethodPost, "/", http.StatusMethodNotAllowed, "text/plain; charset=utf-8"},
		{http.MethodOptions, "/", http.StatusMethodNotAllowed, "text/plain; charset=utf-8"},
		{http.MethodPut, "/assets/x.js", http.StatusMethodNotAllowed, "text/plain; charset=utf-8"},
		{http.MethodDelete, "/index.html", http.StatusMethodNotAllowed, "text/plain; charset=utf-8"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
			res := rec.Result()
			defer res.Body.Close()
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if got := res.Header.Values("Content-Security-Policy"); len(got) != 1 || got[0] != wantCSP {
				t.Errorf("Content-Security-Policy = %q, want exactly [%q]", got, wantCSP)
			}
			if got := res.Header.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			if got := res.Header.Get("Referrer-Policy"); got != "no-referrer" {
				t.Errorf("Referrer-Policy = %q, want no-referrer", got)
			}
			if got := res.Header.Get("Content-Type"); got != tt.wantType {
				t.Errorf("Content-Type = %q, want %q", got, tt.wantType)
			}
			if tt.wantStatus == http.StatusMethodNotAllowed && res.Header.Get("Allow") != "GET, HEAD" {
				t.Errorf("Allow = %q, want GET, HEAD", res.Header.Get("Allow"))
			}
		})
	}

	// /healthz is more specific than / and still answers with its JSON body.
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/healthz", nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s /healthz = %d %q, want 200 application/json", method, rec.Code, rec.Header().Get("Content-Type"))
		}
		if method == http.MethodGet && rec.Body.String() != `{"ok":true,"version":"1.2.3","pid":4242}` {
			t.Errorf("GET /healthz body = %s", rec.Body.String())
		}
	}
}
