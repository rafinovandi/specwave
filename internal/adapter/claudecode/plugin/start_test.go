//go:build !windows

package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// buildServer builds the real binary, reporting the plugin's version, into a
// directory of its own and runs it once, so macOS's first-run check of a new
// binary does not land inside the launcher's 1 s version probe.
func buildServer(t *testing.T) (dir, bin string) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "path bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin = filepath.Join(dir, brand.Name)
	build := exec.Command(goTool(), "build", "-trimpath", "-ldflags", "-s -w -X main.version="+pluginVersion(t), "-o", bin, "./cmd/"+brand.Name)
	build.Dir = repoRoot(t)
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), runBudget)
	defer cancel()
	if out, err := exec.CommandContext(ctx, bin, "version").CombinedOutput(); err != nil {
		t.Fatalf("warm up %s: %v\n%s", bin, err, out)
	}
	return dir, bin
}

// promptPayload is the UserPromptSubmit payload the start command gets on
// stdin (and never reads: stdin is closed for serve).
const promptPayload = `{"hook_event_name":"UserPromptSubmit","session_id":"s1","prompt":"hi"}` + "\n"

// startRun runs command through sh -c as Claude Code does on macOS and Linux,
// with CLAUDE_PLUGIN_ROOT and CLAUDE_PROJECT_DIR in the environment and a
// prompt payload on stdin, from a directory below the project root.
func startRun(t *testing.T, s *sandbox, command, project string) (result, time.Duration) {
	t.Helper()
	began := time.Now()
	r := beginRun(t, s, command, project, promptPayload)()
	return r, time.Since(began)
}

// beginRun starts command as startRun does, with payload on stdin, and
// returns a function that waits for it. Two commands begun one after the
// other run at the same time, as the handlers of two hook events can.
func beginRun(t *testing.T, s *sandbox, command, project, payload string) (wait func() result) {
	t.Helper()
	cwd := filepath.Join(project, "sub dir")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), runBudget)
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Env = append(s.env(), "CLAUDE_PLUGIN_ROOT="+s.root, "CLAUDE_PROJECT_DIR="+project)
	cmd.Dir = cwd
	cmd.Stdin = strings.NewReader(payload)
	cmd.WaitDelay = 5 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	began := time.Now()
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	return func() result {
		t.Helper()
		defer cancel()
		err := cmd.Wait()
		if ctx.Err() != nil {
			t.Fatalf("hook command timed out after %v", time.Since(began))
		}
		r := result{stdout: out.String(), stderr: errb.String()}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			r.code = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return r
	}
}

// wantSilent asserts the scenario "Nothing reaches Claude": exit 0 and
// nothing on stdout or stderr.
func wantSilent(t *testing.T, r result) {
	t.Helper()
	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Errorf("result %+v, want exit 0 with empty stdout and stderr", r)
	}
}

type serverRecord struct {
	PID  int    `json:"pid"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

func readServerRecord(t *testing.T, project string) (serverRecord, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(project, brand.DirName, "run", "server.json"))
	if errors.Is(err, os.ErrNotExist) {
		return serverRecord{}, false
	}
	if err != nil {
		t.Fatal(err)
	}
	var rec serverRecord
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("server.json: %v", err)
	}
	return rec, true
}

func alive(pid int) bool { return pid > 0 && syscall.Kill(pid, 0) == nil }

// serverProcesses counts running processes of bin, or -1 when pgrep is
// missing.
func serverProcesses(t *testing.T, bin string) int {
	t.Helper()
	pids, ok := serverPIDs(t, bin)
	if !ok {
		return -1
	}
	return len(pids)
}

// serverPIDs lists the running "serve" processes of bin, and false when
// pgrep is missing. bin lies in the test's own temporary directory, so no
// other server matches it.
func serverPIDs(t *testing.T, bin string) ([]int, bool) {
	t.Helper()
	pgrep, err := exec.LookPath("pgrep")
	if err != nil {
		return nil, false
	}
	// macOS pgrep exits 3 now and then when a process ends during its scan
	// (seen with -count=3), so a fatal exit is retried a few times.
	var out []byte
	for attempt := 1; ; attempt++ {
		out, err = exec.Command(pgrep, "-f", "--", bin+" serve").Output()
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			return nil, true
		}
		if err == nil {
			break
		}
		if attempt == 5 {
			t.Fatalf("pgrep: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	var pids []int
	for _, f := range strings.Fields(string(out)) {
		pid, err := strconv.Atoi(f)
		if err != nil {
			t.Fatalf("pgrep printed %q", f)
		}
		pids = append(pids, pid)
	}
	return pids, true
}

// freePort returns a loopback port that was free a moment ago.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

// healthPID returns the pid that /healthz on port answers with, or 0 after
// reporting the error.
func healthPID(t *testing.T, port int) int {
	t.Helper()
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + "/healthz")
	if err != nil {
		t.Errorf("healthz: %v", err)
		return 0
	}
	defer resp.Body.Close()
	var h struct {
		PID int `json:"pid"`
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("healthz status %d", resp.StatusCode)
		return 0
	}
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Errorf("healthz body: %v", err)
		return 0
	}
	return h.PID
}

// sessionStarted reports whether the project's log of session holds its
// session.start event, waiting up to wait: the server appends an event after
// it has answered the forwarder (ADR-041).
func sessionStarted(t *testing.T, project, session string, wait time.Duration) bool {
	t.Helper()
	path := filepath.Join(project, brand.DirName, "sessions", session, "events.jsonl")
	for deadline := time.Now().Add(wait); ; time.Sleep(20 * time.Millisecond) {
		if b, err := os.ReadFile(path); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				var e struct {
					Kind      string `json:"kind"`
					SessionID string `json:"session_id"`
				}
				if json.Unmarshal([]byte(line), &e) == nil && e.Kind == "session.start" && e.SessionID == session {
					return true
				}
			}
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// TestUserPromptStartSandbox runs the exact UserPromptSubmit start command
// from hooks.json through sh -c with the shipped launcher and the real binary
// on PATH, as a session whose SessionStart hook never ran would. Port 4777 may
// belong to another server, so the sandbox sets SPECWAVE_PORT=0, the
// configuration override serve already reads (docs/CONFIG.md); the command
// text is unchanged. The test stops only the server it started.
// Covers the plugin-packaging scenarios "Plugin installed mid-session",
// "Server already running" and "Nothing reaches Claude" (FR-04, FR-06, G1),
// and FR-04's "two serve calls leave one process" when the SessionStart
// command and the start command run at the same moment (ADR-028, ADR-075).
func TestUserPromptStartSandbox(t *testing.T) {
	f := buildFakes(t)
	command := commandFor(t, "UserPromptSubmit")
	if command != userPromptStart {
		t.Fatalf("UserPromptSubmit command %q, want %q", command, userPromptStart)
	}
	pathDir, bin := buildServer(t)

	t.Run("starts a server, then attaches to it", func(t *testing.T) {
		s := newSandbox(t, "")
		s.writeSums(s.pin(f.good)) // never used: the binary on PATH wins
		s.baseURL = deadURL(t)
		s.pathPre = append(s.pathPre, pathDir)
		s.extra = append(s.extra, strings.ToUpper(brand.Name)+"_PORT=0")
		project := filepath.Join(t.TempDir(), "my project")
		if err := os.MkdirAll(project, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), runBudget)
			defer cancel()
			stop := exec.CommandContext(ctx, bin, "stop")
			stop.Dir = project
			stop.Env = s.env()
			_ = stop.Run()
			if rec, ok := readServerRecord(t, project); ok && alive(rec.PID) {
				_ = syscall.Kill(rec.PID, syscall.SIGKILL)
			}
		})

		// (a) No server: the command starts one for the project.
		r, took := startRun(t, s, command, project)
		wantSilent(t, r)
		t.Logf("start run took %v", took.Round(time.Millisecond))
		rec, ok := readServerRecord(t, project)
		if !ok {
			t.Fatal("no server.json in the project after the start command")
		}
		if !alive(rec.PID) {
			t.Fatalf("server.json names pid %d, which is not running", rec.PID)
		}
		if rec.Port == 0 || rec.Port == 4777 {
			t.Fatalf("server.json port %d, want the free port SPECWAVE_PORT=0 picked", rec.Port)
		}
		resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(rec.Port)) + "/healthz")
		if err != nil {
			t.Fatalf("healthz: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("healthz status %d", resp.StatusCode)
		}

		// (b) Run again, as a later prompt would: it attaches and leaves one
		// server process.
		for i := range 2 {
			r, took := startRun(t, s, command, project)
			wantSilent(t, r)
			t.Logf("attach run %d took %v", i+1, took.Round(time.Millisecond))
		}
		again, ok := readServerRecord(t, project)
		if !ok || again.PID != rec.PID || again.Port != rec.Port {
			t.Errorf("server.json after attaching %+v, want the first server %+v", again, rec)
		}
		if !alive(rec.PID) {
			t.Errorf("server pid %d stopped after the attach runs", rec.PID)
		}
		if n := serverProcesses(t, bin); n != -1 && n != 1 {
			t.Errorf("%d server processes running, want 1", n)
		}
	})

	t.Run("port held by another process", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		s := newSandbox(t, "")
		s.writeSums(s.pin(f.good))
		s.baseURL = deadURL(t)
		s.pathPre = append(s.pathPre, pathDir)
		s.extra = append(s.extra, fmt.Sprintf("%s_PORT=%d", strings.ToUpper(brand.Name), ln.Addr().(*net.TCPAddr).Port))
		project := filepath.Join(t.TempDir(), "my project")
		if err := os.MkdirAll(project, 0o755); err != nil {
			t.Fatal(err)
		}
		r, _ := startRun(t, s, command, project)
		wantSilent(t, r)
		if rec, ok := readServerRecord(t, project); ok && alive(rec.PID) {
			_ = syscall.Kill(rec.PID, syscall.SIGKILL)
			t.Errorf("a server started although the port was taken: %+v", rec)
		}
	})

	// (c) No binary on PATH or in the cache, and the network unavailable.
	t.Run("no binary and offline", func(t *testing.T) {
		s := newSandbox(t, "")
		s.writeSums(s.pin(f.good))
		s.baseURL = deadURL(t)
		project := filepath.Join(t.TempDir(), "my project")
		if err := os.MkdirAll(project, 0o755); err != nil {
			t.Fatal(err)
		}
		r, took := startRun(t, s, command, project)
		wantSilent(t, r)
		if _, ok := readServerRecord(t, project); ok {
			t.Error("server.json written although no binary was available")
		}
		if inv := s.invocations(); len(inv) != 0 {
			t.Errorf("a binary was executed: %v", inv)
		}
		t.Logf("offline run took %v", took.Round(time.Millisecond))
	})

	// FR-04 on the race the start command makes common: SessionStart is
	// async, so a prompt submitted while its serve is still starting (a
	// first-run download, or claude -p) runs the start command at the same
	// moment. Both orders run on a fixed free port, as production's 4777 is
	// fixed, and on port 0, which docs/CONFIG.md allows and which binds a
	// port per start: serve's start lock (cmd/specwave/startlock.go) makes
	// the losing serve wait and attach in both cases. Before that lock, port
	// 0 left two servers (stage 3 finding of start-server-on-first-prompt).
	sessionStart := commandFor(t, "SessionStart")
	for _, c := range []struct {
		promptFirst bool
		zeroPort    bool
	}{{false, false}, {true, false}, {false, true}, {true, true}} {
		promptFirst := c.promptFirst
		order := "SessionStart first"
		if promptFirst {
			order = "first prompt first"
		}
		if c.zeroPort {
			order += ", port 0"
		}
		t.Run("SessionStart and the first prompt at once leave one server, "+order, func(t *testing.T) {
			s := newSandbox(t, "")
			s.writeSums(s.pin(f.good)) // never used: the binary on PATH wins
			s.baseURL = deadURL(t)
			s.pathPre = append(s.pathPre, pathDir)
			port := 0
			if !c.zeroPort {
				port = freePort(t)
			}
			s.extra = append(s.extra, fmt.Sprintf("%s_PORT=%d", strings.ToUpper(brand.Name), port))
			project := filepath.Join(t.TempDir(), "my project")
			if err := os.MkdirAll(project, 0o755); err != nil {
				t.Fatal(err)
			}
			before, havePgrep := serverPIDs(t, bin)
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), runBudget)
				defer cancel()
				stop := exec.CommandContext(ctx, bin, "stop")
				stop.Dir = project
				stop.Env = s.env()
				_ = stop.Run()
				// Every server this case left, recorded or not.
				now, _ := serverPIDs(t, bin)
				for _, pid := range now {
					if !slices.Contains(before, pid) {
						_ = syscall.Kill(pid, syscall.SIGKILL)
					}
				}
			})

			const session = "s-race"
			sessionPayload := `{"hook_event_name":"SessionStart","session_id":"` + session + `","source":"startup"}` + "\n"
			var waitStart, waitPrompt func() result
			if promptFirst {
				waitPrompt = beginRun(t, s, command, project, promptPayload)
				waitStart = beginRun(t, s, sessionStart, project, sessionPayload)
			} else {
				waitStart = beginRun(t, s, sessionStart, project, sessionPayload)
				waitPrompt = beginRun(t, s, command, project, promptPayload)
			}
			started, prompted := waitStart(), waitPrompt()

			// The start command: nothing reaches Claude (FR-06).
			wantSilent(t, prompted)
			// SessionStart: exit 0, no stderr, and on stdout nothing or the
			// forwarder's one JSON object (plain stdout becomes context).
			if started.code != 0 || started.stderr != "" {
				t.Errorf("SessionStart command %+v, want exit 0 and no stderr", started)
			}
			if out := strings.TrimSpace(started.stdout); out != "" && (!strings.HasPrefix(out, "{") || !json.Valid([]byte(out))) {
				t.Errorf("SessionStart stdout %q, want nothing or one JSON object", started.stdout)
			}

			// FR-04: one server for the project, the one server.json names.
			rec, ok := readServerRecord(t, project)
			if !ok {
				t.Fatal("no server.json after both commands")
			}
			if !alive(rec.PID) || rec.Port <= 0 || (port != 0 && rec.Port != port) {
				t.Fatalf("server.json %+v, want a live pid on port %d", rec, port)
			}
			if pid := healthPID(t, rec.Port); pid != rec.PID {
				t.Errorf("/healthz on port %d answers for pid %d, server.json names %d", rec.Port, pid, rec.PID)
			}
			if havePgrep {
				// A serve that lost the race exits within its own bounded wait.
				var added []int
				for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(50 * time.Millisecond) {
					now, _ := serverPIDs(t, bin)
					added = slices.DeleteFunc(now, func(pid int) bool { return slices.Contains(before, pid) })
					if len(added) == 1 || time.Now().After(deadline) {
						break
					}
				}
				if len(added) != 1 || added[0] != rec.PID {
					t.Errorf("server processes started %v, want only the recorded pid %d", added, rec.PID)
				}
			}

			// ADR-028: SessionStart still forwards its payload to that server.
			if !sessionStarted(t, project, session, 5*time.Second) {
				t.Errorf("no session.start for %s in the project's log: the SessionStart payload did not reach the server", session)
			}
		})
	}
}
