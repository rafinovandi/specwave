package doctor

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/santekno/specwave/internal/brand"
)

// maxModeEntries bounds the walk of .specwave/, so a huge session store
// cannot make doctor slow; the rest is reported as not checked. Tests
// lower it.
var maxModeEntries = 20000

// ConfigFile is the project configuration file inside .specwave/
// (docs/CONFIG.md). The user writes it and a repository may commit it, so
// read access for group or others is a warning, not a failure: it holds no
// secret, and git rewrites it with its own mode on every pull.
const ConfigFile = "config.yaml"

// Modes checks that every entry under root (the project's .specwave/)
// is a directory with no group or other permission bits, or such a regular
// file, and that none is a symbolic link (SEC-05). It reads with Lstat only
// and never follows a link. A missing root passes: nothing has been
// written yet. On Windows the Unix mode bits mean nothing, so it only looks
// for links. Entries are named relative to the project directory (the
// parent of root, where doctor runs). A fix names an entry only when
// printableName accepts it (ASCII letters and digits, . _ - /, the space,
// \ on Windows, no leading -, and on Windows no part ending in a space or
// a dot); any other entry gets a fix that names none (removeFix,
// removeDirFix). A reason shows an entry's name through shownName: as it
// is when it is on that allowlist with no space and at most 160
// characters, else double-quoted with every space, control, layout, and
// non-ASCII character escaped, so no part of a reason can read as the fix
// line; an error cause names no path (causeText).
func Modes(root string) Result {
	fi, err := os.Lstat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return Result{Status: Pass, Reason: brand.DirName + "/ does not exist yet; the server creates it with mode 0700"}
	}
	if err != nil {
		return Result{Status: Fail, Reason: fmt.Sprintf("cannot inspect %s: %s", brand.DirName, causeText(err)), Fix: chmodFix()}
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return Result{Status: Fail, Reason: fmt.Sprintf("%s is not a directory (a symbolic link or a file)", brand.DirName), Fix: removeFix(brand.DirName, LinksToDir(fi, root))}
	}
	project := filepath.Dir(root)
	rel := func(path string) string {
		if r, err := filepath.Rel(project, path); err == nil {
			return r
		}
		return path
	}
	config := filepath.Join(root, ConfigFile)
	n := 0
	var bad error
	var warn string
	fix := chmodFix()
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			bad = fmt.Errorf("cannot read %s: %s", shownName(rel(path)), causeText(err))
			return fs.SkipAll
		}
		n++
		if n > maxModeEntries {
			return fs.SkipAll
		}
		info, err := d.Info() // Lstat semantics: WalkDir never follows links
		if err != nil {
			bad = fmt.Errorf("cannot inspect %s: %s", shownName(rel(path)), causeText(err))
			return fs.SkipAll
		}
		msg, linkish := modeProblem(info)
		if msg == "" {
			return nil
		}
		if path == config && info.Mode().IsRegular() && info.Mode().Perm()&0o022 == 0 {
			// Readable, not writable, by group or others.
			if warn == "" {
				warn = fmt.Sprintf("%s has mode %04o, so group or others can read the project configuration; a warning only, since the file holds no secret", rel(path), info.Mode().Perm())
			}
			return nil
		}
		bad = fmt.Errorf("%s %s", shownName(rel(path)), msg)
		if linkish {
			fix = removeFix(rel(path), LinksToDir(info, path))
		}
		return fs.SkipAll
	})
	if walkErr != nil && bad == nil {
		bad = fmt.Errorf("cannot read %s: %s", brand.DirName, causeText(walkErr))
	}
	if bad != nil {
		return Result{Status: Fail, Reason: bad.Error(), Fix: fix}
	}
	if n > maxModeEntries {
		return Result{Status: Warn, Reason: fmt.Sprintf("the first %d entries under %s have private modes; the rest were not checked", maxModeEntries, brand.DirName+"/")}
	}
	if warn != "" {
		return Result{Status: Warn, Reason: warn, Fix: configModeFix()}
	}
	return Result{Status: Pass, Reason: fmt.Sprintf("%d entries under %s are private (directories 0700, files 0600)", n, brand.DirName+"/")}
}

// LinksToDir reports whether the entry at path, whose Lstat result is fi,
// is not a directory itself but resolves to one: a symbolic link, or a
// Windows junction (which Go reports as irregular, not as a link). It only
// stats the target; on Windows the fix must then be rmdir, since del would
// delete the files inside the target.
func LinksToDir(fi fs.FileInfo, path string) bool {
	if fi.IsDir() {
		return false
	}
	t, err := os.Stat(path)
	return err == nil && t.IsDir()
}

// configModeFix makes the project configuration file private.
func configModeFix() string {
	return "chmod 600 " + filepath.Join(brand.DirName, ConfigFile)
}

// modeProblem describes what is wrong with one entry, or "", and whether
// the entry must be removed rather than chmodded.
func modeProblem(fi fs.FileInfo) (string, bool) {
	m := fi.Mode()
	switch {
	case m&fs.ModeSymlink != 0:
		return "is a symbolic link, which the server refuses to use", true
	case !m.IsDir() && !m.IsRegular():
		return "is not a regular file or directory", true
	case goos != "windows" && m.Perm()&0o077 != 0:
		return fmt.Sprintf("has mode %04o; group and others must have no access", m.Perm()), false
	}
	return "", false
}

// chmodFix removes group and other access from the whole runtime tree.
func chmodFix() string {
	if goos == "windows" {
		return "icacls " + brand.DirName + " /inheritance:r /grant:r %USERNAME%:(OI)(CI)F"
	}
	return "chmod -R go-rwx " + brand.DirName
}
