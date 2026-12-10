//go:build windows

package main

import "syscall"

// unsupportedLockErrors are LockFileEx errors of a file system that cannot
// lock; otherLockError is one that is not.
func unsupportedLockErrors() []error {
	return []error{syscall.Errno(50), syscall.Errno(1)} // ERROR_NOT_SUPPORTED, ERROR_INVALID_FUNCTION
}

var otherLockError error = syscall.Errno(5) // ERROR_ACCESS_DENIED
