package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/doctor"
)

// fakeInterfaces makes interfaceAddrs list the given CIDRs (as *net.IPNet)
// or bare addresses (as *net.IPAddr) for this test, so no test depends on
// the test host's network.
func fakeInterfaces(t *testing.T, cidrs ...string) {
	t.Helper()
	var addrs []net.Addr
	for _, c := range cidrs {
		if !strings.Contains(c, "/") {
			addrs = append(addrs, &net.IPAddr{IP: net.ParseIP(c)})
			continue
		}
		ip, n, err := net.ParseCIDR(c)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		addrs = append(addrs, n)
	}
	old := interfaceAddrs
	interfaceAddrs = func() ([]net.Addr, error) { return addrs, nil }
	t.Cleanup(func() { interfaceAddrs = old })
}

// dialRecorder replaces probeDial for one test: it records the address of
// every probe dial and lets through only a loopback IP literal, so a test
// both sees every dial and can never send a packet off the machine.
type dialRecorder struct {
	mu    sync.Mutex
	addrs []string
}

func recordDials(t *testing.T, mapAddr func(string) string) *dialRecorder {
	t.Helper()
	r := &dialRecorder{}
	next := probeDial
	probeDial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		r.mu.Lock()
		r.addrs = append(r.addrs, addr)
		r.mu.Unlock()
		if mapAddr != nil {
			addr = mapAddr(addr)
		}
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			return nil, errors.New("test recorder: refused a dial off loopback")
		}
		return next(ctx, network, addr)
	}
	t.Cleanup(func() { probeDial = next })
	return r
}

func (r *dialRecorder) seen() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.addrs...)
}

// assertLiteralDials fails when any recorded dial named a host that is not
// an IP literal (a name would be resolved first) or named want.
func (r *dialRecorder) assertLiteralDials(t *testing.T, refused string) {
	t.Helper()
	for _, a := range r.seen() {
		host, _, err := net.SplitHostPort(a)
		if err != nil || net.ParseIP(host) == nil {
			t.Errorf("probe dialed %q, not an IP literal", a)
		}
		if refused != "" && strings.Contains(a, refused) {
			t.Errorf("probe dialed %q for the refused host %q", a, refused)
		}
	}
}

// TestDialHost covers the recorded host rule (design D2, ADR-073; NFR-10,
// SEC-01) against a faked interface list.
func TestDialHost(t *testing.T) {
	fakeInterfaces(t, "127.0.0.1/8", "::1/128", "192.0.2.10/24", "fe80::1/64", "169.254.169.254/16", "2001:db8::5")
	for _, tt := range []struct {
		host string
		want string // "" = refused
	}{
		{"", "127.0.0.1"},
		{"0.0.0.0", "127.0.0.1"},
		{"::ffff:0.0.0.0", "127.0.0.1"},
		{"::", "::1"},
		{"localhost", "127.0.0.1"},
		{"127.0.0.1", "127.0.0.1"},
		{"127.1.2.3", "127.1.2.3"},
		{"::1", "::1"},
		{"::ffff:127.0.0.1", "127.0.0.1"},
		{"0:0:0:0:0:0:0:1", "::1"},
		{"192.0.2.10", "192.0.2.10"},
		{"::ffff:192.0.2.10", "192.0.2.10"},
		{"2001:db8::5", "2001:db8::5"},
		{"2001:0db8:0:0:0:0:0:5", "2001:db8::5"},
		{"2001:db8::6", ""},
		{"example.com", ""},
		{"127.0.0.1.nip.io", ""},
		{"LOCALHOST", ""},
		{"localhost.", ""},
		{"10.0.0.1", ""},
		{"::ffff:10.0.0.1", ""},
		{"[::ffff:10.0.0.1]", ""},
		{"169.254.169.254", ""}, // link-local, refused even when listed
		{"fe80::1", ""},
		{"fe80::1%lo0", ""},
		{"0x7f.1", ""},
		{"0177.0.0.1", ""},
		{"2130706433", ""},
		{" 127.0.0.1", ""},
		{"127.0.0.1:80", ""},
		{"[::1]", ""},
		{"192.0.2.11", ""},
		{"224.0.0.1", ""},
		{"ff02::1", ""},
	} {
		t.Run(strconv.Quote(tt.host), func(t *testing.T) {
			got, ok := dialHost(tt.host)
			if ok != (tt.want != "") || got != tt.want {
				t.Errorf("dialHost(%q) = %q %v, want %q", tt.host, got, ok, tt.want)
			}
			if (serverInfo{Host: tt.host}).hostLocal() != (tt.want != "") {
				t.Errorf("hostLocal disagrees for %q", tt.host)
			}
		})
	}

	// A failed interface list accepts nothing beyond loopback and the
	// wildcard.
	old := interfaceAddrs
	interfaceAddrs = func() ([]net.Addr, error) { return nil, errors.New("no list") }
	defer func() { interfaceAddrs = old }()
	for host, want := range map[string]string{"": "127.0.0.1", "::": "::1", "localhost": "127.0.0.1", "127.0.0.2": "127.0.0.2", "::1": "::1", "192.0.2.10": ""} {
		if got, ok := dialHost(host); got != want || ok != (want != "") {
			t.Errorf("interface list failed: dialHost(%q) = %q %v, want %q", host, got, ok, want)
		}
	}
}

// errTestNoConnect is the guard dialer's refusal: the connect never runs.
var errTestNoConnect = errors.New("test guard: refused a connect off loopback")

// guardedDialer is the probe dialer's connect-time check, refuseOffMachine,
// followed by a test guard that records every address the check let
// through and refuses each one that is not a loopback literal. Both run in
// the dialer's Control, after resolution and before connect, so a test
// that dials another machine's address through it never connects there,
// even if refuseOffMachine stopped refusing: the guard would see the
// address and refuse it instead.
func guardedDialer() (*net.Dialer, *dialRecorder) {
	r := &dialRecorder{}
	return &net.Dialer{Control: func(network, address string, c syscall.RawConn) error {
		if err := refuseOffMachine(network, address, c); err != nil {
			return err
		}
		r.mu.Lock()
		r.addrs = append(r.addrs, address)
		r.mu.Unlock()
		host, _, err := net.SplitHostPort(address)
		if ip := net.ParseIP(host); err != nil || ip == nil || !ip.IsLoopback() {
			return errTestNoConnect
		}
		return nil
	}}, r
}

// TestProbeDialRefusesOffMachine covers the connect-time check (design D3):
// the probe dialer's Control refuses another machine's address before
// connect, so nothing is sent, and still connects to loopback. No dial in
// this test can connect off the machine (security gate F4): another
// machine's address goes only through guardedDialer, and the production
// probeDial gets only addresses that stay on this machine whatever its
// Control does.
func TestProbeDialRefusesOffMachine(t *testing.T) {
	fakeInterfaces(t, "127.0.0.1/8", "::1/128", "192.0.2.10/24")
	d, guard := guardedDialer()
	for _, addr := range []string{"10.0.0.1:9", "169.254.169.254:80", "[::ffff:10.0.0.1]:9"} {
		c, err := d.DialContext(context.Background(), "tcp", addr)
		if err == nil {
			_ = c.Close()
			t.Fatalf("dial %s connected", addr)
		}
		if !errors.Is(err, errHostNotLocal) {
			t.Errorf("dial %s: %v, want errHostNotLocal from refuseOffMachine", addr, err)
		}
	}
	// refuseOffMachine refused every one of them itself: the guard, which
	// runs only after it accepts an address, saw none.
	if got := guard.seen(); len(got) != 0 {
		t.Errorf("refuseOffMachine let through %v", got)
	}
	// An address of this machine passes refuseOffMachine; the guard then
	// refuses the faked one, so its connect never runs either.
	if _, err := d.DialContext(context.Background(), "tcp", "192.0.2.10:9"); !errors.Is(err, errTestNoConnect) {
		t.Errorf("dial of this machine's address: %v, want the guard's refusal", err)
	}
	if got := guard.seen(); len(got) != 1 || got[0] != "192.0.2.10:9" {
		t.Errorf("guard saw %v, want only 192.0.2.10:9", got)
	}

	// The production probeDial carries the check: the wildcard is not a
	// remote address it accepts, and without the check a connect to it
	// would only reach this machine (a closed port), never the network.
	closed := strconv.Itoa(freePort(t))
	for _, addr := range []string{net.JoinHostPort("0.0.0.0", closed), net.JoinHostPort("::", closed)} {
		c, err := probeDial(context.Background(), "tcp", addr)
		if err == nil {
			_ = c.Close()
			t.Fatalf("probeDial %s connected", addr)
		}
		if !errors.Is(err, errHostNotLocal) {
			t.Errorf("probeDial %s: %v, want errHostNotLocal from its Control", addr, err)
		}
	}

	// Control itself, for the forms a resolver or a caller could hand it.
	for addr, wantOK := range map[string]bool{
		"127.0.0.1:1": true, "[::1]:1": true, "192.0.2.10:80": true,
		"10.0.0.1:1": false, "[fe80::1]:80": false, "[fe80::1%lo0]:80": false, "no-port": false, "example.com:80": false,
		"0.0.0.0:80": false, "[::]:80": false,
	} {
		if err := refuseOffMachine("tcp", addr, nil); (err == nil) != wantOK {
			t.Errorf("refuseOffMachine(%q) = %v, want ok %v", addr, err, wantOK)
		}
	}
	ln, port := holdPort(t)
	go func() {
		if c, err := ln.Accept(); err == nil {
			_ = c.Close()
		}
	}()
	c, err := probeDial(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("loopback dial: %v", err)
	}
	_ = c.Close()
}

// TestProbeHealthRefusedHost: probeHealth and url never dial or print a
// refused host.
func TestProbeHealthRefusedHost(t *testing.T) {
	fakeInterfaces(t, "127.0.0.1/8", "::1/128")
	rec := recordDials(t, nil)
	for _, host := range []string{"example.com", "10.0.0.1", "169.254.169.254", "0x7f.1"} {
		if _, err := probeHealth(context.Background(), host, 9); !errors.Is(err, errHostNotLocal) {
			t.Errorf("probeHealth(%q) = %v, want errHostNotLocal", host, err)
		}
		if u := (serverInfo{Host: host, Port: 9}).url(); u != "" {
			t.Errorf("url for %q = %q, want empty", host, u)
		}
		if liveServer(context.Background(), serverInfo{PID: os.Getpid(), Host: host, Port: 9}) {
			t.Errorf("liveServer true for %q", host)
		}
	}
	if got := rec.seen(); len(got) != 0 {
		t.Errorf("dials for refused hosts: %v", got)
	}
}

// TestStatusDetailRefusedHost pins fetchStatusDetail's own refusal of a
// host that dialHost refuses (stage 3 note N2): it returns errHostNotLocal
// and its error never names the host, even with a token file that matches.
func TestStatusDetailRefusedHost(t *testing.T) {
	fakeInterfaces(t, "127.0.0.1/8", "::1/128")
	for _, host := range offMachineHosts {
		p := writeRecord(t, t.TempDir(), serverInfo{PID: os.Getpid(), Host: host, Port: 9})
		s, err := readServerInfo(p.serverJSON)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = fetchStatusDetail(context.Background(), p, s)
		if !errors.Is(err, errHostNotLocal) {
			t.Errorf("host %q: %v, want errHostNotLocal", host, err)
		}
		if err != nil && hostShown(err.Error(), host) {
			t.Errorf("host %q: the error names the host: %v", host, err)
		}
	}
}

// offMachineHosts is the spec scenario list of hosts that are not an
// address of this machine (with the faked interface list).
var offMachineHosts = []string{"example.com", "127.0.0.1.nip.io", "10.0.0.1", "169.254.169.254", "[::ffff:10.0.0.1]", "0x7f.1"}

// writeRecord writes a private server.json and the token file it names.
func writeRecord(t *testing.T, dir string, s serverInfo) runtimePaths {
	t.Helper()
	p, err := ensureRuntimeDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	s.TokenHash = hashToken(tok)
	if err := writeServerInfo(p.serverJSON, s); err != nil {
		t.Fatal(err)
	}
	if err := writeTokenFile(p.token, tok); err != nil {
		t.Fatal(err)
	}
	return p
}

// hostShown reports whether text names host (for a name, its last label
// pair is enough: "nip.io", "example.com").
func hostShown(text, host string) bool {
	h := strings.Trim(host, "[]")
	if strings.Contains(text, h) {
		return true
	}
	return strings.HasSuffix(host, ".nip.io") && strings.Contains(text, "nip.io")
}

// TestRecordHostOffMachine covers the spec scenarios "Recorded host on
// another machine is never contacted", "Stop with a record that names
// another machine", "Doctor refuses a record naming another machine", and
// "Doctor refuses a host name without resolving it" (NFR-10, SEC-01,
// FR-05): status, doctor, stop, and runningServer never dial or print the
// host, the probe dialer sees no call at all, and probeHealth is never
// called, so there is nothing to retry (counted, not timed).
func TestRecordHostOffMachine(t *testing.T) {
	fakeInterfaces(t, "127.0.0.1/8", "::1/128")
	installFakes(t, goodVersions, false)
	for i, host := range offMachineHosts {
		// The subtest name, and so its temporary directory, which stderr
		// names, never holds the host.
		t.Run(fmt.Sprintf("host%d", i), func(t *testing.T) {
			rec := recordDials(t, nil)
			// noProbe fails when a step made a probe dial, or called
			// probeHealth at all since probes was read: a refused host gets
			// no probe and so no retry. Counted, not timed, so a loaded
			// runner cannot make it flake.
			probes := probeCalls.Load()
			noProbe := func(step string) {
				t.Helper()
				if got := rec.seen(); len(got) != 0 {
					t.Errorf("%s: probe dials for %q: %v", step, host, got)
				}
				if n := probeCalls.Load() - probes; n != 0 {
					t.Errorf("%s: %d probe attempts for a refused host, want 0", step, n)
				}
				probes = probeCalls.Load()
			}
			live := serverInfo{PID: os.Getpid(), Host: host, Port: freePort(t), StartedAt: time.Now().UTC()}

			// status --json
			dir := t.TempDir()
			writeRecord(t, dir, live)
			code, out, errOut := runCmd(t, dir, "status", "--json")
			if code != exitError {
				t.Errorf("status exit %d, want %d", code, exitError)
			}
			var rep statusReport
			if err := json.Unmarshal([]byte(out), &rep); err != nil {
				t.Fatalf("status --json %q: %v", out, err)
			}
			if rep.Running || rep.URL != "" || rep.PID != 0 || rep.Port != 0 {
				t.Errorf("status --json = %+v", rep)
			}
			if !strings.Contains(errOut, doctor.ErrRecordHost.Error()) {
				t.Errorf("stderr lacks the cause: %q", errOut)
			}
			if hostShown(out+errOut, host) {
				t.Errorf("status names the host: %q %q", out, errOut)
			}
			if _, err := os.Stat(pathsFor(dir).serverJSON); err != nil {
				t.Errorf("status removed the record: %v", err)
			}
			noProbe("status")

			// doctor
			code, out, errOut = runCmdEnv(t, dir, doctorEnviron(t), "doctor")
			if code != exitError {
				t.Errorf("doctor exit %d", code)
			}
			wantLine := "FAIL  " + doctor.NameServer + ": the server record cannot be used: it names a host that is not an address of this machine\n"
			if !strings.Contains(out, wantLine) {
				t.Errorf("doctor lacks %q:\n%s", wantLine, out)
			}
			fix := serverFix(out)
			if runtime.GOOS == "windows" {
				if !strings.HasPrefix(fix, "del ") {
					t.Errorf("doctor fix %q", fix)
				}
			} else if fix != "rm -f "+doctor.RecordPath {
				t.Errorf("doctor fix %q, want rm -f %s", fix, doctor.RecordPath)
			}
			if hostShown(out+errOut, host) {
				t.Errorf("doctor names the host:\n%s%s", out, errOut)
			}
			noProbe("doctor") // installFakes: no port is listening, so no port probe

			// runningServer: stale at once, record and token file removed,
			// with no probe and so no retry (the pid is alive, so a probe
			// would be retried probeAttempts times).
			p := pathsFor(dir)
			if _, ok := runningServer(context.Background(), p); ok {
				t.Error("runningServer accepted the record")
			}
			for _, f := range []string{p.serverJSON, p.token} {
				if _, err := os.Stat(f); !os.IsNotExist(err) {
					t.Errorf("%s not removed: %v", f, err)
				}
			}
			noProbe("runningServer")

			// stop
			dir = t.TempDir()
			p = writeRecord(t, dir, live)
			code, out, errOut = runCmd(t, dir, "stop")
			if code != exitOK || !strings.Contains(out, "nothing was running") {
				t.Errorf("stop: exit %d stdout %q stderr %q", code, out, errOut)
			}
			if hostShown(out+errOut, host) {
				t.Errorf("stop names the host: %q %q", out, errOut)
			}
			for _, f := range []string{p.serverJSON, p.token} {
				if _, err := os.Stat(f); !os.IsNotExist(err) {
					t.Errorf("stop left %s: %v", f, err)
				}
			}
			noProbe("stop")
		})
	}
}

// TestServeReplacesOffMachineRecord covers the spec scenario "Serve
// replaces a record that names another machine": serve never dials the
// host, removes the record and its token file, starts, and records a
// loopback host.
func TestServeReplacesOffMachineRecord(t *testing.T) {
	fakeInterfaces(t, "127.0.0.1/8", "::1/128")
	rec := recordDials(t, nil)
	dir := t.TempDir()
	p := writeRecord(t, dir, serverInfo{PID: os.Getpid(), Host: "example.com", Port: freePort(t)})
	old, err := readTokenFile(p.token)
	if err != nil {
		t.Fatal(err)
	}
	srv := startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	if s.Host != defaultHost || s.PID != os.Getpid() {
		t.Errorf("new record %+v", s)
	}
	if strings.Contains(srv.stdout.String(), "already running") || strings.Contains(srv.stdout.String()+srv.stderr.String(), "example.com") {
		t.Errorf("serve output: %q %q", srv.stdout.String(), srv.stderr.String())
	}
	if tok, err := readTokenFile(p.token); err != nil || tok == old {
		t.Errorf("token file not replaced: %v", err)
	}
	rec.assertLiteralDials(t, "example.com")
	for _, a := range rec.seen() {
		if host, _, _ := net.SplitHostPort(a); host != defaultHost {
			t.Errorf("probe dialed %q", a)
		}
	}
}

// TestRecordHostLoopbackProbed covers the spec scenarios "Loopback and
// wildcard hosts are probed as before" and "Doctor probes a loopback record
// as before": the probe dials only the loopback literal, and url names it.
func TestRecordHostLoopbackProbed(t *testing.T) {
	fakeInterfaces(t, "127.0.0.1/8", "::1/128")
	installFakes(t, goodVersions, false)
	rec := recordDials(t, nil)

	check := func(t *testing.T, dir string, s serverInfo, host, wantURL string) {
		t.Helper()
		r := s
		r.Host = host
		if err := writeServerInfo(pathsFor(dir).serverJSON, r); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = writeServerInfo(pathsFor(dir).serverJSON, s) })
		code, out, errOut := runCmd(t, dir, "status", "--json")
		var rep statusReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("status --json %q: %v", out, err)
		}
		if code != exitOK || !rep.Running || rep.PID != s.PID || rep.URL != wantURL {
			t.Errorf("host %q: exit %d %+v (stderr %q), want running at %s", host, code, rep, errOut, wantURL)
		}
		if strings.Contains(out, "localhost") || strings.Contains(out, "0.0.0.0") {
			t.Errorf("host %q: url names a name or the wildcard: %q", host, out)
		}
		if _, ok := runningServer(context.Background(), pathsFor(dir)); !ok {
			t.Errorf("host %q: runningServer did not find the server", host)
		}
	}

	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	want := "http://127.0.0.1:" + strconv.Itoa(s.Port) + "/"
	for _, host := range []string{"127.0.0.1", "localhost", "::ffff:127.0.0.1", "0.0.0.0", ""} {
		t.Run("v4 "+strconv.Quote(host), func(t *testing.T) { check(t, dir, s, host, want) })
	}
	for _, host := range []string{"127.0.0.1", "0.0.0.0"} {
		t.Run("doctor "+host, func(t *testing.T) {
			r := s
			r.Host = host
			if err := writeServerInfo(pathsFor(dir).serverJSON, r); err != nil {
				t.Fatal(err)
			}
			_, out, _ := runCmdEnv(t, dir, doctorEnviron(t), "doctor")
			if !strings.Contains(out, "ok    "+doctor.NameServer+": ") || !strings.Contains(out, "answers on "+want) {
				t.Errorf("doctor:\n%s", out)
			}
		})
	}
	_ = writeServerInfo(pathsFor(dir).serverJSON, s)

	if ln, err := net.Listen("tcp", "[::1]:0"); err != nil {
		t.Log("no IPv6 loopback, ::1 rows skipped:", err)
	} else {
		_ = ln.Close()
		dir6 := t.TempDir()
		startInProcess(t, dir6, "--host", "::1", "--port", "0")
		s6 := waitRecord(t, dir6)
		want6 := "http://[::1]:" + strconv.Itoa(s6.Port) + "/"
		for _, host := range []string{"::1", "::"} {
			t.Run("v6 "+host, func(t *testing.T) { check(t, dir6, s6, host, want6) })
		}
	}
	// The status runs above probe, so an empty record would mean probeClient
	// no longer dials through probeDial and its connect-time check (design
	// D3), and the loopback-only assertion below would pass vacuously.
	if len(rec.seen()) == 0 {
		t.Error("no probe dial was recorded: probeClient does not dial through probeDial")
	}
	rec.assertLiteralDials(t, "")
	for _, a := range rec.seen() {
		host, _, _ := net.SplitHostPort(a)
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			t.Errorf("probe dialed %q, not loopback", a)
		}
	}
}

// TestRecordHostLocalAddress covers the spec scenario "Server bound to an
// address of this machine" (option B, ADR-073): a record naming an address
// that this machine's interfaces hold is probed at that address. The
// address is faked (192.0.2.10) and the recorder carries the dial to the
// in-process server on loopback.
func TestRecordHostLocalAddress(t *testing.T) {
	const local = "192.0.2.10"
	fakeInterfaces(t, "127.0.0.1/8", "::1/128", local+"/24")
	dir := t.TempDir()
	startInProcess(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	rec := recordDials(t, func(addr string) string {
		if host, port, err := net.SplitHostPort(addr); err == nil && host == local {
			return net.JoinHostPort(defaultHost, port)
		}
		return addr
	})
	r := s
	r.Host = local
	if err := writeServerInfo(pathsFor(dir).serverJSON, r); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writeServerInfo(pathsFor(dir).serverJSON, s) })
	if err := refuseOffMachine("tcp4", net.JoinHostPort(local, "80"), nil); err != nil {
		t.Errorf("Control refused this machine's address: %v", err)
	}
	got, ok := runningServer(context.Background(), pathsFor(dir))
	if !ok || got.PID != s.PID {
		t.Fatalf("runningServer = %+v %v, want the server at %s", got, ok, local)
	}
	_, out, errOut := runCmd(t, dir, "status", "--json")
	var rep statusReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("status --json %q: %v", out, err)
	}
	if want := fmt.Sprintf("http://%s:%d/", local, s.Port); !rep.Running || rep.URL != want {
		t.Errorf("status --json = %+v (stderr %q), want running at %s", rep, errOut, want)
	}
	var reached bool
	for _, a := range rec.seen() {
		if a == net.JoinHostPort(local, strconv.Itoa(s.Port)) {
			reached = true
		}
	}
	if !reached {
		t.Errorf("no probe dialed %s: %v", local, rec.seen())
	}
	// The token is still sent to loopback only (SEC-02).
	if _, _, err := fetchStatusDetail(context.Background(), pathsFor(dir), r); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Errorf("fetchStatusDetail for %s: %v", local, err)
	}
}

// TestStopReachesLocalAddress covers the spec scenario "Server bound to an
// address of this machine" with stop itself (option B, ADR-073; NFR-10,
// SEC-01, FR-04): a real server process whose record names an address that
// this machine's interfaces hold is found at that address, stopped, and its
// record and token file are gone; stop exits 0. The address is faked
// (192.0.2.10) and the recorder carries the dial to the server on loopback,
// so nothing leaves the machine.
func TestStopReachesLocalAddress(t *testing.T) {
	const local = "192.0.2.10"
	fakeInterfaces(t, "127.0.0.1/8", "::1/128", local+"/24")
	dir := t.TempDir()
	srv, exited := startBin(t, dir, "--port", "0")
	s := waitRecord(t, dir)
	if s.PID != srv.Process.Pid {
		t.Fatalf("record pid %d, want the child's %d", s.PID, srv.Process.Pid)
	}
	rec := recordDials(t, func(addr string) string {
		if host, port, err := net.SplitHostPort(addr); err == nil && host == local {
			return net.JoinHostPort(defaultHost, port)
		}
		return addr
	})
	r := s
	r.Host = local
	p := pathsFor(dir)
	if err := writeServerInfo(p.serverJSON, r); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCmd(t, dir, "stop")
	if code != exitOK || !strings.Contains(out, fmt.Sprintf("stopped the server (pid %d)", s.PID)) {
		t.Fatalf("stop: exit %d stdout %q stderr %q", code, out, errOut)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("server process did not exit after stop")
	}
	for _, f := range []string{p.serverJSON, p.token} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("stop left %s: %v", f, err)
		}
	}
	want := net.JoinHostPort(local, strconv.Itoa(s.Port))
	seen := rec.seen()
	if len(seen) == 0 {
		t.Error("stop made no probe dial")
	}
	for _, a := range seen {
		if a != want {
			t.Errorf("stop dialed %q, want only %s", a, want)
		}
	}
}
