//go:build windows

package main

import (
	"io/fs"
	"os"
)

// oNoFollow is 0: Windows has no O_NOFOLLOW. The Lstat check before the
// open and the descriptor check after it refuse symlinks instead.
const oNoFollow = 0

// foreignOwner is not checked on Windows; the runtime directory relies on
// the user profile's ACLs.
func foreignOwner(fs.FileInfo) (int, bool) { return 0, false }

func singleLink(fs.FileInfo) bool { return true }

func isSymlinkLoop(error) bool { return false }

// chmodDir uses the path: the entry was checked not to be a symlink just
// before, and Windows only maps the read-only bit anyway.
func chmodDir(_ *os.File, path string) error { return os.Chmod(path, dirMode) }
