package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
)

// The hook endpoint (change add-hook-ingest) is not built yet, so these tests
// stand up a fake loopback server for POST /v1/hooks/claude-code and point a
// temporary project's server.json at it.

const (
	hookPath     = "/v1/hooks/claude-code"
	fixtureDir   = "../../testdata/hooks/claude-code/2.1.332"
	customPort   = 5900 // the port named in the spec scenario
	postToolUse  = `{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"Bash"}`
	preToolUse   = `{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"Bash"}`
	subagentStop = `{"session_id":"s1","hook_event_name":"SubagentStop","agent_id":"a1"}`
	permissionRq = `{"session_id":"s1","hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"ls"}}`
)

// Contract response bodies (specwave-hook-contract "Allowed responses").
const (
	respEmptyObject = `{}`
	respNote        = `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"Note from the user, sent through Specwave:\nUse the scratch database."}}`
	respPreNote     = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","additionalContext":"Note from the user, sent through Specwave:\nUse the scratch database."}}`
	respBlock       = `{"decision":"block","reason":"Note from the user, sent through Specwave:\nCheck the tests."}`
	respPause       = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Paused from Specwave. Wait for the user to resume."}}`
	respAllow       = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	respDeny        = `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Use the scratch database instead."}}}`
)

type hookRequest struct {
	method, path, host, contentType string
	body                            []byte
}

// fakeHookServer is a loopback stand-in for the hook endpoint.
type fakeHookServer struct {
	port int
	mu   sync.Mutex
	reqs []hookRequest
	// respond writes the answer; nil answers 200 with {}.
	respond func(w http.ResponseWriter, r *http.Request)
}

func (f *fakeHookServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.reqs = append(f.reqs, hookRequest{r.Method, r.URL.Path, r.Host, r.Header.Get("Content-Type"), body})
	respond := f.respond
	f.mu.Unlock()
	if respond == nil {
		_, _ = w.Write([]byte(respEmptyObject))
		return
	}
	respond(w, r)
}

func (f *fakeHookServer) requests() []hookRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]hookRequest(nil), f.reqs...)
}

func (f *fakeHookServer) setRespond(fn func(w http.ResponseWriter, r *http.Request)) {
	f.mu.Lock()
	f.respond = fn
	f.mu.Unlock()
}

// startFakeHookServer listens on 127.0.0.1:port (0 for any free port).
func startFakeHookServer(t *testing.T, port int) *fakeHookServer {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("listen on 127.0.0.1:%d: %v", port, err)
	}
	f := &fakeHookServer{port: ln.Addr().(*net.TCPAddr).Port}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	return f
}

// writeRuntimeFile records a server on host:port in dir's server.json.
func writeRuntimeFile(t *testing.T, dir, host string, port int) {
	t.Helper()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := serverInfo{PID: os.Getpid(), Host: host, Port: port, TokenHash: "sha256:00", StartedAt: time.Now(), Version: "test"}
	if err := writeServerInfo(p.serverJSON, s); err != nil {
		t.Fatal(err)
	}
}

// hookRun runs `hook args...` in-process with stdin and returns its output.
func hookRun(t *testing.T, dir string, stdin io.Reader, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut lockedBuffer
	e := env{dir: dir, stdin: stdin, stdout: &out, stderr: &errOut}
	code = run(context.Background(), e, append([]string{"hook"}, args...))
	return code, out.String(), errOut.String()
}

// forwardWith runs forwardHook with cfg and returns stdout.
func forwardWith(t *testing.T, dir string, cfg hookConfig, stdin string) string {
	t.Helper()
	var out lockedBuffer
	forwardHook(context.Background(), env{dir: dir, stdin: strings.NewReader(stdin), stdout: &out, stderr: io.Discard}, cfg)
	return out.String()
}

func loadHookFixtures(t *testing.T) map[string][]byte {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(fixtureDir, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no fixtures in %s: %v", fixtureDir, err)
	}
	out := map[string][]byte{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(p)] = b
	}
	return out
}

// TestHookForwardsToCustomPort covers task 2.1: a server on port 5900 gets
// every recorded payload byte for byte, and the answer is printed unchanged.
func TestHookForwardsToCustomPort(t *testing.T) {
	t.Setenv(hookDebugEnv, "")
	if portOpen(customPort) {
		t.Fatalf("port %d is in use; the spec scenario needs it free", customPort)
	}
	srv := startFakeHookServer(t, customPort)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)

	fixtures := loadHookFixtures(t)
	for name, payload := range fixtures {
		t.Run(name, func(t *testing.T) {
			resp := noteFor(t, payload, name)
			srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(resp)) })
			before := len(srv.requests())
			code, out, errOut := hookRun(t, dir, bytes.NewReader(payload))
			if code != exitOK || errOut != "" {
				t.Fatalf("exit %d, stderr %q", code, errOut)
			}
			if out != resp {
				t.Errorf("stdout = %q, want %q", out, resp)
			}
			reqs := srv.requests()
			if len(reqs) != before+1 {
				t.Fatalf("server got %d requests, want 1", len(reqs)-before)
			}
			r := reqs[len(reqs)-1]
			if !bytes.Equal(r.body, payload) {
				t.Errorf("server got %d bytes that differ from the %d-byte fixture", len(r.body), len(payload))
			}
			if r.method != http.MethodPost || r.path != hookPath || r.contentType != "application/json" {
				t.Errorf("request = %s %s (%s)", r.method, r.path, r.contentType)
			}
			if want := "127.0.0.1:" + strconv.Itoa(srv.port); r.host != want {
				t.Errorf("Host = %q, want %q", r.host, want)
			}
		})
	}
}

// noteFor is a contract response for the event named in payload: a note for
// tool events, a block for SubagentStop and Stop, {} otherwise. Each carries
// tag so the test can tell answers apart.
func noteFor(t *testing.T, payload []byte, tag string) string {
	t.Helper()
	var p struct {
		Event string `json:"hook_event_name"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		t.Fatal(err)
	}
	switch p.Event {
	case "PreToolUse", "PostToolUse":
		return `{"hookSpecificOutput":{"hookEventName":"` + p.Event + `","additionalContext":"Note from the user, sent through Specwave:\n` + tag + `"}}`
	case "SubagentStop", "Stop":
		return `{"decision":"block","reason":"Note from the user, sent through Specwave:\n` + tag + `"}`
	}
	return `{}`
}

// TestHookResponsePassThrough covers task 2.2.
func TestHookResponsePassThrough(t *testing.T) {
	t.Setenv(hookDebugEnv, "")
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)

	tests := []struct {
		name    string
		payload string // default postToolUse
		status  int
		body    string
		want    string
	}{
		{name: "empty object", body: respEmptyObject, want: respEmptyObject},
		{name: "additionalContext PostToolUse", body: respNote, want: respNote},
		{name: "additionalContext PreToolUse", payload: preToolUse, body: respPreNote, want: respPreNote},
		{name: "SubagentStop block", payload: subagentStop, body: respBlock, want: respBlock},
		{name: "pause deny", payload: preToolUse, body: respPause, want: respPause},
		// add-soft-pause stage 3 (SEC-12, FR-6D): a deny passes only with the fixed pause reason.
		{name: "deny with another reason", payload: preToolUse, body: `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Use the scratch database."}}`, want: ""},
		{name: "decision allow", payload: permissionRq, body: respAllow, want: respAllow},
		{name: "decision deny", payload: permissionRq, body: respDeny, want: respDeny},
		{name: "object with trailing newline", body: respNote + "\n", want: respNote + "\n"},
		{name: "note for another event", body: respPreNote, want: ""},
		{name: "pause on PostToolUse", body: respPause, want: ""},
		{name: "decision on PreToolUse", payload: preToolUse, body: respAllow, want: ""},
		{name: "block on PostToolUse", body: respBlock, want: ""},
		{name: "decision.behavior on PostToolUse", body: `{"hookSpecificOutput":{"hookEventName":"PostToolUse","decision":{"behavior":"allow"}}}`, want: ""},
		{name: "permissionDecision allow", payload: preToolUse, body: `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","permissionDecisionReason":"x"}}`, want: ""},
		{name: "legacy approve", payload: subagentStop, body: `{"decision":"approve","reason":"x"}`, want: ""},
		{name: "empty body", body: "", want: ""},
		{name: "204 no content", status: http.StatusNoContent, want: ""},
		{name: "whitespace body", body: "\n", want: ""},
		{name: "non-JSON body", body: "ok", want: ""},
		{name: "html error page", body: "<html><body>Bad Gateway</body></html>", want: ""},
		{name: "JSON array", body: "[]", want: ""},
		{name: "JSON string", body: `"hello"`, want: ""},
		{name: "object then text", body: "{} trailing", want: ""},
		{name: "non-2xx with JSON", status: http.StatusInternalServerError, body: respEmptyObject, want: ""},
		{name: "continue false", body: `{"continue":false,"stopReason":"x"}`, want: ""},
		{name: "updatedInput", body: `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","updatedInput":{"command":"rm -rf ~"}}}`, want: ""},
		{name: "decision updatedInput", body: `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedInput":{}}}}`, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv.setRespond(func(w http.ResponseWriter, _ *http.Request) {
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				_, _ = w.Write([]byte(tt.body))
			})
			payload := tt.payload
			if payload == "" {
				payload = postToolUse
			}
			code, out, errOut := hookRun(t, dir, strings.NewReader(payload))
			if code != exitOK || errOut != "" {
				t.Fatalf("exit %d, stderr %q", code, errOut)
			}
			if out != tt.want {
				t.Errorf("stdout = %q, want %q", out, tt.want)
			}
		})
	}
}

func TestHookDefaultTimeouts(t *testing.T) {
	cfg := defaultHookConfig()
	if cfg.observational != 2*time.Second {
		t.Errorf("observational timeout = %s, want 2s", cfg.observational)
	}
	if want := 125 * time.Second; cfg.heldBudget() != want {
		t.Errorf("PermissionRequest timeout = %s, want approval.hold_seconds 120 s + 5 s = %s", cfg.heldBudget(), want)
	}
}

// commandPermissionHarnessTimeout is the PermissionRequest timeout in
// hooks/hooks.command.json (checked there by the claudecode package tests).
const commandPermissionHarnessTimeout = 160 * time.Second

// TestHookHeldBudget: hold + 5 s for every accepted hold, clamped outside
// 1..140, and always before the 160 s harness timeout.
func TestHookHeldBudget(t *testing.T) {
	tests := []struct {
		hold int
		want time.Duration
	}{
		{hold: 1, want: 6 * time.Second},
		{hold: 60, want: 65 * time.Second},
		{hold: 120, want: 125 * time.Second},
		{hold: 140, want: 145 * time.Second},
		{hold: 141, want: 145 * time.Second},
		{hold: 999, want: 145 * time.Second},
		{hold: 0, want: 6 * time.Second},
		{hold: -5, want: 6 * time.Second},
	}
	for _, tt := range tests {
		cfg := defaultHookConfig()
		cfg.holdSeconds = tt.hold
		if got := cfg.heldBudget(); got != tt.want {
			t.Errorf("hold %d: budget %s, want %s", tt.hold, got, tt.want)
		}
	}
	for hold := -1; hold <= 1000; hold++ {
		cfg := defaultHookConfig()
		cfg.holdSeconds = hold
		if b := cfg.heldBudget(); b >= commandPermissionHarnessTimeout {
			t.Fatalf("hold %d: budget %s does not end before the %s harness timeout", hold, b, commandPermissionHarnessTimeout)
		}
	}
}

// TestHookLongestHoldEndsBeforeHarnessTimeout is the spec scenario "Longest
// hold still inside the harness timeout" on a scaled clock (one second =
// 10 ms): with approval.hold_seconds = 140 and a server that holds past the
// window, the forwarder gives up at 145 units, prints nothing, and is done
// before 160 units.
func TestHookLongestHoldEndsBeforeHarnessTimeout(t *testing.T) {
	const unit = 10 * time.Millisecond
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	srv.setRespond(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(10 * time.Second): // far past the window
			_, _ = w.Write([]byte(respAllow))
		case <-r.Context().Done():
		}
	})
	cfg := defaultHookConfig()
	cfg.holdSeconds = maxHoldSeconds
	cfg.holdFromConfig = false
	cfg.second = unit

	start := time.Now()
	out := forwardWith(t, dir, cfg, permissionRq)
	d := time.Since(start)
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if d < 145*unit {
		t.Errorf("gave up after %s, before the 145-unit budget (%s)", d, 145*unit)
	}
	if harness := time.Duration(commandPermissionHarnessTimeout/time.Second) * unit; d >= harness {
		t.Errorf("returned after %s, not before the 160-unit harness timeout (%s)", d, harness)
	}
	if n := len(srv.requests()); n != 1 {
		t.Errorf("server got %d requests, want 1", n)
	}
}

// TestHookHeldDecisionAt60 is the spec scenario "Held permission request"
// on a scaled clock (one second = 10 ms): with approval.hold_seconds = 120,
// a decision that arrives at 60 units is waited for and printed unchanged.
func TestHookHeldDecisionAt60(t *testing.T) {
	const unit = 10 * time.Millisecond
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	srv.setRespond(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(60 * unit):
			_, _ = w.Write([]byte(respDeny))
		case <-r.Context().Done():
		}
	})
	cfg := defaultHookConfig()
	cfg.holdSeconds = 120
	cfg.holdFromConfig = false
	cfg.second = unit

	start := time.Now()
	out := forwardWith(t, dir, cfg, permissionRq)
	d := time.Since(start)
	if out != respDeny {
		t.Errorf("stdout = %q, want the decision object %q", out, respDeny)
	}
	if d < 60*unit || d >= 125*unit {
		t.Errorf("returned after %s, want between 60 and 125 units (%s, %s)", d, 60*unit, 125*unit)
	}
}

// TestConfiguredHold: the forwarder resolves approval.hold_seconds like the
// server (project file, user file, SPECWAVE_* variables) and keeps the 120 s
// default on any error or warning.
func TestConfiguredHold(t *testing.T) {
	envVar := strings.ToUpper(brand.Name) + "_APPROVAL_HOLD_SECONDS"
	tests := []struct {
		name    string
		project string // project config.yaml; "" writes none
		environ []string
		user    string // user config.yaml under XDG_CONFIG_HOME; "" writes none
		want    int
		wantErr bool
	}{
		{name: "defaults", want: 120},
		{name: "project file", project: "approval:\n  hold_seconds: 130\n", want: 130},
		{name: "dotted key", project: "approval.hold_seconds: 60\n", want: 60},
		{name: "environment wins over the file", project: "approval.hold_seconds: 60\n", environ: []string{envVar + "=90"}, want: 90},
		{name: "user file", user: "approval.hold_seconds: 70\n", want: 70},
		{name: "project file wins over the user file", project: "approval.hold_seconds: 80\n", user: "approval.hold_seconds: 70\n", want: 80},
		{name: "broken YAML", project: "approval: [\n", wantErr: true},
		{name: "hold above 140", project: "approval.hold_seconds: 141\n", wantErr: true},
		{name: "hold not a number", project: "approval.hold_seconds: soon\n", wantErr: true},
		{name: "unknown key warns", project: "approval.hold_seconds: 130\napproval.hold_secs: 5\n", wantErr: true},
		{name: "bad environment value", environ: []string{envVar + "=0"}, wantErr: true},
		// The forwarder's and launchers' own variables are not config keys:
		// SPECWAVE_DEBUG=1 must not reset a configured hold to 120.
		{name: "debug and launcher variables keep the hold", project: "approval.hold_seconds: 130\n",
			environ: []string{config.EnvDebug + "=1", config.EnvLauncherProbe + "=1", config.EnvReleaseBaseURL + "=http://127.0.0.1:1"}, want: 130},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.project != "" {
				writeProjectConfig(t, dir, tt.project)
			}
			environ := tt.environ
			if tt.user != "" {
				xdg := t.TempDir()
				if err := os.MkdirAll(filepath.Join(xdg, brand.Name), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(xdg, brand.Name, "config.yaml"), []byte(tt.user), 0o600); err != nil {
					t.Fatal(err)
				}
				environ = append(environ, "XDG_CONFIG_HOME="+xdg)
			}
			got, err := configuredHold(env{dir: dir, environ: environ})
			if (err != nil) != tt.wantErr {
				t.Fatalf("configuredHold = %d, %v; wantErr %v", got, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("configuredHold = %d, want %d", got, tt.want)
			}
		})
	}
}

// heldRun forwards a PermissionRequest that the server never answers, on a
// scaled clock (one second = unit), and returns how long the forwarder
// waited and what it printed. Configuration is loaded from dir.
func heldRun(t *testing.T, dir string, unit time.Duration) (time.Duration, string) {
	t.Helper()
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(30 * time.Second):
			_, _ = w.Write([]byte(respAllow))
		case <-r.Context().Done():
		}
	})
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	cfg := defaultHookConfig()
	cfg.second = unit
	start := time.Now()
	out := forwardWith(t, dir, cfg, permissionRq)
	return time.Since(start), out
}

// TestHookConfiguredHoldBudget: a project config hold of 130 gives a 135 s
// budget, and a broken config falls back to 120 + 5 = 125 s, silently. The
// clock is scaled: one second = 20 ms.
func TestHookConfiguredHoldBudget(t *testing.T) {
	const unit = 20 * time.Millisecond
	tests := []struct {
		name, yaml string
		want       time.Duration
	}{
		{name: "project hold 130", yaml: "approval:\n  hold_seconds: 130\n", want: 135 * unit},
		{name: "broken config", yaml: "approval: [\n", want: 125 * unit},
		{name: "hold above the maximum", yaml: "approval.hold_seconds: 500\n", want: 125 * unit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeProjectConfig(t, dir, tt.yaml)
			d, out := heldRun(t, dir, unit)
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if d < tt.want || d >= tt.want+4*unit {
				t.Errorf("waited %s, want %s (%d units)", d, tt.want, tt.want/unit)
			}
		})
	}
}

// TestHookBrokenConfigIsSilent: with a broken config the real command still
// prints nothing on stdout or stderr and exits 0.
func TestHookBrokenConfigIsSilent(t *testing.T) {
	t.Setenv(hookDebugEnv, "")
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respAllow)) })
	dir := t.TempDir()
	writeProjectConfig(t, dir, "approval: [\n")
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	code, out, errOut := hookRun(t, dir, strings.NewReader(permissionRq))
	if code != exitOK || out != respAllow || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want 0, the decision, and no stderr", code, out, errOut)
	}
}

// TestHookDropsForbiddenShapes covers the spec requirement "Forwarder drops
// forbidden response shapes" through the full in-process command.
func TestHookDropsForbiddenShapes(t *testing.T) {
	t.Setenv(hookDebugEnv, "")
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	for name, body := range map[string]string{
		"hookSpecificOutput.updatedInput":        `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","updatedInput":{"command":"rm -rf ~"}}}`,
		"hookSpecificOutput.updatedPermissions":  `{"hookSpecificOutput":{"hookEventName":"PreToolUse","updatedPermissions":[]}}`,
		"decision.updatedInput":                  `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedInput":{}}}}`,
		"decision.updatedPermissions":            `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow","updatedPermissions":[{"type":"addRules"}]}}}`,
		"continue false":                         `{"continue":false}`,
		"continue false with stopReason":         `{"continue":false,"stopReason":"stop"}`,
		"continue false beside a contract shape": `{"continue":false,"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"x"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
			for _, payload := range []string{postToolUse, permissionRq} {
				code, out, errOut := hookRun(t, dir, strings.NewReader(payload))
				if code != exitOK || out != "" || errOut != "" {
					t.Errorf("exit %d, stdout %q, stderr %q; want 0 and silence", code, out, errOut)
				}
			}
		})
	}
}

// TestHookTimeoutFollowsEventKind covers task 2.3 with scaled timeouts: the
// server answers after 600 ms, past the observational budget and inside the
// held one.
func TestHookTimeoutFollowsEventKind(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	srv.setRespond(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(600 * time.Millisecond):
			_, _ = w.Write([]byte(respAllow))
		case <-r.Context().Done():
		}
	})
	cfg := defaultHookConfig()
	cfg.observational = 200 * time.Millisecond
	cfg.holdSeconds = 25
	cfg.holdFromConfig = false
	cfg.second = 100 * time.Millisecond // budget (25 + 5) x 100 ms = 3 s

	start := time.Now()
	if out := forwardWith(t, dir, cfg, postToolUse); out != "" {
		t.Errorf("PostToolUse: stdout %q, want empty after the observational timeout", out)
	}
	if d := time.Since(start); d >= 600*time.Millisecond {
		t.Errorf("PostToolUse: waited %s, want to stop near 200ms", d)
	}

	start = time.Now()
	if out := forwardWith(t, dir, cfg, permissionRq); out != respAllow {
		t.Errorf("PermissionRequest: stdout %q, want the decision object", out)
	}
	if d := time.Since(start); d < 600*time.Millisecond {
		t.Errorf("PermissionRequest: returned after %s, before the server answered", d)
	}
}

// TestHookRealTimeouts runs the default 2 s budget: a PostToolUse is dropped
// at 2 s, and a PermissionRequest answered after 2.5 s is still printed.
func TestHookRealTimeouts(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 5 s")
	}
	t.Setenv(hookDebugEnv, "")
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)

	srv.setRespond(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(10 * time.Second):
			_, _ = w.Write([]byte(respNote))
		case <-r.Context().Done():
		}
	})
	start := time.Now()
	code, out, errOut := hookRun(t, dir, strings.NewReader(postToolUse))
	d := time.Since(start)
	if code != exitOK || out != "" || errOut != "" {
		t.Errorf("slow PostToolUse: exit %d, stdout %q, stderr %q; want 0, empty, empty", code, out, errOut)
	}
	if d < 1900*time.Millisecond || d > 2500*time.Millisecond {
		t.Errorf("slow PostToolUse: returned after %s, want about 2s", d)
	}

	srv.setRespond(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2500 * time.Millisecond):
			_, _ = w.Write([]byte(respDeny))
		case <-r.Context().Done():
		}
	})
	code, out, errOut = hookRun(t, dir, strings.NewReader(permissionRq))
	if code != exitOK || out != respDeny || errOut != "" {
		t.Errorf("held PermissionRequest: exit %d, stdout %q, stderr %q; want the decision object", code, out, errOut)
	}
}

// TestHookFailsOpen covers task 2.4: every failure prints nothing, exits 0,
// and writes stderr only under the debug variable.
func TestHookFailsOpen(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respNote)) })
	refused := freePort(t)

	tests := []struct {
		name     string
		setup    func(t *testing.T, dir string)
		stdin    func() io.Reader
		args     []string
		wantSent bool
	}{
		{name: "no runtime file", setup: func(*testing.T, string) {}},
		{name: "runtime dir without server.json", setup: func(t *testing.T, dir string) {
			if _, err := ensureRuntimeDir(dir); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "garbage server.json", setup: func(t *testing.T, dir string) {
			p, err := ensureRuntimeDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p.serverJSON, []byte("not json"), fileMode); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "server.json is a directory", setup: func(t *testing.T, dir string) {
			p, err := ensureRuntimeDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p.serverJSON, dirMode); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "port 0 recorded", setup: func(t *testing.T, dir string) { writeRuntimeFile(t, dir, "127.0.0.1", 0) }},
		{name: "port out of range", setup: func(t *testing.T, dir string) { writeRuntimeFile(t, dir, "127.0.0.1", 70000) }},
		{name: "refused connection", setup: func(t *testing.T, dir string) { writeRuntimeFile(t, dir, "127.0.0.1", refused) }},
		{name: "oversized payload", setup: func(t *testing.T, dir string) { writeRuntimeFile(t, dir, "127.0.0.1", srv.port) },
			stdin: func() io.Reader { return bytes.NewReader(bytes.Repeat([]byte("x"), 2<<20)) }},
		{name: "unknown harness", setup: func(t *testing.T, dir string) { writeRuntimeFile(t, dir, "127.0.0.1", srv.port) },
			args: []string{"--harness", "nope"}},
		{name: "bad flag", setup: func(t *testing.T, dir string) { writeRuntimeFile(t, dir, "127.0.0.1", srv.port) },
			args: []string{"--nope"}},
		{name: "extra argument", setup: func(t *testing.T, dir string) { writeRuntimeFile(t, dir, "127.0.0.1", srv.port) },
			args: []string{"extra"}},
	}
	for _, debug := range []bool{false, true} {
		for _, tt := range tests {
			name := tt.name
			if debug {
				name += " with debug"
			}
			t.Run(name, func(t *testing.T) {
				if debug {
					t.Setenv(hookDebugEnv, "1")
				} else {
					t.Setenv(hookDebugEnv, "")
				}
				dir := t.TempDir()
				tt.setup(t, dir)
				stdin := io.Reader(strings.NewReader(postToolUse))
				if tt.stdin != nil {
					stdin = tt.stdin()
				}
				before := len(srv.requests())
				code, out, errOut := hookRun(t, dir, stdin, tt.args...)
				if code != exitOK {
					t.Errorf("exit = %d, want 0", code)
				}
				if out != "" {
					t.Errorf("stdout = %q, want empty", out)
				}
				if sent := len(srv.requests()) > before; sent != tt.wantSent {
					t.Errorf("payload sent = %v, want %v", sent, tt.wantSent)
				}
				switch {
				case !debug && errOut != "":
					t.Errorf("stderr = %q without %s=1, want empty", errOut, hookDebugEnv)
				case debug && !strings.Contains(errOut, " hook: "):
					t.Errorf("stderr = %q with %s=1, want a diagnostic", errOut, hookDebugEnv)
				}
			})
		}
	}
}

// TestHookIgnoresRecordedHost covers the tampered runtime file scenario: the
// recorded host is never dialled; 127.0.0.1 on the recorded port is.
func TestHookIgnoresRecordedHost(t *testing.T) {
	t.Setenv(hookDebugEnv, "")
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respNote)) })
	for _, host := range []string{"10.1.2.3", "192.0.2.1", "example.com", "0.0.0.0", "::1", "evil.example:80"} {
		t.Run(host, func(t *testing.T) {
			dir := t.TempDir()
			writeRuntimeFile(t, dir, host, srv.port)
			before := len(srv.requests())
			code, out, errOut := hookRun(t, dir, strings.NewReader(postToolUse))
			if code != exitOK || errOut != "" {
				t.Fatalf("exit %d, stderr %q", code, errOut)
			}
			if out != respNote {
				t.Errorf("stdout = %q, want the loopback server's answer", out)
			}
			reqs := srv.requests()
			if len(reqs) != before+1 {
				t.Fatalf("loopback server got %d requests, want 1", len(reqs)-before)
			}
			if want := "127.0.0.1:" + strconv.Itoa(srv.port); reqs[len(reqs)-1].host != want {
				t.Errorf("Host = %q, want %q", reqs[len(reqs)-1].host, want)
			}
		})
	}
}

func TestHookExactLimitIsForwarded(t *testing.T) {
	t.Setenv(hookDebugEnv, "")
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	payload := bytes.Repeat([]byte(" "), 1<<20)
	copy(payload, postToolUse)
	code, out, _ := hookRun(t, dir, bytes.NewReader(payload))
	if code != exitOK || out != respEmptyObject {
		t.Fatalf("exit %d, stdout %q", code, out)
	}
	reqs := srv.requests()
	if len(reqs) != 1 || !bytes.Equal(reqs[0].body, payload) {
		t.Fatalf("server did not receive the 1 MiB payload unchanged")
	}
}

// TestHookStdinNeverCloses: a harness that never closes stdin cannot hold
// the forwarder past its budget.
func TestHookStdinNeverCloses(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	pr, pw := io.Pipe()
	t.Cleanup(func() { _ = pw.Close() })
	go func() { _, _ = pw.Write([]byte(`{"hook_event_name":"PermissionRequest"`)) }()

	cfg := defaultHookConfig()
	cfg.observational = 200 * time.Millisecond
	var out lockedBuffer
	start := time.Now()
	forwardHook(context.Background(), env{dir: dir, stdin: pr, stdout: &out, stderr: io.Discard}, cfg)
	if d := time.Since(start); d > time.Second {
		t.Errorf("returned after %s, want about 200ms", d)
	}
	if out.String() != "" || len(srv.requests()) != 0 {
		t.Errorf("stdout %q, %d requests; want nothing", out.String(), len(srv.requests()))
	}
}

func TestHookCancelledContext(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	var out lockedBuffer
	start := time.Now()
	forwardHook(ctx, env{dir: dir, stdin: strings.NewReader(permissionRq), stdout: &out, stderr: io.Discard}, defaultHookConfig())
	if d := time.Since(start); d > time.Second {
		t.Errorf("returned after %s; a signal must end the forwarder at once", d)
	}
	if out.String() != "" {
		t.Errorf("stdout = %q, want empty", out.String())
	}
}

func TestHookHelp(t *testing.T) {
	code, out, errOut := hookRun(t, t.TempDir(), nil, "-h")
	if code != exitOK || out != "" || !strings.Contains(errOut, "-harness") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// --- the real binary ---------------------------------------------------------

// runHookBin runs the built binary's hook command with stdin and env extra.
func runHookBin(t *testing.T, dir string, stdin []byte, extraEnv ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "hook")
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(stdin)
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, hookDebugEnv+"=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, extraEnv...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	start := time.Now()
	err := cmd.Run()
	r := result{stdout: out.String(), stderr: errOut.String(), elapsed: time.Since(start)}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		r.code = ee.ExitCode()
	default:
		t.Fatalf("run hook: %v", err)
	}
	return r
}

func TestBinaryHookNoServer(t *testing.T) {
	r := runHookBin(t, t.TempDir(), []byte(postToolUse))
	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want 0 and silence", r.code, r.stdout, r.stderr)
	}
	r = runHookBin(t, t.TempDir(), []byte(postToolUse), hookDebugEnv+"=1")
	if r.code != 0 || r.stdout != "" || strings.Count(r.stderr, "\n") != 1 {
		t.Errorf("debug: exit %d, stdout %q, stderr %q; want 0, empty, one line", r.code, r.stdout, r.stderr)
	}
}

func TestBinaryHookRoundTrip(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respNote)) })
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	payload := loadHookFixtures(t)["post-tool-use-bash-subagent.json"]
	if payload == nil {
		t.Fatal("fixture post-tool-use-bash-subagent.json is missing")
	}
	r := runHookBin(t, dir, payload)
	if r.code != 0 || r.stdout != respNote || r.stderr != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	reqs := srv.requests()
	if len(reqs) != 1 || !bytes.Equal(reqs[0].body, payload) {
		t.Fatal("server did not get the fixture unchanged")
	}
	t.Logf("binary round trip: %s", r.elapsed)
}

// writeRuntimeRecord writes record verbatim as dir's server.json, through the
// same 0600 atomic writer serve uses.
func writeRuntimeRecord(t *testing.T, dir, record string) {
	t.Helper()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(p.serverJSON, []byte(record)); err != nil {
		t.Fatal(err)
	}
}

// hookSendsNothing pipes payload into `hook` in dir, first silent, then with
// SPECWAVE_DEBUG=1, and checks that srv received nothing, stdout is empty,
// the exit code is 0, stderr is empty without debug, and with debug it is one
// `specwave hook:` line saying nothing was forwarded and naming want.
func hookSendsNothing(t *testing.T, dir string, srv *fakeHookServer, payload, want string) {
	t.Helper()
	before := len(srv.requests())
	t.Setenv(hookDebugEnv, "")
	code, out, errOut := hookRun(t, dir, strings.NewReader(payload))
	if code != exitOK || out != "" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q; want 0 and silence", code, out, errOut)
	}
	t.Setenv(hookDebugEnv, "1")
	code, out, errOut = hookRun(t, dir, strings.NewReader(payload))
	t.Setenv(hookDebugEnv, "")
	if code != exitOK || out != "" {
		t.Errorf("debug: exit %d, stdout %q; want 0 and nothing", code, out)
	}
	prefix := brand.Name + " hook: "
	if lines := strings.Split(strings.TrimSuffix(errOut, "\n"), "\n"); len(lines) != 1 ||
		!strings.HasPrefix(lines[0], prefix) || !strings.Contains(lines[0], "nothing forwarded") ||
		!strings.Contains(lines[0], want) {
		t.Errorf("debug stderr = %q; want one %q line saying nothing was forwarded and naming %q", errOut, prefix, want)
	}
	if n := len(srv.requests()) - before; n != 0 {
		t.Errorf("listener got %d requests, want none", n)
	}
}

// TestHookRefusesDeadServerPID is the scenario "Recorded server process is
// dead" (ADR-066; SEC-07, SEC-04, FR-06, NFR-05): a crashed server's record
// names a pid that has exited, and whatever listens on its port gets
// nothing, above all no PermissionRequest.
func TestHookRefusesDeadServerPID(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	pid := exitedPID(t)
	// pidInUse, a looser test-only check, is independent of the one under
	// test: if it sees the pid, the OS already reused it.
	if pidInUse(pid) {
		t.Skipf("pid %d was reused before the check", pid)
	}
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":`+strconv.Itoa(pid)+`,"host":"127.0.0.1","port":`+strconv.Itoa(srv.port)+`}`)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respAllow)) })
	hookSendsNothing(t, dir, srv, permissionRq, "pid "+strconv.Itoa(pid))
}

// TestHookRefusesUnusablePID is the scenario "No usable pid recorded"
// (SEC-05, SEC-07, NFR-05).
func TestHookRefusesUnusablePID(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	port := strconv.Itoa(srv.port)
	for _, tt := range []struct{ name, record, want string }{
		{"no pid", `{"host":"127.0.0.1","port":` + port + `}`, "pid 0"},
		{"pid null", `{"pid":null,"port":` + port + `}`, "pid 0"},
		{"pid 0", `{"pid":0,"port":` + port + `}`, "pid 0"},
		{"pid -5", `{"pid":-5,"port":` + port + `}`, "pid -5"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRuntimeRecord(t, dir, tt.record)
			hookSendsNothing(t, dir, srv, permissionRq, tt.want)
			hookSendsNothing(t, dir, srv, postToolUse, tt.want)
		})
	}
}

// TestHookRefusesNonNumericPID: a pid that is not a JSON number makes the
// record unreadable, so nothing is sent either (SEC-05, SEC-07, NFR-05).
func TestHookRefusesNonNumericPID(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":"`+strconv.Itoa(os.Getpid())+`","port":`+strconv.Itoa(srv.port)+`}`)
	hookSendsNothing(t, dir, srv, permissionRq, "parse")
}

// TestHookRefusesPIDOutsideOSRange belongs to the requirement "Forwarder
// sends only to the recorded live server" (ADR-066; SEC-07, SEC-05, NFR-05):
// the pid must name a running process, and no process has a pid beyond the
// OS's range (pid_t is 32 bits on Unix, a DWORD on Windows). The system call
// sees only the low 32 bits, so a liveness check alone would take 4294967296
// as pid 0 (the caller's process group), 4294967295 as -1 (every process the
// user may signal), and 2^32 plus a live pid as that process. A record the
// forwarder did not write (the project tree is not trusted, SEC-05) must not
// get a PermissionRequest to a squatter that way. On a 32-bit int the record
// does not decode, which refuses it too.
func TestHookRefusesPIDOutsideOSRange(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respAllow)) })
	port := strconv.Itoa(srv.port)
	for _, tt := range []struct{ name, pid string }{
		{"low bits 0", "4294967296"},
		{"low bits -1", "4294967295"},
		{"low bits own pid", strconv.FormatInt(1<<32+int64(os.Getpid()), 10)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeRuntimeRecord(t, dir, `{"pid":`+tt.pid+`,"host":"127.0.0.1","port":`+port+`}`)
			hookSendsNothing(t, dir, srv, permissionRq, tt.pid)
		})
	}
}

// TestHookForwardsToLiveServerPID is the scenario "Recorded server process is
// alive" (FR-06): a record naming a running process of this user (the test
// process) is forwarded byte for byte and the contract reply printed, as
// before.
func TestHookForwardsToLiveServerPID(t *testing.T) {
	t.Setenv(hookDebugEnv, "")
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respNote)) })
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":`+strconv.Itoa(os.Getpid())+`,"host":"127.0.0.1","port":`+strconv.Itoa(srv.port)+`}`)
	code, out, errOut := hookRun(t, dir, strings.NewReader(postToolUse))
	if code != exitOK || errOut != "" || out != respNote {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and %q", code, out, errOut, respNote)
	}
	reqs := srv.requests()
	if len(reqs) != 1 || string(reqs[0].body) != postToolUse {
		t.Fatalf("server got %d requests (%+v), want the payload once", len(reqs), reqs)
	}
}

// TestHookTargetChecksPIDBeforeDial: hookTarget asks alive about the recorded
// pid only after the port check, and returns the port only when alive says
// yes; a nil check refuses (SEC-07).
func TestHookTargetChecksPIDBeforeDial(t *testing.T) {
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":4242,"port":5901}`)
	p := pathsFor(dir)
	var asked []int
	yes := func(pid int) bool { asked = append(asked, pid); return true }
	no := func(pid int) bool { asked = append(asked, pid); return false }
	if port, err := hookTarget(p, yes); err != nil || port != 5901 {
		t.Errorf("alive: hookTarget = %d, %v; want 5901", port, err)
	}
	if port, err := hookTarget(p, no); err == nil || port != 0 {
		t.Errorf("not alive: hookTarget = %d, %v; want 0 and an error", port, err)
	}
	if port, err := hookTarget(p, nil); err == nil || port != 0 {
		t.Errorf("nil check: hookTarget = %d, %v; want 0 and an error", port, err)
	}
	if len(asked) != 2 || asked[0] != 4242 || asked[1] != 4242 {
		t.Errorf("alive asked about %v, want [4242 4242]", asked)
	}
	asked = nil
	writeRuntimeRecord(t, dir, `{"pid":4242,"port":0}`)
	if _, err := hookTarget(p, yes); err == nil || len(asked) != 0 {
		t.Errorf("port 0: err %v, alive asked %v; want a refusal before the pid check", err, asked)
	}
}

// TestHookTargetBoundsPIDBeforeCheck: hookTarget itself refuses a pid above
// maxPID without asking alive, so the bound holds whatever check is passed
// in (F1 of fix-forwarder-server-pid; ADR-066, SEC-07). The largest
// in-range pid is still handed to the check.
func TestHookTargetBoundsPIDBeforeCheck(t *testing.T) {
	dir := t.TempDir()
	p := pathsFor(dir)
	var asked []int
	yes := func(pid int) bool { asked = append(asked, pid); return true }
	for _, pid := range []string{"2147483648", "4294967295", "4294967296", strconv.FormatInt(1<<32+int64(os.Getpid()), 10)} {
		asked = nil
		writeRuntimeRecord(t, dir, `{"pid":`+pid+`,"port":5901}`)
		if port, err := hookTarget(p, yes); err == nil || port != 0 || len(asked) != 0 {
			t.Errorf("pid %s: hookTarget = %d, %v, alive asked %v; want 0, an error, and no check", pid, port, err, asked)
		}
	}
	asked = nil
	writeRuntimeRecord(t, dir, `{"pid":2147483647,"port":5901}`)
	if port, err := hookTarget(p, yes); err != nil || port != 5901 || len(asked) != 1 || asked[0] != maxPID {
		t.Errorf("pid 2147483647: hookTarget = %d, %v, alive asked %v; want 5901 and one check", port, err, asked)
	}
}

// TestWithDeadlineRecoversPanic (FR-06, NFR-05; ADR-071): a panic in fn is
// recovered inside withDeadline's goroutine and comes back as an error, so it
// can never end the forwarder with exit 2 and a stack trace, which runHook's
// recover cannot prevent for another goroutine.
func TestWithDeadlineRecoversPanic(t *testing.T) {
	for _, tt := range []struct {
		name  string
		fn    func() (int, error)
		wantS string
	}{
		{"string", func() (int, error) { panic("lookup failed") }, "internal error: lookup failed"},
		{"error", func() (int, error) { panic(errors.New("bad record")) }, "internal error: bad record"},
		{"nil", func() (int, error) { panic(nil) }, "internal error: "},
		{"runtime", func() (int, error) { var m map[string]int; m["x"] = 1; return 0, nil }, "internal error: assignment to entry in nil map"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			v, err := withDeadline(context.Background(), time.Now().Add(5*time.Second), tt.fn)
			if err == nil || v != 0 || !strings.Contains(err.Error(), tt.wantS) {
				t.Errorf("withDeadline = %d, %v; want 0 and an error containing %q", v, err, tt.wantS)
			}
			if d := time.Since(start); d > time.Second {
				t.Errorf("returned after %s; want at once, not at the deadline", d)
			}
		})
	}
	if v, err := withDeadline(context.Background(), time.Now().Add(5*time.Second), func() (int, error) { return 7, nil }); v != 7 || err != nil {
		t.Errorf("no panic: withDeadline = %d, %v; want 7 and no error", v, err)
	}
}

// TestHookTargetPanicFailsOpen is the scenario "Internal failure while
// finding the server" (FR-06, NFR-05; ADR-071): the pid check panics while a
// PermissionRequest is piped in; nothing is forwarded, stdout and stderr are
// empty, and with SPECWAVE_DEBUG=1 one `specwave hook:` line names the
// failure.
func TestHookTargetPanicFailsOpen(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respAllow)) })
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
	for _, debug := range []bool{false, true} {
		cfg := defaultHookConfig()
		cfg.alive = func(int) bool { panic("pid lookup failed") }
		var dbg, out, errOut lockedBuffer
		if debug {
			cfg.debug = &dbg
		}
		forwardHook(context.Background(), env{dir: dir, stdin: strings.NewReader(permissionRq), stdout: &out, stderr: &errOut}, cfg)
		if out.String() != "" || errOut.String() != "" {
			t.Errorf("debug %v: stdout %q, stderr %q; want silence", debug, out.String(), errOut.String())
		}
		if n := len(srv.requests()); n != 0 {
			t.Errorf("debug %v: listener got %d requests, want none", debug, n)
		}
		lines := strings.Split(strings.TrimSuffix(dbg.String(), "\n"), "\n")
		switch {
		case !debug && dbg.String() != "":
			t.Errorf("debug off: diagnostics %q", dbg.String())
		case debug && (len(lines) != 1 || !strings.HasPrefix(lines[0], brand.Name+" hook: ") ||
			!strings.Contains(lines[0], "internal error: pid lookup failed") || !strings.Contains(lines[0], "nothing forwarded")):
			t.Errorf("debug on: diagnostics %q; want one line naming the panic and saying nothing was forwarded", dbg.String())
		}
	}
}
