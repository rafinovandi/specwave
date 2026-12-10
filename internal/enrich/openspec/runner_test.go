package openspec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeBinary writes a shell script named openspec into a fresh directory and
// makes it the only PATH entry, so no test depends on a global openspec.
func fakeBinary(t *testing.T, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell fake binary")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openspec"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func TestExecRunnerSuccessAndArgs(t *testing.T) {
	// The fake prints its working directory and its arguments, to check cwd
	// and that arguments arrive as separate words with no shell.
	fakeBinary(t, `printf '%s|' "$PWD"; for a in "$@"; do printf '[%s]' "$a"; done; printf '|%s|%s|%s|%s' "$OPENSPEC_TELEMETRY" "$DO_NOT_TRACK" "$OPENSPEC_NO_UPDATE_CHECK" "$NO_COLOR"`)
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	out, err := ExecRunner{}.Run(context.Background(), dir, "status", "--all", "--json")
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if !strings.HasPrefix(got, dir+"|") || !strings.Contains(got, "[status][--all][--json]|0|1|1|1") {
		t.Errorf("output = %q", got)
	}
}

func TestExecRunnerArgumentsAreNotInterpolated(t *testing.T) {
	fakeBinary(t, `printf '%s' "$1"`)
	out, err := ExecRunner{}.Run(context.Background(), t.TempDir(), `x; echo pwned $(id)`)
	if err != nil || string(out) != `x; echo pwned $(id)` {
		t.Errorf("out = %q, err = %v", out, err)
	}
}

func TestExecRunnerNonZeroKeepsStdout(t *testing.T) {
	fakeBinary(t, `printf '{"status":[{"code":"no_openspec_root"}]}'; exit 1`)
	out, err := ExecRunner{}.Run(context.Background(), t.TempDir(), "list", "--json")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != 1 {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(string(out), "no_openspec_root") {
		t.Errorf("stdout lost: %q", out)
	}
}

// FR-22, NFR-05: a hanging CLI is killed at the deadline.
func TestExecRunnerTimeoutKills_FR22(t *testing.T) {
	fakeBinary(t, `exec /bin/sleep 30`)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := ExecRunner{}.Run(ctx, t.TempDir(), "status", "--all", "--json")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestExecRunnerOutputCapped(t *testing.T) {
	fakeBinary(t, `while :; do printf '%01000d' 0 || exit 0; done`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := ExecRunner{}.Run(ctx, t.TempDir(), "list", "--json")
	if !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("err = %v, want ErrOutputTooLarge", err)
	}
}

// FR-25: no binary on PATH is ErrNotFound, not a crash.
func TestExecRunnerNotFound_FR25(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := ExecRunner{}.Run(context.Background(), t.TempDir(), "--version")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

// A relative PATH entry is never trusted to hold the binary.
func TestExecRunnerRefusesRelativePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "openspec"), []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	t.Setenv("PATH", ".")
	_, err = ExecRunner{}.Run(context.Background(), dir, "--version")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestListDirNamesOnly_ADR009(t *testing.T) {
	root := t.TempDir()
	arch := archiveDir(root)
	hidden := filepath.Join(arch, "2026-11-28-add-auth")
	if err := os.MkdirAll(hidden, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hidden, "proposal.md"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(arch, "2026-11-28-not-a-dir"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// An unreadable change folder is still listed: nothing inside it is opened.
	if err := os.Chmod(hidden, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(hidden, 0o755) })

	names, err := listDirNames(arch)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "2026-11-28-add-auth" {
		t.Errorf("names = %v", names)
	}
	if got := ArchivedIDs(names); !got["add-auth"] || len(got) != 1 {
		t.Errorf("ids = %v", got)
	}
	// A missing archive directory is an empty list, not an error.
	if names, err := listDirNames(filepath.Join(root, "nope")); err != nil || names != nil {
		t.Errorf("missing dir = %v, %v", names, err)
	}
}

func TestArchivedIDs_FR24(t *testing.T) {
	got := ArchivedIDs([]string{"2026-11-28-add-auth", "2026-11-28-add-auth-2", "notes", "2026-1-1-short", "2026-11-28-", "2026-11-30-add-legacy"})
	want := map[string]bool{"add-auth": true, "add-auth-2": true, "add-legacy": true}
	if len(got) != len(want) {
		t.Fatalf("ids = %v", got)
	}
	for k := range want {
		if !got[k] {
			t.Errorf("missing %s in %v", k, got)
		}
	}
	for _, v := range versions(t) {
		names := strings.Fields(string(fixture(t, v, "archive-dir.txt")))
		if ids := ArchivedIDs(names); !ids["add-legacy"] {
			t.Errorf("%s: recorded archive dir %v does not match", v, names)
		}
	}
}

func TestSafeRoot_FR24(t *testing.T) {
	// The cwd itself and its ancestors are usable roots, cleaned, never outside.
	for _, tt := range []struct{ in, want string }{
		{"/work/demo", "/work/demo"},
		{"/work/x/../demo", "/work/demo"},
		{"/work", "/work"},
	} {
		got, outside := safeRoot(tt.in, "/work/demo")
		if got != tt.want || outside {
			t.Errorf("safeRoot(%q) = %q, %v, want %q, false", tt.in, got, outside, tt.want)
		}
	}
	// A root elsewhere is a registered store (ADR-082): the fallback is the
	// root to use, and outside tells the caller not to read it as a directory.
	for _, in := range []string{
		"/elsewhere",       // not the cwd or an ancestor
		"/work/demo/sub",   // below the cwd
		"/work/demo-other", // a sibling that shares a prefix
		"/work/store-team", // a store folder next to the project
	} {
		got, outside := safeRoot(in, "/work/demo")
		if got != "/work/demo" || !outside {
			t.Errorf("safeRoot(%q) = %q, %v, want the fallback and outside", in, got, outside)
		}
	}
	// Unusable roots fall back to the cwd and are never "outside": they are not
	// a path the CLI can be trusted to have meant.
	for _, in := range []string{
		"", "rel/path", "\x00/x",
		"//host/share/demo", // a // root would open a network share
		`\\host\share\demo`, // a UNC root, whatever the platform
		"//work/demo",       // same as the cwd once cleaned on Unix, but a // root
	} {
		got, outside := safeRoot(in, "/work/demo")
		if got != "/work/demo" || outside {
			t.Errorf("safeRoot(%q) = %q, %v, want the fallback and not outside", in, got, outside)
		}
	}
}
