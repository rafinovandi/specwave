//go:build windows

package store

import (
	"io/fs"
	"os"
)

// oNoFollow is 0: Windows has no O_NOFOLLOW. The Lstat check before the open
// and the descriptor check after it refuse symlinks instead.
const oNoFollow = 0

// oNonBlock is 0: Windows has no FIFOs at a file path to block on.
const oNonBlock = 0

// oDirectory is 0: Windows has no O_DIRECTORY; the descriptor check refuses
// anything that is not a directory.
const oDirectory = 0

// foreignOwner is not checked on Windows; the store relies on the user
// profile's ACLs (POSIX modes do not apply, design.md).
func foreignOwner(fs.FileInfo) (int, bool) { return 0, false }

func singleLink(fs.FileInfo) bool { return true }

func isSymlinkLoop(error) bool { return false }

// chmodFile uses the path: the entry was checked not to be a symlink just
// before, and Windows maps only the read-only bit anyway.
func chmodFile(_ *os.File, path string, mode fs.FileMode) error { return os.Chmod(path, mode) }
