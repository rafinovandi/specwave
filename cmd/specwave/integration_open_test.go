package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeOpenerEnv returns an environment whose PATH holds only a fake "open"
// and "xdg-open" that append their arguments to the returned log file, so
// the binary under test never reaches a real browser. With record false
// PATH is an empty directory: no opener at all.
func fakeOpenerEnv(t *testing.T, record bool) (env []string, openedLog string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake opener scripts need a POSIX shell")
	}
	bin := t.TempDir()
	openedLog = filepath.Join(t.TempDir(), "opened.txt")
	if record {
		script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + openedLog + "'\n"
		for _, name := range []string{"open", "xdg-open"} {
			if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	return append(env, "PATH="+bin), openedLog
}

// Spec: Detached open; Attach rebuilds the link; Server log; Token file
// written and removed. All on the real binary.
func TestBinaryDetachOpen(t *testing.T) {
	env, openedLog := fakeOpenerEnv(t, true)
	dir := t.TempDir()
	cleanupRecorded(t, dir)
	port := freePort(t)
	p := pathsFor(dir)

	r := runBinEnv(t, dir, env, "serve", "--detach", "--open", "--port", strconv.Itoa(port))
	if r.code != 0 {
		t.Fatalf("exit %d stderr %q", r.code, r.stderr)
	}
	s, err := readServerInfo(p.serverJSON)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := tokenForServer(p.token, s)
	if err != nil {
		t.Fatal(err)
	}
	link := dashboardLink(port, tok)
	if m := linkRE.FindStringSubmatch(r.stdout); m == nil || m[1] != strconv.Itoa(port) || m[2] != tok {
		t.Fatalf("stdout %q lacks the link %q", r.stdout, link)
	}
	if r.stderr != "" {
		t.Errorf("stderr %q", r.stderr)
	}
	// The opener runs detached from serve (openerWait), so its log may lag
	// serve's exit: poll it rather than read it once.
	waitOpened(t, openedLog, link+"\n")

	// Authenticated and rejected requests against the live server.
	for _, rq := range []struct {
		path, host, auth string
	}{
		{path: "/healthz", auth: "Bearer " + tok},
		{path: "/v1/stream?token=" + tok},
		{path: "/v1/stream?token=" + tok, host: "evil.example:" + strconv.Itoa(port)},
		{path: "/v1/state", auth: "Bearer " + tok, host: "evil.example:" + strconv.Itoa(port)},
	} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+rq.path, nil)
		if rq.host != "" {
			req.Host = rq.host
		}
		if rq.auth != "" {
			req.Header.Set("Authorization", rq.auth)
		}
		res, err := probeClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if rq.host != "" && res.StatusCode != http.StatusForbidden {
			t.Errorf("%s with Host %s: status %d, want 403", rq.path, rq.host, res.StatusCode)
		}
	}

	// Attach: same link, no second process.
	r2 := runBinEnv(t, dir, env, "serve", "--open", "--port", strconv.Itoa(port))
	if r2.code != 0 || !strings.Contains(r2.stdout, "already running") || !strings.Contains(r2.stdout, link) {
		t.Errorf("attach: exit %d stdout %q stderr %q", r2.code, r2.stdout, r2.stderr)
	}
	if got, _ := readServerInfo(p.serverJSON); got.PID != s.PID {
		t.Errorf("attach replaced the server: %+v", got)
	}
	waitOpened(t, openedLog, link+"\n"+link+"\n")

	r3 := runBin(t, dir, "stop")
	if r3.code != 0 {
		t.Fatalf("stop: exit %d stderr %q", r3.code, r3.stderr)
	}
	waitFor(t, 5*time.Second, "detached server exit", func() bool { return !processAlive(s.PID) })
	if _, err := os.Stat(p.token); !os.IsNotExist(err) {
		t.Errorf("token file present after stop: %v", err)
	}
	log, err := os.ReadFile(p.serverLog)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(log, []byte(tok)) || bytes.Contains(log, []byte("#token=")) {
		t.Errorf("server.log contains the token:\n%s", log)
	}
	if !bytes.Contains(log, []byte("request rejected")) || !bytes.Contains(log, []byte("reason=host")) {
		t.Errorf("server.log lacks the guard rejections:\n%s", log)
	}
}

// waitOpened polls the fake opener's log until it holds want, for up to
// 5 s, and fails with what it last read.
func waitOpened(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, _ := os.ReadFile(path)
		if string(got) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("opener log %q, want %q", got, want)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Spec: Browser cannot be opened, on the real binary.
func TestBinaryOpenNoOpener(t *testing.T) {
	env, _ := fakeOpenerEnv(t, false)
	dir := t.TempDir()
	cleanupRecorded(t, dir)
	port := freePort(t)

	r := runBinEnv(t, dir, env, "serve", "--detach", "--open", "--port", strconv.Itoa(port))
	if r.code != 0 {
		t.Fatalf("exit %d, want 0; stderr %q", r.code, r.stderr)
	}
	tok, err := readTokenFile(pathsFor(dir).token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.stdout, dashboardLink(port, tok)) {
		t.Errorf("link not printed: %q", r.stdout)
	}
	if strings.Count(r.stderr, "\n") != 1 || !strings.Contains(r.stderr, "could not open the browser") || strings.Contains(r.stderr, tok) {
		t.Errorf("want one note line without the token, got %q", r.stderr)
	}
	if r3 := runBin(t, dir, "stop"); r3.code != 0 {
		t.Errorf("stop: exit %d", r3.code)
	}
}
