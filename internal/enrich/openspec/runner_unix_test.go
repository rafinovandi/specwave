//go:build unix

package openspec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pidFile returns a path the fake binary writes pids to, handed over by the
// environment.
func pidFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pids")
	t.Setenv("FAKE_PIDS", p)
	return p
}

func readPids(t *testing.T, path string, want int) []int {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		b, _ := os.ReadFile(path)
		f := strings.Fields(string(b))
		if len(f) >= want {
			out := make([]int, len(f))
			for i, s := range f {
				n, err := strconv.Atoi(s)
				if err != nil {
					t.Fatalf("pid file %q", b)
				}
				out[i] = n
			}
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("the fake binary wrote %d pids, want %d", len(f), want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// runUntilPids runs the fake binary and ends the invocation only once it has
// written want pids, so a loaded host cannot kill it before its first exec has
// reported (a fixed short deadline did, five times). The runner takes the same
// kill path for a cancelled context as for a deadline; the 20 s deadline only
// bounds a stuck test.
func runUntilPids(t *testing.T, pids string, want int, args ...string) ([]int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := ExecRunner{}.Run(ctx, t.TempDir(), args...)
		done <- err
	}()
	got := readPids(t, pids, want)
	cancel()
	return got, <-done
}

// gone waits for pid to disappear: kill -0 fails once the process is dead and
// reaped.
func gone(pid int) bool {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// FR-22, NFR-05: after the timeout no process of the invocation is left, not
// even one that was not the direct child.
func TestExecRunnerTimeoutLeavesNoProcess_FR22(t *testing.T) {
	pids := pidFile(t)
	// The direct child (sh) and a grandchild (sleep, as a version-manager
	// shim that does not exec into the CLI would leave).
	fakeBinary(t, `echo $$ >> "$FAKE_PIDS"; /bin/sleep 30 & echo $! >> "$FAKE_PIDS"; wait`)
	got, err := runUntilPids(t, pids, 2, "status", "--all", "--json")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	for _, pid := range got {
		if !gone(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			t.Errorf("process %d survived the timeout", pid)
		}
	}
}

// The direct child that execs into the CLI is gone too.
func TestExecRunnerTimeoutKillsChild_FR22(t *testing.T) {
	pids := pidFile(t)
	fakeBinary(t, `echo $$ >> "$FAKE_PIDS"; exec /bin/sleep 30`)
	got, err := runUntilPids(t, pids, 1, "list", "--json")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	pid := got[0]
	if !gone(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("process %d survived the timeout", pid)
	}
}
