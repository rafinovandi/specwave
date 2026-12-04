package main

import (
	"context"
	"fmt"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/doctor"
)

// doctorVersion runs `<tool> --version`; tests replace it.
var doctorVersion = doctor.RunVersion

// runDoctor runs every installation check and prints one line per check,
// with one remediation command per failure (FR-05, TRD §7.1). It exits 1
// when a check failed and 0 otherwise; warnings never fail (FR-26). It only
// reads (design.md).
func runDoctor(ctx context.Context, e env, args []string) int {
	flags := newFlagSet("doctor", e.stderr)
	if err := flags.Parse(args); err != nil {
		return flagExit(err)
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(e.stderr, "%s doctor: unexpected argument %q\n", brand.Name, flags.Arg(0))
		return exitUsage
	}
	h, ok := api.DoctorHarness(api.DefaultHarness)
	if !ok {
		fmt.Fprintf(e.stderr, "%s doctor: no checks for harness %q\n", brand.Name, api.DefaultHarness)
		return exitError
	}
	results := doctor.Run(ctx, doctorChecks(e, h))
	if err := doctor.Write(e.stdout, results); err != nil {
		return exitError
	}
	return doctor.ExitCode(results)
}

// doctorChecks is the check table, in the order of the design's system
// flow: harness, OpenSpec, port, hooks, runtime file modes, server.
func doctorChecks(e env, h doctor.Harness) []doctor.Check {
	p := pathsFor(e.dir)
	cfg, _, cfgErr := config.Load(config.Options{Dir: e.dir, Environ: e.environ})
	if cfgErr != nil {
		cfg = config.Default()
	}
	var srv doctor.Server
	srvDone := false
	server := func(ctx context.Context) doctor.Server {
		if !srvDone {
			_, srv = inspectServer(ctx, p)
			srvDone = true
		}
		return srv
	}
	return []doctor.Check{
		{Name: doctor.NameHarness, Run: func(ctx context.Context) doctor.Result {
			out, err := doctorVersion(ctx, h.CLI)
			return doctor.HarnessVersion(h, out, err)
		}},
		{Name: doctor.NameOpenSpec, Run: func(ctx context.Context) doctor.Result {
			out, err := doctorVersion(ctx, doctor.OpenSpecCLI)
			return doctor.OpenSpecVersion(out, err)
		}},
		{Name: doctor.NamePort, Run: func(ctx context.Context) doctor.Result {
			r := doctor.Port(cfg.Port, probePort(ctx, cfg.Port, server(ctx)))
			if cfgErr != nil && r.Status == doctor.Pass {
				r.Status = doctor.Warn
				// The load error is not printed: it names the absolute
				// path of .specwave/config.yaml and can quote a key or a
				// value of that file, which a cloned repository chooses
				// (SEC-05, fix-doctor-reason-line D7).
				r.Reason += " (the configuration could not be read, so the default port was checked; " + brand.Name + " serve prints why)"
			}
			return r
		}},
		{Name: doctor.NameHooks, Run: func(ctx context.Context) doctor.Result {
			return doctor.Hooks(h, h.Wiring(h.ConfigDir(e.environ, homeDir(e.environ)), e.dir), cfg.Port)
		}},
		{Name: doctor.NameModes, Run: func(ctx context.Context) doctor.Result {
			return doctor.Modes(p.root)
		}},
		{Name: doctor.NameServer, Run: func(ctx context.Context) doctor.Result {
			return doctor.ServerHealth(server(ctx))
		}},
	}
}
