//go:build unix && !darwin && !linux

package main

import "syscall"

// ownProcessAlive reports whether pid is a running process of the user who
// runs this one (ADR-066). On Unix systems other than macOS and Linux, which
// are not release targets, Specwave does not read the kernel's process record
// (ADR-071): the check is kill(pid, 0) == nil, so EPERM (another user's
// process) counts as not alive. Two gaps remain there: a zombie passes, and
// for a caller that may signal every process (root) another user's process
// passes too (ARCHITECTURE §11, remaining risk 3). A pid above maxPID is
// refused before the system call, which would see only its low 32 bits.
func ownProcessAlive(pid int) bool {
	return pid > 0 && pid <= maxPID && syscall.Kill(pid, 0) == nil
}
