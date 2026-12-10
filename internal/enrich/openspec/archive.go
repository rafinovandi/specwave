package openspec

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// archiveRE matches the folder `openspec archive` creates:
// YYYY-MM-DD-<change-id> (FR-24).
var archiveRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-(.+)$`)

// ArchivedIDs maps a list of directory names under changes/archive/ to the
// set of change ids they archive. Names that do not match
// YYYY-MM-DD-<change-id> are ignored.
func ArchivedIDs(names []string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		if m := archiveRE.FindStringSubmatch(n); m != nil {
			out[m[1]] = true
		}
	}
	return out
}

// DirLister returns the names of the sub-directories of dir, nothing else:
// no file is opened or read (ADR-009). A missing dir is an empty list.
type DirLister func(dir string) ([]string, error)

const (
	// maxArchiveNames bounds the sub-directory names read from the archive.
	maxArchiveNames = 10_000
	// archiveBatch is how many entries one directory read asks for.
	archiveBatch = 256
)

// dirReader is the part of a directory handle listDirNames reads through.
type dirReader interface {
	ReadDir(n int) ([]fs.DirEntry, error)
}

// listDirNames is the production DirLister. It reads entry names and types
// from the directory itself in batches and stops at maxArchiveNames, so a
// pathological archive costs a bounded read; it does not open the entries.
func listDirNames(dir string) ([]string, error) {
	// Stat first: opening a FIFO or similar would block, and a directory
	// that is not one has no names to list.
	fi, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !fi.IsDir() {
		return nil, nil
	}
	f, err := os.DirFS(dir).Open(".")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	r, ok := f.(dirReader)
	if !ok {
		return nil, nil
	}
	return readDirNames(r)
}

// readDirNames collects the sub-directory names from r in batches of
// archiveBatch, stopping at maxArchiveNames.
func readDirNames(r dirReader) ([]string, error) {
	var names []string
	for len(names) < maxArchiveNames {
		ents, err := r.ReadDir(archiveBatch)
		for _, e := range ents {
			if e.IsDir() && len(names) < maxArchiveNames {
				names = append(names, e.Name())
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return names, err
		}
		if len(ents) == 0 {
			break
		}
	}
	return names, nil
}

// archiveDir is where `openspec archive` puts archived changes, under the
// root the CLI reported (or the session cwd when it reported none).
func archiveDir(root string) string {
	return filepath.Join(root, "openspec", "changes", "archive")
}

// safeRoot returns the CLI-reported root when it is a usable absolute path
// that is the session cwd or one of its ancestors, and fallback (the cwd)
// otherwise. A UNC or // root is never used: listing it would open a network
// connection (the same rule as internal/enrich/stage's skill discovery), and a
// root outside the cwd's own tree is not where this session's project is.
//
// outside reports a usable root that is not the cwd or an ancestor: an
// absolute, NUL-free, non-UNC path elsewhere, which is where OpenSpec 2.x
// keeps the changes of a registered store (`list --json` root.source
// "declared"). Specwave never opens it as a directory; the caller asks the
// CLI for the archived names instead (FR-24, ADR-082). A relative, empty,
// NUL, UNC, or // root is never outside: it falls back to the cwd.
func safeRoot(reported, fallback string) (root string, outside bool) {
	if reported == "" || !filepath.IsAbs(reported) || strings.ContainsRune(reported, 0) {
		return fallback, false
	}
	if strings.HasPrefix(reported, `\\`) || strings.HasPrefix(reported, "//") || strings.HasPrefix(filepath.VolumeName(reported), `\\`) {
		return fallback, false
	}
	root = filepath.Clean(reported)
	if fallback != "" && !within(root, filepath.Clean(fallback)) {
		return fallback, true
	}
	return root, false
}

// within reports whether p equals base or lies under it. Both are clean
// absolute paths.
func within(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func isAbs(p string) bool { return filepath.IsAbs(p) }
