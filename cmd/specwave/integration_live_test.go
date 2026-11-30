package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Spec (live-stream-api): Authentication; api-security: Missing token, on
// the real binary. Without the token GET /v1/state, /v1/sessions and
// /v1/stream answer 401, nothing is streamed, and nothing is recorded; with
// it they answer. An open stream does not hold up stop (the hub closes on
// shutdown).
func TestBinaryLiveRoutesRequireToken(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	_, exited := startBin(t, dir, "--port", strconv.Itoa(port))
	s := waitRecord(t, dir)
	tok, err := tokenForServer(pathsFor(dir).token, s)
	if err != nil {
		t.Fatal(err)
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	get := func(path, auth string) *http.Response {
		t.Helper()
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, base+path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := probeClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	for _, tt := range []struct {
		path, auth string
	}{
		{path: "/v1/state"},
		{path: "/v1/state", auth: "Bearer wrong"},
		{path: "/v1/state?token=" + tok},
		{path: "/v1/sessions"},
		{path: "/v1/sessions?token=" + tok},
		{path: "/v1/stream"},
		{path: "/v1/stream?token=wrong"},
	} {
		res := get(tt.path, tt.auth)
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized || string(body) != `{"error":"unauthorized"}` {
			t.Errorf("%s (auth %q): %d %s, want 401", strings.ReplaceAll(tt.path, tok, "[token]"), tt.auth, res.StatusCode, body)
		}
		if ct := res.Header.Get("Content-Type"); ct == "text/event-stream" {
			t.Errorf("%s: 401 sent as an event stream", tt.path)
		}
	}

	for _, path := range []string{"/v1/state", "/v1/sessions"} {
		res := get(path, "Bearer "+tok)
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "{") {
			t.Errorf("%s with token: %d %s", path, res.StatusCode, body)
		}
	}

	// An open stream, then stop: the stream ends and the server exits well
	// inside the 5 s shutdown timeout.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/stream?token="+tok, nil)
	streamClient := &http.Client{Transport: &http.Transport{Proxy: nil}}
	res, err := streamClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream with token: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	ended := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, res.Body); close(ended) }()

	start := time.Now()
	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: exit %d stderr %q", r.code, r.stderr)
	}
	select {
	case <-ended:
	case <-time.After(4 * time.Second):
		t.Fatal("open stream not ended by stop")
	}
	select {
	case <-exited:
	case <-time.After(4 * time.Second):
		t.Fatal("server did not exit")
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("stop with an open stream took %v", took)
	}

	// Nothing recorded: no session log anywhere under the project.
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "events.jsonl" {
			t.Errorf("event log written: %s", path)
		}
		return nil
	})
}

// Spec (live-stream-api): Live event stream (G3) and Session listing, on
// the real binary: serve passes its hub to the ingest pipeline as the
// Publisher and its store and pipeline to the read routes, so a hook posted
// to /v1/hooks/claude-code reaches an open /v1/stream as a crew frame
// within 1 s, /v1/state has it as its cursor, and /v1/sessions lists the
// session as current.
func TestBinaryHookToStream_G3(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	_, exited := startBin(t, dir, "--port", strconv.Itoa(port))
	s := waitRecord(t, dir)
	tok, err := tokenForServer(pathsFor(dir).token, s)
	if err != nil {
		t.Fatal(err)
	}
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	fx := loadHookFixtures(t)
	if code, body := postHook(t, port, fx["session-start.json"]); code != 200 || body != "{}" {
		t.Fatalf("session-start: %d %q", code, body)
	}
	getJSON := func(path string, v any) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, base+path, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := probeClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", path, res.StatusCode)
		}
		if err := json.NewDecoder(res.Body).Decode(v); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	// The hook is acknowledged before the pipeline handles it. Take the
	// snapshot first, as the dashboard does, and wait until it has the
	// session.start: a stream opened while no session is current follows
	// "no session", and the session.start that makes the fixture session
	// current ends it with resync "session" (spec "Current session
	// changes"; CI follow-up: the Go 1.23 job hit that order).
	var snap struct {
		Cursor string `json:"cursor"`
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		getJSON("/v1/state", &snap)
		if snap.Cursor != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("/v1/state has no cursor 5 s after session-start")
		}
		time.Sleep(10 * time.Millisecond)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/stream", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	streamClient := &http.Client{Transport: &http.Transport{Proxy: nil}}
	res, err := streamClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("stream: %d", res.StatusCode)
	}
	// One crew frame per message: "id: …", "event: crew", "data: …", "".
	type frame struct{ id, event, data string }
	frames := make(chan frame, 64)
	go func() {
		defer close(frames)
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		var f frame
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if f != (frame{}) {
					frames <- f
				}
				f = frame{}
			case strings.HasPrefix(line, "id: "):
				f.id = line[4:]
			case strings.HasPrefix(line, "event: "):
				f.event = line[7:]
			case strings.HasPrefix(line, "data: "):
				f.data = line[6:]
			}
		}
	}()
	// next returns the next crew frame that is not a change.sync: the
	// session's OpenSpec poller (add-openspec-reconciler) logs those on its
	// own schedule (with no openspec on PATH, as on CI, a session status),
	// so they may come between the hook events this test posts.
	next := func(within time.Duration) event.Event {
		t.Helper()
		deadline := time.After(within)
		for {
			select {
			case f, ok := <-frames:
				if !ok || f.event != "crew" {
					t.Fatalf("got %+v (open %v), want a crew frame", f, ok)
				}
				e, err := event.Decode([]byte(f.data))
				if err != nil || e.ID != f.id {
					t.Fatalf("crew data %s: %v", f.data, err)
				}
				if e.Kind == event.KindChangeSync {
					continue
				}
				return e
			case <-deadline:
				t.Fatalf("no crew frame within %v", within)
			}
			return event.Event{}
		}
	}
	// No Last-Event-ID: the session from its first event, replayed from the
	// log (its live copy, if still pending at the subscribe, is dropped).
	if e := next(5 * time.Second); e.Kind != event.KindSessionStart || e.SessionID != fixtureSession {
		t.Fatalf("first frame %s of %s, want session.start of %s", e.Kind, e.SessionID, fixtureSession)
	}

	start := time.Now()
	if code, body := postHook(t, port, fx["pre-tool-use-bash-subagent.json"]); code != 200 || body != "{}" {
		t.Fatalf("pre-tool-use: %d %q", code, body)
	}
	pre := next(time.Second)
	took := time.Since(start)
	if pre.Kind != event.KindToolPre {
		t.Fatalf("live frame %s, want tool.pre", pre.Kind)
	}
	t.Logf("hook POST to SSE frame on the binary: %v", took)

	snap.Cursor = ""
	getJSON("/v1/state", &snap)
	// The cursor is the tool.pre, or a later change.sync of the poller; ids
	// are in log order, so it must not sort before the tool.pre.
	if snap.Cursor < pre.ID {
		t.Errorf("/v1/state cursor %q, want %q or later", snap.Cursor, pre.ID)
	}
	var list struct {
		Sessions []struct {
			ID      string `json:"id"`
			Events  int    `json:"events"`
			Current bool   `json:"current"`
		} `json:"sessions"`
	}
	getJSON("/v1/sessions", &list)
	if l := list.Sessions; len(l) != 1 || l[0].ID != fixtureSession || !l[0].Current || l[0].Events < 2 {
		t.Errorf("/v1/sessions = %+v, want the fixture session, current, with its events", l)
	}

	if r := runBin(t, dir, "stop"); r.code != 0 {
		t.Fatalf("stop: exit %d stderr %q", r.code, r.stderr)
	}
	select {
	case <-exited:
	case <-time.After(4 * time.Second):
		t.Fatal("server did not exit")
	}
}
