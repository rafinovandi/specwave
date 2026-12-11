package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/doctor"
)

// statusChange is one change and its current stage in `status --json`:
// the furthest stage in workflow order that has started (status other than
// queued), with that stage's status; both "" before any stage started.
type statusChange struct {
	ID     string `json:"id"`
	Stage  string `json:"stage"`
	Status string `json:"status"`
}

// statusSession is the current session in `status --json`.
type statusSession struct {
	ID     string `json:"id"`
	Events int    `json:"events"`
}

// statusReport is the stable JSON form of `specwave status --json`
// (FR-90, TRD §7.1). It never holds the token (SEC-02): url is the
// dashboard address without the fragment.
type statusReport struct {
	Running bool   `json:"running"`
	Port    int    `json:"port"`
	PID     int    `json:"pid"`
	Version string `json:"version"`
	// Outdated: the running server is older than this binary, by SemVer
	// order with both versions parsing (replace-older-server, design D7;
	// additive, false when not running).
	Outdated bool           `json:"outdated"`
	URL      string         `json:"url"`
	Session  *statusSession `json:"session"`
	Changes  []statusChange `json:"changes"`
}

// statusDetail fetches the current session and its changes from a running
// server through the token-gated GET /v1/state and GET /v1/sessions, with
// the token from .specwave/run/token (user decision 2026-12-01, option C;
// ADR-051). A nil session with a nil error means the server has no
// session yet. Tests replace it.
var statusDetail = fetchStatusDetail

// runStatus reports whether this project's server runs, where, and what it
// shows (TRD §7.1). It only reads: a stale record is reported as not
// running and left in place, and nothing is started (FR-05).
func runStatus(ctx context.Context, e env, args []string) int {
	flags := newFlagSet("status", e.stderr)
	asJSON := flags.Bool("json", false, "print one JSON object")
	if err := flags.Parse(args); err != nil {
		return flagExit(err)
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(e.stderr, "%s status: unexpected argument %q\n", brand.Name, flags.Arg(0))
		return exitUsage
	}
	rep := statusReport{Changes: []statusChange{}}
	p := pathsFor(e.dir)
	s, d := inspectServer(ctx, p)
	var detailErr error
	code := exitOK
	if d.ReadErr != nil {
		// doctor's server health reason for the same record: no path, no
		// host (change fix-security-nits, design D1; SEC-05).
		fmt.Fprintf(e.stderr, "%s status: %s\n", brand.Name, doctor.ServerHealth(d).Reason)
		code = exitError
	}
	if d.Healthy {
		rep.Running, rep.Port, rep.PID, rep.Version, rep.URL = true, s.Port, s.PID, d.Version, s.url()
		rep.Outdated = d.Outdated
		sess, changes, err := statusDetail(ctx, p, s)
		if err != nil {
			detailErr = err
		} else if sess != nil {
			rep.Session = sess
			if changes != nil {
				rep.Changes = changes
			}
		}
	}
	if *asJSON {
		if err := writeStatusJSON(e.stdout, rep); err != nil {
			return exitError
		}
		return code
	}
	writeStatusText(e.stdout, rep, d, detailErr)
	return code
}

// sessionCause is how the session line shows a failed session read, with
// no path, host, or token (change fix-security-nits, design D1; SEC-05):
// the fixed texts of this command and the route errors as they are, a
// token file error as "the token file cannot be used: " and an error of
// .specwave/ or .specwave/run as "the runtime directory cannot be used: ",
// each with its cause by doctor's rule, and any other error by doctor's
// rule alone.
func sessionCause(err error) string {
	var re *routeError
	var te *tokenFileError
	switch {
	case errors.Is(err, errTokenNotServers):
		return errTokenNotServers.Error()
	case errors.Is(err, errNotLoopback):
		return errNotLoopback.Error()
	case errors.Is(err, errHostNotLocal):
		return errHostNotLocal.Error() + "; the token is sent only to loopback"
	case errors.As(err, &re):
		return re.Error()
	case errors.As(err, &te) && te.dir:
		return "the runtime directory cannot be used: " + doctor.Cause(te.err)
	case errors.As(err, &te):
		return "the token file cannot be used: " + doctor.Cause(te.err)
	}
	return doctor.Cause(err)
}

func writeStatusJSON(w io.Writer, rep statusReport) error {
	b, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func writeStatusText(w io.Writer, rep statusReport, d doctor.Server, detailErr error) {
	if !rep.Running && errors.Is(d.ReadErr, doctor.ErrRecordUnchecked) {
		// The recorded server may run: serve would keep the record and
		// refuse to start, so no start hint (change fix-security-nits).
		fmt.Fprintf(w, "%s: not confirmed: the server record could not be checked\ncheck it with: %s\n", brand.Name, doctor.ReportFix)
		return
	}
	if !rep.Running {
		why := "no server is running for this project"
		if d.Recorded && d.ReadErr == nil {
			why = fmt.Sprintf("the server recorded for this project (pid %d) is not running", d.PID)
		}
		fmt.Fprintf(w, "%s: not running: %s\nstart it with: %s\n", brand.Name, why, doctor.StartFix)
		return
	}
	fmt.Fprintf(w, "%s: running\n", brand.Name)
	fmt.Fprintf(w, "  version:   %s\n", rep.Version)
	if rep.Outdated {
		// Both versions parsed (olderVersion), so d.Binary is printable.
		fmt.Fprintf(w, "  outdated:  the binary is %s; run %q to replace this server\n", d.Binary, doctor.ReplaceFix)
	}
	fmt.Fprintf(w, "  pid:       %d\n", rep.PID)
	fmt.Fprintf(w, "  port:      %d\n", rep.Port)
	fmt.Fprintf(w, "  dashboard: %s (run \"%s\" for a signed-in tab)\n", rep.URL, doctor.StartFix)
	if detailErr != nil {
		fmt.Fprintf(w, "  session:   unknown: %s\n", sessionCause(detailErr))
		return
	}
	if rep.Session == nil {
		fmt.Fprintf(w, "  session:   none yet\n")
		return
	}
	fmt.Fprintf(w, "  session:   %s (%d events)\n", rep.Session.ID, rep.Session.Events)
	if len(rep.Changes) == 0 {
		fmt.Fprintf(w, "  changes:   none\n")
		return
	}
	fmt.Fprintf(w, "  changes:\n")
	for _, c := range rep.Changes {
		if c.Stage == "" {
			fmt.Fprintf(w, "    %s  not started\n", c.ID)
			continue
		}
		fmt.Fprintf(w, "    %s  %s (%s)\n", c.ID, c.Stage, c.Status)
	}
}
