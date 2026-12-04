//go:build unix

package main

import (
	"errors"
	"os"
	"syscall"
)

// serverProcessAlive reports whether pid can be this project's running
// server for serve, stop, status, and doctor. On Unix it is ownProcessAlive
// (ADR-071): a zombie is not a running server, and the server that wrote a
// server.json this user owns ran as this user, so another user's process
// holding the recorded pid is never this project's server, whatever its
// /healthz answers.
func serverProcessAlive(pid int) bool {
	return ownProcessAlive(pid)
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
