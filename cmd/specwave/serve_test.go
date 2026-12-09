package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
)

func TestParseServeFlagsDefaults(t *testing.T) {
	var stderr bytes.Buffer
	opts, values, _, ok := parseServeFlags(nil, &stderr)
	if !ok {
		t.Fatalf("defaults rejected: %s", stderr.String())
	}
	want := serveOptions{host: "127.0.0.1"} // port comes from config.Load
	if opts != want {
		t.Errorf("defaults = %+v, want %+v", opts, want)
	}
	if len(values) != 0 {
		t.Errorf("unset flags reported as config values: %+v", values)
	}
	if stderr.Len() != 0 {
		t.Errorf("unexpected output %q", stderr.String())
	}
}

func TestParseServeFlags(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		want       serveOptions
		wantValues []config.Flag
		wantOK     bool
		wantStderr string
	}{
		{name: "all flags", args: []string{"--port", "5000", "--detach", "--quiet", "--open"},
			want: serveOptions{host: "127.0.0.1", detach: true, quiet: true, open: true},
			wantValues: []config.Flag{
				{Key: config.KeyOpenBrowser, Name: "--open", Value: "true"},
				{Key: config.KeyPort, Name: "--port", Value: "5000"},
			}, wantOK: true},
		{name: "port given as its default still counts as set", args: []string{"-port=4777"},
			want:       serveOptions{host: "127.0.0.1"},
			wantValues: []config.Flag{{Key: config.KeyPort, Name: "--port", Value: "4777"}}, wantOK: true},
		{name: "explicit --open=false is a config value", args: []string{"--open=false"},
			want:       serveOptions{host: "127.0.0.1"},
			wantValues: []config.Flag{{Key: config.KeyOpenBrowser, Name: "--open", Value: "false"}}, wantOK: true},
		{name: "localhost maps to 127.0.0.1", args: []string{"--host", "localhost"},
			want: serveOptions{host: "127.0.0.1"}, wantOK: true},
		{name: "unsafe bind warns even when quiet", args: []string{"--host", "0.0.0.0", "--unsafe-bind", "--quiet"},
			want: serveOptions{host: "0.0.0.0", quiet: true, unsafeBind: true}, wantOK: true, wantStderr: "WARNING"},
		{name: "non-loopback refused", args: []string{"--host", "192.168.1.10"}, wantStderr: "--unsafe-bind"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			got, values, _, ok := parseServeFlags(tt.args, &stderr)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v (stderr %q)", ok, tt.wantOK, stderr.String())
			}
			if ok && got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if ok && !reflect.DeepEqual(values, tt.wantValues) {
				t.Errorf("config values %+v, want %+v", values, tt.wantValues)
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr %q does not contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestValidateBind(t *testing.T) {
	tests := []struct {
		host       string
		unsafe     bool
		wantIP     string
		wantWarn   bool
		wantErrSub string
	}{
		{host: "127.0.0.1", wantIP: "127.0.0.1"},
		{host: "localhost", wantIP: "127.0.0.1"},
		{host: "127.0.0.5", wantIP: "127.0.0.5"},
		{host: "::1", wantIP: "::1"},
		{host: "0.0.0.0", wantErrSub: "--unsafe-bind"},
		{host: "::", wantErrSub: "--unsafe-bind"},
		{host: "10.0.0.1", wantErrSub: "--unsafe-bind"},
		{host: "0.0.0.0", unsafe: true, wantIP: "0.0.0.0", wantWarn: true},
		{host: "127.0.0.1", unsafe: true, wantIP: "127.0.0.1"},
		{host: "my-laptop.local", wantErrSub: "not an IP address"},
		{host: "", wantErrSub: "not an IP address"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s/unsafe=%v", tt.host, tt.unsafe), func(t *testing.T) {
			ip, warn, err := validateBind(tt.host, tt.unsafe)
			if tt.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if ip != tt.wantIP || (warn != "") != tt.wantWarn {
				t.Errorf("got %q warn=%q, want %q warn=%v", ip, warn, tt.wantIP, tt.wantWarn)
			}
		})
	}
}

// TestProbeHost: a wildcard bind is dialed on loopback, and a loopback
// literal as it is; the full host rule is TestDialHost.
func TestProbeHost(t *testing.T) {
	tests := map[string]string{"": "127.0.0.1", "0.0.0.0": "127.0.0.1", "::": "::1", "127.0.0.1": "127.0.0.1", "::1": "::1"}
	for in, want := range tests {
		if got, ok := dialHost(in); !ok || got != want {
			t.Errorf("dialHost(%q) = %q %v, want %q true", in, got, ok, want)
		}
	}
}

func TestServeWritesRuntimeFile(t *testing.T) {
	const fixedToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	old := newToken
	newToken = func() (string, error) { return fixedToken, nil }
	t.Cleanup(func() { newToken = old })

	dir := t.TempDir()
	srv := startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	p := pathsFor(dir)

	raw, err := os.ReadFile(p.serverJSON)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(fixedToken)) {
		t.Fatalf("server.json contains the plaintext token: %s", raw)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"pid", "port", "token_hash", "started_at"} {
		if _, ok := fields[k]; !ok {
			t.Errorf("server.json lacks %q: %s", k, raw)
		}
	}
	if s.TokenHash != hashToken(fixedToken) || !strings.HasPrefix(s.TokenHash, "sha256:") || len(s.TokenHash) != len("sha256:")+64 {
		t.Errorf("token_hash = %q", s.TokenHash)
	}
	if s.PID != os.Getpid() || s.Host != "127.0.0.1" || s.Port == 0 || s.StartedAt.IsZero() {
		t.Errorf("unexpected record %+v", s)
	}
	if runtime.GOOS != "windows" {
		if m := fileMode0(t, p.serverJSON); m != fileMode {
			t.Errorf("server.json mode = %o, want %o", m, fileMode)
		}
		for _, d := range []string{p.root, p.run} {
			if m := fileMode0(t, d); m != dirMode {
				t.Errorf("%s mode = %o, want %o", d, m, dirMode)
			}
		}
	}
	// Task 2.2: the token file holds the token, mode 0600.
	tok, err := os.ReadFile(p.token)
	if err != nil || string(tok) != fixedToken {
		t.Errorf("token file = %q, %v; want the token", tok, err)
	}
	if runtime.GOOS != "windows" {
		if m := fileMode0(t, p.token); m != fileMode {
			t.Errorf("token file mode = %o, want %o", m, fileMode)
		}
	}
	// No temp files left behind by the atomic writes. hash_key is the
	// content-hash key (add-hook-ingest), serve.lock the start lock
	// (start-server-on-first-prompt), both mode 0600.
	entries, _ := os.ReadDir(p.run)
	for _, ent := range entries {
		switch ent.Name() {
		case "server.json", "token", "hash_key", "serve.lock":
		default:
			t.Errorf("unexpected file %s in run/", ent.Name())
		}
	}
	if runtime.GOOS != "windows" {
		for _, f := range []string{p.hashKey, p.startLock} {
			if m := fileMode0(t, f); m != fileMode {
				t.Errorf("%s mode = %o, want %o", filepath.Base(f), m, fileMode)
			}
		}
	}

	h, err := probeHealth(context.Background(), s.Host, s.Port)
	if err != nil || h.PID != os.Getpid() || h.Version != version {
		t.Errorf("healthz = %+v, %v", h, err)
	}
	// server.json is written before the store opens; the "running at" line
	// follows the store, so wait for it rather than read stdout at once.
	waitFor(t, 5*time.Second, "the running-at line", func() bool {
		return strings.Contains(srv.stdout.String(), s.url())
	})
	if out := srv.stdout.String(); !strings.Contains(out, s.url()) || strings.Contains(out, fixedToken) {
		t.Errorf("stdout = %q", out)
	}
	if strings.Contains(srv.stderr.String(), fixedToken) {
		t.Error("token was logged")
	}

	if code := srv.stop(t); code != exitOK {
		t.Errorf("exit = %d", code)
	}
	if _, err := os.Stat(p.serverJSON); !os.IsNotExist(err) {
		t.Errorf("server.json not removed on shutdown: %v", err)
	}
	if _, err := os.Stat(p.token); !os.IsNotExist(err) {
		t.Errorf("token file not removed on shutdown: %v", err)
	}
	if portOpen(s.Port) {
		t.Error("port still open after shutdown")
	}
}

func TestServeQuietPrintsNothing(t *testing.T) {
	dir := t.TempDir()
	srv := startInProcess(t, dir, "--port", "0", "--quiet")
	waitRecord(t, dir)
	srv.stop(t)
	if srv.stdout.String() != "" || srv.stderr.String() != "" {
		t.Errorf("quiet output: stdout %q stderr %q", srv.stdout.String(), srv.stderr.String())
	}
}

func TestServeAttachesInProcess(t *testing.T) {
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)

	code, out, errOut := runCmd(t, dir, "serve", "--port", "0")
	if code != exitOK {
		t.Fatalf("second serve exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "already running") || !strings.Contains(out, s.url()) {
		t.Errorf("stdout = %q", out)
	}
	if got, _ := readServerInfo(pathsFor(dir).serverJSON); got != s {
		t.Errorf("record changed: %+v -> %+v", s, got)
	}
}

// exitedPID returns the pid of a process that has already exited.
func exitedPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

func TestServeReplacesStaleFile(t *testing.T) {
	tests := []struct {
		name   string
		record func(t *testing.T) []byte
	}{
		{"dead pid", func(t *testing.T) []byte {
			b, _ := json.Marshal(serverInfo{PID: exitedPID(t), Host: "127.0.0.1", Port: freePort(t)})
			return b
		}},
		{"live pid but nothing answers", func(t *testing.T) []byte {
			b, _ := json.Marshal(serverInfo{PID: os.Getpid(), Host: "127.0.0.1", Port: freePort(t)})
			return b
		}},
		{"corrupt file", func(*testing.T) []byte { return []byte("{not json") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			p, err := ensureRuntimeDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p.serverJSON, tt.record(t), fileMode); err != nil {
				t.Fatal(err)
			}
			srv := startInProcess(t, dir, "--port", "0")
			s := waitRecord(t, dir)
			if s.PID != os.Getpid() {
				t.Errorf("record not replaced: %+v", s)
			}
			if strings.Contains(srv.stdout.String(), "already running") {
				t.Error("attached to a stale record")
			}
		})
	}
}

func TestServePortConflict(t *testing.T) {
	t.Run("plain listener, owner lookup", func(t *testing.T) {
		_, port := holdPort(t)
		dir := t.TempDir()
		owner, found := lookupOwner(context.Background(), port)
		code, _, errOut := runCmd(t, dir, "serve", "--port", strconv.Itoa(port))
		if code != exitError {
			t.Errorf("exit = %d, want %d", code, exitError)
		}
		if !strings.Contains(errOut, fmt.Sprintf("port %d", port)) || !strings.Contains(errOut, "in use") {
			t.Errorf("stderr = %q", errOut)
		}
		if found && !strings.Contains(errOut, "in use by "+owner.String()) {
			t.Errorf("owner %s not named: %q", owner, errOut)
		}
		if !found {
			t.Logf("OS did not report the owner; generic message: %q", errOut)
		}
		if _, err := os.Stat(pathsFor(dir).serverJSON); !os.IsNotExist(err) {
			t.Error("server.json written despite the conflict")
		}
	})
	t.Run("owner unknown", func(t *testing.T) {
		old := lookupOwner
		lookupOwner = func(context.Context, int) (portOwner, bool) { return portOwner{}, false }
		t.Cleanup(func() { lookupOwner = old })
		_, port := holdPort(t)
		code, _, errOut := runCmd(t, t.TempDir(), "serve", "--port", strconv.Itoa(port))
		want := fmt.Sprintf("port %d on 127.0.0.1 is in use. Stop the process holding it", port)
		if code != exitError || !strings.Contains(errOut, want) {
			t.Errorf("exit %d stderr %q", code, errOut)
		}
	})
	t.Run("owner named", func(t *testing.T) {
		old := lookupOwner
		lookupOwner = func(context.Context, int) (portOwner, bool) { return portOwner{PID: 31337, Name: "nginx"}, true }
		t.Cleanup(func() { lookupOwner = old })
		_, port := holdPort(t)
		code, _, errOut := runCmd(t, t.TempDir(), "serve", "--port", strconv.Itoa(port))
		want := fmt.Sprintf("port %d on 127.0.0.1 is in use by nginx (pid 31337)", port)
		if code != exitError || !strings.Contains(errOut, want) {
			t.Errorf("exit %d stderr %q", code, errOut)
		}
	})
	t.Run("another project's server", func(t *testing.T) {
		ln, port := holdPort(t)
		fake := &http.Server{Handler: api.NewHandler(api.Options{Version: "0.0.1", PID: 31337, Port: port}), ReadHeaderTimeout: time.Second}
		go func() { _ = fake.Serve(ln) }()
		t.Cleanup(func() { _ = fake.Close() })

		code, _, errOut := runCmd(t, t.TempDir(), "serve", "--port", strconv.Itoa(port))
		if code != exitError || !strings.Contains(errOut, "another "+brand.Name+" server (pid 31337") {
			t.Errorf("exit %d stderr %q", code, errOut)
		}
	})
	t.Run("this project's server won a concurrent start", func(t *testing.T) {
		ln, port := holdPort(t)
		fake := &http.Server{Handler: api.NewHandler(api.Options{Version: version, PID: os.Getpid(), Port: port}), ReadHeaderTimeout: time.Second}
		go func() { _ = fake.Serve(ln) }()
		t.Cleanup(func() { _ = fake.Close() })

		dir := t.TempDir()
		p, err := ensureRuntimeDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		// The winner writes its record shortly after the loser's listen fails.
		go func() {
			time.Sleep(50 * time.Millisecond)
			_ = writeServerInfo(p.serverJSON, serverInfo{PID: os.Getpid(), Host: "127.0.0.1", Port: port})
		}()
		opts := serveOptions{host: "127.0.0.1", port: port}
		var out, errOut lockedBuffer
		code := reportConflict(context.Background(), env{dir: dir, stdout: &out, stderr: &errOut}, p, opts)
		if code != exitOK || !strings.Contains(out.String(), "already running") {
			t.Errorf("exit %d stdout %q stderr %q", code, out.String(), errOut.String())
		}
	})
}

func TestServeRuntimeDirError(t *testing.T) {
	dir := t.TempDir()
	// A regular file where .specwave/ should be.
	if err := os.WriteFile(filepath.Join(dir, brand.DirName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCmd(t, dir, "serve", "--port", "0")
	if code != exitError || errOut == "" {
		t.Errorf("exit %d stderr %q", code, errOut)
	}
}

func TestServerInfoHelpers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.json")
	if err := removeServerInfoIf(path, 1); err != nil {
		t.Errorf("missing file: %v", err)
	}
	s := serverInfo{PID: 10, Host: "127.0.0.1", Port: 5, TokenHash: hashToken("x"), StartedAt: time.Unix(0, 0).UTC()}
	if err := writeServerInfo(path, s); err != nil {
		t.Fatal(err)
	}
	if err := removeServerInfoIf(path, 11); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("removed a record that names another pid")
	}
	if err := removeServerInfoIf(path, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("record not removed")
	}
	if err := writeServerInfo(filepath.Join(dir, "missing", "server.json"), s); err == nil {
		t.Error("write into missing dir: want error")
	}
	if got := (serverInfo{Host: "::", Port: 80}).url(); got != "http://[::1]:80/" {
		t.Errorf("url = %q", got)
	}
	if liveServer(context.Background(), serverInfo{}) {
		t.Error("zero record reported live")
	}
}

func TestProbeHealthRejects(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"non-200", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }},
		{"not JSON", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hello")) }},
		{"ok false", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":false,"pid":1}`)) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ln, port := holdPort(t)
			srv := &http.Server{Handler: tt.handler, ReadHeaderTimeout: time.Second}
			go func() { _ = srv.Serve(ln) }()
			t.Cleanup(func() { _ = srv.Close() })
			if _, err := probeHealth(context.Background(), "127.0.0.1", port); err == nil {
				t.Error("want error")
			}
		})
	}
}

func TestLogTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.log")
	if logTail(path, 0) != "" {
		t.Error("missing file: want empty")
	}
	old := strings.Repeat("o", 10)
	fresh := strings.Repeat("n", 5000)
	if err := os.WriteFile(path, []byte(old+fresh), 0o600); err != nil {
		t.Fatal(err)
	}
	got := logTail(path, int64(len(old)))
	if len(got) != 4096 || strings.Contains(got, "o") {
		t.Errorf("tail len %d", len(got))
	}
	if got := logTail(path, int64(len(old)+len(fresh)-3)); got != "nnn" {
		t.Errorf("tail = %q", got)
	}
}

// Sanity: a non-loopback dial on the in-process default bind is refused.
func TestServeListensOnLoopbackOnly(t *testing.T) {
	ip := nonLoopbackIPv4(t)
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	if s.Host != "127.0.0.1" {
		t.Fatalf("bound host %q", s.Host)
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.Itoa(s.Port)), 300*time.Millisecond)
	if err == nil {
		_ = c.Close()
		t.Errorf("server reachable on %s:%d; want loopback only", ip, s.Port)
	}
}

func nonLoopbackIPv4(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	t.Skip("no non-loopback IPv4 interface")
	return ""
}

// The guard accepts only 127.0.0.1:<port> and localhost:<port> as Host, so
// probes of a server bound to another loopback address must still pass it.
func TestServeOtherLoopbackStillProbed(t *testing.T) {
	ln, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback:", err)
	}
	_ = ln.Close()
	dir := t.TempDir()
	startInProcess(t, dir, "--host", "::1", "--port", "0")
	s := waitRecord(t, dir) // fails unless /healthz passes the Host check
	if s.Host != "::1" {
		t.Errorf("host %q", s.Host)
	}
	code, out, _ := runCmd(t, dir, "serve", "--host", "::1", "--port", "0")
	if code != exitOK || !strings.Contains(out, "already running") {
		t.Errorf("attach: exit %d stdout %q", code, out)
	}
}

// Stage 5: a slow or stalled request body cannot hold a connection open
// for ever; the approval hold is on the write side and has no write
// timeout.
func TestHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer(http.NotFoundHandler(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if srv.ReadHeaderTimeout != 5*time.Second || srv.ReadTimeout != 10*time.Second || srv.IdleTimeout != 60*time.Second {
		t.Errorf("timeouts: header %s, read %s, idle %s", srv.ReadHeaderTimeout, srv.ReadTimeout, srv.IdleTimeout)
	}
	if srv.WriteTimeout != 0 {
		t.Errorf("WriteTimeout %s would cut the approval hold", srv.WriteTimeout)
	}
}
