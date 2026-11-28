package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"

	"github.com/santekno/specwave/internal/brand"
)

func runVersion(e env, args []string) int {
	flags := newFlagSet("version", e.stderr)
	if err := flags.Parse(args); err != nil {
		return flagExit(err)
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(e.stderr, "%s version: unexpected argument %q\n", brand.Name, flags.Arg(0))
		return exitUsage
	}
	writeVersion(e.stdout, version, commit, date)
	return exitOK
}

// writeVersion prints one line: name, version, commit, build date, Go runtime.
func writeVersion(w io.Writer, version, commit, date string) {
	fmt.Fprintf(w, "%s %s (commit %s, built %s, %s %s/%s)\n",
		brand.Name, version, commit, date, runtime.Version(), runtime.GOOS, runtime.GOARCH)
}

// newFlagSet returns a FlagSet that reports errors instead of exiting.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(brand.Name+" "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// flagExit maps a FlagSet parse error to an exit code; -h is not a failure.
func flagExit(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	return exitUsage
}
