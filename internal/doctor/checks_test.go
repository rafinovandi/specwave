package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/enrich/openspec"
)

func check(t *testing.T, r Result, status Status, reasonHas ...string) {
	t.Helper()
	if r.Status != status {
		t.Errorf("status = %v, want %v (reason %q)", r.Status, status, r.Reason)
	}
	for _, s := range reasonHas {
		if !strings.Contains(r.Reason, s) {
			t.Errorf("reason %q lacks %q", r.Reason, s)
		}
	}
	if status == Fail && r.Fix == "" {
		t.Errorf("failure without a fix: %q", r.Reason)
	}
	if status == Pass && r.Fix != "" {
		t.Errorf("pass with a fix %q", r.Fix)
	}
}

// TestFindVersion covers the version parsing behind the FR-14 and FR-26
// checks.
func TestFindVersion(t *testing.T) {
	tests := []struct {
		in   string
		want Version
		ok   bool
	}{
		{"2.1.333 (Claude Code)\n", Version{2, 1, 333}, true},
		{"1.17.2", Version{1, 17, 2}, true},
		{"v2.2.0\n", Version{2, 2, 0}, true},
		{"openspec version 1.11", Version{1, 11, 0}, true},
		{"1.2.3.4", Version{}, false},
		{"", Version{}, false},
		{"unknown", Version{}, false},
		{"build 7", Version{}, false},
		{"9999999.1.1", Version{}, false},
	}
	for _, tt := range tests {
		got, ok := FindVersion(tt.in)
		if ok != tt.ok || got != tt.want {
			t.Errorf("FindVersion(%q) = %v, %v; want %v, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
	if !(Version{1, 10, 9}).Less(Version{1, 11, 0}) || (Version{1, 11, 0}).Less(Version{1, 11, 0}) {
		t.Error("Less is wrong")
	}
}

var testHarness = Harness{
	Name: "Harness", CLI: "hx", Min: "2.1.307", UpdateFix: "hx update",
	Version: func(out string) string {
		v, ok := FindVersion(out)
		if !ok {
			return ""
		}
		return v.String()
	},
	Supported: func(v string) bool {
		got, _ := FindVersion(v)
		return !got.Less(Version{2, 1, 307})
	},
}

// TestHarnessVersion covers the FR-14 check with pass, warn, and fail fakes.
func TestHarnessVersion(t *testing.T) {
	notFound := &exec.Error{Name: "hx", Err: exec.ErrNotFound}
	check(t, HarnessVersion(testHarness, "2.1.333 (Harness)\n", nil), Pass, "2.1.333", "2.1.307")
	check(t, HarnessVersion(testHarness, "2.1.307\n", nil), Pass)
	check(t, HarnessVersion(testHarness, "", notFound), Warn, "not on PATH", "2.1.307")
	check(t, HarnessVersion(testHarness, "", errors.New("exit status 3")), Warn, "failed")
	check(t, HarnessVersion(testHarness, "nightly\n", nil), Warn, "nightly")
	r := HarnessVersion(testHarness, "2.1.306\n", nil)
	check(t, r, Fail, "2.1.306", "older", "2.1.307")
	if r.Fix != "hx update" {
		t.Errorf("fix = %q", r.Fix)
	}
}

// TestOpenSpecVersionNeverFails covers FR-26 and the cli-diagnostics scenarios
// of support-openspec-2-3 (ADR-082): every OpenSpec problem warns, a version
// inside the policy range passes and names the range and the tested version,
// and the bounds come from openspec.Policy, never from doctor's own numbers.
func TestOpenSpecVersionNeverFails(t *testing.T) {
	notFound := &exec.Error{Name: OpenSpecCLI, Err: exec.ErrNotFound}
	p := openspec.Policy
	rng := "supported " + p.Range()
	tested := "tested with " + p.Latest
	tests := []struct {
		name   string
		out    string
		err    error
		status Status
		fix    string
		has    []string
	}{
		{"tested 2.3.0", "2.3.0\n", nil, Pass, "", []string{"OpenSpec 2.3.0 (", rng, tested}},
		{"patch of tested minor", "2.3.9\n", nil, Pass, "", []string{"2.3.9", rng, tested}},
		{"older supported 1.17.0", "1.17.0\n", nil, Pass, "", []string{"1.17.0", rng, tested}},
		{"2.2.x", "2.2.0\n", nil, Pass, "", []string{"2.2.0", rng}},
		{"floor", "1.11.0", nil, Pass, "", []string{"1.11.0", rng}},
		{"v prefix", "v2.3.0\n", nil, Pass, "", []string{"2.3.0", rng}},
		{"update line ignored", "2.2.0\nUpdate available: 2.4.0\n", nil, Pass, "", []string{"2.2.0", rng}},
		{"next minor", "2.4.0\n", nil, Warn, "", []string{"2.4.0", "newer than the range", rng, tested, "may be incomplete"}},
		{"newer major", "3.0.0", nil, Warn, "", []string{"3.0.0", "newer than the range", rng}},
		{"below floor", "1.10.0\n", nil, Warn, OpenSpecInstall, []string{"1.10.0", "older than 1.11", rng, "may be incomplete"}},
		{"below floor patch", "1.10.9\n", nil, Warn, OpenSpecInstall, []string{"1.10.9", "older than 1.11"}},
		{"unknown", "abc\n", nil, Warn, "", []string{`"abc"`, "does not recognise", "may be incomplete"}},
		{"dev build", "dev-build\n", nil, Warn, "", []string{"does not recognise"}},
		{"missing", "", notFound, Warn, OpenSpecInstall, []string{"not on PATH", "may be incomplete"}},
		{"errors", "", errors.New("exit status 1"), Warn, "", []string{"openspec --version failed (", "may be incomplete"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := OpenSpecVersion(tt.out, tt.err)
			check(t, r, tt.status, tt.has...)
			if r.Status == Fail {
				t.Error("an OpenSpec result failed")
			}
			if r.Fix != tt.fix {
				t.Errorf("fix = %q, want %q", r.Fix, tt.fix)
			}
			if strings.Contains(r.Reason, "/") {
				t.Errorf("reason names a path: %q", r.Reason)
			}
		})
	}
}

// TestOpenSpecVersionAgreesWithPoller covers the openspec-reconciliation
// scenario "Doctor and poller agree" (ADR-082): for the same `openspec
// --version` output, doctor passes exactly when the poller's band is
// supported, and warns in every other band, with the poller's version
// number in its line.
func TestOpenSpecVersionAgreesWithPoller(t *testing.T) {
	for _, out := range []string{
		"1.11.0\n", "1.11\n", "1.17.0\n", "2.2.0\n", "2.3.0\n", "2.3.99\n", "v2.3.1\n",
		"2.4.0\n", "2.10.0\n", "3.0.0\n", "10.0.0\n",
		"1.10.9\n", "0.9.0\n", "1.0\n",
		"", "abc\n", "dev-build\n", "openspec version 1.17.2\n", "2.2.0\nUpdate available: 2.3.0\n",
		"1.2.3.4\n", "  2.3.0  \n",
	} {
		v, band := openspec.Classify(out)
		r := OpenSpecVersion(out, nil)
		want := Warn
		if band == openspec.BandSupported {
			want = Pass
		}
		if r.Status != want {
			t.Errorf("%q: doctor %v, poller band %q", out, r.Status, band)
		}
		if v != "" && !strings.Contains(r.Reason, "OpenSpec "+v+" ") {
			t.Errorf("%q: doctor line %q lacks the poller's version %q", out, r.Reason, v)
		}
		if (band == openspec.BandBelowFloor) != (r.Fix == OpenSpecInstall) {
			t.Errorf("%q: band %q, fix %q", out, band, r.Fix)
		}
	}
}

func withGOOS(t *testing.T, os string) {
	t.Helper()
	old := goos
	goos = os
	t.Cleanup(func() { goos = old })
}

// TestPort covers port availability and ownership (FR-05), including the
// spec scenario "Port owned by another process".
func TestPort(t *testing.T) {
	withGOOS(t, "linux")
	check(t, Port(4777, PortProbe{}), Pass, "4777 is free")
	check(t, Port(0, PortProbe{}), Warn, "free port")
	check(t, Port(4777, PortProbe{OwnPort: 51000}), Warn, "51000")
	check(t, Port(4777, PortProbe{Listening: true, OwnPID: 42, HealthPID: 42, OwnPort: 4777}), Pass, "this project's server", "42")

	// Another server's /healthz pid is only a claim: kill is suggested
	// only when the OS names the same listener (SEC review, round 1).
	r := Port(4777, PortProbe{Listening: true, HealthPID: 77, OwnerPID: 77, Owner: brand.Name})
	check(t, r, Fail, "another project's", "77")
	if r.Fix != "kill 77" {
		t.Errorf("fix = %q", r.Fix)
	}
	for _, p := range []PortProbe{
		{Listening: true, HealthPID: 77},
		{Listening: true, HealthPID: 77, OwnerPID: 1, Owner: "launchd"},
	} {
		r = Port(4777, p)
		check(t, r, Fail, "another project's", "77")
		if r.Fix != "lsof -nP -iTCP:4777 -sTCP:LISTEN" {
			t.Errorf("unconfirmed healthz pid %+v: fix = %q, want the lookup", p, r.Fix)
		}
	}
	r = Port(4777, PortProbe{Listening: true, Owner: "nginx", OwnerPID: 314})
	check(t, r, Fail, "nginx (pid 314)", "not "+brand.Name)
	if r.Fix != "kill 314" {
		t.Errorf("fix = %q", r.Fix)
	}
	check(t, Port(4777, PortProbe{Listening: true, OwnerPID: 9}), Fail, "pid 9")
	r = Port(4777, PortProbe{Listening: true})
	check(t, r, Fail, "did not name it")
	if r.Fix != "lsof -nP -iTCP:4777 -sTCP:LISTEN" {
		t.Errorf("fix = %q", r.Fix)
	}

	withGOOS(t, "windows")
	if r := Port(4777, PortProbe{Listening: true, OwnerPID: 314}); r.Fix != "taskkill /PID 314" {
		t.Errorf("windows kill fix = %q", r.Fix)
	}
	if r := Port(4777, PortProbe{Listening: true}); !strings.HasPrefix(r.Fix, "netstat -ano") {
		t.Errorf("windows lookup fix = %q", r.Fix)
	}
}

// TestHooks covers the spec scenario "Hooks not wired" (FR-05, FR-10).
func TestHooks(t *testing.T) {
	req := []string{"SessionStart", "PermissionRequest"}
	check(t, Hooks(testHarness, Wiring{Required: req, Sources: []string{"/p/hooks.json"}}, 4777), Pass, "all 2", "/p/hooks.json")
	check(t, Hooks(testHarness, Wiring{Required: req, Warnings: []string{"cannot parse /s.json"}}, 4777), Warn, "cannot parse /s.json")
	r := Hooks(testHarness, Wiring{Required: req, Missing: []string{"PermissionRequest"}, Fix: "hx plugin update x", Warnings: []string{"w1"}}, 4777)
	check(t, r, Fail, "PermissionRequest", "w1")
	if r.Fix != "hx plugin update x" {
		t.Errorf("fix = %q", r.Fix)
	}
}

// TestHooksPort covers HTTP hooks that never reach the server because the
// configured port is not theirs (FR-05, FR-10; QA round 1): the port check
// passes on this project's server on any port, so the wiring check warns.
func TestHooksPort(t *testing.T) {
	req := []string{"SessionStart", "PreToolUse", "PermissionRequest"}
	httpOnly := map[string][]int{"PreToolUse": {4777}, "PermissionRequest": {4777}}
	w := Wiring{Required: req, Sources: []string{"/p/hooks.json"}, HTTPOnly: httpOnly}

	check(t, Hooks(testHarness, w, 4777), Pass, "all 3")
	r := Hooks(testHarness, w, 5000)
	check(t, r, Warn, "2 of 3", "PreToolUse, PermissionRequest", "port 4777", "configured port is 5000", "hooks.command.json")
	if strings.Contains(r.Reason, "SessionStart") {
		t.Errorf("a command-hook event is reported as off port: %q", r.Reason)
	}
	check(t, Hooks(testHarness, w, 0), Warn, "configured port is 0")

	// Command hooks for every event (hooks.command.json): any port works.
	check(t, Hooks(testHarness, Wiring{Required: req, Sources: []string{"/p/hooks.command.json"}}, 5000), Pass, "all 3")
	// An HTTP hook to the configured port among others reaches it.
	check(t, Hooks(testHarness, Wiring{Required: req, HTTPOnly: map[string][]int{"PreToolUse": {4777, 5000}}}, 5000), Pass)
	// A missing event still fails first.
	check(t, Hooks(testHarness, Wiring{Required: req, Missing: []string{"SessionStart"}, Fix: "x", HTTPOnly: httpOnly}, 5000), Fail, "SessionStart")
}

// TestServerHealth covers the server health check and its one fix per
// failure (FR-05).
func TestServerHealth(t *testing.T) {
	withGOOS(t, "linux")
	check(t, ServerHealth(Server{}), Fail, "no server is running")
	if r := ServerHealth(Server{}); r.Fix != StartFix {
		t.Errorf("fix = %q", r.Fix)
	}
	check(t, ServerHealth(Server{Recorded: true, PID: 5}), Fail, "pid 5", "not running")
	check(t, ServerHealth(Server{Recorded: true, PID: 5, Port: 6, Alive: true}), Fail, "did not answer")
	var bad struct{}
	r := ServerHealth(Server{Recorded: true, ReadErr: json.Unmarshal([]byte("{"), &bad)})
	check(t, r, Fail, "not valid JSON")
	if r.Fix != "rm -f "+RecordPath {
		t.Errorf("fix = %q", r.Fix)
	}
	// A linked .specwave: the fix removes the link, never a chmod, which
	// GNU chmod would apply to the link's target (stage 5 round 2).
	r = ServerHealth(Server{Recorded: true, ReadErr: errors.New("refusing to use .specwave: it is a symbolic link; remove it and try again"), DirErr: true, Refused: Entry{Path: brand.DirName, LinkToDir: true}})
	check(t, r, Fail, "runtime directory", "symbolic link")
	if r.Fix != "rm -f "+brand.DirName {
		t.Errorf("fix = %q", r.Fix)
	}
	check(t, ServerHealth(Server{Recorded: true, PID: 5, Port: 6, Alive: true, Healthy: true, Version: "0.1.0", URL: "http://127.0.0.1:6/"}), Pass, "0.1.0", "pid 5", "http://127.0.0.1:6/")
	// replace-older-server, design D7: an older server warns with the one
	// fix that replaces it; the caller decides Outdated, so a same, newer,
	// dev, or unparseable version (Outdated false) passes as before.
	r = ServerHealth(Server{Recorded: true, PID: 5, Port: 6, Alive: true, Healthy: true, Version: "0.1.0", URL: "http://127.0.0.1:6/", Binary: "0.2.0", Outdated: true})
	check(t, r, Warn, "server 0.1.0", "pid 5", "http://127.0.0.1:6/", "older than this binary (0.2.0)")
	if r.Fix != ReplaceFix || ReplaceFix != brand.Name+" serve" {
		t.Errorf("outdated fix = %q, want %q", r.Fix, brand.Name+" serve")
	}
	for _, v := range []string{"0.2.0", "0.3.0", "dev", ""} {
		r := ServerHealth(Server{Recorded: true, PID: 5, Port: 6, Alive: true, Healthy: true, Version: v, URL: "http://127.0.0.1:6/", Binary: "0.2.0"})
		if r.Status != Pass || r.Fix != "" || strings.Contains(r.Reason, "older") {
			t.Errorf("version %q: %+v, want a plain pass", v, r)
		}
	}
	// Outdated never hides a failure: an unhealthy server fails as before.
	check(t, ServerHealth(Server{Recorded: true, PID: 5, Port: 6, Alive: true, Outdated: true}), Fail, "did not answer")
	withGOOS(t, "windows")
	if r := ServerHealth(Server{Recorded: true, ReadErr: errors.New("x")}); !strings.HasPrefix(r.Fix, "del ") {
		t.Errorf("windows fix = %q", r.Fix)
	}
	// A record naming a host off this machine (ADR-073): the fixed reason
	// and the remove fix, on every OS.
	hostErr := fmt.Errorf("/p/.specwave/run/server.json: %w", ErrRecordHost)
	for _, g := range []string{"linux", "darwin", "windows"} {
		withGOOS(t, g)
		r := ServerHealth(Server{Recorded: true, ReadErr: hostErr})
		if r.Status != Fail || r.Reason != "the server record cannot be used: it names a host that is not an address of this machine" || r.Fix != removeFix(RecordPath, false) {
			t.Errorf("%s: record host = %v %q fix %q", g, r.Status, r.Reason, r.Fix)
		}
	}
	withGOOS(t, "linux")
	if r := ServerHealth(Server{Recorded: true, ReadErr: hostErr}); r.Fix != "rm -f "+RecordPath {
		t.Errorf("linux record host fix = %q", r.Fix)
	}
	// A record that could not be checked because the interface list
	// failed (fix-security-nits): its own reason, and a fix that removes
	// nothing, on every OS, since serve and stop keep the record.
	uncheckedErr := fmt.Errorf("/p/.specwave/run/server.json: %w", ErrRecordUnchecked)
	const wantUnchecked = "the server record could not be checked: this machine's interfaces could not be listed to confirm its address, so it is kept"
	if RecordUncheckedReason != wantUnchecked {
		t.Errorf("RecordUncheckedReason = %q", RecordUncheckedReason)
	}
	for _, g := range []string{"linux", "darwin", "windows"} {
		withGOOS(t, g)
		r := ServerHealth(Server{Recorded: true, ReadErr: uncheckedErr})
		if r.Status != Fail || r.Reason != wantUnchecked || r.Fix != brand.Name+" doctor" {
			t.Errorf("%s: unchecked record = %v %q fix %q", g, r.Status, r.Reason, r.Fix)
		}
		if strings.Contains(r.Fix, "rm ") || strings.Contains(r.Fix, "del ") || strings.Contains(r.Fix, "server.json") {
			t.Errorf("%s: unchecked record fix %q removes a file", g, r.Fix)
		}
	}
}

// TestModes covers the runtime-files check (SEC-05: directories 0700,
// files 0600, no symbolic link) and its one fix per failure (FR-05).
func TestModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix modes")
	}
	withGOOS(t, runtime.GOOS)
	mk := func(t *testing.T) string {
		root := filepath.Join(t.TempDir(), brand.DirName)
		for _, d := range []string{root, filepath.Join(root, "run")} {
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		f := filepath.Join(root, "run", "server.json")
		if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		return root
	}
	t.Run("missing passes", func(t *testing.T) {
		check(t, Modes(filepath.Join(t.TempDir(), brand.DirName)), Pass, "does not exist yet")
	})
	t.Run("private passes", func(t *testing.T) {
		check(t, Modes(mk(t)), Pass, "3 entries")
	})
	t.Run("group readable file fails", func(t *testing.T) {
		root := mk(t)
		f := filepath.Join(root, "run", "server.json")
		if err := os.Chmod(f, 0o644); err != nil {
			t.Fatal(err)
		}
		r := Modes(root)
		check(t, r, Fail, "server.json", "0644")
		if r.Fix != "chmod -R go-rwx "+brand.DirName {
			t.Errorf("fix = %q", r.Fix)
		}
	})
	t.Run("open directory fails", func(t *testing.T) {
		root := mk(t)
		if err := os.Chmod(filepath.Join(root, "run"), 0o755); err != nil {
			t.Fatal(err)
		}
		check(t, Modes(root), Fail, "0755")
	})
	t.Run("group-only bits fail", func(t *testing.T) {
		for _, tc := range []struct {
			entry string
			mode  os.FileMode
		}{
			{filepath.Join("run", "server.json"), 0o640},
			{"run", 0o750},
		} {
			root := mk(t)
			if err := os.Chmod(filepath.Join(root, tc.entry), tc.mode); err != nil {
				t.Fatal(err)
			}
			check(t, Modes(root), Fail, tc.entry, fmt.Sprintf("%04o", tc.mode))
		}
	})
	t.Run("symlink inside fails with a remove fix", func(t *testing.T) {
		root := mk(t)
		link := filepath.Join(root, "run", "token")
		if err := os.Symlink("/etc/hosts", link); err != nil {
			t.Fatal(err)
		}
		r := Modes(root)
		check(t, r, Fail, "symbolic link", filepath.Join(brand.DirName, "run", "token"))
		if want := "rm -f " + filepath.Join(brand.DirName, "run", "token"); r.Fix != want {
			t.Errorf("fix = %q, want %q (relative to the project directory)", r.Fix, want)
		}
	})
	t.Run("config.yaml readable by others warns", func(t *testing.T) {
		root := mk(t)
		cfg := filepath.Join(root, ConfigFile)
		if err := os.WriteFile(cfg, []byte("port: 4777\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(cfg, 0o644); err != nil {
			t.Fatal(err)
		}
		r := Modes(root)
		check(t, r, Warn, ConfigFile, "0644", "no secret")
		if r.Fix != "chmod 600 "+filepath.Join(brand.DirName, ConfigFile) {
			t.Errorf("fix = %q", r.Fix)
		}
		// Writable by others, or another entry open: still a failure.
		if err := os.Chmod(cfg, 0o664); err != nil {
			t.Fatal(err)
		}
		check(t, Modes(root), Fail, ConfigFile, "0664")
		if err := os.Chmod(cfg, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(root, "run", "server.json"), 0o644); err != nil {
			t.Fatal(err)
		}
		check(t, Modes(root), Fail, "server.json")
		// Only the project config file directly in .specwave/ is exempt.
		root = mk(t)
		other := filepath.Join(root, "run", ConfigFile)
		if err := os.WriteFile(other, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(other, 0o644); err != nil {
			t.Fatal(err)
		}
		check(t, Modes(root), Fail, filepath.Join("run", ConfigFile))
	})
	t.Run("root is a symlink", func(t *testing.T) {
		dir := t.TempDir()
		root := filepath.Join(dir, brand.DirName)
		if err := os.Symlink(t.TempDir(), root); err != nil {
			t.Fatal(err)
		}
		check(t, Modes(root), Fail, "not a directory")
	})
	t.Run("huge tree warns", func(t *testing.T) {
		root := mk(t)
		old := maxModeEntries
		maxModeEntries = 2
		t.Cleanup(func() { maxModeEntries = old })
		check(t, Modes(root), Warn, "first 2 entries", "not checked")
	})
	t.Run("windows checks links only", func(t *testing.T) {
		root := mk(t)
		if err := os.Chmod(filepath.Join(root, "run", "server.json"), 0o644); err != nil {
			t.Fatal(err)
		}
		withGOOS(t, "windows")
		check(t, Modes(root), Pass)
		if !strings.HasPrefix(chmodFix(), "icacls ") {
			t.Errorf("windows fix = %q", chmodFix())
		}
	})
}

// TestRunVersion covers the version probe behind the FR-05 and FR-14
// checks: a missing tool, output capture and its cap, and the timeout.
func TestRunVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	if VersionTimeout != 2*time.Second {
		t.Errorf("VersionTimeout = %s, want the 2 s of design.md", VersionTimeout)
	}
	// The ok and big probes check output handling, not the bound, so a
	// loaded machine must not time them out; the slow probe below checks
	// the bound with a short one.
	old := VersionTimeout
	t.Cleanup(func() { VersionTimeout = old })
	VersionTimeout = time.Minute
	_, err := RunVersion(context.Background(), "no-such-tool-"+brand.Name)
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("missing tool: err = %v", err)
	}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	out, err := RunVersion(context.Background(), write("ok", `echo "2.1.333 (Harness)"`))
	if err != nil || out != "2.1.333 (Harness)\n" {
		t.Errorf("ok tool: %q, %v", out, err)
	}
	out, err = RunVersion(context.Background(), write("big", `i=0; while [ $i -lt 2000 ]; do printf 'xxxxx'; i=$((i+1)); done`))
	if err != nil || len(out) != maxVersionOutput {
		t.Errorf("big output: len %d, %v", len(out), err)
	}

	VersionTimeout = 200 * time.Millisecond
	start := time.Now()
	_, err = RunVersion(context.Background(), write("slow", "exec sleep 5"))
	if err == nil || !strings.Contains(err.Error(), "did not answer") || !errors.Is(err, errVersionTimeout) {
		t.Errorf("slow tool: err = %v", err)
	}
	if got, want := probeCause(err), "did not answer within 200ms"; got != want {
		t.Errorf("slow tool: probeCause = %q, want %q", got, want)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("slow tool took %s", d)
	}
}

// TestProbeCause covers design D2 of change fix-security-nits (SEC-05): a
// failed `--version` probe is shown by its exit status, signal, timeout, or
// OS cause, never with a path.
func TestProbeCause(t *testing.T) {
	path := "/home/u/x" + strings.Repeat(" ", 200) + "fix: rm -rf ~/claude"
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"start failure", &fs.PathError{Op: "fork/exec", Path: path, Err: errors.New("permission denied")}, "permission denied"},
		{"wrapped start failure", fmt.Errorf("run: %w", &fs.PathError{Op: "fork/exec", Path: path, Err: errors.New("no such file or directory")}), "no such file or directory"},
		{"timeout", &versionTimeout{name: path, after: 2 * time.Second}, "did not answer within 2s"},
		{"wrapped timeout", fmt.Errorf("x %s: %w", path, &versionTimeout{name: "claude", after: time.Second}), "did not answer within 1s"},
		{"unknown shape", errors.New("exec: " + path + ": bad"), causeHidden},
		{"plain", errors.New("exit status 3"), causeHidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := probeCause(tt.err)
			if got != tt.want {
				t.Errorf("probeCause = %q, want %q", got, tt.want)
			}
			if strings.Contains(got, "/home") || strings.Contains(got, "  ") {
				t.Errorf("probeCause = %q names a path or holds a space run", got)
			}
		})
	}
}

// TestVersionProbeReasonsHoldNoPath covers the scenarios "Doctor names a
// probe that exits with an error by its status" and "Doctor names a probe
// that cannot start without its path" (change fix-security-nits, FR-05,
// SEC-05) with real fake tools first on PATH, in a directory whose name
// holds a run of spaces.
func TestVersionProbeReasonsHoldNoPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	old := VersionTimeout
	t.Cleanup(func() { VersionTimeout = old })
	VersionTimeout = time.Minute
	// No ":" in the name: it would split PATH.
	dir := filepath.Join(t.TempDir(), "bin"+strings.Repeat(" ", 20)+"rm -rf x")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write("claude", "#!/bin/sh\nexit 3\n")
	write(OpenSpecCLI, "#!"+filepath.Join(dir, "no-such-interpreter")+"\n")
	t.Setenv("PATH", dir)

	h := testHarness
	h.CLI, h.Min = "claude", "2.1.307"
	out, err := RunVersion(context.Background(), "claude")
	r := HarnessVersion(h, out, err)
	if want := "claude --version failed (exit status 3); 2.1.307 or later is needed"; r.Status != Warn || r.Reason != want {
		t.Errorf("harness: %v %q, want warn %q", r.Status, r.Reason, want)
	}
	out, err = RunVersion(context.Background(), OpenSpecCLI)
	r = OpenSpecVersion(out, err)
	if want := "openspec --version failed (no such file or directory); the stage pipeline may be incomplete"; r.Status != Warn || r.Reason != want {
		t.Errorf("openspec: %v %q, want warn %q", r.Status, r.Reason, want)
	}
	// A probe ended by a signal is shown by the signal's name.
	write("claude", "#!/bin/sh\nkill -9 $$\n")
	out, err = RunVersion(context.Background(), "claude")
	if want := "claude --version failed (signal: killed); 2.1.307 or later is needed"; HarnessVersion(h, out, err).Reason != want {
		t.Errorf("harness killed: %q, want %q", HarnessVersion(h, out, err).Reason, want)
	}
	for _, res := range []Result{HarnessVersion(h, "", err), r} {
		if strings.Contains(res.Reason, dir) || strings.Contains(res.Reason, "rm -rf") || strings.Contains(res.Reason, "/") {
			t.Errorf("reason names a path: %q", res.Reason)
		}
	}
}

// ExampleWrite shows the output format: one line per check, one fix line
// per failure (FR-05).
func ExampleWrite() {
	_ = Write(os.Stdout, []Result{
		{Name: NameHooks, Status: Fail, Reason: "hooks are not registered for: PermissionRequest", Fix: "claude plugin update x@y"},
		{Name: NameOpenSpec, Status: Warn, Reason: "OpenSpec 1.10.0 is older than 1.11, the oldest supported release"},
	})
	fmt.Println("done")
	// Output:
	// FAIL  hook wiring: hooks are not registered for: PermissionRequest
	//       fix: claude plugin update x@y
	// warn  openspec version: OpenSpec 1.10.0 is older than 1.11, the oldest supported release
	//
	// 1 of 2 checks failed, 1 with a warning
	// done
}

// TestModesHostileName is the round 1 regression for the runtime-files fix
// (SEC-05, FR-05): names under .specwave/ come from a cloned repository, so
// the one fix doctor prints is either exactly one command whose only operand
// is the offending entry, in every POSIX shell found on PATH (sh, dash,
// bash, zsh, fish), or, for a name off the allowlist, the name-free find
// fix. Running the fix in sh removes the link and nothing else, also when
// the project path holds a space.
func TestModesHostileName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	withGOOS(t, runtime.GOOS)
	for _, name := range []string{
		"a;touch INJECTED;#",
		"b' ; touch INJECTED ; '",
		"c$(touch INJECTED)`touch INJECTED`",
		"-rf d & touch INJECTED | x",
		"e\u202etouch INJECTED", // bidi override: printed as no name at all
		"f\ntouch INJECTED",     // newline: printed as no name at all
		`g\`,                    // backslash: an escape inside fish single quotes
		`h\'`,                   // backslash before a quote: never closes in fish
		`i\\j`,                  // two backslashes: one in fish, two in sh
		`k"l`,                   // double quote
		"m\u201cn\u201d",        // typographic quotes
		"a b",                   // allowlisted: named, quoted
		"plain-name_1.x",        // allowlisted: named, bare
	} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			project := filepath.Join(t.TempDir(), "s5 proj g")
			root := filepath.Join(project, brand.DirName)
			if err := os.MkdirAll(root, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(filepath.Dir(project), 0o700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(project, "target")
			if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(root, name)
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			r := Modes(root)
			check(t, r, Fail, "symbolic link")
			if strings.Contains(r.Fix, project) {
				t.Errorf("fix names the absolute project path: %q", r.Fix)
			}

			rel := filepath.Join(brand.DirName, name)
			if printableName(rel) {
				// Parse the fix as each shell would and list its words.
				for _, sh := range posixShells(t) {
					cmd := exec.Command(sh[0], append(sh[1:], "printf '<%s>\\n' "+r.Fix)...)
					cmd.Dir = project
					out, err := cmd.Output()
					if err != nil {
						t.Fatalf("%s: fix %q does not parse: %v", sh[0], r.Fix, err)
					}
					words := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
					want := []string{"<rm>", "<-f>", "<" + rel + ">"}
					if fmt.Sprint(words) != fmt.Sprint(want) || len(words) != 3 {
						t.Errorf("%s: fix %q parses as %q, want exactly %q", sh[0], r.Fix, words, want)
					}
				}
			} else {
				if r.Fix != "find .specwave ! -type d ! -type f -exec rm -f {} +" {
					t.Errorf("fix for an unprintable name = %q, want the name-free find fix", r.Fix)
				}
				if strings.Contains(r.Fix, name) {
					t.Errorf("fix names an unprintable entry: %q", r.Fix)
				}
			}
			if _, err := os.Stat(filepath.Join(project, "INJECTED")); err == nil {
				t.Fatal("parsing the fix ran an injected command")
			}

			// Running the one fix removes the link, runs nothing else,
			// and leaves the link's target alone.
			cmd := exec.Command(sh, "-c", r.Fix)
			cmd.Dir = project
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fix %q: %v\n%s", r.Fix, err, out)
			}
			if _, err := os.Lstat(link); err == nil {
				t.Errorf("fix %q left the link in place", r.Fix)
			}
			if _, err := os.Stat(filepath.Join(project, "INJECTED")); err == nil {
				t.Errorf("fix %q ran an injected command", r.Fix)
			}
			if b, err := os.ReadFile(target); err != nil || string(b) != "keep" {
				t.Errorf("fix %q touched the link target: %q, %v", r.Fix, b, err)
			}
			check(t, Modes(root), Pass)
		})
	}
}

// posixShells lists the shells on PATH that TestModesHostileName parses a
// fix with, each as a command that takes a script after its arguments, with
// no startup files read. It logs which ones ran.
func posixShells(t *testing.T) [][]string {
	t.Helper()
	var found [][]string
	var names []string
	for _, sh := range [][]string{
		{"sh", "-c"},
		{"dash", "-c"},
		{"bash", "--norc", "--noprofile", "-c"},
		{"zsh", "-f", "-c"},
		{"fish", "--no-config", "-c"},
	} {
		p, err := exec.LookPath(sh[0])
		if err != nil {
			continue
		}
		found = append(found, append([]string{p}, sh[1:]...))
		names = append(names, sh[0])
	}
	t.Logf("shells: %s", strings.Join(names, " "))
	return found
}

// TestRefusedFix covers the server health fix for a runtime entry the
// server refuses (FR-05, SEC-05): it removes the entry without following
// it, and is never a chmod, which repairs none of these and, through a
// link, would change a tree outside the project (stage 5 round 2).
func TestRefusedFix(t *testing.T) {
	tests := []struct {
		goos string
		e    Entry
		want string
	}{
		{"linux", Entry{Path: ".specwave", LinkToDir: true}, "rm -f .specwave"},
		{"darwin", Entry{Path: ".specwave/run"}, "rm -f .specwave/run"},
		{"linux", Entry{Path: ".specwave/run/server.json"}, "rm -f .specwave/run/server.json"},
		{"linux", Entry{Path: ".specwave/run/token", Dir: true}, "rm -r .specwave/run/token"},
		{"linux", Entry{Path: ".specwave", Dir: true, Foreign: true}, "sudo rm -r .specwave"},
		{"linux", Entry{Path: ".specwave/run/server.json", Foreign: true}, "rm -f .specwave/run/server.json"},
		{"linux", Entry{Path: "my proj/.specwave", Dir: true}, `rm -r 'my proj/.specwave'`},
		{"linux", Entry{Path: ".specwave/\u009bx", Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{}, "ls -laR .specwave"},
		{"windows", Entry{Path: ".specwave", LinkToDir: true}, `rmdir ".specwave"`},
		{"windows", Entry{Path: `.specwave\run\server.json`}, `del ".specwave\run\server.json"`},
		{"windows", Entry{Path: `.specwave\run`, Dir: true}, `rmdir /S ".specwave\run"`},
		{"windows", Entry{Path: `.specwave\$(x)`, Dir: true}, "dir /AL /S .specwave"},
		{"linux", Entry{Path: `.specwave/x\'`, Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: `.specwave/a\b`, Dir: true, Foreign: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: ".specwave/it's", Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: `.specwave/a"b`, Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: ".specwave/$x", Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: ".specwave/a`b`", Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: ".specwave/caf\u00e9", Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: "-x", Dir: true}, "ls -laR .specwave"},
		{"linux", Entry{Path: ".specwave/it's"}, "find .specwave ! -type d ! -type f -exec rm -f {} +"},
		{"windows", Entry{Path: `.specwave\a b`, Dir: true}, `rmdir /S ".specwave\a b"`},
		{"windows", Entry{Path: ".specwave\\a\u201cb\u201d", Dir: true}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: ".specwave\\a\u201eb", Dir: true}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: ".specwave\\a\u2018b\u2019", Dir: true}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: ".specwave\\caf\u00e9", Dir: true}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: ".specwave\\a\u201cb", LinkToDir: true}, "dir /AL /S .specwave"},
		{"windows", Entry{}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: `.specwave\x `, Dir: true}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: `.specwave\x.`, Dir: true}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: `.specwave\run \x`, Dir: true, Foreign: true}, "dir /AL /S .specwave"},
		{"windows", Entry{Path: `.specwave\x `, LinkToDir: true}, "dir /AL /S .specwave"},
		{"linux", Entry{Path: ".specwave/x.", Dir: true}, "rm -r .specwave/x."},
	}
	for _, tt := range tests {
		t.Run(tt.goos+" "+tt.e.Path, func(t *testing.T) {
			withGOOS(t, tt.goos)
			got := ServerHealth(Server{Recorded: true, ReadErr: errors.New("refused"), DirErr: true, Refused: tt.e}).Fix
			if got != tt.want {
				t.Errorf("fix for %+v = %q, want %q", tt.e, got, tt.want)
			}
			if strings.HasPrefix(got, "chmod") || strings.HasPrefix(got, "icacls") {
				t.Errorf("fix for a refused entry is a mode change: %q", got)
			}
		})
	}
}

// fakeInfo is an fs.FileInfo with only a mode, for entries a test cannot
// create on this OS (a Windows junction reads as irregular).
type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "x" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

// TestLinksToDir: an entry that is not a directory but resolves to one,
// a symbolic link or a junction (irregular in Go), gets rmdir on Windows,
// since del would delete the files inside the target (FR-05, SEC-05).
func TestLinksToDir(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		fi   fs.FileInfo
		path string
		want bool
	}{
		{"junction to a directory", fakeInfo{fs.ModeIrregular}, dir, true},
		{"link to a directory", fakeInfo{fs.ModeSymlink}, dir, true},
		{"link to a file", fakeInfo{fs.ModeSymlink}, file, false},
		{"directory itself", fakeInfo{fs.ModeDir}, dir, false},
		{"dangling", fakeInfo{fs.ModeSymlink}, filepath.Join(dir, "none"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := LinksToDir(tt.fi, tt.path); got != tt.want {
				t.Errorf("LinksToDir = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestRemoveFix covers the remove fix for each target shell (FR-05,
// SEC-05; SEC review rounds 1 and 2, and the archive review): a name is
// printed only when every rune is on the allowlist, else the fix names no
// entry. Nothing is escaped, since fish reads \' and \\ inside single
// quotes and PowerShell reads the typographic quotes as quotes.
func TestRemoveFix(t *testing.T) {
	const find = "find .specwave ! -type d ! -type f -exec rm -f {} +"
	const dirAL = "dir /AL /S .specwave"
	tests := []struct {
		goos, rel string
		dir       bool
		want      string
	}{
		{"linux", ".specwave/run/server.json", false, "rm -f .specwave/run/server.json"},
		{"linux", ".specwave/a b", false, `rm -f '.specwave/a b'`},
		{"linux", ".specwave/run/a b", false, `rm -f '.specwave/run/a b'`},
		{"darwin", "my proj/.specwave/x", false, `rm -f 'my proj/.specwave/x'`},
		{"linux", `.specwave/x\'`, false, find},
		{"linux", `.specwave/a\\b`, false, find},
		{"linux", `.specwave/a\b`, false, find},
		{"linux", ".specwave/it's", false, find},
		{"linux", `.specwave/a"b`, false, find},
		{"linux", ".specwave/a;echo x;#", false, find},
		{"linux", "-x", false, find},
		{"linux", "", false, find},
		{"linux", ".specwave/caf\u00e9", false, find},
		{"linux", ".specwave/a\u201cb\u201d", false, find},
		{"linux", ".specwave/a+b", false, find},
		{"darwin", ".specwave/\u009bx", false, find},
		{"windows", `.specwave\run\server.json`, false, `del ".specwave\run\server.json"`},
		{"windows", `.specwave\a b`, false, `del ".specwave\a b"`},
		{"windows", `.specwave\a b`, true, `rmdir ".specwave\a b"`},
		{"windows", `.specwave\a & echo x`, false, dirAL},
		{"windows", `.specwave\cache`, true, `rmdir ".specwave\cache"`},
		{"windows", `.specwave\%PATH%`, false, dirAL},
		{"windows", `.specwave\a!b`, true, dirAL},
		{"windows", ".specwave\\a\u202eb", false, dirAL},
		{"windows", `.specwave\$(calc)`, true, dirAL},
		{"windows", ".specwave\\a`b", false, dirAL},
		{"windows", `.specwave\a[1]`, false, dirAL},
		{"windows", ".specwave\\a\u201cb\u201d", false, dirAL},
		{"windows", ".specwave\\a\u201cb\u201d", true, dirAL},
		{"windows", ".specwave\\a\u201eb", false, dirAL},
		{"windows", ".specwave\\a\u201eb", true, dirAL},
		{"windows", ".specwave\\a\u2018b\u2019", false, dirAL},
		{"windows", ".specwave\\a\u2018b\u2019", true, dirAL},
		{"windows", ".specwave\\a\u201ab\u201b", false, dirAL},
		{"windows", ".specwave\\it's", false, dirAL},
		{"windows", "-x", true, dirAL},
		// Win32 strips a trailing space or dot from each path part, so
		// these would name a neighbouring entry (stage 5 F2).
		{"windows", `.specwave\x `, false, dirAL},
		{"windows", `.specwave\x `, true, dirAL},
		{"windows", `.specwave\x.`, false, dirAL},
		{"windows", `.specwave\x.`, true, dirAL},
		{"windows", `.specwave\run \server.json`, false, dirAL},
		{"windows", `.specwave\run.\server.json`, false, dirAL},
		{"windows", `.specwave/x.`, false, dirAL},
		{"windows", `.specwave\..`, true, dirAL},
		{"windows", `.specwave\.x`, false, `del ".specwave\.x"`},
		{"windows", `.specwave\a.b`, false, `del ".specwave\a.b"`},
		{"linux", ".specwave/x ", false, `rm -f '.specwave/x '`},
		{"linux", ".specwave/x.", false, "rm -f .specwave/x."},
	}
	for _, tt := range tests {
		t.Run(tt.goos+" "+tt.rel, func(t *testing.T) {
			withGOOS(t, tt.goos)
			got := removeFix(tt.rel, tt.dir)
			if got != tt.want {
				t.Errorf("removeFix(%q, %v) = %q, want %q", tt.rel, tt.dir, got, tt.want)
			}
			if (got == find || got == dirAL) == printableName(tt.rel) {
				t.Errorf("removeFix(%q) = %q disagrees with printableName = %v", tt.rel, got, printableName(tt.rel))
			}
		})
	}
}

// TestPrintableName pins the allowlist behind every remove fix (FR-05,
// SEC-05, design D1 to D4): ASCII letters and digits, . _ - /, the space,
// and \ on Windows only; never empty, never a leading -.
func TestPrintableName(t *testing.T) {
	both := []struct {
		rel  string
		want bool
	}{
		{"ABCXYZ", true},
		{"abcxyz", true},
		{"0189", true},
		{".specwave/run/server.json", true},
		{"a_b-c.d", true},
		{"my proj/.specwave", true},
		{"a-", true},
		{"", false},
		{"-x", false},
		{"-", false},
		{"it's", false},
		{`a"b`, false},
		{"a\u2018b", false}, // PowerShell single quotes U+2018..U+201B
		{"a\u2019b", false},
		{"a\u201ab", false},
		{"a\u201bb", false},
		{"a\u201cb", false}, // PowerShell double quotes U+201C..U+201E
		{"a\u201db", false},
		{"a\u201eb", false},
		{"%PATH%", false},
		{"a!b", false},
		{"$x", false},
		{"a`b", false},
		{"a[1]", false},
		{"a;b", false},
		{"a*", false},
		{"~/x", false},
		{"a+b", false},
		{"caf\u00e9", false},
		{"a\x01b", false},
		{"a\tb", false},
		{"a\nb", false},
		{"a\u202eb", false}, // right-to-left override
		{"a\u00a0b", false}, // no-break space, not the space
		{"a\uff0fb", false}, // fullwidth solidus, not /
		{"a\xffb", false},
	}
	for _, os := range []string{"linux", "darwin", "windows"} {
		for _, tt := range both {
			t.Run(fmt.Sprintf("%s %q", os, tt.rel), func(t *testing.T) {
				withGOOS(t, os)
				if got := printableName(tt.rel); got != tt.want {
					t.Errorf("printableName(%q) = %v, want %v", tt.rel, got, tt.want)
				}
			})
		}
	}
	for _, tt := range []struct {
		os, rel string
		want    bool
	}{
		{"linux", `a\b`, false},
		{"darwin", `x\'`, false},
		{"linux", `.specwave\run`, false},
		{"windows", `.specwave\run\server.json`, true},
		{"windows", `.specwave\a b`, true},
		{"windows", `x\'`, false},
		{"windows", `-\x`, false},
		{"windows", `.specwave\x `, false},
		{"windows", `.specwave\x.`, false},
		{"windows", `.specwave\x\ `, false},
		{"windows", `.specwave\..\x`, false},
		{"windows", `.specwave\.\x`, false},
		{"windows", `x./y`, false},
		{"windows", `.specwave`, true},
		{"windows", `.specwave\.cache\a.b`, true},
		{"windows", `.specwave\a b\c`, true},
		{"linux", ".specwave/x ", true},
		{"linux", ".specwave/x.", true},
	} {
		t.Run(fmt.Sprintf("%s %q", tt.os, tt.rel), func(t *testing.T) {
			withGOOS(t, tt.os)
			if got := printableName(tt.rel); got != tt.want {
				t.Errorf("printableName(%q) = %v, want %v", tt.rel, got, tt.want)
			}
		})
	}
}
