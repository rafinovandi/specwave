package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
)

const (
	defaultHost = "127.0.0.1"
	defaultPort = 4777

	detachWait      = 2 * time.Second // serve --detach waits this long for /healthz (design.md)
	shutdownTimeout = 5 * time.Second
	attachRaceWait  = 500 * time.Millisecond // a concurrent start may not have written server.json yet
	pollInterval    = 10 * time.Millisecond
)

type serveOptions struct {
	host       string // validated IP literal
	port       int
	detach     bool
	quiet      bool
	unsafeBind bool
}

func runServe(ctx context.Context, e env, args []string) int {
	opts, code, ok := parseServeFlags(args, e.stderr)
	if !ok {
		return code
	}
	paths, err := ensureRuntimeDir(e.dir)
	if err != nil {
		fmt.Fprintf(e.stderr, "%s serve: %v\n", brand.Name, err)
		return exitError
	}
	if s, ok := runningServer(ctx, paths); ok {
		reportAttached(e, s, opts.quiet)
		return exitOK
	}
	if opts.detach {
		return serveDetached(ctx, e, paths, opts)
	}
	return serveForeground(ctx, e, paths, opts)
}

// parseServeFlags parses and validates the serve command line. When ok is
// false the command must exit with code. A bind warning goes to stderr even
// with --quiet (SEC-01).
func parseServeFlags(args []string, stderr io.Writer) (opts serveOptions, code int, ok bool) {
	flags := newFlagSet("serve", stderr)
	port := flags.Int("port", defaultPort, "TCP port to listen on (0 picks a free port)")
	host := flags.String("host", defaultHost, "IP address to bind; a non-loopback address needs --unsafe-bind")
	detach := flags.Bool("detach", false, "run in the background, logging to "+brand.DirName+"/run/server.log")
	quiet := flags.Bool("quiet", false, "print nothing on success")
	unsafeBind := flags.Bool("unsafe-bind", false, "allow a non-loopback --host (exposes the server to the network)")
	if err := flags.Parse(args); err != nil {
		return opts, flagExit(err), false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "%s serve: unexpected argument %q\n", brand.Name, flags.Arg(0))
		return opts, exitUsage, false
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintf(stderr, "%s serve: --port %d is out of range 0-65535\n", brand.Name, *port)
		return opts, exitUsage, false
	}
	ip, warning, err := validateBind(*host, *unsafeBind)
	if err != nil {
		fmt.Fprintf(stderr, "%s serve: %v\n", brand.Name, err)
		return opts, exitUsage, false
	}
	if warning != "" {
		fmt.Fprintf(stderr, "%s: WARNING: %s\n", brand.Name, warning)
	}
	return serveOptions{host: ip, port: *port, detach: *detach, quiet: *quiet, unsafeBind: *unsafeBind}, exitOK, true
}

// validateBind resolves --host to an IP literal. Loopback is always allowed;
// anything else needs --unsafe-bind and yields a warning (SEC-01).
func validateBind(host string, unsafeBind bool) (ip, warning string, err error) {
	if host == "localhost" {
		host = defaultHost
	}
	parsed := net.ParseIP(host)
	if parsed == nil {
		return "", "", fmt.Errorf("--host %q is not an IP address", host)
	}
	if parsed.IsLoopback() {
		return parsed.String(), "", nil
	}
	if !unsafeBind {
		return "", "", fmt.Errorf("refusing to bind non-loopback address %s: the dashboard API would be reachable from other machines. "+
			"Use the default --host %s, or pass --unsafe-bind if you really mean it", parsed, defaultHost)
	}
	return parsed.String(), fmt.Sprintf("binding %s because --unsafe-bind was given; other machines on the network can reach this server", parsed), nil
}

// runningServer returns the live server recorded in server.json. A record
// whose pid is dead or whose /healthz does not answer with that pid is stale
// and is removed.
func runningServer(ctx context.Context, p runtimePaths) (serverInfo, bool) {
	s, err := readServerInfo(p.serverJSON)
	if errors.Is(err, fs.ErrNotExist) {
		return s, false
	}
	if err == nil && liveServer(ctx, s) {
		return s, true
	}
	if err != nil {
		_ = os.Remove(p.serverJSON) // unreadable record: treat as stale
	} else {
		_ = removeServerInfoIf(p.serverJSON, s.PID)
	}
	return serverInfo{}, false
}

func reportAttached(e env, s serverInfo, quiet bool) {
	if !quiet {
		fmt.Fprintf(e.stdout, "%s is already running for this project at %s (pid %d)\n", brand.Name, s.url(), s.PID)
	}
}

func serveForeground(ctx context.Context, e env, paths runtimePaths, opts serveOptions) int {
	addr := net.JoinHostPort(opts.host, strconv.Itoa(opts.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if addrInUse(err) {
			return reportConflict(ctx, e, paths, opts)
		}
		fmt.Fprintf(e.stderr, "%s serve: listen on %s: %v\n", brand.Name, addr, err)
		return exitError
	}

	// The token exists only in memory; server.json gets its hash. The auth
	// guard (change add-api-auth-guard) will hand it to internal/api.
	token, err := newToken()
	if err != nil {
		_ = ln.Close()
		fmt.Fprintf(e.stderr, "%s serve: %v\n", brand.Name, err)
		return exitError
	}
	pid := os.Getpid()
	info := serverInfo{
		PID:       pid,
		Host:      opts.host,
		Port:      ln.Addr().(*net.TCPAddr).Port,
		TokenHash: hashToken(token),
		StartedAt: time.Now().UTC(),
		Version:   version,
	}
	if err := writeServerInfo(paths.serverJSON, info); err != nil {
		_ = ln.Close()
		fmt.Fprintf(e.stderr, "%s serve: %v\n", brand.Name, err)
		return exitError
	}

	logOut := e.stderr
	if opts.quiet {
		logOut = io.Discard
	}
	logger := slog.New(slog.NewTextHandler(logOut, nil))
	srv := &http.Server{
		Handler:           api.NewHandler(api.Options{Version: version, PID: pid}),
		ReadHeaderTimeout: 5 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	logger.Info("server started", "addr", ln.Addr().String(), "pid", pid, "version", version)
	if !opts.quiet {
		fmt.Fprintf(e.stdout, "%s running at %s (pid %d)\n", brand.Name, info.url(), pid)
	}

	code := exitOK
	select {
	case <-ctx.Done():
	case err := <-served:
		logger.Error("server failed", "err", err)
		code = exitError
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Warn("shutdown incomplete", "err", err)
	}
	if err := removeServerInfoIf(paths.serverJSON, pid); err != nil {
		logger.Warn("could not remove runtime file", "err", err)
	}
	logger.Info("server stopped", "pid", pid)
	return code
}

// reportConflict explains why the port could not be bound. If the holder is
// this project's own server (a concurrent start won the race), it attaches.
func reportConflict(ctx context.Context, e env, paths runtimePaths, opts serveOptions) int {
	where := fmt.Sprintf("port %d on %s", opts.port, opts.host)
	if h, err := probeHealth(ctx, opts.host, opts.port); err == nil {
		if s, ok := waitForRecord(ctx, paths, h.PID, attachRaceWait); ok {
			reportAttached(e, s, opts.quiet)
			return exitOK
		}
		fmt.Fprintf(e.stderr, "%s serve: %s is in use by another %s server (pid %d, version %s), probably for a different project. "+
			"Run \"%s stop\" in that project, or pass --port to use another port.\n",
			brand.Name, where, brand.Name, h.PID, h.Version, brand.Name)
		return exitError
	}
	if o, ok := lookupOwner(ctx, opts.port); ok {
		fmt.Fprintf(e.stderr, "%s serve: %s is in use by %s. Stop that process, or pass --port to use another port.\n",
			brand.Name, where, o)
		return exitError
	}
	fmt.Fprintf(e.stderr, "%s serve: %s is in use. Stop the process holding it, or pass --port to use another port.\n",
		brand.Name, where)
	return exitError
}

// waitForRecord polls server.json until it names pid and that server is live.
func waitForRecord(ctx context.Context, paths runtimePaths, pid int, wait time.Duration) (serverInfo, bool) {
	deadline := time.Now().Add(wait)
	for {
		if s, err := readServerInfo(paths.serverJSON); err == nil && s.PID == pid && liveServer(ctx, s) {
			return s, true
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return serverInfo{}, false
		}
		time.Sleep(pollInterval)
	}
}

// serveDetached re-executes this binary as a background "serve" whose output
// goes to run/server.log, then returns once its /healthz answers (design.md).
func serveDetached(ctx context.Context, e env, paths runtimePaths, opts serveOptions) int {
	logf, err := os.OpenFile(paths.serverLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, fileMode)
	if err != nil {
		fmt.Fprintf(e.stderr, "%s serve: open log: %v\n", brand.Name, err)
		return exitError
	}
	if err := logf.Chmod(fileMode); err != nil {
		_ = logf.Close()
		fmt.Fprintf(e.stderr, "%s serve: chmod log: %v\n", brand.Name, err)
		return exitError
	}
	var logStart int64
	if fi, err := logf.Stat(); err == nil {
		logStart = fi.Size()
	}

	args := []string{"serve", "--host", opts.host, "--port", strconv.Itoa(opts.port)}
	if opts.unsafeBind {
		args = append(args, "--unsafe-bind")
	}
	cmd := exec.Command(e.exe, args...)
	cmd.Dir = e.dir
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = detachAttr()
	err = cmd.Start()
	_ = logf.Close() // the child holds its own descriptor
	if err != nil {
		fmt.Fprintf(e.stderr, "%s serve: start background server: %v\n", brand.Name, err)
		return exitError
	}
	childPID := cmd.Process.Pid
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	deadline := time.NewTimer(detachWait)
	defer deadline.Stop()
	tick := time.NewTicker(pollInterval)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			if s, err := readServerInfo(paths.serverJSON); err == nil && s.PID == childPID && liveServer(ctx, s) {
				if !opts.quiet {
					fmt.Fprintf(e.stdout, "%s running at %s (pid %d), logging to %s\n", brand.Name, s.url(), s.PID, paths.serverLog)
				}
				return exitOK
			}
		case werr := <-exited:
			// The child may have attached to a server that a concurrent start won.
			if s, ok := runningServer(ctx, paths); ok {
				reportAttached(e, s, opts.quiet)
				return exitOK
			}
			fmt.Fprintf(e.stderr, "%s serve: background server exited during start (%v). Log %s:\n%s",
				brand.Name, werr, paths.serverLog, logTail(paths.serverLog, logStart))
			return exitError
		case <-deadline.C:
			fmt.Fprintf(e.stderr, "%s serve: background server (pid %d) did not answer /healthz within %s; it may still be starting. See %s\n",
				brand.Name, childPID, detachWait, paths.serverLog)
			return exitError
		case <-ctx.Done():
			return exitError
		}
	}
}

// logTail returns what was appended to the log since offset, at most 4 KiB.
func logTail(path string, offset int64) string {
	const maxTail = 4096
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return ""
	}
	if fi.Size()-offset > maxTail {
		offset = fi.Size() - maxTail
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return ""
	}
	b, err := io.ReadAll(io.LimitReader(f, maxTail))
	if err != nil {
		return ""
	}
	return string(b)
}
