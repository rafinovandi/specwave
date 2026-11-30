package pipeline

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/store"
)

// Defaults (ARCHITECTURE §6).
const (
	// DefaultQueueSize is the capacity of the global ingest queue.
	DefaultQueueSize = 4096
	// DefaultSessionQueue is the inbox capacity of one session goroutine.
	DefaultSessionQueue = 1024
	// DefaultMaxSessions is how many sessions stay live at once. Opening one
	// more closes the least recently used, which reopens (and recovers from
	// its log) on its next event.
	DefaultMaxSessions = 256
	// DefaultNoteInterval is the shortest gap between two NoteQueueFull
	// notes for one session.
	DefaultNoteInterval = time.Second
)

// UnknownSession is the session of a note that belongs to no usable session
// (an oversized or unreadable hook body, a harness without an adapter). It
// equals the adapters' own placeholder, so such notes share one log.
const UnknownSession = "unknown"

// Note payload "type" values this package and the hook handler record
// (ARCHITECTURE §5 note types).
const (
	NoteQueueFull     = "queue_full"     // events dropped on a full queue; dropped, dropped_total
	NotePipelineError = "pipeline_error" // a stage panicked; stage
)

// Publisher receives each event after it is in the log (or, with a degraded
// store, in memory only) and folded into the session's State. It runs on the
// session goroutine and must not block: the SSE hub (add-state-stream-api)
// copies data into per-client buffers and drops slow clients. data is the
// event's canonical JSON line without the newline; it must not be modified.
type Publisher interface {
	Publish(e event.Event, data []byte)
}

// PublisherFunc adapts a function to Publisher.
type PublisherFunc func(e event.Event, data []byte)

// Publish calls f.
func (f PublisherFunc) Publish(e event.Event, data []byte) { f(e, data) }

// Enricher derives information from a session's events on that session's
// goroutine (ARCHITECTURE §6, §7.1, §7.2). Enrich returns the events to
// process in place of e: usually e itself, possibly with fields set (a
// parent id), followed by any events derived from it (msg.*, stage.*), each
// with its own event.NewID. Returning nothing drops e. It must not block on
// I/O; enrichers that do I/O run in their own goroutines and Submit.
type Enricher interface {
	Enrich(e event.Event) []event.Event
}

// EnricherFunc adapts a function to Enricher.
type EnricherFunc func(e event.Event) []event.Event

// Enrich calls f.
func (f EnricherFunc) Enrich(e event.Event) []event.Event { return f(e) }

// RedactFunc masks secrets in one event and reports whether masking failed
// (the event then holds the redactor's fail-closed form). It has the shape
// of redact.Redactor.Event (add-secret-redaction), adapted by internal/api.
type RedactFunc func(e event.Event) (masked event.Event, failed bool)

// Options configures New.
type Options struct {
	// Store is the event log. Nil runs every session in memory only.
	Store *store.Store
	// Enrichers builds the enrichers of one session, called once when the
	// session goroutine starts, in order. Each session gets its own
	// instances, so their state needs no locks.
	Enrichers []func(sessionID string) Enricher
	// Redact runs on every event after enrichment and before append and
	// publish; internal/api passes redact.Redactor.Event. Nil passes events
	// through unchanged, and internal/api then keeps content capture off (no
	// unmasked content reaches the log).
	Redact RedactFunc
	// Publisher receives appended, projected events. Nil discards.
	Publisher Publisher
	// Recovered, when set, is called on a session's goroutine once its log
	// has been folded into the projection at open (a server restart, or a
	// session reopened after eviction) and at least one event was
	// recovered, before any new event or snapshot of that session, with a
	// copy of the recovered State. It runs off the hook path, must not
	// block on I/O, and may Submit events, which follow the event that
	// opened the session. A panic in it is recovered, counted in
	// Stats.Panics, and logged; the session goes on. internal/api uses it
	// to reconcile the steering queue (add-steering-queue).
	Recovered func(sessionID string, st project.State)
	// QueueSize, SessionQueue, MaxSessions, NoteInterval: zero means the
	// Default value.
	QueueSize    int
	SessionQueue int
	MaxSessions  int
	NoteInterval time.Duration
	// Now stamps the notes this package makes. Nil means time.Now.
	Now func() time.Time
	// Logger receives warnings (store refusals, panics by stage). It never
	// receives event content. Nil discards.
	Logger *slog.Logger

	// Test seams (package tests only): stand-ins for the store's Append and
	// the projector, so a test can make those stages panic. Nil means
	// (*store.Session).Append and project.Apply.
	appendFn func(*store.Session, event.Event) error
	applyFn  func(project.State, event.Event) project.State
}

// Stats are the pipeline's counters since New.
type Stats struct {
	Accepted        uint64 // Submit calls that enqueued
	Dropped         uint64 // Submit calls refused (queue full or closed)
	Appended        uint64 // events written to the log
	AppendFailed    uint64 // appends the store refused (degraded, too large, unopened session)
	RedactionFailed uint64 // events whose redaction fell back to the fail-closed form
	Panics          uint64 // recovered panics in any stage
	Reassigned      uint64 // events given a fresh id to keep log order
	Truncated       uint64 // events shrunk to fit store.MaxLineBytes
	PeakSessions    uint64 // most session goroutines alive at once (at most MaxSessions)
}

// Pipeline is the running pipeline. Create it with New and stop it with
// Close. Its methods are safe for concurrent use.
type Pipeline struct {
	opts Options
	log  *slog.Logger

	subMu  sync.RWMutex // guards closed and the close of queue against Submit
	closed bool
	queue  chan event.Event
	warm   chan string

	dropMu sync.Mutex
	drops  map[string]*dropCount // per session since the last note; dispatcher drains it

	mu       sync.Mutex          // guards sessions for State; written by the dispatcher only
	sessions map[string]*session // live sessions

	// Dispatcher-only fields.
	tick uint64 // use counter for LRU eviction

	alive, peak atomic.Int64 // session goroutines running now, and at most

	wg   sync.WaitGroup // session goroutines
	done chan struct{}  // closed when the dispatcher has stopped everything

	accepted, dropped, appended, appendFailed atomic.Uint64
	redactFailed, panics, reassigned          atomic.Uint64
	truncated                                 atomic.Uint64
}

// dropCount is the drop tally of one session between two notes.
type dropCount struct {
	n       uint64
	harness string
}

// maxDropKeys bounds the per-session drop map; drops for further sessions
// are tallied under UnknownSession.
const maxDropKeys = 1024

// New starts a pipeline: its dispatcher runs until Close.
func New(opts Options) *Pipeline {
	if opts.QueueSize <= 0 {
		opts.QueueSize = DefaultQueueSize
	}
	if opts.SessionQueue <= 0 {
		opts.SessionQueue = DefaultSessionQueue
	}
	if opts.MaxSessions <= 0 {
		opts.MaxSessions = DefaultMaxSessions
	}
	if opts.NoteInterval <= 0 {
		opts.NoteInterval = DefaultNoteInterval
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	p := &Pipeline{
		opts:     opts,
		log:      log,
		queue:    make(chan event.Event, opts.QueueSize),
		warm:     make(chan string, 16),
		drops:    map[string]*dropCount{},
		sessions: map[string]*session{},
		done:     make(chan struct{}),
	}
	go p.dispatch()
	return p
}

// Submit enqueues e without waiting and reports whether it was accepted. A
// full queue or a closed pipeline drops e and counts the drop; a full queue
// also leads to a NoteQueueFull note for e's session (NFR-05).
func (p *Pipeline) Submit(e event.Event) bool {
	p.subMu.RLock()
	if p.closed {
		p.subMu.RUnlock()
		p.dropped.Add(1)
		return false
	}
	select {
	case p.queue <- e:
		p.subMu.RUnlock()
		p.accepted.Add(1)
		return true
	default:
	}
	p.subMu.RUnlock()
	p.dropped.Add(1)
	p.countDrop(e.SessionID, e.Harness)
	return false
}

func (p *Pipeline) countDrop(sessionID, harness string) {
	p.dropMu.Lock()
	defer p.dropMu.Unlock()
	d := p.drops[sessionID]
	if d == nil {
		if len(p.drops) >= maxDropKeys || !event.ValidIdent(sessionID) {
			sessionID = UnknownSession
			d = p.drops[sessionID]
		}
		if d == nil {
			d = &dropCount{}
			p.drops[sessionID] = d
		}
	}
	d.n++
	if d.harness == "" && event.ValidIdent(harness) {
		d.harness = harness
	}
}

// Warm asks the dispatcher to open sessionID (recovering its log into the
// projection) without an event, so State has it before its next event. It
// never waits and reports whether the request was taken.
func (p *Pipeline) Warm(sessionID string) bool {
	if !event.ValidIdent(sessionID) {
		return false
	}
	p.subMu.RLock()
	defer p.subMu.RUnlock()
	if p.closed {
		return false
	}
	select {
	case p.warm <- sessionID:
		return true
	default:
		return false
	}
}

// State returns a deep copy of sessionID's projection, taken on the session
// goroutine between two events, or false when the session is not live.
func (p *Pipeline) State(ctx context.Context, sessionID string) (project.State, bool) {
	p.mu.Lock()
	s := p.sessions[sessionID]
	p.mu.Unlock()
	if s == nil {
		return project.State{}, false
	}
	return s.snapshot(ctx)
}

// Sessions returns the ids of the live sessions, in no particular order.
func (p *Pipeline) Sessions() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.sessions))
	for id := range p.sessions {
		out = append(out, id)
	}
	return out
}

// Stats returns the counters.
func (p *Pipeline) Stats() Stats {
	return Stats{
		Accepted:        p.accepted.Load(),
		Dropped:         p.dropped.Load(),
		Appended:        p.appended.Load(),
		AppendFailed:    p.appendFailed.Load(),
		RedactionFailed: p.redactFailed.Load(),
		Panics:          p.panics.Load(),
		Reassigned:      p.reassigned.Load(),
		Truncated:       p.truncated.Load(),
		PeakSessions:    uint64(p.peak.Load()),
	}
}

// Close stops accepting events, processes everything already queued, closes
// every session's log (flushing it), and returns. It returns ctx.Err() if
// ctx ends first; the pipeline then finishes in the background. Close does
// not close Options.Store.
func (p *Pipeline) Close(ctx context.Context) error {
	p.subMu.Lock()
	if !p.closed {
		p.closed = true
		close(p.queue)
	}
	p.subMu.Unlock()
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// dispatch routes queued events to session goroutines until the queue is
// closed, then shuts every session down.
func (p *Pipeline) dispatch() {
	ticker := time.NewTicker(p.opts.NoteInterval)
	defer ticker.Stop()
	defer close(p.done)
	for {
		select {
		case e, ok := <-p.queue:
			if !ok {
				p.flushDrops()
				p.shutdown()
				return
			}
			p.route(e)
		case id := <-p.warm:
			p.sessionFor(id)
		case <-ticker.C:
			p.flushDrops()
		}
	}
}

// route hands e to its session, creating the session on its first event.
func (p *Pipeline) route(e event.Event) {
	id := e.SessionID
	if !event.ValidIdent(id) {
		id = UnknownSession
		e.SessionID = id
	}
	s := p.sessionFor(id)
	s.in <- e
}

// sessionFor returns the live session id, starting it when needed.
func (p *Pipeline) sessionFor(id string) *session {
	p.tick++
	if s := p.sessions[id]; s != nil {
		s.used = p.tick
		return s
	}
	if len(p.sessions) >= p.opts.MaxSessions {
		p.evictLRU()
	}
	s := newSession(p, id)
	s.used = p.tick
	p.mu.Lock()
	p.sessions[id] = s
	p.mu.Unlock()
	p.wg.Add(1)
	if n := p.alive.Add(1); n > p.peak.Load() {
		p.peak.Store(n) // only the dispatcher starts sessions
	}
	go s.run()
	return s
}

// evictLRU stops the least recently used live session and waits until it
// has drained its inbox and closed its log, so live sessions never exceed
// MaxSessions in goroutines or open files (an evicted session that kept
// draining beside new ones did not bound them). Only the dispatcher waits:
// Submit never does, and the global queue absorbs the wait, dropping and
// counting past its capacity as for any slow session. A later event for the
// victim reopens it and recovers its log.
func (p *Pipeline) evictLRU() {
	var victim *session
	for _, s := range p.sessions {
		if victim == nil || s.used < victim.used {
			victim = s
		}
	}
	if victim == nil {
		return
	}
	p.mu.Lock()
	delete(p.sessions, victim.id)
	p.mu.Unlock()
	close(victim.in)
	<-victim.done
}

// flushDrops records one NoteQueueFull note per session that lost events
// since the last call. The note goes straight to the session, never through
// the full queue.
func (p *Pipeline) flushDrops() {
	p.dropMu.Lock()
	drops := p.drops
	if len(drops) == 0 {
		p.dropMu.Unlock()
		return
	}
	p.drops = map[string]*dropCount{} // drops is now ours alone
	p.dropMu.Unlock()
	total := p.dropped.Load()
	for id, d := range drops {
		n := p.note(id, d.harness, map[string]any{
			"type":          NoteQueueFull,
			"dropped":       d.n,
			"dropped_total": total,
		})
		p.route(n)
	}
}

// shutdown closes every session inbox and waits for the goroutines.
func (p *Pipeline) shutdown() {
	p.mu.Lock()
	live := p.sessions
	p.sessions = map[string]*session{}
	p.mu.Unlock()
	for _, s := range live {
		close(s.in)
	}
	p.wg.Wait()
}

// note builds a note event of this package for sessionID.
func (p *Pipeline) note(sessionID, harness string, payload map[string]any) event.Event {
	return Note(sessionID, harness, p.opts.Now(), payload)
}
