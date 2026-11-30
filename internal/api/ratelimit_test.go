package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// syncBuf is a log sink safe for the summary timer goroutine.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func waitLog(t *testing.T, buf *syncBuf, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(buf.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("log never contained %q:\n%s", want, buf.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func rebinding() *http.Request {
	r := localReq(http.MethodGet, "/healthz")
	r.Host = "evil.example:4777"
	return r
}

// Rejection records are capped per window; the rest become one summary.
func TestRejectionLogRateLimited(t *testing.T) {
	buf := &syncBuf{}
	logger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ts := newTestServer(t, Options{Token: goodToken, Logger: logger})
	ts.rejects.limit, ts.rejects.window = 3, 100*time.Millisecond

	for i := 0; i < 10; i++ {
		if res := do(ts, rebinding()); res.StatusCode != http.StatusForbidden {
			t.Fatalf("status %d", res.StatusCode)
		}
	}
	// Successful requests are not limited.
	for i := 0; i < 10; i++ {
		do(ts, localReq(http.MethodGet, "/healthz"))
	}
	waitLog(t, buf, "dropped=7")
	out := buf.String()
	if n := strings.Count(out, `msg="request rejected"`); n != 3 {
		t.Errorf("%d rejection records in the window, want 3:\n%s", n, out)
	}
	if n := strings.Count(out, `msg="request rejections not logged"`); n != 1 {
		t.Errorf("%d summaries, want 1:\n%s", n, out)
	}
	if !strings.Contains(out, "window=100ms") {
		t.Errorf("summary lacks the window:\n%s", out)
	}
	if n := strings.Count(out, `msg=request `); n != 10 {
		t.Errorf("%d success records, want 10", n)
	}

	// A new window logs again.
	time.Sleep(110 * time.Millisecond)
	do(ts, rebinding())
	if n := strings.Count(buf.String(), `msg="request rejected"`); n != 4 {
		t.Errorf("after the window: %d rejection records, want 4", n)
	}
}

func TestRejectLimiterNoDropsNoSummary(t *testing.T) {
	var calls int
	l := newRejectLimiter(2, time.Hour, func(int, time.Duration) { calls++ })
	now := time.Now()
	// Two separate calls: allow consumes a slot each time.
	first, second := l.allow(now), l.allow(now)
	if !first || !second {
		t.Fatal("first two not allowed")
	}
	l.flush()
	if calls != 0 {
		t.Error("summary written with nothing dropped")
	}
	if l.allow(now) {
		t.Error("third allowed within the window")
	}
	l.pending.Stop()
	l.flush()
	if calls != 1 {
		t.Errorf("summary calls = %d", calls)
	}
}

// Path, query, Host, and Origin cannot split or forge a record.
func TestRequestLogSanitizesClientValues(t *testing.T) {
	buf := &syncBuf{}
	logger := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ts := newTestServer(t, Options{Token: goodToken, Logger: logger})

	long := strings.Repeat("p", 4000)
	reqs := []*http.Request{
		localReq(http.MethodGet, "/v1/state%0alevel=ERROR%20msg=forged"),
		localReq(http.MethodGet, "/v1/state/"+long),
		localReq(http.MethodGet, "/v1/stream?x=%0d%0aforged&token="+goodToken),
	}
	o := localReq(http.MethodPost, "/v1/agents/a/notes")
	o.Header.Set("Origin", "https://evil.example\x1b[2J")
	reqs = append(reqs, o)
	for _, r := range reqs {
		do(ts, r)
	}
	out := buf.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != len(reqs) {
		t.Fatalf("%d log lines for %d requests:\n%s", len(lines), len(reqs), out)
	}
	for _, l := range lines {
		if len(l) > 1200 {
			t.Errorf("unclipped line (%d bytes)", len(l))
		}
		if strings.Contains(l, "\x1b") || strings.Contains(l, "\r") {
			t.Errorf("control character in %q", l)
		}
	}
	if strings.Contains(out, goodToken) || strings.Contains(out, long) {
		t.Error("token or unclipped path logged")
	}
	if !strings.Contains(out, `\\nlevel=ERROR`) && !strings.Contains(out, `\nlevel=ERROR`) {
		t.Errorf("newline in path not escaped:\n%s", out)
	}
}
