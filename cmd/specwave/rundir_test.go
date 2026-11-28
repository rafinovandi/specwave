package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

// fakeRepo creates a directory with a .git directory (no git binary needed).
func fakeRepo(t *testing.T, exclude string, withExclude bool) (dir, excludePath string) {
	t.Helper()
	dir = t.TempDir()
	info := filepath.Join(dir, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	excludePath = filepath.Join(info, "exclude")
	if withExclude {
		if err := os.WriteFile(excludePath, []byte(exclude), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, excludePath
}

func countLine(data, line string) int {
	n := 0
	for _, l := range strings.Split(data, "\n") {
		if l == line {
			n++
		}
	}
	return n
}

func TestEnsureRuntimeDirGitExclude(t *testing.T) {
	tests := []struct {
		name        string
		exclude     string
		withExclude bool
		want        string
	}{
		{name: "git default exclude file", withExclude: true,
			exclude: "# git ls-files --others --exclude-from=.git/info/exclude\n# *~\n",
			want:    "# git ls-files --others --exclude-from=.git/info/exclude\n# *~\n" + brand.DirName + "/\n"},
		{name: "no exclude file yet", want: brand.DirName + "/\n"},
		{name: "no trailing newline", withExclude: true, exclude: "*.log", want: "*.log\n" + brand.DirName + "/\n"},
		{name: "equivalent line already present", withExclude: true, exclude: "/" + brand.DirName + "\n", want: "/" + brand.DirName + "\n"},
		{name: "same line already present", withExclude: true, exclude: brand.DirName + "/\n", want: brand.DirName + "/\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, excl := fakeRepo(t, tt.exclude, tt.withExclude)
			gitignore := filepath.Join(dir, ".gitignore")
			const ignored = "node_modules/\n"
			if err := os.WriteFile(gitignore, []byte(ignored), 0o644); err != nil {
				t.Fatal(err)
			}

			// First run creates .specwave/; repeat runs must not duplicate.
			for i := 0; i < 3; i++ {
				if _, err := ensureRuntimeDir(dir); err != nil {
					t.Fatalf("run %d: %v", i, err)
				}
			}
			got, err := os.ReadFile(excl)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("exclude = %q, want %q", got, tt.want)
			}
			if gi, _ := os.ReadFile(gitignore); string(gi) != ignored {
				t.Errorf(".gitignore changed: %q", gi)
			}
		})
	}
}

func TestEnsureRuntimeDirRepeatAfterRecreate(t *testing.T) {
	dir, excl := fakeRepo(t, "", false)
	if _, err := ensureRuntimeDir(dir); err != nil {
		t.Fatal(err)
	}
	// The user deletes .specwave/; the next start recreates it and must not add a second line.
	if err := os.RemoveAll(filepath.Join(dir, brand.DirName)); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureRuntimeDir(dir); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(excl)
	if n := countLine(string(got), brand.DirName+"/"); n != 1 {
		t.Errorf("exclude has %d %s/ lines, want 1: %q", n, brand.DirName, got)
	}
}

func TestEnsureRuntimeDirNonGit(t *testing.T) {
	dir := t.TempDir()
	if g, err := findGitDir(dir); err != nil || g != "" {
		t.Skipf("temp dir is inside a git work tree (%q, %v)", g, err)
	}
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p.run); err != nil {
		t.Fatalf("run dir missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		t.Errorf(".git was created in a non-git directory")
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); !os.IsNotExist(err) {
		t.Errorf(".gitignore was created")
	}
}

func TestEnsureRuntimeDirModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	dir := t.TempDir()
	// Pre-existing, too-open directories are tightened.
	if err := os.MkdirAll(filepath.Join(dir, brand.DirName, "run"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, brand.DirName), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{p.root, p.run} {
		if m := fileMode0(t, d); m != dirMode {
			t.Errorf("%s mode = %o, want %o", d, m, dirMode)
		}
	}
}

func TestFindGitDir(t *testing.T) {
	t.Run("subdirectory of a repo", func(t *testing.T) {
		dir, _ := fakeRepo(t, "", false)
		sub := filepath.Join(dir, "a", "b")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		got, err := findGitDir(sub)
		if err != nil || got != filepath.Join(dir, ".git") {
			t.Errorf("got %q, %v", got, err)
		}
	})
	t.Run("worktree .git file with commondir", func(t *testing.T) {
		main, _ := fakeRepo(t, "", false)
		wtGit := filepath.Join(main, ".git", "worktrees", "wt")
		if err := os.MkdirAll(wtGit, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wtGit, "commondir"), []byte("../..\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		wt := t.TempDir()
		if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+wtGit+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := findGitDir(wt)
		if err != nil || got != filepath.Join(main, ".git") {
			t.Errorf("got %q, %v; want %q", got, err, filepath.Join(main, ".git"))
		}
		// And the exclude line lands in the main repository.
		if _, err := ensureRuntimeDir(wt); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(filepath.Join(main, ".git", "info", "exclude"))
		if countLine(string(data), brand.DirName+"/") != 1 {
			t.Errorf("exclude = %q", data)
		}
	})
	t.Run("submodule .git file with relative gitdir", func(t *testing.T) {
		parent := t.TempDir()
		modGit := filepath.Join(parent, ".git", "modules", "m")
		if err := os.MkdirAll(modGit, 0o755); err != nil {
			t.Fatal(err)
		}
		sub := filepath.Join(parent, "m")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, ".git"), []byte("gitdir: ../.git/modules/m\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := findGitDir(sub)
		if err != nil || got != modGit {
			t.Errorf("got %q, %v; want %q", got, err, modGit)
		}
	})
	t.Run(".git file that is not a link", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("garbage"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := findGitDir(dir)
		if err != nil || got != "" {
			t.Errorf("got %q, %v; want no repository", got, err)
		}
	})
}

func TestHasExcludeLine(t *testing.T) {
	tests := []struct {
		data string
		want bool
	}{
		{"", false},
		{brand.DirName + "/", true},
		{"  " + brand.DirName + "/  \n", true},
		{"/" + brand.DirName + "/", true},
		{brand.DirName, true},
		{"# " + brand.DirName + "/", false},
		{brand.DirName + "-other/", false},
	}
	for _, tt := range tests {
		if got := hasExcludeLine([]byte(tt.data)); got != tt.want {
			t.Errorf("hasExcludeLine(%q) = %v, want %v", tt.data, got, tt.want)
		}
	}
}
