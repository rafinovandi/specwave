//go:build !(darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows)

package main

import "errors"

// No lock on this platform, so no lock error to classify.
func unsupportedLockErrors() []error { return nil }

var otherLockError = errors.New("lock failed")
