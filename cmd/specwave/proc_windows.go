//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
)

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259        // STILL_ACTIVE exit code
	detachedProcess                = 0x00000008 // DETACHED_PROCESS creation flag
	wsaeaddrinuse                  = syscall.Errno(10048)
)

// processAlive reports whether pid is a running process, whoever owns it.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	return code == stillActive
}

// serverProcessAlive reports whether pid can be this project's running
// server for serve, stop, status, and doctor. On Windows it stays the looser
// processAlive (ADR-071): an elevated server must still be found from a
// non-elevated shell, and Windows has no zombie state; /healthz must still
// answer with the pid.
func serverProcessAlive(pid int) bool {
	return processAlive(pid)
}

// ownProcessAlive reports whether pid is a running process whose token user
// is the user of this process (ADR-066). Any error counts as not alive, so a
// process this one may not query (another user's, or an elevated one) is
// refused. A pid above maxPID is refused before OpenProcess, which would see
// only uint32(pid) and so take 2^32 plus a live pid as that process.
func ownProcessAlive(pid int) bool {
	if pid <= 0 || pid > maxPID {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil || code != stillActive {
		return false
	}
	var tok syscall.Token
	if err := syscall.OpenProcessToken(h, syscall.TOKEN_QUERY, &tok); err != nil {
		return false
	}
	defer tok.Close()
	them, err := tokenUserSID(tok)
	if err != nil {
		return false
	}
	self, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return false
	}
	defer self.Close()
	me, err := tokenUserSID(self)
	return err == nil && me != "" && them == me
}

// tokenUserSID returns the string form of the user SID of tok.
func tokenUserSID(tok syscall.Token) (string, error) {
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String()
}

// terminate kills the server: Windows has no SIGTERM for a detached process.
// stop removes the runtime file the server could not remove itself
// (documented limitation in design.md).
func terminate(p *os.Process) error {
	return p.Kill()
}

func detachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
		HideWindow:    true,
	}
}

func addrInUse(err error) bool {
	return errors.Is(err, wsaeaddrinuse) || errors.Is(err, syscall.EADDRINUSE)
}
