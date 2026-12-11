package main

// Tests of replace-older-server (FR-04, FR-06, NFR-05; design D1 to D9):
// serve replaces this project's live server when its /healthz version is
// older than the binary's own, through the stop sequence of "stop", under
// the start lock, and fails open.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
)

// TestRunningServerUsesHealthzVersion (task 2.3): the decision reads the
// live /healthz version, not the record's.
func TestRunningServerUsesHealthzVersion(t *testing.T) {
	dir := t.TempDir()
	f := startFakeServer(t, dir, "0.1.0", "exit", true)
	p := pathsFor(dir)
	s, err := readServerInfo(p.serverJSON)
	if err != nil {
		t.Fatal(err)
	}
	s.Version = "0.2.0" // the record claims the binary's own version
	if err := writeServerInfo(p.serverJSON, s); err != nil {
		t.Fatal(err)
	}
	got, st := runningServer(context.Background(), p)
	if st != recordLive || got.PID != f.pid || got.liveVersion != "0.1.0" || got.Version != "0.2.0" {
		t.Fatalf("runningServer = %+v (live %q), %v", got, got.liveVersion, st)
	}

	setVersion(t, "0.2.0")
	sig := recordSignals(t, true, true)
	startInProcess(t, dir, "--port", strconv.Itoa(f.port))
	n := waitRecordNot(t, dir, f.pid)
	f.waitExit(t, 5*time.Second)
	if term, kill := sig.counts(f.pid); term != 1 || kill != 0 || n.PID != os.Getpid() {
		t.Errorf("signals term %d kill %d, record %+v", term, kill, n)
	}
}

// TestServeReplacesOlderServer covers "Plugin upgrade" (foreground and
// --quiet, task 3.1) and the interactive stdout line (task 3.2): the old
// pid gets one SIGTERM, the port is bound again by the new server only
// after the stop, server.json names the new server with a new token hash,
// and /healthz answers the new version on the same port.
func TestServeReplacesOlderServer(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		t.Run(fmt.Sprintf("quiet=%v", quiet), func(t *testing.T) {
			dir := t.TempDir()
			f := startFakeServer(t, dir, "0.1.0", "exit", true)
			setVersion(t, "0.2.0")
			sig := recordSignals(t, true, true)
			args := []string{"--port", strconv.Itoa(f.port)}
			if quiet {
				args = append(args, "--quiet")
			}
			srv := startInProcess(t, dir, args...)
			n := waitRecordNot(t, dir, f.pid)
			f.waitExit(t, 5*time.Second)

			if n.PID != os.Getpid() || n.Port != f.port || n.TokenHash == hashToken(f.token) || n.Version != "0.2.0" {
				t.Errorf("new record %+v", n)
			}
			if h, err := probeHealth(context.Background(), defaultHost, f.port); err != nil || h.Version != "0.2.0" || h.PID != os.Getpid() {
				t.Errorf("healthz %+v %v", h, err)
			}
			if term, kill := sig.counts(f.pid); term != 1 || kill != 0 {
				t.Errorf("old pid signalled term %d kill %d, want 1 and 0", term, kill)
			}
			if term, kill := sig.total(); term != 1 || kill != 0 {
				t.Errorf("signals sent term %d kill %d, want only the old pid's", term, kill)
			}
			if tok, err := readTokenFile(pathsFor(dir).token); err != nil || tok == f.token {
				t.Errorf("token file %v, still the old token: %v", err, tok == f.token)
			}
			out, errOut := srv.stdout.String(), srv.stderr.String()
			if quiet {
				if out != "" || errOut != "" {
					t.Errorf("quiet: stdout %q stderr %q", out, errOut)
				}
				return
			}
			first := fmt.Sprintf("%s: stopped version 0.1.0 (pid %d), starting 0.2.0\n", brand.Name, f.pid)
			if !strings.HasPrefix(out, first) || !strings.Contains(out, first+brand.Name+" running at ") {
				t.Errorf("stdout = %q, want %q then the running line", out, first)
			}
		})
	}
}

// TestServeNeverDowngradesOrGuesses covers "Same version", "Older binary
// meets a newer server", and "Unparseable version" (task 3.1): no signal,
// the command attaches as before, the old server keeps running.
func TestServeNeverDowngradesOrGuesses(t *testing.T) {
	tests := []struct{ server, own string }{
		{"0.2.0", "0.2.0"},
		{"v0.2.0", "0.2.0+build"},
		{"0.2.0", "0.1.0"},
		{"0.2.0", "0.2.0-rc.1"},
		{"dev", "0.2.0"},
		{"", "0.2.0"},
		{"latest", "0.2.0"},
		{"0.1.0", "dev"},
		// A make build (git describe) is a local build, like dev: it is
		// never replaced by a release and never replaces one (review
		// round 1, F1).
		{"v0.2.0-1-g8a7bed4", "0.2.0"},
		{"0.1.0", "v0.2.0-1-g8a7bed4-dirty"},
		// A dirty tree at an exact prerelease tag (review round 2, F2).
		{"v0.2.0-rc.1-dirty", "0.2.0"},
		{"0.1.0", "v0.2.0-rc.1-dirty"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("server %q own %q", tt.server, tt.own), func(t *testing.T) {
			dir := t.TempDir()
			f := startFakeServer(t, dir, tt.server, "exit", true)
			setVersion(t, tt.own)
			sig := recordSignals(t, false, false)
			before, _ := readServerInfo(pathsFor(dir).serverJSON)
			code, out, errOut := runCmd(t, dir, "serve", "--port", "0")
			if code != exitOK || !strings.Contains(out, "already running") || errOut != "" {
				t.Errorf("exit %d stdout %q stderr %q", code, out, errOut)
			}
			code, out, errOut = runCmd(t, dir, "serve", "--detach", "--quiet", "--port", "0")
			if code != exitOK || out != "" || errOut != "" {
				t.Errorf("--detach --quiet: exit %d stdout %q stderr %q", code, out, errOut)
			}
			if term, kill := sig.total(); term != 0 || kill != 0 {
				t.Errorf("signals term %d kill %d, want none", term, kill)
			}
			if !f.alive() {
				t.Error("the running server stopped")
			}
			if after, _ := readServerInfo(pathsFor(dir).serverJSON); after != before {
				t.Errorf("record changed: %+v -> %+v", before, after)
			}
		})
	}
}

// TestServeReplacementSkipsReusedPID covers "Replacement does not touch a
// reused pid": a record whose pid does not answer /healthz with itself is
// stale as before, and no signal is sent to it.
func TestServeReplacementSkipsReusedPID(t *testing.T) {
	dir := t.TempDir()
	f := startFakeServer(t, dir, "0.1.0", "exit", true)
	p := pathsFor(dir)
	s, err := readServerInfo(p.serverJSON)
	if err != nil {
		t.Fatal(err)
	}
	other := exec.Command(os.Args[0], "-test.run=^$")
	other.Env = append(os.Environ(), fakeServerEnv+"=1", fakeVersionEnv+"=0.1.0")
	// A live process of this user that is not the server on the port: the
	// record names it, /healthz on the port answers f's pid.
	s.PID = startedHelperPID(t, other)
	if err := writeServerInfo(p.serverJSON, s); err != nil {
		t.Fatal(err)
	}
	setVersion(t, "0.2.0")
	sig := recordSignals(t, false, false)
	srv := startInProcess(t, dir, "--port", "0")
	n := waitRecordNot(t, dir, s.PID)
	if n.PID != os.Getpid() {
		t.Errorf("record %+v", n)
	}
	if term, kill := sig.total(); term != 0 || kill != 0 {
		t.Errorf("signals term %d kill %d, want none", term, kill)
	}
	if strings.Contains(srv.stdout.String(), "stopped version") {
		t.Errorf("stdout %q", srv.stdout.String())
	}
	if !f.alive() || !pidInUse(s.PID) {
		t.Error("a process that is not the recorded server was stopped")
	}
}

// startedHelperPID starts cmd, a fake server process, and returns its pid;
// it is killed at the end of the test.
func startedHelperPID(t *testing.T, cmd *exec.Cmd) int {
	t.Helper()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-done })
	buf := make([]byte, 16)
	if _, err := out.Read(buf); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// TestServeReplaceFailOpen covers "Old server cannot be stopped" and
// "Interactive serve explains" (tasks 3.2, 4.3; FR-06, NFR-05): the old
// server keeps serving, the hook-started form prints nothing and exits 0,
// the interactive form prints one stderr line naming both versions and
// "specwave stop", and attaches.
func TestServeReplaceFailOpen(t *testing.T) {
	wantLine := fmt.Sprintf("%s serve: the running server is version 0.1.0, this is 0.2.0, and could not be stopped; run %q\n", brand.Name, brand.Name+" stop")
	cases := []struct {
		name               string
		term               string
		passTerm, passKill bool
	}{
		// The signal is refused while the process runs.
		{"signal refused", "exit", false, false},
		// SIGTERM is delivered and ignored; the kill after the wait is refused.
		{"ignores SIGTERM, kill refused", "ignore", true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.passTerm && runtime.GOOS == "windows" {
				t.Skip("terminate is TerminateProcess on Windows")
			}
			setStopWaits(t, 300*time.Millisecond, 200*time.Millisecond)
			dir := t.TempDir()
			f := startFakeServer(t, dir, "0.1.0", c.term, true)
			setVersion(t, "0.2.0")
			sig := recordSignals(t, c.passTerm, c.passKill)
			before, _ := readServerInfo(pathsFor(dir).serverJSON)

			code, out, errOut := runCmdExe(t, context.Background(), dir, binPath, "serve", "--detach", "--quiet", "--port", "0")
			if code != exitOK || out != "" || errOut != "" {
				t.Errorf("--detach --quiet: exit %d stdout %q stderr %q", code, out, errOut)
			}
			code, out, errOut = runCmd(t, dir, "serve", "--port", "0")
			if code != exitOK || errOut != wantLine {
				t.Errorf("interactive: exit %d stderr %q, want %q", code, errOut, wantLine)
			}
			if !strings.Contains(out, "already running") || strings.Contains(out, "stopped version") {
				t.Errorf("interactive stdout %q", out)
			}
			if !f.alive() {
				t.Fatal("the old server stopped answering")
			}
			if after, _ := readServerInfo(pathsFor(dir).serverJSON); after != before {
				t.Errorf("record changed: %+v -> %+v", before, after)
			}
			if tok, err := readTokenFile(pathsFor(dir).token); err != nil || tok != f.token {
				t.Errorf("token file changed: %v", err)
			}
			term, kill := sig.counts(f.pid)
			wantKill := 0
			if c.passTerm {
				wantKill = 2 // one kill per serve, after the wait
			}
			if term != 2 || kill != wantKill {
				t.Errorf("term %d kill %d, want 2 and %d", term, kill, wantKill)
			}
			// A hook POST still reaches the old server (FR-06).
			res, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/v1/hooks/claude-code", f.port), "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode/100 != 2 {
				t.Errorf("hook POST status %d", res.StatusCode)
			}
		})
	}
}

// TestServeReplaceInterrupted (task 3.2, design D6): SIGINT or SIGTERM
// during the stop's wait signals nothing more, removes nothing, prints
// nothing, and exits 1 as an interrupted record check does.
func TestServeReplaceInterrupted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("terminate is TerminateProcess on Windows")
	}
	dir := t.TempDir()
	f := startFakeServer(t, dir, "0.1.0", "ignore", true)
	setVersion(t, "0.2.0")
	sig := recordSignals(t, true, true)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		defer cancel()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if term, _ := sig.counts(f.pid); term == 1 {
				return
			}
		}
	}()
	start := time.Now()
	code, out, errOut := runCmdExe(t, ctx, dir, binPath, "serve", "--detach", "--port", "0")
	if code != exitError || out != "" || errOut != "" {
		t.Errorf("exit %d stdout %q stderr %q", code, out, errOut)
	}
	if d := time.Since(start); d >= stopWait {
		t.Errorf("returned after %s, want before the %s wait ends", d, stopWait)
	}
	if term, kill := sig.counts(f.pid); term != 1 || kill != 0 {
		t.Errorf("term %d kill %d, want 1 and 0", term, kill)
	}
	if s, err := readServerInfo(pathsFor(dir).serverJSON); err != nil || s.PID != f.pid {
		t.Errorf("record %+v %v, want it kept", s, err)
	}
	if _, err := readTokenFile(pathsFor(dir).token); err != nil {
		t.Errorf("token file: %v", err)
	}
	if !f.alive() {
		t.Error("the old server stopped")
	}
}

// TestServeReplaceThenStartFails (task 3.2, design D6): the old server is
// stopped but the new one cannot bind; serve reports it as any failed start.
func TestServeReplaceThenStartFails(t *testing.T) {
	dir := t.TempDir()
	f := startFakeServer(t, dir, "0.1.0", "exit", true)
	_, held := holdPort(t)
	setVersion(t, "0.2.0")
	sig := recordSignals(t, true, true)
	code, out, errOut := runCmd(t, dir, "serve", "--port", strconv.Itoa(held))
	if code != exitError || !strings.Contains(errOut, fmt.Sprintf("port %d", held)) || !strings.Contains(errOut, "in use") {
		t.Errorf("exit %d stderr %q", code, errOut)
	}
	if !strings.Contains(out, "stopped version 0.1.0") {
		t.Errorf("stdout %q", out)
	}
	f.waitExit(t, 5*time.Second)
	if term, _ := sig.counts(f.pid); term != 1 {
		t.Errorf("term %d, want 1", term)
	}
	if _, err := readServerInfo(pathsFor(dir).serverJSON); err == nil {
		t.Error("the old record is still there")
	}
}

// TestServeDetachReplacesSlowServer (task 3.3): in the --detach path the
// parent stops the old server under its lock before it spawns the child;
// the child takes the lock, finds no record, and starts. An old server that
// takes 3 s to exit still fits, because the 2 s detach wait starts at the
// spawn.
func TestServeDetachReplacesSlowServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("terminate is TerminateProcess on Windows")
	}
	dir := t.TempDir()
	cleanupRecorded(t, dir)
	f := startFakeServer(t, dir, "0.1.0", "slow:3s", true)
	exe := versionedBinary(t, "0.2.0")
	setVersion(t, "0.2.0")
	sig := recordSignals(t, true, true)
	start := time.Now()
	code, out, errOut := runCmdExe(t, context.Background(), dir, exe, "serve", "--detach", "--quiet", "--port", strconv.Itoa(f.port))
	elapsed := time.Since(start)
	if code != exitOK || out != "" || errOut != "" {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, errOut)
	}
	if elapsed < 3*time.Second {
		t.Errorf("returned after %s, before the old server could exit", elapsed)
	}
	f.waitExit(t, time.Second)
	s, err := readServerInfo(pathsFor(dir).serverJSON)
	if err != nil || s.PID == f.pid || s.PID == os.Getpid() || s.Port != f.port {
		t.Fatalf("record %+v %v", s, err)
	}
	if h, err := probeHealth(context.Background(), defaultHost, f.port); err != nil || h.PID != s.PID || h.Version != "0.2.0" {
		t.Errorf("healthz %+v %v", h, err)
	}
	if term, kill := sig.counts(f.pid); term != 1 || kill != 0 {
		t.Errorf("term %d kill %d, want 1 and 0", term, kill)
	}
	if pids := startedPIDs(t, dir); len(pids) != 1 || pids[0] != s.PID {
		t.Errorf("servers started %v, want only %d", pids, s.PID)
	}
}

// TestServePortConflictNamesOlderForeignServer (task 3.5): another
// project's older server on the port is named with its version and never
// signalled.
func TestServePortConflictNamesOlderForeignServer(t *testing.T) {
	f := startFakeServer(t, "", "0.1.0", "exit", false)
	dir := t.TempDir()
	setVersion(t, "0.2.0")
	sig := recordSignals(t, false, false)
	code, _, errOut := runCmd(t, dir, "serve", "--port", strconv.Itoa(f.port))
	if code != exitError {
		t.Errorf("exit %d", code)
	}
	for _, want := range []string{fmt.Sprintf("port %d", f.port), "another " + brand.Name + " server", fmt.Sprintf("pid %d", f.pid), "version 0.1.0"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q lacks %q", errOut, want)
		}
	}
	if term, kill := sig.total(); term != 0 || kill != 0 {
		t.Errorf("signals term %d kill %d, want none", term, kill)
	}
	if !f.alive() {
		t.Error("the other project's server stopped")
	}
}

// startDetachedAt runs exe "serve --detach --quiet" plus args in dir and
// returns the live record it leaves. A server it starts that still answers
// for its pid is killed at the end of the test.
func startDetachedAt(t *testing.T, exe, dir string, args ...string) serverInfo {
	t.Helper()
	r := runExe(t, exe, dir, append([]string{"serve", "--detach", "--quiet"}, args...)...)
	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Fatalf("%s serve --detach: exit %d stdout %q stderr %q", filepath.Base(exe), r.code, r.stdout, r.stderr)
	}
	s := waitRecord(t, dir)
	t.Cleanup(func() {
		if h, err := probeHealth(context.Background(), defaultHost, s.Port); err == nil && h.PID == s.PID {
			if p, err := os.FindProcess(s.PID); err == nil {
				_ = p.Kill()
			}
		}
	})
	return s
}

// runExe runs exe to completion in dir.
func runExe(t *testing.T, exe, dir string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.Stdin = nil // as the hook does: </dev/null
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	r := result{stdout: out.String(), stderr: errOut.String()}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		r.code = ee.ExitCode()
	default:
		t.Fatalf("run %v: %v", args, err)
	}
	return r
}

// TestOverlappingStartsReplaceOnce covers "Overlapping hook starts after an
// upgrade" (task 4.1, design D4): a 0.1.0 server and three overlapping
// "serve --detach --quiet --port 0" of 0.2.0. Every call exits 0 with no
// output, exactly one 0.2.0 server remains, no 0.1.0 server, and the old
// pid got one SIGTERM.
func TestOverlappingStartsReplaceOnce(t *testing.T) {
	const starts = 3
	dir := t.TempDir()
	old := startDetachedAt(t, versionedBinary(t, "0.1.0"), dir, "--port", "0")
	newExe := versionedBinary(t, "0.2.0")
	t.Cleanup(func() {
		for _, pid := range startedPIDs(t, dir) {
			if p, err := os.FindProcess(pid); err == nil && pid != old.PID && pidInUse(pid) {
				_ = p.Kill()
			}
		}
	})
	setVersion(t, "0.2.0")
	sig := recordSignals(t, true, true)

	type out struct {
		code           int
		stdout, stderr string
	}
	results := make([]out, starts)
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for i := range starts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			<-gate
			var o, e lockedBuffer
			code := run(ctx, env{dir: dir, exe: newExe, environ: testEnviron(), stdout: &o, stderr: &e}, []string{"serve", "--detach", "--quiet", "--port", "0"})
			results[i] = out{code, o.String(), e.String()}
		}()
	}
	close(gate)
	wg.Wait()

	for i, r := range results {
		if r.code != 0 || r.stdout != "" || r.stderr != "" {
			t.Errorf("start %d: exit %d stdout %q stderr %q", i, r.code, r.stdout, r.stderr)
		}
	}
	waitFor(t, 5*time.Second, "the old server to exit", func() bool { return !pidInUse(old.PID) })
	s := waitRecordNot(t, dir, old.PID)
	if h, err := probeHealth(context.Background(), defaultHost, s.Port); err != nil || h.PID != s.PID || h.Version != "0.2.0" {
		t.Errorf("healthz %+v %v", h, err)
	}
	if term, kill := sig.counts(old.PID); term != 1 || kill != 0 {
		t.Errorf("old pid term %d kill %d, want 1 and 0", term, kill)
	}
	if term, kill := sig.total(); term != 1 || kill != 0 {
		t.Errorf("signals term %d kill %d, want one SIGTERM in all", term, kill)
	}
	// A losing child exits within its lock wait; give it time to log.
	time.Sleep(300 * time.Millisecond)
	var pids, alive []int
	for _, pid := range startedPIDs(t, dir) {
		if pid == old.PID {
			continue // the 0.1.0 server, started before
		}
		pids = append(pids, pid)
		if pidInUse(pid) {
			alive = append(alive, pid)
		}
	}
	if len(pids) != 1 || len(alive) != 1 || alive[0] != s.PID || pids[0] != s.PID {
		t.Errorf("servers started %v, alive %v, want only the recorded pid %d", pids, alive, s.PID)
	}
}

// TestHookStartFailsOpenAgainstUnstoppableServer (task 4.3): the hook's
// "serve --detach --quiet </dev/null >/dev/null 2>&1 || true", run in
// process so the test seam can refuse both signals (a real process cannot
// refuse SIGKILL), against a real 0.1.0 server: exit 0, no output, the old
// server still answers, and a hook POST to it still gets 2xx.
func TestHookStartFailsOpenAgainstUnstoppableServer(t *testing.T) {
	dir := t.TempDir()
	old := startDetachedAt(t, versionedBinary(t, "0.1.0"), dir, "--port", "0")
	setVersion(t, "0.2.0")
	sig := recordSignals(t, false, false)
	var o, e lockedBuffer
	code := run(context.Background(), env{dir: dir, exe: versionedBinary(t, "0.2.0"), environ: testEnviron(), stdin: strings.NewReader(""), stdout: &o, stderr: &e},
		[]string{"serve", "--detach", "--quiet", "--port", "0"})
	if code != exitOK || o.String() != "" || e.String() != "" {
		t.Errorf("exit %d stdout %q stderr %q", code, o.String(), e.String())
	}
	if term, _ := sig.counts(old.PID); term != 1 {
		t.Errorf("term %d, want 1 (refused)", term)
	}
	if h, err := probeHealth(context.Background(), defaultHost, old.Port); err != nil || h.PID != old.PID || h.Version != "0.1.0" {
		t.Fatalf("old server: %+v %v", h, err)
	}
	payload, err := os.ReadFile(filepath.Join("..", "..", "testdata", "hooks", "claude-code", "2.1.332", "stop.json"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/v1/hooks/claude-code", old.Port), "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode/100 != 2 {
		t.Errorf("hook POST status %d", res.StatusCode)
	}
	if s, _ := readServerInfo(pathsFor(dir).serverJSON); s != old {
		t.Errorf("record changed: %+v -> %+v", old, s)
	}
}

// TestStopRecordedInterruptedBeforeSignal (review round 1): a context
// cancelled between the record check and the stop signals nothing and
// removes nothing, so an interrupted serve never stops the old server only
// to start nothing.
func TestStopRecordedInterruptedBeforeSignal(t *testing.T) {
	dir := t.TempDir()
	f := startFakeServer(t, dir, "0.1.0", "exit", true)
	p := pathsFor(dir)
	s, st := runningServer(context.Background(), p)
	if st != recordLive {
		t.Fatalf("runningServer = %v", st)
	}
	sig := recordSignals(t, true, true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := stopRecorded(ctx, p, s, nil); !errors.Is(err, errStopInterrupted) {
		t.Errorf("stopRecorded = %v, want errStopInterrupted", err)
	}
	if term, kill := sig.total(); term != 0 || kill != 0 {
		t.Errorf("signals term %d kill %d, want none", term, kill)
	}
	if after, err := readServerInfo(p.serverJSON); err != nil || after.PID != f.pid {
		t.Errorf("record %+v %v, want it kept", after, err)
	}
	if !f.alive() {
		t.Error("the server stopped")
	}
}

// TestReplacementPort (review round 1): the replacing server binds the old
// server's port unless --port, SPECWAVE_PORT, or a config file sets one, so
// a server started by hand with --port keeps its port even while another
// project holds the default one.
func TestReplacementPort(t *testing.T) {
	const old = 51234
	tests := []struct {
		name    string
		environ []string
		file    string
		flags   []config.Flag
		want    int
	}{
		{"default", nil, "", nil, old},
		{"flag", nil, "", []config.Flag{{Key: config.KeyPort, Name: "--port", Value: "5001"}}, 5001},
		{"flag 0", nil, "", []config.Flag{{Key: config.KeyPort, Name: "--port", Value: "0"}}, 0},
		{"environment", []string{ev("PORT=5002")}, "", nil, 5002},
		{"project file", nil, "port: 5003\n", nil, 5003},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.file != "" {
				writeProjectConfig(t, dir, tt.file)
			}
			cfg, _, err := config.Load(config.Options{Dir: dir, Environ: append(testEnviron(), tt.environ...), Flags: tt.flags})
			if err != nil {
				t.Fatal(err)
			}
			if got := replacementPort(cfg, cfg.Port, old); got != tt.want {
				t.Errorf("replacementPort = %d, want %d", got, tt.want)
			}
		})
	}
	cfg, _, err := config.Load(config.Options{Dir: t.TempDir(), Environ: testEnviron()})
	if err != nil {
		t.Fatal(err)
	}
	if got := replacementPort(cfg, cfg.Port, 0); got != cfg.Port {
		t.Errorf("no old port: %d, want %d", got, cfg.Port)
	}
}

// TestServeReplacementKeepsExplicitPort (review round 1): with --port set,
// the replacing server binds that port, not the old one.
func TestServeReplacementKeepsExplicitPort(t *testing.T) {
	dir := t.TempDir()
	f := startFakeServer(t, dir, "0.1.0", "exit", true)
	setVersion(t, "0.2.0")
	sig := recordSignals(t, true, true)
	startInProcess(t, dir, "--port", "0", "--quiet")
	n := waitRecordNot(t, dir, f.pid)
	f.waitExit(t, 5*time.Second)
	if n.PID != os.Getpid() || n.Port == f.port {
		t.Errorf("new record %+v, want this process on a fresh port (old %d)", n, f.port)
	}
	if term, _ := sig.counts(f.pid); term != 1 {
		t.Errorf("term %d, want 1", term)
	}
}
