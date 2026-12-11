package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/doctor"
)

// Read-only probes shared by `status` and `doctor` (change
// add-cli-diagnostics). Neither command creates, changes, or removes a file,
// and neither starts the server (FR-05, NFR-05): unlike runningServer, a
// stale record is reported, not removed.

// inspectServer reads this project's server record and asks the recorded
// server for /healthz once, without retries, so a down server is reported
// well within a second. The pid counts as alive only as serverProcessAlive
// says: on Unix a zombie or another user's process is not this project's
// server, whatever /healthz on the port answers (ADR-071).
func inspectServer(ctx context.Context, p runtimePaths) (serverInfo, doctor.Server) {
	var d doctor.Server
	if path, err := checkRuntimeTree(p); err != nil {
		d.Recorded, d.ReadErr, d.DirErr = true, err, true
		d.Refused = refusedEntry(p, path)
		return serverInfo{}, d
	}
	s, err := readServerInfo(p.serverJSON)
	if errors.Is(err, fs.ErrNotExist) {
		return s, d
	}
	d.Recorded = true
	if err != nil {
		d.ReadErr = err
		return serverInfo{}, d
	}
	// The host is never dialed or printed unless dialHost accepts it
	// (ADR-073). A host that only a failed interface list refused is
	// judged as runningServer judges it (change fix-security-nits, design
	// D4): with a running pid of this user and a port, serve and stop keep
	// the record, so it is reported as unchecked, with no remove fix; with
	// a dead pid it is stale, reported below as not running.
	switch hostVerdict(s.Host) {
	case verdictOff:
		d.ReadErr = fmt.Errorf("%s: %w", p.serverJSON, doctor.ErrRecordHost)
		return serverInfo{}, d
	case verdictUnknown:
		if s.PID > 0 && s.Port > 0 && serverProcessAlive(s.PID) {
			d.ReadErr = fmt.Errorf("%s: %w", p.serverJSON, doctor.ErrRecordUnchecked)
			return serverInfo{}, d
		}
	}
	d.PID, d.Port, d.URL = s.PID, s.Port, s.url()
	if s.PID <= 0 || s.Port <= 0 || !serverProcessAlive(s.PID) {
		return s, d
	}
	d.Alive = true
	h, err := probeHealth(ctx, s.Host, s.Port)
	if errors.Is(err, errInterfacesUnlisted) {
		// The list failed between the verdict and the probe: runningServer
		// keeps such a record too.
		return serverInfo{}, doctor.Server{Recorded: true, ReadErr: fmt.Errorf("%s: %w", p.serverJSON, doctor.ErrRecordUnchecked)}
	}
	if err == nil && h.PID == s.PID {
		// The holder of the port chose this string: print it only when it
		// is a plain version (displayVersion), as status and doctor do.
		d.Healthy, d.Version = true, displayVersion(h.Version)
		// Reported, never acted on (replace-older-server, design D7).
		d.Binary, d.Outdated = version, olderVersion(h.Version, version)
	}
	return s, d
}

// refusedEntry describes the runtime entry at path that checkRuntimeTree
// refused, relative to the project directory, for doctor's fix. It reads
// with Lstat and only stats the target to tell a link to a directory.
func refusedEntry(p runtimePaths, path string) doctor.Entry {
	e := doctor.Entry{Path: path}
	if r, err := filepath.Rel(filepath.Dir(p.root), path); err == nil {
		e.Path = r
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return e
	}
	_, e.Foreign = foreignOwner(fi)
	e.Dir = fi.IsDir()
	e.LinkToDir = doctor.LinksToDir(fi, path)
	return e
}

// portDialTimeout bounds the connect that tells whether a port is in use.
const portDialTimeout = 300 * time.Millisecond

// portListening reports whether something accepts TCP connections on
// 127.0.0.1:port. It connects and closes; it never binds the port, so it
// cannot race a starting server. Tests replace it.
var portListening = func(ctx context.Context, port int) bool {
	d := net.Dialer{Timeout: portDialTimeout}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(defaultHost, strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// probePort finds out who holds port: this project's server (own), another
// Specwave server (its /healthz answers), or another process (named by the
// OS when it says).
func probePort(ctx context.Context, port int, own doctor.Server) doctor.PortProbe {
	var p doctor.PortProbe
	if own.Healthy {
		p.OwnPort = own.Port
	}
	if port <= 0 || !portListening(ctx, port) {
		return p
	}
	p.Listening = true
	if own.Healthy && own.Port == port {
		p.OwnPID = own.PID
	}
	if h, err := probeHealth(ctx, defaultHost, port); err == nil && h.PID > 0 {
		p.HealthPID = h.PID
		if p.OwnPID == h.PID {
			return p
		}
	}
	// Another server's /healthz pid is unauthenticated: the OS owner
	// confirms it before doctor suggests killing it.
	if o, ok := lookupOwner(ctx, port); ok {
		p.Owner, p.OwnerPID = o.Name, o.PID
	}
	return p
}

// homeDir returns the user's home directory from environ (HOME, or
// USERPROFILE on Windows), else from the OS.
func homeDir(environ []string) string {
	key := "HOME"
	if runtime.GOOS == "windows" {
		key = "USERPROFILE"
	}
	home := ""
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, key+"="); ok {
			home = v
		}
	}
	if home != "" {
		return home
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}
