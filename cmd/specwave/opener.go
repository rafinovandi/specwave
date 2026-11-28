package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"time"

	"github.com/santekno/specwave/internal/brand"
)

// openerWait is how long openBrowser waits for the opener to report failure.
// An opener still running after that is assumed to have launched a browser.
const openerWait = 3 * time.Second

// openerCommand names the program that opens link in the default browser.
func openerCommand(goos, link string) (name string, args []string) {
	switch goos {
	case "darwin":
		return "open", []string{link}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", link}
	case "linux", "freebsd", "openbsd", "netbsd", "dragonfly", "solaris", "illumos":
		return "xdg-open", []string{link}
	}
	return "", nil
}

// openBrowser opens link in the default browser. Errors never contain the
// link, since they are printed. Tests replace it; the real opener must never
// run in tests (TestMain installs a failing stub).
var openBrowser = func(_ context.Context, link string) error {
	name, args := openerCommand(runtime.GOOS, link)
	if name == "" {
		return fmt.Errorf("no browser opener is known for %s", runtime.GOOS)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return fmt.Errorf("%s was not found", name)
	}
	// Not CommandContext: cancelling serve must not kill a browser that the
	// opener launched in the foreground (some xdg-open setups do).
	cmd := exec.Command(path, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s could not be started", name)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return fmt.Errorf("%s exited with status %d", name, ee.ExitCode())
		}
		if err != nil {
			return fmt.Errorf("%s failed", name)
		}
		return nil
	case <-time.After(openerWait):
		return nil
	}
}

// openDashboard prints the dashboard link to stdout and opens it. A browser
// that cannot be opened is a one-line note on stderr, never a failure
// (spec: Browser cannot be opened). The link goes only to the terminal.
func openDashboard(ctx context.Context, e env, link string) {
	fmt.Fprintf(e.stdout, "%s dashboard: %s\n", brand.Name, link)
	if err := openBrowser(ctx, link); err != nil {
		fmt.Fprintf(e.stderr, "%s: could not open the browser (%v); open the link above\n", brand.Name, err)
	}
}
