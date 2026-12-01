package openspec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"
)

// CLI run limits (ARCHITECTURE §7.1, FR-22).
const (
	// DefaultTimeout bounds each CLI invocation.
	DefaultTimeout = 3 * time.Second
	// MaxOutputBytes bounds what is read from one invocation's stdout.
	MaxOutputBytes = 4 << 20
	binaryName     = "openspec"
	waitDelay      = 500 * time.Millisecond
)

// Errors a Runner returns. Others (for example *ExitError) may wrap them.
var (
	// ErrNotFound means there is no openspec binary to run.
	ErrNotFound = errors.New("openspec: binary not found")
	// ErrTimeout means the invocation did not finish in time and was killed.
	ErrTimeout = errors.New("openspec: timed out")
	// ErrOutputTooLarge means stdout passed MaxOutputBytes; the process was killed.
	ErrOutputTooLarge = errors.New("openspec: output too large")
)

// ExitError is a run that ended with a non-zero exit code. The CLI prints
// JSON diagnostics on stdout even then, so Runner returns stdout with it.
type ExitError struct{ Code int }

func (e *ExitError) Error() string { return fmt.Sprintf("openspec: exit status %d", e.Code) }

// Runner runs the OpenSpec CLI with fixed arguments in dir and returns its
// stdout. On an *ExitError it still returns the stdout it read. A Runner never
// uses a shell. Tests inject a fake; production uses ExecRunner.
type Runner interface {
	Run(ctx context.Context, dir string, args ...string) ([]byte, error)
}

// ExecRunner runs the real `openspec` found on PATH. The zero value is ready.
//
// Containment: fixed argv (the caller passes literals, never user text),
// no shell, stdin closed, stderr discarded, stdout capped at MaxOutputBytes,
// the context's deadline enforced with a kill of the whole process group
// (Unix), telemetry and update checks switched off, and a relative PATH entry is
// refused by exec.LookPath (Go's ErrDot, reported as ErrNotFound).
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	bin, err := exec.LookPath(binaryName)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Stdin = nil // /dev/null
	cmd.Stderr = nil
	// The CLI's PostHog telemetry and update check are off (NFR-10, SEC-10):
	// OPENSPEC_TELEMETRY=0 is the CLI's own switch, DO_NOT_TRACK=1 the
	// shared convention, OPENSPEC_NO_UPDATE_CHECK=1 stops the version check.
	cmd.Env = append(os.Environ(), "OPENSPEC_TELEMETRY=0", "DO_NOT_TRACK=1", "OPENSPEC_NO_UPDATE_CHECK=1", "NO_COLOR=1")
	cmd.WaitDelay = waitDelay
	out := &capped{limit: MaxOutputBytes}
	cmd.Stdout = out
	containProcess(cmd)
	err = cmd.Run()
	var ee *exec.ExitError
	switch {
	case out.exceeded:
		return nil, ErrOutputTooLarge
	case err == nil:
		return out.buf.Bytes(), nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%w: %v", ErrTimeout, ctx.Err())
	case errors.As(err, &ee):
		return out.buf.Bytes(), &ExitError{Code: ee.ExitCode()}
	default:
		return nil, fmt.Errorf("openspec: run: %w", err)
	}
}

// capped is an io.Writer that keeps at most limit bytes and reports a write
// error past it, which stops the process from filling memory.
type capped struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (c *capped) Write(p []byte) (int, error) {
	if c.buf.Len()+len(p) > c.limit {
		c.exceeded = true
		return 0, ErrOutputTooLarge
	}
	return c.buf.Write(p)
}
