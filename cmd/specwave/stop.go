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

const (
	stopWait = 5 * time.Second // graceful shutdown budget before a hard kill
	killWait = 1 * time.Second
)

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

	proc, err := os.FindProcess(s.PID)
	if err != nil {
		fmt.Fprintf(e.stderr, "%s stop: find pid %d: %v\n", brand.Name, s.PID, err)
		return exitError
	}
	if err := terminate(proc); err != nil && serverProcessAlive(s.PID) {
		fmt.Fprintf(e.stderr, "%s stop: signal pid %d: %v\n", brand.Name, s.PID, err)
		return exitError
	}
	if !waitStopped(p.serverJSON, s.PID, stopWait) {
		fmt.Fprintf(e.stderr, "%s stop: pid %d did not shut down within %s; killing it\n", brand.Name, s.PID, stopWait)
		if err := proc.Kill(); err != nil && serverProcessAlive(s.PID) {
			fmt.Fprintf(e.stderr, "%s stop: kill pid %d: %v\n", brand.Name, s.PID, err)
			return exitError
		}
		if !waitStopped(p.serverJSON, s.PID, killWait) && serverProcessAlive(s.PID) {
			fmt.Fprintf(e.stderr, "%s stop: pid %d is still running\n", brand.Name, s.PID)
			return exitError
		}
	}
	// A server that was killed (or on Windows, terminated) leaves its files behind.
	if err := removeServerInfoIf(p.serverJSON, s.PID); err != nil {
		fmt.Fprintf(e.stderr, "%s stop: %v\n", brand.Name, err)
		return exitError
	}
	if err := removeTokenFileIf(p.token, s.TokenHash); err != nil {
		fmt.Fprintf(e.stderr, "%s stop: %v\n", brand.Name, err)
		return exitError
	}
	fmt.Fprintf(e.stdout, "%s: stopped the server (pid %d)\n", brand.Name, s.PID)
	return exitOK
}

// waitStopped waits until the process is gone (on Unix also a zombie, which
// is no longer running) or has removed its own record, which it does after
// its listener is closed.
func waitStopped(serverJSON string, pid int, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		if !serverProcessAlive(pid) || !recordNames(serverJSON, pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(pollInterval)
	}
}

func recordNames(serverJSON string, pid int) bool {
	s, err := readServerInfo(serverJSON)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return err != nil || s.PID == pid
}
