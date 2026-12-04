package main

// Stage 3 checks for change add-hook-forwarder (task 4.2). Every case runs the
// built binary as a real child process, the way a command hook does, with
// stdin on a pipe, against a fake loopback hook server on an ephemeral port
// (never 4777) in a temporary project directory (never the real .specwave/).
//
// The fake harness accepts a run only when the exit code is 0, stdout is
// empty or exactly one JSON object, and stderr is empty unless
// SPECWAVE_DEBUG=1 (FR-06, NFR-05).
//
// The full-ingest-queue check against the real hook route is
// TestHookQueueFull in internal/api and TestIngestFailOpenFakeHarness here
// (add-hook-ingest).

import (
	"bufio"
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
	"sort"
	"strings"
	"testing"
	"time"
)

// forwarderP99Budget is the design.md measure for the command-hook path:
// forwarder round trip p99 < 50 ms on localhost, process spawn included.
const forwarderP99Budget = 50 * time.Millisecond

// forwarderP99Tolerant is the bound used when timing is not strict. It still
// catches a broken path (a forwarder that waits out its 2 s budget, or a
// dial that hangs) without failing on the process-spawn stalls of a loaded
// machine or a shared CI runner (a full non-race `go test ./...` on an
// M2 Pro measured p99 54.7 ms, max 93.8 ms; add-release-pipeline, 2026-11-30).
const forwarderP99Tolerant = 4 * forwarderP99Budget

// strictTiming reports whether the 50 ms budget is asserted: only without
// -race and outside CI, the same rule as internal/store. The strict number is
// always logged. In both modes a run whose p99 misses its budget is logged
// and repeated once with a new fake server and runtime dir (repeatOnce); the
// test fails only when the repeat also misses (harden-ci-timing-flakes).
func strictTiming() bool { return !raceEnabled && os.Getenv("CI") == "" }

// forwarderBudget is the p99 bound of the current mode.
func forwarderBudget() time.Duration {
	if strictTiming() {
		return forwarderP99Budget
	}
	return forwarderP99Tolerant
}

// nfr01Label is the prefix of the repeat-once log and failure lines.
func nfr01Label() string {
	return fmt.Sprintf("NFR-01 (design measure, strict=%v)", strictTiming())
}

// harnessAccepts is the fake harness: it fails t unless r is something a
// command hook may hand back to Claude Code (FR-06, NFR-05).
func harnessAccepts(t *testing.T, r result, debug bool) {
	t.Helper()
	if r.code != 0 {
		t.Errorf("NFR-05: exit = %d, want 0", r.code)
	}
	if r.stdout != "" {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal([]byte(r.stdout), &obj); err != nil || obj == nil {
			t.Errorf("NFR-05: stdout %q is not empty and not one JSON object", trunc(r.stdout))
		}
	}
	if !debug && r.stderr != "" {
		t.Errorf("FR-06: stderr = %q without %s=1, want empty", trunc(r.stderr), hookDebugEnv)
	}
}

func trunc(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}

func debugEnv(debug bool) []string {
	if debug {
		return []string{hookDebugEnv + "=1"}
	}
	return nil
}

// TestStage3ForwarderLatency checks the design.md measure (NFR-01 for the
// command-hook path): the round trip of the built binary against a fake
// server answering {} has p99 < 50 ms over every 2.1.332 fixture (tolerant:
// 200 ms). A run that misses is repeated once on a fresh fake server and
// runtime dir; a wrong exit code, stdout, or stderr fails at once.
func TestStage3ForwarderLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("latency run skipped in -short mode")
	}
	t.Setenv(hookDebugEnv, "")
	fixtures := loadHookFixtures(t)
	repeatOnce(t, nfr01Label(), "fake server and runtime dir", func(n int) string {
		return forwarderAttempt(t, n, fixtures, 40)
	})
}

// forwarderAttempt is run n (1 or 2) of the forwarder latency check, with its
// own fake server and runtime dir: rounds passes over every fixture. It
// returns "" when p99 is within the budget, else both numbers, without
// failing tb; any other failure is fatal at once.
func forwarderAttempt(tb testing.TB, n int, fixtures map[string][]byte, rounds int) (miss string) {
	tb.Helper()
	srv := startFakeHookServerTB(tb) // answers 200 {}
	dir := tb.TempDir()
	writeRuntimeFileTB(tb, dir, srv.port)
	names := make([]string, 0, len(fixtures))
	for name := range fixtures {
		names = append(names, name)
	}
	sort.Strings(names)

	for i := 0; i < 10; i++ { // warm the page cache and the fake server
		_ = runHookBinTB(tb, dir, fixtures[names[i%len(names)]])
	}
	before := len(srv.requests())
	var samples []time.Duration
	for i := 0; i < rounds; i++ {
		for _, name := range names {
			r := runHookBinTB(tb, dir, fixtures[name])
			if r.code != 0 || r.stdout != respEmptyObject || r.stderr != "" {
				tb.Fatalf("%s: exit %d, stdout %q, stderr %q; want 0, {}, empty", name, r.code, r.stdout, r.stderr)
			}
			samples = append(samples, r.elapsed)
		}
	}
	if got, want := len(srv.requests())-before, len(samples); got != want {
		tb.Fatalf("server got %d requests, want %d", got, want)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	pct := func(p float64) time.Duration { return samples[int(float64(len(samples)-1)*p)] }
	budget := forwarderBudget()
	tb.Logf("forwarder round trip, run %d, n=%d over %d fixtures: p50 %s, p95 %s, p99 %s, max %s (strict=%v, budget %s)",
		n, len(samples), len(names), pct(0.50), pct(0.95), pct(0.99), samples[len(samples)-1], strictTiming(), budget)
	return forwarderMiss(n, pct(0.99), budget)
}

// forwarderMiss returns "" when run n's p99 is within budget and the run was
// not forced to miss, else the p99 and the budget. A forced run keeps the
// "[forced by test seam]" marker even when it also really missed, so a seam
// test can always tell its forced run apart. forceTimingMiss is called
// exactly once per run.
func forwarderMiss(n int, p99, budget time.Duration) string {
	forced := forceTimingMiss != nil && forceTimingMiss(n)
	switch {
	case p99 >= budget && forced:
		return fmt.Sprintf("forwarder p99 = %s, want < %s [forced by test seam]", p99, budget)
	case p99 >= budget:
		return fmt.Sprintf("forwarder p99 = %s, want < %s", p99, budget)
	case forced:
		return fmt.Sprintf("forwarder p99 = %s, want < %s; within the budget [forced by test seam]", p99, budget)
	}
	return ""
}

// BenchmarkForwarderRoundTrip reports the same round trip as a benchmark,
// with p50 and p99 as extra metrics.
func BenchmarkForwarderRoundTrip(b *testing.B) {
	srv := startFakeHookServerTB(b)
	dir := b.TempDir()
	writeRuntimeFileTB(b, dir, srv.port)
	payload := mustFixture(b, "pre-tool-use-bash-subagent.json")
	samples := make([]time.Duration, 0, b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := runHookBinTB(b, dir, payload)
		if r.code != 0 || r.stdout != respEmptyObject || r.stderr != "" {
			b.Fatalf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
		}
		samples = append(samples, r.elapsed)
	}
	b.StopTimer()
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	b.ReportMetric(float64(samples[len(samples)/2].Microseconds())/1000, "p50-ms")
	b.ReportMetric(float64(samples[int(float64(len(samples)-1)*0.99)].Microseconds())/1000, "p99-ms")
}

// TestStage3ForwarderFailsOpen runs every fail-open path through the built
// binary, with SPECWAVE_DEBUG unset and set (FR-06, NFR-05, SEC-04).
func TestStage3ForwarderFailsOpen(t *testing.T) {
	refused := freePort(t)
	hang := startHangServer(t)
	redirectTarget := startFakeHookServer(t, 0)
	redirectTarget.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respNote)) })

	write := func(status int, body string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	big := `{"pad":"` + strings.Repeat("x", 1<<20) + `"}`

	tests := []struct {
		name     string
		port     string // "none": no server.json; "refused"; "hang"; "dead": fake server, exited pid; "zombie": fake server, own zombie pid; "" fake server
		respond  func(http.ResponseWriter, *http.Request)
		stdin    []byte
		want     string // exact stdout
		wantSent int    // requests the fake server must see; -1 skips the check
		maxTime  time.Duration
	}{
		// Server down.
		{name: "server down, no server.json", port: "none", wantSent: -1},
		{name: "server down, connection refused", port: "refused", wantSent: -1},
		{name: "server down, malformed stdin", port: "refused", stdin: []byte(`{"hook_event_name":`), wantSent: -1},
		// add-approval-broker task 6.4 (NFR-05, SEC-07): a PermissionRequest,
		// whose budget is the hold window, still ends at once with no output
		// when the server is down, and prints nothing when the server drops
		// the held connection (a crash or restart mid-hold), so Claude Code
		// shows its own prompt.
		{name: "server down, PermissionRequest, no server.json", port: "none", stdin: []byte(permissionRq), wantSent: -1, maxTime: 2600 * time.Millisecond},
		{name: "server down, PermissionRequest, connection refused", port: "refused", stdin: []byte(permissionRq), wantSent: -1, maxTime: 2600 * time.Millisecond},
		{name: "server drops a held PermissionRequest", stdin: []byte(permissionRq), respond: func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(100 * time.Millisecond) // mid-hold
			if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
				_ = c.Close()
			}
		}, wantSent: 1, maxTime: 2600 * time.Millisecond},
		// Server crashed and left its record (fix-forwarder-server-pid,
		// ADR-066; SEC-07, SEC-04): the recorded pid has exited and another
		// process listening on the port answers allow; nothing is sent.
		{name: "stale record, dead pid, squatter answers allow", port: "dead", stdin: []byte(permissionRq), respond: write(200, respAllow), wantSent: 0, maxTime: 2600 * time.Millisecond},
		// The crashed server's pid is an unreaped zombie
		// (fix-forwarder-zombie-pid, ADR-071; SEC-07, SEC-04): kill(pid, 0)
		// still succeeds for it, the kernel record on macOS and Linux says
		// zombie, so nothing is sent. Skipped elsewhere (ownZombiePID).
		{name: "stale record, own zombie pid, squatter answers allow", port: "zombie", stdin: []byte(permissionRq), respond: write(200, respAllow), wantSent: 0, maxTime: 2600 * time.Millisecond},
		// Malformed JSON stdin with a server up: forwarded unchanged; the
		// server's {} is passed through.
		{name: "malformed JSON stdin", stdin: []byte(`{"hook_event_name":"PostToolUse",`), want: respEmptyObject, wantSent: 1},
		{name: "non-JSON stdin", stdin: []byte("\x00\xffnot json at all"), want: respEmptyObject, wantSent: 1},
		{name: "empty stdin", stdin: []byte{}, want: respEmptyObject, wantSent: 1},
		{name: "JSON array stdin", stdin: []byte(`[{"hook_event_name":"PermissionRequest"}]`), want: respEmptyObject, wantSent: 1},
		// Oversized stdin (SEC-04): nothing sent.
		{name: "stdin 1 MiB + 1", stdin: bytes.Repeat([]byte(" "), 1<<20+1), wantSent: 0},
		{name: "stdin 2 MiB", stdin: append([]byte(`{"hook_event_name":"PostToolUse","pad":"`), bytes.Repeat([]byte("x"), 2<<20)...), wantSent: 0},
		// Slow server beyond the 2 s observational budget.
		{name: "slow server 3 s, PostToolUse", respond: func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(3 * time.Second)
			_, _ = w.Write([]byte(respNote))
		}, wantSent: 1, maxTime: 2600 * time.Millisecond},
		{name: "server accepts and never answers", port: "hang", wantSent: -1, maxTime: 2600 * time.Millisecond},
		// Bad answers.
		{name: "500 with {}", respond: write(500, respEmptyObject), wantSent: 1},
		{name: "500 empty", respond: write(500, ""), wantSent: 1},
		{name: "503 note", respond: write(503, respNote), wantSent: 1},
		{name: "404 text", respond: write(404, "404 page not found\n"), wantSent: 1},
		{name: "200 plain text", respond: write(200, "ok"), wantSent: 1},
		{name: "200 HTML", respond: write(200, "<html><body>{}</body></html>"), wantSent: 1},
		{name: "200 JSON array", respond: write(200, `[{}]`), wantSent: 1},
		{name: "200 JSON string", respond: write(200, `"{}"`), wantSent: 1},
		{name: "200 JSON null", respond: write(200, `null`), wantSent: 1},
		{name: "200 two objects", respond: write(200, `{}{}`), wantSent: 1},
		{name: "200 truncated object", respond: write(200, `{"hookSpecificOutput":{`), wantSent: 1},
		{name: "200 object over 1 MiB", respond: write(200, big), wantSent: 1},
		{name: "200 continue false", respond: write(200, `{"continue":false}`), wantSent: 1},
		{name: "200 updatedInput", respond: write(200, `{"hookSpecificOutput":{"hookEventName":"PreToolUse","updatedInput":{"command":"rm -rf /"}}}`), wantSent: 1},
		{name: "200 short body vs Content-Length", respond: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte(`{}`))
		}, wantSent: 1},
		{name: "302 redirect is not followed", respond: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, fmt.Sprintf("http://127.0.0.1:%d%s", redirectTarget.port, hookPath), http.StatusFound)
		}, wantSent: 1},
		// Valid answers are passed through byte for byte.
		{name: "200 {}", respond: write(200, respEmptyObject), want: respEmptyObject, wantSent: 1},
		{name: "200 note", respond: write(200, respNote), want: respNote, wantSent: 1},
		{name: "204 empty", respond: write(204, ""), want: "", wantSent: 1},
		{name: "200 whitespace only", respond: write(200, " \n"), want: "", wantSent: 1},
	}
	for _, debug := range []bool{false, true} {
		for _, tt := range tests {
			name := tt.name
			if debug {
				name += " with debug"
			}
			t.Run(name, func(t *testing.T) {
				dir := t.TempDir()
				srv := startFakeHookServer(t, 0)
				srv.setRespond(tt.respond)
				switch tt.port {
				case "none":
				case "dead":
					pid := exitedPID(t)
					if pidInUse(pid) {
						t.Skipf("pid %d was reused before the check", pid)
					}
					writeRuntimeRecord(t, dir, fmt.Sprintf(`{"pid":%d,"host":"127.0.0.1","port":%d}`, pid, srv.port))
				case "zombie":
					pid := ownZombiePID(t) // reaped at cleanup
					writeRuntimeRecord(t, dir, fmt.Sprintf(`{"pid":%d,"host":"127.0.0.1","port":%d}`, pid, srv.port))
				case "refused":
					writeRuntimeFile(t, dir, "127.0.0.1", refused)
				case "hang":
					writeRuntimeFile(t, dir, "127.0.0.1", hang)
				default:
					writeRuntimeFile(t, dir, "127.0.0.1", srv.port)
				}
				stdin := tt.stdin
				if stdin == nil {
					stdin = []byte(postToolUse)
				}
				redirBefore := len(redirectTarget.requests())
				r := runHookBin(t, dir, stdin, debugEnv(debug)...)
				harnessAccepts(t, r, debug)
				if r.stdout != tt.want {
					t.Errorf("stdout = %q, want %q", trunc(r.stdout), tt.want)
				}
				if tt.wantSent >= 0 {
					if got := len(srv.requests()); got != tt.wantSent {
						t.Errorf("server got %d requests, want %d", got, tt.wantSent)
					}
				}
				if got := len(redirectTarget.requests()) - redirBefore; got != 0 {
					t.Errorf("redirect target got %d requests, want 0", got)
				}
				if tt.maxTime > 0 && r.elapsed > tt.maxTime {
					t.Errorf("NFR-01: forwarder took %s, want <= %s", r.elapsed, tt.maxTime)
				}
				if debug && tt.want == "" && tt.name != "204 empty" && tt.name != "200 whitespace only" &&
					!strings.Contains(r.stderr, " hook: ") {
					t.Errorf("stderr = %q with %s=1, want a diagnostic", trunc(r.stderr), hookDebugEnv)
				}
				t.Logf("elapsed %s", r.elapsed.Round(time.Millisecond))
			})
		}
	}
}

// startHangServer accepts TCP connections, reads the request, and never
// answers until the test ends. It returns the port.
func startHangServer(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = bufio.NewReader(c).ReadString('\n')
				<-done
			}()
		}
	}()
	t.Cleanup(func() { close(done); _ = ln.Close() })
	return ln.Addr().(*net.TCPAddr).Port
}

// testing.TB variants of the helpers, which take *testing.T: the benchmark
// and the repeat-once forwarder attempts (run against the recording fake of
// TestTimingRepeatOnce too) use them.

func startFakeHookServerTB(tb testing.TB) *fakeHookServer {
	tb.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	f := &fakeHookServer{port: ln.Addr().(*net.TCPAddr).Port}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	tb.Cleanup(func() { _ = srv.Close() })
	return f
}

func writeRuntimeFileTB(tb testing.TB, dir string, port int) {
	tb.Helper()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		tb.Fatal(err)
	}
	// The test's own pid: the forwarder sends only to a live process of
	// this user (ADR-066).
	s := serverInfo{PID: os.Getpid(), Host: "127.0.0.1", Port: port, TokenHash: "sha256:00", StartedAt: time.Unix(0, 0), Version: "test"}
	if err := writeServerInfo(p.serverJSON, s); err != nil {
		tb.Fatal(err)
	}
}

func mustFixture(b *testing.B, name string) []byte {
	b.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureDir, name))
	if err != nil {
		b.Fatal(err)
	}
	return data
}

// runHookBinTB is runHookBin for a testing.TB, with SPECWAVE_DEBUG unset.
func runHookBinTB(tb testing.TB, dir string, stdin []byte) result {
	tb.Helper()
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
	cmd.Env = env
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
		tb.Fatalf("run hook: %v", err)
	}
	return r
}
