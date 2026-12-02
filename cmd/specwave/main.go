// Command specwave runs the local Specwave dashboard server for one project.
//
// Subcommands: serve, stop, hook, status, doctor, replay, export, version (TRD §7.1). The binary name comes from
// internal/brand.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/santekno/specwave/internal/brand"
)

// Set at build time with -ldflags "-X main.version=… -X main.commit=… -X main.date=…".
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// Exit codes.
const (
	exitOK    = 0
	exitError = 1 // runtime failure: port taken, I/O error, server did not come up
	exitUsage = 2 // bad command line, refused bind
)

// env is everything a subcommand needs from the outside world, so tests can
// run commands in-process against a temporary project directory.
type env struct {
	dir     string    // project directory; .specwave/ is created here
	exe     string    // path of this binary, re-executed by serve --detach
	environ []string  // process environment for config.Load; nil in tests means empty
	stdin   io.Reader // hook payload; nil reads as empty
	stdout  io.Writer
	stderr  io.Writer
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	e := env{environ: os.Environ(), stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}
	var err error
	if e.dir, err = os.Getwd(); err != nil {
		if len(os.Args) > 1 && os.Args[1] == "hook" {
			os.Exit(exitOK) // the forwarder fails open, silently (FR-06)
		}
		fmt.Fprintf(os.Stderr, "%s: cannot determine the current directory: %v\n", brand.Name, err)
		os.Exit(exitError)
	}
	if e.exe, err = os.Executable(); err != nil {
		e.exe = os.Args[0]
	}
	code := run(ctx, e, os.Args[1:])
	stop()
	os.Exit(code)
}

// run dispatches to a subcommand and returns the process exit code.
func run(ctx context.Context, e env, args []string) int {
	if len(args) == 0 {
		usage(e.stderr)
		return exitUsage
	}
	switch cmd, rest := args[0], args[1:]; cmd {
	case "serve":
		if demoArgs, ok := serveDemoFlag(rest); ok {
			return runDemo(ctx, e, demoArgs) // serve --demo (FR-73)
		}
		return runServe(ctx, e, rest)
	case "stop":
		return runStop(ctx, e, rest)
	case "hook":
		return runHook(ctx, e, rest)
	case "status":
		return runStatus(ctx, e, rest)
	case "doctor":
		return runDoctor(ctx, e, rest)
	case "replay":
		return runReplay(ctx, e, rest)
	case "export":
		return runExport(ctx, e, rest)
	case "demo", "--demo", "-demo": // --demo is what `npx @santekno/specwave --demo` passes (TRD §4.1)
		return runDemo(ctx, e, rest)
	case "version":
		return runVersion(e, rest)
	case "help", "-h", "-help", "--help":
		usage(e.stdout)
		return exitOK
	default:
		fmt.Fprintf(e.stderr, "%s: unknown command %q\n\n", brand.Name, cmd)
		usage(e.stderr)
		return exitUsage
	}
}

func usage(w io.Writer) {
	n := brand.Name
	fmt.Fprintf(w, `Usage: %[1]s <command> [flags]

Commands:
  serve     start the server for this project, or attach to the running one
  stop      stop the server for this project
  hook      forward one hook payload from stdin to this project's server
  status    show whether this project's server runs, and where
  doctor    diagnose the installation; one fix per failed check
  replay    serve a recorded events file read-only and replay it in the dashboard
  export    write a session as an offline HTML page and an events file (redacted by default)
  demo      serve the bundled demo session read-only; needs no agent (also --demo)
  version   print version, commit, and build date

Run "%[1]s <command> -h" for the flags of a command.
`, n)
}
