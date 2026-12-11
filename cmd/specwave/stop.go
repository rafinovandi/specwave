package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// Graceful shutdown budget before a hard kill, and the wait after it. Tests
// shorten them.
var (
	stopWait = 5 * time.Second
	killWait = 1 * time.Second
)

// The two signals stopRecorded sends, the only ones cmd/specwave sends to a
// process. Tests replace them to count signals or to refuse one.
var (
	signalTerminate = terminate
	signalKill      = func(p *os.Process) error { return p.Kill() }
)

// errStopInterrupted reports that the context was cancelled (SIGINT or
// SIGTERM) while stopRecorded waited: nothing further was signalled or
// removed.
var errStopInterrupted = errors.New("interrupted while waiting for the server to stop")

// runStop stops the server recorded in this project's server.json. It only
// signals a pid whose /healthz confirms it is that server, so a reused pid
// is never killed.
func runStop(ctx context.Context, e env, args []string) int {
	flags := newFlagSet("stop", e.stderr)
	if err := flags.Parse(args); err != nil {
		return flagExit(err)
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(e.stderr, "%s stop: unexpected argument %q\n", brand.Name, flags.Arg(0))
		return exitUsage
	}
	p := pathsFor(e.dir)
	if err := checkRuntimeDir(p); err != nil {
		fmt.Fprintf(e.stderr, "%s stop: %v\n", brand.Name, err)
		return exitError
	}
	s, st := runningServer(ctx, p) // removes a stale record
	switch st {
	case recordKept: // never signalled: the record cannot be judged
		fmt.Fprintf(e.stderr, "%s stop: %s\n", brand.Name, keptRecordReason())
		return exitError
	case recordInterrupted: // interrupted: signal nothing, remove nothing
		return exitError
	case recordNone:
		fmt.Fprintf(e.stdout, "%s: nothing was running for this project\n", brand.Name)
		return exitOK
	}
	err := stopRecorded(ctx, p, s, func(msg string) { fmt.Fprintf(e.stderr, "%s stop: %s\n", brand.Name, msg) })
	switch {
	case errors.Is(err, errStopInterrupted): // signal nothing more, remove nothing
		return exitError
	case err != nil:
		fmt.Fprintf(e.stderr, "%s stop: %v\n", brand.Name, err)
		return exitError
	}
	fmt.Fprintf(e.stdout, "%s: stopped the server (pid %d)\n", brand.Name, s.PID)
	return exitOK
}

// stopRecorded stops the server s that runningServer just found live
// (recordLive), so the pid and ownership checks of ADR-071 and the host
// check of ADR-073 have already run. It is the one stop sequence, shared by
// runStop and by serve's replacement of an older server
// (replace-older-server, design D2): ask the process to shut down
// (terminate: SIGTERM, TerminateProcess on Windows), wait stopWait, kill it
// only after that wait, wait killWait, then remove server.json and the
// token file only while they still name that pid and token hash. A signal
// that fails while the process is gone is not an error. progress, when not
// nil, gets the one line said before the kill. A context cancelled before
// the first signal or during a wait returns errStopInterrupted at once:
// nothing more is signalled or removed. Every other error leaves the record of a process that may still
// run in place.
func stopRecorded(ctx context.Context, p runtimePaths, s serverInfo, progress func(string)) error {
	// Interrupted before the first signal (between the record check and
	// here): signal nothing, so an interrupted serve never stops the old
	// server only to start nothing.
	if ctx.Err() != nil {
		return errStopInterrupted
	}
	proc, err := os.FindProcess(s.PID)
	if err != nil {
		return fmt.Errorf("find pid %d: %w", s.PID, err)
	}
	if err := signalTerminate(proc); err != nil && serverProcessAlive(s.PID) {
		return fmt.Errorf("signal pid %d: %w", s.PID, err)
	}
	stopped, err := waitStopped(ctx, p.serverJSON, s.PID, stopWait)
	if err != nil {
		return errStopInterrupted
	}
	if !stopped {
		if progress != nil {
			progress(fmt.Sprintf("pid %d did not shut down within %s; killing it", s.PID, stopWait))
		}
		if err := signalKill(proc); err != nil && serverProcessAlive(s.PID) {
			return fmt.Errorf("kill pid %d: %w", s.PID, err)
		}
		stopped, err := waitStopped(ctx, p.serverJSON, s.PID, killWait)
		if err != nil {
			return errStopInterrupted
		}
		if !stopped && serverProcessAlive(s.PID) {
			return fmt.Errorf("pid %d is still running", s.PID)
		}
	}
	// A server that was killed (or on Windows, terminated) leaves its files behind.
	if err := removeServerInfoIf(p.serverJSON, s.PID); err != nil {
		return err
	}
	return removeTokenFileIf(p.token, s.TokenHash)
}

// waitStopped waits until the process is gone (on Unix also a zombie, which
// is no longer running) or has removed its own record, which it does after
// its listener is closed. A cancelled context ends the wait with its error.
func waitStopped(ctx context.Context, serverJSON string, pid int, wait time.Duration) (bool, error) {
	deadline := time.Now().Add(wait)
	for {
		if !serverProcessAlive(pid) || !recordNames(serverJSON, pid) {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

func recordNames(serverJSON string, pid int) bool {
	s, err := readServerInfo(serverJSON)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return err != nil || s.PID == pid
}
