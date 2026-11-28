package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

// lockedBuffer is a bytes.Buffer safe for a writer goroutine and a reader.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// freePort returns a loopback port that was free a moment ago. Tests never
// use 4777.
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

// holdPort listens on a free loopback port for the duration of the test.
func holdPort(t *testing.T) (net.Listener, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln, ln.Addr().(*net.TCPAddr).Port
}

func portOpen(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// waitFor polls cond until it holds or the timeout passes.
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitRecord waits until server.json in dir names a live server.
func waitRecord(t *testing.T, dir string) serverInfo {
	t.Helper()
	var s serverInfo
	waitFor(t, 5*time.Second, "server.json and /healthz", func() bool {
		var err error
		s, err = readServerInfo(pathsFor(dir).serverJSON)
		return err == nil && liveServer(context.Background(), s)
	})
	return s
}

// testEnviron is the environment of in-process runCmd and startInProcess:
// open_browser off, like the binary tests (isolateConfigEnv), so "no --open"
// means no link. Tests of the open_browser default use runCmdEnv or
// startInProcessEnv with their own environ.
func testEnviron() []string { return []string{ev("OPEN_BROWSER=false")} }

// inProcessServer runs "serve" in this test process until the test ends.
type inProcessServer struct {
	stdout, stderr *lockedBuffer
	cancel         context.CancelFunc
	done           chan int
}

func startInProcess(t *testing.T, dir string, args ...string) *inProcessServer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &inProcessServer{stdout: &lockedBuffer{}, stderr: &lockedBuffer{}, cancel: cancel, done: make(chan int, 1)}
	e := env{dir: dir, environ: testEnviron(), stdout: s.stdout, stderr: s.stderr}
	go func() { s.done <- run(ctx, e, append([]string{"serve"}, args...)) }()
	t.Cleanup(func() { s.stop(t) })
	return s
}

// stop cancels the server and returns its exit code. It is idempotent.
func (s *inProcessServer) stop(t *testing.T) int {
	t.Helper()
	s.cancel()
	select {
	case code, ok := <-s.done:
		if ok {
			close(s.done)
		}
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("in-process server did not stop")
		return -1
	}
}

func runCmd(t *testing.T, dir string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut lockedBuffer
	code = run(context.Background(), env{dir: dir, environ: testEnviron(), stdout: &out, stderr: &errOut}, args)
	return code, out.String(), errOut.String()
}

func fileMode0(t *testing.T, path string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func netDial(host string, port int) (net.Conn, error) {
	return net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 300*time.Millisecond)
}
