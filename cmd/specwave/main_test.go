package main

import (
	"bytes"
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/brand"
)

func TestWriteVersion(t *testing.T) {
	tests := []struct {
		name                  string
		version, commit, date string
	}{
		{"defaults", "dev", "none", "unknown"},
		{"release", "0.1.0", "829a551", "2026-11-28T10:00:00Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			writeVersion(&b, tt.version, tt.commit, tt.date)
			want := fmt.Sprintf("%s %s (commit %s, built %s, %s %s/%s)\n",
				brand.Name, tt.version, tt.commit, tt.date, runtime.Version(), runtime.GOOS, runtime.GOARCH)
			if b.String() != want {
				t.Errorf("got %q, want %q", b.String(), want)
			}
		})
	}
}

func TestVersionCommandUsesBuildVars(t *testing.T) {
	oldV, oldC, oldD := version, commit, date
	t.Cleanup(func() { version, commit, date = oldV, oldC, oldD })
	version, commit, date = "9.8.7", "deadbee", "2030-01-02"

	code, out, _ := runCmd(t, t.TempDir(), "version")
	if code != exitOK {
		t.Fatalf("exit %d", code)
	}
	re := regexp.MustCompile(`^` + brand.Name + ` 9\.8\.7 \(commit deadbee, built 2030-01-02, go\S+ \S+/\S+\)\n$`)
	if !re.MatchString(out) {
		t.Errorf("output %q does not match %s", out, re)
	}
}

func TestDefaultBuildVars(t *testing.T) {
	// The release engineer's Makefile overrides these with -X main.*.
	if version != "dev" || commit != "none" || date != "unknown" {
		t.Errorf("defaults = %q %q %q, want dev none unknown", version, commit, date)
	}
}

func TestRunDispatch(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no command", args: nil, wantCode: exitUsage, wantStderr: "Usage: " + brand.Name},
		{name: "help", args: []string{"help"}, wantCode: exitOK, wantStdout: "Commands:"},
		{name: "--help", args: []string{"--help"}, wantCode: exitOK, wantStdout: "serve"},
		{name: "unknown command", args: []string{"frobnicate"}, wantCode: exitUsage, wantStderr: `unknown command "frobnicate"`},
		{name: "version extra arg", args: []string{"version", "x"}, wantCode: exitUsage, wantStderr: "unexpected argument"},
		{name: "version bad flag", args: []string{"version", "--nope"}, wantCode: exitUsage, wantStderr: "flag provided but not defined"},
		{name: "version -h", args: []string{"version", "-h"}, wantCode: exitOK},
		{name: "stop extra arg", args: []string{"stop", "x"}, wantCode: exitUsage, wantStderr: "unexpected argument"},
		{name: "stop bad flag", args: []string{"stop", "--nope"}, wantCode: exitUsage},
		{name: "serve -h", args: []string{"serve", "-h"}, wantCode: exitOK, wantStderr: "-unsafe-bind"},
		{name: "serve extra arg", args: []string{"serve", "x"}, wantCode: exitUsage, wantStderr: "unexpected argument"},
		{name: "serve port too big", args: []string{"serve", "--port", "70000"}, wantCode: exitUsage, wantStderr: "out of range"},
		{name: "serve negative port", args: []string{"serve", "--port", "-1"}, wantCode: exitUsage, wantStderr: "out of range"},
		{name: "serve host not an IP", args: []string{"serve", "--host", "example.com"}, wantCode: exitUsage, wantStderr: "not an IP address"},
		{name: "serve non-loopback refused", args: []string{"serve", "--host", "0.0.0.0"}, wantCode: exitUsage, wantStderr: "--unsafe-bind"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			code, out, errOut := runCmd(t, dir, tt.args...)
			if code != tt.wantCode {
				t.Errorf("exit = %d, want %d (stderr %q)", code, tt.wantCode, errOut)
			}
			if tt.wantStdout != "" && !strings.Contains(out, tt.wantStdout) {
				t.Errorf("stdout %q does not contain %q", out, tt.wantStdout)
			}
			if tt.wantStderr != "" && !strings.Contains(errOut, tt.wantStderr) {
				t.Errorf("stderr %q does not contain %q", errOut, tt.wantStderr)
			}
		})
	}
}
