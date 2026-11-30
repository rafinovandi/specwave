package transcript

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The helpers below follow internal/store/safefs*.go (no-follow open, owner
// and hard-link checks). They are repeated, not shared, because
// internal/enrich may import only internal/event from this module
// (ARCHITECTURE §4). Unlike the store, the tailer only ever reads.

// errUnsafe is matched (errors.Is) by the error for a transcript path that
// is refused: outside the root, a symlink, the wrong file type, owned by
// another user, or more than one hard link.
var errUnsafe = errors.New("transcript: unsafe path")

const (
	// maxPathLen is the longest transcript path read, in bytes.
	maxPathLen = 4096
	// maxDepth is the most path components a transcript may lie below its
	// root (Claude Code: <project>/<session>/subagents/agent-<id>.jsonl).
	maxDepth = 6
)

// root is a Format's transcript directory: the configured path and the path
// with symlinks resolved, so a transcript path written either way matches.
type root struct {
	lexical string
	real    string
	err     error // set when the root cannot be used; every path is refused
}

// resolveRoot prepares dir. A relative, unclean, missing, or unsafe root
// gives a root that refuses every path.
func resolveRoot(dir string) root {
	r := root{lexical: dir}
	if dir == "" || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		r.err = fmt.Errorf("%w: root %q is not a clean absolute path", errUnsafe, dir)
		return r
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		r.err = err
		return r
	}
	fi, err := os.Lstat(real)
	if err != nil {
		r.err = err
		return r
	}
	if err := checkEntry(real, fi, true); err != nil {
		r.err = err
		return r
	}
	r.real = real
	return r
}

// rel returns path relative to the root as its components, or an error
// when path is not a clean absolute .jsonl path within maxDepth components
// below the root.
func (r root) rel(path string) ([]string, error) {
	if r.err != nil {
		return nil, r.err
	}
	if len(path) > maxPathLen || !filepath.IsAbs(path) || filepath.Clean(path) != path ||
		!strings.HasSuffix(path, ".jsonl") || strings.IndexByte(path, 0) >= 0 {
		return nil, fmt.Errorf("%w: %q is not a clean absolute .jsonl path", errUnsafe, path)
	}
	for _, base := range [...]string{r.lexical, r.real} {
		rel, err := filepath.Rel(base, path)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) < 2 || len(parts) > maxDepth {
			return nil, fmt.Errorf("%w: %q is %d components below the root", errUnsafe, path, len(parts))
		}
		return parts, nil
	}
	return nil, fmt.Errorf("%w: %q is outside %s", errUnsafe, path, r.lexical)
}

// open opens the transcript at path for reading, confined to the root: the
// walk from the resolved root Lstats every directory component (no
// symlink, a directory owned by this user), and the file is opened
// read-only with O_NOFOLLOW and O_NONBLOCK and checked through its
// descriptor. A missing component gives an error matching fs.ErrNotExist.
func (r root) open(path string) (*os.File, error) {
	parts, err := r.rel(path)
	if err != nil {
		return nil, err
	}
	dir := r.real
	for _, c := range parts[:len(parts)-1] {
		dir = filepath.Join(dir, c)
		fi, err := os.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if err := checkEntry(dir, fi, true); err != nil {
			return nil, err
		}
	}
	name := filepath.Join(dir, parts[len(parts)-1])
	if fi, err := os.Lstat(name); err != nil {
		return nil, err
	} else if err := checkEntry(name, fi, false); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(name, os.O_RDONLY|oNoFollow|oNonBlock, 0)
	if err != nil {
		if isSymlinkLoop(err) {
			return nil, fmt.Errorf("%w: %s is a symbolic link", errUnsafe, name)
		}
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil {
		err = checkEntry(name, fi, false)
	}
	if err == nil {
		// The descriptor must still be the file the path names: a swap
		// between the checks and the open is refused.
		var lfi fs.FileInfo
		if lfi, err = os.Lstat(name); err == nil && !os.SameFile(fi, lfi) {
			err = fmt.Errorf("%w: %s changed while it was opened", errUnsafe, name)
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// checkEntry validates fi, the Lstat or Fstat result for path.
func checkEntry(path string, fi fs.FileInfo, wantDir bool) error {
	mode := fi.Mode()
	switch {
	case mode&fs.ModeSymlink != 0:
		return fmt.Errorf("%w: %s is a symbolic link", errUnsafe, path)
	case wantDir && !mode.IsDir():
		return fmt.Errorf("%w: %s is not a directory", errUnsafe, path)
	case !wantDir && !mode.IsRegular():
		return fmt.Errorf("%w: %s is not a regular file", errUnsafe, path)
	}
	if uid, ok := foreignOwner(fi); ok {
		return fmt.Errorf("%w: %s is owned by uid %d, not by this user", errUnsafe, path, uid)
	}
	if !wantDir && !singleLink(fi) {
		return fmt.Errorf("%w: %s has more than one hard link", errUnsafe, path)
	}
	return nil
}
