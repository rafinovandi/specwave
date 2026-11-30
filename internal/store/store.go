package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Defaults (NFR-06, TRD §8).
const (
	DefaultFlushInterval = 100 * time.Millisecond
	DefaultFlushEvents   = 256
	DefaultRetention     = 30 * 24 * time.Hour
)

// sessionsDir is the directory under Options.Dir that holds one directory
// per session.
const sessionsDir = "sessions"

// Errors returned by the store. I/O failures are wrapped and also leave the
// store or session Degraded.
var (
	ErrInvalidSessionID = errors.New("store: invalid session id")
	ErrCaseConflict     = errors.New("store: a session directory differing only in letter case exists")
	ErrSessionOpen      = errors.New("store: session already open")
	ErrDegraded         = errors.New("store: degraded, event not written")
	ErrClosed           = errors.New("store: session closed")
	ErrEventTooLarge    = errors.New("store: event longer than MaxLineBytes")
	ErrInvalidEvent     = errors.New("store: event not for this session or without a canonical id")
	ErrNotFound         = errors.New("store: session not found")
	// ErrNotSessionDir: a session's directory exists, is not empty, and
	// holds neither events.jsonl nor meta.json, so it is not this store's
	// (store.dir may name a directory with other contents). It is never
	// adopted, written, chmodded, or pruned; the caller runs that session
	// in memory.
	ErrNotSessionDir = errors.New("store: directory exists and is not a session of this store")
)

// Options configures Open.
type Options struct {
	// Dir is store.dir, already resolved against the project directory.
	// Session logs live in Dir/sessions/<session_id>/.
	Dir string
	// Keep is store.keep: true disables the retention prune at Open.
	Keep bool
	// Retention is how old a session's last event may be before Open
	// prunes it. Zero means DefaultRetention.
	Retention time.Duration
	// FlushInterval bounds how long an appended event waits for fsync.
	// Zero means DefaultFlushInterval.
	FlushInterval time.Duration
	// FlushEvents is the pending-event count that triggers fsync at once.
	// Zero means DefaultFlushEvents.
	FlushEvents int
	// Now is the clock used only for retention. Nil means time.Now.
	Now func() time.Time
	// Logger receives warnings (degraded, pruned, skipped lines). It never
	// receives event content. Nil discards.
	Logger *slog.Logger

	// Test hooks; nil means the real implementation.
	afterFunc func(time.Duration, func()) stopper
	syncFile  func(*os.File) error
	writeFile func(*os.File, []byte) (int, error)
	floor     func(string) error
}

// stopper is the part of *time.Timer the flusher uses.
type stopper interface{ Stop() bool }

// Store is the event store for one store.dir. It is safe for concurrent use;
// each Session has a single writer (its pipeline goroutine).
type Store struct {
	opts     Options
	sessions string // Dir/sessions
	log      *slog.Logger

	degraded atomic.Bool
	unusable error // set by Open when the directories could not be prepared

	mu   sync.Mutex
	open map[string]*Session // keyed by lower-cased session id
}

// Open prepares Dir and Dir/sessions (mode 0700, refusing symlinks and
// foreign-owned entries) and, unless opts.Keep is set, prunes sessions whose
// last event is older than the retention period.
//
// Open always returns a usable *Store. When the directories cannot be
// prepared it also returns the error, and the store is Degraded: every
// session it opens is degraded and appends are dropped, so the caller keeps
// running in memory (ARCHITECTURE §15). A prune failure is only logged.
func Open(opts Options) (*Store, error) {
	if opts.FlushInterval <= 0 {
		opts.FlushInterval = DefaultFlushInterval
	}
	if opts.FlushEvents <= 0 {
		opts.FlushEvents = DefaultFlushEvents
	}
	if opts.Retention <= 0 {
		opts.Retention = DefaultRetention
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.afterFunc == nil {
		opts.afterFunc = func(d time.Duration, f func()) stopper { return time.AfterFunc(d, f) }
	}
	if opts.syncFile == nil {
		opts.syncFile = (*os.File).Sync
	}
	if opts.writeFile == nil {
		opts.writeFile = (*os.File).Write
	}
	if opts.floor == nil {
		opts.floor = event.FloorID
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	s := &Store{
		opts:     opts,
		sessions: filepath.Join(opts.Dir, sessionsDir),
		log:      log,
		open:     make(map[string]*Session),
	}
	if opts.Dir == "" {
		s.unusable = errors.New("store: empty store directory")
	} else if err := ensureDir(opts.Dir, true, false); err != nil {
		s.unusable = err
	} else if err := ensureDir(s.sessions, false, true); err != nil {
		s.unusable = err
	}
	if s.unusable != nil {
		s.degrade("open", s.unusable)
		return s, s.unusable
	}
	if !opts.Keep {
		removed, err := s.Prune()
		if err != nil {
			s.log.Warn("store: retention prune incomplete", "err", err)
		}
		if len(removed) > 0 {
			s.log.Info("store: pruned old sessions", "count", len(removed))
		}
	}
	return s, nil
}

// Degraded reports whether the store or any session it opened has failed
// to write. The API shows a banner and disables export while it is true.
func (s *Store) Degraded() bool { return s.degraded.Load() }

func (s *Store) degrade(op string, err error) {
	if s.degraded.CompareAndSwap(false, true) {
		s.log.Warn("store: degraded, continuing in memory", "op", op, "err", err)
	}
}

// SessionsDir returns Dir/sessions.
func (s *Store) SessionsDir() string { return s.sessions }

// findDir looks for the directory of sessionID under Dir/sessions by exact
// name. It returns ErrCaseConflict when only a name differing in letter case
// exists (macOS and Windows file systems are case-insensitive, so that
// directory would otherwise be shared), and fs.ErrNotExist when neither does.
func (s *Store) findDir(sessionID string) (string, error) {
	if s.unusable != nil {
		return "", s.unusable
	}
	entries, err := os.ReadDir(s.sessions)
	if err != nil {
		return "", fmt.Errorf("store: list %s: %w", s.sessions, err)
	}
	found, conflict := false, ""
	for _, e := range entries {
		switch name := e.Name(); {
		case name == sessionID:
			found = true
		case strings.EqualFold(name, sessionID):
			conflict = name
		}
	}
	if conflict != "" {
		return "", fmt.Errorf("%w: %q and %q", ErrCaseConflict, sessionID, conflict)
	}
	if !found {
		return "", fs.ErrNotExist
	}
	return filepath.Join(s.sessions, sessionID), nil
}

// sessionKey is the map key for an open session: ValidIdent ids are ASCII,
// so lower-casing folds exactly the names a case-insensitive file system
// would merge.
func sessionKey(id string) string { return strings.ToLower(id) }

// Prune removes session directories whose last event (meta.json last_ts,
// or the directory's modification time when meta.json is missing or has no
// timestamp) is older than the retention period. Open sessions, entries
// whose name is not a valid session id, and entries that are not this
// user's own plain directories are left alone. It returns the removed
// session ids, sorted.
//
// Each entry is decided and removed under the store lock, which
// OpenSession takes to reserve an id and Close to release it, so a session
// opened, appended to or closed while Prune runs is either skipped as open
// or judged on its new meta.json; it is never removed under a writer.
func (s *Store) Prune() ([]string, error) {
	if s.unusable != nil {
		return nil, s.unusable
	}
	entries, err := os.ReadDir(s.sessions)
	if err != nil {
		return nil, fmt.Errorf("store: list %s: %w", s.sessions, err)
	}
	cutoff := s.opts.Now().Add(-s.opts.Retention)
	var removed []string
	var errs []error
	for _, e := range entries {
		name := e.Name()
		if !validSessionName(name) {
			continue
		}
		switch ok, err := s.pruneOne(name, cutoff); {
		case err != nil:
			errs = append(errs, err)
		case ok:
			removed = append(removed, name)
		}
	}
	sort.Strings(removed)
	return removed, errors.Join(errs...)
}

// pruneOne removes session name if it is closed and its last event is
// before cutoff. It holds s.mu throughout (see Prune).
func (s *Store) pruneOne(name string, cutoff time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, open := s.open[sessionKey(name)]; open {
		return false, nil
	}
	dir := filepath.Join(s.sessions, name)
	fi, err := os.Lstat(dir)
	if err != nil {
		return false, nil // vanished
	}
	if err := checkEntry(dir, fi, true); err != nil {
		s.log.Warn("store: prune skipped an entry", "err", err)
		return false, nil
	}
	m, metaErr := readMeta(dir)
	if !isSessionDir(dir, name, m, metaErr) {
		// Not recognisably a session of this store (store.dir may name a
		// directory that holds other things): never removed.
		s.log.Warn("store: prune skipped a directory that holds no session log", "name", name)
		return false, nil
	}
	last := fi.ModTime()
	if metaErr == nil && !m.LastTS.IsZero() {
		last = m.LastTS
	}
	if !last.Before(cutoff) {
		return false, nil
	}
	// RemoveAll removes symlinks inside dir rather than following them.
	if err := os.RemoveAll(dir); err != nil {
		return false, fmt.Errorf("store: prune %s: %w", name, err)
	}
	return true, nil
}

// isSessionDir reports whether dir is recognisably a session directory of
// this store: it holds events.jsonl as a regular file owned by this user
// with one hard link, or a meta.json (already read into m, metaErr nil)
// whose session_id is name.
func isSessionDir(dir, name string, m Meta, metaErr error) bool {
	if err := checkPath(filepath.Join(dir, logName), false); err == nil {
		return true
	}
	return metaErr == nil && m.SessionID == name
}

// List returns the recorded sessions, newest first by first event time,
// then by id. Open sessions report their in-memory metadata; others read
// meta.json. A session whose meta.json is missing or unreadable is listed
// with only its SessionID set. A directory holding neither events.jsonl nor
// meta.json (an empty one, or one that is not this store's; see
// ErrNotSessionDir) is not listed, so nothing warms or opens it.
func (s *Store) List() ([]Meta, error) {
	if s.unusable != nil {
		return nil, s.unusable
	}
	entries, err := os.ReadDir(s.sessions)
	if err != nil {
		return nil, fmt.Errorf("store: list %s: %w", s.sessions, err)
	}
	var out []Meta
	for _, e := range entries {
		name := e.Name()
		if !validSessionName(name) {
			continue
		}
		if m, ok := s.openMeta(name); ok {
			out = append(out, m)
			continue
		}
		dir := filepath.Join(s.sessions, name)
		if err := checkPath(dir, true); err != nil {
			continue
		}
		if !holdsSessionFile(dir) {
			continue // not this store's (ErrNotSessionDir), or an empty directory
		}
		m, err := readMeta(dir)
		if err != nil || m.SessionID != name {
			m = Meta{V: MetaVersion, SessionID: name}
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].FirstTS.Equal(out[j].FirstTS) {
			return out[i].FirstTS.After(out[j].FirstTS)
		}
		return out[i].SessionID < out[j].SessionID
	})
	return out, nil
}

func (s *Store) openMeta(id string) (Meta, bool) {
	s.mu.Lock()
	sess, ok := s.open[sessionKey(id)]
	s.mu.Unlock()
	if !ok || sess.id != id {
		return Meta{}, false
	}
	return sess.Meta(), true
}

// ReadAfter returns the events of sessionID that follow afterID in log
// order, or all of them when afterID is empty or not in the log (FR-83). It
// collects ReadAfterFunc's events.
func (s *Store) ReadAfter(sessionID, afterID string) ([]event.Event, error) {
	var out []event.Event
	err := s.ReadAfterFunc(sessionID, afterID, func(e event.Event) error {
		out = append(out, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReadAfterFunc streams the events of sessionID that follow afterID, in
// log order, to fn: all of them when afterID is empty or not in the log
// (FR-83). An open session is read through its index and descriptor
// (Session.ReadAfterFunc). A closed session is read from disk in two
// passes: the first finds the line of afterID (lines that do not contain
// its bytes are not decoded), the second streams from just after it, so no
// event before the cut is held. Lines that are torn, too long, corrupt, of
// an unsupported version, or not this session's are skipped. An error from
// fn stops the read and is returned.
func (s *Store) ReadAfterFunc(sessionID, afterID string, fn func(event.Event) error) error {
	if sess, err := s.liveSession(sessionID); err != nil || sess != nil {
		if err != nil {
			return err
		}
		return sess.ReadAfterFunc(afterID, fn)
	}
	f, size, err := s.openClosedLog(sessionID)
	if err != nil || f == nil {
		return err
	}
	defer f.Close()
	var off int64
	if afterID != "" && event.ValidID(afterID) {
		off, err = findAfter(io.NewSectionReader(f, 0, size), sessionID, afterID)
		if err != nil {
			return fmt.Errorf("store: read %s: %w", sessionID, err)
		}
	}
	_, _, err = readEvents(io.NewSectionReader(f, off, size-off), off, sessionID, func(e event.Event, _ int64) error {
		return fn(e)
	})
	return err
}

// Has reports whether id is the id of an event in sessionID's log, so a
// reader can tell a resume point from an id ReadAfterFunc would treat as
// unknown (it then streams the whole log; /v1/stream asks the client to
// resynchronise instead, FR-83). An open, healthy session answers from its
// index; otherwise the log is scanned like ReadAfterFunc's first pass. It
// returns ErrNotFound when the session has no directory and false for an
// empty or non-canonical id.
func (s *Store) Has(sessionID, id string) (bool, error) {
	sess, err := s.liveSession(sessionID)
	if err != nil {
		return false, err
	}
	if sess != nil {
		if !event.ValidID(id) {
			return false, nil
		}
		return sess.has(id)
	}
	f, size, err := s.openClosedLog(sessionID)
	if err != nil || f == nil {
		return false, err
	}
	defer f.Close()
	if !event.ValidID(id) {
		return false, nil
	}
	off, err := findAfter(io.NewSectionReader(f, 0, size), sessionID, id)
	if err != nil {
		return false, fmt.Errorf("store: read %s: %w", sessionID, err)
	}
	return off > 0, nil
}

// liveSession returns sessionID's open session when it is healthy, nil when
// the session is closed or degraded (its log is then read from disk), or
// ErrInvalidSessionID.
func (s *Store) liveSession(sessionID string) (*Session, error) {
	if !validSessionName(sessionID) {
		return nil, ErrInvalidSessionID
	}
	s.mu.Lock()
	sess, ok := s.open[sessionKey(sessionID)]
	s.mu.Unlock()
	if ok && sess.id == sessionID && !sess.Degraded() {
		return sess, nil
	}
	return nil, nil
}

// openClosedLog opens the log of a session that is not open for writing and
// returns it with its size: a closed log does not grow, so readers use a
// fixed extent. A session without a directory gives ErrNotFound; one with a
// directory but no log gives a nil file and no error.
func (s *Store) openClosedLog(sessionID string) (*os.File, int64, error) {
	dir, err := s.findDir(sessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if err := checkPath(dir, true); err != nil {
		return nil, 0, err
	}
	f, err := openChecked(filepath.Join(dir, logName), os.O_RDONLY|oNonBlock, 0, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, fmt.Errorf("store: stat %s: %w", sessionID, err)
	}
	return f, fi.Size(), nil
}

// errFound stops findAfter's scan.
var errFound = errors.New("found")

// findAfter returns the offset just past the first line that decodes as
// sessionID's event afterID, or 0 when there is none. Only lines containing
// afterID's bytes are decoded.
func findAfter(r io.Reader, sessionID, afterID string) (int64, error) {
	needle := []byte(afterID)
	var off int64
	_, err := scanLines(r, 0, MaxLineBytes, func(line []byte, end int64) error {
		if !bytes.Contains(line, needle) {
			return nil
		}
		if e, f := decodeLine(line, sessionID); f == faultNone && e.ID == afterID {
			off = end
			return errFound
		}
		return nil
	})
	if errors.Is(err, errFound) {
		return off, nil
	}
	return 0, err
}

// Close closes every open session, syncing pending events.
func (s *Store) Close() error {
	s.mu.Lock()
	list := make([]*Session, 0, len(s.open))
	for _, sess := range s.open {
		list = append(list, sess)
	}
	s.mu.Unlock()
	var errs []error
	for _, sess := range list {
		if err := sess.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
