package api

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

const goodToken = "Zm9vYmFyLXRlc3QtdG9rZW4tMzItYnl0ZXMtYmFzZTY0dXJs"

// testServer is a guarded server with stand-ins for the routes later changes
// add, each counting how often its handler ran.
type testServer struct {
	*server
	calls map[string]*atomic.Int64
}

func newTestServer(t *testing.T, opts Options) *testServer {
	t.Helper()
	if opts.Port == 0 {
		opts.Port = testPort
	}
	ts := &testServer{server: newServer(opts), calls: map[string]*atomic.Int64{}}
	ts.handle("GET /healthz", Public, healthz(opts))
	for _, r := range []struct {
		pattern string
		access  Access
	}{
		{"POST /v1/hooks/{harness}", Public},
		{"GET /v1/state", TokenRequired},
		{"GET /v1/stream", TokenOrQuery},
		{"POST /v1/approvals/{id}/decision", TokenRequired},
		{"POST /v1/agents/{id}/notes", TokenRequired},
		{"PUT /v1/agents/{id}/pause", TokenRequired},
	} {
		n := &atomic.Int64{}
		ts.calls[r.pattern] = n
		ts.handle(r.pattern, r.access, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}"))
		}))
	}
	return ts
}

func (ts *testServer) totalCalls() int64 {
	var n int64
	for _, c := range ts.calls {
		n += c.Load()
	}
	return n
}

func do(h http.Handler, req *http.Request) *http.Response {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Result()
}

// Spec: Host header validation, Origin validation (SEC-03).
func TestGuardHostAndOrigin(t *testing.T) {
	p := strconv.Itoa(testPort)
	other := strconv.Itoa(testPort + 1)
	tests := []struct {
		name    string
		host    string
		origins []string // nil: no Origin header
		want    int
	}{
		{name: "127.0.0.1 with port", host: "127.0.0.1:" + p, want: 200},
		{name: "localhost with port", host: "localhost:" + p, want: 200},
		{name: "host case-insensitive", host: "LocalHost:" + p, want: 200},
		{name: "DNS rebinding", host: "evil.example:" + p, want: 403},
		{name: "rebinding subdomain of localhost", host: "localhost.evil.example:" + p, want: 403},
		{name: "trailing-dot localhost", host: "localhost.:" + p, want: 403},
		{name: "no port", host: "127.0.0.1", want: 403},
		{name: "wrong port", host: "127.0.0.1:" + other, want: 403},
		{name: "IPv6 loopback literal", host: "[::1]:" + p, want: 403},
		{name: "other loopback address", host: "127.0.0.2:" + p, want: 403},
		{name: "empty host", host: "", want: 403},
		{name: "same origin 127.0.0.1", host: "127.0.0.1:" + p, origins: []string{"http://127.0.0.1:" + p}, want: 200},
		{name: "same origin localhost", host: "127.0.0.1:" + p, origins: []string{"http://localhost:" + p}, want: 200},
		{name: "cross-site origin", host: "127.0.0.1:" + p, origins: []string{"https://evil.example"}, want: 403},
		{name: "origin null", host: "127.0.0.1:" + p, origins: []string{"null"}, want: 403},
		{name: "empty origin", host: "127.0.0.1:" + p, origins: []string{""}, want: 403},
		{name: "origin https scheme", host: "127.0.0.1:" + p, origins: []string{"https://127.0.0.1:" + p}, want: 403},
		{name: "origin other port", host: "127.0.0.1:" + p, origins: []string{"http://127.0.0.1:" + other}, want: 403},
		{name: "origin without port", host: "127.0.0.1:" + p, origins: []string{"http://127.0.0.1"}, want: 403},
		{name: "origin trailing slash", host: "127.0.0.1:" + p, origins: []string{"http://127.0.0.1:" + p + "/"}, want: 403},
		{name: "origin upper case", host: "127.0.0.1:" + p, origins: []string{"http://LOCALHOST:" + p}, want: 403},
		{name: "two origins", host: "127.0.0.1:" + p, origins: []string{"http://127.0.0.1:" + p, "https://evil.example"}, want: 403},
	}
	routes := []struct {
		method, path string
		auth         bool
	}{
		{http.MethodGet, "/healthz", false},
		{http.MethodPost, "/v1/hooks/claude-code", false},
		{http.MethodPost, "/v1/approvals/req1/decision", true},
		{http.MethodGet, "/nope", false}, // unknown routes are guarded too
	}
	for _, tt := range tests {
		for _, rt := range routes {
			t.Run(tt.name+"/"+rt.method+" "+rt.path, func(t *testing.T) {
				ts := newTestServer(t, Options{Token: goodToken})
				req := localReq(rt.method, rt.path)
				req.Host = tt.host
				if tt.origins != nil {
					req.Header["Origin"] = tt.origins
				}
				if rt.auth {
					req.Header.Set("Authorization", "Bearer "+goodToken)
				}
				res := do(ts, req)
				want := tt.want
				if want == 200 && rt.path == "/nope" {
					want = 404
				}
				if res.StatusCode != want {
					t.Fatalf("status = %d, want %d", res.StatusCode, want)
				}
				if want == 403 && ts.totalCalls() != 0 {
					t.Errorf("handler ran on a rejected request")
				}
				if want == 403 {
					body, _ := io.ReadAll(res.Body)
					if string(body) != `{"error":"forbidden"}` {
						t.Errorf("body = %s", body)
					}
				}
			})
		}
	}
}

// Spec: Bearer token on mutating routes; Query token for the event stream only (SEC-02, FR-64).
func TestTokenRequired(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string // may carry a query
		auth   []string
		want   int
	}{
		{name: "missing token", method: http.MethodPost, path: "/v1/approvals/r1/decision", want: 401},
		{name: "wrong token", method: http.MethodPost, path: "/v1/approvals/r1/decision", auth: []string{"Bearer nope"}, want: 401},
		{name: "valid token", method: http.MethodPost, path: "/v1/approvals/r1/decision", auth: []string{"Bearer " + goodToken}, want: 200},
		{name: "scheme case-insensitive", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{"bearer " + goodToken}, want: 200},
		{name: "extra spaces before token", method: http.MethodPut, path: "/v1/agents/a1/pause", auth: []string{"Bearer   " + goodToken}, want: 200},
		{name: "token prefix only", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{"Bearer " + goodToken[:10]}, want: 401},
		{name: "token plus suffix", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{"Bearer " + goodToken + "x"}, want: 401},
		{name: "trailing garbage", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{"Bearer " + goodToken + " x"}, want: 401},
		{name: "basic scheme", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{"Basic " + goodToken}, want: 401},
		{name: "raw token without scheme", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{goodToken}, want: 401},
		{name: "empty bearer", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{"Bearer "}, want: 401},
		{name: "two authorization headers", method: http.MethodPost, path: "/v1/agents/a1/notes", auth: []string{"Bearer " + goodToken, "Bearer " + goodToken}, want: 401},
		{name: "query token on POST", method: http.MethodPost, path: "/v1/approvals/r1/decision?token=" + goodToken, want: 401},
		{name: "query token on GET state", method: http.MethodGet, path: "/v1/state?token=" + goodToken, want: 401},
		{name: "header on GET state", method: http.MethodGet, path: "/v1/state", auth: []string{"Bearer " + goodToken}, want: 200},
		{name: "stream with query token", method: http.MethodGet, path: "/v1/stream?token=" + goodToken, want: 200},
		{name: "stream with header", method: http.MethodGet, path: "/v1/stream", auth: []string{"Bearer " + goodToken}, want: 200},
		{name: "stream without token", method: http.MethodGet, path: "/v1/stream", want: 401},
		{name: "stream with wrong query token", method: http.MethodGet, path: "/v1/stream?token=nope", want: 401},
		{name: "stream with two query tokens", method: http.MethodGet, path: "/v1/stream?token=" + goodToken + "&token=" + goodToken, want: 401},
		{name: "stream: bad header wins over good query", method: http.MethodGet, path: "/v1/stream?token=" + goodToken, auth: []string{"Bearer nope"}, want: 401},
		{name: "hooks need no token", method: http.MethodPost, path: "/v1/hooks/claude-code", want: 200},
		{name: "healthz needs no token", method: http.MethodGet, path: "/healthz", want: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts := newTestServer(t, Options{Token: goodToken})
			req := localReq(tt.method, tt.path)
			if tt.auth != nil {
				req.Header["Authorization"] = tt.auth
			}
			res := do(ts, req)
			if res.StatusCode != tt.want {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.want)
			}
			if tt.want != 401 {
				return
			}
			if n := ts.totalCalls(); n != 0 {
				t.Errorf("handler ran %d times on a 401: side effect", n)
			}
			if got := res.Header.Get("WWW-Authenticate"); got != "Bearer" {
				t.Errorf("WWW-Authenticate = %q", got)
			}
			body, _ := io.ReadAll(res.Body)
			if string(body) != `{"error":"unauthorized"}` {
				t.Errorf("body = %s", body)
			}
		})
	}
}

// Spec: Cross-site POST is 403 even with a valid token.
func TestCrossSiteWithValidToken(t *testing.T) {
	ts := newTestServer(t, Options{Token: goodToken})
	req := localReq(http.MethodPost, "/v1/agents/a1/notes")
	req.Header.Set("Authorization", "Bearer "+goodToken)
	req.Header.Set("Origin", "https://evil.example")
	if res := do(ts, req); res.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", res.StatusCode)
	}
	if ts.totalCalls() != 0 {
		t.Error("handler ran")
	}
}

// Spec: Restart changes token. A token from one start fails on the next.
func TestTokenFromPreviousStartRejected(t *testing.T) {
	first := newTestServer(t, Options{Token: "first-start-token"})
	second := newTestServer(t, Options{Token: "second-start-token"})
	for name, tc := range map[string]struct {
		h     http.Handler
		token string
		want  int
	}{
		"first token on first server":  {first, "first-start-token", 200},
		"first token on second server": {second, "first-start-token", 401},
		"second token on second":       {second, "second-start-token", 200},
	} {
		t.Run(name, func(t *testing.T) {
			req := localReq(http.MethodGet, "/v1/state")
			req.Header.Set("Authorization", "Bearer "+tc.token)
			if res := do(tc.h, req); res.StatusCode != tc.want {
				t.Errorf("status = %d, want %d", res.StatusCode, tc.want)
			}
		})
	}
}

func TestEmptyTokenFailsClosed(t *testing.T) {
	ts := newTestServer(t, Options{Token: ""})
	for _, auth := range []string{"", "Bearer ", "Bearer x"} {
		req := localReq(http.MethodGet, "/v1/stream?token=")
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		if res := do(ts, req); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("auth %q: status = %d, want 401", auth, res.StatusCode)
		}
	}
}

func TestPortZeroRejectsEverything(t *testing.T) {
	h := NewHandler(Options{Port: -1})
	for _, host := range []string{"127.0.0.1:0", "localhost:0", "127.0.0.1:", ":"} {
		req := localReq(http.MethodGet, "/healthz")
		req.Host = host
		if res := do(h, req); res.StatusCode != http.StatusForbidden {
			t.Errorf("host %q: status %d, want 403", host, res.StatusCode)
		}
	}
	if g := newGuard(0); g.hostOK("127.0.0.1:0") || g.originOK("http://127.0.0.1:0") {
		t.Error("port 0 guard accepted a request")
	}
}

func TestQueryAccessOnlyForStream(t *testing.T) {
	for _, pattern := range []string{"GET /v1/state", "POST /v1/stream", "GET /v1/stream/x", "GET /v1/export"} {
		t.Run(pattern, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("handle(%q, TokenOrQuery) did not panic", pattern)
				}
			}()
			newServer(Options{Port: testPort}).handle(pattern, TokenOrQuery, http.NotFoundHandler())
		})
	}
	t.Run("unknown access", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("unknown access did not panic")
			}
		}()
		newServer(Options{Port: testPort}).handle("GET /x", Access(99), http.NotFoundHandler())
	})
}

func TestAccessString(t *testing.T) {
	for a, want := range map[Access]string{
		Public: "public", TokenRequired: "token-required",
		TokenOrQuery: "token-required (header or query)", Access(7): "Access(7)",
	} {
		if a.String() != want {
			t.Errorf("%d: %q, want %q", int(a), a.String(), want)
		}
	}
}

// Spec: No CORS. No Access-Control-Allow-* header on any route, any method,
// accepted or rejected, including OPTIONS preflights.
func TestNoCORSHeaders(t *testing.T) {
	ts := newTestServer(t, Options{Token: goodToken})
	paths := []string{"/healthz", "/v1/hooks/claude-code", "/v1/state", "/v1/stream", "/v1/approvals/r1/decision",
		"/v1/agents/a1/notes", "/v1/agents/a1/pause", "/", "/nope"}
	methods := []string{http.MethodOptions, http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete}
	origins := []string{"", "http://127.0.0.1:4777", "https://evil.example", "null"}
	for _, path := range paths {
		for _, m := range methods {
			for _, origin := range origins {
				for _, withToken := range []bool{false, true} {
					req := localReq(m, path)
					if origin != "" {
						req.Header.Set("Origin", origin)
					}
					if m == http.MethodOptions {
						req.Header.Set("Access-Control-Request-Method", http.MethodPost)
						req.Header.Set("Access-Control-Request-Headers", "authorization, content-type")
					}
					if withToken {
						req.Header.Set("Authorization", "Bearer "+goodToken)
					}
					res := do(ts, req)
					for k := range res.Header {
						if strings.HasPrefix(http.CanonicalHeaderKey(k), "Access-Control-") {
							t.Errorf("%s %s origin=%q token=%v: header %s present (status %d)", m, path, origin, withToken, k, res.StatusCode)
						}
					}
				}
			}
		}
	}
	// Ensure the real handler matches the stand-in for the routes it has.
	res := do(NewHandler(Options{Port: testPort}), localReq(http.MethodOptions, "/healthz"))
	for k := range res.Header {
		if strings.HasPrefix(k, "Access-Control-") {
			t.Errorf("NewHandler OPTIONS /healthz: %s", k)
		}
	}
}

// Spec: Server log. Neither the bearer value nor a token query value appears
// in the request log, at any level, accepted or rejected.
func TestRequestLogRedactsCredentials(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ts := newTestServer(t, Options{Token: goodToken, Logger: logger})

	reqs := []func() *http.Request{
		func() *http.Request {
			r := localReq(http.MethodGet, "/v1/stream?token="+goodToken+"&since=5")
			return r
		},
		func() *http.Request {
			r := localReq(http.MethodGet, "/v1/state")
			r.Header.Set("Authorization", "Bearer "+goodToken)
			return r
		},
		func() *http.Request { // rejected: query token on a header-only route
			return localReq(http.MethodPost, "/v1/agents/a1/notes?Token="+goodToken)
		},
		func() *http.Request { // rejected by Origin, with a valid token
			r := localReq(http.MethodPost, "/v1/agents/a1/notes?access_token="+goodToken)
			r.Header.Set("Authorization", "Bearer "+goodToken)
			r.Header.Set("Origin", "https://evil.example")
			return r
		},
		func() *http.Request { // rejected by Host
			r := localReq(http.MethodGet, "/v1/stream?token="+goodToken)
			r.Host = "evil.example:4777"
			return r
		},
		func() *http.Request { // unparseable query still redacted
			return localReq(http.MethodGet, "/v1/stream?token="+goodToken+"%zz")
		},
	}
	for _, mk := range reqs {
		do(ts, mk())
	}
	out := buf.String()
	if strings.Contains(out, goodToken) {
		t.Fatalf("log contains the token:\n%s", out)
	}
	for _, want := range []string{
		"authorization=[redacted]",
		"query=\"since=5&token=[redacted]\"",
		"reason=origin", "origin=https://evil.example",
		"reason=host", "host=evil.example:4777",
		"reason=token",
		"status=401", "status=403", "status=200",
		"level=DEBUG", "level=WARN",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
}

func TestRequestLogDefaultLevelSkipsSuccess(t *testing.T) {
	var buf bytes.Buffer
	ts := newTestServer(t, Options{Token: goodToken, Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	do(ts, localReq(http.MethodGet, "/healthz"))
	if buf.Len() != 0 {
		t.Errorf("Info-level logger recorded a successful request: %s", buf.String())
	}
	do(ts, localReq(http.MethodGet, "/v1/state"))
	if !strings.Contains(buf.String(), "request rejected") {
		t.Errorf("rejection not logged: %q", buf.String())
	}
}

func TestRedactQuery(t *testing.T) {
	tests := map[string]string{
		"":                         "",
		"since=5":                  "since=5",
		"token=abc":                "token=[redacted]",
		"TOKEN=abc&x=1":            "TOKEN=[redacted]&x=1",
		"token=a&token=b":          "token=[redacted]&token=[redacted]",
		"access_token=abc":         "access_token=[redacted]",
		"token=abc%zz":             "[redacted]",
		"x=%41&token=abc;y=1":      "[redacted]",
		"session=s1&content=1":     "content=1&session=s1",
		"tokenish=keep&token=drop": "token=[redacted]&tokenish=keep",
	}
	for in, want := range tests {
		if got := redactQuery(in); got != want {
			t.Errorf("redactQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSanitize(t *testing.T) {
	long := strings.Repeat("a", maxLoggedHeader+10)
	tests := map[string]string{
		"/v1/state":                  "/v1/state",
		"evil.example:4777":          "evil.example:4777",
		"/x\nlevel=ERROR msg=forged": `/x\nlevel=ERROR msg=forged`,
		"a\rb\tc\x00d\x1b[31m":       `a\rb\tc\x00d\x1b[31m`,
		`q"uote\back`:                `q\"uote\\back`,
		"caf\u00e9 \u202e":           `caf\u00e9 \u202e`,
		"\xff\xfe":                   `\xff\xfe`,
		long:                         strings.Repeat("a", maxLoggedHeader) + "...",
	}
	for in, want := range tests {
		if got := sanitize(in); got != want {
			t.Errorf("sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

// The recorder must not break streaming: Flush and ResponseController work
// through it, and a handler that never writes logs 200.
func TestRecorderStreaming(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	s := newServer(Options{Port: testPort, Token: goodToken, Logger: logger})
	s.handle("GET /v1/stream", TokenOrQuery, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("ResponseController.Flush: %v", err)
		}
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte(": ping\n\n"))
	}))
	s.handle("GET /silent", Public, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, localReq(http.MethodGet, "/v1/stream?token="+goodToken))
	if !rec.Flushed || rec.Body.String() != ": ping\n\n" {
		t.Errorf("flushed=%v body=%q", rec.Flushed, rec.Body.String())
	}
	do(s, localReq(http.MethodGet, "/silent"))
	if strings.Count(buf.String(), "status=200") != 2 {
		t.Errorf("log:\n%s", buf.String())
	}
	if strings.Contains(buf.String(), goodToken) {
		t.Error("token logged")
	}

	// A writer without Flush is tolerated.
	r := &recorder{ResponseWriter: noFlush{httptest.NewRecorder()}}
	r.Flush()
	r.WriteHeader(204)
	r.WriteHeader(500)
	if r.status != 204 {
		t.Errorf("status = %d, want first WriteHeader to win", r.status)
	}
}

type noFlush struct{ w http.ResponseWriter }

func (n noFlush) Header() http.Header         { return n.w.Header() }
func (n noFlush) Write(b []byte) (int, error) { return n.w.Write(b) }
func (n noFlush) WriteHeader(code int)        { n.w.WriteHeader(code) }

// End to end over a real loopback socket: the Go client's Host header and a
// forged one, as curl or a rebinding browser would send them.
func TestGuardOverLoopbackSocket(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := httptest.NewUnstartedServer(nil)
	_ = srv.Listener.Close()
	srv.Listener = ln
	ts := newTestServer(t, Options{Port: port, Token: goodToken})
	srv.Config.Handler = ts
	srv.Start()
	t.Cleanup(srv.Close)
	base := "http://127.0.0.1:" + strconv.Itoa(port)

	tests := []struct {
		name, method, path, host, origin, auth string
		want                                   int
	}{
		{name: "healthz", method: http.MethodGet, path: "/healthz", want: 200},
		{name: "healthz via localhost host", method: http.MethodGet, path: "/healthz", host: "localhost:" + strconv.Itoa(port), want: 200},
		{name: "rebinding host", method: http.MethodGet, path: "/healthz", host: "evil.example:" + strconv.Itoa(port), want: 403},
		{name: "cross-site origin", method: http.MethodPost, path: "/v1/agents/a1/notes", origin: "https://evil.example", auth: "Bearer " + goodToken, want: 403},
		{name: "mutating without token", method: http.MethodPost, path: "/v1/approvals/r1/decision", want: 401},
		{name: "mutating with token", method: http.MethodPost, path: "/v1/approvals/r1/decision", auth: "Bearer " + goodToken, want: 200},
		{name: "hook without token", method: http.MethodPost, path: "/v1/hooks/claude-code", want: 200},
		{name: "stream with query token", method: http.MethodGet, path: "/v1/stream?token=" + goodToken, want: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest(tt.method, base+tt.path, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			if tt.host != "" {
				req.Host = tt.host
			}
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			if tt.auth != "" {
				req.Header.Set("Authorization", tt.auth)
			}
			res, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", res.StatusCode, tt.want)
			}
		})
	}
}
