package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// The store directory may come from a cloned repository (the default
// store.dir is ./.specwave inside the project), so nothing in it is trusted:
// a committed sessions/<id>/events.jsonl symlink must not make the store
// append to, truncate, or chmod a file elsewhere (SEC-05). Every entry is
// checked with Lstat, files are opened with O_NOFOLLOW where the OS has it,
// and the open descriptor is checked again.
//
// These helpers mirror cmd/specwave/safefs*.go. They are repeated here,
// not shared, because internal/store may import only internal/event from
// this module (ARCHITECTURE §4 dependency rule).

// ErrUnsafePath is matched (errors.Is) by the error for a store path that is
// refused: a symlink, the wrong file type, owned by another user, or (for
// files) more than one hard link.
var ErrUnsafePath = errors.New("store: unsafe path")

// File and directory modes for everything the store creates (SEC-05).
const (
	dirMode  fs.FileMode = 0o700
	fileMode fs.FileMode = 0o600
)

// checkEntry validates fi, the Lstat or Fstat result for path.
func checkEntry(path string, fi fs.FileInfo, wantDir bool) error {
	mode := fi.Mode()
	switch {
	case mode&fs.ModeSymlink != 0:
		return fmt.Errorf("%w: %s is a symbolic link", ErrUnsafePath, path)
	case wantDir && !mode.IsDir():
		return fmt.Errorf("%w: %s is not a directory", ErrUnsafePath, path)
	case !wantDir && !mode.IsRegular():
		return fmt.Errorf("%w: %s is not a regular file", ErrUnsafePath, path)
	}
	if uid, ok := foreignOwner(fi); ok {
		return fmt.Errorf("%w: %s is owned by uid %d, not by this user", ErrUnsafePath, path, uid)
	}
	if !wantDir && !singleLink(fi) {
		return fmt.Errorf("%w: %s has more than one hard link", ErrUnsafePath, path)
	}
	return nil
}

// checkPath Lstats path and validates it. A missing path is returned as an
// error matching fs.ErrNotExist.
func checkPath(path string, wantDir bool) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	return checkEntry(path, fi, wantDir)
}

// openChecked opens path without following a final symlink and validates
// the opened descriptor, so a swap between the Lstat check and the open is
// caught.
func openChecked(path string, flag int, perm fs.FileMode, wantDir bool) (*os.File, error) {
	if err := checkPath(path, wantDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(path, flag|oNoFollow, perm)
	if err != nil {
		if isSymlinkLoop(err) {
			return nil, fmt.Errorf("%w: %s is a symbolic link", ErrUnsafePath, path)
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("store: stat %s: %w", path, err)
	}
	if err := checkEntry(path, fi, wantDir); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// ensureDir creates d with mode 0700 if it is missing (parents too when
// parents is set), refuses an unsafe existing entry, and sets 0700 through a
// descriptor opened without following symlinks (Mkdir is subject to the
// umask). An existing directory is tightened to 0700 only when
// tightenExisting is set: the store's own sessions/ and session directories
// are, a store.dir that already existed is not (it may be a directory the
// user also uses for other things, ARCHITECTURE §9).
func ensureDir(d string, parents, tightenExisting bool) error {
	err := checkPath(d, true)
	created := false
	if errors.Is(err, fs.ErrNotExist) {
		created = true
		mk := os.Mkdir
		if parents {
			mk = os.MkdirAll
		}
		if err := mk(d, dirMode); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("store: create %s: %w", d, err)
		}
		err = checkPath(d, true)
	}
	if err != nil {
		return err
	}
	if !created && !tightenExisting {
		return nil
	}
	f, err := openChecked(d, os.O_RDONLY|oNonBlock|oDirectory, 0, true)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := chmodFile(f, d, dirMode); err != nil {
		return fmt.Errorf("store: chmod %s: %w", d, err)
	}
	return nil
}
