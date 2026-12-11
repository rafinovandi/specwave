package main

// Integration tests run the real binary, built once in TestMain, in
// temporary project directories on free ephemeral ports. Every process a
// test starts is stopped or killed in t.Cleanup.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// binPath is the binary under test; empty if the build failed.
var binPath string

// realOpenBrowser is the production opener, kept for TestRealOpenerWithFakePath,
// which runs it only against a PATH holding fake opener scripts.
var realOpenBrowser func(context.Context, string) error

func TestMain(m *testing.M) {
	// A re-executed test binary that plays an old server
	// (replace-older-server, fakeserver_test.go) runs nothing else.
	if os.Getenv(fakeServerEnv) != "" {
		os.Exit(runFakeServer())
	}
	os.Exit(runTests(m))
}

// binDir holds the binaries TestMain and versionedBinary build; goTool is
// the go command that builds them, with buildEnv, the environment from
// before isolateConfigEnv (the real HOME keeps the module and build caches).
var (
	binDir, goTool string
	buildEnv       []string
)

func runTests(m *testing.M) int {
	tmp, err := os.MkdirTemp("", brand.Name+"-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "mkdtemp:", err)
		return 1
	}
	defer os.RemoveAll(tmp)

	exe := brand.Name
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	out := filepath.Join(tmp, exe)
	binDir = tmp
	goTool = filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goTool); err != nil {
		goTool = "go"
	}
	build := exec.Command(goTool, "build", "-trimpath", "-ldflags", "-s -w -X main.version=0.0.0-itest", "-o", out, ".")
	buildEnv = append(os.Environ(), "CGO_ENABLED=0")
	build.Env = buildEnv
	if b, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building %s for integration tests: %v\n%s", brand.Name, err, b)
		return 1
	}
	binPath = out
	// Never open a real browser from a test. Tests that exercise --open
	// install their own stub (in process) or a fake opener on PATH (binary).
	realOpenBrowser = openBrowser
	openBrowser = func(context.Context, string) error {
		return errors.New("browser opener disabled in tests")
	}

	// Isolate every child process from the real user config and from any
	// SPECWAVE_* variables in the developer's shell. Done after the build so
	// the go command keeps its real HOME (module and build caches).
	if err := isolateConfigEnv(filepath.Join(tmp, "home")); err != nil {
		fmt.Fprintln(os.Stderr, "isolate config environment:", err)
		return 1
	}
	return m.Run()
}

// isolateConfigEnv points HOME, USERPROFILE, and XDG_CONFIG_HOME at an empty
// home and removes SPECWAVE_* variables from this process's environment,
// which every child inherits.
func isolateConfigEnv(home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	for k, v := range map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
	} {
		if err := os.Setenv(k, v); err != nil {
			return err
		}
	}
	prefix := strings.ToUpper(brand.Name) + "_"
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, prefix) {
			if err := os.Unsetenv(name); err != nil {
				return err
			}
		}
	}
	// A child binary has the real opener on the real PATH; with the default
	// open_browser: true any foreground "serve" would open a real browser.
	// Tests that need it on pass --open with a fake opener on PATH.
	return os.Setenv(prefix+"OPEN_BROWSER", "false")
}

type result struct {
	code           int
	stdout, stderr string
	elapsed        time.Duration
}

// runBin runs the binary to completion in dir.
func runBin(t *testing.T, dir string, args ...string) result {
	t.Helper()
	return runBinEnv(t, dir, nil, args...)
}

// runBinEnv runs the binary with env as its whole environment (nil inherits).
func runBinEnv(t *testing.T, dir string, env []string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Dir = dir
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
		t.Fatalf("run %v: %v", args, err)
	}
	return r
}

// startBin starts a foreground "serve" child and registers its cleanup. The
// returned channel closes when the child has exited and been reaped.
func startBin(t *testing.T, dir string, args ...string) (*exec.Cmd, <-chan struct{}) {
	t.Helper()
	cmd := exec.Command(binPath, append([]string{"serve"}, args...)...)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	t.Cleanup(func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Kill()
			<-exited
		}
	})
	return cmd, exited
}

// cleanupRecorded kills whatever live server dir's server.json names at the
// end of the test (for detached servers, which are not our children).
func cleanupRecorded(t *testing.T, dir string) {
	t.Helper()
	t.Cleanup(func() {
		s, err := readServerInfo(pathsFor(dir).serverJSON)
		if err != nil || !liveServer(context.Background(), s) {
			return
		}
		if p, err := os.FindProcess(s.PID); err == nil {
			_ = p.Kill()
		}
	})
}

func TestBinaryVersion(t *testing.T) {
	r := runBin(t, t.TempDir(), "version")
	if r.code != 0 || !strings.HasPrefix(r.stdout, brand.Name+" 0.0.0-itest (commit none, built unknown, ") {
		t.Errorf("exit %d stdout %q", r.code, r.stdout)
	}
}

// Spec: Idempotent start / Second serve call.
func TestBinaryServeTwiceLeavesOneProcess(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	first, _ := startBin(t, dir, "--port", strconv.Itoa(port))
	s := waitRecord(t, dir)
	if s.PID != first.Process.Pid {
		t.Fatalf("record pid %d, want %d", s.PID, first.Process.Pid)
	}

	for _, args := range [][]string{
		{"serve", "--port", strconv.Itoa(port)},
		{"serve", "--detach", "--port", strconv.Itoa(port)},
	} {
		r := runBin(t, dir, args...)
		if r.code != 0 {
			t.Fatalf("%v: exit %d stderr %q", args, r.code, r.stderr)
		}
		if !strings.Contains(r.stdout, "already running") || !strings.Contains(r.stdout, s.url()) {
			t.Errorf("%v: stdout %q", args, r.stdout)
		}
	}
	h, err := probeHealth(context.Background(), "127.0.0.1", port)
	if err != nil || h.PID != first.Process.Pid {
		t.Errorf("healthz = %+v, %v; want pid %d", h, err, first.Process.Pid)
	}
	if got, _ := readServerInfo(pathsFor(dir).serverJSON); got.PID != first.Process.Pid {
		t.Errorf("record replaced: %+v", got)
	}
	if !pidInUse(first.Process.Pid) {
		t.Error("first server died")
	}
}

// Spec: Stop a running server.
func TestBinaryStopRunning(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	srv, exited := startBin(t, dir, "--port", strconv.Itoa(port))
	waitRecord(t, dir)

	// Spec: Token file written and removed.
	tokenPath := pathsFor(dir).token
	if _, err := os.Stat(tokenPath); err != nil {
		t.Fatalf("token file missing while running: %v", err)
	}
	if runtime.GOOS != "windows" {
		if m := fileMode0(t, tokenPath); m != fileMode {
			t.Errorf("token file mode %o, want %o", m, fileMode)
		}
	}

	r := runBin(t, dir, "stop")
	if r.code != 0 || !strings.Contains(r.stdout, fmt.Sprintf("stopped the server (pid %d)", srv.Process.Pid)) {
		t.Fatalf("exit %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
	if _, err := os.Stat(pathsFor(dir).serverJSON); !os.IsNotExist(err) {
		t.Errorf("server.json still present: %v", err)
	}
	if _, err := os.Stat(tokenPath); !os.IsNotExist(err) {
		t.Errorf("token file still present after stop: %v", err)
	}
	if portOpen(port) {
		t.Error("port still open after stop")
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Error("server process did not exit")
	}
}

// Spec: Stop with nothing running.
func TestBinaryStopNothingRunning(t *testing.T) {
	t.Run("no runtime dir", func(t *testing.T) {
		dir := t.TempDir()
		r := runBin(t, dir, "stop")
		if r.code != 0 || !strings.Contains(r.stdout, "nothing was running") {
			t.Errorf("exit %d stdout %q", r.code, r.stdout)
		}
		if _, err := os.Stat(filepath.Join(dir, brand.DirName)); !os.IsNotExist(err) {
			t.Error("stop created the runtime directory")
		}
	})
	t.Run("stale record", func(t *testing.T) {
		dir := t.TempDir()
		p, err := ensureRuntimeDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := writeServerInfo(p.serverJSON, serverInfo{PID: exitedPID(t), Host: "127.0.0.1", Port: freePort(t)}); err != nil {
			t.Fatal(err)
		}
		r := runBin(t, dir, "stop")
		if r.code != 0 || !strings.Contains(r.stdout, "nothing was running") {
			t.Errorf("exit %d stdout %q", r.code, r.stdout)
		}
		if _, err := os.Stat(p.serverJSON); !os.IsNotExist(err) {
			t.Error("stale server.json not removed")
		}
	})
}

// Task 3.6: serve --detach returns after /healthz answers; logs go to run/server.log.
func TestBinaryDetach(t *testing.T) {
	dir := t.TempDir()
	cleanupRecorded(t, dir)
	port := freePort(t)

	r := runBin(t, dir, "serve", "--detach", "--quiet", "--port", strconv.Itoa(port))
	if r.code != 0 {
		t.Fatalf("exit %d stderr %q", r.code, r.stderr)
	}
	if r.stdout != "" || r.stderr != "" {
		t.Errorf("--quiet printed stdout %q stderr %q", r.stdout, r.stderr)
	}
	if r.elapsed > detachWait+time.Second {
		t.Errorf("detach took %s", r.elapsed)
	}
	// Already answering when serve returned; no polling here.
	s, err := readServerInfo(pathsFor(dir).serverJSON)
	if err != nil {
		t.Fatal(err)
	}
	if h, err := probeHealth(context.Background(), "127.0.0.1", port); err != nil || h.PID != s.PID {
		t.Fatalf("healthz right after detach: %+v %v (record pid %d)", h, err, s.PID)
	}

	logPath := pathsFor(dir).serverLog
	if runtime.GOOS != "windows" {
		if m := fileMode0(t, logPath); m != fileMode {
			t.Errorf("server.log mode %o, want %o", m, fileMode)
		}
	}
	waitFor(t, 2*time.Second, "server.log content", func() bool {
		b, _ := os.ReadFile(logPath)
		return bytes.Contains(b, []byte("server started")) && bytes.Contains(b, []byte(fmt.Sprintf("pid=%d", s.PID)))
	})

	// Not quiet: the user sees the URL and the log path.
	r2 := runBin(t, dir, "serve", "--detach", "--port", strconv.Itoa(port))
	if r2.code != 0 || !strings.Contains(r2.stdout, "already running") {
		t.Errorf("second detach: exit %d stdout %q", r2.code, r2.stdout)
	}

	r3 := runBin(t, dir, "stop")
	if r3.code != 0 || !strings.Contains(r3.stdout, "stopped") {
		t.Fatalf("stop: exit %d stdout %q stderr %q", r3.code, r3.stdout, r3.stderr)
	}
	waitFor(t, 5*time.Second, "detached server exit", func() bool { return !pidInUse(s.PID) })
	if portOpen(port) {
		t.Error("port still open after stop")
	}
	b, _ := os.ReadFile(logPath)
	if !bytes.Contains(b, []byte("server stopped")) {
		t.Errorf("log lacks shutdown line: %s", b)
	}
}

// TestBinaryServeDetachReplacesOffMachineRecord covers the spec scenario
// "Serve replaces a record that names another machine" through the built
// binary and its detached child (change fix-security-nits, design D6): a
// private record whose pid is this test process (a running process of this
// user) and whose host is example.com is replaced as stale, the detached
// server records a loopback host and a new token, and nothing printed or
// logged names example.com. The binary runs with GODEBUG=netdns=go+2, which
// the child inherits, so any name lookup of example.com would print
// "go package net: hostLookupOrder(example.com) = ..." on stderr or into
// server.log and fail that check: the name is not resolved. That it is
// never dialed and gets no probe retry is shown in process by
// TestServeReplacesOffMachineRecord's dial recorder and
// TestRecordHostOffMachine's probe count, which a subprocess cannot use.
func TestBinaryServeDetachReplacesOffMachineRecord(t *testing.T) {
	const offHost = "example.com"
	dir := t.TempDir()
	cleanupRecorded(t, dir)
	t.Cleanup(func() { runBin(t, dir, "stop") })
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	oldTok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	old := serverInfo{PID: os.Getpid(), Host: offHost, Port: freePort(t), TokenHash: hashToken(oldTok), StartedAt: time.Now().UTC()}
	if err := writeServerInfo(p.serverJSON, old); err != nil {
		t.Fatal(err)
	}
	if err := writeTokenFile(p.token, oldTok); err != nil {
		t.Fatal(err)
	}

	// Debug output of the Go resolver: one line per name lookup, naming
	// the host (checked against example.com below).
	r := runBinEnv(t, dir, append(os.Environ(), "GODEBUG=netdns=go+2"), "serve", "--port", "0", "--detach", "--quiet")
	if r.code != 0 {
		t.Fatalf("exit %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
	// The detached start returns once the child's /healthz answers, well
	// within its wait: the old record does not hold it up.
	if r.elapsed > detachWait+time.Second {
		t.Errorf("serve --detach took %s", r.elapsed)
	}
	s, err := readServerInfo(p.serverJSON)
	if err != nil {
		t.Fatal(err)
	}
	if s.Host != defaultHost || s.PID == old.PID || s.PID <= 0 || s.TokenHash == old.TokenHash {
		t.Errorf("new record %+v, want host %s, the child's pid, and a new token_hash", s, defaultHost)
	}
	if !liveServer(context.Background(), s) {
		t.Errorf("the recorded child (pid %d) does not answer /healthz", s.PID)
	}
	tok, err := readTokenFile(p.token)
	if err != nil || tok == oldTok || hashToken(tok) != s.TokenHash {
		t.Errorf("token file not replaced by the child's: %v", err)
	}
	logged, _ := os.ReadFile(p.serverLog)
	if strings.Contains(r.stdout+r.stderr+string(logged), offHost) {
		t.Errorf("output or log names %s: %q %q\n%s", offHost, r.stdout, r.stderr, logged)
	}
}

func TestBinaryDetachReportsChildFailure(t *testing.T) {
	_, port := holdPort(t)
	dir := t.TempDir()
	r := runBin(t, dir, "serve", "--detach", "--port", strconv.Itoa(port))
	if r.code != exitError {
		t.Errorf("exit %d, want %d", r.code, exitError)
	}
	if !strings.Contains(r.stderr, "exited during start") || !strings.Contains(r.stderr, fmt.Sprintf("port %d", port)) {
		t.Errorf("stderr %q", r.stderr)
	}
}

// Spec: Port taken by another program.
func TestBinaryPortConflict(t *testing.T) {
	_, port := holdPort(t)
	owner, found := lookupOwner(context.Background(), port)
	r := runBin(t, t.TempDir(), "serve", "--port", strconv.Itoa(port))
	if r.code != exitError {
		t.Errorf("exit %d, want %d", r.code, exitError)
	}
	if !strings.Contains(r.stderr, fmt.Sprintf("port %d on 127.0.0.1 is in use", port)) {
		t.Errorf("stderr %q", r.stderr)
	}
	if found && !strings.Contains(r.stderr, owner.String()) {
		t.Errorf("owner %s not named: %q", owner, r.stderr)
	}
}

// Spec: Non-loopback without flag.
func TestBinaryRefusesNonLoopback(t *testing.T) {
	dir := t.TempDir()
	port := freePort(t)
	r := runBin(t, dir, "serve", "--host", "0.0.0.0", "--port", strconv.Itoa(port))
	if r.code == 0 || !strings.Contains(r.stderr, "--unsafe-bind") {
		t.Errorf("exit %d stderr %q", r.code, r.stderr)
	}
	if portOpen(port) {
		t.Error("something listens on the port")
	}
	if _, err := os.Stat(pathsFor(dir).serverJSON); !os.IsNotExist(err) {
		t.Error("server.json written")
	}
}

// Spec: Default bind, on the real binary.
func TestBinaryDefaultBindLoopbackOnly(t *testing.T) {
	ip := nonLoopbackIPv4(t)
	dir := t.TempDir()
	port := freePort(t)
	startBin(t, dir, "--port", strconv.Itoa(port))
	s := waitRecord(t, dir)
	if s.Host != "127.0.0.1" {
		t.Errorf("host %q", s.Host)
	}
	if portOpenOn(ip, port) {
		t.Errorf("reachable on %s:%d", ip, port)
	}
}

// Spec: Cold start (NFR-03). Process start to first 200 from /healthz, with
// no prior state. Logs every sample; asserts the median against 300 ms.
func TestBinaryColdStartToHealthz(t *testing.T) {
	const runs = 5
	const budget = 300 * time.Millisecond
	samples := make([]time.Duration, 0, runs)
	for i := 0; i < runs; i++ {
		dir := t.TempDir()
		port := freePort(t)
		cmd := exec.Command(binPath, "serve", "--quiet", "--port", strconv.Itoa(port))
		cmd.Dir = dir
		start := time.Now()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		var d time.Duration
		for {
			if h, err := probeHealth(context.Background(), "127.0.0.1", port); err == nil && h.PID == cmd.Process.Pid {
				d = time.Since(start)
				break
			}
			if time.Since(start) > 5*time.Second {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				t.Fatalf("run %d: no /healthz within 5s", i)
			}
			time.Sleep(time.Millisecond)
		}
		_ = terminate(cmd.Process)
		_ = cmd.Wait()
		samples = append(samples, d)
	}
	t.Logf("cold start to /healthz: %v", samples)
	sorted := append([]time.Duration(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	median := sorted[len(sorted)/2]
	t.Logf("first %s, median %s, max %s (budget %s)", samples[0], median, sorted[len(sorted)-1], budget)
	if median > budget {
		t.Errorf("median cold start %s exceeds %s (NFR-03)", median, budget)
	}
}

func portOpenOn(host string, port int) bool {
	c, err := netDial(host, port)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// TestBinaryServeReplacesOlderServer covers "Plugin upgrade" and "Older
// binary meets a newer server" with real binaries (replace-older-server,
// task 4.2): a 0.1.0 server started as the hook does, then the 0.2.0
// binary the same way on the same port, exits 0 silently and leaves a
// 0.2.0 server that server.json names with a new token hash; the 0.1.0
// process is gone. The 0.1.0 binary run again attaches and never
// downgrades.
func TestBinaryServeReplacesOlderServer(t *testing.T) {
	dir := t.TempDir()
	cleanupRecorded(t, dir)
	port := strconv.Itoa(freePort(t))
	oldExe, newExe := versionedBinary(t, "0.1.0"), versionedBinary(t, "0.2.0")
	old := startDetachedAt(t, oldExe, dir, "--port", port)
	if h, err := probeHealth(context.Background(), defaultHost, old.Port); err != nil || h.Version != "0.1.0" {
		t.Fatalf("old healthz %+v %v", h, err)
	}

	r := runExe(t, newExe, dir, "serve", "--port", port, "--detach", "--quiet")
	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Fatalf("new serve: exit %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
	s, err := readServerInfo(pathsFor(dir).serverJSON)
	if err != nil || s.PID == old.PID || s.Port != old.Port || s.TokenHash == old.TokenHash || s.Version != "0.2.0" {
		t.Fatalf("record %+v %v, want a new server on port %d", s, err, old.Port)
	}
	if h, err := probeHealth(context.Background(), defaultHost, old.Port); err != nil || h.PID != s.PID || h.Version != "0.2.0" {
		t.Errorf("healthz %+v %v", h, err)
	}
	waitFor(t, 5*time.Second, "the 0.1.0 process to exit", func() bool { return !pidInUse(old.PID) })

	r = runExe(t, oldExe, dir, "serve", "--port", port, "--detach", "--quiet")
	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Fatalf("old serve again: exit %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
	if got, err := readServerInfo(pathsFor(dir).serverJSON); err != nil || got != s {
		t.Errorf("record %+v %v, want %+v kept", got, err, s)
	}
	if h, err := probeHealth(context.Background(), defaultHost, old.Port); err != nil || h.PID != s.PID || h.Version != "0.2.0" {
		t.Errorf("after the old binary: healthz %+v %v", h, err)
	}
}
