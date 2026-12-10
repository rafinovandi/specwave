package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// startLockWait bounds how long serve waits for a concurrent start of this
// project's server to finish. A start holds the lock from its server.json
// check until its server answers /healthz, which includes opening the store
// and recovering the latest session, so the bound is generous.
const startLockWait = 15 * time.Second

// tryLock is tryLockFile; tests replace it to inject lock errors.
var tryLock = tryLockFile

// errStartBusy reports that another start of this project's server still
// held the start lock after startLockWait.
var errStartBusy = errors.New("another start of this project's server is still in progress")

// acquireStartLock serializes starts of this project's server
// (start-server-on-first-prompt, FR-04). Two "serve" processes that overlap
// in one project, such as the plugin's SessionStart and first-prompt start
// commands, would otherwise both find no server.json and both start a
// server: with a fixed port the loser's bind fails and it attaches, but with
// port 0 each binds a port of its own and the record names only one of them.
//
// The lock is an OS file lock on run/serve.lock (0600, checked like the
// other runtime files, never removed): the kernel drops it when the holder
// exits, so a crashed start leaves nothing stale. The returned release is
// idempotent. It waits at most startLockWait, polling, and stops early when
// ctx is cancelled.
//
// A file system without advisory locks (lockUnsupported: ENOTSUP,
// EOPNOTSUPP, ENOSYS, or ENOLCK on Unix, ERROR_NOT_SUPPORTED or
// ERROR_INVALID_FUNCTION on Windows, as on some network and FUSE mounts)
// is treated as no lock: the start goes ahead unserialized, as before the
// lock existed and as on platforms without one (startlock_other.go), so it
// never stops a server from starting (FR-04). Only the port-0 overlap is
// then unguarded. openChecked's refusals (SEC-05) still fail closed.
func acquireStartLock(ctx context.Context, p runtimePaths) (release func(), err error) {
	f, err := openChecked(p.startLock, os.O_CREATE|os.O_RDWR|oNonBlock, fileMode, false)
	if err != nil {
		return nil, fmt.Errorf("open start lock: %w", err)
	}
	if err := f.Chmod(fileMode); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("chmod start lock: %w", err)
	}
	deadline := time.Now().Add(startLockWait)
	for {
		ok, err := tryLock(f)
		if err != nil && lockUnsupported(err) {
			var once sync.Once
			return func() { once.Do(func() { _ = f.Close() }) }, nil
		}
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("lock %s: %w", p.startLock, err)
		}
		if ok {
			var once sync.Once
			return func() {
				once.Do(func() {
					unlockFile(f)
					_ = f.Close()
				})
			}, nil
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, errStartBusy
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// reportStartLockError prints the one stderr line for a failed
// acquireStartLock. A cancelled wait (SIGINT or SIGTERM) prints nothing.
func reportStartLockError(e env, err error) {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return
	}
	if errors.Is(err, errStartBusy) {
		fmt.Fprintf(e.stderr, "%s serve: %v after %s; run %q to see it, then try again.\n",
			brand.Name, err, startLockWait, brand.Name+" status")
		return
	}
	fmt.Fprintf(e.stderr, "%s serve: %v\n", brand.Name, err)
}
