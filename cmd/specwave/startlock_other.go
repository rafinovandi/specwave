//go:build !(darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows)

package main

import "os"

// tryLockFile has no flock on this platform (no release target): starts are
// not serialized here, as before start-server-on-first-prompt.
func tryLockFile(*os.File) (bool, error) { return true, nil }

func unlockFile(*os.File) {}

// lockUnsupported is never reached: tryLockFile here never fails.
func lockUnsupported(error) bool { return false }
