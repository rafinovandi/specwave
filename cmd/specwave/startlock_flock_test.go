//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package main

import "syscall"

// unsupportedLockErrors are flock errors of a file system without advisory
// locks; otherLockError is one that is not.
func unsupportedLockErrors() []error {
	return []error{syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.ENOSYS, syscall.ENOLCK}
}

var otherLockError error = syscall.EIO
