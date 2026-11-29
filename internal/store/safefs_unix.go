//go:build unix

package store

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// oNoFollow makes open fail on a final-component symlink.
const oNoFollow = syscall.O_NOFOLLOW

// oNonBlock keeps a read-only open from blocking on a FIFO swapped in after
// the Lstat check; the descriptor check then refuses it.
const oNonBlock = syscall.O_NONBLOCK

// oDirectory makes a directory open fail unless the path is a directory.
const oDirectory = syscall.O_DIRECTORY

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

// chmodFile sets the mode through the open descriptor, so it cannot follow a
// symlink swapped in after the check.
func chmodFile(f *os.File, _ string, mode fs.FileMode) error { return f.Chmod(mode) }

// isSymlinkLoop reports the error open returns for O_NOFOLLOW on a symlink:
// ELOOP on Linux and macOS, EMLINK on FreeBSD.
func isSymlinkLoop(err error) bool {
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK)
}
