package main

// status and doctor report a running server older than the binary
// (replace-older-server, tasks 5.1, 5.2, design D7; FR-05): both name the
// two versions and the fix, and neither signals, starts, or writes anything.

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/doctor"
)

// noStatusDetail keeps status from asking the fake server for its session.
func noStatusDetail(t *testing.T) {
	t.Helper()
	old := statusDetail
	statusDetail = func(context.Context, runtimePaths, serverInfo) (*statusSession, []statusChange, error) {
		return nil, nil, nil
	}
	t.Cleanup(func() { statusDetail = old })
}

// TestStatusReportsOlderServer covers "Older server" and "JSON form".
func TestStatusReportsOlderServer(t *testing.T) {
	outdatedLine := fmt.Sprintf("  outdated:  the binary is 0.2.0; run %q to replace this server\n", brand.Name+" serve")
	tests := []struct {
		server, own string
		outdated    bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.2.0-rc.1", "0.2.0", true},
		{"0.2.0", "0.2.0", false},
		{"0.3.0", "0.2.0", false},
		{"dev", "0.2.0", false},
		{"0.1.0", "dev", false},
		{"latest", "0.2.0", false},
		// A make build (git describe) is a local build: no note either way
		// (review round 1, F1).
		{"v0.2.0-1-g8a7bed4", "0.2.0", false},
		{"0.1.0", "v0.2.0-dirty", false},
		// A dirty tree at an exact prerelease tag (review round 2, F2).
		{"v0.2.0-rc.1-dirty", "0.2.0", false},
		{"0.1.0", "v0.2.0-rc.1-dirty", false},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("server %q own %q", tt.server, tt.own), func(t *testing.T) {
			dir := t.TempDir()
			f := startFakeServer(t, dir, tt.server, "exit", true)
			setVersion(t, tt.own)
			sig := recordSignals(t, false, false)
			noStatusDetail(t)
			before := snapshot(t, dir)

			code, out, errOut := runCmd(t, dir, "status")
			if code != exitOK || errOut != "" {
				t.Errorf("exit %d stderr %q", code, errOut)
			}
			if !strings.Contains(out, "  version:   "+tt.server+"\n") {
				t.Errorf("stdout lacks the version line:\n%s", out)
			}
			if got := strings.Contains(out, outdatedLine); got != tt.outdated {
				t.Errorf("outdated line shown %v, want %v:\n%s", got, tt.outdated, out)
			}
			if !tt.outdated && strings.Contains(out, "outdated") {
				t.Errorf("stdout names outdated:\n%s", out)
			}

			code, jsonOut, errOut := runCmd(t, dir, "status", "--json")
			if code != exitOK || errOut != "" {
				t.Errorf("--json exit %d stderr %q", code, errOut)
			}
			want := fmt.Sprintf(`{"running":true,"port":%d,"pid":%d,"version":%q,"outdated":%v,`, f.port, f.pid, tt.server, tt.outdated)
			if !strings.HasPrefix(jsonOut, want) {
				t.Errorf("--json = %s, want prefix %s", jsonOut, want)
			}
			for name, text := range map[string]string{"status": out, "status --json": jsonOut} {
				if strings.Contains(text, f.token) {
					t.Errorf("%s output holds the token", name)
				}
			}
			if term, kill := sig.total(); term != 0 || kill != 0 {
				t.Errorf("signals term %d kill %d, want none", term, kill)
			}
			if !f.alive() {
				t.Error("the server stopped")
			}
			assertSameTree(t, before, snapshot(t, dir))
		})
	}
}

// TestDoctorReportsOlderServer covers "Older server warns on server
// health" and "Newer or equal server": a warning naming both versions with
// the one fix "specwave serve", exit 0, nothing changed; a same, newer, or
// dev version passes as before.
func TestDoctorReportsOlderServer(t *testing.T) {
	tests := []struct {
		server, own string
		outdated    bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.2.0", "0.2.0", false},
		{"0.3.0", "0.2.0", false},
		{"dev", "0.2.0", false},
		{"0.1.0", "dev", false},
		{"", "0.2.0", false},
		// Local git describe builds (review round 2, N2).
		{"v0.2.0-1-g8a7bed4", "0.2.0", false},
		{"v0.2.0-rc.1-dirty", "0.2.0", false},
		{"0.1.0", "v0.2.0-rc.1-dirty", false},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("server %q own %q", tt.server, tt.own), func(t *testing.T) {
			installFakes(t, goodVersions, true)
			dir := t.TempDir()
			f := startFakeServer(t, dir, tt.server, "exit", true)
			setVersion(t, tt.own)
			sig := recordSignals(t, false, false)
			home := wiredHome(t, "hooks.command.json")
			environ := append(testEnviron(), "HOME="+home, "USERPROFILE="+home, ev("PORT="+strconv.Itoa(f.port)))
			before, beforeHome := snapshot(t, dir), snapshot(t, home)

			code, out, errOut := runCmdEnv(t, dir, environ, "doctor")
			if code != exitOK {
				t.Errorf("exit %d\n%s%s", code, out, errOut)
			}
			reason := doctorServerReason(t, out)
			if tt.outdated {
				line := fmt.Sprintf("warn  %s: server 0.1.0 (pid %d) answers on http://127.0.0.1:%d/, but it is older than this binary (0.2.0)\n      fix: %s\n",
					doctor.NameServer, f.pid, f.port, brand.Name+" serve")
				if !strings.Contains(out, line) || !strings.Contains(out, "all 6 checks passed, 1 with a warning\n") {
					t.Errorf("stdout lacks\n%s\n%s", line, out)
				}
				if strings.Count(out, "fix: ") != 1 {
					t.Errorf("want exactly one fix:\n%s", out)
				}
			} else {
				if !strings.Contains(out, "ok    "+doctor.NameServer+": ") || strings.Contains(reason, "older") || !strings.Contains(out, "all 6 checks passed\n") {
					t.Errorf("server health did not pass plainly:\n%s", out)
				}
			}
			if strings.Contains(out+errOut, f.token) {
				t.Error("doctor output holds the token")
			}
			if term, kill := sig.total(); term != 0 || kill != 0 {
				t.Errorf("signals term %d kill %d, want none", term, kill)
			}
			if !f.alive() {
				t.Error("the server stopped")
			}
			assertSameTree(t, before, snapshot(t, dir))
			assertSameTree(t, beforeHome, snapshot(t, home))
		})
	}
}

// TestDiagnosticsPrintOnlyPlainVersions (review round 1): the /healthz
// version comes from whatever holds the port, so status, doctor, and the
// serve port conflict print it only when it is a plain version, else
// "unknown", and never a control character.
func TestDiagnosticsPrintOnlyPlainVersions(t *testing.T) {
	const hostile = "0.1.0\x1b[2J\x07"
	t.Run("status and doctor", func(t *testing.T) {
		installFakes(t, goodVersions, true)
		dir := t.TempDir()
		f := startFakeServer(t, dir, hostile, "exit", true)
		setVersion(t, "0.2.0")
		noStatusDetail(t)
		code, out, errOut := runCmd(t, dir, "status")
		if code != exitOK || errOut != "" || !strings.Contains(out, "  version:   unknown\n") || strings.Contains(out, "outdated") {
			t.Errorf("status exit %d stderr %q stdout:\n%s", code, errOut, out)
		}
		code, out, _ = runCmd(t, dir, "status", "--json")
		if code != exitOK || !strings.Contains(out, `"version":"unknown","outdated":false`) {
			t.Errorf("status --json exit %d: %s", code, out)
		}
		home := wiredHome(t, "hooks.command.json")
		environ := append(testEnviron(), "HOME="+home, "USERPROFILE="+home, ev("PORT="+strconv.Itoa(f.port)))
		code, out, errOut = runCmdEnv(t, dir, environ, "doctor")
		want := fmt.Sprintf("ok    %s: server unknown (pid %d) answers on ", doctor.NameServer, f.pid)
		if code != exitOK || !strings.Contains(out, want) {
			t.Errorf("doctor exit %d, want %q:\n%s%s", code, want, out, errOut)
		}
	})
	t.Run("serve port conflict", func(t *testing.T) {
		f := startFakeServer(t, "", hostile, "exit", false)
		setVersion(t, "0.2.0")
		sig := recordSignals(t, false, false)
		code, _, errOut := runCmd(t, t.TempDir(), "serve", "--port", strconv.Itoa(f.port))
		if code != exitError || !strings.Contains(errOut, fmt.Sprintf("(pid %d, version unknown)", f.pid)) {
			t.Errorf("exit %d stderr %q", code, errOut)
		}
		if term, kill := sig.total(); term != 0 || kill != 0 {
			t.Errorf("signals term %d kill %d, want none", term, kill)
		}
	})
	t.Run("no control character", func(t *testing.T) {
		for _, c := range []string{"\x1b", "\x07"} {
			if strings.Contains(displayVersion(hostile), c) {
				t.Errorf("displayVersion kept %q", c)
			}
		}
	})
}
