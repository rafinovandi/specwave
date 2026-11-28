package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseAllowlist(t *testing.T) {
	good := "# comment\n\nexample.com/a@v1.2.3 | MIT AND Apache-2.0 | read it\n"
	got, err := ParseAllowlist(strings.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := got["example.com/a@v1.2.3"]
	if !ok || e.Module != "example.com/a" || e.Version != "v1.2.3" || e.Expr != "MIT AND Apache-2.0" || e.Line != 3 {
		t.Fatalf("entry = %+v", e)
	}

	bad := map[string]string{
		"GPL":        "example.com/a@v1 | MIT OR GPL-3.0-only | dual",
		"no reason":  "example.com/a@v1 | MIT |",
		"no version": "example.com/a | MIT | r",
		"fields":     "example.com/a@v1 MIT reason",
		"empty expr": "example.com/a@v1 | | r",
		"duplicate":  "example.com/a@v1 | MIT | r\nexample.com/a@v1 | ISC | r",
	}
	for name, text := range bad {
		if _, err := ParseAllowlist(strings.NewReader(text)); err == nil {
			t.Errorf("%s: accepted %q", name, text)
		}
	}
}

func TestCheckModule(t *testing.T) {
	mit := fixture(t, "mit.txt")
	gpl := fixture(t, "gpl3.txt")
	yaml := fixture(t, "yaml-v3.txt")

	tests := []struct {
		name  string
		files map[string]string
		allow bool
		ok    bool
	}{
		{name: "MIT", files: map[string]string{"LICENSE": mit}, ok: true},
		{name: "no licence", files: map[string]string{"README.md": "hi"}, ok: false},
		{name: "licence only in a subdirectory", files: map[string]string{"sub/LICENSE": mit}, ok: false},
		{name: "GPL", files: map[string]string{"COPYING": gpl}, ok: false},
		{name: "GPL in a vendored subdirectory", files: map[string]string{"LICENSE": mit, "third_party/x/LICENSE": gpl}, ok: false},
		{name: "GPL NOTICE", files: map[string]string{"LICENSE": mit, "NOTICE": gpl}, ok: false},
		{name: "GPL in testdata is ignored", files: map[string]string{"LICENSE": mit, "testdata/LICENSE": gpl}, ok: true},
		{name: "GPL in a nested module is ignored", files: map[string]string{"LICENSE": mit, "sub/go.mod": "module x/sub\n", "sub/LICENSE": gpl}, ok: true},
		{name: "license.go is not a licence file", files: map[string]string{"LICENSE": mit, "license_agpl.go": "package x // AGPL"}, ok: true},
		{name: "ambiguous", files: map[string]string{"LICENSE": yaml}, ok: false},
		{name: "ambiguous, allowlisted", files: map[string]string{"LICENSE": yaml}, allow: true, ok: true},
		{name: "GPL, allowlisted", files: map[string]string{"LICENSE": gpl}, allow: true, ok: false},
		{name: "no licence, allowlisted", files: map[string]string{"README.md": "hi"}, allow: true, ok: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range tt.files {
				writeFile(t, filepath.Join(dir, name), text)
			}
			m := Module{Path: "example.com/m", Version: "v1.0.0", Dir: dir}
			allow := map[string]Entry{}
			if tt.allow {
				allow[m.Key()] = Entry{Module: m.Path, Version: m.Version, Expr: "MIT", Reason: "r", Line: 1}
			}
			v := CheckModule(m, allow)
			if v.OK() != tt.ok {
				t.Errorf("OK() = %v, want %v; problems %q, fatal %q", v.OK(), tt.ok, v.Problems, v.Fatal)
			}
		})
	}
}

func TestCheckModuleNotDownloaded(t *testing.T) {
	if v := CheckModule(Module{Path: "example.com/m", Version: "v1.0.0"}, nil); v.OK() {
		t.Error("module without a directory passed")
	}
}

func TestReport(t *testing.T) {
	dir := t.TempDir()
	clean := filepath.Join(dir, "clean")
	ambiguous := filepath.Join(dir, "ambiguous")
	writeFile(t, filepath.Join(clean, "LICENSE"), fixture(t, "mit.txt"))
	writeFile(t, filepath.Join(ambiguous, "LICENSE"), fixture(t, "yaml-v3.txt"))
	mods := []Module{
		{Path: "example.com/clean", Version: "v1.0.0", Dir: clean},
		{Path: "example.com/ambiguous", Version: "v1.0.0", Dir: ambiguous},
	}

	var out, errOut bytes.Buffer
	if code := report(mods, map[string]Entry{}, &out, &errOut, false); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "FAIL example.com/ambiguous@v1.0.0") ||
		!strings.Contains(errOut.String(), `add "example.com/ambiguous@v1.0.0 | <SPDX> | <reason>"`) {
		t.Errorf("stderr:\n%s", errOut.String())
	}

	allow := map[string]Entry{
		"example.com/ambiguous@v1.0.0": {Module: "example.com/ambiguous", Version: "v1.0.0", Expr: "MIT AND Apache-2.0", Reason: "r", Line: 3},
		"example.com/clean@v1.0.0":     {Module: "example.com/clean", Version: "v1.0.0", Expr: "MIT", Reason: "r", Line: 4},
		"example.com/gone@v0.1.0":      {Module: "example.com/gone", Version: "v0.1.0", Expr: "MIT", Reason: "r", Line: 5},
	}
	out.Reset()
	errOut.Reset()
	if code := report(mods, allow, &out, &errOut, true); code != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", code, errOut.String())
	}
	for _, want := range []string{
		"allowlist entry example.com/clean@v1.0.0 (line 4) is not needed",
		"allowlist entry example.com/gone@v0.1.0 (line 5) matches no module",
	} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut.String())
		}
	}
	if !strings.Contains(out.String(), "allowlisted: MIT AND Apache-2.0") || !strings.Contains(out.String(), "2 modules pass") {
		t.Errorf("stdout:\n%s", out.String())
	}

	// An upgrade invalidates the review.
	mods[1].Version = "v1.1.0"
	errOut.Reset()
	if code := report(mods, allow, &out, &errOut, false); code != 1 {
		t.Errorf("exit %d after an upgrade, want 1", code)
	}
}

// TestRunPlantedModule builds a throwaway main module that imports a local
// module (via a directory replace, so no network is needed) and checks that
// run fails on a GPL licence and passes on MIT.
func TestRunPlantedModule(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go command not on PATH")
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "-mod=mod")

	for _, tc := range []struct {
		licence string
		code    int
		want    string
	}{
		{fixture(t, "gpl3.txt"), 1, `FAIL example.com/dep@v0.0.0 (none recognised)`},
		{fixture(t, "mit.txt"), 0, "1 module passes"},
	} {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/main\n\ngo 1.23\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n")
		writeFile(t, filepath.Join(dir, "main.go"), "package main\n\nimport _ \"example.com/dep\"\n\nfunc main() {}\n")
		writeFile(t, filepath.Join(dir, "dep", "go.mod"), "module example.com/dep\n\ngo 1.23\n")
		writeFile(t, filepath.Join(dir, "dep", "dep.go"), "package dep\n")
		writeFile(t, filepath.Join(dir, "dep", "LICENSE"), tc.licence)

		var out, errOut bytes.Buffer
		code := run([]string{"-C", dir}, &out, &errOut)
		if code != tc.code {
			t.Errorf("exit %d, want %d; stdout:\n%s\nstderr:\n%s", code, tc.code, out.String(), errOut.String())
		}
		if !strings.Contains(out.String()+errOut.String(), tc.want) {
			t.Errorf("output lacks %q; stdout:\n%s\nstderr:\n%s", tc.want, out.String(), errOut.String())
		}
	}
}

func TestRunRejectsBadAllowlist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allow.txt")
	writeFile(t, path, "example.com/a@v1 | GPL-2.0-only | no\n")
	var out, errOut bytes.Buffer
	if code := run([]string{"-allowlist", path}, &out, &errOut); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(errOut.String(), "GPL-2.0-only is not an allowed licence") {
		t.Errorf("stderr:\n%s", errOut.String())
	}
}

// TestRepositoryPasses runs the check on this repository, as `make lint` does.
func TestRepositoryPasses(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go command not on PATH")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"-C", root}, &out, &errOut); code != 0 {
		t.Fatalf("exit %d; stdout:\n%s\nstderr:\n%s", code, out.String(), errOut.String())
	}
	if strings.Contains(errOut.String(), "warning:") {
		t.Errorf("unexpected warnings:\n%s", errOut.String())
	}
}
