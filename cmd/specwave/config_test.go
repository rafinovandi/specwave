package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
)

// In-process tests pass an explicit environ (nil by default), so serve never
// sees the developer's HOME or SPECWAVE_* variables. Binary tests inherit the
// isolated environment set up in TestMain.

// ev returns an environment string under the brand prefix, e.g. ev("PORT=1").
func ev(s string) string { return strings.ToUpper(brand.Name) + "_" + s }

func writeProjectConfig(t *testing.T, dir, content string) {
	t.Helper()
	path := config.ProjectFile(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runCmdEnv(t *testing.T, dir string, environ []string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	// A serve that unexpectedly starts is cancelled instead of hanging the run.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out, errOut lockedBuffer
	code = run(ctx, env{dir: dir, environ: environ, stdout: &out, stderr: &errOut}, args)
	return code, out.String(), errOut.String()
}

func startInProcessEnv(t *testing.T, dir string, environ []string, args ...string) *inProcessServer {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &inProcessServer{stdout: &lockedBuffer{}, stderr: &lockedBuffer{}, cancel: cancel, done: make(chan int, 1)}
	e := env{dir: dir, environ: environ, stdout: s.stdout, stderr: s.stderr}
	go func() { s.done <- run(ctx, e, append([]string{"serve"}, args...)) }()
	t.Cleanup(func() { s.stop(t) })
	return s
}

func TestServePortFromConfigSources(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string, port int) (environ, args []string)
	}{
		{"project file", func(t *testing.T, dir string, port int) ([]string, []string) {
			writeProjectConfig(t, dir, fmt.Sprintf("port: %d\n", port))
			return nil, nil
		}},
		{"environment", func(_ *testing.T, _ string, port int) ([]string, []string) {
			return []string{ev("PORT=") + strconv.Itoa(port)}, nil
		}},
		{"user file under HOME", func(t *testing.T, _ string, port int) ([]string, []string) {
			home := t.TempDir()
			p := filepath.Join(home, ".config", brand.Name, "config.yaml")
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(fmt.Sprintf("port: %d\n", port)), 0o600); err != nil {
				t.Fatal(err)
			}
			return []string{"HOME=" + home}, nil
		}},
		// Spec: "Flag beats project file".
		{"flag beats project file", func(t *testing.T, dir string, port int) ([]string, []string) {
			_, held := holdPort(t) // would conflict if the file won
			writeProjectConfig(t, dir, fmt.Sprintf("port: %d\n", held))
			return nil, []string{"--port", strconv.Itoa(port)}
		}},
		{"flag beats environment", func(t *testing.T, _ string, port int) ([]string, []string) {
			_, held := holdPort(t)
			return []string{ev("PORT=") + strconv.Itoa(held)}, []string{"--port", strconv.Itoa(port)}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			port := freePort(t)
			environ, args := tt.setup(t, dir, port)
			srv := startInProcessEnv(t, dir, environ, args...)
			s := waitRecord(t, dir)
			if s.Port != port {
				t.Errorf("listening on %d, want %d (stderr %q)", s.Port, port, srv.stderr.String())
			}
		})
	}
}

// Spec: "Invalid language", "Hold window too long", and a bad project file
// stopping start-up (tasks 3.1).
func TestServeRejectsBadConfig(t *testing.T) {
	tests := []struct {
		name     string
		project  string
		environ  []string
		args     []string
		wantCode int
		want     []string
	}{
		{name: "ui.language fr", project: "ui:\n  language: fr\n", wantCode: exitError,
			want: []string{"invalid configuration", "ui.language", "project file", "en, id, auto"}},
		{name: "hold window too long", project: "approval:\n  hold_seconds: 200\n", wantCode: exitError,
			want: []string{"approval.hold_seconds: 200", "at most 140 s", "hook timeout is 150 s"}},
		{name: "not YAML", project: "port: [\n", wantCode: exitError, want: []string{"parse project file"}},
		{name: "bad environment value", environ: []string{ev("APPROVAL_HOLD_SECONDS=abc")}, wantCode: exitError,
			want: []string{ev("APPROVAL_HOLD_SECONDS"), "must be a whole number"}},
		{name: "bad flag is a usage error even with a bad file", project: "ui.language: fr\n", args: []string{"--port", "70000"},
			wantCode: exitUsage, want: []string{"flag --port", "out of range", "ui.language"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.project != "" {
				writeProjectConfig(t, dir, tt.project)
			}
			code, out, errOut := runCmdEnv(t, dir, tt.environ, append([]string{"serve", "--port", "0"}, tt.args...)...)
			if code != tt.wantCode {
				t.Errorf("exit = %d, want %d (stderr %q)", code, tt.wantCode, errOut)
			}
			for _, w := range tt.want {
				if !strings.Contains(errOut, w) {
					t.Errorf("stderr %q does not contain %q", errOut, w)
				}
			}
			if tt.project != "" && !strings.Contains(errOut, config.ProjectFile(dir)) && !strings.Contains(tt.name, "flag") {
				t.Errorf("stderr does not name %s: %q", config.ProjectFile(dir), errOut)
			}
			if out != "" {
				t.Errorf("stdout %q", out)
			}
			if _, err := os.Stat(pathsFor(dir).run); !os.IsNotExist(err) {
				t.Errorf("runtime dir created despite bad config: %v", err)
			}
		})
	}
}

// Spec: "Typo in a key".
func TestServeWarnsOnUnknownKey(t *testing.T) {
	dir := t.TempDir()
	writeProjectConfig(t, dir, "aproval.hold_seconds: 60\n")
	srv := startInProcess(t, dir, "--port", "0")
	waitRecord(t, dir)
	log := srv.stderr.String()
	for _, w := range []string{"level=WARN", "aproval.hold_seconds", "did you mean", "source=project"} {
		if !strings.Contains(log, w) {
			t.Errorf("log %q does not contain %q", log, w)
		}
	}
}

// --quiet silences everything except unknown-key warnings, which the spec
// requires in the server log (stderr for a foreground serve).
func TestServeQuietKeepsConfigWarnings(t *testing.T) {
	dir := t.TempDir()
	writeProjectConfig(t, dir, "colour: blue\n")
	srv := startInProcess(t, dir, "--port", "0", "--quiet")
	waitRecord(t, dir)
	log := srv.stderr.String()
	if lines := strings.Split(strings.TrimRight(log, "\n"), "\n"); len(lines) != 1 ||
		!strings.Contains(lines[0], "level=WARN") || !strings.Contains(lines[0], `unknown key \"colour\"`) {
		t.Errorf("quiet serve stderr = %q, want exactly the one WARN line", log)
	}
	if out := srv.stdout.String(); out != "" {
		t.Errorf("quiet serve stdout = %q, want empty", out)
	}
}

func TestFromFlag(t *testing.T) {
	flagErr := &config.FieldError{Key: "port", Origin: config.Origin{Source: config.SourceFlag}}
	fileErr := &config.FieldError{Key: "port", Origin: config.Origin{Source: config.SourceProject}}
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"flag", flagErr, true},
		{"file", fileErr, false},
		{"plain", errors.New("x"), false},
		{"joined, flag second", errors.Join(fileErr, flagErr), true},
		{"joined, no flag", errors.Join(fileErr, errors.New("x")), false},
	}
	for _, tt := range tests {
		if got := fromFlag(tt.err); got != tt.want {
			t.Errorf("%s: fromFlag = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// The real binary reads the user file from $HOME/.config and the project
// file, and serve --detach hands the resolved port to the background server.
func TestBinaryConfig(t *testing.T) {
	t.Run("user file under HOME rejected", func(t *testing.T) {
		home := t.TempDir()
		p := filepath.Join(home, ".config", brand.Name, "config.yaml")
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("ui:\n  language: fr\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(binPath, "serve", "--port", "0")
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME=")
		var errOut bytes.Buffer
		cmd.Stderr = &errOut
		err := cmd.Run()
		var ee *exec.ExitError
		if !errors.As(err, &ee) || ee.ExitCode() != exitError {
			t.Fatalf("err = %v, want exit %d", err, exitError)
		}
		if !strings.Contains(errOut.String(), "user file "+p) || !strings.Contains(errOut.String(), "en, id, auto") {
			t.Errorf("stderr %q", errOut.String())
		}
	})
	// SessionStart runs "serve --detach --quiet": the terminal stays silent and
	// the warning lands in server.log.
	t.Run("detach quiet logs warnings only to server.log", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectConfig(t, dir, "aproval.hold_seconds: 60\n")
		cleanupRecorded(t, dir)
		r := runBin(t, dir, "serve", "--detach", "--quiet", "--port", "0")
		if r.code != exitOK || r.stdout != "" || r.stderr != "" {
			t.Fatalf("exit %d stdout %q stderr %q, want 0 and silence", r.code, r.stdout, r.stderr)
		}
		waitRecord(t, dir)
		b, err := os.ReadFile(pathsFor(dir).serverLog)
		if err != nil || !strings.Contains(string(b), "level=WARN") || !strings.Contains(string(b), "aproval.hold_seconds") {
			t.Errorf("server.log = %q, %v", b, err)
		}
		if r := runBin(t, dir, "stop"); r.code != exitOK {
			t.Errorf("stop: exit %d stderr %q", r.code, r.stderr)
		}
	})
	t.Run("detach uses the project file port", func(t *testing.T) {
		dir := t.TempDir()
		port := freePort(t)
		writeProjectConfig(t, dir, fmt.Sprintf("port: %d\n", port))
		cleanupRecorded(t, dir)
		r := runBin(t, dir, "serve", "--detach")
		if r.code != exitOK {
			t.Fatalf("exit %d stderr %q", r.code, r.stderr)
		}
		if s := waitRecord(t, dir); s.Port != port {
			t.Errorf("background server on %d, want %d", s.Port, port)
		}
		if r := runBin(t, dir, "stop"); r.code != exitOK {
			t.Errorf("stop: exit %d stderr %q", r.code, r.stderr)
		}
	})
}

func TestWantOpen(t *testing.T) {
	load := func(t *testing.T, environ []string, flags ...config.Flag) config.Config {
		t.Helper()
		cfg, _, err := config.Load(config.Options{Dir: t.TempDir(), Environ: environ, Flags: flags})
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	openFlag := func(v string) config.Flag { return config.Flag{Key: config.KeyOpenBrowser, Name: "--open", Value: v} }
	tests := []struct {
		name    string
		environ []string
		flags   []config.Flag
		opts    serveOptions
		want    bool
	}{
		{name: "default, foreground", want: true},
		{name: "default, quiet", opts: serveOptions{quiet: true}},
		{name: "default, detach", opts: serveOptions{detach: true}},
		{name: "open_browser false from env", environ: []string{ev("OPEN_BROWSER=false")}},
		{name: "--open with detach and quiet", flags: []config.Flag{openFlag("true")}, opts: serveOptions{detach: true, quiet: true}, want: true},
		{name: "--open=false beats the default", flags: []config.Flag{openFlag("false")}},
		{name: "--open beats open_browser false", environ: []string{ev("OPEN_BROWSER=false")}, flags: []config.Flag{openFlag("true")}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := wantOpen(load(t, tt.environ, tt.flags...), tt.opts); got != tt.want {
				t.Errorf("wantOpen = %v, want %v", got, tt.want)
			}
		})
	}
}

// User decision 2026-11-28 (TRD §7.3 open_browser): an interactive
// foreground serve opens the dashboard by default; --quiet and --detach
// never do unless --open is explicit. Only the stub opener runs.
func TestServeOpenBrowserDefault(t *testing.T) {
	tests := []struct {
		name     string
		project  string
		environ  []string
		args     []string
		wantOpen bool
	}{
		{name: "foreground default opens", wantOpen: true},
		{name: "quiet does not open", args: []string{"--quiet"}},
		{name: "open_browser false in the project file", project: "open_browser: false\n"},
		{name: "open_browser false in the environment", environ: []string{ev("OPEN_BROWSER=false")}},
		{name: "--open=false", args: []string{"--open=false"}},
		{name: "explicit --open with --quiet opens", args: []string{"--quiet", "--open"}, project: "open_browser: false\n", wantOpen: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := installOpener(t, nil)
			dir := t.TempDir()
			if tt.project != "" {
				writeProjectConfig(t, dir, tt.project)
			}
			srv := startInProcessEnv(t, dir, tt.environ, append([]string{"--port", "0"}, tt.args...)...)
			s := waitRecord(t, dir)
			if tt.wantOpen {
				waitFor(t, 5*time.Second, "the stub opener", func() bool { return len(stub.opened()) == 1 })
				if m := linkRE.FindStringSubmatch(stub.opened()[0]); m == nil || m[1] != strconv.Itoa(s.Port) {
					t.Errorf("opened %q, want the link for port %d", stub.opened()[0], s.Port)
				}
				if !strings.Contains(srv.stdout.String(), "dashboard: ") {
					t.Errorf("stdout %q lacks the link line", srv.stdout.String())
				}
				return
			}
			// serveForeground opens right after printing; stopping the server
			// first makes the check race-free.
			srv.stop(t)
			if got := stub.opened(); len(got) != 0 {
				t.Errorf("opened %q, want nothing", got)
			}
			if linkRE.MatchString(srv.stdout.String()) {
				t.Errorf("stdout %q holds the token link", srv.stdout.String())
			}
		})
	}
}

// Attaching from an interactive foreground serve behaves as if --open was
// given; an attaching --quiet serve does not open.
func TestServeOpenBrowserAttach(t *testing.T) {
	stub := installOpener(t, nil)
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0") // open_browser off: nothing opened yet
	s := waitRecord(t, dir)
	if code, out, errOut := runCmdEnv(t, dir, nil, "serve", "--quiet"); code != exitOK || out != "" || len(stub.opened()) != 0 {
		t.Fatalf("quiet attach: exit %d stdout %q stderr %q opened %q", code, out, errOut, stub.opened())
	}
	code, out, errOut := runCmdEnv(t, dir, nil, "serve")
	if code != exitOK || !strings.Contains(out, "already running") {
		t.Fatalf("attach: exit %d stdout %q stderr %q", code, out, errOut)
	}
	if got := stub.opened(); len(got) != 1 || !strings.Contains(got[0], ":"+strconv.Itoa(s.Port)+"/#token=") {
		t.Errorf("opened %q", got)
	}
}

// serve --detach decides in the parent; the child always gets --open=false.
func TestServeOpenBrowserDetach(t *testing.T) {
	if binPath == "" {
		t.Skip("binary not built")
	}
	tests := []struct {
		name     string
		args     []string
		wantOpen bool
	}{
		{name: "detach does not open by default", args: []string{"--detach"}},
		{name: "detach quiet does not open", args: []string{"--detach", "--quiet"}},
		{name: "explicit --open with --detach opens", args: []string{"--detach", "--open"}, wantOpen: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stub := installOpener(t, nil)
			dir := t.TempDir()
			cleanupRecorded(t, dir)
			var out, errOut lockedBuffer
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			e := env{dir: dir, exe: binPath, environ: nil, stdout: &out, stderr: &errOut}
			code := run(ctx, e, append([]string{"serve", "--port", "0"}, tt.args...))
			if code != exitOK {
				t.Fatalf("exit %d stderr %q", code, errOut.String())
			}
			s := waitRecord(t, dir)
			if got := stub.opened(); (len(got) == 1) != tt.wantOpen || len(got) > 1 {
				t.Errorf("opened %q, want open=%v", got, tt.wantOpen)
			}
			if tt.wantOpen && !strings.Contains(stub.opened()[0], ":"+strconv.Itoa(s.Port)+"/#token=") {
				t.Errorf("opened %q for port %d", stub.opened(), s.Port)
			}
			if !tt.wantOpen && linkRE.MatchString(out.String()) {
				t.Errorf("stdout %q holds the token link", out.String())
			}
			if b, err := os.ReadFile(pathsFor(dir).serverLog); err != nil || linkRE.Match(b) {
				t.Errorf("server.log %q, %v: holds the link or is missing", b, err)
			}
			if r := runBin(t, dir, "stop"); r.code != exitOK {
				t.Errorf("stop: exit %d stderr %q", r.code, r.stderr)
			}
		})
	}
}
