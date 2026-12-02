package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// goldenSession returns the path of a golden session log (testdata/sessions).
func goldenSession(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join("..", "..", "testdata", "sessions", name+".events.jsonl")
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	return p
}

// replayServer is a "specwave replay" running in this test process.
type replayServer struct {
	base, token, speed string
	stdout, stderr     *lockedBuffer
	cancel             context.CancelFunc
	done               chan int
}

var replayLink = regexp.MustCompile(`dashboard: http://127\.0\.0\.1:(\d+)/#token=([A-Za-z0-9_-]+)&replay=(\d+)`)

// startReplay runs "replay args…" in dir until the test ends and waits for
// its dashboard link.
func startReplay(t *testing.T, dir string, args ...string) *replayServer {
	t.Helper()
	return startReplayWithin(t, 5*time.Second, dir, args...)
}

// startReplayWithin is startReplay with a longer wait for the link, for a
// recording that takes a while to scan (the NFR-02 scale test).
func startReplayWithin(t *testing.T, wait time.Duration, dir string, args ...string) *replayServer {
	t.Helper()
	return startRecordingServer(t, wait, dir, append([]string{"replay"}, args...))
}

// startRecordingServer runs a command line that serves a recording read-only
// (replay, demo) in dir until the test ends and waits for its dashboard link.
func startRecordingServer(t *testing.T, wait time.Duration, dir string, args []string) *replayServer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &replayServer{stdout: &lockedBuffer{}, stderr: &lockedBuffer{}, cancel: cancel, done: make(chan int, 1)}
	e := env{dir: dir, environ: testEnviron(), stdout: s.stdout, stderr: s.stderr}
	go func() { s.done <- run(ctx, e, args) }()
	t.Cleanup(func() { s.stop(t) })
	var m []string
	waitFor(t, wait, "the replay dashboard link", func() bool {
		m = replayLink.FindStringSubmatch(s.stdout.String())
		return m != nil
	})
	s.base, s.token, s.speed = "http://127.0.0.1:"+m[1], m[2], m[3]
	return s
}

func (s *replayServer) stop(t *testing.T) int {
	t.Helper()
	s.cancel()
	select {
	case code, ok := <-s.done:
		if ok {
			close(s.done)
		}
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("replay server did not stop")
		return -1
	}
}

// do sends one request with the token (auth "token"), a given header value,
// or none.
func (s *replayServer) do(t *testing.T, method, path, auth, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, s.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	switch auth {
	case "token":
		req.Header.Set("Authorization", "Bearer "+s.token)
	case "":
	default:
		req.Header.Set("Authorization", auth)
	}
	res, err := probeClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

// Spec (session-replay): Replay a file (FR-72, TRD §7.1, ADR-058). The link
// carries the token and the speed, the stream sends every event of the file
// and ends, and the state is the golden projection for that log.
func TestReplayServesTheRecordingAtTheGivenSpeed(t *testing.T) {
	dir := t.TempDir()
	file := goldenSession(t, "agent-lifecycle")
	s := startReplay(t, dir, file, "--speed", "4")
	if s.speed != "4" {
		t.Errorf("link replay speed = %q, want 4", s.speed)
	}
	if !strings.Contains(s.stdout.String(), "read-only") {
		t.Errorf("stdout does not say the server is read-only: %q", s.stdout.String())
	}

	lines := nonEmptyLines(t, file)
	code, body := s.do(t, http.MethodGet, "/v1/stream", "token", "")
	if code != http.StatusOK {
		t.Fatalf("GET /v1/stream = %d", code) // the body is read to its end: the stream closed
	}
	if got := strings.Count(string(body), "\nevent: crew\n"); got != len(lines) {
		t.Errorf("stream sent %d crew messages, want %d (every event, no resync limit)", got, len(lines))
	}
	if bytes.Contains(body, []byte("event: resync")) {
		t.Error("replay stream sent a resync")
	}

	// The token is also accepted as ?token= on the stream, as in live mode.
	if code, _ := s.do(t, http.MethodGet, "/v1/stream?token="+url.QueryEscape(s.token), "", ""); code != http.StatusOK {
		t.Errorf("GET /v1/stream?token= = %d", code)
	}

	// Final state equals the golden projection (FR-72: replay matches live).
	code, body = s.do(t, http.MethodGet, "/v1/state", "token", "")
	if code != http.StatusOK {
		t.Fatalf("GET /v1/state = %d %s", code, body)
	}
	assertGoldenState(t, body, "agent-lifecycle")

	// Nothing was written next to the project: replay leaves no runtime files.
	if _, err := os.Stat(filepath.Join(dir, ".specwave")); err == nil {
		t.Error("replay created .specwave/")
	}
}

// Spec (session-replay): Golden parity (FR-72). Every golden session replays
// to its expected projection.
func TestReplayStateEqualsEveryGoldenSession(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("..", "..", "testdata", "sessions", "*.events.jsonl"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no golden sessions: %v", err)
	}
	for _, m := range matches {
		name := strings.TrimSuffix(filepath.Base(m), ".events.jsonl")
		t.Run(name, func(t *testing.T) {
			s := startReplay(t, t.TempDir(), m)
			code, body := s.do(t, http.MethodGet, "/v1/state", "token", "")
			if code != http.StatusOK {
				t.Fatalf("GET /v1/state = %d", code)
			}
			assertGoldenState(t, body, name)
		})
	}
}

// Spec (session-replay): Approval card in a replay (FR-72, SEC-07, SEC-02;
// ADR-058). A decision, note, or pause request gets 409 with a read-only
// message, changes nothing, and still needs the token.
func TestReplayRejectsMutations(t *testing.T) {
	s := startReplay(t, t.TempDir(), goldenSession(t, "approval-lifecycle"))
	_, before := s.do(t, http.MethodGet, "/v1/state", "token", "")

	for _, tt := range []struct{ method, path, body string }{
		{http.MethodPost, "/v1/approvals/01JDK3W8Q2M7X4T9B6N5X00003/decision", `{"outcome":"allow"}`},
		{http.MethodPost, "/v1/approvals/anything/decision", `{"outcome":"deny","message":"no"}`},
		{http.MethodPost, "/v1/approvals/anything/decision", `not json`},
		{http.MethodPost, "/v1/agents/q1/notes", `{"text":"hello"}`},
		{http.MethodDelete, "/v1/agents/q1/notes/n1", ""},
		{http.MethodPut, "/v1/agents/q1/pause", ""},
		{http.MethodDelete, "/v1/agents/q1/pause", ""},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			code, body := s.do(t, tt.method, tt.path, "token", tt.body)
			if code != http.StatusConflict {
				t.Fatalf("with the token: status %d, want 409; body %s", code, body)
			}
			var msg struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(body, &msg); err != nil || !strings.Contains(msg.Error, "read-only") {
				t.Errorf("body %s does not carry a read-only message (%v)", body, err)
			}
			if code, _ := s.do(t, tt.method, tt.path, "", tt.body); code != http.StatusUnauthorized {
				t.Errorf("without the token: status %d, want 401", code)
			}
			if code, _ := s.do(t, tt.method, tt.path, "Bearer wrong", tt.body); code != http.StatusUnauthorized {
				t.Errorf("with a wrong token: status %d, want 401", code)
			}
		})
	}
	if _, after := s.do(t, http.MethodGet, "/v1/state", "token", ""); !bytes.Equal(before, after) {
		t.Error("a rejected request changed the served state")
	}
}

// The session-data reads still need the token (SEC-02), the Host guard
// holds (SEC-03), and the hook route answers 2xx without recording anything
// (NFR-05).
func TestReplayKeepsTheGuard(t *testing.T) {
	s := startReplay(t, t.TempDir(), goldenSession(t, "agent-lifecycle"))
	for _, p := range []string{"/v1/state", "/v1/sessions", "/v1/stream"} {
		if code, _ := s.do(t, http.MethodGet, p, "", ""); code != http.StatusUnauthorized {
			t.Errorf("GET %s without the token = %d, want 401", p, code)
		}
	}
	if code, _ := s.do(t, http.MethodGet, "/healthz", "", ""); code != http.StatusOK {
		t.Errorf("GET /healthz = %d", code)
	}
	if code, body := s.do(t, http.MethodPost, "/v1/hooks/claude-code", "", `{"hook_event_name":"Stop"}`); code != http.StatusOK || strings.TrimSpace(string(body)) != "{}" {
		t.Errorf("POST hook = %d %q, want 200 {}", code, body)
	}
	// SEC-07: a PermissionRequest that is not held gets an empty body, never {}.
	if code, body := s.do(t, http.MethodPost, "/v1/hooks/claude-code", "", `{"hook_event_name":"PermissionRequest","session_id":"s","tool_name":"Bash","tool_input":{"command":"ls"}}`); code != http.StatusOK || len(body) != 0 {
		t.Errorf("POST PermissionRequest hook = %d %q, want 200 with an empty body (SEC-07)", code, body)
	}
	if code, body := s.do(t, http.MethodPost, "/v1/hooks/claude-code", "", `{`); code != http.StatusOK || strings.TrimSpace(string(body)) != "{}" {
		t.Errorf("POST malformed hook = %d %q, want 200 {}", code, body)
	}
	code, body := s.do(t, http.MethodGet, "/v1/sessions", "token", "")
	var list struct {
		Sessions []struct {
			Events  int  `json:"events"`
			Current bool `json:"current"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(body, &list); code != http.StatusOK || err != nil || len(list.Sessions) != 1 || !list.Sessions[0].Current ||
		list.Sessions[0].Events != len(nonEmptyLines(t, goldenSession(t, "agent-lifecycle"))) {
		t.Errorf("GET /v1/sessions = %d %s (%v)", code, body, err)
	}

	// A foreign Host never reaches a route, as in live mode.
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, s.base+"/v1/state", nil)
	req.Host = "evil.example"
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := probeClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("foreign Host = %d, want 403", res.StatusCode)
	}
}

// Spec (session-replay): Invalid file (FR-72, TRD §7.1). A missing file, an
// empty file, and a file with no valid event all exit non-zero with a message
// naming the file, and no server starts.
func TestReplayInvalidFile(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.events.jsonl")
	junk := filepath.Join(dir, "junk.events.jsonl")
	future := filepath.Join(dir, "future.events.jsonl")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(junk, []byte("not json\n{\"id\":\"x\"}\n\n[]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(future, []byte(`{"v":9,"id":"01JDK3W8Q2M7X4T9B6N5X00000","kind":"note"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, file, want string
	}{
		{"missing", filepath.Join(dir, "absent.events.jsonl"), "no such file"},
		{"empty", empty, "no valid events"},
		{"junk", junk, "no valid events"},
		{"unsupported version", future, "no valid events"},
		{"directory", dir, "not a regular file"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runCmd(t, dir, "replay", tt.file)
			if code != exitError {
				t.Errorf("exit %d, want %d", code, exitError)
			}
			if !strings.Contains(stderr, tt.file) || !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr %q does not name the file %q and say %q", stderr, tt.file, tt.want)
			}
			if stdout != "" {
				t.Errorf("stdout %q, want nothing (no link for a file that cannot be replayed)", stdout)
			}
			if _, err := os.Stat(filepath.Join(dir, ".specwave")); err == nil {
				t.Error("replay created .specwave/")
			}
		})
	}
}

// Lines that do not decode are skipped and reported; the valid ones replay
// (NFR-07, TRD §7.1).
func TestReplaySkipsUnreadableLines(t *testing.T) {
	dir := t.TempDir()
	src := nonEmptyLines(t, goldenSession(t, "agent-lifecycle"))
	mixed := append([]string{"garbage", `{"v":7,"id":"01JDK3W8Q2M7X4T9B6N5X00000"}`}, src...)
	file := filepath.Join(dir, "mixed.events.jsonl")
	if err := os.WriteFile(file, []byte(strings.Join(mixed, "\n")+"\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := startReplay(t, dir, file)
	if !strings.Contains(s.stderr.String(), "skipped 2 unreadable") || !strings.Contains(s.stderr.String(), file) {
		t.Errorf("stderr %q does not report the two skipped lines of %s", s.stderr.String(), file)
	}
	_, body := s.do(t, http.MethodGet, "/v1/state", "token", "")
	assertGoldenState(t, body, "agent-lifecycle")
}

// Usage errors exit 2 and start nothing; the file may precede the flags
// (TRD §7.1).
func TestReplayUsage(t *testing.T) {
	dir := t.TempDir()
	file := goldenSession(t, "agent-lifecycle")
	for _, args := range [][]string{
		{"replay"},
		{"replay", file, "--speed", "3"},
		{"replay", file, "--speed", "0"},
		{"replay", file, "other.jsonl"},
		{"replay", file, "--port", "70000"},
		{"replay", "--bogus", file},
	} {
		if code, _, stderr := runCmd(t, dir, args...); code != exitUsage || stderr == "" {
			t.Errorf("%v: exit %d stderr %q, want exit %d with a message", args, code, stderr, exitUsage)
		}
	}
	if code, _, _ := runCmd(t, dir, "replay", "-h"); code != exitOK {
		t.Errorf("replay -h exit %d, want 0", code)
	}
	// Flags before the file work too.
	s := startReplay(t, dir, "--speed", "8", file)
	if s.speed != "8" {
		t.Errorf("link replay speed = %q, want 8", s.speed)
	}
}

// The server binds loopback on the requested port and frees it on stop
// (SEC-01, TRD §7.1).
func TestReplayPortAndStop(t *testing.T) {
	port := freePort(t)
	s := startReplay(t, t.TempDir(), goldenSession(t, "agent-lifecycle"), "--port", strconv.Itoa(port))
	if s.base != "http://127.0.0.1:"+strconv.Itoa(port) {
		t.Errorf("base %s, want port %d", s.base, port)
	}
	if code := s.stop(t); code != exitOK {
		t.Errorf("exit %d after interrupt, want 0", code)
	}
	waitFor(t, 3*time.Second, "the port to close", func() bool { return !portOpen(port) })
}

// A port already taken is a runtime failure (exit 1) with a message (TRD §7.1).
func TestReplayPortInUse(t *testing.T) {
	_, port := holdPort(t)
	code, _, stderr := runCmd(t, t.TempDir(), "replay", goldenSession(t, "agent-lifecycle"), "--port", strconv.Itoa(port))
	if code != exitError || !strings.Contains(stderr, strconv.Itoa(port)) {
		t.Errorf("exit %d stderr %q, want exit %d naming the port", code, stderr, exitError)
	}
}

// open_browser opens the link; --open=false does not (the link is printed
// either way, since it carries the token the user needs; TRD §7.1, SEC-02).
func TestReplayOpensTheBrowserWhenAsked(t *testing.T) {
	var opened []string
	old := openBrowser
	openBrowser = func(_ context.Context, link string) error { opened = append(opened, link); return nil }
	t.Cleanup(func() { openBrowser = old })

	ctx, cancel := context.WithCancel(context.Background())
	var out, errOut lockedBuffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, env{dir: t.TempDir(), environ: []string{ev("OPEN_BROWSER=true")}, stdout: &out, stderr: &errOut},
			[]string{"replay", goldenSession(t, "agent-lifecycle"), "--speed", "2"})
	}()
	waitFor(t, 5*time.Second, "the link", func() bool { return replayLink.MatchString(out.String()) })
	cancel()
	<-done
	if len(opened) != 1 || !strings.HasSuffix(opened[0], "&replay=2") {
		t.Errorf("opened %v, want one link ending in &replay=2", opened)
	}
}

func nonEmptyLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// goldenStatePath is the expected projection of a golden session:
// <name>.expected.json (the bundled demo, compared byte for byte by the
// install matrix) when it exists, else <name>.state.json
// (testdata/sessions/README.md).
func goldenStatePath(name string) string {
	dir := filepath.Join("..", "..", "testdata", "sessions")
	if p := filepath.Join(dir, name+".expected.json"); fileExists(p) {
		return p
	}
	return filepath.Join(dir, name+".state.json")
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// assertGoldenState compares the served state, minus the settings block,
// with the session's expected projection (goldenStatePath) as parsed JSON.
func assertGoldenState(t *testing.T, served []byte, name string) {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal(served, &got); err != nil {
		t.Fatalf("served state is not JSON: %v", err)
	}
	delete(got, "settings")
	path := goldenStatePath(name)
	wantBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(wantBytes, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("replayed state of %s differs from testdata/sessions/%s", name, filepath.Base(path))
	}
}
