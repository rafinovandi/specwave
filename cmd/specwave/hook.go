package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/forward"
)

// Timeouts of the hook forwarder (FR-60, NFR-01). Each is measured from the
// moment the command starts, so stdin, the runtime file, and the POST share
// one budget.
const (
	hookObservationalTimeout = 2 * time.Second
	// maxHoldSeconds is the largest approval.hold_seconds configuration
	// accepts (ADR-024). The forwarder clamps to it as a backstop, so the
	// PermissionRequest budget never exceeds 145 s and always ends before the
	// 160 s harness timeout in hooks/hooks.command.json.
	maxHoldSeconds = config.MaxHoldSeconds
	// hookHoldMarginSeconds is added to the hold window: the server answers
	// at the end of the window at the latest, so 5 s covers its reply.
	hookHoldMarginSeconds = 5
	// stdinDrainLimit bounds how much of an oversized payload is read and
	// discarded, so the harness is not left writing into a closed pipe.
	stdinDrainLimit = 64 << 20
	// runtimeFileLimit bounds the read of server.json.
	runtimeFileLimit = 64 << 10
)

// hookDebugEnv turns on stderr diagnostics when set to "1". Without it the
// forwarder writes nothing to stderr: harnesses surface hook stderr to users.
var hookDebugEnv = config.EnvDebug

// hookConfig is what one forwarder run needs besides env.
type hookConfig struct {
	harness       string
	observational time.Duration // budget for every event the server does not hold
	holdSeconds   int           // approval.hold_seconds when the configuration cannot be used
	// holdFromConfig loads approval.hold_seconds for the project; tests that
	// inject holdSeconds turn it off.
	holdFromConfig bool
	second         time.Duration // length of one second; tests shrink it
	debug          io.Writer     // diagnostics; io.Discard unless hookDebugEnv=1
	// alive decides whether the recorded pid is a running process of this
	// user (ownProcessAlive, ADR-066, ADR-071); tests replace it.
	alive func(pid int) bool
}

func defaultHookConfig() hookConfig {
	return hookConfig{
		harness:        api.DefaultHarness,
		observational:  hookObservationalTimeout,
		holdSeconds:    config.Default().Approval.HoldSeconds,
		holdFromConfig: true,
		second:         time.Second,
		debug:          io.Discard,
		alive:          ownProcessAlive,
	}
}

// heldBudget is the budget for events the server may hold
// (PermissionRequest): approval.hold_seconds + 5 s. A hold outside
// 1..maxHoldSeconds is clamped into that range.
func (c hookConfig) heldBudget() time.Duration {
	hold := min(max(c.holdSeconds, 1), maxHoldSeconds)
	return time.Duration(hold+hookHoldMarginSeconds) * c.second
}

// runHook is `hook [--harness claude-code]`: it forwards one hook payload from
// stdin to this project's server and prints the answer. It returns exitOK on
// every path, prints nothing on stdout unless the server sent an empty body
// or one JSON object, and writes to stderr only for -h or with
// hookDebugEnv=1 (FR-06, NFR-05).
func runHook(ctx context.Context, e env, args []string) (code int) {
	cfg := defaultHookConfig()
	if os.Getenv(hookDebugEnv) == "1" {
		cfg.debug = e.stderr
	}
	defer func() {
		if r := recover(); r != nil {
			hookDebugf(cfg, "internal error: %v", r)
			code = exitOK
		}
	}()

	var flagOut bytes.Buffer
	flags := newFlagSet("hook", &flagOut)
	flags.StringVar(&cfg.harness, "harness", cfg.harness, "harness whose hook payload arrives on stdin")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		_, _ = e.stderr.Write(flagOut.Bytes()) // asked for by a person, not a harness
		return exitOK
	case err != nil:
		hookDebugf(cfg, "%s", strings.TrimSpace(flagOut.String()))
		return exitOK
	case flags.NArg() > 0:
		hookDebugf(cfg, "unexpected argument %q", flags.Arg(0))
		return exitOK
	}
	forwardHook(ctx, e, cfg)
	return exitOK
}

// forwardHook does the work of runHook. Every failure is reported only to
// cfg.debug and ends with nothing on stdout.
func forwardHook(ctx context.Context, e env, cfg hookConfig) {
	start := time.Now()
	fw, ok := api.HookForwarderFor(cfg.harness)
	if !ok {
		hookDebugf(cfg, "unknown harness %q; nothing forwarded", cfg.harness)
		return
	}
	readDeadline := start.Add(cfg.observational)

	payload, err := readHookStdin(ctx, e.stdin, readDeadline)
	if err != nil {
		hookDebugf(cfg, "stdin: %v; nothing forwarded", err)
		return
	}

	port, err := withDeadline(ctx, readDeadline, func() (int, error) { return hookTarget(pathsFor(e.dir), cfg.alive) })
	if err != nil {
		hookDebugf(cfg, "no server for this project (%v); nothing forwarded", err)
		return
	}

	event := fw.Event(payload)
	budget := cfg.observational
	if fw.Held(event) {
		if cfg.holdFromConfig {
			hold, err := withDeadline(ctx, readDeadline, func() (int, error) { return configuredHold(e) })
			if err != nil {
				hookDebugf(cfg, "configuration not used (%v); approval.hold_seconds is %d", err, cfg.holdSeconds)
			} else {
				cfg.holdSeconds = hold
			}
		}
		budget = cfg.heldBudget()
	}
	ctx, cancel := context.WithDeadline(ctx, start.Add(budget))
	defer cancel()
	body, err := forward.Post(ctx, forward.Request{
		Port:      port,
		Path:      api.HookPath(cfg.harness),
		Payload:   payload,
		UserAgent: brand.Name + "-hook/" + version,
		// FR-14: the harness version command hooks inherit (ADR-033).
		HarnessVersion: harnessVersion(fw, e.environ),
	})
	if err != nil {
		hookDebugf(cfg, "POST to port %d: %v", port, err)
		return
	}
	printable, err := forward.Classify(body)
	if err != nil {
		hookDebugf(cfg, "%v; dropped %d bytes", err, len(body))
		return
	}
	if !printable {
		return
	}
	if !fw.Allowed(event, body) {
		hookDebugf(cfg, "response is not a contract shape for %q; dropped %d bytes", event, len(body))
		return
	}
	if _, err := e.stdout.Write(body); err != nil {
		hookDebugf(cfg, "stdout: %v", err)
	}
}

// configuredHold returns approval.hold_seconds as the server for e.dir
// resolves it: project file, user file, and SPECWAVE_* variables from
// e.environ (ADR-025). Any error or warning makes the caller keep the
// default, because a server started from the same files either refused to
// start or uses values the forwarder cannot be sure of. It is only called for
// held events, so observational hooks never parse YAML.
func configuredHold(e env) (int, error) {
	c, warns, err := config.Load(config.Options{Dir: e.dir, Environ: e.environ})
	if err != nil {
		return 0, err
	}
	if len(warns) > 0 {
		return 0, fmt.Errorf("%d configuration warning(s), first: %s", len(warns), warns[0])
	}
	return c.Approval.HoldSeconds, nil
}

// withDeadline runs fn in its own goroutine and gives up at deadline or
// when ctx ends (SIGINT, SIGTERM), so nothing fn blocks on can hold the
// forwarder past its budget. A late result is discarded. A panic in fn is
// recovered inside that goroutine and returned as an error: runHook's
// recover cannot reach another goroutine, and an unrecovered panic would end
// the forwarder with exit 2 and a stack trace on stderr (FR-06, NFR-05).
func withDeadline[T any](ctx context.Context, deadline time.Time, fn func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- result{err: fmt.Errorf("internal error: %v", r)}
			}
		}()
		v, err := fn()
		done <- result{v, err}
	}()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	var zero T
	select {
	case res := <-done:
		return res.v, res.err
	case <-timer.C:
		return zero, errors.New("timed out")
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

// readHookStdin reads the payload, at most forward.MaxBytes, before deadline.
// A larger payload is drained and discarded (SEC-04). A nil reader reads as
// an empty payload.
func readHookStdin(ctx context.Context, r io.Reader, deadline time.Time) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	return withDeadline(ctx, deadline, func() ([]byte, error) {
		data, err := forward.ReadLimited(r, forward.MaxBytes)
		if errors.Is(err, forward.ErrTooLarge) {
			_, _ = io.Copy(io.Discard, io.LimitReader(r, stdinDrainLimit))
		}
		return data, err
	})
}

// maxPID is the largest pid any supported OS hands out (pid_t is a signed
// 32-bit number on Unix; Windows pids are far below it). A recorded pid
// above it names no process and is refused before any system call
// (ADR-066).
const maxPID = math.MaxInt32

// hookTarget returns the port of this project's server from server.json.
// Nothing in a runtime tree the forwarder did not create is trusted (SEC-05):
// .specwave/ and run/ must be private directories of this user, and
// server.json a private regular file, read without following a symlink and
// without blocking. Any host recorded there is ignored: the forwarder
// connects to forward.Host alone (SEC-01, SEC-04).
//
// The record is used only while its pid is a running process of this user,
// as alive reports (ownProcessAlive in production, ADR-066, ADR-071). A crashed
// server leaves its record behind, and whatever binds the port afterwards
// must not receive the payload, above all a PermissionRequest (SEC-07). The
// check runs after the port check and before any dial, on the one read of
// the record. A pid above maxPID is refused before alive is asked: the
// system call would see only its low 32 bits, so 2^32 would read as pid 0
// (the caller's process group) and 2^32 plus a live pid as that process.
func hookTarget(p runtimePaths, alive func(pid int) bool) (int, error) {
	for _, d := range []string{p.root, p.run} {
		if err := checkPrivateDir(d); err != nil {
			return 0, err
		}
	}
	data, err := readPrivateFile(p.serverJSON, runtimeFileLimit)
	if err != nil {
		return 0, err
	}
	var rec struct {
		PID  int `json:"pid"`
		Port int `json:"port"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return 0, fmt.Errorf("parse %s: %w", p.serverJSON, err)
	}
	if rec.Port < 1 || rec.Port > 65535 {
		return 0, fmt.Errorf("%s records port %d", p.serverJSON, rec.Port)
	}
	if rec.PID <= 0 || rec.PID > maxPID {
		return 0, fmt.Errorf("%s records pid %d", p.serverJSON, rec.PID)
	}
	if alive == nil || !alive(rec.PID) {
		return 0, fmt.Errorf("%s records pid %d, which is not a running process of this user", p.serverJSON, rec.PID)
	}
	return rec.Port, nil
}

// harnessVersion returns the version the harness put in the environment,
// or "" when the harness has no such variable.
func harnessVersion(fw api.HookForwarder, environ []string) string {
	if fw.Version == nil {
		return ""
	}
	return fw.Version(environ)
}

func hookDebugf(cfg hookConfig, format string, args ...any) {
	fmt.Fprintf(cfg.debug, "%s hook: "+format+"\n", append([]any{brand.Name}, args...)...)
}
