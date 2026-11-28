//go:build unix

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// oNoFollow makes open fail on a final-component symlink.
const oNoFollow = syscall.O_NOFOLLOW

// oNonBlock keeps open from blocking on a FIFO or a terminal device.
const oNonBlock = syscall.O_NONBLOCK

// checkPrivateMode refuses an entry that grants any group or other
// permission bit: server.json and the run directory are written 0600 and
// 0700, and a wider mode means someone else wrote or can change it.
func checkPrivateMode(path string, fi fs.FileInfo) error {
	if perm := fi.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("%w: refusing to use %s: its mode %04o lets other users read or change it", errUnsafePath, path, perm)
	}
	return nil
}

// foreignOwner returns the owner uid when fi is not owned by this user.
func foreignOwner(fi fs.FileInfo) (int, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	if uid := int(st.Uid); uid != os.Getuid() {
		return uid, true
	}
	return 0, false
}

// singleLink reports whether fi has exactly one hard link, so appending to
// it cannot write into a file that also lives elsewhere.
func singleLink(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return !ok || st.Nlink <= 1
}

// chmodDir sets the mode through the open descriptor, so it cannot follow
// a symlink swapped in after the check.
func chmodDir(f *os.File, _ string) error { return f.Chmod(dirMode) }

// isSymlinkLoop reports the error open returns for O_NOFOLLOW on a symlink:
// ELOOP on Linux and macOS, EMLINK on FreeBSD. Any other errno is still a
// failed open, just with the OS's own message.
func isSymlinkLoop(err error) bool {
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK)
}
