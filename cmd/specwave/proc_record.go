//go:build darwin || linux

package main

import "os"

// procRecord is what the kernel's own record of a process says about it
// (ADR-071): the pid the record names, whether the process is running, and
// its real and effective user ids. proc_darwin.go reads it with the
// kern.proc.pid sysctl, proc_linux.go from /proc/<pid>/status.
type procRecord struct {
	pid     int    // the pid the record names
	running bool   // false for a zombie, a process still being created, or a dead task
	zombie  bool   // exited and not yet reaped by its parent
	ruid    uint32 // real user id
	euid    uint32 // effective user id
}

// ownProcessAlive reports whether pid is a running process of the user who
// runs this one (ADR-066, ADR-071). It reads the process's kernel record
// instead of asking kill(pid, 0): on macOS kill(pid, 0) succeeds for a zombie
// of any user before the kernel checks signal permission, on every Unix it
// succeeds for the caller's own zombie, and for a caller that may signal
// every process (root, CAP_KILL) it says nothing about the owner. So a pid
// counts only when its record names that pid, is running (not a zombie), and
// has a real and an effective user id both equal to this process's real user
// id, for every caller, root included. Any error, or no record, is "not
// alive" (fail closed). A pid outside 1..maxPID is refused before any system
// call: the kernel would see only its low 32 bits.
func ownProcessAlive(pid int) bool {
	if pid <= 0 || pid > maxPID {
		return false
	}
	rec, found, err := readProcRecord(pid)
	if err != nil || !found {
		return false
	}
	return ownRunning(rec, pid, os.Getuid())
}

// ownRunning is the decision of ownProcessAlive on a record already read.
func ownRunning(rec procRecord, pid, uid int) bool {
	if uid < 0 || int64(uid) > int64(^uint32(0)) {
		return false
	}
	u := uint32(uid)
	return rec.pid == pid && rec.running && !rec.zombie && rec.ruid == u && rec.euid == u
}
