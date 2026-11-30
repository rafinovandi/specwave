package releasecheck

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

var fiveTargets = []string{"darwin_arm64", "darwin_amd64", "linux_amd64", "linux_arm64", "windows_amd64"}

func needPOSIX(t *testing.T, tools ...string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell scripts; the Windows install leg runs them through Git Bash in CI")
	}
	for _, tool := range append([]string{"sh"}, tools...) {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not found", tool)
		}
	}
}

func write(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func hexSum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// fakeRoot builds a temporary repository root holding copies of the named
// scripts and a plugin manifest with the given version.
func fakeRoot(t *testing.T, version string, scripts ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, s := range scripts {
		write(t, filepath.Join(root, "scripts", s), readFile(t, "scripts/"+s), 0o755)
	}
	manifest := fmt.Sprintf("{\n  \"name\": %q,\n  \"version\": %q\n}\n", brand.Name, version)
	write(t, filepath.Join(root, ".claude-plugin", "plugin.json"), []byte(manifest), 0o644)
	return root
}

type result struct {
	code   int
	stdout string
	stderr string
}

func runSh(t *testing.T, env []string, args ...string) result {
	t.Helper()
	cmd := exec.Command("sh", args...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}, env...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return result{code, out.String(), errb.String()}
}

// Spec: One version for all channels › Version mismatch (R6).
func TestReleaseVersion(t *testing.T) {
	needPOSIX(t)
	root := fakeRoot(t, "0.1.0", "release-version.sh")
	script := filepath.Join(root, "scripts", "release-version.sh")

	if r := runSh(t, nil, script); r.code != 0 || r.stdout != "0.1.0\n" {
		t.Errorf("no tag: %+v, want 0.1.0 and exit 0", r)
	}
	if r := runSh(t, nil, script, "--tag", "v0.1.0"); r.code != 0 || r.stdout != "0.1.0\n" {
		t.Errorf("matching tag: %+v", r)
	}
	r := runSh(t, nil, script, "--tag", "v0.1.1")
	if r.code != 1 || !strings.Contains(r.stderr, "v0.1.1") || !strings.Contains(r.stderr, "0.1.0") || r.stdout != "" {
		t.Errorf("mismatched tag: %+v, want exit 1 naming v0.1.1 and 0.1.0", r)
	}

	write(t, filepath.Join(root, "npm", "package.json"), []byte("{\n  \"name\": \"@santekno/specwave\",\n  \"version\": \"0.2.0\"\n}\n"), 0o644)
	r = runSh(t, nil, script)
	if r.code != 1 || !strings.Contains(r.stderr, "0.2.0") || !strings.Contains(r.stderr, "0.1.0") {
		t.Errorf("npm mismatch: %+v, want exit 1 naming 0.2.0 and 0.1.0", r)
	}

	bad := fakeRoot(t, "0.1", "release-version.sh")
	if r := runSh(t, nil, filepath.Join(bad, "scripts", "release-version.sh")); r.code != 1 || !strings.Contains(r.stderr, "not SemVer") {
		t.Errorf("non-SemVer version: %+v", r)
	}
}

func asset(version, target string) string {
	a := brand.Name + "_" + version + "_" + target
	if strings.HasPrefix(target, "windows_") {
		a += ".exe"
	}
	return a
}

// Spec: Reproducible builds pinned before the tag › Not pinned, and Pin pull request.
func TestReleaseCheckPins(t *testing.T) {
	needPOSIX(t, "awk")
	const v = "1.2.3"
	root := fakeRoot(t, v, "release-check.sh", "release-version.sh")
	script := filepath.Join(root, "scripts", "release-check.sh")
	assets := filepath.Join(t.TempDir(), "assets")
	var sums, pins strings.Builder
	for i, tg := range fiveTargets {
		h := hexSum([]byte{byte(i)})
		fmt.Fprintf(&sums, "%s  %s\n", h, asset(v, tg))
		if tg == "darwin_arm64" {
			h = strings.Repeat("0", 64)
		}
		fmt.Fprintf(&pins, "%s  %s\n", h, asset(v, tg))
	}
	write(t, filepath.Join(assets, "checksums.txt"), []byte(sums.String()), 0o644)
	env := []string{"SPECWAVE_VERSION=" + v}

	// No bin/checksums.txt: reported, not strict.
	if r := runSh(t, env, script, "pins", assets); r.code != 0 {
		t.Errorf("no pins file, report mode: %+v", r)
	}
	if r := runSh(t, env, script, "pins", assets, "--strict"); r.code != 1 {
		t.Errorf("no pins file, strict: %+v, want exit 1", r)
	}

	write(t, filepath.Join(root, "bin", "checksums.txt"), []byte("# header\n"+pins.String()), 0o644)
	r := runSh(t, env, script, "pins", assets)
	if r.code != 0 || !strings.Contains(r.stderr, asset(v, "darwin_arm64")) {
		t.Errorf("one wrong pin, report mode: %+v, want exit 0 naming the asset", r)
	}
	r = runSh(t, env, script, "pins", assets, "--strict")
	if r.code != 1 || !strings.Contains(r.stderr, asset(v, "darwin_arm64")) || !strings.Contains(r.stderr, strings.Repeat("0", 64)) {
		t.Errorf("one wrong pin, strict: %+v, want exit 1 naming asset and pinned value", r)
	}

	write(t, filepath.Join(root, "bin", "checksums.txt"), []byte(sums.String()), 0o644)
	if r := runSh(t, env, script, "pins", assets, "--strict"); r.code != 0 || !strings.Contains(r.stdout, "equal this build") {
		t.Errorf("all pins equal, strict: %+v", r)
	}
}

// repoGit returns helpers that run git in root with no user or system
// configuration: git(args...) and commit(msg), which stages everything and
// returns the new HEAD.
func repoGit(t *testing.T, root string) (func(args ...string) string, func(msg string) string) {
	t.Helper()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	commit := func(msg string) string {
		git("add", "-A")
		git("commit", "-q", "-m", msg)
		return git("rev-parse", "HEAD")
	}
	git("init", "-q")
	return git, commit
}

// Spec: Reproducible builds pinned before the tag › Pin pull request. CI runs
// the strict pin comparison on a pull request only when a pin line changed;
// a header-comment edit of an unpinned file must not trigger it.
func TestReleaseCheckPinsChanged(t *testing.T) {
	needPOSIX(t, "awk", "git")
	root := fakeRoot(t, "1.2.3", "release-check.sh", "release-version.sh")
	script := filepath.Join(root, "scripts", "release-check.sh")
	_, commit := repoGit(t, root)
	pin := func(tg, h string) string { return h + "  " + asset("1.2.3", tg) + "\n" }
	pinsFile := filepath.Join(root, "bin", "checksums.txt")
	want := func(base, want string) {
		t.Helper()
		r := runSh(t, nil, script, "pins-changed", base)
		if r.code != 0 || strings.TrimSpace(r.stdout) != want {
			t.Errorf("pins-changed %.7s: %+v, want %q", base, r, want)
		}
	}

	// Base: an unpinned file with a header only.
	write(t, pinsFile, []byte("# header\n"), 0o644)
	base := commit("base")
	want(base, "unchanged")

	// Header comment only (the add-release-pipeline PR itself).
	write(t, pinsFile, []byte("# new header\n# more\n"), 0o644)
	header := commit("header")
	want(base, "unchanged")

	// A pin line added (the pin PR).
	write(t, pinsFile, []byte("# new header\n"+pin("linux_amd64", strings.Repeat("a", 64))), 0o644)
	pinned := commit("pin")
	want(base, "changed")

	// A pin edited after it was pinned.
	write(t, pinsFile, []byte("# new header\n"+pin("linux_amd64", strings.Repeat("b", 64))), 0o644)
	repinned := commit("repin")
	want(pinned, "changed")

	// A pin line removed (QA F2).
	write(t, pinsFile, []byte("# new header\n"), 0o644)
	commit("unpin")
	want(repinned, "changed")

	// An indented pin line is a pin line, as lookup() and the launchers read it (QA F3).
	write(t, pinsFile, []byte("# new header\n    "+pin("linux_amd64", strings.Repeat("c", 64))), 0o644)
	commit("indented pin")
	want(header, "changed")

	// A symlink swap with no pin line in the diff still counts as changed.
	write(t, pinsFile, []byte("# new header\n"), 0o644)
	plain := commit("plain again")
	other := filepath.Join(root, "other.txt")
	write(t, other, []byte("# new header\n"), 0o644)
	if err := os.Remove(pinsFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../other.txt", pinsFile); err != nil {
		t.Skipf("cannot create a symlink: %v", err)
	}
	commit("symlink")
	want(plain, "changed")

	// An unknown base is an error, never "unchanged".
	if r := runSh(t, nil, script, "pins-changed", strings.Repeat("0", 40)); r.code != 1 {
		t.Errorf("unknown base: %+v, want exit 1", r)
	}
}

// Spec: Reproducible builds pinned before the tag › Pin pull request,
// Unpinned file on an ordinary pull request. pins-ci is the body of the CI
// step "Compare with the pinned checksums": it must fail when it cannot tell
// whether the pins changed (an unknown or empty PR base), never fall back to
// reporting.
func TestReleaseCheckPinsCI(t *testing.T) {
	needPOSIX(t, "awk", "git")
	const v = "1.2.3"
	root := fakeRoot(t, v, "release-check.sh", "release-version.sh")
	script := filepath.Join(root, "scripts", "release-check.sh")
	_, commit := repoGit(t, root)
	pinsFile := filepath.Join(root, "bin", "checksums.txt")

	assets := filepath.Join(t.TempDir(), "assets")
	var sums, good strings.Builder
	for i, tg := range fiveTargets {
		h := hexSum([]byte{byte(i)})
		fmt.Fprintf(&sums, "%s  %s\n", h, asset(v, tg))
		fmt.Fprintf(&good, "%s  %s\n", h, asset(v, tg))
	}
	write(t, filepath.Join(assets, "checksums.txt"), []byte(sums.String()), 0o644)

	write(t, pinsFile, []byte("# header\n"), 0o644)
	base := commit("base: unpinned")
	write(t, pinsFile, []byte("# edited header\n"), 0o644)
	commit("header edit")
	env := func(kv ...string) []string { return append([]string{"SPECWAVE_VERSION=" + v}, kv...) }

	// Cannot tell: an unknown, an empty and a missing PR base all fail the step.
	for name, kv := range map[string][]string{
		"unknown base": {"EVENT_NAME=pull_request", "BASE_SHA=" + strings.Repeat("0", 40)},
		"empty base":   {"EVENT_NAME=pull_request", "BASE_SHA="},
		"no base":      {"EVENT_NAME=pull_request"},
	} {
		if r := runSh(t, env(kv...), script, "pins-ci", assets); r.code != 1 || !strings.Contains(r.stderr, "unknown base commit") {
			t.Errorf("%s: %+v, want exit 1 naming the unknown base", name, r)
		}
	}

	// Header-only change on a pull request, unpinned file: reported, passes.
	r := runSh(t, env("EVENT_NAME=pull_request", "BASE_SHA="+base), script, "pins-ci", assets)
	if r.code != 0 || !strings.Contains(r.stdout, "not pinned yet") {
		t.Errorf("header-only pull request: %+v, want exit 0 and a not-pinned-yet notice", r)
	}
	// A push (no PR base) with an unpinned file: reported, passes.
	if r := runSh(t, env("EVENT_NAME=push"), script, "pins-ci", assets); r.code != 0 || !strings.Contains(r.stdout, "not pinned yet") {
		t.Errorf("push: %+v", r)
	}
	// A release tag requires the pins.
	r = runSh(t, env("EVENT_NAME=push", "STRICT_PINS=true"), script, "pins-ci", assets)
	if r.code != 1 || !strings.Contains(r.stderr, "no pinned checksum for "+asset(v, "darwin_arm64")) || !strings.Contains(r.stderr, hexSum([]byte{0})) {
		t.Errorf("release tag, unpinned: %+v, want exit 1 naming the asset and the built sha256 (QA F4)", r)
	}

	// The pin PR: a pin line added; every pin must equal the build.
	bad := strings.Replace(good.String(), hexSum([]byte{0}), strings.Repeat("0", 64), 1)
	write(t, pinsFile, []byte("# edited header\n"+bad), 0o644)
	commit("pin (wrong)")
	r = runSh(t, env("EVENT_NAME=pull_request", "BASE_SHA="+base), script, "pins-ci", assets)
	if r.code != 1 || !strings.Contains(r.stderr, asset(v, "darwin_arm64")) {
		t.Errorf("pin PR, one wrong pin: %+v, want exit 1", r)
	}
	write(t, pinsFile, []byte("# edited header\n"+good.String()), 0o644)
	commit("pin (right)")
	if r := runSh(t, env("EVENT_NAME=pull_request", "BASE_SHA="+base), script, "pins-ci", assets); r.code != 0 || !strings.Contains(r.stdout, "equal this build") {
		t.Errorf("pin PR, all pins equal: %+v", r)
	}
}

// buildTiny compiles a small Go program for this machine with the given flags.
func buildTiny(t *testing.T, flags ...string) string {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), []byte("module tiny\n\ngo 1.23\n"), 0o644)
	write(t, filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	out := filepath.Join(dir, "tiny")
	cmd := exec.Command("go", append(append([]string{"build"}, flags...), "-o", out, ".")...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOFLAGS=")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	return out
}

// Spec: Static binaries within size budget › Size gate (NFR-04), and the
// post-hook pin gate (ADR-039).
func TestReleaseCheckBinary(t *testing.T) {
	needPOSIX(t, "awk", "go")
	const v = "1.2.3"
	root := fakeRoot(t, v, "release-check.sh", "release-version.sh")
	script := filepath.Join(root, "scripts", "release-check.sh")
	env := []string{"SPECWAVE_VERSION=" + v}

	// A binary padded to exactly 25 MiB fails before anything else is read.
	padded := filepath.Join(t.TempDir(), "padded")
	write(t, padded, nil, 0o755)
	if err := os.Truncate(padded, 26214400); err != nil {
		t.Fatal(err)
	}
	r := runSh(t, env, script, "binary", padded, "linux", "amd64")
	if r.code != 1 || !strings.Contains(r.stderr, "26214400 bytes") || !strings.Contains(r.stderr, asset(v, "linux_amd64")) {
		t.Errorf("padded binary: %+v, want exit 1 naming the asset and size", r)
	}

	good := buildTiny(t, "-trimpath", "-buildvcs=false")
	if r := runSh(t, env, script, "binary", good, "linux", "amd64"); r.code != 0 {
		t.Errorf("good binary: %+v", r)
	}
	noTrim := buildTiny(t, "-buildvcs=false")
	if r := runSh(t, env, script, "binary", noTrim, "linux", "amd64"); r.code != 1 || !strings.Contains(r.stderr, "-trimpath") {
		t.Errorf("binary without -trimpath: %+v, want exit 1", r)
	}

	data, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	pinned := []string{"SPECWAVE_VERSION=" + v, "SPECWAVE_REQUIRE_PINNED=1"}
	if r := runSh(t, pinned, script, "binary", good, "linux", "amd64"); r.code != 1 || !strings.Contains(r.stderr, "no pinned checksum") {
		t.Errorf("required pin missing: %+v", r)
	}
	write(t, filepath.Join(root, "bin", "checksums.txt"), []byte(strings.Repeat("a", 64)+"  "+asset(v, "linux_amd64")+"\n"), 0o644)
	r = runSh(t, pinned, script, "binary", good, "linux", "amd64")
	if r.code != 1 || !strings.Contains(r.stderr, hexSum(data)) || !strings.Contains(r.stderr, strings.Repeat("a", 64)) {
		t.Errorf("wrong pin: %+v, want exit 1 naming built and pinned values", r)
	}
	write(t, filepath.Join(root, "bin", "checksums.txt"), []byte(hexSum(data)+"  "+asset(v, "linux_amd64")+"\n"), 0o644)
	if r := runSh(t, pinned, script, "binary", good, "linux", "amd64"); r.code != 0 || !strings.Contains(r.stdout, "equals the pin") {
		t.Errorf("matching pin: %+v", r)
	}
}

func tarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// scripts/install-syft.sh (NFR-12): the SBOM tool is installed only after
// cosign verifies its checksums file for Anchore's release workflow identity
// and the archive matches that file.
func TestInstallSyft(t *testing.T) {
	needPOSIX(t, "curl", "tar", "awk")
	goos, arch := runtime.GOOS, runtime.GOARCH
	if (goos != "darwin" && goos != "linux") || (arch != "amd64" && arch != "arm64") {
		t.Skipf("installer supports darwin and linux on amd64 and arm64, not %s/%s", goos, arch)
	}
	const v = "1.57.2"
	script := filepath.Join(repoRoot(t), "scripts", "install-syft.sh")
	curl, _ := exec.LookPath("curl")
	stub := []byte("#!/bin/sh\necho syft stand-in\n")
	archive := "syft_" + v + "_" + goos + "_" + arch + ".tar.gz"
	data := tarGz(t, map[string][]byte{"syft": stub, "LICENSE": []byte("Apache-2.0\n")})
	sumsName := "syft_" + v + "_checksums.txt"

	release := func(archiveBody []byte, sums string) string {
		base := t.TempDir()
		dir := filepath.Join(base, "v"+v)
		write(t, filepath.Join(dir, archive), archiveBody, 0o644)
		write(t, filepath.Join(dir, sumsName), []byte(sums), 0o644)
		write(t, filepath.Join(dir, sumsName+".sigstore.json"), []byte("{}\n"), 0o644)
		return "file://" + base
	}
	goodSums := hexSum(data) + "  " + archive + "\n"
	fake := func(exit int) (pathEnv, argsFile string) {
		d := t.TempDir()
		argsFile = filepath.Join(d, "args")
		write(t, filepath.Join(d, "cosign"), []byte(fmt.Sprintf("#!/bin/sh\necho \"$@\" >%q\nexit %d\n", argsFile, exit)), 0o755)
		return "PATH=" + d + ":" + filepath.Dir(curl) + ":/usr/bin:/bin", argsFile
	}
	run := func(path, base string, dest string) result {
		return runSh(t, []string{path, "SYFT_RELEASE_BASE_URL=" + base}, script, dest)
	}

	// Good: installed, and cosign saw Anchore's identity and the GitHub OIDC issuer.
	okPath, okArgs := fake(0)
	dest := filepath.Join(t.TempDir(), "bin")
	r := run(okPath, release(data, goodSums), dest)
	if got, err := os.ReadFile(filepath.Join(dest, "syft")); r.code != 0 || err != nil || !bytes.Equal(got, stub) {
		t.Fatalf("good release: %+v, installed %q, %v", r, got, err)
	}
	args, _ := os.ReadFile(okArgs)
	for _, want := range []string{
		"verify-blob",
		"--bundle",
		"--certificate-identity https://github.com/anchore/syft/.github/workflows/release.yaml@refs/heads/main",
		"--certificate-oidc-issuer https://token.actions.githubusercontent.com",
	} {
		if !strings.Contains(string(args), want) {
			t.Errorf("cosign was called with %q, want %q", args, want)
		}
	}

	// cosign refuses the signature: nothing is installed.
	badPath, _ := fake(1)
	dest = filepath.Join(t.TempDir(), "bin")
	r = run(badPath, release(data, goodSums), dest)
	if r.code == 0 || !strings.Contains(r.stderr, "does not verify") {
		t.Errorf("cosign refuses: %+v, want non-zero exit saying the signature does not verify", r)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Errorf("cosign refused but %s exists (stat err %v)", dest, err)
	}

	// A signed checksums file the archive does not match: nothing is installed.
	dest = filepath.Join(t.TempDir(), "bin")
	r = run(okPath, release(append(append([]byte{}, data...), 'x'), goodSums), dest)
	if r.code == 0 || !strings.Contains(r.stderr, "checksum mismatch for "+archive) {
		t.Errorf("tampered archive: %+v, want non-zero exit naming the mismatch", r)
	}
	if _, err := os.Stat(filepath.Join(dest, "syft")); !os.IsNotExist(err) {
		t.Errorf("tampered archive installed something (stat err %v)", err)
	}

	// No line for the archive in the signed checksums file.
	r = run(okPath, release(data, hexSum(data)+"  other.tar.gz\n"), filepath.Join(t.TempDir(), "bin"))
	if r.code == 0 || !strings.Contains(r.stderr, "no usable line for "+archive) {
		t.Errorf("no checksum line: %+v", r)
	}

	// cosign missing is an error, never a skipped verification.
	r = runSh(t, []string{"PATH=" + filepath.Dir(curl) + ":/usr/bin:/bin", "SYFT_RELEASE_BASE_URL=" + release(data, goodSums)}, script, filepath.Join(t.TempDir(), "bin"))
	if _, err := exec.LookPath("cosign"); err != nil && (r.code == 0 || !strings.Contains(r.stderr, "cosign not found")) {
		t.Errorf("no cosign: %+v, want non-zero exit", r)
	}
}

// Spec: Checksum-verifying shell installer › Corrupted download, Good download.
func TestInstallScript(t *testing.T) {
	needPOSIX(t, "curl", "tar", "awk")
	const v = "1.2.3"
	goos, arch := runtime.GOOS, runtime.GOARCH
	if goos != "darwin" && goos != "linux" {
		t.Skipf("installer supports darwin and linux, not %s", goos)
	}
	// A stand-in binary: a script that reports the version like the real one.
	bin := []byte("#!/bin/sh\necho \"" + brand.Name + " " + v + " (commit none, built unknown, test)\"\n")
	archive := brand.Name + "_" + v + "_" + goos + "_" + arch + ".tar.gz"
	data := tarGz(t, map[string][]byte{brand.Name: bin, "LICENSE": []byte("MIT\n")})

	release := func(body []byte) string {
		base := t.TempDir()
		dir := filepath.Join(base, "v"+v)
		write(t, filepath.Join(dir, archive), body, 0o644)
		write(t, filepath.Join(dir, "checksums.txt"), []byte(hexSum(data)+"  "+archive+"\n"), 0o644)
		return base
	}
	script := filepath.Join(repoRoot(t), "scripts", "install.sh")
	curl, _ := exec.LookPath("curl")
	// No cosign on this PATH: the file:// fake release has no signature bundle.
	path := "PATH=" + filepath.Dir(curl) + ":/usr/bin:/bin"

	dest := filepath.Join(t.TempDir(), "bin")
	r := runSh(t, []string{path, "SPECWAVE_RELEASE_BASE_URL=file://" + release(data)}, script, "--version", "v"+v, "--dir", dest)
	if r.code != 0 || !strings.Contains(r.stdout, "installed "+brand.Name+" "+v) {
		t.Fatalf("good download: %+v", r)
	}
	if got, err := os.ReadFile(filepath.Join(dest, brand.Name)); err != nil || !bytes.Equal(got, bin) {
		t.Errorf("installed file = %q, %v", got, err)
	}

	corrupt := append(append([]byte{}, data...), 'x')
	dest2 := filepath.Join(t.TempDir(), "bin")
	tmp := t.TempDir()
	r = runSh(t, []string{path, "TMPDIR=" + tmp, "SPECWAVE_RELEASE_BASE_URL=file://" + release(corrupt)}, script, "--version", v, "--dir", dest2)
	if r.code == 0 || !strings.Contains(r.stderr, "checksum mismatch for "+archive) || !strings.Contains(r.stderr, hexSum(data)) || !strings.Contains(r.stderr, hexSum(corrupt)) {
		t.Errorf("corrupted download: %+v, want non-zero exit naming both checksums", r)
	}
	if _, err := os.Stat(filepath.Join(dest2, brand.Name)); !os.IsNotExist(err) {
		t.Errorf("corrupted download installed something (stat err %v)", err)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("installer left %d entries in TMPDIR, want the archive deleted", len(left))
	}

	// A version that is not a release version is refused before any download.
	// grep matches per line, so a newline must not smuggle a valid-looking
	// line past the pattern; a slash or a dot-dot must never reach a URL.
	for _, bad := range []string{"1.2", "1.2.3\n../../x", "../1.2.3", "1.2.3/../x", "1.2.3 ", "1.2.3;x", "$(id)"} {
		r = runSh(t, []string{path, "SPECWAVE_RELEASE_BASE_URL=file:///nonexistent"}, script, "--version", bad, "--dir", dest2)
		if r.code == 0 || !strings.Contains(r.stderr, "not a release version") {
			t.Errorf("bad version %q: %+v", bad, r)
		}
	}

	// cosign on PATH: the installer verifies checksums.txt.sigstore.json with
	// the release workflow identity, and refuses when cosign says no.
	withBundle := func(body []byte) string {
		base := release(body)
		write(t, filepath.Join(base, "v"+v, "checksums.txt.sigstore.json"), []byte("{}\n"), 0o644)
		return base
	}
	fake := func(exit int) (pathEnv, argsFile string) {
		d := t.TempDir()
		argsFile = filepath.Join(d, "args")
		write(t, filepath.Join(d, "cosign"), []byte(fmt.Sprintf("#!/bin/sh\necho \"$@\" >%q\nexit %d\n", argsFile, exit)), 0o755)
		return "PATH=" + d + ":" + filepath.Dir(curl) + ":/usr/bin:/bin", argsFile
	}
	cosignFail, failArgs := fake(1)
	dest3 := filepath.Join(t.TempDir(), "bin")
	r = runSh(t, []string{cosignFail, "SPECWAVE_RELEASE_BASE_URL=file://" + withBundle(data)}, script, "--version", v, "--dir", dest3)
	if r.code == 0 || !strings.Contains(r.stderr, "does not verify") || !strings.Contains(r.stderr, "not installing") {
		t.Errorf("cosign refuses: %+v, want non-zero exit saying the signature does not verify", r)
	}
	if _, err := os.Stat(dest3); !os.IsNotExist(err) {
		t.Errorf("cosign refused but %s exists (stat err %v)", dest3, err)
	}
	args, _ := os.ReadFile(failArgs)
	if !strings.Contains(string(args), "verify-blob") ||
		!strings.Contains(string(args), "--certificate-identity https://github.com/santekno/specwave/.github/workflows/release.yml@refs/tags/v"+v) ||
		!strings.Contains(string(args), "--certificate-oidc-issuer https://token.actions.githubusercontent.com") {
		t.Errorf("cosign was called with %q, want verify-blob with the release workflow identity and the GitHub OIDC issuer", args)
	}
	cosignOK, _ := fake(0)
	dest4 := filepath.Join(t.TempDir(), "bin")
	r = runSh(t, []string{cosignOK, "SPECWAVE_RELEASE_BASE_URL=file://" + withBundle(data)}, script, "--version", v, "--dir", dest4)
	if r.code != 0 || !strings.Contains(r.stdout, "signature verified (cosign)") {
		t.Errorf("cosign accepts: %+v", r)
	}
	// A missing bundle with cosign installed is a failure, not a skip.
	r = runSh(t, []string{cosignOK, "SPECWAVE_RELEASE_BASE_URL=file://" + release(data)}, script, "--version", v, "--dir", filepath.Join(t.TempDir(), "bin"))
	if r.code == 0 || !strings.Contains(r.stderr, "sigstore.json") {
		t.Errorf("cosign installed, no bundle: %+v, want non-zero exit naming the bundle", r)
	}
}
