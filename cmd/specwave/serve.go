package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/approval"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/doctor"
	"github.com/santekno/specwave/internal/hub"
)

const (
	defaultHost = "127.0.0.1"

	detachWait      = 2 * time.Second // serve --detach waits this long for /healthz (design.md)
	shutdownTimeout = 5 * time.Second
	attachRaceWait  = 500 * time.Millisecond // a concurrent start may not have written server.json yet
	pollInterval    = 10 * time.Millisecond
)

type serveOptions struct {
	host       string // validated IP literal
	port       int    // resolved from config: --port, SPECWAVE_PORT, files, default
	detach     bool
	quiet      bool
	open       bool // print the dashboard link with the token and open it
	unsafeBind bool
}

func runServe(ctx context.Context, e env, args []string) int {
	opts, flagValues, code, ok := parseServeFlags(args, e.stderr)
	if !ok {
		return code
	}
	cfg, warnings, err := config.Load(config.Options{Dir: e.dir, Environ: e.environ, Flags: flagValues})
	if err != nil {
		reportConfigError(e.stderr, err)
		return configExit(err)
	}
	opts.port = cfg.Port
	opts.open = wantOpen(cfg, opts)
	paths, err := ensureRuntimeDir(e.dir)
	if err != nil {
		fmt.Fprintf(e.stderr, "%s serve: %v\n", brand.Name, err)
		return exitError
	}
	// One start at a time per project (startlock.go): the record check,
	// the replacement of an older server, the bind, server.json, and the
	// first /healthz answer happen under the lock, so an overlapping start
	// finds the winner's live record and attaches, whatever the port (port
	// 0 included), and an older server is stopped once.
	release, err := acquireStartLock(ctx, paths)
	if err != nil {
		reportStartLockError(e, err)
		return exitError
	}
	defer release()
	s, st := runningServer(ctx, paths)
	if st == recordLive && olderVersion(s.liveVersion, version) {
		// An older server of this project (an upgrade left it running):
		// stop it under the held lock, then start (replace-older-server,
		// design D1, D4). A failed stop attaches to it (design D6).
		switch replaceOlder(ctx, e, paths, s, opts) {
		case replaceDone:
			st = recordNone
			opts.port = replacementPort(cfg, opts.port, s.Port)
		case replaceInterrupted: // signal nothing more, start nothing
			return exitError
		}
	}
	switch st {
	case recordLive:
		release()
		return attach(ctx, e, paths, s, opts)
	case recordKept:
		fmt.Fprintf(e.stderr, "%s serve: %s\n", brand.Name, keptRecordReason())
		return exitError
	case recordInterrupted: // interrupted: start nothing, remove nothing
		return exitError
	}
	if opts.detach {
		// The detached child takes the lock itself; holding it here would
		// make the child wait out startLockWait.
		release()
		return serveDetached(ctx, e, paths, opts)
	}
	return serveForeground(ctx, e, paths, opts, cfg, warnings, release)
}

// wantOpen decides whether serve prints and opens the dashboard link (user
// decision 2026-11-28, TRD §7.3 open_browser). An explicit --open or
// --open=false always wins. Otherwise open_browser (default true) applies
// only to an interactive foreground serve: --detach and --quiet never open,
// so the plugin's SessionStart hook ("serve --detach --quiet") never does.
func wantOpen(cfg config.Config, opts serveOptions) bool {
	if o, _ := cfg.Origin(config.KeyOpenBrowser); o.Source == config.SourceFlag {
		return cfg.OpenBrowser
	}
	return cfg.OpenBrowser && !opts.detach && !opts.quiet
}

// reportConfigError prints every configuration problem, one per line.
func reportConfigError(w io.Writer, err error) {
	fmt.Fprintf(w, "%s serve: invalid configuration:\n", brand.Name)
	for _, line := range strings.Split(err.Error(), "\n") {
		fmt.Fprintf(w, "  %s\n", line)
	}
}

// configExit is exitUsage when a command-line flag holds a bad value (TRD
// §7.1: usage error) and exitError for problems in files or the environment.
func configExit(err error) int {
	if fromFlag(err) {
		return exitUsage
	}
	return exitError
}

// fromFlag reports whether err, or any error joined into it, is a bad value
// given on the command line.
func fromFlag(err error) bool {
	if fe, ok := err.(*config.FieldError); ok {
		return fe.Origin.Source == config.SourceFlag
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		for _, e := range multi.Unwrap() {
			if fromFlag(e) {
				return true
			}
		}
	}
	return false
}

// parseServeFlags parses and validates the serve command line. Flags that
// map to configuration keys are returned as config values, and only when set
// explicitly, so files and the environment apply otherwise; opts.port is
// left for the caller to fill from the resolved config. When ok is false the
// command must exit with code. A bind warning goes to stderr even with
// --quiet (SEC-01).
func parseServeFlags(args []string, stderr io.Writer) (opts serveOptions, values []config.Flag, code int, ok bool) {
	flags := newFlagSet("serve", stderr)
	flags.Int("port", config.Default().Port, "TCP port to listen on (0 picks a free port)")
	host := flags.String("host", defaultHost, "IP address to bind; a non-loopback address needs --unsafe-bind")
	detach := flags.Bool("detach", false, "run in the background, logging to "+brand.DirName+"/run/server.log")
	quiet := flags.Bool("quiet", false, "print nothing on success except warnings on stderr (the --open link is still printed)")
	open := flags.Bool("open", false, "print the dashboard link with its access token and open it in the browser, also when attaching; "+
		"without it an interactive foreground serve opens it when open_browser is true")
	unsafeBind := flags.Bool("unsafe-bind", false, "allow a non-loopback --host (exposes the server to the network)")
	// run sends "serve --demo" to runDemo before this parser sees it
	// (serveDemoFlag); the flag is listed here so serve -h shows it.
	flags.Bool("demo", false, "serve the bundled demo session read-only instead, as \""+brand.Name+" demo\" (takes --speed, --port, --open)")
	if err := flags.Parse(args); err != nil {
		return opts, nil, flagExit(err), false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "%s serve: unexpected argument %q\n", brand.Name, flags.Arg(0))
		return opts, nil, exitUsage, false
	}
	// Range checks for config-backed flags happen in config.Load.
	flags.Visit(func(f *flag.Flag) {
		if key, ok := serveFlagKeys[f.Name]; ok {
			values = append(values, config.Flag{Key: key, Name: "--" + f.Name, Value: f.Value.String()})
		}
	})
	ip, warning, err := validateBind(*host, *unsafeBind)
	if err != nil {
		fmt.Fprintf(stderr, "%s serve: %v\n", brand.Name, err)
		return opts, nil, exitUsage, false
	}
	if warning != "" {
		fmt.Fprintf(stderr, "%s: WARNING: %s\n", brand.Name, warning)
	}
	return serveOptions{host: ip, detach: *detach, quiet: *quiet, open: *open, unsafeBind: *unsafeBind}, values, exitOK, true
}

// serveFlagKeys maps serve flags to the configuration keys they override.
// An explicit --open (or --open=false) sets open_browser from the command
// line, which wins over every other source (see wantOpen).
var serveFlagKeys = map[string]string{
	"port": config.KeyPort,
	"open": config.KeyOpenBrowser,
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

// recordState is what runningServer found in server.json.
type recordState int

const (
	// recordNone: no record, or a stale one, now removed with its token file.
	recordNone recordState = iota
	// recordLive: the recorded server runs and answers.
	recordLive
	// recordKept: the record names an IP literal that this machine's
	// interfaces could not be listed to confirm, and a pid that is a
	// running process of this user. It is neither dialed nor removed
	// (change fix-security-nits, design D4; amends ADR-073).
	recordKept
	// recordInterrupted: the context was cancelled (SIGINT or SIGTERM)
	// while the recorded server was being probed. The probe's failure says
	// nothing about the server, so nothing is removed and the caller exits
	// without a report.
	recordInterrupted
)

// keptRecordReason is the one stderr line serve and stop print, after
// "<name> <command>: ", for recordKept: doctor's server health reason for
// the same record (doctor.RecordUncheckedReason, which status prints too)
// and a pointer to doctor. It names no host and no path.
func keptRecordReason() string {
	return fmt.Sprintf("%s; run %q", doctor.RecordUncheckedReason, brand.Name+" doctor")
}

// runningServer judges the server recorded in server.json, in this order
// (design D4 of fix-security-nits): an unreadable record is stale; a pid
// that is not a running process of this user (on Unix also a zombie or
// another user's process, ADR-071) is stale; a host the CLI never dials
// (ADR-073) is stale, without a probe; a host that cannot be checked
// because this machine's interfaces cannot be listed keeps the record
// (recordKept), without a dial; else /healthz must answer with the pid,
// with a few probe attempts so a busy server is not mistaken for a dead
// one, and a probe refused at connect time because the interfaces could
// not be listed also keeps it. A live server's /healthz version is
// returned in liveVersion (replace-older-server, task 2.3). A probe cut
// short by a cancelled context (SIGINT or SIGTERM) judges nothing:
// recordInterrupted, nothing removed. A stale record is removed, with the
// token file it names.
func runningServer(ctx context.Context, p runtimePaths) (serverInfo, recordState) {
	s, err := readServerInfo(p.serverJSON)
	if errors.Is(err, fs.ErrNotExist) {
		return s, recordNone
	}
	if err != nil {
		_ = os.Remove(p.serverJSON) // unreadable record: treat as stale
		return serverInfo{}, recordNone
	}
	if s.PID > 0 && s.Port > 0 && serverProcessAlive(s.PID) {
		switch hostVerdict(s.Host) {
		case verdictUnknown:
			return serverInfo{}, recordKept
		case verdictLocal:
			h, live, unlisted := probePatientHealth(ctx, s)
			if live {
				s.liveVersion = h.Version
				return s, recordLive
			}
			if unlisted {
				return serverInfo{}, recordKept
			}
			if ctx.Err() != nil {
				return serverInfo{}, recordInterrupted
			}
		}
	}
	_ = removeServerInfoIf(p.serverJSON, s.PID)
	_ = removeTokenFileIf(p.token, s.TokenHash)
	return serverInfo{}, recordNone
}

// replaceResult is what replaceOlder did.
type replaceResult int

const (
	// replaceDone: the older server is stopped, or was already gone, and
	// its record removed; serve starts its own.
	replaceDone replaceResult = iota
	// replaceFailed: the older server still runs; serve attaches to it.
	replaceFailed
	// replaceInterrupted: the context was cancelled during the stop;
	// nothing more was signalled or removed, and serve exits as for
	// recordInterrupted.
	replaceInterrupted
)

// replaceOlder stops this project's live server s, which runningServer just
// found under the held start lock and whose /healthz version is older than
// this binary's own, by stopRecorded, the stop sequence of "stop"
// (replace-older-server, design D2). It fails open (design D6, FR-06): when
// the old server cannot be stopped it keeps running and serve attaches to
// it, with one stderr line naming both versions unless --quiet. A
// replacement prints one stdout line unless --quiet. Both versions parsed
// (olderVersion), so they hold only printable ASCII.
func replaceOlder(ctx context.Context, e env, paths runtimePaths, s serverInfo, opts serveOptions) replaceResult {
	err := stopRecorded(ctx, paths, s, nil)
	switch {
	case errors.Is(err, errStopInterrupted):
		return replaceInterrupted
	case err != nil && serverProcessAlive(s.PID):
		if !opts.quiet {
			fmt.Fprintf(e.stderr, "%s serve: the running server is version %s, this is %s, and could not be stopped; run %q\n",
				brand.Name, s.liveVersion, version, brand.Name+" stop")
		}
		return replaceFailed
	}
	// Stopped, or gone meanwhile: a record left behind by a failed remove
	// names a dead pid, and the start overwrites it.
	if !opts.quiet {
		fmt.Fprintf(e.stdout, "%s: stopped version %s (pid %d), starting %s\n", brand.Name, s.liveVersion, s.PID, version)
	}
	return replaceDone
}

// replacementPort is the port the server that replaces an older one binds:
// the port the old server held, which the stop just freed, unless --port,
// SPECWAVE_PORT, or a config file sets one (replace-older-server, review
// round 1). So a server started by hand with --port keeps its port when the
// hook-started serve replaces it, even while another project's server holds
// the default port; a port that is set is used as given.
func replacementPort(cfg config.Config, configured, old int) int {
	if o, ok := cfg.Origin(config.KeyPort); ok && o.Source != config.SourceDefault {
		return configured
	}
	if old <= 0 || old > 65535 {
		return configured
	}
	return old
}

// attach reports the running server and, with --open, rebuilds its dashboard
// link from the token file.
func attach(ctx context.Context, e env, paths runtimePaths, s serverInfo, opts serveOptions) int {
	if !opts.quiet {
		fmt.Fprintf(e.stdout, "%s is already running for this project at %s (pid %d)\n", brand.Name, s.url(), s.PID)
	}
	if opts.open {
		return openRunning(ctx, e, paths, s)
	}
	return exitOK
}

// openRunning prints and opens the link of the running server s, reading
// the token from the token file and checking it against s.TokenHash. The
// detached parent and an attaching serve both learn the token this way.
func openRunning(ctx context.Context, e env, paths runtimePaths, s serverInfo) int {
	tok, err := tokenForServer(paths.token, s)
	if err != nil {
		fmt.Fprintf(e.stderr, "%s serve: cannot build the dashboard link: %v. Run \"%s stop\", then \"%s serve --open\" for a new link.\n",
			brand.Name, err, brand.Name, brand.Name)
		return exitError
	}
	openDashboard(ctx, e, dashboardLink(s.Port, tok))
	return exitOK
}

// serveForeground runs the server in this process. It holds the start lock
// (release, idempotent) until the server is serving, so a start that waited
// for the lock finds a record whose /healthz answers.
func serveForeground(ctx context.Context, e env, paths runtimePaths, opts serveOptions, cfg config.Config, warnings []config.Warning, release func()) int {
	defer release()
	addr := net.JoinHostPort(opts.host, strconv.Itoa(opts.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if addrInUse(err) {
			release()
			return reportConflict(ctx, e, paths, opts)
		}
		fmt.Fprintf(e.stderr, "%s serve: listen on %s: %v\n", brand.Name, addr, err)
		return exitError
	}

	// The token lives in memory, in internal/api as a hash, and in the 0600
	// token file for an attaching serve --open; server.json gets its hash.
	// It is never logged and printed only by --open (SEC-02).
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
	// Token file first: whoever sees server.json can rely on it being there.
	if err := writeTokenFile(paths.token, token); err != nil {
		_ = ln.Close()
		fmt.Fprintf(e.stderr, "%s serve: %v\n", brand.Name, err)
		return exitError
	}
	if err := writeServerInfo(paths.serverJSON, info); err != nil {
		_ = ln.Close()
		_ = removeTokenFileIf(paths.token, info.TokenHash)
		fmt.Fprintf(e.stderr, "%s serve: %v\n", brand.Name, err)
		return exitError
	}

	logOut := e.stderr
	if opts.quiet {
		logOut = io.Discard
	}
	logger := slog.New(slog.NewTextHandler(logOut, nil))
	// Unknown-key warnings always reach the server log (stderr here), even
	// with --quiet: the spec requires them, and a silent typo is worse than
	// one line. A detached child logs them to server.log; its parent prints
	// nothing, so SessionStart's "serve --detach --quiet" stays silent.
	cfgLog := slog.New(slog.NewTextHandler(e.stderr, nil))
	for _, w := range warnings {
		cfgLog.Warn(w.String(), "key", w.Key, "source", string(w.Origin.Source))
	}
	// The SSE hub (add-state-stream-api): the pipeline publishes each
	// appended, projected event into it, and GET /v1/stream reads it.
	events := hub.New(hub.Options{})
	// Store, hash key, pipeline (add-hook-ingest), and the context meter
	// (add-context-meter). Opened after the listener, so only the start that
	// owns the port writes the log and tails transcripts.
	ingest, st := startIngest(e.dir, paths, cfg, meterFormats(), logger, events)
	// The approval broker (add-approval-broker, ARCHITECTURE §7.4) holds
	// PermissionRequest hooks while the hub has a viewer, for the validated
	// approval.hold_seconds (never clamped, ADR-024), and records each
	// decision through the pipeline.
	approvals := newApprovals(cfg, events, ingest)
	srv := newHTTPServer(api.NewHandler(api.Options{
		Version: version, PID: pid, Port: info.Port, Token: token, Logger: logger, Config: cfg, Ingest: ingest,
		Hub: events, Store: st, Live: ingest.Pipeline(), Approvals: approvals,
	}), logger)
	// Shutdown waits for handlers to return. Closing the broker first
	// releases every held PermissionRequest with an empty body (recorded as
	// released by shutdown) before the process exits; closing the hub then
	// ends every open /v1/stream so a viewing tab cannot hold the stop for
	// the full shutdown timeout. The pipeline, closed after Shutdown, may
	// still publish; a closed hub drops those events (they are in the log).
	srv.RegisterOnShutdown(func() {
		approvals.Close()
		events.Close()
	})
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	// The listener is bound and accepting, server.json names it, and Serve
	// runs: a start waiting for the lock now attaches to this server.
	release()

	logger.Info("server started", "addr", ln.Addr().String(), "pid", pid, "version", version)
	if !opts.quiet {
		fmt.Fprintf(e.stdout, "%s running at %s (pid %d)\n", brand.Name, info.url(), pid)
	}
	if opts.open {
		openDashboard(ctx, e, dashboardLink(info.Port, token))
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
	// After the handlers: everything acknowledged is processed and flushed.
	if err := ingest.Close(shutdownCtx); err != nil {
		logger.Warn("event pipeline did not finish", "err", err)
	}
	if err := removeServerInfoIf(paths.serverJSON, pid); err != nil {
		logger.Warn("could not remove runtime file", "err", err)
	}
	if err := removeTokenFileIf(paths.token, info.TokenHash); err != nil {
		logger.Warn("could not remove token file", "err", err)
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
			return attach(ctx, e, paths, s, opts)
		}
		fmt.Fprintf(e.stderr, "%s serve: %s is in use by another %s server (pid %d, version %s), probably for a different project. "+
			"Run \"%s stop\" in that project, or pass --port to use another port.\n",
			brand.Name, where, brand.Name, h.PID, displayVersion(h.Version), brand.Name)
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
// The child always gets --open=false, so it never prints the link into server.log;
// with --open this foreground parent reads the token file the child wrote,
// checks it against the child's token_hash, and prints and opens the link.
func serveDetached(ctx context.Context, e env, paths runtimePaths, opts serveOptions) int {
	// No symlink, owned regular file, one hard link (safefs.go): a cloned
	// repository's run/server.log must not redirect writes elsewhere.
	logf, err := openChecked(paths.serverLog, os.O_CREATE|os.O_WRONLY|os.O_APPEND, fileMode, false)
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

	// --open=false: the child's output is server.log, and the link must
	// never be written there; this parent opens it instead when asked.
	args := []string{"serve", "--host", opts.host, "--port", strconv.Itoa(opts.port), "--open=false"}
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
				if opts.open {
					return openRunning(ctx, e, paths, s)
				}
				return exitOK
			}
		case werr := <-exited:
			// The child may have attached to a server that a concurrent
			// start won. A kept record counts as not running here.
			if s, st := runningServer(ctx, paths); st == recordLive {
				return attach(ctx, e, paths, s, opts)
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

// newApprovals builds the approval broker for serve: the hold window from
// the validated configuration, viewers from the hub, decisions recorded into
// the ingest pipeline.
func newApprovals(cfg config.Config, viewers approval.Viewers, in *api.Ingest) *approval.Broker {
	return approval.New(approval.Options{
		Hold:    time.Duration(cfg.Approval.HoldSeconds) * time.Second,
		Viewers: viewers,
		Emit:    in.Pipeline().Submit,
	})
}

// HTTP server timeouts. A request, body included, must arrive within
// serverReadTimeout (a hook body is at most 1 MiB from a local process); the
// approval hold of PermissionRequest is on the write side and is not
// limited here. Keep-alive connections idle longer than serverIdleTimeout
// are closed.
const (
	serverReadHeaderTimeout = 5 * time.Second
	serverReadTimeout       = 10 * time.Second
	serverIdleTimeout       = 60 * time.Second
)

// newHTTPServer returns the server for handler with the timeouts above.
func newHTTPServer(handler http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: serverReadHeaderTimeout,
		ReadTimeout:       serverReadTimeout,
		IdleTimeout:       serverIdleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}
