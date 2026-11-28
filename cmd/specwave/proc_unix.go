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
