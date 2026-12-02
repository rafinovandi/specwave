package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/demo"
)

// demoLabel names the demo in the start line, where replay names its file.
const demoLabel = "bundled demo session"

type demoOptions struct {
	speed int
	port  int // 0 picks a free port: a demo never takes a live server's port or its hooks
}

// runDemo is "specwave demo [--speed n] [--port n] [--open]", also reached as
// "specwave --demo" (what `npx @santekno/specwave --demo` runs) and
// "specwave serve --demo" (TRD §4.1, §7.1, FR-73). It serves the bundled demo
// session (internal/demo) read-only on loopback through the replay path, so
// it is played as any recorded session is (FR-72, ADR-058): it reads no hook,
// runs no OpenSpec CLI, reads no transcript, makes no outbound request, and
// writes no file. It stops on interrupt.
func runDemo(ctx context.Context, e env, args []string) int {
	opts, flagValues, code, ok := parseDemoFlags(args, e.stderr)
	if !ok {
		return code
	}
	cfg, warnings, err := config.Load(config.Options{Dir: e.dir, Environ: e.environ, Flags: flagValues})
	if err != nil {
		fmt.Fprintf(e.stderr, "%s demo: invalid configuration:\n", brand.Name)
		for _, line := range strings.Split(err.Error(), "\n") {
			fmt.Fprintf(e.stderr, "  %s\n", line)
		}
		return configExit(err)
	}
	cfgLog := slog.New(slog.NewTextHandler(e.stderr, nil))
	for _, w := range warnings {
		cfgLog.Warn(w.String(), "key", w.Key, "source", string(w.Origin.Source))
	}

	defer limitReplayMemory()()
	rec, skipped, err := api.ScanRecording(demo.Log(), demo.Size())
	switch {
	case err != nil:
		fmt.Fprintf(e.stderr, "%s demo: the %s cannot be read: %v\n", brand.Name, demoLabel, err)
		return exitError
	case skipped > 0 || rec.Len() == 0:
		// A build fault: the embedded log is checked against the golden one.
		fmt.Fprintf(e.stderr, "%s demo: the %s is damaged (%d events, %d unreadable line(s))\n", brand.Name, demoLabel, rec.Len(), skipped)
		return exitError
	}
	return serveRecording(ctx, e, recordingServe{
		cmd: "demo", what: demoLabel, rec: rec, speed: opts.speed, port: opts.port, open: cfg.OpenBrowser, cfg: cfg,
	})
}

// parseDemoFlags parses the demo's command line. --open overrides
// open_browser as it does for serve and replay; the port is always the
// flag's (default 0), never the configured live-server port.
func parseDemoFlags(args []string, stderr io.Writer) (opts demoOptions, values []config.Flag, code int, ok bool) {
	flags := newFlagSet("demo", stderr)
	flags.Usage = func() {
		fmt.Fprintf(stderr, "Usage: %s demo [--speed 1|2|4|8] [--port n] [--open[=false]]\n"+
			"       %[1]s --demo [flags]\n"+
			"       %[1]s serve --demo [flags]\n\n"+
			"Serve the bundled demo session read-only on 127.0.0.1 and replay it in the dashboard.\n"+
			"It needs no agent, no OpenSpec CLI, and no network, and writes no file.\n\n", brand.Name)
		flags.PrintDefaults()
	}
	speed := flags.Int("speed", 1, "playback speed: 1, 2, 4, or 8")
	port := flags.Int("port", 0, "TCP port on 127.0.0.1 (0 picks a free port)")
	flags.Bool("open", false, "open the dashboard link in the browser; without it open_browser applies")
	if err := flags.Parse(args); err != nil {
		return opts, nil, flagExit(err), false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "%s demo: unexpected argument %q; the demo takes no file (use %s replay <events.jsonl>)\n",
			brand.Name, flags.Arg(0), brand.Name)
		return opts, nil, exitUsage, false
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "open" {
			values = append(values, config.Flag{Key: config.KeyOpenBrowser, Name: "--open", Value: f.Value.String()})
		}
	})
	if !validReplaySpeed(*speed) {
		fmt.Fprintf(stderr, "%s demo: --speed %d is not one of 1, 2, 4, 8\n", brand.Name, *speed)
		return opts, nil, exitUsage, false
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintf(stderr, "%s demo: --port %d is out of range 0-65535\n", brand.Name, *port)
		return opts, nil, exitUsage, false
	}
	return demoOptions{speed: *speed, port: *port}, values, exitOK, true
}

// serveDemoFlag reports whether serve's arguments ask for the demo
// ("--demo" or "-demo", alone or with a true value) and returns the
// arguments without that flag, for runDemo. It reads them as the flag
// package does: it stops at "--" or at the first argument that is not a
// flag, and skips the value of a flag that takes one. "--demo=false" and a
// value that is not a boolean stay in place for serve's own parser.
func serveDemoFlag(args []string) (rest []string, demo bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || len(a) < 2 || a[0] != '-' {
			break
		}
		name := strings.TrimPrefix(a[1:], "-")
		if name == "" || name[0] == '-' || name[0] == '=' {
			break // bad syntax: serve's parser reports it
		}
		name, value, hasValue := strings.Cut(name, "=")
		switch name {
		case "port", "host", "speed":
			if !hasValue {
				i++ // its value is the next argument
			}
		case "demo":
			if hasValue {
				if on, err := strconv.ParseBool(value); err != nil || !on {
					continue // false, or not a boolean: serve's parser reads it
				}
			}
			return append(append([]string(nil), args[:i]...), args[i+1:]...), true
		}
	}
	return args, false
}
