package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/santekno/specwave/internal/brand"
)

// File and directory modes for everything under .specwave/ (SEC-05).
const (
	dirMode  fs.FileMode = 0o700
	fileMode fs.FileMode = 0o600
)

// excludeLine is the pattern added to .git/info/exclude (TRD §8).
const excludeLine = brand.DirName + "/"

// runtimePaths names the files under <project>/.specwave/run/ (ARCHITECTURE §9).
type runtimePaths struct {
	root       string // <project>/.specwave
	run        string // <project>/.specwave/run
	serverJSON string
	serverLog  string
}

func pathsFor(projectDir string) runtimePaths {
	root := filepath.Join(projectDir, brand.DirName)
	run := filepath.Join(root, "run")
	return runtimePaths{
		root:       root,
		run:        run,
		serverJSON: filepath.Join(run, "server.json"),
		serverLog:  filepath.Join(run, "server.log"),
	}
}

// ensureRuntimeDir creates .specwave/ and .specwave/run/ with mode 0700 and
// tightens them to 0700 if they already exist. When .specwave/ is created by
// this call inside a git work tree, .specwave/ is added to .git/info/exclude.
// .gitignore is never touched.
func ensureRuntimeDir(projectDir string) (runtimePaths, error) {
	p := pathsFor(projectDir)
	created := false
	if _, err := os.Stat(p.root); errors.Is(err, fs.ErrNotExist) {
		created = true
	}
	for _, d := range []string{p.root, p.run} {
		if err := os.MkdirAll(d, dirMode); err != nil {
			return p, fmt.Errorf("create %s: %w", d, err)
		}
		// MkdirAll is subject to umask and leaves existing directories alone.
		if err := os.Chmod(d, dirMode); err != nil {
			return p, fmt.Errorf("chmod %s: %w", d, err)
		}
	}
	if created {
		if err := ensureGitExclude(projectDir); err != nil {
			return p, err
		}
	}
	return p, nil
}

// ensureGitExclude appends .specwave/ to the info/exclude file of the git
// repository containing dir, unless an equivalent line is already present.
// Outside a git work tree it does nothing.
func ensureGitExclude(dir string) error {
	gitDir, err := findGitDir(dir)
	if err != nil || gitDir == "" {
		return err
	}
	infoDir := filepath.Join(gitDir, "info")
	path := filepath.Join(infoDir, "exclude")

	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if hasExcludeLine(data) {
		return nil
	}
	if err := os.MkdirAll(infoDir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", infoDir, err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	var add bytes.Buffer
	if len(data) > 0 && data[len(data)-1] != '\n' {
		add.WriteByte('\n')
	}
	add.WriteString(excludeLine + "\n")
	if _, err := f.Write(add.Bytes()); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	return nil
}

// hasExcludeLine reports whether an exclude file already ignores .specwave/.
func hasExcludeLine(data []byte) bool {
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		switch strings.TrimSpace(sc.Text()) {
		case excludeLine, brand.DirName, "/" + excludeLine, "/" + brand.DirName:
			return true
		}
	}
	return false
}

// findGitDir walks up from dir to the nearest .git entry and returns the
// directory holding info/exclude. A .git file (worktree or submodule) is
// followed through its "gitdir:" line and, for worktrees, the commondir file.
// It returns "" when dir is not inside a git work tree.
func findGitDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", dir, err)
	}
	d := abs
	for {
		candidate := filepath.Join(d, ".git")
		fi, err := os.Stat(candidate)
		switch {
		case err == nil && fi.IsDir():
			return candidate, nil
		case err == nil:
			return resolveGitFile(candidate)
		case !errors.Is(err, fs.ErrNotExist):
			return "", fmt.Errorf("stat %s: %w", candidate, err)
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", nil
		}
		d = parent
	}
}

func resolveGitFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	line := strings.TrimSpace(string(data))
	target, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return "", nil // not a git link file; treat as no repository
	}
	gitDir := strings.TrimSpace(target)
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(filepath.Dir(path), gitDir)
	}
	if common, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		c := strings.TrimSpace(string(common))
		if !filepath.IsAbs(c) {
			c = filepath.Join(gitDir, c)
		}
		gitDir = c
	}
	return filepath.Clean(gitDir), nil
}
