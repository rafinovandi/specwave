package forward

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReadLimited(t *testing.T) {
	tests := []struct {
		name    string
		size    int
		wantErr error
	}{
		{name: "empty", size: 0},
		{name: "small", size: 10},
		{name: "exactly the limit", size: MaxBytes},
		{name: "one byte over", size: MaxBytes + 1, wantErr: ErrTooLarge},
		{name: "2 MiB", size: 2 << 20, wantErr: ErrTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := bytes.Repeat([]byte("a"), tt.size)
			got, err := ReadLimited(bytes.NewReader(in), MaxBytes)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if got != nil {
					t.Errorf("got %d bytes with an error, want none", len(got))
				}
				return
			}
			if !bytes.Equal(got, in) {
				t.Errorf("got %d bytes, want %d", len(got), len(in))
			}
		})
	}
}

func TestReadLimitedStopsAtLimitPlusOne(t *testing.T) {
	r := &countingReader{r: strings.NewReader(strings.Repeat("x", 100))}
	if _, err := ReadLimited(r, 10); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v, want ErrTooLarge", err)
	}
	if r.n != 11 {
		t.Errorf("read %d bytes, want 11", r.n)
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func TestClassify(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantPrint bool
		wantErr   bool
	}{
		{name: "empty", body: ""},
		{name: "JSON whitespace only", body: " \t\r\n"},
		{name: "empty object", body: "{}", wantPrint: true},
		{name: "object with trailing newline", body: "{}\n", wantPrint: true},
		{name: "object with leading whitespace", body: "\n  {\"a\":1}", wantPrint: true},
		{name: "additionalContext", body: `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"Note from the user, sent through Specwave:\nhi"}}`, wantPrint: true},
		{name: "decision object", body: `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`, wantPrint: true},
		{name: "plain text", body: "ok", wantErr: true},
		{name: "html error page", body: "<html>502</html>", wantErr: true},
		{name: "array", body: "[]", wantErr: true},
		{name: "string", body: `"{}"`, wantErr: true},
		{name: "number", body: "1", wantErr: true},
		{name: "null", body: "null", wantErr: true},
		{name: "two objects", body: "{}{}", wantErr: true},
		{name: "object then text", body: "{} ok", wantErr: true},
		{name: "truncated object", body: `{"a":`, wantErr: true},
		{name: "non-JSON whitespace before object", body: "\u00a0{}", wantErr: true},
		{name: "byte order mark", body: "\ufeff{}", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Classify([]byte(tt.body))
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.wantPrint {
				t.Errorf("print = %v, want %v", got, tt.wantPrint)
			}
			if err != nil && got {
				t.Error("print must be false with an error")
			}
		})
	}
}

// loopbackServer serves h on 127.0.0.1 and returns its port.
func loopbackServer(t *testing.T, h http.Handler) int {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	p, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPostSendsPayloadUnchanged(t *testing.T) {
	payload := []byte("{\"hook_event_name\":\"PreToolUse\",\"x\":\"\\u00e9\xc3\xa9\"}\n")
	var gotBody []byte
	var gotReq *http.Request
	port := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReq = r
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"ok":1}`))
	}))
	body, err := Post(context.Background(), Request{Port: port, Path: "/v1/hooks/h", Payload: payload, UserAgent: "ua/1"})
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"ok":1}` {
		t.Errorf("body = %q", body)
	}
	if !bytes.Equal(gotBody, payload) {
		t.Errorf("server got %q, want %q", gotBody, payload)
	}
	if gotReq.Method != http.MethodPost || gotReq.URL.Path != "/v1/hooks/h" {
		t.Errorf("request = %s %s", gotReq.Method, gotReq.URL.Path)
	}
	if want := "127.0.0.1:" + strconv.Itoa(port); gotReq.Host != want {
		t.Errorf("Host = %q, want %q", gotReq.Host, want)
	}
	if ct := gotReq.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if ua := gotReq.Header.Get("User-Agent"); ua != "ua/1" {
		t.Errorf("User-Agent = %q", ua)
	}
}

func TestPostFailures(t *testing.T) {
	big := bytes.Repeat([]byte(" "), MaxBytes+1)
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "status 500", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("{}"))
		}},
		{name: "status 404", handler: func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }},
		{name: "redirect is not followed", handler: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://127.0.0.1:1/elsewhere", http.StatusTemporaryRedirect)
		}},
		{name: "body over 1 MiB", handler: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(big) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port := loopbackServer(t, tt.handler)
			body, err := Post(context.Background(), Request{Port: port, Path: "/p", Payload: []byte("{}")})
			if err == nil {
				t.Fatalf("want an error, got body %q", body)
			}
			if body != nil {
				t.Errorf("body = %q with an error, want nil", body)
			}
		})
	}
}

func TestPostDeadline(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	port := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Post(ctx, Request{Port: port, Path: "/p"}); err == nil {
		t.Fatal("want a deadline error")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("Post returned after %s, want about 100ms", d)
	}
}

func TestPostRejectsBadInput(t *testing.T) {
	for _, req := range []Request{
		{Port: 0, Path: "/p"},
		{Port: -1, Path: "/p"},
		{Port: 65536, Path: "/p"},
		{Port: 80, Path: ""},
		{Port: 80, Path: "p"},
		{Port: 80, Path: "@evil.example/p"},
	} {
		if _, err := Post(context.Background(), req); err == nil {
			t.Errorf("Post(%+v) succeeded, want an error", req)
		}
	}
}

func TestPostRefusedConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	if _, err := Post(context.Background(), Request{Port: port, Path: "/p"}); err == nil {
		t.Fatal("want a connection error")
	}
}

func TestDialLoopbackOnly(t *testing.T) {
	for _, addr := range []string{"10.0.0.1:80", "[::1]:80", "localhost:80", "example.com:80", "nonsense"} {
		if c, err := dialLoopback(context.Background(), "tcp", addr); err == nil {
			_ = c.Close()
			t.Errorf("dialLoopback(%q) succeeded, want refused", addr)
		}
	}
}

// FR-14 (ADR-033): the harness version goes out as HarnessVersionHeader only
// when it is digits and dots; anything else is not sent, and never breaks
// the request.
func TestPostHarnessVersionHeader(t *testing.T) {
	tests := []struct{ version, want string }{
		{"2.1.332", "2.1.332"},
		{"", ""},
		{"2.1.332\r\nX-Evil: 1", ""},
		{"latest", ""},
		{strings.Repeat("1", 64), strings.Repeat("1", 64)},                   // exactly the limit: sent
		{"2.1." + strings.Repeat("3", 60), "2.1." + strings.Repeat("3", 60)}, // 64 bytes, dotted: sent
		{strings.Repeat("1", 65), ""},
	}
	for _, tt := range tests {
		var got string
		var present bool
		port := loopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, present = r.Header[HarnessVersionHeader]
			got = r.Header.Get(HarnessVersionHeader)
			_, _ = w.Write([]byte(`{}`))
		}))
		if _, err := Post(context.Background(), Request{Port: port, Path: "/v1/hooks/h", Payload: []byte(`{}`), HarnessVersion: tt.version}); err != nil {
			t.Fatalf("%q: %v", tt.version, err)
		}
		if got != tt.want || present != (tt.want != "") {
			t.Errorf("version %q: header %q (present %v), want %q", tt.version, got, present, tt.want)
		}
	}
	if HarnessVersionHeader != "X-Specwave-Harness-Version" {
		t.Errorf("HarnessVersionHeader = %q", HarnessVersionHeader)
	}
}
