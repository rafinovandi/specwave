package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/santekno/specwave/internal/api"
)

// serverInfo is the content of .specwave/run/server.json (ARCHITECTURE §9).
// It never holds the plaintext token, only its SHA-256 (SEC-02, SEC-05).
type serverInfo struct {
	PID       int       `json:"pid"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	TokenHash string    `json:"token_hash"`
	StartedAt time.Time `json:"started_at"`
	Version   string    `json:"version"`

	// liveVersion is the version the server's /healthz answered when
	// runningServer found it live (replace-older-server, design D1). It is
	// not part of the record: the record's Version is what the server
	// wrote at its start, liveVersion is what it says now.
	liveVersion string
}

// url is the server address without a token, safe to print anywhere. The
// link with the token is dashboardLink, printed only by serve --open. A host
// that dialHost refuses is never printed: url is then "".
func (s serverInfo) url() string {
	host, ok := dialHost(s.Host)
	if !ok {
		return ""
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(s.Port)) + "/"
}

// newToken returns a fresh 256-bit bearer token from crypto/rand, encoded
// as unpadded base64url so it needs no escaping in a URL fragment (SEC-02).
// Tests replace it.
var newToken = func() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// maxServerJSON bounds what readServerInfo reads; a real record is ~250 bytes.
const maxServerJSON = 64 << 10

// readServerInfo loads server.json through readPrivateFile: a symlink, a
// FIFO, a device, or a foreign-owned or group/other-accessible file is
// refused without blocking. A missing file returns fs.ErrNotExist.
func readServerInfo(path string) (serverInfo, error) {
	var s serverInfo
	data, err := readPrivateFile(path, maxServerJSON)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("parse %s: %w", path, err)
	}
	return s, nil
}

// writeServerInfo replaces server.json atomically with mode 0600.
func writeServerInfo(path string, s serverInfo) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode server.json: %w", err)
	}
	return writeFileAtomic(path, append(data, '\n'))
}

// writeFileAtomic replaces path with data through a 0600 temp file in the
// same directory, so a reader never sees a partial file or a wider mode.
func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tmp := f.Name()
	cleanup := func() { _ = os.Remove(tmp) }
	if err := f.Chmod(fileMode); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("chmod %s: %w", tmp, err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		cleanup()
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		cleanup()
		return fmt.Errorf("rename to %s: %w", path, err)
	}
	return nil
}

// removeServerInfoIf deletes server.json only if it still names pid, so a
// stopping server never removes the file of a server that replaced it.
func removeServerInfoIf(path string, pid int) error {
	s, err := readServerInfo(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err == nil && s.PID != pid {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}

// probeDial connects every probeClient request. Its dialer refuses, after
// any resolution and before connect, a remote address that is not on this
// machine (refuseOffMachine). Tests replace it to record each dial.
var probeDial = (&net.Dialer{Control: refuseOffMachine}).DialContext

// probeClient talks only to this machine, never through a proxy, and never
// follows a redirect: whatever holds the port may answer, and a redirect
// must not take the probe off the machine.
var probeClient = &http.Client{
	Timeout: 500 * time.Millisecond,
	Transport: &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return probeDial(ctx, network, addr)
		},
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// probeCalls counts probeHealth calls, a refused host included. Tests
// read it to check, without a clock, that a record whose host is refused
// gets no probe at all and so no retry.
var probeCalls atomic.Int64

// probeHealth asks the server at host:port for /healthz. A host that
// dialHost refuses gives errHostNotLocal before anything is dialed
// (errInterfacesUnlisted, which wraps it, when only a failed interface list
// refused it).
func probeHealth(ctx context.Context, host string, port int) (api.Health, error) {
	probeCalls.Add(1)
	var h api.Health
	ip, err := checkHost(host)
	if err != nil {
		return h, err
	}
	u := "http://" + net.JoinHostPort(ip, strconv.Itoa(port)) + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return h, err
	}
	// The guard accepts only 127.0.0.1:<port> or localhost:<port> as Host
	// (SEC-03), also when the server listens on another loopback address.
	req.Host = net.JoinHostPort(defaultHost, strconv.Itoa(port))
	res, err := probeClient.Do(req)
	if err != nil {
		return h, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return h, fmt.Errorf("healthz: status %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&h); err != nil {
		return h, fmt.Errorf("healthz: %w", err)
	}
	if !h.OK {
		return h, errors.New("healthz: ok is false")
	}
	return h, nil
}

// Probe retries before a recorded server with a live pid counts as stale.
var (
	probeAttempts = 3
	probeBackoff  = 100 * time.Millisecond // doubled after each failed attempt
)

// probePatient is liveServer with retries while the pid is alive. A pid
// that is not this user's running process fails at once: there is nothing
// to wait for. It also reports, as unlisted, a probe refused because this
// machine's interfaces could not be listed to confirm the recorded host
// (errInterfacesUnlisted, design D4 of fix-security-nits). That ends the
// retries: the record cannot be judged, so it is not stale. A cancelled
// context also ends the retries with (false, false); the caller checks
// ctx.Err() and removes nothing (runningServer's recordInterrupted).
func probePatient(ctx context.Context, s serverInfo) (live, unlisted bool) {
	_, live, unlisted = probePatientHealth(ctx, s)
	return live, unlisted
}

// probePatientHealth is probePatient that also returns the /healthz answer
// of a live server, so runningServer learns its version without a second
// dial (replace-older-server, task 2.3).
func probePatientHealth(ctx context.Context, s serverInfo) (h api.Health, live, unlisted bool) {
	wait := probeBackoff
	for attempt := 1; ; attempt++ {
		h, ok, err := liveServerHealth(ctx, s)
		if ok {
			return h, true, false
		}
		if errors.Is(err, errInterfacesUnlisted) {
			return api.Health{}, false, true
		}
		if attempt >= probeAttempts || !serverProcessAlive(s.PID) {
			return api.Health{}, false, false
		}
		select {
		case <-ctx.Done():
			return api.Health{}, false, false
		case <-time.After(wait):
		}
		wait *= 2
	}
}

// liveServer reports whether the server recorded in s is running: its pid is
// alive (on Unix a running, non-zombie process of this user, ADR-071) and its
// /healthz answers with that same pid. A squatter that answers /healthz with
// the recorded pid is therefore not taken for the server while that pid is a
// zombie or another user's process.
func liveServer(ctx context.Context, s serverInfo) bool {
	ok, _ := liveServerErr(ctx, s)
	return ok
}

// liveServerErr is liveServer that also returns the probe's error.
func liveServerErr(ctx context.Context, s serverInfo) (bool, error) {
	_, ok, err := liveServerHealth(ctx, s)
	return ok, err
}

// liveServerHealth is liveServerErr that also returns the /healthz answer
// when the server is live.
func liveServerHealth(ctx context.Context, s serverInfo) (api.Health, bool, error) {
	if s.PID <= 0 || s.Port <= 0 || !serverProcessAlive(s.PID) {
		return api.Health{}, false, nil
	}
	h, err := probeHealth(ctx, s.Host, s.Port)
	if err != nil {
		return api.Health{}, false, err
	}
	if h.PID != s.PID {
		return api.Health{}, false, nil
	}
	return h, true, nil
}
