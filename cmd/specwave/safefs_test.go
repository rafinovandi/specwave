package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
)

func skipNoSymlinks(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs extra privileges on Windows")
	}
}

// victim is a file outside the project that a planted link points at.
func victim(t *testing.T) (path string, content string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "zshrc")
	content = "export PATH=/usr/bin\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, content
}

func assertUntouched(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil || string(b) != content {
		t.Errorf("%s changed: %q, %v", path, b, err)
	}
	if m := fileMode0(t, path); m != mode {
		t.Errorf("%s mode changed to %o", path, m)
	}
}

// Security round 1, finding 1: a cloned repository may carry a planted
// .specwave tree. Nothing in it may redirect a write or a chmod.
func TestEnsureRuntimeDirRefusesUnsafeEntries(t *testing.T) {
	skipNoSymlinks(t)
	tests := []struct {
		name    string
		plant   func(t *testing.T, p runtimePaths, victimFile, victimDir string)
		wantMsg string
	}{
		{"symlinked .specwave", func(t *testing.T, p runtimePaths, _, vd string) {
			must(t, os.Symlink(vd, p.root))
		}, "symbolic link"},
		{"symlinked run", func(t *testing.T, p runtimePaths, _, vd string) {
			must(t, os.Mkdir(p.root, 0o700))
			must(t, os.Symlink(vd, p.run))
		}, "symbolic link"},
		{"run is a file", func(t *testing.T, p runtimePaths, _, _ string) {
			must(t, os.Mkdir(p.root, 0o700))
			must(t, os.WriteFile(p.run, nil, 0o600))
		}, "not a directory"},
		{"symlinked server.log", func(t *testing.T, p runtimePaths, vf, _ string) {
			must(t, os.MkdirAll(p.run, 0o700))
			must(t, os.Symlink(vf, p.serverLog))
		}, "symbolic link"},
		{"symlinked server.json", func(t *testing.T, p runtimePaths, vf, _ string) {
			must(t, os.MkdirAll(p.run, 0o700))
			must(t, os.Symlink(vf, p.serverJSON))
		}, "symbolic link"},
		{"symlinked token", func(t *testing.T, p runtimePaths, vf, _ string) {
			must(t, os.MkdirAll(p.run, 0o700))
			must(t, os.Symlink(vf, p.token))
		}, "symbolic link"},
		{"symlinked hash_key", func(t *testing.T, p runtimePaths, vf, _ string) {
			must(t, os.MkdirAll(p.run, 0o700))
			must(t, os.Symlink(vf, p.hashKey))
		}, "symbolic link"},
		{"dangling server.log symlink", func(t *testing.T, p runtimePaths, vf, _ string) {
			must(t, os.MkdirAll(p.run, 0o700))
			must(t, os.Symlink(vf+".new", p.serverLog))
		}, "symbolic link"},
		{"hard-linked server.log", func(t *testing.T, p runtimePaths, vf, _ string) {
			must(t, os.MkdirAll(p.run, 0o700))
			must(t, os.Link(vf, p.serverLog))
		}, "more than one hard link"},
		{"server.log is a directory", func(t *testing.T, p runtimePaths, _, _ string) {
			must(t, os.MkdirAll(p.serverLog, 0o700))
		}, "not a regular file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			vf, content := victim(t)
			vd := t.TempDir()
			must(t, os.Chmod(vd, 0o755))
			p := pathsFor(dir)
			tt.plant(t, p, vf, vd)

			_, err := ensureRuntimeDir(dir)
			if !errors.Is(err, errUnsafePath) || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Fatalf("err = %v, want unsafe path %q", err, tt.wantMsg)
			}
			assertUntouched(t, vf, content, 0o644)
			if m := fileMode0(t, vd); m != 0o755 {
				t.Errorf("victim dir chmodded to %o", m)
			}
			if _, err := os.Stat(vf + ".new"); !os.IsNotExist(err) {
				t.Error("dangling link target created")
			}

			// serve and stop both refuse with exit 1 and leave the victim alone.
			for _, args := range [][]string{{"serve", "--detach", "--port", "0"}, {"stop"}} {
				code, out, errOut := runCmd(t, dir, args...)
				if code != exitError || !strings.Contains(errOut, "refusing to use") {
					t.Errorf("%v: exit %d stdout %q stderr %q", args, code, out, errOut)
				}
			}
			assertUntouched(t, vf, content, 0o644)
		})
	}
}

func TestOpenCheckedNoFollow(t *testing.T) {
	skipNoSymlinks(t)
	dir := t.TempDir()
	vf, content := victim(t)
	link := filepath.Join(dir, "server.log")
	must(t, os.Symlink(vf, link))

	if _, err := openChecked(link, os.O_CREATE|os.O_WRONLY|os.O_APPEND, fileMode, false); !errors.Is(err, errUnsafePath) {
		t.Errorf("openChecked on a symlink: %v", err)
	}
	// The flag itself, without the Lstat pre-check: the kernel refuses.
	if _, err := os.OpenFile(link, os.O_WRONLY|os.O_APPEND|oNoFollow, 0); err == nil || !isSymlinkLoop(err) {
		t.Errorf("O_NOFOLLOW open = %v, want ELOOP", err)
	}
	if _, err := readTokenFile(link); !errors.Is(err, errUnsafePath) {
		t.Errorf("readTokenFile through a symlink: %v", err)
	}
	if _, err := readServerInfo(link); !errors.Is(err, errUnsafePath) {
		t.Errorf("readServerInfo through a symlink: %v", err)
	}
	assertUntouched(t, vf, content, 0o644)

	// A symlinked token file is never moved, removed, or followed.
	if err := removeTokenFileIf(link, hashToken(strings.TrimSpace(content))); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("symlink moved or removed: %v", err)
	}

	// Regular files still work.
	reg := filepath.Join(dir, "plain")
	f, err := openChecked(reg, os.O_CREATE|os.O_WRONLY|os.O_APPEND, fileMode, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}

func TestCheckRuntimeDirMissingIsFine(t *testing.T) {
	dir := t.TempDir()
	if err := checkRuntimeDir(pathsFor(dir)); err != nil {
		t.Error(err)
	}
	must(t, os.Mkdir(filepath.Join(dir, brand.DirName), 0o700))
	if err := checkRuntimeDir(pathsFor(dir)); err != nil {
		t.Error(err)
	}
}

// Security round 1, finding 3: the read-compare-remove window. A successor
// that writes its token while the old one is being removed keeps its file.
func TestRemoveTokenFileIfRace(t *testing.T) {
	tests := []struct {
		name      string
		hash      string // hash passed to removeTokenFileIf
		successor bool   // write a new token file inside the window
		wantFile  string // "" means no file afterwards
	}{
		{"ours, no successor", hashToken("old"), false, ""},
		{"ours, successor writes meanwhile", hashToken("old"), true, "new"},
		{"not ours, restored", hashToken("other"), false, "old"},
		{"not ours, successor writes meanwhile", hashToken("other"), true, "new"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "token")
			must(t, writeTokenFile(path, "old"))
			if tt.successor {
				old := afterTokenSetAside
				afterTokenSetAside = func() { must(t, writeTokenFile(path, "new")) }
				t.Cleanup(func() { afterTokenSetAside = old })
			}
			if err := removeTokenFileIf(path, tt.hash); err != nil {
				t.Fatal(err)
			}
			got, err := readTokenFile(path) // also checks one hard link, no symlink
			switch {
			case tt.wantFile == "" && !errors.Is(err, os.ErrNotExist):
				t.Errorf("file left: %q, %v", got, err)
			case tt.wantFile != "" && (err != nil || got != tt.wantFile):
				t.Errorf("file = %q, %v; want %q", got, err, tt.wantFile)
			}
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if e.Name() != "token" {
					t.Errorf("leftover %s", e.Name())
				}
			}
		})
	}
}

// Security round 1, finding 4: a slow /healthz is retried before the record
// and token file are deleted as stale.
func TestRunningServerRetriesSlowProbe(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	var calls atomic.Int32
	real := api.NewHandler(api.Options{Version: version, PID: os.Getpid(), Port: port})
	slow := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			time.Sleep(probeClient.Timeout + 200*time.Millisecond) // first probe times out
		}
		real.ServeHTTP(w, r)
	})}
	go func() { _ = slow.Serve(ln) }()
	t.Cleanup(func() { _ = slow.Close() })

	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec := serverInfo{PID: os.Getpid(), Host: "127.0.0.1", Port: port, TokenHash: hashToken("live")}
	must(t, writeServerInfo(p.serverJSON, rec))
	must(t, writeTokenFile(p.token, "live"))

	s, st := runningServer(context.Background(), p)
	if st != recordLive || s.PID != os.Getpid() {
		t.Fatalf("busy server treated as stale (probes %d)", calls.Load())
	}
	if calls.Load() < 2 {
		t.Errorf("probes = %d, want a retry", calls.Load())
	}
	for _, f := range []string{p.serverJSON, p.token} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s deleted: %v", f, err)
		}
	}
}

func TestProbePatientGivesUp(t *testing.T) {
	t.Run("dead pid: no retry", func(t *testing.T) {
		rec := serverInfo{PID: exitedPID(t), Host: "127.0.0.1", Port: freePort(t)}
		start := time.Now()
		if live, _ := probePatient(context.Background(), rec); live {
			t.Fatal("dead pid reported live")
		}
		if d := time.Since(start); d >= probeBackoff {
			t.Errorf("took %s; a dead pid must not be retried", d)
		}
	})
	t.Run("live pid, nothing answers", func(t *testing.T) {
		rec := serverInfo{PID: os.Getpid(), Host: "127.0.0.1", Port: freePort(t)}
		start := time.Now()
		if live, _ := probePatient(context.Background(), rec); live {
			t.Fatal("reported live")
		}
		if d := time.Since(start); d < probeBackoff+2*probeBackoff {
			t.Errorf("took %s; want %d attempts with backoff", d, probeAttempts)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if live, _ := probePatient(ctx, serverInfo{PID: os.Getpid(), Host: "127.0.0.1", Port: freePort(t)}); live {
			t.Fatal("reported live")
		}
	})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
