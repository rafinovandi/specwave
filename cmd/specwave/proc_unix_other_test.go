//go:build unix && !darwin && !linux

package main

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"testing"
)

// ownZombiePID skips: on Unix systems other than macOS and Linux the check is
// kill(pid, 0), which an own zombie passes (ADR-071, ARCHITECTURE §11
// remaining risk 3), so the forwarder is not expected to refuse it there.
func ownZombiePID(t *testing.T) int {
	t.Helper()
	t.Skip("an own zombie passes kill(pid, 0) on this Unix (ADR-071, remaining risk 3)")
	return 0
}

// TestOwnProcessAliveSignalPermission: on Unix systems other than macOS and
// Linux the owner check is the kernel's signal permission, nothing more: for
// a caller that may signal every process (root) pid 1 counts as its own
// (ADR-066, ADR-071, ARCHITECTURE §11 remaining risk 3). Runs as root and
// non-root alike.
func TestOwnProcessAliveSignalPermission(t *testing.T) {
	want := syscall.Kill(1, 0) == nil
	if got := ownProcessAlive(1); got != want {
		t.Errorf("ownProcessAlive(1) = %v, want %v (kill(1, 0) succeeded: %v)", got, want, want)
	}
}

// TestHookRefusesOtherUsersPID is the scenario "Recorded pid belongs to
// another user" on Unix systems other than macOS and Linux (SEC-07, NFR-05):
// pid 1 (init) runs as root, so for any other user kill(1, 0) gives EPERM
// and the record is refused (ADR-066). A root caller passes there
// (ADR-071, remaining risk 3); macOS and Linux run the version in
// proc_record_test.go, which has no root skip.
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
