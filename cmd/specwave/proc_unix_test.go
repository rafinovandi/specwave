//go:build unix

package main

import (
	"errors"
	"os"
	"strconv"
	"syscall"
	"testing"
)

// pidInUse reports whether any process, of any user, zombies included, holds
// pid: kill(pid, 0) succeeds or fails with EPERM. Tests use it to tell a
// reused pid from the check under test; production code never asks it
// (ADR-071).
func pidInUse(pid int) bool {
	if pid <= 0 || pid > maxPID {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// TestOwnProcessAlive covers the same-user liveness check (SEC-07, NFR-05,
// ADR-066, ADR-071). The owner rule per OS is in
// TestOwnProcessAliveOwnerDecides (macOS, Linux) and
// TestOwnProcessAliveSignalPermission (other Unix).
func TestOwnProcessAlive(t *testing.T) {
	if !ownProcessAlive(os.Getpid()) {
		t.Error("own pid: not alive")
	}
	if !serverProcessAlive(os.Getpid()) {
		t.Error("own pid: serverProcessAlive = false")
	}
	for _, pid := range []int{0, -1} {
		if ownProcessAlive(pid) || serverProcessAlive(pid) {
			t.Errorf("pid %d: alive", pid)
		}
	}
	if strconv.IntSize == 64 {
		// The kernel sees the low 32 bits: kill(0, 0), kill(-1, 0), and
		// kill(own pid, 0) all succeed, so only the maxPID bound refuses
		// these (F1 of fix-forwarder-server-pid).
		for _, pid := range []int64{1 << 31, 1<<32 - 1, 1 << 32, 1<<32 + int64(os.Getpid())} {
			if ownProcessAlive(int(pid)) || serverProcessAlive(int(pid)) {
				t.Errorf("pid %d above maxPID: alive", pid)
			}
		}
	}
	pid := exitedPID(t)
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Logf("exited pid %d: kill(pid, 0) = %v, reused before the check; not asserted", pid, err)
	} else if ownProcessAlive(pid) || serverProcessAlive(pid) {
		t.Errorf("exited pid %d: alive", pid)
	}
	t.Run("pid 1 of another user", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("pid 1 runs as root, the user of this test")
		}
		if err := syscall.Kill(1, 0); !errors.Is(err, syscall.EPERM) {
			t.Skipf("kill(1, 0) = %v, want EPERM; pid 1 is not another user's process here", err)
		}
		if ownProcessAlive(1) {
			t.Error("pid 1: alive for a non-root user")
		}
		// serve, stop, status, and doctor use the same check on Unix
		// (ADR-071): EPERM no longer counts as alive for them.
		if serverProcessAlive(1) {
			t.Error("serverProcessAlive(1) = true for a non-root user")
		}
		if !pidInUse(1) {
			t.Error("pidInUse(1) = false; pid 1 always exists")
		}
	})
}
