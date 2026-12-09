package main

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// stubOpener replaces openBrowser for one test and records every link.
type stubOpener struct {
	mu    sync.Mutex
	links []string
	err   error
}

func installOpener(t *testing.T, err error) *stubOpener {
	t.Helper()
	s := &stubOpener{err: err}
	old := openBrowser
	openBrowser = func(_ context.Context, link string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.links = append(s.links, link)
		return s.err
	}
	t.Cleanup(func() { openBrowser = old })
	return s
}

func (s *stubOpener) opened() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.links...)
}

var linkRE = regexp.MustCompile(`http://127\.0\.0\.1:(\d+)/#token=([A-Za-z0-9_-]+)`)

// Task 2.1 / spec: Per-start random token. 256 bits, base64url, fresh each call.
func TestNewToken(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		tok, err := newToken()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.RawURLEncoding.DecodeString(tok)
		if err != nil || len(raw) != 32 {
			t.Fatalf("token %q: %d bytes, %v; want 32 bytes of base64url", tok, len(raw), err)
		}
		if seen[tok] {
			t.Fatalf("token repeated: %q", tok)
		}
		seen[tok] = true
	}
}

func TestDashboardLink(t *testing.T) {
	if got, want := dashboardLink(4777, "abc_-1"), "http://127.0.0.1:4777/#token=abc_-1"; got != want {
		t.Errorf("dashboardLink = %q, want %q", got, want)
	}
}

func TestOpenerCommand(t *testing.T) {
	const link = "http://127.0.0.1:4777/#token=t"
	tests := []struct {
		goos string
		name string
		args []string
	}{
		{"darwin", "open", []string{link}},
		{"linux", "xdg-open", []string{link}},
		{"freebsd", "xdg-open", []string{link}},
		{"windows", "rundll32", []string{"url.dll,FileProtocolHandler", link}},
		{"plan9", "", nil},
	}
	for _, tt := range tests {
		name, args := openerCommand(tt.goos, link)
		if name != tt.name || strings.Join(args, "|") != strings.Join(tt.args, "|") {
			t.Errorf("%s: %q %q, want %q %q", tt.goos, name, args, tt.name, tt.args)
		}
	}
}

func TestTokenFileHelpers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	const tok = "tok-ABC_123"
	hash := hashToken(tok)

	if _, err := readTokenFile(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
	if err := removeTokenFileIf(path, hash); err != nil {
		t.Errorf("remove missing: %v", err)
	}
	if err := writeTokenFile(path, tok); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if m := fileMode0(t, path); m != fileMode {
			t.Errorf("mode %o, want %o", m, fileMode)
		}
	}
	if got, err := readTokenFile(path); err != nil || got != tok {
		t.Errorf("read = %q, %v", got, err)
	}
	if got, err := tokenForServer(path, serverInfo{TokenHash: hash}); err != nil || got != tok {
		t.Errorf("tokenForServer = %q, %v", got, err)
	}
	if _, err := tokenForServer(path, serverInfo{TokenHash: hashToken("other")}); err == nil {
		t.Error("tokenForServer accepted a token of another start")
	}
	if tokenMatches("", hash) || tokenMatches(tok, "") || !tokenMatches(tok, hash) {
		t.Error("tokenMatches")
	}

	// Another start's hash: the file stays.
	if err := removeTokenFileIf(path, hashToken("other")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("removed a token file of another start")
	}
	if err := removeTokenFileIf(path, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("token file not removed")
	}

	for name, content := range map[string]string{"empty": "  \n", "too large": strings.Repeat("x", maxTokenFile+1)} {
		if err := os.WriteFile(path, []byte(content), fileMode); err != nil {
			t.Fatal(err)
		}
		if _, err := readTokenFile(path); err == nil {
			t.Errorf("%s: want error", name)
		}
		if err := removeTokenFileIf(path, hash); err != nil {
			t.Errorf("%s: remove: %v", name, err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s: unreadable token file removed", name)
		}
	}
	if err := writeTokenFile(filepath.Join(dir, "missing", "token"), tok); err == nil {
		t.Error("write into missing dir: want error")
	}
}

// Spec: Open the dashboard, fresh foreground start.
func TestServeOpenForeground(t *testing.T) {
	op := installOpener(t, nil)
	dir := t.TempDir()
	srv := startInProcess(t, dir, "--port", "0", "--open")
	s := waitRecord(t, dir)
	tok, err := tokenForServer(pathsFor(dir).token, s)
	if err != nil {
		t.Fatal(err)
	}
	want := dashboardLink(s.Port, tok)
	waitFor(t, 5*time.Second, "dashboard link on stdout", func() bool { return strings.Contains(srv.stdout.String(), want) })
	if got := op.opened(); len(got) != 1 || got[0] != want {
		t.Errorf("opened %q, want [%q]", got, want)
	}
	m := linkRE.FindStringSubmatch(srv.stdout.String())
	if m == nil || m[2] != tok {
		t.Errorf("stdout %q has no link in the expected format", srv.stdout.String())
	}
	srv.stop(t)
	if strings.Contains(srv.stderr.String(), tok) {
		t.Errorf("server log contains the token: %s", srv.stderr.String())
	}
}

// Without --open the token is never printed.
func TestServeWithoutOpenPrintsNoToken(t *testing.T) {
	op := installOpener(t, nil)
	dir := t.TempDir()
	srv := startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	tok, err := tokenForServer(pathsFor(dir).token, s)
	if err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCmd(t, dir, "serve", "--port", "0")
	if code != exitOK {
		t.Fatalf("attach exit %d: %s", code, errOut)
	}
	srv.stop(t)
	for name, text := range map[string]string{"server stdout": srv.stdout.String(), "server log": srv.stderr.String(), "attach stdout": out, "attach stderr": errOut} {
		if strings.Contains(text, tok) || strings.Contains(text, "#token=") {
			t.Errorf("%s contains the token: %q", name, text)
		}
	}
	if len(op.opened()) != 0 {
		t.Error("browser opened without --open")
	}
}

// Spec: Attach rebuilds the link.
func TestServeOpenAttach(t *testing.T) {
	op := installOpener(t, nil)
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	tok, err := readTokenFile(pathsFor(dir).token)
	if err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runCmd(t, dir, "serve", "--open", "--port", "0")
	if code != exitOK {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	want := dashboardLink(s.Port, tok)
	if !strings.Contains(out, "already running") || !strings.Contains(out, want) {
		t.Errorf("stdout %q, want attach line and %q", out, want)
	}
	if got := op.opened(); len(got) != 1 || got[0] != want {
		t.Errorf("opened %q", got)
	}
	if got, _ := readServerInfo(pathsFor(dir).serverJSON); got != s {
		t.Errorf("a second server replaced the record: %+v", got)
	}

	// --quiet --open: only the link.
	code, out, _ = runCmd(t, dir, "serve", "--open", "--quiet", "--port", "0")
	if code != exitOK || out != brand.Name+" dashboard: "+want+"\n" {
		t.Errorf("quiet open: exit %d stdout %q", code, out)
	}
}

// Spec: Browser cannot be opened.
func TestServeOpenNoOpener(t *testing.T) {
	op := installOpener(t, errors.New("xdg-open was not found"))
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	tok, _ := readTokenFile(pathsFor(dir).token)

	code, out, errOut := runCmd(t, dir, "serve", "--open", "--port", "0")
	if code != exitOK {
		t.Fatalf("exit %d, want 0", code)
	}
	if !strings.Contains(out, dashboardLink(s.Port, tok)) {
		t.Errorf("link not printed: %q", out)
	}
	if strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "could not open the browser") {
		t.Errorf("want a one-line note, got %q", errOut)
	}
	if strings.Contains(errOut, tok) {
		t.Errorf("note contains the token: %q", errOut)
	}
	if len(op.opened()) != 1 {
		t.Error("opener not tried")
	}
}

func TestServeOpenAttachBadTokenFile(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, path string)
	}{
		{"missing", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
		{"from another start", func(t *testing.T, path string) {
			if err := writeTokenFile(path, "stale-token"); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			op := installOpener(t, nil)
			dir := t.TempDir()
			startInProcess(t, dir, "--port", "0")
			waitRecord(t, dir)
			tt.setup(t, pathsFor(dir).token)

			code, out, errOut := runCmd(t, dir, "serve", "--open", "--port", "0")
			if code != exitError {
				t.Errorf("exit %d, want %d", code, exitError)
			}
			if strings.Contains(out, "#token=") || len(op.opened()) != 0 {
				t.Errorf("printed or opened a link: %q", out)
			}
			if !strings.Contains(errOut, "cannot build the dashboard link") {
				t.Errorf("stderr %q", errOut)
			}
		})
	}
}

// Spec: Restart changes token; the token file follows the live server.
func TestServeRestartChangesToken(t *testing.T) {
	dir := t.TempDir()
	p := pathsFor(dir)
	var tokens []string
	for i := 0; i < 2; i++ {
		srv := startInProcess(t, dir, "--port", "0")
		s := waitRecord(t, dir)
		tok, err := tokenForServer(p.token, s)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, tok)
		srv.stop(t)
		if _, err := os.Stat(p.token); !os.IsNotExist(err) {
			t.Errorf("start %d: token file left after stop", i)
		}
	}
	if tokens[0] == tokens[1] {
		t.Error("two starts produced the same token")
	}
}

// A stale record's token file is removed with it; an unrelated one stays.
func TestStaleRecordRemovesItsTokenFile(t *testing.T) {
	for _, tt := range []struct {
		name     string
		fileTok  string
		wantGone bool
	}{
		{"matching", "stale", true},
		{"other start", "someone-else", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			p, err := ensureRuntimeDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := writeServerInfo(p.serverJSON, serverInfo{PID: exitedPID(t), Host: "127.0.0.1", Port: freePort(t), TokenHash: hashToken("stale")}); err != nil {
				t.Fatal(err)
			}
			if err := writeTokenFile(p.token, tt.fileTok); err != nil {
				t.Fatal(err)
			}
			if _, st := runningServer(context.Background(), p); st == recordLive {
				t.Fatal("stale record reported live")
			}
			_, err = os.Stat(p.token)
			if gone := os.IsNotExist(err); gone != tt.wantGone {
				t.Errorf("token file gone = %v, want %v", gone, tt.wantGone)
			}
		})
	}
}

func TestRealOpenerDisabledInTests(t *testing.T) {
	// TestMain installs a failing stub so no test can reach a real browser.
	if err := openBrowser(context.Background(), "http://127.0.0.1:1/#token=x"); err == nil {
		t.Fatal("openBrowser is not stubbed in tests")
	}
}

// The production opener, run against a PATH that holds only fake opener
// scripts, so no browser can be reached.
func TestRealOpenerWithFakePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake opener scripts need a POSIX shell")
	}
	name, _ := openerCommand(runtime.GOOS, "")
	if name == "" {
		t.Skip("no opener for " + runtime.GOOS)
	}
	const link = "http://127.0.0.1:1/#token=secret-token-value"
	tests := []struct {
		name    string
		script  string // "" means no opener on PATH
		wantErr string
	}{
		{name: "opener succeeds", script: "#!/bin/sh\nexit 0\n"},
		{name: "opener fails", script: "#!/bin/sh\nexit 3\n", wantErr: "exited with status 3"},
		{name: "no opener", wantErr: "was not found"},
		{name: "opener not executable", script: "-", wantErr: "could not be started"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			switch tt.script {
			case "":
			case "-":
				// Executable bit set but not a valid program: exec fails.
				if err := os.WriteFile(filepath.Join(bin, name), []byte{0, 1, 2, 3}, 0o700); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.WriteFile(filepath.Join(bin, name), []byte(tt.script), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", bin)
			err := realOpenBrowser(context.Background(), link)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if strings.Contains(err.Error(), "secret-token-value") {
				t.Errorf("error text contains the link: %v", err)
			}
		})
	}
}
