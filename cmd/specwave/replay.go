package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"os"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
)

// replaySpeeds are the playback speeds the dashboard offers (FR-72). The
// dashboard treats anything else as 1, so the command refuses it instead.
var replaySpeeds = []int{1, 2, 4, 8}

type replayOptions struct {
	file  string
	speed int
	port  int  // 0 picks a free port, so a live server on 4777 is never in the way
	open  bool // open the link in the browser
}

// runReplay is "specwave replay <events.jsonl> [--speed n] [--port n] [--open]"
// (TRD §7.1, FR-72): it serves the recorded session read-only on loopback and
// prints the dashboard link, whose fragment carries the token and the speed.
// It writes no file, so nothing is left to clean up and no live session is
// touched; it stops on interrupt.
func runReplay(ctx context.Context, e env, args []string) int {
	opts, flagValues, code, ok := parseReplayFlags(args, e.stderr)
	if !ok {
		return code
	}
	cfg, warnings, err := config.Load(config.Options{Dir: e.dir, Environ: e.environ, Flags: flagValues})
	if err != nil {
		fmt.Fprintf(e.stderr, "%s replay: invalid configuration:\n", brand.Name)
		for _, line := range strings.Split(err.Error(), "\n") {
			fmt.Fprintf(e.stderr, "  %s\n", line)
		}
		return configExit(err)
	}
	opts.open = cfg.OpenBrowser
	cfgLog := slog.New(slog.NewTextHandler(e.stderr, nil))
	for _, w := range warnings {
		cfgLog.Warn(w.String(), "key", w.Key, "source", string(w.Origin.Source))
	}

	defer limitReplayMemory()() // the scan decodes every line too
	rec, file, skipped, err := readRecording(opts.file)
	if err != nil {
		fmt.Fprintf(e.stderr, "%s replay: %v\n", brand.Name, err)
		return exitError
	}
	defer file.Close() // after serveRecording below has stopped the server
	if skipped > 0 {
		fmt.Fprintf(e.stderr, "%s replay: %s: skipped %d unreadable line(s)\n", brand.Name, opts.file, skipped)
	}

	return serveRecording(ctx, e, recordingServe{
		cmd: "replay", what: opts.file, rec: rec, speed: opts.speed, port: opts.port, open: opts.open, cfg: cfg,
	})
}

// recordingServe is what serveRecording serves and how.
type recordingServe struct {
	cmd   string // the command named in messages: "replay" or "demo"
	what  string // the recording named in the start line: a path or a label
	rec   *api.Recording
	speed int  // the playback speed carried by the link (FR-72)
	port  int  // 0 picks a free port
	open  bool // open the link in the browser
	cfg   config.Config
}

// serveRecording serves a recording read-only on 127.0.0.1 (api.Options.Replay,
// ADR-058) under a fresh token, prints where, and prints the dashboard link,
// whose fragment carries the token and the speed, or opens it. It stops on
// interrupt. `specwave replay` and `specwave demo` share it, so the demo is
// played exactly as any recorded session is (FR-72, FR-73).
func serveRecording(ctx context.Context, e env, s recordingServe) int {
	ln, err := net.Listen("tcp", net.JoinHostPort(defaultHost, strconv.Itoa(s.port)))
	if err != nil {
		fmt.Fprintf(e.stderr, "%s %s: listen on %s:%d: %v\n", brand.Name, s.cmd, defaultHost, s.port, err)
		return exitError
	}
	token, err := newToken()
	if err != nil {
		_ = ln.Close()
		fmt.Fprintf(e.stderr, "%s %s: %v\n", brand.Name, s.cmd, err)
		return exitError
	}
	port := ln.Addr().(*net.TCPAddr).Port
	logger := slog.New(slog.NewTextHandler(e.stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	srv := newHTTPServer(api.NewHandler(api.Options{
		Version: version, PID: os.Getpid(), Port: port, Token: token, Logger: logger, Config: s.cfg,
		Replay: s.rec,
	}), logger)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	link := dashboardLink(port, token) + "&replay=" + strconv.Itoa(s.speed)
	fmt.Fprintf(e.stdout, "%s %s: %s, %d events, read-only at http://%s:%d/ (Ctrl-C to stop)\n",
		brand.Name, s.cmd, s.what, s.rec.Len(), defaultHost, port)
	if s.open {
		openDashboard(ctx, e, link)
	} else {
		fmt.Fprintf(e.stdout, "%s dashboard: %s\n", brand.Name, link)
	}

	code := exitOK
	select {
	case <-ctx.Done():
	case err := <-served:
		fmt.Fprintf(e.stderr, "%s %s: server failed: %v\n", brand.Name, s.cmd, err)
		code = exitError
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close() // an open stream must not hold the exit
	}
	return code
}

// parseReplayFlags parses the command line. Flags may come before or after
// the file, as in the TRD example "replay run.events.jsonl --speed 4". The
// --open flag overrides open_browser, like serve; the port is always the
// flag's (default 0), never the configured live-server port.
func parseReplayFlags(args []string, stderr io.Writer) (opts replayOptions, values []config.Flag, code int, ok bool) {
	flags := newFlagSet("replay", stderr)
	flags.Usage = func() {
		fmt.Fprintf(stderr, "Usage: %s replay <events.jsonl> [--speed 1|2|4|8] [--port n] [--open[=false]]\n\n", brand.Name)
		flags.PrintDefaults()
	}
	speed := flags.Int("speed", 1, "playback speed: 1, 2, 4, or 8")
	port := flags.Int("port", 0, "TCP port on 127.0.0.1 (0 picks a free port)")
	flags.Bool("open", false, "open the dashboard link in the browser; without it open_browser applies")

	var files []string
	for rest := args; ; {
		if err := flags.Parse(rest); err != nil {
			return opts, nil, flagExit(err), false
		}
		if flags.NArg() == 0 {
			break
		}
		files = append(files, flags.Arg(0))
		rest = flags.Args()[1:]
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "open" {
			values = append(values, config.Flag{Key: config.KeyOpenBrowser, Name: "--open", Value: f.Value.String()})
		}
	})
	switch {
	case len(files) == 0:
		fmt.Fprintf(stderr, "%s replay: missing the events file; usage: %s replay <events.jsonl> [--speed n]\n", brand.Name, brand.Name)
		return opts, nil, exitUsage, false
	case len(files) > 1:
		fmt.Fprintf(stderr, "%s replay: unexpected argument %q; give one events file\n", brand.Name, files[1])
		return opts, nil, exitUsage, false
	}
	if !validReplaySpeed(*speed) {
		fmt.Fprintf(stderr, "%s replay: --speed %d is not one of 1, 2, 4, 8\n", brand.Name, *speed)
		return opts, nil, exitUsage, false
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintf(stderr, "%s replay: --port %d is out of range 0-65535\n", brand.Name, *port)
		return opts, nil, exitUsage, false
	}
	return replayOptions{file: files[0], speed: *speed, port: *port}, values, exitOK, true
}

func validReplaySpeed(n int) bool {
	for _, s := range replaySpeeds {
		if s == n {
			return true
		}
	}
	return false
}

// maxRecordingBytes bounds the file replay serves. The server holds only a
// 16-byte index entry per valid line (api.Recording), so even a file of
// minimum-size lines stays well inside NFR-02 (RSS < 150 MB); a larger file is
// refused rather than scanned (at the smallest valid line, about 120 bytes,
// the index is then 35 MB). A 100k-event session with 1 KiB payloads is
// 127 MB.
const maxRecordingBytes = 256 << 20

// replayMemoryLimit is the soft limit of the Go runtime's memory in a replay
// process. A canonical line (a store log, an export, a golden) is framed from
// its own bytes with no decoding, but any other line is decoded and encoded
// again for each stream request, and ten clients then allocate hundreds of MB
// per second of short-lived data; the collector alone lets that overshoot (a
// 100k-event, 1 KiB-payload recording reached 250 MB resident with 10
// clients, against 78 MB with this limit). What the process holds for good is
// small (the index, the fold, buffers), so the limit makes the collector keep
// up and never throttles it. It is a backstop: under a busy CPU it does not
// bound the peak by itself, so canonical lines skip the garbage altogether.
const replayMemoryLimit = 64 << 20

// limitReplayMemory applies replayMemoryLimit unless the user set a limit
// (GOMEMLIMIT) and returns the function that restores the previous one.
func limitReplayMemory() (restore func()) {
	prev := debug.SetMemoryLimit(-1)
	if prev != math.MaxInt64 {
		return func() {}
	}
	debug.SetMemoryLimit(replayMemoryLimit)
	return func() { debug.SetMemoryLimit(prev) }
}

// readRecording opens an events file and scans it once (api.ScanRecording):
// the returned Recording reads the file again for every stream request, so
// the caller closes the returned file only after the server has stopped. A
// line that is skipped is counted. A file that is missing, not a regular
// file, too large, or holds no valid event is an error that names it.
func readRecording(path string) (rec *api.Recording, f *os.File, skipped int, err error) {
	f, err = os.Open(path)
	if err != nil {
		var pe *fs.PathError
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, nil, 0, fmt.Errorf("%s: no such file", path)
		case errors.As(err, &pe):
			return nil, nil, 0, fmt.Errorf("%s: cannot open: %v", path, pe.Err)
		}
		return nil, nil, 0, fmt.Errorf("%s: cannot open: %v", path, err)
	}
	fail := func(err error) (*api.Recording, *os.File, int, error) {
		_ = f.Close()
		return nil, nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		return fail(fmt.Errorf("%s: cannot read: %v", path, err))
	}
	if !fi.Mode().IsRegular() {
		return fail(fmt.Errorf("%s: not a regular file", path))
	}
	if fi.Size() > maxRecordingBytes {
		return fail(fmt.Errorf("%s: larger than %d MiB, too big to replay", path, maxRecordingBytes>>20))
	}
	rec, skipped, err = api.ScanRecording(f, fi.Size())
	if err != nil {
		return fail(fmt.Errorf("%s: cannot read: %v", path, err))
	}
	if rec.Len() == 0 {
		if skipped > 0 {
			return fail(fmt.Errorf("%s: no valid events (%d unreadable line(s))", path, skipped))
		}
		return fail(fmt.Errorf("%s: no valid events (the file is empty)", path))
	}
	return rec, f, skipped, nil
}
