//go:build windows

package transcript

import "io/fs"

// oNoFollow is 0: Windows has no O_NOFOLLOW. The Lstat checks before the
// open and the descriptor check after it refuse symlinks instead.
const oNoFollow = 0

// oNonBlock is 0: Windows has no FIFOs at a file path to block on.
const oNonBlock = 0

// foreignOwner is not checked on Windows; the user profile's ACLs protect
// ~/.claude (POSIX owners do not apply).
func foreignOwner(fs.FileInfo) (int, bool) { return 0, false }

func singleLink(fs.FileInfo) bool { return true }

func isSymlinkLoop(error) bool { return false }
