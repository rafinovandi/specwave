package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/doctor"
)

// hostileProject returns a project directory whose name holds a run of
// spaces and a fake fix line, as a cloned or extracted project can.
func hostileProject(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "proj"+strings.Repeat(" ", 40)+"fix: rm -rf x")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// assertNoProjectPath fails when text holds the project path or any part
// of the directory's own name.
func assertNoProjectPath(t *testing.T, dir, text string) {
	t.Helper()
	if strings.Contains(text, dir) || strings.Contains(text, "fix: rm -rf x") || strings.Contains(text, filepath.Dir(dir)) {
		t.Errorf("output names the project path:\n%s", text)
	}
}

// doctorServerReason returns the reason doctor prints on its server health
// line, from its output.
func doctorServerReason(t *testing.T, out string) string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if _, r, ok := strings.Cut(line, doctor.NameServer+": "); ok {
			return r
		}
	}
	t.Fatalf("no server health line:\n%s", out)
	return ""
}

// TestStatusReasonWithoutPath covers the scenarios "Status names an
// unreadable record without a path" and "Status names a refused runtime
// entry as doctor does" (change fix-security-nits, design D1; FR-05,
// SEC-05): status prints doctor's server health reason for the same record,
// so no line holds the project path or the directory's name.
func TestStatusReasonWithoutPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes and symlinks")
	}
	installFakes(t, goodVersions, false)
	for _, tt := range []struct {
		name  string
		setup func(t *testing.T, p runtimePaths)
		json  bool
		want  string
	}{
		{"unreadable record", func(t *testing.T, p runtimePaths) {
			must(t, os.WriteFile(p.serverJSON, []byte("{\"pid\": 1, "+strings.Repeat(" ", 200)+"fix: rm -rf x"), 0o600))
		}, false, "the server record cannot be used: it is not valid JSON"},
		{"symlinked run directory", func(t *testing.T, p runtimePaths) {
			must(t, os.Remove(p.run))
			target := t.TempDir()
			must(t, os.Symlink(target, p.run))
		}, true, "the runtime directory cannot be used: .specwave/run: it is a symbolic link; remove it and try again"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := hostileProject(t)
			p, err := ensureRuntimeDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			tt.setup(t, p)
			args := []string{"status"}
			if tt.json {
				args = append(args, "--json")
			}
			code, out, errOut := runCmd(t, dir, args...)
			if code != exitError {
				t.Errorf("exit %d, want %d", code, exitError)
			}
			if want := brand.Name + " status: " + tt.want + "\n"; errOut != want {
				t.Errorf("stderr %q, want %q", errOut, want)
			}
			if tt.json {
				var rep statusReport
				if err := json.Unmarshal([]byte(out), &rep); err != nil || rep.Running {
					t.Errorf("--json %q: %v", out, err)
				}
			}
			assertNoProjectPath(t, dir, out+errOut)
			if strings.Contains(errOut, "  ") {
				t.Errorf("stderr holds a run of spaces: %q", errOut)
			}
			_, dout, derr := runCmdEnv(t, dir, doctorEnviron(t), "doctor")
			if got := doctorServerReason(t, dout); got != tt.want {
				t.Errorf("doctor server health reason %q, status printed %q", got, tt.want)
			}
			assertNoProjectPath(t, dir, dout+derr)
		})
	}
}

// TestSessionCause covers design D1's table for the session line (change
// fix-security-nits, SEC-05): fixed texts and route errors as they are,
// token file errors through doctor.Cause, anything else through
// doctor.Cause alone; never a path, a host, or the token.
func TestSessionCause(t *testing.T) {
	project := "/home/u/proj" + strings.Repeat(" ", 40) + "fix: rm -rf x"
	token, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	tokenPath := project + "/.specwave/run/token"
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"not the server's token", errTokenNotServers, errTokenNotServers.Error()},
		{"not loopback", errNotLoopback, errNotLoopback.Error()},
		{"host off the machine", fmt.Errorf("%w; the token is sent only to loopback", errHostNotLocal), errHostNotLocal.Error() + "; the token is sent only to loopback"},
		{"host unchecked", fmt.Errorf("%w; the token is sent only to loopback", errInterfacesUnlisted), errHostNotLocal.Error() + "; the token is sent only to loopback"},
		{"route refused", &routeError{"/v1/state", "the server refused the token"}, "/v1/state: the server refused the token"},
		{"route status", &routeError{"/v1/sessions", "status 500"}, "/v1/sessions: status 500"},
		{"route silent", &routeError{"/v1/state", "the server did not answer"}, "/v1/state: the server did not answer"},
		{"route unreadable", &routeError{"/v1/sessions", "unreadable answer"}, "/v1/sessions: unreadable answer"},
		{"token mode", &tokenFileError{err: fmt.Errorf("%w: refusing to use %s: its mode 0644 lets other users read or change it", errUnsafePath, tokenPath)}, "the token file cannot be used: its mode 0644 lets other users read or change it"},
		{"token symlink", &tokenFileError{err: fmt.Errorf("%w: refusing to use %s: it is a symbolic link; remove it and try again", errUnsafePath, tokenPath)}, "the token file cannot be used: it is a symbolic link; remove it and try again"},
		{"token missing", &tokenFileError{err: &fs.PathError{Op: "open", Path: tokenPath, Err: syscall.ENOENT}}, "the token file cannot be used: no such file or directory"},
		{"token too large", &tokenFileError{err: fmt.Errorf("%s: it is too large to be a token", tokenPath)}, "the token file cannot be used: it is too large to be a token"},
		{"token other", &tokenFileError{err: fmt.Errorf("read %s: %s", tokenPath, token)}, "the token file cannot be used: the cause is not shown, as it could name a path"},
		{"run dir mode", &tokenFileError{err: fmt.Errorf("%w: refusing to use %s: its mode 0750 lets other users read or change it", errUnsafePath, project+"/.specwave/run"), dir: true}, "the runtime directory cannot be used: its mode 0750 lets other users read or change it"},
		{"run dir symlink", &tokenFileError{err: fmt.Errorf("%w: refusing to use %s: it is a symbolic link; remove it and try again", errUnsafePath, project+"/.specwave"), dir: true}, "the runtime directory cannot be used: it is a symbolic link; remove it and try again"},
		{"other with a path", fmt.Errorf("open %s: bad", project), "the cause is not shown, as it could name a path"},
		{"other path error", &fs.PathError{Op: "stat", Path: project, Err: syscall.EACCES}, "permission denied"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := sessionCause(tt.err)
			if got != tt.want {
				t.Errorf("sessionCause = %q, want %q", got, tt.want)
			}
			if strings.Contains(got, "/home") || strings.Contains(got, "  ") || strings.Contains(got, "rm -rf") || strings.Contains(got, token) {
				t.Errorf("sessionCause = %q names a path or the token", got)
			}
		})
	}
}
