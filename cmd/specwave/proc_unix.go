//go:build unix

package main

import (
	"errors"
	"os"
	"syscall"
)

// processAlive reports whether pid exists. EPERM means it exists but belongs
// to another user; the /healthz pid check filters that case.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// ownProcessAlive reports whether pid is a running process of the user who
// runs this one (ADR-066). Unlike processAlive, EPERM counts as not alive:
// the hook forwarder has no /healthz check after it, and another user must
// not be able to stand in for a crashed server by taking its pid. A pid
// above maxPID is refused before the system call, which would see only its
// low 32 bits (2^32 would become kill(0, 0), the caller's process group).
// The owner check is the kernel's signal permission: for a caller that may
// signal every process (root, CAP_KILL) it only checks that pid is running
// (ADR-066, remaining risk 3 in ARCHITECTURE §11).
func ownProcessAlive(pid int) bool {
	return pid > 0 && pid <= maxPID && syscall.Kill(pid, 0) == nil
}

// terminate asks the server to shut down gracefully.
func terminate(p *os.Process) error {
	return p.Signal(syscall.SIGTERM)
}

// detachAttr starts the background server in its own session, so it outlives
// the terminal or hook process that launched it.
func detachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func addrInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}
