package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// statusJSON runs `status --json` and decodes it.
func statusJSON(t *testing.T, dir string) (statusReport, string) {
	t.Helper()
	code, out, errOut := runCmd(t, dir, "status", "--json")
	if code != exitOK {
		t.Fatalf("status --json: exit %d, stderr %q", code, errOut)
	}
	var rep statusReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("status --json %q: %v", out, err)
	}
	return rep, out + errOut
}

// TestStatusSessionAndChanges covers the spec scenario "Server running"
// with an active session: hooks POSTed to an in-process server give a
// session and a change, which status reads from the token-gated
// /v1/state and /v1/sessions with the token from run/token (user decision
// 2026-12-01, option C; TRD §7.1, FR-90). No output carries the token
// (SEC-02).
func TestStatusSessionAndChanges(t *testing.T) {
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	token, err := readTokenFile(pathsFor(dir).token)
	if err != nil {
		t.Fatal(err)
	}
	fx := loadHookFixtures(t)
	edit := func(name string, change func(m map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal(fx[name], &m); err != nil {
			t.Fatal(err)
		}
		m["session_id"] = fixtureSession
		change(m)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	send := func(b []byte) {
		t.Helper()
		if code, body := postHook(t, s.Port, b); code != 200 || body != "{}" {
			t.Fatalf("hook answered %d %q", code, body)
		}
	}
	send(edit("session-start.json", func(m map[string]any) { m["cwd"] = dir }))
	waitFor(t, 5*time.Second, "the session in status", func() bool {
		rep, _ := statusJSON(t, dir)
		return rep.Session != nil && rep.Session.ID == fixtureSession
	})
	// Skill discovery runs at session.start in its own goroutine.
	time.Sleep(500 * time.Millisecond)
	send(edit("user-prompt-expansion.json", func(m map[string]any) {
		m["command_name"], m["command_args"] = "openspec-apply-change", "add-auth"
	}))
	var rep statusReport
	var all string
	waitFor(t, 10*time.Second, "change add-auth in status", func() bool {
		rep, all = statusJSON(t, dir)
		for _, c := range rep.Changes {
			if c.ID == "add-auth" && c.Stage == "apply" {
				return true
			}
		}
		return false
	})
	if rep.Session == nil || rep.Session.ID != fixtureSession {
		t.Fatalf("session %+v", rep.Session)
	}
	logged := len(readLogAll(t, filepath.Join(dir, brand.DirName), fixtureSession))
	if rep.Session.Events < 3 || rep.Session.Events > logged {
		t.Errorf("events %d, want 3..%d (the log)", rep.Session.Events, logged)
	}
	var change statusChange
	for _, c := range rep.Changes {
		if c.ID == "add-auth" {
			change = c
		}
	}
	if change.Status != "running" {
		t.Errorf("add-auth %+v, want apply running", change)
	}

	code, out, errOut := runCmd(t, dir, "status")
	if code != exitOK {
		t.Fatalf("status: exit %d %q", code, errOut)
	}
	for _, want := range []string{"session:   " + fixtureSession + " (", "    add-auth  apply (running)\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out+errOut+all, token) {
		t.Error("status output contains the token")
	}
}

// TestStatusTokenRefused: a token file that is not this server's, not
// private, or missing, or a run directory open to others, is never used
// (SEC-02, SEC-05). Status still reports the server and exits 0, with the
// session unknown and never the token.
func TestStatusTokenRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix modes and symlinks")
	}
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	waitRecord(t, dir)
	p := pathsFor(dir)
	token, err := readTokenFile(p.token)
	if err != nil {
		t.Fatal(err)
	}
	other, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		_ = os.Remove(p.token)
		if err := writeTokenFile(p.token, token); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T)
		want  string
	}{
		// The session line holds a fixed cause, never a path (change
		// fix-security-nits, design D1; scenario "Status names a token
		// file it cannot use without a path").
		{"another token", func(t *testing.T) { must(t, writeTokenFile(p.token, other)) }, errTokenNotServers.Error()},
		{"group readable", func(t *testing.T) { must(t, os.Chmod(p.token, 0o640)) }, "the token file cannot be used: its mode 0640 lets other users read or change it"},
		{"world readable", func(t *testing.T) { must(t, os.Chmod(p.token, 0o644)) }, "the token file cannot be used: its mode 0644 lets other users read or change it"},
		{"missing", func(t *testing.T) { must(t, os.Remove(p.token)) }, "the token file cannot be used: no such file or directory"},
		{"too large", func(t *testing.T) {
			must(t, os.Remove(p.token))
			must(t, os.WriteFile(p.token, []byte(strings.Repeat("x", maxTokenFile+1)), 0o600))
		}, "the token file cannot be used: it is too large to be a token"},
		{"run dir open to group", func(t *testing.T) {
			must(t, os.Chmod(p.run, 0o750))
			t.Cleanup(func() { _ = os.Chmod(p.run, 0o700) })
		}, "the runtime directory cannot be used: its mode 0750 lets other users read or change it"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer restore()
			tc.setup(t)
			code, out, errOut := runCmd(t, dir, "status")
			if code != exitOK || !strings.Contains(out, "running") || !strings.Contains(out, "\n  session:   unknown: "+tc.want+"\n") {
				t.Errorf("exit %d, want session line %q, stdout:\n%s", code, tc.want, out)
			}
			if strings.Contains(out+errOut, dir) || strings.Contains(out+errOut, filepath.Base(dir)) {
				t.Errorf("output names the project path:\n%s%s", out, errOut)
			}
			rep, all := statusJSON(t, dir)
			if !rep.Running || rep.Session != nil || len(rep.Changes) != 0 {
				t.Errorf("--json %+v", rep)
			}
			for _, secret := range []string{token, other} {
				if strings.Contains(out+errOut+all, secret) {
					t.Error("output contains a token")
				}
			}
		})
	}
	// A symlinked token file makes the whole runtime tree unsafe, as for
	// serve and stop: status reports the error, exits 1, and follows nothing.
	t.Run("symlink", func(t *testing.T) {
		defer restore()
		target := filepath.Join(t.TempDir(), "t")
		must(t, os.WriteFile(target, []byte(token), 0o600))
		must(t, os.Remove(p.token))
		must(t, os.Symlink(target, p.token))
		code, out, errOut := runCmd(t, dir, "status")
		if code != exitError || !strings.Contains(errOut, "symbolic link") || strings.Contains(out+errOut, token) {
			t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
		}
	})
	// Restored: the session line is back to "none yet".
	if _, out, _ := runCmd(t, dir, "status"); !strings.Contains(out, "session:   none yet") {
		t.Errorf("after restore:\n%s", out)
	}
}

// TestStatusDetailLoopbackOnly: the token is never read for, or sent to, a
// server recorded on a non-loopback address (SEC-02).
func TestStatusDetailLoopbackOnly(t *testing.T) {
	p := pathsFor(t.TempDir())
	for _, host := range []string{"192.0.2.1", "0.0.0.0x", "example.invalid"} {
		_, _, err := fetchStatusDetail(context.Background(), p, serverInfo{Host: host, Port: 1})
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Errorf("host %q: %v", host, err)
		}
	}
}

// TestCurrentStage: a change's current stage is the furthest started stage
// in workflow order, with its status (TRD §7.1, FR-90).
func TestCurrentStage(t *testing.T) {
	for _, tc := range []struct {
		name          string
		stages        map[string]string
		stage, status string
	}{
		{"none", nil, "", ""},
		{"all queued", map[string]string{"propose": "queued", "apply": "queued"}, "", ""},
		{"furthest started", map[string]string{"propose": "done", "specs": "done", "apply": "running", "verify": "queued"}, "apply", "running"},
		{"failed wins by order", map[string]string{"apply": "done", "verify": "failed"}, "verify", "failed"},
		{"archived", map[string]string{"apply": "done", "archive": "done"}, "archive", "done"},
		{"blocked", map[string]string{"tasks": "blocked"}, "tasks", "blocked"},
		{"unknown stage ignored", map[string]string{"deploy": "running", "design": "done"}, "design", "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stage, status := currentStage(tc.stages)
			if stage != tc.stage || status != tc.status {
				t.Errorf("currentStage = %q %q, want %q %q", stage, status, tc.stage, tc.status)
			}
		})
	}
}

// TestGetAuthed: the token goes in the Authorization header only, with a
// Host the guard accepts (SEC-02, SEC-03), a redirect is not followed, and
// no error carries the token.
func TestGetAuthed(t *testing.T) {
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	var gotHost, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotAuth = r.Host, r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte(`{"session":{"id":"s"}}`))
		case "/unauth":
			w.WriteHeader(http.StatusUnauthorized)
		case "/redirect":
			http.Redirect(w, r, "http://192.0.2.1/x", http.StatusFound)
		case "/garbage":
			_, _ = w.Write([]byte(`not json`))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	var v struct {
		Session struct{ ID string } `json:"session"`
	}
	if err := getAuthed(context.Background(), srv.URL+"/ok", port, tok, &v); err != nil || v.Session.ID != "s" {
		t.Fatalf("ok: %v %+v", err, v)
	}
	if gotAuth != "Bearer "+tok || gotHost != "127.0.0.1:"+u.Port() {
		t.Errorf("request Host %q, Authorization set %v", gotHost, gotAuth != "")
	}
	for path, want := range map[string]string{"/unauth": "refused the token", "/redirect": "status 302", "/garbage": "unreadable", "/fail": "status 500"} {
		err := getAuthed(context.Background(), srv.URL+path, port, tok, &v)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), tok) {
			t.Errorf("%s: %v, want %q", path, err, want)
		}
	}
	srv.Close()
	if err := getAuthed(context.Background(), srv.URL+"/ok", port, tok, &v); err == nil || strings.Contains(err.Error(), tok) {
		t.Errorf("closed server: %v", err)
	}
}
