package releasecheck

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The browser checks' path filter (scripts/e2e-paths.sh) and aggregate rule
// (scripts/e2e-gate.sh), change speed-up-browser-checks (release-artifacts:
// "Browser checks skip changes that cannot affect them", "UI checks gate the
// release"). The expected answers are written here from the design's table
// and rule, not copied from the scripts.

// e2eShells is sh plus dash when it is installed and is not what sh is, so
// the scripts are run by the shell CI uses (dash on ubuntu-latest) as well.
func e2eShells(t *testing.T) []string {
	t.Helper()
	shells := []string{"sh"}
	if d, err := exec.LookPath("dash"); err == nil {
		s, _ := exec.LookPath("sh")
		rs, _ := filepath.EvalSymlinks(s)
		rd, _ := filepath.EvalSymlinks(d)
		if rs != rd {
			shells = append(shells, "dash")
		}
	}
	return shells
}

// runScript runs script with shell in dir (the current directory when
// empty), with stdin and only the given environment beyond PATH, a fresh
// HOME and no git configuration.
func runScript(t *testing.T, shell, dir, stdin string, env []string, script string, args ...string) result {
	t.Helper()
	r, err := execScript(t.TempDir(), shell, dir, stdin, env, script, args...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// execScript is runScript without the testing.T, for worker goroutines.
func execScript(home, shell, dir, stdin string, env []string, script string, args ...string) (result, error) {
	cmd := exec.Command(shell, append([]string{script}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_SYSTEM=" + os.DevNull,
	}, env...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		return result{}, err
	}
	return result{code, out.String(), errb.String()}, nil
}

func e2eScript(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "scripts", name)
}

// Spec: Browser checks skip changes that cannot affect them › Other non-UI
// paths are skipped, One UI path forces the run, Unknown path.
func TestE2EPathsClassify(t *testing.T) {
	needPOSIX(t)
	script := e2eScript(t, "e2e-paths.sh")

	skip := [][]string{
		{"docs/ARCHITECTURE.md", "openspec/ROADMAP.md", "README.md"},
		{"docs/TRD.md"},
		{"docs/deep/nested/file.md"},
		{"openspec/changes/x/tasks.md"},
		{"site/index.html"},
		{"npm/index.js"},
		{"bin/specwave"},
		{"bin/specwave.ps1"},
		{"hooks/hooks.json"},
		{"skills/specwave/SKILL.md"},
		{".claude/agents/specwave-frontend.md"},
		{".claude-plugin/plugin.json"},
		{"scripts/release-check.sh"},
		{"scripts/releasecheck/e2e_scripts_test.go"},
		{"scripts/licensecheck/allowlist.txt"},
		{"README.md"},
		{"CLAUDE.md"},
		{"CONTRIBUTING.md"},
		{"SECURITY.md"},
		{"CODE_OF_CONDUCT.md"},
		{"LICENSE"},
		{".gitignore"},
		{".gitattributes"},
		{".goreleaser.yaml"},
		{".github/dependabot.yml"},
		{".github/workflows/release.yml"},
		{"site/index.html", "npm/package.json", "bin/checksums.txt", "hooks/README.md", "skills/specwave/SKILL.md", ".claude/skills/x/SKILL.md", ".claude-plugin/marketplace.json", "scripts/install.sh", "LICENSE", ".github/workflows/release.yml"},
	}
	run := []struct {
		paths []string
		first string // the path the reason line must name; "" for no path
	}{
		{[]string{"web/src/main.tsx"}, "web/src/main.tsx"},
		{[]string{"web/README.md"}, "web/README.md"},
		{[]string{"web/e2e/durations.json"}, "web/e2e/durations.json"},
		{[]string{"internal/web/bundle/README.md"}, "internal/web/bundle/README.md"},
		{[]string{"internal/demo/demo.events.jsonl"}, "internal/demo/demo.events.jsonl"},
		{[]string{"cmd/specwave/main.go"}, "cmd/specwave/main.go"},
		{[]string{"testdata/sessions/demo.expected.json"}, "testdata/sessions/demo.expected.json"},
		{[]string{"assets/logo/specwave-mark.svg"}, "assets/logo/specwave-mark.svg"},
		{[]string{"Makefile"}, "Makefile"},
		{[]string{"go.mod"}, "go.mod"},
		{[]string{"go.sum"}, "go.sum"},
		{[]string{".go-version"}, ".go-version"},
		{[]string{".node-version"}, ".node-version"},
		{[]string{".github/workflows/ci.yml"}, ".github/workflows/ci.yml"},
		{[]string{"scripts/e2e-gate.sh"}, "scripts/e2e-gate.sh"},
		{[]string{"scripts/e2e-paths.sh"}, "scripts/e2e-paths.sh"},
		{[]string{"docs/TRD.md", "web/src/main.tsx"}, "web/src/main.tsx"},
		{[]string{"docs/TRD.md", "web/src/state/store.ts"}, "web/src/state/store.ts"},
		{[]string{"web/src/main.tsx", "docs/TRD.md"}, "web/src/main.tsx"},
		{[]string{"UNKNOWN.txt"}, "UNKNOWN.txt"},
		{[]string{"newtop/file.go"}, "newtop/file.go"},
		{[]string{"docs"}, "docs"},           // a file named docs, not the folder
		{[]string{"readme.md"}, "readme.md"}, // root documents match by exact name
		{[]string{"docs/README.md", "README.md.bak"}, "README.md.bak"},
		{[]string{".github/workflows/other.yml"}, ".github/workflows/other.yml"},
		{[]string{" docs/a.md"}, " docs/a.md"},                               // no trimming: a leading space is another path
		{[]string{"\"docs/caf\\303\\251.md\""}, "\"docs/caf\\303\\251.md\""}, // git-quoted names run
		{nil, ""},
		{[]string{""}, ""},
	}

	for _, shell := range e2eShells(t) {
		for _, paths := range skip {
			in := strings.Join(paths, "\n") + "\n"
			r := runScript(t, shell, "", in, nil, script, "classify")
			if r.code != 0 || r.stdout != "skip\n" || !strings.Contains(r.stderr, "skip") {
				t.Errorf("%s classify %q = %+v, want skip", shell, paths, r)
			}
		}
		for _, tc := range run {
			in := strings.Join(tc.paths, "\n")
			if len(tc.paths) > 0 {
				in += "\n"
			}
			r := runScript(t, shell, "", in, nil, script, "classify")
			if r.code != 0 || r.stdout != "run\n" {
				t.Errorf("%s classify %q = %+v, want run", shell, tc.paths, r)
				continue
			}
			want := "no changed paths"
			if tc.first != "" {
				want = tc.first + " can affect"
			}
			if !strings.Contains(r.stderr, want) {
				t.Errorf("%s classify %q: reason %q, want it to contain %q", shell, tc.paths, r.stderr, want)
			}
		}
		// No trailing newline on the last path still reads it.
		if r := runScript(t, shell, "", "docs/a.md\nweb/b.ts", nil, script, "classify"); r.stdout != "run\n" {
			t.Errorf("%s: last path without a newline: %+v, want run", shell, r)
		}
		if r := runScript(t, shell, "", "", nil, script, "bogus"); r.code != 2 || r.stdout != "" {
			t.Errorf("%s: unknown mode: %+v, want exit 2 and nothing on stdout", shell, r)
		}
	}
}

// e2eRepo builds a throwaway repository whose HEAD is a two-parent merge
// commit: base -> main moves on (an unrelated file) -> merge of a branch that
// applies change. It returns the root and the git helper.
func e2eRepo(t *testing.T, change func(root string, git func(...string) string)) (string, func(...string) string) {
	t.Helper()
	root := t.TempDir()
	git, commit := repoGit(t, root)
	git("checkout", "-q", "-b", "main")
	write(t, filepath.Join(root, "web", "a.ts"), []byte("export const a = 1\n"), 0o644)
	write(t, filepath.Join(root, "docs", "x.md"), []byte("# x\n"), 0o644)
	write(t, filepath.Join(root, "internal", "base.go"), []byte("package base\n"), 0o644)
	commit("base")
	git("checkout", "-q", "-b", "pr")
	change(root, git)
	commit("pull request")
	git("checkout", "-q", "main")
	write(t, filepath.Join(root, "internal", "other.go"), []byte("package base\n"), 0o644)
	commit("main moves on")
	git("merge", "-q", "--no-ff", "--no-edit", "pr")
	if got := git("rev-list", "--parents", "-n", "1", "HEAD"); len(strings.Fields(got)) != 3 {
		t.Fatalf("HEAD is not a two-parent merge: %q", got)
	}
	return root, git
}

// Spec: Browser checks skip changes that cannot affect them › Docs-only PR
// skips the shards, One UI path forces the run, Unknown path or unreadable
// diff, Push to main; UI checks gate the release › Release run is never
// filtered.
func TestE2EPathsDiff(t *testing.T) {
	needPOSIX(t, "git")
	script := e2eScript(t, "e2e-paths.sh")
	pr := []string{"EVENT_NAME=pull_request"}

	docsOnly, _ := e2eRepo(t, func(root string, _ func(...string) string) {
		write(t, filepath.Join(root, "docs", "x.md"), []byte("# x, edited\n"), 0o644)
	})
	withWeb, _ := e2eRepo(t, func(root string, _ func(...string) string) {
		write(t, filepath.Join(root, "docs", "x.md"), []byte("# x, edited\n"), 0o644)
		write(t, filepath.Join(root, "web", "y.ts"), []byte("export const y = 2\n"), 0o644)
	})
	moved, _ := e2eRepo(t, func(_ string, git func(...string) string) {
		git("mv", "web/a.ts", "docs/a.ts")
	})
	// The rename test is only meaningful when git would otherwise report
	// the move by its new name alone.
	{
		git, _ := repoGit(t, moved)
		if got := git("diff", "--name-only", "-M", "HEAD^1", "HEAD"); got != "docs/a.ts" {
			t.Fatalf("precondition: rename detection lists %q, want docs/a.ts only", got)
		}
	}
	nonMerge, _ := e2eRepo(t, func(root string, _ func(...string) string) {
		write(t, filepath.Join(root, "docs", "x.md"), []byte("# x, edited\n"), 0o644)
	})
	{
		git, commit := repoGit(t, nonMerge)
		write(t, filepath.Join(nonMerge, "docs", "z.md"), []byte("# z\n"), 0o644)
		commit("a plain commit on top")
		if got := git("rev-list", "--parents", "-n", "1", "HEAD"); len(strings.Fields(got)) != 2 {
			t.Fatalf("precondition: HEAD has parents %q, want one", got)
		}
	}
	broken, bgit := e2eRepo(t, func(root string, _ func(...string) string) {
		write(t, filepath.Join(root, "docs", "x.md"), []byte("# x, edited\n"), 0o644)
	})
	{
		// Remove the first parent's root tree: HEAD^2 still resolves, but
		// git diff HEAD^1 HEAD cannot read it.
		tree := bgit("rev-parse", "HEAD^1^{tree}")
		if err := os.Remove(filepath.Join(broken, ".git", "objects", tree[:2], tree[2:])); err != nil {
			t.Fatalf("precondition: loose tree object %s: %v", tree, err)
		}
		cmd := exec.Command("git", "diff", "--name-only", "--no-renames", "HEAD^1", "HEAD")
		cmd.Dir = broken
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
		if err := cmd.Run(); err == nil {
			t.Fatal("precondition: git diff should fail on the broken repository")
		}
	}

	cases := []struct {
		name, dir string
		env       []string
		want      string // stdout without the newline
		reason    string // part of the stderr reason line
	}{
		{"docs-only merge", docsOnly, pr, "skip", "outside the browser checks"},
		{"docs and web merge", withWeb, pr, "run", "web/y.ts can affect"},
		{"move out of web", moved, pr, "run", "web/a.ts can affect"},
		{"non-merge HEAD", nonMerge, pr, "run", "not a two-parent merge"},
		{"git diff fails", broken, pr, "run", "git diff HEAD^1 HEAD failed"},
		{"push to main", docsOnly, []string{"EVENT_NAME=push"}, "run", "event push is not pull_request"},
		{"workflow_call", docsOnly, []string{"EVENT_NAME=workflow_call"}, "run", "event workflow_call is not pull_request"},
		{"event unset", docsOnly, nil, "run", "is not pull_request"},
		{"event empty", docsOnly, []string{"EVENT_NAME="}, "run", "is not pull_request"},
		{"not a repository", t.TempDir(), pr, "run", "not a two-parent merge"},
	}
	for _, shell := range e2eShells(t) {
		for _, tc := range cases {
			r := runScript(t, shell, tc.dir, "", tc.env, script)
			if r.code != 0 || r.stdout != tc.want+"\n" || !strings.Contains(r.stderr, tc.reason) {
				t.Errorf("%s %s: %+v, want exit 0, %q and a reason containing %q", shell, tc.name, r, tc.want, tc.reason)
			}
		}
		if r := runScript(t, shell, docsOnly, "", pr, script, "extra", "args"); r.code != 2 || r.stdout != "" {
			t.Errorf("%s: unknown arguments: %+v, want exit 2", shell, r)
		}
	}
}

// gateWants is the aggregate rule of the design (decision 5), written here
// independently of scripts/e2e-gate.sh.
func gateWants(run string, changes, plan, build, shard, coverage string) bool {
	if changes != "success" {
		return false
	}
	var want string
	switch run {
	case "true":
		want = "success"
	case "false":
		want = "skipped"
	default:
		return false
	}
	for _, r := range []string{plan, build, shard, coverage} {
		if r != want {
			return false
		}
	}
	return true
}

// Spec: UI checks gate the release › A shard fails, A skipped part is not a
// pass; Browser checks skip changes that cannot affect them › Docs-only PR
// skips the shards. Every combination of the five results.
func TestE2EGate(t *testing.T) {
	needPOSIX(t)
	script := e2eScript(t, "e2e-gate.sh")
	values := []string{"success", "failure", "cancelled", "skipped", ""}
	type combo struct{ run, c, p, b, s, v string }
	var combos []combo
	for _, run := range []string{"true", "false"} {
		for _, c := range values {
			for _, p := range values {
				for _, b := range values {
					for _, s := range values {
						for _, v := range values {
							combos = append(combos, combo{run, c, p, b, s, v})
						}
					}
				}
			}
		}
	}
	// The filter's output itself may be odd: empty when e2e-changes failed.
	for _, run := range []string{"", "TRUE", "yes", "skip"} {
		combos = append(combos,
			combo{run, "success", "success", "success", "success", "success"},
			combo{run, "success", "skipped", "skipped", "skipped", "skipped"})
	}

	// The full table runs once, under the shell CI uses (dash on
	// ubuntu-latest) when it is here; other shells run the named cases below.
	shells := e2eShells(t)
	home := t.TempDir()
	for _, shell := range shells[len(shells)-1:] {
		var (
			mu     sync.Mutex
			passes int
			wg     sync.WaitGroup
			next   = make(chan combo)
		)
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for c := range next {
					env := []string{"E2E_RUN=" + c.run, "E2E_CHANGES=" + c.c, "E2E_PLAN=" + c.p, "E2E_BUILD=" + c.b, "E2E_SHARD=" + c.s, "E2E_COVERAGE=" + c.v}
					r, err := execScript(home, shell, "", "", env, script)
					if err != nil {
						t.Errorf("%s: %v", shell, err)
						continue
					}
					want := gateWants(c.run, c.c, c.p, c.b, c.s, c.v)
					label := fmt.Sprintf("%s run=%q changes=%q plan=%q build=%q shard=%q coverage=%q", shell, c.run, c.c, c.p, c.b, c.s, c.v)
					switch {
					case want && r.code != 0:
						t.Errorf("%s: exit %d, want 0 (pass)\n%s%s", label, r.code, r.stdout, r.stderr)
					case !want && r.code != 1:
						t.Errorf("%s: exit %d, want 1 (fail)\n%s%s", label, r.code, r.stdout, r.stderr)
					}
					// Every result is printed, pass or fail.
					for _, line := range []string{
						"e2e-changes:  " + orEmpty(c.c), "e2e-plan:     " + orEmpty(c.p), "e2e-build:    " + orEmpty(c.b),
						"e2e-shard:    " + orEmpty(c.s), "e2e-coverage: " + orEmpty(c.v),
					} {
						if !strings.Contains(r.stdout, line+"\n") {
							t.Errorf("%s: output lacks %q:\n%s", label, line, r.stdout)
						}
					}
					if want {
						mu.Lock()
						passes++
						mu.Unlock()
					}
				}
			}()
		}
		for _, c := range combos {
			next <- c
		}
		close(next)
		wg.Wait()
		// Exactly two of the combinations pass: all success with run=true,
		// all skipped with run=false.
		if passes != 2 {
			t.Errorf("%s: %d passing combinations, want 2", shell, passes)
		}
	}

	// Named cases, so a mutation of the script reads as one red line.
	named := []struct {
		name string
		env  []string
		code int
	}{
		{"shard failure", []string{"E2E_RUN=true", "E2E_CHANGES=success", "E2E_PLAN=success", "E2E_BUILD=success", "E2E_SHARD=failure", "E2E_COVERAGE=success"}, 1},
		{"shard cancelled", []string{"E2E_RUN=true", "E2E_CHANGES=success", "E2E_PLAN=success", "E2E_BUILD=success", "E2E_SHARD=cancelled", "E2E_COVERAGE=success"}, 1},
		{"coverage skipped with run", []string{"E2E_RUN=true", "E2E_CHANGES=success", "E2E_PLAN=success", "E2E_BUILD=success", "E2E_SHARD=success", "E2E_COVERAGE=skipped"}, 1},
		{"build failure skips shards", []string{"E2E_RUN=true", "E2E_CHANGES=success", "E2E_PLAN=success", "E2E_BUILD=failure", "E2E_SHARD=skipped", "E2E_COVERAGE=success"}, 1},
		{"filter failed", []string{"E2E_RUN=", "E2E_CHANGES=failure", "E2E_PLAN=skipped", "E2E_BUILD=skipped", "E2E_SHARD=skipped", "E2E_COVERAGE=skipped"}, 1},
		{"skipped but a shard ran", []string{"E2E_RUN=false", "E2E_CHANGES=success", "E2E_PLAN=skipped", "E2E_BUILD=skipped", "E2E_SHARD=success", "E2E_COVERAGE=skipped"}, 1},
		{"no environment", nil, 1},
		{"all success", []string{"E2E_RUN=true", "E2E_CHANGES=success", "E2E_PLAN=success", "E2E_BUILD=success", "E2E_SHARD=success", "E2E_COVERAGE=success"}, 0},
		{"docs only", []string{"E2E_RUN=false", "E2E_CHANGES=success", "E2E_PLAN=skipped", "E2E_BUILD=skipped", "E2E_SHARD=skipped", "E2E_COVERAGE=skipped"}, 0},
	}
	for _, tc := range named {
		t.Run(tc.name, func(t *testing.T) {
			for _, shell := range shells {
				if r := runScript(t, shell, "", "", tc.env, script); r.code != tc.code {
					t.Errorf("%s: exit %d, want %d\n%s%s", shell, r.code, tc.code, r.stdout, r.stderr)
				}
			}
		})
	}
}

func orEmpty(s string) string {
	if s == "" {
		return "(empty)"
	}
	return s
}
