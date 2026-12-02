package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/santekno/specwave/internal/brand"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/export"
	"github.com/santekno/specwave/internal/store"
	"github.com/santekno/specwave/internal/web"
)

// latestSession is the --session value that picks the most recently active
// recorded session.
const latestSession = "latest"

type exportOptions struct {
	session        string // a session id or latestSession
	out            string // -o; "" means <name>-<session>.html in the current directory
	includeContent bool
}

// errNoSession reports that the store holds no session to export.
var errNoSession = errors.New("no recorded session")

// runExport is "specwave export [--session <id|latest>] [-o file]
// [--include-content]" (TRD §4.5, §7.1; FR-70, FR-71): it writes the HTML
// page and the events.jsonl of one recorded session, read from store.dir.
// It needs no running server and changes no session. Content (prompts, tool
// input and output, message bodies) is included only with
// --include-content, whatever export.redact says (FR-71, task 4.3).
// Exit 1 for an unknown session or an I/O error, 2 for a usage error.
func runExport(_ context.Context, e env, args []string) int {
	opts, code, ok := parseExportFlags(args, e.stderr)
	if !ok {
		return code
	}
	cfg, warnings, err := config.Load(config.Options{Dir: e.dir, Environ: e.environ})
	if err != nil {
		fmt.Fprintf(e.stderr, "%s export: invalid configuration:\n", brand.Name)
		for _, line := range strings.Split(err.Error(), "\n") {
			fmt.Fprintf(e.stderr, "  %s\n", line)
		}
		return configExit(err)
	}
	logger := slog.New(slog.NewTextHandler(e.stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	for _, w := range warnings {
		logger.Warn(w.String(), "key", w.Key, "source", string(w.Origin.Source))
	}
	if !cfg.Export.Redact && !opts.includeContent {
		// FR-71: export.redact: false never includes content by itself.
		fmt.Fprintf(e.stderr, "%s export: export.redact is false, but content needs --include-content; this export is redacted\n", brand.Name)
	}

	dir := confinedStoreDir(e.dir, cfg, logger)
	st, id, err := openExportSession(dir, opts.session, logger)
	if err != nil {
		fmt.Fprintf(e.stderr, "%s export: %v\n", brand.Name, err)
		return exitError
	}
	htmlPath, eventsPath := exportPaths(e.dir, opts.out, id)
	tmpl, built := web.ExportTemplate()
	n, size, err := writeExport(st, id, htmlPath, eventsPath, tmpl, export.Options{IncludeContent: opts.includeContent})
	if err != nil {
		fmt.Fprintf(e.stderr, "%s export: %v\n", brand.Name, err)
		return exitError
	}
	mode := "redacted"
	if opts.includeContent {
		mode = "with content, secrets masked"
	}
	fmt.Fprintf(e.stdout, "%s export: session %s, %d events (%s)\n  %s\n  %s\n", brand.Name, id, n, mode, htmlPath, eventsPath)
	if !built {
		fmt.Fprintf(e.stderr, "%s export: this binary was built without the dashboard bundle; the HTML page cannot show the session, the events file can be replayed\n", brand.Name)
	}
	if size > export.WarnBytes {
		fmt.Fprintf(e.stderr, "%s export: %s is %d MB; large exports open slowly\n", brand.Name, htmlPath, size>>20)
	}
	return exitOK
}

func parseExportFlags(args []string, stderr io.Writer) (opts exportOptions, code int, ok bool) {
	flags := newFlagSet("export", stderr)
	flags.Usage = func() {
		fmt.Fprintf(stderr, "Usage: %s export [--session <id|latest>] [-o file] [--include-content]\n\n", brand.Name)
		flags.PrintDefaults()
	}
	flags.StringVar(&opts.session, "session", latestSession, "session id to export, or latest")
	flags.StringVar(&opts.out, "o", "", "HTML file to write; the events go beside it as <name>.events.jsonl (default "+brand.Name+"-<session>.html)")
	flags.BoolVar(&opts.includeContent, "include-content", false, "include prompts, tool input and output, and message bodies (secrets stay masked)")
	if err := flags.Parse(args); err != nil {
		return opts, flagExit(err), false
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "%s export: unexpected argument %q\n", brand.Name, flags.Arg(0))
		flags.Usage()
		return opts, exitUsage, false
	}
	if opts.session != latestSession && !event.ValidIdent(opts.session) {
		fmt.Fprintf(stderr, "%s export: --session %q is not a session id\n", brand.Name, opts.session)
		return opts, exitUsage, false
	}
	if opts.out != "" && strings.HasSuffix(opts.out, string(filepath.Separator)) {
		fmt.Fprintf(stderr, "%s export: -o %q names a directory; give a file name\n", brand.Name, opts.out)
		return opts, exitUsage, false
	}
	return opts, exitOK, true
}

// openExportSession opens the store read-only in effect (no retention
// prune, Keep) and returns the session to export: the most recently active
// one for latest (as serve warms it), else the given id, which must be
// recorded. A store directory that does not exist is not created.
func openExportSession(dir, session string, logger *slog.Logger) (*store.Store, string, error) {
	if _, err := os.Lstat(filepath.Join(dir, "sessions")); errors.Is(err, fs.ErrNotExist) {
		if session == latestSession {
			return nil, "", fmt.Errorf("%w in %s", errNoSession, dir)
		}
		return nil, "", fmt.Errorf("session %q not found in %s", session, dir)
	}
	st, err := store.Open(store.Options{Dir: dir, Keep: true, Logger: logger})
	if err != nil {
		return nil, "", fmt.Errorf("open %s: %w", dir, err)
	}
	metas, err := st.List()
	if err != nil {
		return nil, "", err
	}
	if session == latestSession {
		if len(metas) == 0 {
			return nil, "", fmt.Errorf("%w in %s", errNoSession, dir)
		}
		latest := metas[0]
		for _, m := range metas[1:] {
			if m.LastTS.After(latest.LastTS) {
				latest = m
			}
		}
		return st, latest.SessionID, nil
	}
	for _, m := range metas {
		if m.SessionID == session {
			return st, session, nil
		}
	}
	return nil, "", fmt.Errorf("session %q not found in %s", session, dir)
}

// exportPaths returns the HTML and events paths: -o and, beside it, the
// same name with .events.jsonl in place of .html (run.html →
// run.events.jsonl), or <name>-<session>.html in the current directory.
func exportPaths(dir, out, session string) (htmlPath, eventsPath string) {
	if out == "" {
		out = brand.Name + "-" + session + ".html"
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(dir, out)
	}
	base := out
	if ext := filepath.Ext(out); strings.EqualFold(ext, ".html") || strings.EqualFold(ext, ".htm") {
		base = strings.TrimSuffix(out, ext)
	}
	return out, base + ".events.jsonl"
}

// writeExport writes both files through temporary files in their
// directories (mode 0600, renamed into place when complete), so a failed
// export leaves no partial file and never replaces a good one.
func writeExport(st *store.Store, session, htmlPath, eventsPath string, tmpl []byte, opts export.Options) (n int, size int64, err error) {
	if htmlPath == eventsPath {
		return 0, 0, fmt.Errorf("%s: the HTML and events files would be the same file", htmlPath)
	}
	htmlTmp, err := os.CreateTemp(filepath.Dir(htmlPath), "."+filepath.Base(htmlPath)+".*.tmp")
	if err != nil {
		return 0, 0, err
	}
	defer os.Remove(htmlTmp.Name()) // a no-op after the rename
	defer htmlTmp.Close()
	eventsTmp, err := os.CreateTemp(filepath.Dir(eventsPath), "."+filepath.Base(eventsPath)+".*.tmp")
	if err != nil {
		return 0, 0, err
	}
	defer os.Remove(eventsTmp.Name())
	defer eventsTmp.Close()

	hb, eb := bufio.NewWriterSize(htmlTmp, 1<<16), bufio.NewWriterSize(eventsTmp, 1<<16)
	w, err := export.NewWriter(hb, eb, tmpl, opts)
	if err != nil {
		return 0, 0, err
	}
	if err := st.ReadAfterFunc(session, "", w.Add); err != nil {
		return 0, 0, fmt.Errorf("read session %s: %w", session, err)
	}
	if err := w.Close(); err != nil {
		return 0, 0, err
	}
	for _, f := range []struct {
		b *bufio.Writer
		f *os.File
	}{{hb, htmlTmp}, {eb, eventsTmp}} {
		if err := f.b.Flush(); err != nil {
			return 0, 0, err
		}
		if err := f.f.Close(); err != nil {
			return 0, 0, err
		}
	}
	if err := os.Rename(eventsTmp.Name(), eventsPath); err != nil {
		return 0, 0, err
	}
	if err := os.Rename(htmlTmp.Name(), htmlPath); err != nil {
		return 0, 0, err
	}
	return w.Count(), w.Size(), nil
}
