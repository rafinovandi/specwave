//go:build unix

package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/config"
)

// Security round 1 for add-hook-forwarder: server.json and its directories
// come from the project tree, which may be a cloned repository, so the
// forwarder trusts none of it (SEC-05).

// hookRefuses runs `hook` in dir and checks that nothing reached srv, stdout
// is empty, exit is 0, and that it returned within limit. With debug on it
// also checks that the diagnostic names want.
func hookRefuses(t *testing.T, dir string, srv *fakeHookServer, want string, limit time.Duration) {
	t.Helper()
	before := len(srv.requests())
	start := time.Now()
	t.Setenv(hookDebugEnv, "1")
	code, out, errOut := hookRun(t, dir, strings.NewReader(postToolUse))
	if d := time.Since(start); d > limit {
		t.Errorf("returned after %s, want under %s", d, limit)
	}
	if code != exitOK || out != "" {
		t.Errorf("exit %d, stdout %q; want 0 and nothing", code, out)
	}
	if n := len(srv.requests()) - before; n != 0 {
		t.Errorf("server got %d requests, want none", n)
	}
	if !strings.Contains(errOut, want) {
		t.Errorf("debug stderr %q does not mention %q", errOut, want)
	}
	t.Setenv(hookDebugEnv, "")
	if code, out, errOut := hookRun(t, dir, strings.NewReader(postToolUse)); code != exitOK || out != "" || errOut != "" {
		t.Errorf("without debug: exit %d, stdout %q, stderr %q; want 0 and silence", code, out, errOut)
	}
}

func TestHookRefusesUnsafeRuntimeFile(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	record := []byte(`{"pid":1,"host":"127.0.0.1","port":` + strconv.Itoa(srv.port) + `}`)

	tests := []struct {
		name  string
		plant func(t *testing.T, p runtimePaths)
		want  string
	}{
		{"server.json 0644", func(t *testing.T, p runtimePaths) {
			must(t, os.WriteFile(p.serverJSON, record, 0o600))
			must(t, os.Chmod(p.serverJSON, 0o644))
		}, "mode 0644"},
		{"server.json 0640", func(t *testing.T, p runtimePaths) {
			must(t, os.WriteFile(p.serverJSON, record, 0o600))
			must(t, os.Chmod(p.serverJSON, 0o640))
		}, "mode 0640"},
		{"server.json 0602", func(t *testing.T, p runtimePaths) {
			must(t, os.WriteFile(p.serverJSON, record, 0o600))
			must(t, os.Chmod(p.serverJSON, 0o602))
		}, "mode 0602"},
		{"symlinked server.json", func(t *testing.T, p runtimePaths) {
			target := filepath.Join(t.TempDir(), "real.json")
			must(t, os.WriteFile(target, record, 0o600))
			must(t, os.Symlink(target, p.serverJSON))
		}, "symbolic link"},
		{"hard-linked server.json", func(t *testing.T, p runtimePaths) {
			must(t, os.WriteFile(p.serverJSON, record, 0o600))
			must(t, os.Link(p.serverJSON, filepath.Join(p.run, "other.json")))
		}, "hard link"},
		{"server.json is a directory", func(t *testing.T, p runtimePaths) {
			must(t, os.Mkdir(p.serverJSON, 0o700))
		}, "not a regular file"},
		{"run dir 0755", func(t *testing.T, p runtimePaths) {
			must(t, os.WriteFile(p.serverJSON, record, 0o600))
			must(t, os.Chmod(p.run, 0o755))
		}, "mode 0755"},
		{".specwave 0750", func(t *testing.T, p runtimePaths) {
			must(t, os.WriteFile(p.serverJSON, record, 0o600))
			must(t, os.Chmod(p.root, 0o750))
		}, "mode 0750"},
		{"symlinked run dir", func(t *testing.T, p runtimePaths) {
			real := filepath.Join(t.TempDir(), "run")
			must(t, os.Mkdir(real, 0o700))
			must(t, os.WriteFile(filepath.Join(real, "server.json"), record, 0o600))
			must(t, os.Remove(p.run))
			must(t, os.Symlink(real, p.run))
		}, "symbolic link"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			p, err := ensureRuntimeDir(dir)
			must(t, err)
			tt.plant(t, p)
			hookRefuses(t, dir, srv, tt.want, 2*time.Second)
		})
	}
}

// TestHookRefusesWorldReadablePort9 is the literal case from the security
// review: a 0644 server.json recording port 9 is refused before any dial.
func TestHookRefusesWorldReadablePort9(t *testing.T) {
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	must(t, err)
	must(t, os.WriteFile(p.serverJSON, []byte(`{"port":9}`), 0o600))
	must(t, os.Chmod(p.serverJSON, 0o644))
	port, err := hookTarget(p, ownProcessAlive)
	if !errors.Is(err, errUnsafePath) || port != 0 {
		t.Fatalf("hookTarget = %d, %v; want 0 and errUnsafePath", port, err)
	}
	t.Setenv(hookDebugEnv, "1")
	code, out, errOut := hookRun(t, dir, strings.NewReader(postToolUse))
	if code != exitOK || out != "" || strings.Contains(errOut, "POST") {
		t.Errorf("exit %d, stdout %q, stderr %q; want no dial", code, out, errOut)
	}
}

func TestHookFIFOServerJSON(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	must(t, err)
	must(t, syscall.Mkfifo(p.serverJSON, 0o600))
	// Keep a writer away: a blocking open of this FIFO would wait forever.
	hookRefuses(t, dir, srv, "not a regular file", time.Second)
}

// TestPrivateReadDoesNotBlockOnFIFO opens a FIFO the way readPrivateFile
// does, past the Lstat check (as if it were swapped in after it): the
// non-blocking open returns at once and the descriptor check refuses it.
func TestPrivateReadDoesNotBlockOnFIFO(t *testing.T) {
	path := filepath.Join(privateDir(t), "fifo")
	must(t, syscall.Mkfifo(path, 0o600))
	done := make(chan error, 1)
	go func() {
		f, err := os.OpenFile(path, os.O_RDONLY|oNonBlock|oNoFollow, 0)
		if err == nil {
			fi, serr := f.Stat()
			_ = f.Close()
			if serr != nil {
				err = serr
			} else {
				err = checkEntry(path, fi, false)
			}
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errUnsafePath) {
			t.Errorf("err = %v, want errUnsafePath", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("non-blocking open of a FIFO blocked")
	}
}

func privateDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "private")
	must(t, os.Mkdir(d, 0o700))
	return d
}

// TestReadServerInfoHardened is item 2 of the security review: serve, stop,
// and serve --detach read server.json through the same reader.
func TestReadServerInfoHardened(t *testing.T) {
	dir := privateDir(t)
	tests := []struct {
		name  string
		plant func(path string)
		want  string
	}{
		{"FIFO", func(path string) { must(t, syscall.Mkfifo(path, 0o600)) }, "not a regular file"},
		{"0644", func(path string) {
			must(t, os.WriteFile(path, []byte(`{"pid":1,"port":9}`), 0o600))
			must(t, os.Chmod(path, 0o644))
		}, "mode 0644"},
		{"symlink", func(path string) {
			target := filepath.Join(dir, "target")
			must(t, os.WriteFile(target, []byte(`{"pid":1,"port":9}`), 0o600))
			must(t, os.Symlink(target, path))
		}, "symbolic link"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.name+".json")
			tt.plant(path)
			done := make(chan error, 1)
			go func() { _, err := readServerInfo(path); done <- err }()
			select {
			case err := <-done:
				if !errors.Is(err, errUnsafePath) || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("err = %v, want errUnsafePath mentioning %q", err, tt.want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("readServerInfo blocked")
			}
		})
	}
	good := filepath.Join(dir, "good.json")
	must(t, writeServerInfo(good, serverInfo{PID: 7, Port: 9}))
	if s, err := readServerInfo(good); err != nil || s.PID != 7 {
		t.Errorf("0600 record: %+v, %v", s, err)
	}
}

// TestBinaryServeDetachFIFOServerJSON: the SessionStart command runs
// `serve --detach --quiet`; a FIFO planted at server.json must not hang it.
func TestBinaryServeDetachFIFOServerJSON(t *testing.T) {
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	must(t, err)
	must(t, syscall.Mkfifo(p.serverJSON, 0o600))
	cleanupRecorded(t, dir)
	r := runBin(t, dir, "serve", "--detach", "--quiet", "--port", strconv.Itoa(freePort(t)))
	if r.elapsed > 5*time.Second {
		t.Errorf("serve --detach took %s with a FIFO server.json", r.elapsed)
	}
	if r.stdout != "" {
		t.Errorf("stdout = %q, want nothing with --quiet", r.stdout)
	}
	t.Logf("exit %d after %s; stderr %q", r.code, r.elapsed, r.stderr)
}

// TestBinaryHookSIGTERM: a harness that times out sends SIGTERM; the
// forwarder must end at once with exit 0 and no output. The signal is sent
// only once the fake server has seen the request, so the process is past its
// signal setup however slow the first exec of a fresh binary is.
func TestBinaryHookSIGTERM(t *testing.T) {
	srv := startFakeHookServer(t, 0)
	arrived := make(chan struct{}, 1)
	srv.setRespond(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		<-r.Context().Done() // hold the PermissionRequest until the client goes away
	})
	dir := t.TempDir()
	writeRuntimeFile(t, dir, "127.0.0.1", srv.port)

	cmd := exec.Command(binPath, "hook")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(permissionRq)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	cmd.Env = withoutDebug()
	must(t, cmd.Start())
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			_ = cmd.Process.Kill()
			<-done
		}
	})

	select {
	case <-arrived:
	case err := <-done:
		t.Fatalf("forwarder exited before its request reached the server: %v (stderr %q)", err, errOut.String())
	case <-time.After(10 * time.Second):
		t.Fatal("request never reached the fake server")
	}
	start := time.Now()
	must(t, cmd.Process.Signal(syscall.SIGTERM))
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("exit after SIGTERM: %v, want 0", err)
		}
		done <- err // let the cleanup see that the process is gone
	case <-time.After(time.Second):
		t.Fatal("forwarder still running 1 s after SIGTERM")
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("ended %s after SIGTERM, want promptly", d)
	}
	if out.String() != "" || errOut.String() != "" {
		t.Errorf("stdout %q, stderr %q; want silence", out.String(), errOut.String())
	}
}

// TestHookUnreadableConfigFallsBack: a project config.yaml with mode 0 is a
// config error, so the held budget falls back to 120 + 5 s, silently.
func TestHookUnreadableConfigFallsBack(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode-0 file")
	}
	const unit = 20 * time.Millisecond
	dir := t.TempDir()
	writeProjectConfig(t, dir, "approval.hold_seconds: 130\n")
	path := config.ProjectFile(dir)
	must(t, os.Chmod(path, 0))
	if _, err := configuredHold(env{dir: dir}); err == nil {
		t.Fatal("configuredHold read a mode-0 config")
	}
	d, out := heldRun(t, dir, unit)
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := 125 * unit; d < want || d >= want+4*unit {
		t.Errorf("waited %s, want %s (125 units)", d, want)
	}
}

func TestWithDeadlineGivesUp(t *testing.T) {
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	start := time.Now()
	_, err := withDeadline(context.Background(), time.Now().Add(100*time.Millisecond), func() (int, error) {
		<-block
		return 1, nil
	})
	if err == nil || time.Since(start) > time.Second {
		t.Errorf("err = %v after %s; want a timeout near 100ms", err, time.Since(start))
	}
}

func withoutDebug() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, hookDebugEnv+"=") {
			env = append(env, kv)
		}
	}
	return env
}

// TestHookRefusesOtherUsersPID is the scenario "Recorded pid belongs to
// another user" (SEC-07, NFR-05): pid 1 (launchd or init) runs as root, so
// for any other user kill(1, 0) gives EPERM and the record is refused
// (ADR-066).
func TestHookRefusesOtherUsersPID(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may signal pid 1, so it counts as a process of this user")
	}
	if err := syscall.Kill(1, 0); !errors.Is(err, syscall.EPERM) {
		t.Skipf("kill(1, 0) = %v, want EPERM; pid 1 is not another user's process here", err)
	}
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respPreNote)) })
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":1,"host":"127.0.0.1","port":`+strconv.Itoa(srv.port)+`}`)
	hookSendsNothing(t, dir, srv, preToolUse, "pid 1")
	hookSendsNothing(t, dir, srv, permissionRq, "pid 1")
}
