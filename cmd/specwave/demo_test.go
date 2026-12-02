package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// demoStartLine is the first line every form of the demo prints.
const demoStartLine = "specwave demo: bundled demo session, "

// Spec (demo-session): Demo on a clean machine (FR-73, NFR-10, TRD §4.1,
// §7.1). Every way to start the demo (specwave demo, the --demo that
// `npx @santekno/specwave --demo` passes, and serve --demo) serves the bundled
// session read-only on 127.0.0.1: the state is demo.expected.json byte for
// byte, the stream sends every event of the log and ends, no OpenSpec CLI or
// agent on PATH is run, and nothing is written to the project.
func TestDemoServesTheBundledSession(t *testing.T) {
	tools := newFakeTools(t)
	t.Setenv("PATH", tools.dir) // only the fakes can be found
	lines := nonEmptyLines(t, goldenSession(t, "demo"))

	for _, tt := range []struct {
		args  []string
		speed string
	}{
		{[]string{"demo"}, "1"},
		{[]string{"--demo"}, "1"},
		{[]string{"-demo", "--speed", "4"}, "4"},
		{[]string{"serve", "--demo"}, "1"},
		{[]string{"serve", "--port", "0", "--demo", "--speed", "2"}, "2"},
		{[]string{"serve", "--demo=true", "--open=false", "--speed=8"}, "8"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			dir := t.TempDir()
			s := startRecordingServer(t, 5*time.Second, dir, tt.args)
			if s.speed != tt.speed {
				t.Errorf("link replay speed = %q, want %s", s.speed, tt.speed)
			}
			// Port 0 by default: the demo never takes the live server's port
			// (4777) or the hooks Claude Code sends there.
			if len(tt.args) == 1 && strings.HasSuffix(s.base, ":4777") {
				t.Errorf("the demo listens on %s, want a free port", s.base)
			}
			want := demoStartLine + strconv.Itoa(len(lines)) + " events, read-only at " + s.base + "/ (Ctrl-C to stop)"
			if !strings.Contains(s.stdout.String(), want) {
				t.Errorf("stdout %q lacks %q", s.stdout.String(), want)
			}

			code, body := s.do(t, http.MethodGet, "/v1/state", "token", "")
			if code != http.StatusOK {
				t.Fatalf("GET /v1/state = %d %s", code, body)
			}
			assertGoldenState(t, body, "demo")
			assertDemoStateBytes(t, body)

			code, body = s.do(t, http.MethodGet, "/v1/stream", "token", "")
			if code != http.StatusOK {
				t.Fatalf("GET /v1/stream = %d", code) // read to its end: the stream closed
			}
			if got := crewData(body); !reflect.DeepEqual(got, lines) {
				t.Errorf("stream sent %d events, want the %d lines of demo.events.jsonl byte for byte", len(got), len(lines))
			}

			if code := s.stop(t); code != exitOK {
				t.Errorf("exit %d after interrupt, want 0", code)
			}
			assertEmptyDir(t, dir)
		})
	}
	tools.assertNotRun(t)
}

// Spec (demo-session): Approval card in demo (FR-73, SEC-07, ADR-058). The
// recorded decision is part of the session; a decision, note, or pause
// request gets 409 with the read-only message, needs the token, and changes
// nothing; a PermissionRequest hook gets the empty body that leaves the
// decision to the terminal prompt.
func TestDemoNeverSendsAnApprovalToAHarness(t *testing.T) {
	var want struct {
		Requests map[string]struct {
			Status, Outcome, By string
		} `json:"requests"`
	}
	raw, err := os.ReadFile(goldenStatePath("demo"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	var reqID string
	for id, r := range want.Requests {
		if r.Status == "resolved" && r.Outcome == "allow" && r.By == "user" {
			reqID = id
		}
	}
	if reqID == "" {
		t.Fatalf("demo.expected.json has no request the user allowed: %+v", want.Requests)
	}

	s := startRecordingServer(t, 5*time.Second, t.TempDir(), []string{"demo"})
	_, before := s.do(t, http.MethodGet, "/v1/state", "token", "")
	for _, tt := range []struct{ method, path, body string }{
		{http.MethodPost, "/v1/approvals/" + reqID + "/decision", `{"outcome":"allow"}`},
		{http.MethodPost, "/v1/approvals/" + reqID + "/decision", `{"outcome":"deny","message":"no"}`},
		{http.MethodPost, "/v1/agents/ad3e0000000000c01/notes", `{"text":"hello"}`},
		{http.MethodDelete, "/v1/agents/ad3e0000000000c01/notes/n1", ""},
		{http.MethodPut, "/v1/agents/ad3e0000000000c01/pause", ""},
		{http.MethodDelete, "/v1/agents/ad3e0000000000c01/pause", ""},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			code, body := s.do(t, tt.method, tt.path, "token", tt.body)
			var msg struct {
				Error string `json:"error"`
			}
			if err := json.Unmarshal(body, &msg); code != http.StatusConflict || err != nil || msg.Error != "read-only replay" {
				t.Errorf("with the token: %d %s, want 409 {\"error\":\"read-only replay\"}", code, body)
			}
			if code, _ := s.do(t, tt.method, tt.path, "", tt.body); code != http.StatusUnauthorized {
				t.Errorf("without the token: status %d, want 401 (SEC-02)", code)
			}
		})
	}
	if _, after := s.do(t, http.MethodGet, "/v1/state", "token", ""); !bytes.Equal(before, after) {
		t.Error("a rejected request changed the served state")
	}
	perm := `{"hook_event_name":"PermissionRequest","session_id":"s","tool_name":"Bash","tool_input":{"command":"ls"}}`
	if code, body := s.do(t, http.MethodPost, "/v1/hooks/claude-code", "", perm); code != http.StatusOK || len(body) != 0 {
		t.Errorf("POST PermissionRequest hook = %d %q, want 200 with an empty body (SEC-07)", code, body)
	}
	if code, body := s.do(t, http.MethodPost, "/v1/hooks/claude-code", "", `{"hook_event_name":"Stop"}`); code != http.StatusOK || strings.TrimSpace(string(body)) != "{}" {
		t.Errorf("POST Stop hook = %d %q, want 200 {} (NFR-05)", code, body)
	}
	if _, after := s.do(t, http.MethodGet, "/v1/state", "token", ""); !bytes.Equal(before, after) {
		t.Error("a hook changed the demo's state")
	}
}

// TRD §7.1: a bad demo command line exits 2 with a message and starts
// nothing; -h is not a failure.
func TestDemoUsage(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"demo", "session.events.jsonl"},
		{"demo", "--speed", "3"},
		{"demo", "--speed", "0"},
		{"demo", "--port", "70000"},
		{"demo", "--port", "-1"},
		{"demo", "--bogus"},
		{"--demo", "--speed", "5"},
		{"serve", "--demo", "--detach"},
		{"serve", "--demo", "--host", "127.0.0.1"},
		{"serve", "--demo=maybe"},
	} {
		if code, stdout, stderr := runCmd(t, dir, args...); code != exitUsage || stderr == "" || stdout != "" {
			t.Errorf("%v: exit %d stdout %q stderr %q, want exit %d with a message", args, code, stdout, stderr, exitUsage)
		}
	}
	for _, args := range [][]string{{"demo", "-h"}, {"--demo", "--help"}, {"serve", "--demo", "-h"}} {
		if code, _, stderr := runCmd(t, dir, args...); code != exitOK || !strings.Contains(stderr, "bundled demo session") {
			t.Errorf("%v: exit %d stderr %q, want 0 and the demo's usage", args, code, stderr)
		}
	}
	if _, stdout, _ := runCmd(t, dir, "help"); !strings.Contains(stdout, "\n  demo ") {
		t.Errorf("help does not list demo: %q", stdout)
	}
	if _, _, stderr := runCmd(t, dir, "serve", "-h"); !strings.Contains(stderr, "-demo") {
		t.Errorf("serve -h does not list --demo: %q", stderr)
	}
	assertEmptyDir(t, dir)
}

// serve's arguments are read as the flag package reads them, so --demo is
// found only where serve's parser would see it as a flag.
func TestServeDemoFlag(t *testing.T) {
	for _, tt := range []struct {
		args, rest []string
		demo       bool
	}{
		{nil, nil, false},
		{[]string{"--demo"}, []string{}, true},
		{[]string{"-demo"}, []string{}, true},
		{[]string{"--demo=true"}, []string{}, true},
		{[]string{"-demo=1"}, []string{}, true},
		{[]string{"--demo=false"}, []string{"--demo=false"}, false},
		{[]string{"--demo=maybe"}, []string{"--demo=maybe"}, false},
		{[]string{"--port", "4778", "--demo", "--speed", "4"}, []string{"--port", "4778", "--speed", "4"}, true},
		{[]string{"--port=4778", "--demo"}, []string{"--port=4778"}, true},
		{[]string{"--host", "127.0.0.1", "--open", "--demo"}, []string{"--host", "127.0.0.1", "--open"}, true},
		{[]string{"--port", "--demo"}, []string{"--port", "--demo"}, false},
		{[]string{"--", "--demo"}, []string{"--", "--demo"}, false},
		{[]string{"extra", "--demo"}, []string{"extra", "--demo"}, false},
		{[]string{"-", "--demo"}, []string{"-", "--demo"}, false},
		{[]string{"---demo"}, []string{"---demo"}, false},
		{[]string{"--detach"}, []string{"--detach"}, false},
	} {
		rest, demo := serveDemoFlag(tt.args)
		if demo != tt.demo || len(rest) != len(tt.rest) || len(rest) > 0 && !reflect.DeepEqual(rest, tt.rest) {
			t.Errorf("serveDemoFlag(%q) = %q, %v; want %q, %v", tt.args, rest, demo, tt.rest, tt.demo)
		}
	}
}

// A port already taken is a runtime failure (exit 1) that names the port
// (TRD §7.1).
func TestDemoPortInUse(t *testing.T) {
	_, port := holdPort(t)
	code, _, stderr := runCmd(t, t.TempDir(), "demo", "--port", strconv.Itoa(port))
	if code != exitError || !strings.Contains(stderr, strconv.Itoa(port)) {
		t.Errorf("exit %d stderr %q, want exit %d naming the port", code, stderr, exitError)
	}
}

// open_browser opens the link as it does for serve and replay (the
// presenter's "Dashboard opens in the browser"); --open=false keeps it
// closed, and the link is printed either way.
func TestDemoOpensTheBrowserWhenAsked(t *testing.T) {
	var opened []string
	old := openBrowser
	openBrowser = func(_ context.Context, link string) error { opened = append(opened, link); return nil }
	t.Cleanup(func() { openBrowser = old })

	for _, tt := range []struct {
		args   []string
		opened int
	}{
		{[]string{"demo", "--speed", "2"}, 1},
		{[]string{"--demo", "--open=false"}, 0},
	} {
		opened = nil
		ctx, cancel := context.WithCancel(context.Background())
		var out, errOut lockedBuffer
		done := make(chan int, 1)
		go func() {
			done <- run(ctx, env{dir: t.TempDir(), environ: []string{ev("OPEN_BROWSER=true")}, stdout: &out, stderr: &errOut}, tt.args)
		}()
		waitFor(t, 5*time.Second, "the link", func() bool { return replayLink.MatchString(out.String()) })
		cancel()
		<-done
		if len(opened) != tt.opened {
			t.Errorf("%v: opened %v, want %d link(s)", tt.args, opened, tt.opened)
		}
		if tt.opened == 1 && !strings.HasSuffix(opened[0], "&replay=2") {
			t.Errorf("%v: opened %q, want a link ending in &replay=2", tt.args, opened[0])
		}
	}
}

// assertDemoStateBytes checks the served /v1/state body byte for byte, as
// the install matrix does (scripts/install-test.sh step 6; FR-73, TRD §11):
// the compact form of demo.expected.json, then the settings member.
func assertDemoStateBytes(t *testing.T, body []byte) {
	t.Helper()
	raw, err := os.ReadFile(goldenStatePath("demo"))
	if err != nil {
		t.Fatal(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		t.Fatal(err)
	}
	prefix := append(bytes.TrimSuffix(compact.Bytes(), []byte("}")), `,"settings":`...)
	if !bytes.HasPrefix(body, prefix) {
		t.Errorf("served state is not demo.expected.json byte for byte (%d bytes served, %d expected before the settings)", len(body), len(prefix))
	}
}

// crewData returns the data of every crew message of an SSE body, in order.
func crewData(body []byte) []string {
	var out []string
	for _, frame := range strings.Split(string(body), "\n\n") {
		var isCrew bool
		var data string
		for _, line := range strings.Split(frame, "\n") {
			switch {
			case line == "event: crew":
				isCrew = true
			case strings.HasPrefix(line, "data: "):
				data = strings.TrimPrefix(line, "data: ")
			}
		}
		if isCrew {
			out = append(out, data)
		}
	}
	return out
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		t.Errorf("the demo wrote %s in the project directory", e.Name())
	}
}

// fakeTools is a PATH directory holding an openspec and a claude that each
// leave a marker when run, so a test can show the demo runs neither (FR-73:
// no agent, no OpenSpec CLI).
type fakeTools struct{ dir, marker string }

func newFakeTools(t *testing.T) fakeTools {
	t.Helper()
	f := fakeTools{dir: t.TempDir(), marker: filepath.Join(t.TempDir(), "ran")}
	for _, name := range []string{"openspec", "claude"} {
		scripts := map[string]string{
			name:          "#!/bin/sh\necho " + name + " >> '" + f.marker + "'\n",
			name + ".cmd": "@echo " + name + ">>\"" + f.marker + "\"\r\n",
		}
		for file, body := range scripts {
			if err := os.WriteFile(filepath.Join(f.dir, file), []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	return f
}

func (f fakeTools) assertNotRun(t *testing.T) {
	t.Helper()
	if b, err := os.ReadFile(f.marker); err == nil {
		t.Errorf("the demo ran %q", strings.Fields(string(b)))
	}
}
