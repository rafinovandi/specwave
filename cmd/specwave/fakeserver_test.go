package main

// Test helpers of replace-older-server: a re-executed test binary that plays
// a running server of any version (it answers /healthz with its own pid and
// that version, and a hook POST with {}), binaries built with a chosen
// main.version, a seam that counts or refuses the two signals stopRecorded
// sends, and a way to set this test process's own version.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
)

const (
	fakeServerEnv  = "SW_TEST_FAKE_SERVER"  // set: this process is a fake server
	fakeVersionEnv = "SW_TEST_FAKE_VERSION" // the version its /healthz answers
	fakeTermEnv    = "SW_TEST_FAKE_TERM"    // exit (default), ignore, or slow
	fakeSlowEnv    = "SW_TEST_FAKE_SLOW"    // with slow: how long it takes to exit after SIGTERM
	fakePortEnv    = "SW_TEST_FAKE_PORT"    // the port to listen on; empty picks a free one
	fakeLifetime   = 2 * time.Minute        // a fake never outlives a test run
)

// runFakeServer is the fake server's main: it prints its port on stdout,
// then serves until it is signalled or fakeLifetime passes.
func runFakeServer() int {
	switch os.Getenv(fakeTermEnv) {
	case "ignore":
		signal.Ignore(syscall.SIGTERM)
	case "slow":
		d, err := time.ParseDuration(os.Getenv(fakeSlowEnv))
		if err != nil {
			fmt.Fprintln(os.Stderr, "fake server:", err)
			return 2
		}
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM)
		go func() {
			<-ch
			time.Sleep(d)
			os.Exit(0)
		}()
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(defaultHost, os.Getenv(fakePortEnv)))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake server:", err)
		return 2
	}
	h := api.Health{OK: true, Version: os.Getenv(fakeVersionEnv), PID: os.Getpid()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(h)
	})
	mux.HandleFunc("POST /v1/hooks/{harness}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	})
	fmt.Printf("%d\n", ln.Addr().(*net.TCPAddr).Port)
	go func() {
		time.Sleep(fakeLifetime)
		os.Exit(0)
	}()
	_ = http.Serve(ln, mux)
	return 0
}

// fakeServer is a running fake server process.
type fakeServer struct {
	pid, port int
	token     string        // the token file's content its record names
	exited    chan struct{} // closed once the process exited and was reaped
}

// alive reports whether the fake still runs and answers /healthz with its pid.
func (f *fakeServer) alive() bool {
	select {
	case <-f.exited:
		return false
	default:
	}
	h, err := probeHealth(context.Background(), defaultHost, f.port)
	return err == nil && h.PID == f.pid
}

// waitExit waits for the fake to exit.
func (f *fakeServer) waitExit(t *testing.T, within time.Duration) {
	t.Helper()
	select {
	case <-f.exited:
	case <-time.After(within):
		t.Fatalf("fake server pid %d did not exit within %s", f.pid, within)
	}
}

// startFakeServer starts a fake server answering /healthz with version.
// term is "exit" (dies on SIGTERM), "ignore", or "slow:<duration>". With
// record, dir's server.json names it (version as its Version) with a token
// file, as a real server of this project writes them; without, it is
// another project's server. The process is killed at the end of the test.
func startFakeServer(t *testing.T, dir, version, term string, record bool) *fakeServer {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	mode, slow, _ := strings.Cut(term, ":")
	cmd.Env = append(os.Environ(), fakeServerEnv+"=1", fakeVersionEnv+"="+version, fakeTermEnv+"="+mode, fakeSlowEnv+"="+slow)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f := &fakeServer{pid: cmd.Process.Pid, exited: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(f.exited) }()
	t.Cleanup(func() {
		select {
		case <-f.exited:
		default:
			_ = cmd.Process.Kill()
			<-f.exited
		}
	})
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("fake server port: %v", err)
	}
	if f.port, err = strconv.Atoi(strings.TrimSpace(line)); err != nil {
		t.Fatalf("fake server port %q: %v", line, err)
	}
	if !record {
		return f
	}
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.token, err = newToken(); err != nil {
		t.Fatal(err)
	}
	if err := writeTokenFile(p.token, f.token); err != nil {
		t.Fatal(err)
	}
	info := serverInfo{PID: f.pid, Host: defaultHost, Port: f.port, TokenHash: hashToken(f.token), StartedAt: time.Now().UTC(), Version: version}
	if err := writeServerInfo(p.serverJSON, info); err != nil {
		t.Fatal(err)
	}
	return f
}

var (
	versionedMu   sync.Mutex
	versionedBins = map[string]string{}
)

// versionedBinary returns a copy of the binary built with -X
// main.version=v, built once per test run like TestMain's binary.
func versionedBinary(t *testing.T, v string) string {
	t.Helper()
	versionedMu.Lock()
	defer versionedMu.Unlock()
	if p, ok := versionedBins[v]; ok {
		return p
	}
	if binDir == "" {
		t.Skip("the test binary was not built")
	}
	exe := brand.Name + "-" + v
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	out := filepath.Join(binDir, exe)
	build := exec.Command(goTool, "build", "-trimpath", "-ldflags", "-s -w -X main.version="+v, "-o", out, ".")
	build.Env = buildEnv
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %s %s: %v\n%s", brand.Name, v, err, b)
	}
	versionedBins[v] = out
	return out
}

// signalSeam counts the signals stopRecorded sends, per pid, and passes
// them on or refuses them.
type signalSeam struct {
	mu         sync.Mutex
	term, kill map[int]int
}

func (s *signalSeam) counts(pid int) (term, kill int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term[pid], s.kill[pid]
}

func (s *signalSeam) total() (term, kill int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.term {
		term += n
	}
	for _, n := range s.kill {
		kill += n
	}
	return term, kill
}

// errRefusedByTest is what a refused signal returns.
var errRefusedByTest = errors.New("signal refused by the test")

// recordSignals installs the seam: passTerm and passKill send the real
// signal, else it is refused (not sent) with errRefusedByTest.
func recordSignals(t *testing.T, passTerm, passKill bool) *signalSeam {
	t.Helper()
	s := &signalSeam{term: map[int]int{}, kill: map[int]int{}}
	oldT, oldK := signalTerminate, signalKill
	signalTerminate = func(p *os.Process) error {
		s.mu.Lock()
		s.term[p.Pid]++
		s.mu.Unlock()
		if !passTerm {
			return errRefusedByTest
		}
		return oldT(p)
	}
	signalKill = func(p *os.Process) error {
		s.mu.Lock()
		s.kill[p.Pid]++
		s.mu.Unlock()
		if !passKill {
			return errRefusedByTest
		}
		return oldK(p)
	}
	t.Cleanup(func() { signalTerminate, signalKill = oldT, oldK })
	return s
}

// setVersion sets this process's own version (main.version) for the test.
// Call it before starting an in-process server, so the server stops before
// the version is restored.
func setVersion(t *testing.T, v string) {
	t.Helper()
	old := version
	version = v
	t.Cleanup(func() { version = old })
}

// setStopWaits shortens stopWait and killWait for the test.
func setStopWaits(t *testing.T, stop, kill time.Duration) {
	t.Helper()
	oldS, oldK := stopWait, killWait
	stopWait, killWait = stop, kill
	t.Cleanup(func() { stopWait, killWait = oldS, oldK })
}

// runCmdExe is runCmd with exe as the binary serve --detach re-executes.
func runCmdExe(t *testing.T, ctx context.Context, dir, exe string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut lockedBuffer
	code = run(ctx, env{dir: dir, exe: exe, environ: testEnviron(), stdout: &out, stderr: &errOut}, args)
	return code, out.String(), errOut.String()
}

// waitRecordNot waits until dir's server.json names a live server other
// than pid, and returns it.
func waitRecordNot(t *testing.T, dir string, pid int) serverInfo {
	t.Helper()
	var s serverInfo
	waitFor(t, 10*time.Second, "a live server.json naming a new server", func() bool {
		var err error
		s, err = readServerInfo(pathsFor(dir).serverJSON)
		return err == nil && s.PID != pid && liveServer(context.Background(), s)
	})
	return s
}
