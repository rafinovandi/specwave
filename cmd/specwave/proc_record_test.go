//go:build darwin || linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/api"
)

// Tests for the kernel process record behind ownProcessAlive on macOS and
// Linux (ADR-071; SEC-07, NFR-05, FR-04): a zombie is never a running server,
// and the owner is the record's user ids, for every caller, root included.

// nobodyID is the user and group id foreign processes run as when the test
// runs as root.
const nobodyID = 65534

// zombieChild starts a child that exits at once and is not reaped, so its pid
// stays a zombie until reap is called (also at cleanup). With cred, the child
// runs as that user (root only) and is the system's true command, since the
// test binary's private build directory is closed to other users. It waits
// until the kernel record says zombie.
func zombieChild(t *testing.T, cred *syscall.Credential) (pid int, reap func()) {
	t.Helper()
	cmd := exec.Command(binPath, "version")
	if cred != nil {
		trueCmd, err := exec.LookPath("true")
		if err != nil {
			t.Skipf("no true command for a child of another user: %v", err)
		}
		cmd = exec.Command(trueCmd)
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid = cmd.Process.Pid
	reaped := false
	reap = func() {
		if !reaped {
			reaped = true
			_ = cmd.Wait()
		}
	}
	t.Cleanup(reap)
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec, found, err := readProcRecord(pid)
		if err == nil && found && rec.zombie {
			return pid, reap
		}
		if time.Now().After(deadline) {
			t.Fatalf("child %d is not a zombie after 5 s: %+v, found %v, err %v", pid, rec, found, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ownZombiePID is zombieChild for tests built on every OS
// (TestStage3ForwarderFailsOpen): the pid of an exited child of this test
// that stays unreaped until cleanup.
func ownZombiePID(t *testing.T) int {
	t.Helper()
	pid, _ := zombieChild(t, nil)
	return pid
}

// otherUsersPID returns the pid of a running process of another user: pid 1
// (launchd, systemd, init, or docker-init, normally root) for a non-root
// test, else a sleeping child started as nobody, killed at cleanup. A
// non-root test whose pid 1 runs as its own user (a container started as
// that user) is skipped.
func otherUsersPID(t *testing.T) int {
	t.Helper()
	if os.Getuid() != 0 {
		rec, found, err := readProcRecord(1)
		if err != nil || !found {
			t.Fatalf("pid 1 record %+v, found %v, err %v", rec, found, err)
		}
		if rec.ruid == uint32(os.Getuid()) {
			t.Skipf("pid 1 runs as uid %d, this test's user; no process of another user to use", rec.ruid)
		}
		return 1
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skipf("no sleep command for a process of another user: %v", err)
	}
	cmd := exec.Command(sleep, "60")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: nobodyID, Gid: nobodyID, NoSetGroups: true}}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pid := cmd.Process.Pid
	deadline := time.Now().Add(5 * time.Second)
	for {
		if rec, found, err := readProcRecord(pid); err == nil && found && rec.running && rec.ruid == nobodyID {
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("child %d never ran as uid %d", pid, nobodyID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestProcessRecordOwnPID checks the record of the test process itself: the
// offsets (macOS) and fields (Linux) the check reads give this pid, running,
// and this user as real and effective user (ADR-071).
func TestProcessRecordOwnPID(t *testing.T) {
	rec, found, err := readProcRecord(os.Getpid())
	if err != nil || !found {
		t.Fatalf("own record: found %v, err %v", found, err)
	}
	uid := uint32(os.Getuid())
	if rec.pid != os.Getpid() || !rec.running || rec.zombie || rec.ruid != uid || rec.euid != uint32(os.Geteuid()) {
		t.Errorf("own record %+v; want pid %d, running, real uid %d, effective uid %d", rec, os.Getpid(), uid, os.Geteuid())
	}
	if !ownRunning(rec, os.Getpid(), os.Getuid()) {
		t.Error("ownRunning refuses the test's own record")
	}
}

// TestProcessRecordPID1: pid 1 has a running record (launchd on macOS runs
// as root, uid 0), and ownProcessAlive(1) holds exactly when both its user
// ids are this test's real user id.
func TestProcessRecordPID1(t *testing.T) {
	rec, found, err := readProcRecord(1)
	if err != nil || !found {
		t.Fatalf("pid 1: found %v, err %v", found, err)
	}
	if rec.pid != 1 || !rec.running || rec.zombie {
		t.Errorf("pid 1 record %+v; want pid 1, running", rec)
	}
	if runtime.GOOS == "darwin" && (rec.ruid != 0 || rec.euid != 0) {
		t.Errorf("launchd record %+v; want uid 0", rec)
	}
	own := rec.ruid == uint32(os.Getuid()) && rec.euid == uint32(os.Getuid())
	if got := ownProcessAlive(1); got != own {
		t.Errorf("ownProcessAlive(1) = %v, want %v (pid 1 uids %d/%d, this uid %d)", got, own, rec.ruid, rec.euid, os.Getuid())
	}
}

// TestProcessRecordNoProcess: a pid no process holds has no record.
func TestProcessRecordNoProcess(t *testing.T) {
	pid := exitedPID(t)
	if pidInUse(pid) {
		t.Skipf("pid %d was reused before the check", pid)
	}
	if rec, found, err := readProcRecord(pid); found || err != nil {
		t.Errorf("exited pid %d: record %+v, found %v, err %v; want none", pid, rec, found, err)
	}
	pids := []int64{0, -1}
	if strconv.IntSize == 64 {
		pids = append(pids, maxPID+1, 1<<32+int64(os.Getpid()))
	}
	for _, pid := range pids {
		if _, found, err := readProcRecord(int(pid)); found || err == nil {
			t.Errorf("pid %d: found %v, err %v; want an error", pid, found, err)
		}
	}
}

// TestProcessRecordZombie is the scenario "Zombie pid of the same user is
// refused" at the check itself: a child that has exited and is not reaped
// still passes kill(pid, 0) (the check before ADR-071), and the record says
// zombie, so neither ownProcessAlive nor serverProcessAlive takes it. After
// the reap the pid has no record.
func TestProcessRecordZombie(t *testing.T) {
	pid, reap := zombieChild(t, nil)
	if err := syscall.Kill(pid, 0); err != nil {
		t.Errorf("kill(%d, 0) on an own zombie = %v; the kernel used to accept it", pid, err)
	}
	rec, found, err := readProcRecord(pid)
	if err != nil || !found || rec.pid != pid || rec.running || !rec.zombie || rec.ruid != uint32(os.Getuid()) {
		t.Errorf("zombie record %+v, found %v, err %v; want pid %d, zombie, not running, real uid %d", rec, found, err, pid, os.Getuid())
	}
	if ownProcessAlive(pid) {
		t.Errorf("ownProcessAlive(%d) = true for a zombie", pid)
	}
	if serverProcessAlive(pid) {
		t.Errorf("serverProcessAlive(%d) = true for a zombie", pid)
	}
	reap()
	if ownProcessAlive(pid) || serverProcessAlive(pid) {
		if !pidInUse(pid) {
			t.Errorf("pid %d alive after the reap", pid)
		}
	}
}

// TestOwnRunning is the decision on a record already read (ADR-071): every
// field must agree, the uid comparison holds for root too.
func TestOwnRunning(t *testing.T) {
	ok := procRecord{pid: 42, running: true, ruid: 501, euid: 501}
	if !ownRunning(ok, 42, 501) {
		t.Fatal("matching record refused")
	}
	root := procRecord{pid: 1, running: true}
	if !ownRunning(root, 1, 0) {
		t.Error("root's own process refused for a root caller")
	}
	for _, tt := range []struct {
		name string
		rec  procRecord
		pid  int
		uid  int
	}{
		{"zombie", procRecord{pid: 42, zombie: true, ruid: 501, euid: 501}, 42, 501},
		{"zombie marked running", procRecord{pid: 42, running: true, zombie: true, ruid: 501, euid: 501}, 42, 501},
		{"not running", procRecord{pid: 42, ruid: 501, euid: 501}, 42, 501},
		{"record of another pid", ok, 43, 501},
		{"real uid differs", procRecord{pid: 42, running: true, ruid: 502, euid: 501}, 42, 501},
		{"effective uid differs", procRecord{pid: 42, running: true, ruid: 501, euid: 0}, 42, 501},
		{"root caller, user process", ok, 42, 0},
		{"user caller, root process", root, 1, 501},
		{"negative uid", procRecord{pid: 42, running: true, ruid: ^uint32(0), euid: ^uint32(0)}, 42, -1},
	} {
		if ownRunning(tt.rec, tt.pid, tt.uid) {
			t.Errorf("%s: ownRunning(%+v, %d, %d) = true", tt.name, tt.rec, tt.pid, tt.uid)
		}
	}
}

// TestOwnProcessAliveOwnerDecides replaces "signal permission decides" on
// macOS and Linux (ADR-071): the owner is the record's user ids, so another
// user's process is refused even where kill(pid, 0) succeeds (root,
// CAP_KILL), and pid 1 counts only when it runs as this user.
func TestOwnProcessAliveOwnerDecides(t *testing.T) {
	pid := otherUsersPID(t)
	if ownProcessAlive(pid) || serverProcessAlive(pid) {
		t.Errorf("pid %d of another user counts as this user's", pid)
	}
	if err := syscall.Kill(pid, 0); err == nil {
		t.Logf("kill(%d, 0) succeeds for this caller; the record refused it anyway", pid)
	}
}

// TestHookRefusesZombieServerPID is the scenario "Zombie pid of the same
// user is refused" (ADR-071; SEC-07, NFR-05): the record names an own zombie
// and a live listener answers allow; the PermissionRequest reaches nothing.
func TestHookRefusesZombieServerPID(t *testing.T) {
	pid, reap := zombieChild(t, nil)
	defer reap()
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respAllow)) })
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":`+strconv.Itoa(pid)+`,"host":"127.0.0.1","port":`+strconv.Itoa(srv.port)+`}`)
	hookSendsNothing(t, dir, srv, permissionRq, "pid "+strconv.Itoa(pid))
	hookSendsNothing(t, dir, srv, preToolUse, "pid "+strconv.Itoa(pid))
}

// TestHookRefusesOtherUsersPID is the scenario "Recorded pid belongs to
// another user" and, run as root, "Forwarder that may signal every process"
// (ADR-066, ADR-071; SEC-07, NFR-05): on macOS and Linux no caller, root
// included, forwards to another user's process.
func TestHookRefusesOtherUsersPID(t *testing.T) {
	pid := otherUsersPID(t)
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respPreNote)) })
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":`+strconv.Itoa(pid)+`,"host":"127.0.0.1","port":`+strconv.Itoa(srv.port)+`}`)
	want := "pid " + strconv.Itoa(pid)
	hookSendsNothing(t, dir, srv, preToolUse, want)
	hookSendsNothing(t, dir, srv, permissionRq, want)
}

// TestHookRefusesOtherUsersZombie is the zombie half of "Forwarder that may
// signal every process": the macOS kernel accepts kill(pid, 0) for any
// user's zombie, so only a root caller can create one here to show the
// record refuses it.
func TestHookRefusesOtherUsersZombie(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("only root can start a child as another user")
	}
	pid, reap := zombieChild(t, &syscall.Credential{Uid: nobodyID, Gid: nobodyID, NoSetGroups: true})
	defer reap()
	srv := startFakeHookServer(t, 0)
	srv.setRespond(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(respAllow)) })
	dir := t.TempDir()
	writeRuntimeRecord(t, dir, `{"pid":`+strconv.Itoa(pid)+`,"host":"127.0.0.1","port":`+strconv.Itoa(srv.port)+`}`)
	hookSendsNothing(t, dir, srv, permissionRq, "pid "+strconv.Itoa(pid))
}

// healthSquatter is a loopback listener that answers GET /healthz with
// {"ok":true,"pid":pid}, as a process holding a crashed server's port could,
// and every other request with an allow decision.
func healthSquatter(t *testing.T, pid int) (port int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_ = json.NewEncoder(w).Encode(api.Health{OK: true, PID: pid, Version: "squatter"})
			return
		}
		_, _ = w.Write([]byte(respAllow))
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

// TestBinaryServeReplacesZombieRecord is the scenario "Squatter answers
// health checks with a zombie's pid" (server-lifecycle; FR-04, SEC-07,
// ADR-071): serve --detach must not attach to a listener that answers
// /healthz with the recorded pid while that pid is a zombie.
func TestBinaryServeReplacesZombieRecord(t *testing.T) {
	pid, reap := zombieChild(t, nil)
	defer reap()
	sqPort := healthSquatter(t, pid)
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	must(t, err)
	must(t, writeServerInfo(p.serverJSON, serverInfo{PID: pid, Host: defaultHost, Port: sqPort, TokenHash: hashToken("stale")}))
	if h, err := probeHealth(context.Background(), defaultHost, sqPort); err != nil || h.PID != pid {
		t.Fatalf("squatter /healthz = %+v, %v; want pid %d", h, err, pid)
	}
	cleanupRecorded(t, dir)
	r := runBin(t, dir, "serve", "--port", "0", "--detach", "--quiet")
	s, err := readServerInfo(p.serverJSON)
	if err == nil && s.PID > 0 && s.PID != pid && s.Port != sqPort {
		// Kill the detached server even if the check under test is broken
		// (cleanupRecorded asks that same check).
		t.Cleanup(func() {
			if h, err := probeHealth(context.Background(), defaultHost, s.Port); err == nil && h.PID == s.PID {
				if proc, err := os.FindProcess(s.PID); err == nil {
					_ = proc.Kill()
				}
			}
		})
	}
	if r.code != 0 {
		t.Fatalf("serve --detach: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	if err != nil || s.PID == pid || s.Port == sqPort || s.PID <= 0 {
		t.Fatalf("record after serve: %+v, %v; want a new server, not pid %d on port %d", s, err, pid, sqPort)
	}
	if !liveServer(context.Background(), s) {
		t.Errorf("new server %+v does not answer", s)
	}
	if r := runBin(t, dir, "stop"); r.code != 0 || !strings.Contains(r.stdout, "stopped") {
		t.Errorf("stop: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}

// TestStatusRefusesForeignPIDRecord is the scenario "Another user's pid with
// a matching health answer" (server-lifecycle; FR-04, SEC-07, ADR-071):
// status reports nothing running and stop signals nobody, removes the record,
// and exits 0.
func TestStatusRefusesForeignPIDRecord(t *testing.T) {
	pid := otherUsersPID(t)
	sqPort := healthSquatter(t, pid)
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	must(t, err)
	must(t, writeServerInfo(p.serverJSON, serverInfo{PID: pid, Host: defaultHost, Port: sqPort}))

	code, out, errOut := runCmd(t, dir, "status", "--json")
	var rep struct {
		Running bool `json:"running"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("status --json: exit %d, stdout %q, stderr %q: %v", code, out, errOut, err)
	}
	if rep.Running {
		t.Errorf("status --json reports pid %d of another user as running: %s", pid, out)
	}
	code, out, errOut = runCmd(t, dir, "stop")
	if code != exitOK || !strings.Contains(out, "nothing was running") {
		t.Errorf("stop: exit %d, stdout %q, stderr %q; want 0 and nothing was running", code, out, errOut)
	}
	if _, err := os.Stat(p.serverJSON); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("server.json after stop: %v; want removed", err)
	}
	if !pidInUse(pid) {
		t.Errorf("pid %d of another user is gone after stop", pid)
	}
}

// TestStatusFindsOwnServer is the scenario "This user's running server is
// still found" (server-lifecycle; FR-04, ADR-071): a record naming this
// user's running process, whose /healthz answers with its pid, is running
// for status and attached to by serve.
func TestStatusFindsOwnServer(t *testing.T) {
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	code, out, errOut := runCmd(t, dir, "status", "--json")
	var rep struct {
		Running bool `json:"running"`
		PID     int  `json:"pid"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil || !rep.Running || rep.PID != s.PID {
		t.Fatalf("status --json: exit %d, stdout %q, stderr %q, err %v; want running with pid %d", code, out, errOut, err, s.PID)
	}
	code, out, errOut = runCmd(t, dir, "serve", "--port", "0")
	if code != exitOK || !strings.Contains(out, "already running") {
		t.Errorf("serve: exit %d, stdout %q, stderr %q; want an attach", code, out, errOut)
	}
	if got, _ := readServerInfo(pathsFor(dir).serverJSON); got != s {
		t.Errorf("record changed: %+v -> %+v", s, got)
	}
}
