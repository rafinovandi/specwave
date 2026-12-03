//go:build unix

package main

import (
	"errors"
	"os"
	"strconv"
	"syscall"
	"testing"
)

// TestOwnProcessAlive covers the same-user liveness check (SEC-07, NFR-05,
// ADR-066).
func TestOwnProcessAlive(t *testing.T) {
	if !ownProcessAlive(os.Getpid()) {
		t.Error("own pid: not alive")
	}
	for _, pid := range []int{0, -1} {
		if ownProcessAlive(pid) {
			t.Errorf("pid %d: alive", pid)
		}
	}
	if strconv.IntSize == 64 {
		// The kernel sees the low 32 bits: kill(0, 0), kill(-1, 0), and
		// kill(own pid, 0) all succeed, so only the maxPID bound refuses
		// these (F1 of fix-forwarder-server-pid).
		for _, pid := range []int64{1 << 31, 1<<32 - 1, 1 << 32, 1<<32 + int64(os.Getpid())} {
			if ownProcessAlive(int(pid)) {
				t.Errorf("pid %d above maxPID: alive", pid)
			}
		}
	}
	pid := exitedPID(t)
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Logf("exited pid %d: kill(pid, 0) = %v, reused before the check; not asserted", pid, err)
	} else if ownProcessAlive(pid) {
		t.Errorf("exited pid %d: alive", pid)
	}
	t.Run("pid 1 of another user", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root may signal pid 1")
		}
		if ownProcessAlive(1) {
			t.Error("pid 1: alive for a non-root user")
		}
		if !processAlive(1) {
			t.Error("processAlive(1) = false; it still counts EPERM as alive for serve and doctor")
		}
	})
	// The owner check is the kernel's signal permission, nothing more: for a
	// caller that may signal every process (root, CAP_KILL) pid 1 counts as
	// its own (ADR-066, remaining risk 3). Runs as root and non-root alike.
	t.Run("signal permission decides", func(t *testing.T) {
		want := syscall.Kill(1, 0) == nil
		if got := ownProcessAlive(1); got != want {
			t.Errorf("ownProcessAlive(1) = %v, want %v (kill(1, 0) succeeded: %v)", got, want, want)
		}
	})
}
