package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/web"
)

const testPort = 4777

// localReq builds a request with a valid loopback Host for testPort.
func localReq(method, path string) *http.Request {
	return httptest.NewRequest(method, "http://127.0.0.1:4777"+path, nil)
}

func TestHealthz(t *testing.T) {
	h := NewHandler(Options{Version: "1.2.3", PID: 4242, Port: testPort, Token: "tok"})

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
			req := localReq(tt.method, tt.path)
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
	h := NewHandler(Options{Version: "1.2.3", PID: 4242, Port: testPort, Token: "tok"})
	const wantCSP = "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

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
			h.ServeHTTP(rec, localReq(tt.method, tt.path))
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
		h.ServeHTTP(rec, localReq(method, "/healthz"))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%s /healthz = %d %q, want 200 application/json", method, rec.Code, rec.Header().Get("Content-Type"))
		}
		if method == http.MethodGet && rec.Body.String() != `{"ok":true,"version":"1.2.3","pid":4242}` {
			t.Errorf("GET /healthz body = %s", rec.Body.String())
		}
	}
}

func TestNewHandlerRoutes(t *testing.T) {
	s, ok := NewHandler(Options{Port: testPort}).(*server)
	if !ok {
		t.Fatal("NewHandler does not return the guarded server")
	}
	want := []route{
		{pattern: "GET /healthz", access: Public},
		{pattern: "POST /v1/hooks/{harness}", access: Public},
		{pattern: "POST /v1/agents/{id}/notes", access: TokenRequired},
		{pattern: "DELETE /v1/agents/{id}/notes/{note_id}", access: TokenRequired},
		{pattern: "PUT /v1/agents/{id}/pause", access: TokenRequired},
		{pattern: "DELETE /v1/agents/{id}/pause", access: TokenRequired},
		{pattern: "/", access: Public},
		{pattern: "GET /v1/state", access: TokenRequired},
		{pattern: "GET /v1/stream", access: TokenOrQuery},
		{pattern: "GET /v1/sessions", access: TokenRequired},
		{pattern: "GET /v1/export", access: TokenRequired},
		{pattern: "POST /v1/approvals/{id}/decision", access: TokenRequired},
	}
	if len(s.routes) != len(want) {
		t.Fatalf("routes = %+v, want %+v", s.routes, want)
	}
	for i := range want {
		if s.routes[i] != want[i] {
			t.Errorf("route %d = %+v, want %+v", i, s.routes[i], want[i])
		}
	}
}

// SEC-08: a guard rejection on a dashboard path carries the same security
// headers as a served page (internal/web.SetHeaders), and never the page.
func TestGuardRejectionCarriesDashboardHeaders(t *testing.T) {
	h := NewHandler(Options{Version: "1.2.3", PID: 4242, Port: testPort, Token: "tok"})
	ts := newTestServer(t, Options{Token: "tok"})
	tests := []struct {
		name   string
		h      http.Handler
		method string
		path   string
		host   string
		origin string
		want   int
	}{
		{name: "rebinding GET /", h: h, method: http.MethodGet, path: "/", host: "evil.example:4777", want: 403},
		{name: "rebinding GET asset", h: h, method: http.MethodGet, path: "/assets/app.js", host: "evil.example:4777", want: 403},
		{name: "cross-site POST /", h: h, method: http.MethodPost, path: "/", origin: "https://evil.example", want: 403},
		{name: "Origin null on /index.html", h: h, method: http.MethodGet, path: "/index.html", origin: "null", want: 403},
		{name: "cross-site /healthz", h: h, method: http.MethodGet, path: "/healthz", origin: "https://evil.example", want: 403},
		{name: "401 on a token route", h: ts, method: http.MethodGet, path: "/v1/state", want: 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := localReq(tt.method, tt.path)
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			res := do(tt.h, req)
			if res.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.want)
			}
			want := http.Header{}
			web.SetHeaders(want)
			for k := range want {
				if got := res.Header.Values(k); len(got) != 1 || got[0] != want.Get(k) {
					t.Errorf("%s = %q, want exactly [%q]", k, got, want.Get(k))
				}
			}
			if ct := res.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			body, _ := io.ReadAll(res.Body)
			if strings.Contains(string(body), "<") {
				t.Errorf("rejection served page content: %s", body)
			}
		})
	}
	// The served page and the rejection use the same CSP value.
	served := do(h, localReq(http.MethodGet, "/"))
	if served.Header.Get("Content-Security-Policy") != web.CSP {
		t.Errorf("served CSP %q", served.Header.Get("Content-Security-Policy"))
	}
}
