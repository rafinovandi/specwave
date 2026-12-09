package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"
)

// TestStartLockSerializes: a second acquire waits while the first holds the
// lock (in this process too: each acquire opens its own file description),
// a cancelled wait returns the context error, release is idempotent, and
// the lock file is a private regular file that stays after release.
func TestStartLockSerializes(t *testing.T) {
	paths, err := ensureRuntimeDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	release, err := acquireStartLock(context.Background(), paths)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := acquireStartLock(ctx, paths); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second acquire while held: %v, want the context deadline", err)
	}
	if waited := time.Since(start); waited < 100*time.Millisecond {
		t.Errorf("second acquire returned after %s, want it to wait", waited)
	}

	// A waiter gets the lock once the holder releases it.
	got := make(chan error, 1)
	go func() {
		r, err := acquireStartLock(context.Background(), paths)
		if err == nil {
			r()
		}
		got <- err
	}()
	time.Sleep(50 * time.Millisecond)
	release()
	release() // idempotent
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("waiter after release: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waiter did not get the lock after release")
	}

	fi, err := os.Lstat(paths.startLock)
	if err != nil {
		t.Fatalf("lock file after release: %v", err)
	}
	if !fi.Mode().IsRegular() {
		t.Errorf("lock file mode %v, want a regular file", fi.Mode())
	}
	if runtime.GOOS != "windows" {
		if m := fi.Mode().Perm(); m != fileMode {
			t.Errorf("lock file mode %o, want %o", m, fileMode)
		}
	}
}

// TestStartLockRefusesUnsafeFile: a serve.lock that is a symlink is never
// opened through, and the runtime-dir check refuses it like server.json
// (SEC-05).
func TestStartLockRefusesUnsafeFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	dir := t.TempDir()
	paths, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(target, paths.startLock); err != nil {
		t.Fatal(err)
	}
	if _, err := acquireStartLock(context.Background(), paths); !errors.Is(err, errUnsafePath) {
		t.Errorf("acquire through a symlink: %v, want errUnsafePath", err)
	}
	if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("symlink target was created: %v", err)
	}
	if _, err := ensureRuntimeDir(dir); !errors.Is(err, errUnsafePath) {
		t.Errorf("ensureRuntimeDir with a symlinked serve.lock: %v, want errUnsafePath", err)
	}
}

// TestStartLockUnsupportedFileSystem covers the review finding F1: on a file
// system without advisory locks (ENOTSUP, EOPNOTSUPP, ENOSYS, ENOLCK on Unix,
// ERROR_NOT_SUPPORTED, ERROR_INVALID_FUNCTION on Windows) acquireStartLock
// returns a usable, idempotent release and no error, so serve starts
// unserialized as in 0.1.0 instead of exiting 1. Any other lock error still
// fails, and the release never unlocks a lock it does not hold.
func TestStartLockUnsupportedFileSystem(t *testing.T) {
	errs := unsupportedLockErrors()
	if len(errs) == 0 {
		t.Skip("no start lock on this platform")
	}
	paths, err := ensureRuntimeDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inject := func(err error) {
		t.Helper()
		prev := tryLock
		tryLock = func(*os.File) (bool, error) { return false, err }
		t.Cleanup(func() { tryLock = prev })
	}
	for _, lockErr := range errs {
		inject(lockErr)
		start := time.Now()
		release, err := acquireStartLock(context.Background(), paths)
		if err != nil {
			t.Fatalf("lock error %v: acquire failed with %v, want a lock-free start", lockErr, err)
		}
		if release == nil {
			t.Fatalf("lock error %v: nil release", lockErr)
		}
		if waited := time.Since(start); waited > time.Second {
			t.Errorf("lock error %v: acquire waited %s, want no wait", lockErr, waited)
		}
		release()
		release() // idempotent
	}

	inject(otherLockError)
	if _, err := acquireStartLock(context.Background(), paths); err == nil || !errors.Is(err, otherLockError) {
		t.Errorf("lock error %v: acquire gave %v, want that error", otherLockError, err)
	}

	// Back to the real lock: the fallback left nothing held.
	tryLock = tryLockFile
	release, err := acquireStartLock(context.Background(), paths)
	if err != nil {
		t.Fatalf("real lock after the fallback: %v", err)
	}
	release()
}

// startedPIDs reads the pids of every "server started" line in server.log.
func startedPIDs(t *testing.T, dir string) []int {
	t.Helper()
	b, err := os.ReadFile(pathsFor(dir).serverLog)
	if err != nil {
		return nil
	}
	var pids []int
	for _, m := range regexp.MustCompile(`msg="server started".* pid=(\d+)`).FindAllSubmatch(b, -1) {
		pid, err := strconv.Atoi(string(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	sort.Ints(pids)
	return pids
}

// TestBinaryConcurrentStartsLeaveOneServer covers FR-04 "Idempotent start"
// under overlap with port 0 (start-server-on-first-prompt, stage 3 defect):
// several "serve --detach --quiet --port 0" started at the same moment in
// one project, as the plugin's SessionStart and first-prompt start commands
// do, leave exactly one server, the one server.json names. Without the start
// lock every start bound a free port of its own and all but the recorded
// server kept running unseen by stop, status, and doctor.
func TestBinaryConcurrentStartsLeaveOneServer(t *testing.T) {
	const rounds, starts = 3, 4
	for round := 0; round < rounds; round++ {
		dir := t.TempDir()
		t.Cleanup(func() {
			for _, pid := range startedPIDs(t, dir) {
				if p, err := os.FindProcess(pid); err == nil && pidInUse(pid) {
					_ = p.Kill()
				}
			}
		})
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
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, binPath, "serve", "--detach", "--quiet", "--port", "0")
				cmd.Dir = dir
				var o, e bytes.Buffer
				cmd.Stdout, cmd.Stderr = &o, &e
				<-gate
				err := cmd.Run()
				code := 0
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					code = ee.ExitCode()
				} else if err != nil {
					code = -1
				}
				results[i] = out{code, o.String(), e.String()}
			}()
		}
		close(gate)
		wg.Wait()

		for i, r := range results {
			if r.code != 0 || r.stdout != "" || r.stderr != "" {
				t.Errorf("round %d start %d: exit %d stdout %q stderr %q", round, i, r.code, r.stdout, r.stderr)
			}
		}
		s := waitRecord(t, dir)
		// A losing child exits within its lock wait; give it time to log.
		time.Sleep(300 * time.Millisecond)
		pids := startedPIDs(t, dir)
		var alive []int
		for _, pid := range pids {
			if pidInUse(pid) {
				alive = append(alive, pid)
			}
		}
		if len(pids) != 1 || len(alive) != 1 || alive[0] != s.PID {
			t.Fatalf("round %d: servers started %v, alive %v, want only the recorded pid %d", round, pids, alive, s.PID)
		}
		if h, err := probeHealth(context.Background(), "127.0.0.1", s.Port); err != nil || h.PID != s.PID {
			t.Fatalf("round %d: healthz %+v %v, want pid %d", round, h, err, s.PID)
		}
	}
}
