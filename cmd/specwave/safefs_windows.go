//go:build windows

package main

import (
	"io/fs"
	"os"
)

// oNoFollow is 0: Windows has no O_NOFOLLOW. The Lstat check before the
// open and the descriptor check after it refuse symlinks instead.
const oNoFollow = 0

// oNonBlock is 0: Windows has no FIFOs at a file path to block on, and the
// descriptor check refuses anything that is not a regular file.
const oNonBlock = 0

// checkPrivateMode is not checked on Windows, where Go's mode bits do not
// reflect ACLs; the runtime directory relies on the user profile's ACLs.
func checkPrivateMode(string, fs.FileInfo) error { return nil }

// foreignOwner is not checked on Windows; the runtime directory relies on
// the user profile's ACLs.
func foreignOwner(fs.FileInfo) (int, bool) { return 0, false }

func singleLink(fs.FileInfo) bool { return true }

func isSymlinkLoop(error) bool { return false }

// chmodDir uses the path: the entry was checked not to be a symlink just
// before, and Windows only maps the read-only bit anyway.
func chmodDir(_ *os.File, path string) error { return os.Chmod(path, dirMode) }
