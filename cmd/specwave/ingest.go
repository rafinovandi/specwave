package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/santekno/specwave/internal/api"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/enrich/transcript"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/store"
)

// startIngest opens the event store at store.dir, loads or creates the
// content-hash key, and starts the hook-ingest pipeline (ARCHITECTURE §6,
// §9). Nothing here stops the server: an unusable store runs in memory
// (degraded), an unusable key means no hashes, and both are logged without
// the key itself. transcripts are the context meter's formats (meterFormats;
// nil runs no meter). pub receives every appended, projected event (the SSE
// hub, add-state-stream-api); nil discards. It never returns a nil Ingest;
// the store it returns is the one the pipeline writes (owned by the Ingest,
// closed by its Close), or nil when the pipeline runs without one.
func startIngest(projectDir string, paths runtimePaths, cfg config.Config, transcripts map[string]transcript.Format, logger *slog.Logger, pub pipeline.Publisher) (*api.Ingest, *store.Store) {
	key, replaced, err := loadHashKey(paths.hashKey)
	if err != nil {
		logger.Warn("content hashes disabled: no usable hash key", "err", err)
		key = nil
	} else if replaced {
		logger.Warn("hash key file held no key and was replaced; earlier hashes are not comparable", "path", paths.hashKey)
	}
	dir := confinedStoreDir(projectDir, cfg, logger)
	st, err := store.Open(store.Options{Dir: dir, Keep: cfg.Store.Keep, Logger: logger})
	if err != nil {
		logger.Warn("event store unusable; sessions run in memory only", "dir", dir, "err", err)
	}
	in, err := api.NewIngest(api.IngestOptions{Config: cfg, HashKey: key, Store: st, Transcripts: transcripts, Publisher: pub, Logger: logger, Stage: stage.New(stage.Options{ProjectDirs: projectDirNames(projectDir)}),
		OpenSpec: &api.OpenSpecOptions{
			PollInterval: time.Duration(cfg.OpenSpec.PollSeconds) * time.Second,
			ProjectDirs:  projectDirNames(projectDir),
		}})
	if err != nil {
		// Only a broken adapter registry gets here; keep hooks failing open.
		logger.Error("hook ingest not started", "err", err)
		_ = st.Close()
		in, _ = api.NewIngest(api.IngestOptions{Config: cfg, Publisher: pub, Logger: logger})
		return in, nil
	}
	warmLatest(in.Pipeline(), st, logger)
	return in, st
}

// meterFormats returns the context meter's transcript formats for the user
// running serve (add-context-meter, ARCHITECTURE §7.3): the harness
// transcript roots under the home directory, or under a directory the
// harness's own environment variable names. With neither there is no
// format, and every meter stays hidden (FR-52).
func meterFormats() map[string]transcript.Format {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return api.TranscriptFormats(home, os.Getenv)
}

// projectDirNames returns the spellings of the project directory a hook's cwd
// may use: as the server knows it and with symlinks resolved (on macOS a
// temp or home directory is reached through a symlink), for the stage
// detector's confinement of payload cwds.
func projectDirNames(projectDir string) []string {
	names := []string{projectDir}
	if r, err := filepath.EvalSymlinks(projectDir); err == nil && r != projectDir {
		names = append(names, r)
	}
	return names
}

// storeDir resolves store.dir against the project directory (TRD §7.3).
func storeDir(projectDir, dir string) string {
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Join(projectDir, dir)
}

// confinedStoreDir returns the store directory to open. A store.dir that
// comes from the project file (.specwave/config.yaml, which a cloned
// repository can carry and which serve reads when the plugin's SessionStart
// hook starts it, with no user action) is used only when its
// symlink-resolved path lies strictly inside the symlink-resolved project
// directory; otherwise one warning is logged and the default ./.specwave is
// used, so repository content cannot make serve chmod, prune, or write a
// directory elsewhere (SEC-05, ARCHITECTURE §11). A value from the user
// file, the environment, or a flag is the user's own choice and is used as
// given. The path is checked before the store opens it: a process writing
// in the project tree at that moment could swap in a symlink (a static
// repository cannot); closing that needs directory-fd-relative opens
// (accepted residual risk, ARCHITECTURE §11).
func confinedStoreDir(projectDir string, cfg config.Config, logger *slog.Logger) string {
	dir := storeDir(projectDir, cfg.Store.Dir)
	o, _ := cfg.Origin("store.dir")
	if o.Source != config.SourceProject {
		return dir
	}
	inside, err := withinDir(projectDir, dir)
	if inside {
		return dir
	}
	def := storeDir(projectDir, config.Default().Store.Dir)
	logger.Warn("store.dir from the project configuration is outside the project; using the default instead",
		"origin", o.String(), "default", def, "err", err)
	return def
}

// withinDir reports whether path, with every symlink in its longest
// existing prefix resolved, lies strictly inside root (also resolved). A
// path equal to root is not inside. Both are absolute or relative to the
// same working directory.
func withinDir(root, path string) (bool, error) {
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, err
	}
	p, err := resolveExisting(path)
	if err != nil {
		return false, err
	}
	rel, err := filepath.Rel(r, p)
	if err != nil {
		return false, err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return false, nil
	}
	return true, nil
}

// resolveExisting resolves symlinks in the longest existing prefix of path
// and appends the missing rest unchanged (it holds no "..": path is clean).
func resolveExisting(path string) (string, error) {
	p := filepath.Clean(path)
	rest := ""
	for {
		r, err := filepath.EvalSymlinks(p)
		if err == nil {
			return filepath.Join(r, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if _, lerr := os.Lstat(p); lerr == nil {
			// p exists but does not resolve: a dangling symlink, whose
			// target could be created later. Refuse it.
			return "", fmt.Errorf("resolve %s: %s is a dangling symbolic link", path, p)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", fmt.Errorf("resolve %s: no existing prefix", path)
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// warmLatest recovers the most recently active session into memory, so its
// state is there before its next hook (ARCHITECTURE §6 "Recovery at
// start"). Other sessions recover on their first new event.
func warmLatest(p *pipeline.Pipeline, st *store.Store, logger *slog.Logger) {
	metas, err := st.List()
	if err != nil || len(metas) == 0 {
		return
	}
	latest := metas[0]
	for _, m := range metas[1:] {
		if m.LastTS.After(latest.LastTS) {
			latest = m
		}
	}
	if !p.Warm(latest.SessionID) {
		logger.Warn("could not recover the latest session at start", "session", latest.SessionID)
	}
}
