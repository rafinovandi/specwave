package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// The runtime directory may come from a cloned repository, so nothing in
// it is trusted: a committed .specwave/run/server.log symlink must not make
// serve append to, or chmod, a file elsewhere (SEC-05). Every entry is
// checked with Lstat, and files are opened with O_NOFOLLOW where the OS has
// it, then checked again on the open descriptor.

// errUnsafePath marks a runtime path that is refused.
var errUnsafePath = errors.New("unsafe runtime path")

// checkEntry validates fi, the Lstat or Fstat result for path: no symlink,
// a directory when wantDir and a regular file otherwise, owned by the
// current user (Unix), and for files a single hard link (Unix).
func checkEntry(path string, fi fs.FileInfo, wantDir bool) error {
	mode := fi.Mode()
	switch {
	case mode&fs.ModeSymlink != 0:
		return fmt.Errorf("%w: refusing to use %s: it is a symbolic link; remove it and try again", errUnsafePath, path)
	case wantDir && !mode.IsDir():
		return fmt.Errorf("%w: refusing to use %s: it is not a directory; remove it and try again", errUnsafePath, path)
	case !wantDir && !mode.IsRegular():
		return fmt.Errorf("%w: refusing to use %s: it is not a regular file; remove it and try again", errUnsafePath, path)
	}
	if uid, ok := foreignOwner(fi); ok {
		return fmt.Errorf("%w: refusing to use %s: it is owned by uid %d, not by you", errUnsafePath, path, uid)
	}
	if !wantDir && !singleLink(fi) {
		return fmt.Errorf("%w: refusing to use %s: it has more than one hard link", errUnsafePath, path)
	}
	return nil
}

// checkPath Lstats path and validates it with checkEntry. A missing path is
// reported as fs.ErrNotExist so callers can create it.
func checkPath(path string, wantDir bool) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	return checkEntry(path, fi, wantDir)
}

// openChecked opens path without following a final symlink and validates
// the opened file, so a swap between the Lstat check and the open is caught.
func openChecked(path string, flag int, perm fs.FileMode, wantDir bool) (*os.File, error) {
	if err := checkPath(path, wantDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(path, flag|oNoFollow, perm)
	if err != nil {
		if isSymlinkLoop(err) {
			return nil, fmt.Errorf("%w: refusing to use %s: it is a symbolic link; remove it and try again", errUnsafePath, path)
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if err := checkEntry(path, fi, wantDir); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// readFileChecked reads at most limit bytes of a checked regular file. The
// open is non-blocking, so a FIFO or device swapped in after the Lstat check
// cannot block it; the descriptor check then refuses anything not regular.
func readFileChecked(path string, limit int64) ([]byte, error) {
	f, err := openChecked(path, os.O_RDONLY|oNonBlock, 0, false)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return b, nil
}

// checkRuntimeFiles validates the run-directory files that exist.
func checkRuntimeFiles(p runtimePaths) error {
	for _, f := range runtimeFiles(p) {
		if err := checkPath(f, false); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// runtimeFiles lists the run-directory files the server writes.
func runtimeFiles(p runtimePaths) []string {
	return []string{p.serverJSON, p.serverLog, p.token, p.hashKey, p.startLock}
}

// checkRuntimeDir validates an existing runtime tree without creating
// anything; a missing .specwave/ or run/ is fine.
func checkRuntimeDir(p runtimePaths) error {
	_, err := checkRuntimeTree(p)
	return err
}

// checkRuntimeTree is checkRuntimeDir that also returns the path of the
// entry it refused, so doctor can name it in its fix.
func checkRuntimeTree(p runtimePaths) (string, error) {
	for _, d := range []string{p.root, p.run} {
		err := checkPath(d, true)
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return d, err
		}
	}
	for _, f := range runtimeFiles(p) {
		if err := checkPath(f, false); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return f, err
		}
	}
	return "", nil
}

// checkPrivateDir validates an existing directory that only this user may
// use: not a symlink, a directory, owned by this user, and on Unix no group
// or other permission bits.
func checkPrivateDir(path string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if err := checkEntry(path, fi, true); err != nil {
		return err
	}
	return checkPrivateMode(path, fi)
}

// readPrivateFile reads at most limit bytes of a runtime file that only this
// user may use, such as server.json. The file must pass checkEntry (regular,
// no symlink, user-owned, one link) and, on Unix, have no group or other
// permission bits. The open is non-blocking and does not follow a final
// symlink. Callers that did not create the directory themselves check it
// with checkPrivateDir first.
func readPrivateFile(path string, limit int64) ([]byte, error) {
	f, err := openChecked(path, os.O_RDONLY|oNonBlock, 0, false)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if err := checkPrivateMode(path, fi); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return b, nil
}
