package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Recovery is what OpenSession read back from an existing log.
type Recovery struct {
	// Events are the session's complete events in log order, for the
	// projector to fold. OpenSessionFunc leaves it nil and streams them.
	Events []event.Event
	// Recovered is the number of events recovered.
	Recovered int
	// LastID is the id of the last recovered event ("" for none). The
	// process-wide id generator was floored with it (event.FloorID).
	LastID string
	// FloorErr is the error event.FloorID returned for LastID, typically
	// one matching event.ErrFloorAhead; the store logged it and continued
	// without a floor.
	FloorErr error
	// TornBytes is the length of the torn final line removed from the file
	// (0 when the log ended with a newline).
	TornBytes int64
	// Skipped counts complete lines that were not returned. They stay in
	// the file.
	Skipped Skipped
}

// Session is the append handle of one session's log. Append, Flush and
// Close are meant for the session's pipeline goroutine; ReadAfter, Meta and
// Degraded may be called from any goroutine.
type Session struct {
	st  *Store
	id  string
	dir string

	degraded atomic.Bool
	cause    atomic.Pointer[failure] // first write or sync error

	// syncMu serialises sync: the flusher, Flush and Close never fsync or
	// write meta.json concurrently, and Flush returns only after a batch
	// the flusher already took is durable.
	syncMu sync.Mutex

	mu        sync.Mutex
	f         *os.File // nil when degraded at open or after Close
	size      int64    // bytes of complete lines in the file
	index     idIndex
	meta      Meta
	metaDirty bool
	pending   int // appended events not yet fsynced
	timer     stopper
	closed    bool
	metaWarn  bool          // meta.json failure already logged
	fsyncEst  time.Duration // recent flush overhead estimate (flushDelay)
	firstAt   time.Time     // when the oldest unsynced event was appended
	delayUsed time.Duration // the delay the current batch timer was armed with

	kick     chan struct{} // wakes the flusher; capacity 1
	done     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// OpenSession opens, or creates, the log of sessionID under
// Dir/sessions/<sessionID>/ and recovers it: complete lines are replayed in
// order, a torn final line is truncated away, lines over MaxLineBytes and
// lines that do not decode as this session's v0 events are skipped and
// counted, the id → offset index is built, meta.json is rewritten from the
// log, and event.FloorID is called with the last recovered id.
//
// sessionID must pass event.ValidIdent and must not be a name Windows
// aliases (a trailing "." or " ", or a device name such as CON or COM1, in
// any case and with any extension) (ErrInvalidSessionID). A session
// already open in this store, under the same id or one differing only in
// letter case, gives ErrSessionOpen or ErrCaseConflict, and so does an
// existing directory whose name differs only in case. These return a nil
// *Session.
//
// An I/O failure (unwritable or unsafe path) returns a degraded *Session
// together with the error: its Append drops events without blocking, and
// Recovery holds whatever could still be read, so the caller keeps running
// in memory.
//
// OpenSession collects the recovered events in Recovery.Events. A caller
// that folds them, such as the projector at server start, uses
// OpenSessionFunc instead, so the whole log is never held in memory
// (NFR-02).
func (s *Store) OpenSession(sessionID string) (*Session, Recovery, error) {
	var c collector
	sess, rec, err := s.OpenSessionFunc(sessionID, c.add)
	rec.Events = c.slice()
	return sess, rec, err
}

// collector gathers streamed events in fixed-size chunks, so collecting
// never copies what it already holds; slice makes one exact-size copy.
type collector struct {
	chunks [][]event.Event
	n      int
}

const collectChunk = 4096

func (c *collector) add(e event.Event) error {
	if c.n%collectChunk == 0 {
		c.chunks = append(c.chunks, make([]event.Event, 0, collectChunk))
	}
	last := len(c.chunks) - 1
	c.chunks[last] = append(c.chunks[last], e)
	c.n++
	return nil
}

func (c *collector) slice() []event.Event {
	if c.n == 0 {
		return nil
	}
	if len(c.chunks) == 1 {
		return c.chunks[0]
	}
	out := make([]event.Event, 0, c.n)
	for i, ch := range c.chunks {
		out = append(out, ch...)
		c.chunks[i] = nil // let each chunk go as soon as it is copied
	}
	return out
}

// OpenSessionFunc is OpenSession that streams each recovered event to fn,
// in log order, while the log is read, instead of collecting them:
// Recovery.Events stays nil and Recovery.Recovered counts them. Memory used
// by recovery is the id index (40 bytes per event) plus one read buffer,
// whatever the log size. fn runs before OpenSessionFunc returns and must
// not call back into the store for this session. If fn returns an error,
// recovery stops, nothing is repaired, the session is not opened (nil
// *Session), and the error is returned.
func (s *Store) OpenSessionFunc(sessionID string, fn func(event.Event) error) (*Session, Recovery, error) {
	if fn == nil {
		fn = func(event.Event) error { return nil }
	}
	if !validSessionName(sessionID) {
		return nil, Recovery{}, fmt.Errorf("%w: %q", ErrInvalidSessionID, sessionID)
	}
	sess := &Session{
		st:    s,
		id:    sessionID,
		dir:   filepath.Join(s.sessions, sessionID),
		index: newIDIndex(),
		meta:  newMeta(sessionID),
		kick:  make(chan struct{}, 1),
		done:  make(chan struct{}),
	}
	sess.wg.Add(1)
	go sess.flusher()

	// Reserve the id, then recover without holding the store lock, so a
	// large log does not stall other sessions. sess.mu is held until the
	// session is ready; Meta and ReadAfter callers wait on it.
	key := sessionKey(sessionID)
	s.mu.Lock()
	if cur, ok := s.open[key]; ok {
		s.mu.Unlock()
		sess.stopFlusher()
		if cur.id != sessionID {
			return nil, Recovery{}, fmt.Errorf("%w: %q and open session %q", ErrCaseConflict, sessionID, cur.id)
		}
		return nil, Recovery{}, fmt.Errorf("%w: %q", ErrSessionOpen, sessionID)
	}
	s.open[key] = sess
	sess.mu.Lock()
	s.mu.Unlock()

	rec, err := sess.open(fn)
	sess.mu.Unlock()
	if errors.Is(err, ErrCaseConflict) || errors.Is(err, ErrNotSessionDir) || errors.Is(err, errStopped) {
		s.forget(sess)
		sess.stopFlusher()
		return nil, Recovery{}, err
	}
	if err != nil {
		sess.fail("open", err)
	}
	return sess, rec, err
}

// stopFlusher ends the flusher goroutine and waits for it. It is safe to
// call more than once.
func (sess *Session) stopFlusher() {
	sess.stopOnce.Do(func() { close(sess.done) })
	sess.wg.Wait()
}

// forget removes sess from the open-session map if it is still there.
func (s *Store) forget(sess *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[sessionKey(sess.id)] == sess {
		delete(s.open, sessionKey(sess.id))
	}
}

// open prepares the directory and recovers the log. The caller holds
// sess.mu. On error the session is left without a write handle.
func (sess *Session) open(fn func(event.Event) error) (Recovery, error) {
	s := sess.st
	if s.unusable != nil {
		return Recovery{}, s.unusable
	}
	if _, err := s.findDir(sess.id); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Recovery{}, err
	}
	if err := checkAdoptable(sess.dir); err != nil {
		return Recovery{}, err
	}
	if err := ensureDir(sess.dir, false, true); err != nil {
		return Recovery{}, err
	}
	path := filepath.Join(sess.dir, logName)
	f, err := openChecked(path, os.O_RDWR|os.O_APPEND|os.O_CREATE, fileMode, false)
	if err != nil {
		if errors.Is(err, ErrUnsafePath) {
			return Recovery{}, err
		}
		// Not writable: replay what can be read, append nothing.
		rec, rerr := sess.recoverReadOnly(path, fn)
		if errors.Is(rerr, errStopped) {
			return rec, rerr
		}
		if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			return Recovery{}, fmt.Errorf("store: open %s: %w (read: %v)", path, err, rerr)
		}
		return rec, fmt.Errorf("store: open %s: %w", path, err)
	}
	if err := chmodFile(f, path, fileMode); err != nil {
		_ = f.Close()
		return Recovery{}, fmt.Errorf("store: chmod %s: %w", path, err)
	}
	rec, err := sess.recover(f, fn)
	if err != nil {
		_ = f.Close()
		return rec, err
	}
	sess.f = f
	sess.floor(&rec)
	if err := writeMeta(sess.dir, sess.meta); err != nil {
		sess.metaFailed(err)
	}
	if sess.size == 0 {
		sess.syncNew(f)
	}
	return rec, nil
}

// syncNew makes an empty, typically just created, log and its directory
// entry durable before the first event, so a crash cannot lose the file
// itself. It also takes the first fsync of a fresh file, which pays for its
// metadata and is several times slower than later ones, off the first
// batch's 100 ms budget. Best effort: a failure here is caught by the first
// batch fsync. It calls the OS directly, not the syncFile hook, because it
// is not part of the batch accounting.
func (sess *Session) syncNew(f *os.File) {
	_ = f.Sync()
	if d, err := openChecked(sess.dir, os.O_RDONLY|oNonBlock|oDirectory, 0, true); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// errStopped wraps the error a recovery callback returned.
var errStopped = errors.New("store: recovery stopped by the caller")

// recover replays f into the session and truncates a torn tail. f is read
// sequentially from its start; its offset does not matter for writes, which
// O_APPEND sends to the end.
func (sess *Session) recover(f *os.File, fn func(event.Event) error) (Recovery, error) {
	fi, err := f.Stat()
	if err != nil {
		return Recovery{}, fmt.Errorf("store: stat log: %w", err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Recovery{}, fmt.Errorf("store: seek log: %w", err)
	}
	rec, res, err := sess.replay(io.LimitReader(f, fi.Size()), fn)
	if errors.Is(err, errStopped) {
		return rec, err
	}
	if err != nil {
		return rec, fmt.Errorf("store: read log: %w", err)
	}
	if torn := fi.Size() - res.complete; torn > 0 {
		if err := f.Truncate(res.complete); err != nil {
			return rec, fmt.Errorf("store: truncate torn line: %w", err)
		}
		if err := sess.st.opts.syncFile(f); err != nil {
			return rec, fmt.Errorf("store: sync after truncate: %w", err)
		}
		rec.TornBytes = torn
	}
	sess.size = res.complete
	sess.logRecovery(rec)
	return rec, nil
}

// recoverReadOnly replays a log that cannot be opened for writing, without
// repairing it.
func (sess *Session) recoverReadOnly(path string, fn func(event.Event) error) (Recovery, error) {
	f, err := openChecked(path, os.O_RDONLY|oNonBlock, 0, false)
	if err != nil {
		return Recovery{}, err
	}
	defer f.Close()
	rec, res, err := sess.replay(f, fn)
	if err != nil {
		return rec, err
	}
	sess.size = res.complete
	sess.floor(&rec)
	sess.logRecovery(rec)
	return rec, nil
}

// replay streams the session's events from r to fn, building the index and
// the metadata as it goes.
func (sess *Session) replay(r io.Reader, fn func(event.Event) error) (Recovery, scanResult, error) {
	var rec Recovery
	sk, res, err := readEvents(r, 0, sess.id, func(e event.Event, end int64) error {
		sess.index.add(e.ID, end)
		sess.meta.observe(e)
		rec.Recovered++
		if err := fn(e); err != nil {
			return fmt.Errorf("%w: %w", errStopped, err)
		}
		return nil
	})
	rec.Skipped = sk
	rec.LastID = sess.meta.LastID
	return rec, res, err
}

// floor seeds the process-wide id generator with the last recovered id, so
// new ids sort after the log. A floor too far ahead of the clock (a corrupt
// or hostile line) is logged and ignored.
func (sess *Session) floor(rec *Recovery) {
	if rec.LastID == "" {
		return
	}
	if err := sess.st.opts.floor(rec.LastID); err != nil {
		rec.FloorErr = err
		sess.st.log.Warn("store: id floor refused, continuing without it", "session", sess.id, "err", err)
	}
}

func (sess *Session) logRecovery(rec Recovery) {
	if rec.TornBytes > 0 || rec.Skipped.Total() > 0 {
		sess.st.log.Warn("store: recovered log with discarded lines",
			"session", sess.id, "events", rec.Recovered, "torn_bytes", rec.TornBytes,
			"too_long", rec.Skipped.TooLong, "corrupt", rec.Skipped.Corrupt,
			"unsupported", rec.Skipped.Unsupported, "foreign", rec.Skipped.Foreign)
	}
}

// ID returns the session id.
func (sess *Session) ID() string { return sess.id }

// Degraded reports whether the session's log can no longer be written.
func (sess *Session) Degraded() bool { return sess.degraded.Load() }

// Meta returns the session's current metadata.
func (sess *Session) Meta() Meta {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.meta.clone()
}

// failure is the first error that degraded a session.
type failure struct{ err error }

// degradedErr is ErrDegraded wrapping the first cause.
func (sess *Session) degradedErr() error {
	if c := sess.cause.Load(); c != nil {
		return fmt.Errorf("%w: %w", ErrDegraded, c.err)
	}
	return ErrDegraded
}

// fail marks the session and the store degraded, logging the first cause.
func (sess *Session) fail(op string, err error) {
	sess.cause.CompareAndSwap(nil, &failure{err: fmt.Errorf("%s: %w", op, err)})
	if sess.degraded.CompareAndSwap(false, true) {
		sess.st.log.Warn("store: session log unwritable, continuing in memory", "session", sess.id, "op", op, "err", err)
	}
	sess.st.degraded.Store(true)
}

func (sess *Session) metaFailed(err error) {
	if !sess.metaWarn {
		sess.metaWarn = true
		sess.st.log.Warn("store: meta.json not updated", "session", sess.id, "err", err)
	}
}

// Append writes e as one line at the end of the log with a single write
// call; it is durable within FlushInterval (the batch fsync starts early
// enough to finish inside it, see flushDelay) or as soon as FlushEvents are
// pending, whichever comes first (NFR-06). It never waits for fsync.
//
// e must belong to this session and carry a canonical id
// (ErrInvalidEvent), and its encoding must fit MaxLineBytes
// (ErrEventTooLarge); both leave the session healthy. Once a write or sync
// has failed the session is Degraded and Append returns ErrDegraded at once
// without touching the disk.
func (sess *Session) Append(e event.Event) error {
	if e.SessionID != sess.id || !event.ValidID(e.ID) {
		return ErrInvalidEvent
	}
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("store: encode event: %w", err)
	}
	if len(line) > MaxLineBytes {
		return ErrEventTooLarge
	}
	line = append(line, '\n')

	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return ErrClosed
	}
	if sess.f == nil || sess.Degraded() {
		return ErrDegraded
	}
	n, err := sess.st.opts.writeFile(sess.f, line)
	if err == nil && n != len(line) {
		err = io.ErrShortWrite
	}
	if err != nil {
		// Drop any partial line so later readers see only whole ones.
		if n > 0 {
			_ = sess.f.Truncate(sess.size)
		}
		sess.fail("write", err)
		return fmt.Errorf("%w: %w", ErrDegraded, err)
	}
	sess.size += int64(len(line))
	sess.index.add(e.ID, sess.size)
	sess.meta.observe(e)
	sess.metaDirty = true
	sess.pending++
	if sess.pending == 1 {
		sess.firstAt = time.Now()
	}
	switch {
	case sess.pending >= sess.st.opts.FlushEvents:
		sess.poke()
	case sess.timer == nil:
		sess.delayUsed = sess.flushDelay()
		sess.timer = sess.st.opts.afterFunc(sess.delayUsed, sess.poke)
	}
	return nil
}

// initialFsyncEstimate is the fsync duration assumed before the first one
// has been measured: about a fresh file's F_FULLFSYNC on a laptop SSD.
const initialFsyncEstimate = 10 * time.Millisecond

// fsyncMargin is added to the overhead estimate as headroom for outliers:
// on a laptop SSD F_FULLFSYNC takes 4-7 ms, with spikes to 10-15 ms under
// host load. 10 ms keeps every event durable within the interval while a
// 200 events/s stream still batches about one fsync per 85-90 ms.
const fsyncMargin = 10 * time.Millisecond

// flushDelay is how long after the first unsynced append the batch timer
// fires. NFR-06 bounds the time to durable, not to the start of fsync, so
// the delay leaves room for the flush overhead: how late the timer and the
// flusher actually start (macOS coalesces timers by a few milliseconds)
// plus the fsync itself. It is the interval minus the recent overhead
// estimate and fsyncMargin, at most half the interval off. Caller holds mu.
func (sess *Session) flushDelay() time.Duration {
	return flushDelayFor(sess.st.opts.FlushInterval, sess.fsyncEst)
}

func flushDelayFor(interval, est time.Duration) time.Duration {
	if est <= 0 {
		est = initialFsyncEstimate
	}
	budget := est + fsyncMargin
	if half := interval / 2; budget > half {
		budget = half
	}
	return interval - budget
}

// observeFlush folds one measured flush overhead into the estimate: a
// larger one raises it at once, smaller ones lower it by 1/4 of the gap
// each, so one quick flush does not shrink the budget. Caller holds mu.
func (sess *Session) observeFlush(d time.Duration) {
	if d > sess.st.opts.FlushInterval {
		d = sess.st.opts.FlushInterval
	}
	if d >= sess.fsyncEst {
		sess.fsyncEst = d
		return
	}
	sess.fsyncEst -= (sess.fsyncEst - d) / 4
}

// poke wakes the flusher without blocking.
func (sess *Session) poke() {
	select {
	case sess.kick <- struct{}{}:
	default:
	}
}

// flusher is the session's fsync goroutine. It runs until Close.
func (sess *Session) flusher() {
	defer sess.wg.Done()
	for {
		select {
		case <-sess.kick:
			sess.sync()
		case <-sess.done:
			return
		}
	}
}

// sync fsyncs pending appends and rewrites meta.json. Appends continue
// while it runs: fsync does not hold mu. Calls are serialised by syncMu,
// held across the fsync and the meta.json write. It returns the error of
// its own fsync only.
func (sess *Session) sync() error {
	sess.syncMu.Lock()
	defer sess.syncMu.Unlock()
	sess.mu.Lock()
	n := sess.pending
	sess.pending = 0
	if sess.timer != nil {
		sess.timer.Stop()
		sess.timer = nil
	}
	f, meta, dirty := sess.f, sess.meta.clone(), sess.metaDirty
	firstAt, delay := sess.firstAt, sess.delayUsed
	sess.metaDirty = false
	sess.mu.Unlock()

	if f == nil || sess.Degraded() || (n == 0 && !dirty) {
		return nil
	}
	if n > 0 {
		start := time.Now()
		err := sess.st.opts.syncFile(f)
		end := time.Now()
		if err != nil {
			sess.fail("sync", err)
			return fmt.Errorf("%w: sync: %w", ErrDegraded, err)
		}
		// Overhead past the delay: timer lateness plus fsync. A batch
		// flushed early (count trigger, Flush) only measures its fsync.
		overhead := max(end.Sub(start), end.Sub(firstAt)-delay)
		sess.mu.Lock()
		sess.observeFlush(overhead)
		sess.mu.Unlock()
	}
	if dirty {
		if err := writeMeta(sess.dir, meta); err != nil {
			sess.mu.Lock()
			sess.metaFailed(err)
			sess.mu.Unlock()
		}
	}
	return nil
}

// Flush fsyncs pending appends now and updates meta.json. It returns only
// when every event appended before the call is durable, including a batch
// the flusher was already syncing, or with an error matching ErrDegraded
// (wrapping the write or fsync failure) when they cannot be.
func (sess *Session) Flush() error {
	sess.mu.Lock()
	closed := sess.closed
	sess.mu.Unlock()
	if closed {
		return ErrClosed
	}
	if err := sess.sync(); err != nil {
		return err
	}
	if sess.Degraded() {
		return sess.degradedErr()
	}
	return nil
}

// ReadAfter returns the session's events after afterID in log order, or all
// of them when afterID is empty or unknown (FR-83). It collects
// ReadAfterFunc's events; SSE resume streams with ReadAfterFunc instead.
func (sess *Session) ReadAfter(afterID string) ([]event.Event, error) {
	var out []event.Event
	err := sess.ReadAfterFunc(afterID, func(e event.Event) error {
		out = append(out, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ReadAfterFunc streams the session's events after afterID, in log order,
// to fn (all of them when afterID is empty or not in the log). It looks the
// offset up in the index and reads through positioned reads on the
// session's own descriptor, so it neither reopens the path nor blocks
// appends; it holds one read buffer and one decode batch at a time. An
// error from fn stops the read and is returned. A Close during the read
// gives ErrClosed.
func (sess *Session) ReadAfterFunc(afterID string, fn func(event.Event) error) error {
	sess.mu.Lock()
	f, size, off := sess.f, sess.size, sess.index.offsetAfter(afterID)
	closed := sess.closed
	sess.mu.Unlock()
	if closed {
		return ErrClosed
	}
	if f == nil {
		return sess.degradedErr()
	}
	_, _, err := readEvents(io.NewSectionReader(f, off, size-off), off, sess.id, func(e event.Event, _ int64) error {
		return fn(e)
	})
	if errors.Is(err, os.ErrClosed) {
		return ErrClosed
	}
	return err
}

// has reports whether id is in the session's index.
func (sess *Session) has(id string) (bool, error) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return false, ErrClosed
	}
	return sess.index.offsetAfter(id) > 0, nil
}

// Close syncs pending appends, writes meta.json, closes the log, and
// releases the session id so it can be opened again.
func (sess *Session) Close() error {
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return nil
	}
	sess.closed = true
	if sess.timer != nil {
		sess.timer.Stop()
		sess.timer = nil
	}
	sess.mu.Unlock()

	sess.stopFlusher()
	err := sess.sync()

	sess.mu.Lock()
	f := sess.f
	sess.f = nil
	sess.mu.Unlock()
	if f != nil {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("store: close log: %w", cerr)
		}
	}

	sess.st.forget(sess)
	return err
}

// checkAdoptable reports ErrNotSessionDir when dir exists, is not empty,
// and holds neither events.jsonl nor meta.json: such a directory belongs to
// something else, and opening a session there would write into it, chmod
// it, and later let retention delete it. A missing or empty directory, or
// one with either file, is fine; an unsafe entry is left to ensureDir.
func checkAdoptable(dir string) error {
	if err := checkPath(dir, true); err != nil {
		return nil // missing (created next) or unsafe (refused by ensureDir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("store: read %s: %w", dir, err)
	}
	if len(entries) == 0 {
		return nil
	}
	if holdsSessionFile(dir) {
		return nil
	}
	return fmt.Errorf("%w: %s holds neither %s nor %s", ErrNotSessionDir, dir, logName, metaName)
}

// holdsSessionFile reports whether dir has an events.jsonl or a meta.json
// entry (of any type: an unsafe one is refused later, when it is opened).
func holdsSessionFile(dir string) bool {
	for _, n := range []string{logName, metaName} {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			return true
		}
	}
	return false
}
