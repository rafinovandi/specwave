//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	errorLockViolation      = syscall.Errno(33)
	errorIOPending          = syscall.Errno(997)
	errorInvalidFunction    = syscall.Errno(1)
	errorNotSupported       = syscall.Errno(50)
)

var (
	modKernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modKernel32.NewProc("LockFileEx")
	procUnlockFileEx = modKernel32.NewProc("UnlockFileEx")
)

// tryLockFile takes an exclusive byte-range lock on the first byte of f
// without blocking. It reports false while another handle holds it.
func tryLockFile(f *os.File) (bool, error) {
	var ol syscall.Overlapped
	r, _, e := procLockFileEx.Call(f.Fd(), lockfileExclusiveLock|lockfileFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
	if r != 0 {
		return true, nil
	}
	if errors.Is(e, errorLockViolation) || errors.Is(e, errorIOPending) {
		return false, nil
	}
	return false, e
}

// lockUnsupported reports a LockFileEx error that means the file system
// cannot lock (ERROR_NOT_SUPPORTED, ERROR_INVALID_FUNCTION, or any error
// that matches errors.ErrUnsupported).
func lockUnsupported(err error) bool {
	return errors.Is(err, errorNotSupported) || errors.Is(err, errorInvalidFunction) ||
		errors.Is(err, errors.ErrUnsupported)
}

// unlockFile drops the lock; closing the handle would drop it too.
func unlockFile(f *os.File) {
	var ol syscall.Overlapped
	_, _, _ = procUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&ol)))
}
