package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/doctor"
	"github.com/santekno/specwave/internal/enrich/openspec"
)

// snapshot records every entry under dir with its mode, size, and
// modification time, to prove a command changed nothing.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out[path] = fmt.Sprintf("%v %d %d", fi.Mode(), fi.Size(), fi.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertSameTree(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, v := range after {
		if before[p] != v {
			t.Errorf("%s changed or created: %q -> %q", p, before[p], v)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Errorf("%s removed", p)
		}
	}
}

// TestStatusNoServer covers the spec scenario "Server not running" (TRD
// §7.1): the start command is named and status exits within 1 second,
// creating nothing (read-only, FR-05, NFR-05).
func TestStatusNoServer(t *testing.T) {
	dir := t.TempDir()
	before := snapshot(t, dir)
	start := time.Now()
	code, out, errOut := runCmd(t, dir, "status")
	if d := time.Since(start); d > time.Second {
		t.Errorf("status took %s with no server", d)
	}
	if code != exitOK || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "not running") || !strings.Contains(out, brand.Name+" serve --open") {
		t.Errorf("stdout = %q", out)
	}
	code, out, _ = runCmd(t, dir, "status", "--json")
	if code != exitOK {
		t.Fatalf("--json exit %d", code)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("--json output %q: %v", out, err)
	}
	want := map[string]any{"running": false, "port": 0.0, "pid": 0.0, "version": "", "outdated": false, "url": "", "session": nil, "changes": []any{}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("--json = %v, want %v", got, want)
	}
	assertSameTree(t, before, snapshot(t, dir))
}

// TestStatusStaleRecordLeftInPlace covers the spec scenario "Server not
// running" with a stale record (TRD §7.1; read-only, FR-05, NFR-05): a dead
// pid, or a live pid (reused by another process) on a port where no
// server answers, is reported as not running within 1 s, and unlike serve
// and stop, status never removes the record.
func TestStatusStaleRecordLeftInPlace(t *testing.T) {
	for _, tc := range []struct {
		name string
		pid  func(t *testing.T) int
	}{
		{"dead pid", exitedPID},
		{"live pid but nothing answers", func(*testing.T) int { return os.Getpid() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p, err := ensureRuntimeDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeServerInfo(p.serverJSON, serverInfo{PID: tc.pid(t), Host: defaultHost, Port: freePort(t)}); err != nil {
				t.Fatal(err)
			}
			before := snapshot(t, dir)
			start := time.Now()
			code, out, _ := runCmd(t, dir, "status")
			if d := time.Since(start); d > time.Second {
				t.Errorf("status took %s", d)
			}
			if code != exitOK || !strings.Contains(out, "is not running") || !strings.Contains(out, brand.Name+" serve --open") {
				t.Errorf("exit %d, stdout %q", code, out)
			}
			code, out, _ = runCmd(t, dir, "status", "--json")
			if code != exitOK || !strings.Contains(out, `"running":false`) {
				t.Errorf("--json: exit %d, stdout %q", code, out)
			}
			assertSameTree(t, before, snapshot(t, dir))
		})
	}
}

// TestStatusUnsafeRecord: a server.json open to group or others is not
// used (SEC-05); status --json says not running and exits 1 with the
// reason on stderr.
func TestStatusUnsafeRecord(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix modes")
	}
	dir := t.TempDir()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.serverJSON, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p.serverJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCmd(t, dir, "status", "--json")
	if code != exitError || errOut == "" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, `"running":false`) {
		t.Errorf("stdout %q", out)
	}
}

// TestStatusUsage: usage errors exit 2 (TRD §7.1 exit codes; FR-05).
func TestStatusUsage(t *testing.T) {
	if code, _, _ := runCmd(t, t.TempDir(), "status", "extra"); code != exitUsage {
		t.Errorf("status extra: exit %d", code)
	}
	if code, _, _ := runCmd(t, t.TempDir(), "doctor", "extra"); code != exitUsage {
		t.Errorf("doctor extra: exit %d", code)
	}
	if code, _, _ := runCmd(t, t.TempDir(), "status", "--bogus"); code != exitUsage {
		t.Errorf("status --bogus: exit %d", code)
	}
}

// TestStatusRunning covers the spec scenario "Server running" against an
// in-process server, and that no output carries the token (SEC-02).
func TestStatusRunning(t *testing.T) {
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	token, err := readTokenFile(pathsFor(dir).token)
	if err != nil || token == "" {
		t.Fatalf("token file: %q, %v", token, err)
	}

	code, out, errOut := runCmd(t, dir, "status")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"running", strconv.Itoa(s.Port), strconv.Itoa(s.PID), version, s.url()} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}

	code, jsonOut, errOut2 := runCmd(t, dir, "status", "--json")
	if code != exitOK {
		t.Fatalf("--json exit %d", code)
	}
	if strings.Count(strings.TrimSpace(jsonOut), "\n") != 0 {
		t.Errorf("--json is not one line: %q", jsonOut)
	}
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatal(err)
	}
	keys := slices.Sorted(func(yield func(string) bool) {
		for k := range got {
			if !yield(k) {
				return
			}
		}
	})
	if want := []string{"changes", "outdated", "pid", "port", "running", "session", "url", "version"}; !slices.Equal(keys, want) {
		t.Errorf("keys %v, want %v", keys, want)
	}
	want := fmt.Sprintf(`{"running":true,"port":%d,"pid":%d,"version":%q,"outdated":false,"url":%q,"session":null,"changes":[]}`+"\n", s.Port, s.PID, version, s.url())
	if jsonOut != want {
		t.Errorf("--json =\n%s\nwant\n%s", jsonOut, want)
	}
	if !strings.Contains(out, "session:   none yet") {
		t.Errorf("stdout lacks the no-session line:\n%s", out)
	}

	installFakes(t, goodVersions, false)
	_, docOut, docErr := runCmd(t, dir, "doctor")
	for name, text := range map[string]string{"status": out + errOut, "status --json": jsonOut + errOut2, "doctor": docOut + docErr} {
		if strings.Contains(text, token) {
			t.Errorf("%s output contains the token", name)
		}
	}
}

// TestStatusDetailText checks the session and per-change lines and the
// --json form the skill reads (TRD §7.1, FR-90) from a replaced detail
// source.
func TestStatusDetailText(t *testing.T) {
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	waitRecord(t, dir)
	old := statusDetail
	t.Cleanup(func() { statusDetail = old })
	statusDetail = func(context.Context, runtimePaths, serverInfo) (*statusSession, []statusChange, error) {
		return &statusSession{ID: "sess-1", Events: 42}, []statusChange{{ID: "add-x", Stage: "apply", Status: "running"}, {ID: "fix-y", Stage: "verify", Status: "failed"}, {ID: "new-z"}}, nil
	}
	_, out, _ := runCmd(t, dir, "status")
	for _, want := range []string{"session:   sess-1 (42 events)", "    add-x  apply (running)\n", "    fix-y  verify (failed)\n", "    new-z  not started\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	_, out, _ = runCmd(t, dir, "status", "--json")
	if !strings.Contains(out, `"session":{"id":"sess-1","events":42},"changes":[{"id":"add-x","stage":"apply","status":"running"},{"id":"fix-y","stage":"verify","status":"failed"},{"id":"new-z","stage":"","status":""}]`) {
		t.Errorf("--json = %s", out)
	}
	statusDetail = func(context.Context, runtimePaths, serverInfo) (*statusSession, []statusChange, error) {
		return &statusSession{ID: "sess-2"}, nil, nil
	}
	_, out, _ = runCmd(t, dir, "status")
	if !strings.Contains(out, "changes:   none") {
		t.Errorf("stdout = %s", out)
	}
	statusDetail = func(context.Context, runtimePaths, serverInfo) (*statusSession, []statusChange, error) {
		return nil, nil, errors.New("boom")
	}
	// An error of unknown shape could name a path: its text is not shown
	// (change fix-security-nits, design D1).
	code, out, _ := runCmd(t, dir, "status")
	if code != exitOK || !strings.Contains(out, "session:   unknown: the cause is not shown, as it could name a path\n") || strings.Contains(out, "boom") {
		t.Errorf("exit %d, stdout = %s", code, out)
	}
	code, out, _ = runCmd(t, dir, "status", "--json")
	if code != exitOK || !strings.Contains(out, `"running":true`) || !strings.Contains(out, `"session":null,"changes":[]`) {
		t.Errorf("exit %d, --json = %s", code, out)
	}
}

// fakeProbes replaces the external probes of doctor and records what ran.
type fakeProbes struct {
	mu      sync.Mutex
	ran     []string
	version map[string]string
}

func installFakes(t *testing.T, versions map[string]string, listening bool) *fakeProbes {
	t.Helper()
	f := &fakeProbes{version: versions}
	oldV, oldL, oldO := doctorVersion, portListening, lookupOwner
	doctorVersion = func(_ context.Context, name string) (string, error) {
		f.mu.Lock()
		f.ran = append(f.ran, name+" --version")
		f.mu.Unlock()
		v, ok := f.version[name]
		if !ok {
			return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
		}
		return v, nil
	}
	if !listening {
		portListening = func(context.Context, int) bool { return false }
	}
	lookupOwner = func(context.Context, int) (portOwner, bool) {
		f.mu.Lock()
		f.ran = append(f.ran, "owner lookup")
		f.mu.Unlock()
		return portOwner{PID: 31337, Name: "nginx"}, true
	}
	t.Cleanup(func() { doctorVersion, portListening, lookupOwner = oldV, oldL, oldO })
	return f
}

// doctorEnviron is testEnviron plus an empty home directory, so doctor
// never reads the developer's own ~/.claude.
func doctorEnviron(t *testing.T, extra ...string) []string {
	t.Helper()
	home := t.TempDir()
	return append(append(testEnviron(), "HOME="+home, "USERPROFILE="+home), extra...)
}

// wiredHome returns a home directory whose Claude Code config has the
// plugin installed with the repository's hooks file (hooks.json, HTTP hooks
// to port 4777, or hooks.command.json, the forwarder on any port) as the
// plugin's hooks/hooks.json.
func wiredHome(t *testing.T, hooksFile string) string {
	t.Helper()
	home := t.TempDir()
	hooks, err := os.ReadFile(filepath.Join("..", "..", "hooks", hooksFile))
	if err != nil {
		t.Fatal(err)
	}
	install := filepath.Join(home, ".claude", "plugins", "cache", brand.Name, brand.Name, "0.1.0")
	if err := os.MkdirAll(filepath.Join(install, "hooks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(install, "hooks", "hooks.json"), hooks, 0o600); err != nil {
		t.Fatal(err)
	}
	reg, _ := json.Marshal(map[string]any{"version": 2, "plugins": map[string]any{
		brand.Name + "@" + brand.Name: []any{map[string]any{"scope": "user", "installPath": install}},
	}})
	if err := os.WriteFile(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), reg, 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

var goodVersions = map[string]string{"claude": "2.1.333 (Claude Code)\n", doctor.OpenSpecCLI: openspec.Policy.Latest + "\n"}

// TestDoctorAllPass covers the spec scenario "All checks pass": one passing
// line per check and exit 0 (FR-05). With the same set-up it covers the
// spec scenario "Unknown OpenSpec version" end to end (FR-26).
func TestDoctorAllPass(t *testing.T) {
	installFakes(t, goodVersions, true)
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	// The test server is on a free port, so only the command hooks of
	// hooks.command.json reach it (TestDoctorHTTPHooksOffPort).
	home := wiredHome(t, "hooks.command.json")
	beforeHome := snapshot(t, home)
	environ := append(testEnviron(), "HOME="+home, "USERPROFILE="+home, ev("PORT="+strconv.Itoa(s.Port)))
	code, out, errOut := runCmdEnv(t, dir, environ, "doctor")
	if code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var okLines int
	for _, l := range lines {
		if strings.HasPrefix(l, "ok    ") {
			okLines++
		}
		if strings.Contains(l, "fix:") || strings.HasPrefix(l, "FAIL") || strings.HasPrefix(l, "warn") {
			t.Errorf("unexpected line %q", l)
		}
	}
	if okLines != 6 || !strings.Contains(out, "all 6 checks passed") {
		t.Errorf("want 6 passing lines:\n%s", out)
	}
	// The OpenSpec line names the one policy range and the tested version
	// (support-openspec-2-3, ADR-082).
	p := openspec.Policy
	if want := "ok    " + doctor.NameOpenSpec + ": OpenSpec " + p.Latest + " (supported " + p.Range() + ", tested with " + p.Latest + ")\n"; !strings.Contains(out, want) {
		t.Errorf("stdout lacks %q:\n%s", want, out)
	}

	// An unrecognised OpenSpec version, with every other check passing, is
	// a warning that the pipeline may be incomplete and is not counted as a
	// failed check: doctor still exits 0.
	installFakes(t, map[string]string{"claude": goodVersions["claude"], doctor.OpenSpecCLI: "mystery\n"}, true)
	code, out, errOut = runCmdEnv(t, dir, environ, "doctor")
	if code != exitOK {
		t.Errorf("unknown OpenSpec version: exit %d, want 0\n%s%s", code, out, errOut)
	}
	for _, want := range []string{"\nwarn  " + doctor.NameOpenSpec + ": ", "pipeline may be incomplete", "\nall 6 checks passed, 1 with a warning\n"} {
		if !strings.Contains("\n"+out, want) {
			t.Errorf("unknown OpenSpec version: stdout lacks %q:\n%s", want, out)
		}
	}
	// A version newer than the tested minor and one below the floor warn
	// and exit 0 (cli-diagnostics "Newer than tested", "Below the floor");
	// only the floor warning carries the install fix.
	for _, tc := range []struct{ out, has, fix string }{
		{"2.4.0\n", "OpenSpec 2.4.0 is newer than the range this build is tested with (supported " + openspec.Policy.Range(), ""},
		{"1.10.0\n", "OpenSpec 1.10.0 is older than 1.11", "\n      fix: " + doctor.OpenSpecInstall + "\n"},
	} {
		installFakes(t, map[string]string{"claude": goodVersions["claude"], doctor.OpenSpecCLI: tc.out}, true)
		code, out, errOut = runCmdEnv(t, dir, environ, "doctor")
		if code != exitOK {
			t.Errorf("OpenSpec %q: exit %d, want 0\n%s%s", tc.out, code, out, errOut)
		}
		for _, want := range []string{"\nwarn  " + doctor.NameOpenSpec + ": " + tc.has, "\nall 6 checks passed, 1 with a warning\n"} {
			if !strings.Contains("\n"+out, want) {
				t.Errorf("OpenSpec %q: stdout lacks %q:\n%s", tc.out, want, out)
			}
		}
		if got := strings.Contains(out, "fix: "); got != (tc.fix != "") || !strings.Contains(out, tc.fix) {
			t.Errorf("OpenSpec %q: fix lines wrong, want %q:\n%s", tc.out, tc.fix, out)
		}
	}
	// Both runs read the plugin's hooks file and registry and edited
	// nothing (read-only: never edit hook files, FR-05, NFR-05).
	assertSameTree(t, beforeHome, snapshot(t, home))
}

// TestDoctorHTTPHooksOffPort is the QA round 1 follow-up (FR-05, FR-10):
// with the HTTP hooks of hooks/hooks.json, which send to port 4777, and the
// server on another configured port, the port check passes but no HTTP
// hook reaches the server, so the wiring check warns and names the events.
func TestDoctorHTTPHooksOffPort(t *testing.T) {
	installFakes(t, goodVersions, true)
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	home := wiredHome(t, "hooks.json")
	environ := append(testEnviron(), "HOME="+home, "USERPROFILE="+home, ev("PORT="+strconv.Itoa(s.Port)))
	code, out, errOut := runCmdEnv(t, dir, environ, "doctor")
	if code != exitOK {
		t.Errorf("exit %d, want 0 (a warning)\n%s%s", code, out, errOut)
	}
	for _, want := range []string{
		"ok    " + doctor.NamePort + ": ",
		"warn  " + doctor.NameHooks + ": 12 of 14 hook events (UserPromptSubmit, ",
		"PermissionRequest", "to port 4777, but the configured port is " + strconv.Itoa(s.Port),
		"all 6 checks passed, 1 with a warning",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "(SessionStart") || strings.Contains(out, ", SessionEnd") {
		t.Errorf("command-hook events reported as off port:\n%s", out)
	}
}

// TestDoctorHarnessTooOld covers the harness version check with the Claude
// Code values doctor gets from internal/api (FR-14, FR-05): below 2.1.307
// the check fails with "claude update" as its one fix and doctor exits 1;
// 2.1.307 itself passes.
func TestDoctorHarnessTooOld(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	environ := append(testEnviron(), "HOME="+home, "USERPROFILE="+home)
	installFakes(t, map[string]string{"claude": "2.1.306 (Claude Code)\n", doctor.OpenSpecCLI: "2.2.0\n"}, false)
	code, out, _ := runCmdEnv(t, dir, environ, "doctor")
	if code != exitError {
		t.Errorf("exit %d, want %d", code, exitError)
	}
	if !strings.Contains(out, "FAIL  "+doctor.NameHarness+": Claude Code 2.1.306 is older than the supported minimum 2.1.307\n      fix: claude update\n") {
		t.Errorf("stdout:\n%s", out)
	}
	assertOneFixPerFailure(t, out)

	installFakes(t, map[string]string{"claude": "2.1.307 (Claude Code)\n", doctor.OpenSpecCLI: "2.2.0\n"}, false)
	_, out, _ = runCmdEnv(t, dir, environ, "doctor")
	if !strings.Contains(out, "ok    "+doctor.NameHarness+": Claude Code 2.1.307 (minimum 2.1.307)\n") {
		t.Errorf("at the minimum:\n%s", out)
	}
}

// TestDoctorHooksNotWired covers the spec scenario "Hooks not wired" end to
// end (FR-05, FR-10): the check fails, names PermissionRequest, prints one
// fix, exit 1.
func TestDoctorHooksNotWired(t *testing.T) {
	installFakes(t, goodVersions, false)
	dir := t.TempDir()
	home := t.TempDir()
	code, out, _ := runCmdEnv(t, dir, append(testEnviron(), "HOME="+home, "USERPROFILE="+home), "doctor")
	if code != exitError {
		t.Errorf("exit %d, want %d", code, exitError)
	}
	var hookLine, fixLine string
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "FAIL  "+doctor.NameHooks+":") {
			hookLine = l
			if i+1 < len(lines) {
				fixLine = lines[i+1]
			}
		}
	}
	if !strings.Contains(hookLine, "PermissionRequest") {
		t.Errorf("hook line %q", hookLine)
	}
	if !strings.HasPrefix(fixLine, "      fix: claude plugin ") {
		t.Errorf("fix line %q", fixLine)
	}
	assertOneFixPerFailure(t, out)
}

// assertOneFixPerFailure checks that every FAIL line is followed by exactly
// one fix line.
func assertOneFixPerFailure(t *testing.T, out string) {
	t.Helper()
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, "FAIL  ") {
			continue
		}
		if i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "      fix: ") {
			t.Errorf("no fix after %q", l)
		}
		if i+2 < len(lines) && strings.HasPrefix(lines[i+2], "      fix: ") {
			t.Errorf("more than one fix after %q", l)
		}
	}
}

// TestDoctorPortOwnedByOther covers the spec scenario "Port owned by
// another process" (FR-05): the holder is named with one fix.
func TestDoctorPortOwnedByOther(t *testing.T) {
	installFakes(t, goodVersions, false)
	l, port := holdPort(t)
	defer l.Close()
	dir := t.TempDir()
	// The fakes leave the real dial in place only when listening is true;
	// use it here so the held port is seen.
	portListening = func(context.Context, int) bool { return true }
	code, out, _ := runCmdEnv(t, dir, doctorEnviron(t, ev("PORT="+strconv.Itoa(port))), "doctor")
	if code != exitError {
		t.Errorf("exit %d", code)
	}
	if !strings.Contains(out, "FAIL  port: port "+strconv.Itoa(port)+" is held by nginx (pid 31337)") {
		t.Errorf("stdout:\n%s", out)
	}
	if runtime.GOOS != "windows" && !strings.Contains(out, "      fix: kill 31337\n") {
		t.Errorf("fix missing:\n%s", out)
	}
}

// TestDoctorReadOnly covers task 3.3 and the spec scenario "Doctor with
// server down" (FR-05, NFR-05): no process other than the version and
// owner probes runs, and nothing under the project, .specwave/ included,
// is created or changed; a stale record stays where it is.
func TestDoctorReadOnly(t *testing.T) {
	for _, withRecord := range []bool{false, true} {
		t.Run(fmt.Sprintf("record=%v", withRecord), func(t *testing.T) {
			f := installFakes(t, map[string]string{}, false)
			dir := t.TempDir()
			if withRecord {
				p, err := ensureRuntimeDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				if err := writeServerInfo(p.serverJSON, serverInfo{PID: exitedPID(t), Host: defaultHost, Port: freePort(t)}); err != nil {
					t.Fatal(err)
				}
			}
			home := t.TempDir()
			before, beforeHome := snapshot(t, dir), snapshot(t, home)
			code, out, _ := runCmdEnv(t, dir, append(testEnviron(), "HOME="+home, "USERPROFILE="+home), "doctor")
			if code != exitError {
				t.Errorf("exit %d", code)
			}
			if !strings.Contains(out, "FAIL  "+doctor.NameServer) {
				t.Errorf("server check did not fail:\n%s", out)
			}
			assertOneFixPerFailure(t, out)
			assertSameTree(t, before, snapshot(t, dir))
			assertSameTree(t, beforeHome, snapshot(t, home))
			if _, err := os.Stat(pathsFor(dir).serverJSON); withRecord == errors.Is(err, fs.ErrNotExist) {
				t.Errorf("server.json presence changed: %v", err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if want := []string{"claude --version", doctor.OpenSpecCLI + " --version"}; !slices.Equal(f.ran, want) {
				t.Errorf("probes ran %v, want %v", f.ran, want)
			}
		})
	}
}

// TestDoctorWarningsDoNotFail: a missing harness CLI and OpenSpec only warn
// (design.md, FR-26).
func TestDoctorWarningsDoNotFail(t *testing.T) {
	installFakes(t, map[string]string{doctor.OpenSpecCLI: "mystery\n"}, false)
	dir := t.TempDir()
	_, out, _ := runCmdEnv(t, dir, doctorEnviron(t), "doctor")
	for _, want := range []string{"warn  " + doctor.NameHarness + ": claude", "warn  " + doctor.NameOpenSpec + ":", "pipeline may be incomplete"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
}

// TestDoctorBadConfigStillRuns: an unreadable configuration does not stop
// the checks; the default port is checked with a warning (FR-05).
func TestDoctorBadConfigStillRuns(t *testing.T) {
	installFakes(t, goodVersions, false)
	dir := t.TempDir()
	_, out, _ := runCmdEnv(t, dir, doctorEnviron(t, ev("PORT=notanumber")), "doctor")
	if !strings.Contains(out, "warn  port: port 4777 is free (the configuration could not be read") {
		t.Errorf("stdout:\n%s", out)
	}
}

// TestDoctorForeignHealthzPID (SEC review, round 1; FR-05): the pid in an
// unauthenticated /healthz answer on the port is only a claim, so doctor
// suggests killing it only when the OS names the same listener, and
// otherwise prints the lookup command.
func TestDoctorForeignHealthzPID(t *testing.T) {
	const claimed = 4242
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(api.Health{OK: true, Version: "9.9.9", PID: claimed})
	}))
	srv.Start()
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	for _, tc := range []struct {
		name     string
		ownerPID int
		wantFix  string
	}{
		{"owner confirms the pid", claimed, "kill " + strconv.Itoa(claimed)},
		{"owner differs", 31337, "lsof -nP -iTCP:" + strconv.Itoa(port) + " -sTCP:LISTEN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("POSIX fix commands")
			}
			installFakes(t, goodVersions, true)
			lookupOwner = func(context.Context, int) (portOwner, bool) {
				return portOwner{PID: tc.ownerPID, Name: brand.Name}, true
			}
			code, out, _ := runCmdEnv(t, t.TempDir(), doctorEnviron(t, ev("PORT="+strconv.Itoa(port))), "doctor")
			if code != exitError {
				t.Errorf("exit %d", code)
			}
			if !strings.Contains(out, "FAIL  port: port "+strconv.Itoa(port)+" is held by another project's") {
				t.Errorf("stdout:\n%s", out)
			}
			if !strings.Contains(out, "      fix: "+tc.wantFix+"\n") {
				t.Errorf("want fix %q:\n%s", tc.wantFix, out)
			}
		})
	}
}

// TestProbeHealthNoRedirect (SEC review, round 1; SEC-01): whatever holds
// the port may answer the probe, and a redirect must not take it off
// loopback.
func TestProbeHealthNoRedirect(t *testing.T) {
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Store(true)
		_ = json.NewEncoder(w).Encode(api.Health{OK: true, PID: 1})
	}))
	t.Cleanup(target.Close)
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/healthz", http.StatusFound)
	}))
	t.Cleanup(redirector.Close)
	port := redirector.Listener.Addr().(*net.TCPAddr).Port
	if _, err := probeHealth(context.Background(), defaultHost, port); err == nil {
		t.Error("a redirect answered the health probe")
	}
	if followed.Load() {
		t.Error("the health probe followed a redirect")
	}
}

// serverFix returns the fix doctor printed under the failed server health
// line, or "".
func serverFix(out string) string {
	lines := strings.Split(out, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "FAIL  "+doctor.NameServer+":") && i+1 < len(lines) {
			fix, _ := strings.CutPrefix(lines[i+1], "      fix: ")
			return fix
		}
	}
	return ""
}

// TestDoctorRefusedRuntimeEntry (FR-05, SEC-05; stage 5 round 2): for a
// runtime entry the server refuses (a link, the wrong type, an extra hard
// link), the server health fix removes that entry without following it and
// is never a chmod, which repairs none of these and which GNU chmod would
// apply to a linked .specwave's target outside the project. The printed fix
// is run: afterwards the check no longer refuses the tree, and nothing
// outside the project changed.
func TestDoctorRefusedRuntimeEntry(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fix commands")
	}
	mkdir := func(t *testing.T, d string) {
		t.Helper()
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(t *testing.T, f string) {
		t.Helper()
		if err := os.WriteFile(f, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name  string
		setup func(t *testing.T, project, outside string)
		want  string
	}{
		{"linked root", func(t *testing.T, project, outside string) {
			mkdir(t, filepath.Join(outside, "run"))
			write(t, filepath.Join(outside, "run", "server.json"))
			if err := os.Chmod(outside, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(project, brand.DirName)); err != nil {
				t.Fatal(err)
			}
		}, "rm -f " + brand.DirName},
		{"linked run", func(t *testing.T, project, outside string) {
			mkdir(t, filepath.Join(project, brand.DirName))
			write(t, filepath.Join(outside, "server.json"))
			if err := os.Symlink(outside, filepath.Join(project, brand.DirName, "run")); err != nil {
				t.Fatal(err)
			}
		}, "rm -f " + filepath.Join(brand.DirName, "run")},
		{"token is a directory", func(t *testing.T, project, _ string) {
			mkdir(t, filepath.Join(project, brand.DirName, "run", "token"))
			write(t, filepath.Join(project, brand.DirName, "run", "token", "x"))
		}, "rm -r " + filepath.Join(brand.DirName, "run", "token")},
		{"hard-linked record", func(t *testing.T, project, outside string) {
			mkdir(t, filepath.Join(project, brand.DirName, "run"))
			write(t, filepath.Join(outside, "server.json"))
			if err := os.Link(filepath.Join(outside, "server.json"), filepath.Join(project, brand.DirName, "run", "server.json")); err != nil {
				t.Skipf("hard link: %v", err)
			}
		}, "rm -f " + filepath.Join(brand.DirName, "run", "server.json")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			installFakes(t, goodVersions, false)
			project, outside := t.TempDir(), t.TempDir()
			tt.setup(t, project, outside)
			before := snapshot(t, outside)
			code, out, _ := runCmdEnv(t, project, doctorEnviron(t), "doctor")
			if code != exitError {
				t.Errorf("exit %d", code)
			}
			assertOneFixPerFailure(t, out)
			for _, l := range strings.Split(out, "\n") {
				if fix, ok := strings.CutPrefix(l, "      fix: "); ok && (strings.HasPrefix(fix, "chmod") || strings.HasPrefix(fix, "icacls")) {
					t.Errorf("a refused entry got a mode change fix %q:\n%s", fix, out)
				}
			}
			fix := serverFix(out)
			if fix != tt.want {
				t.Fatalf("server health fix = %q, want %q:\n%s", fix, tt.want, out)
			}
			cmd := exec.Command("sh", "-c", fix)
			cmd.Dir = project
			if b, err := cmd.CombinedOutput(); err != nil || len(b) != 0 {
				t.Fatalf("fix %q: %v, output %q", fix, err, b)
			}
			assertSameTree(t, before, snapshot(t, outside))
			_, out, _ = runCmdEnv(t, project, doctorEnviron(t), "doctor")
			if !strings.Contains(out, "FAIL  "+doctor.NameServer+": no server is running") {
				t.Errorf("after the fix the server check still refuses the runtime tree:\n%s", out)
			}
		})
	}
}
