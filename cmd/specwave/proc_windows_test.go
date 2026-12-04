//go:build windows

package main

import "testing"

// pidInUse reports whether any process, of any user, holds pid. Tests use it
// to tell a reused pid from the check under test.
func pidInUse(pid int) bool {
	return processAlive(pid)
}

// ownZombiePID skips: Windows has no zombie state (ADR-071).
func ownZombiePID(t *testing.T) int {
	t.Helper()
	t.Skip("Windows has no zombie process state")
	return 0
}
