//go:build unix

package transcript

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// oNoFollow makes open fail on a final-component symlink.
const oNoFollow = syscall.O_NOFOLLOW

// oNonBlock keeps the open from blocking on a FIFO swapped in after the
// Lstat check; the descriptor check then refuses it.
const oNonBlock = syscall.O_NONBLOCK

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

// singleLink reports whether fi has exactly one hard link.
func singleLink(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return !ok || st.Nlink <= 1
}

// isSymlinkLoop reports the error open returns for O_NOFOLLOW on a symlink:
// ELOOP on Linux and macOS, EMLINK on FreeBSD.
func isSymlinkLoop(err error) bool {
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.EMLINK)
}
