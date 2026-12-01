package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/santekno/specwave/internal/enrich/openspec"
	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
)

// OpenSpecOptions turns on the OpenSpec reconciler (add-openspec-reconciler,
// ARCHITECTURE §7.1): one openspec.Poller per live session, started at the
// session's first event and stopped at session.end or shutdown. Its
// change.sync events enter the pipeline through Submit, like any other
// event, so they are redacted, appended, projected and published in order.
type OpenSpecOptions struct {
	// PollInterval is openspec.poll_seconds; zero means the default (5 s).
	PollInterval time.Duration
	// ProjectDirs are the spellings of the directory the server serves; the
	// CLI runs only in one of them. A session.start cwd (a hook payload that
	// needs no token) chooses among the spellings only when it equals one;
	// any other cwd, and a session whose cwd was never seen, runs the CLI in
	// the first project directory. Empty means no poller: the CLI reads
	// files in its working directory, so no payload may pick where it runs.
	ProjectDirs []string
	// MaxPollers bounds the live pollers (default 64); past it the least
	// recently active one is stopped.
	MaxPollers int
	// StartBurst and StartEvery rate-limit the start of new pollers (a token
	// bucket of StartBurst tokens, one more every StartEvery; defaults 8 and
	// 1 s), because each new session id in a hook that needs no token starts
	// one and each spawns the CLI. A session over the limit gets its poller
	// on a later event.
	StartBurst int
	StartEvery time.Duration

	// Test seams; nil means the production value.
	Runner   openspec.Runner
	Clock    openspec.Clock
	ListDirs openspec.DirLister
}

const (
	defaultMaxPollers = 64
	defaultStartBurst = 8
	defaultStartEvery = time.Second
)

// reconciler owns the pollers. It is both a pipeline enricher (it only
// observes: every event passes through unchanged) and the reader of the stage
// detector's reconcile requests.
type reconciler struct {
	o    OpenSpecOptions
	log  *slog.Logger
	pipe atomic.Pointer[pipeline.Pipeline]

	mu      sync.Mutex
	pollers map[string]*liveSession
	tick    uint64
	closed  bool
	tokens  float64           // new-poller bucket
	refill  time.Time         // when tokens was last topped up
	ended   map[string]uint64 // sessions whose session.end was seen, by sequence
	endedQ  []endedRec        // the same, oldest first
	endSeq  uint64
	now     func() time.Time

	wg sync.WaitGroup // Stop calls running off the session goroutine
}

// maxEnded bounds the set of ended session ids; the oldest is forgotten first.
// A forgotten id costs at most one stray poller, which the activity window and
// the poller cap already bound.
const maxEnded = 1024

type endedRec struct {
	id  string
	seq uint64
}

type liveSession struct {
	p    *openspec.Poller
	cwd  string
	used uint64
}

func newReconciler(o OpenSpecOptions, log *slog.Logger) *reconciler {
	if o.MaxPollers <= 0 {
		o.MaxPollers = defaultMaxPollers
	}
	if o.StartBurst <= 0 {
		o.StartBurst = defaultStartBurst
	}
	if o.StartEvery <= 0 {
		o.StartEvery = defaultStartEvery
	}
	r := &reconciler{o: o, log: log, pollers: map[string]*liveSession{}, ended: map[string]uint64{}, now: time.Now}
	r.tokens, r.refill = float64(o.StartBurst), r.now()
	return r
}

// allowStartLocked takes one token from the new-poller bucket.
func (r *reconciler) allowStartLocked() bool {
	now := r.now()
	if d := now.Sub(r.refill); d > 0 {
		r.tokens += float64(d) / float64(r.o.StartEvery)
		if limit := float64(r.o.StartBurst); r.tokens > limit {
			r.tokens = limit
		}
		r.refill = now
	}
	if r.tokens < 1 {
		return false
	}
	r.tokens--
	return true
}

// enricher returns the observing enricher. The pipeline builds one per
// session; they share this reconciler.
func (r *reconciler) enricher() pipeline.Enricher {
	return pipeline.EnricherFunc(func(e event.Event) []event.Event {
		r.observe(e)
		return []event.Event{e}
	})
}

// observe never panics out and never blocks on I/O: starting a poller
// spawns its goroutine and returns; stopping one happens off this goroutine.
func (r *reconciler) observe(e event.Event) {
	defer func() {
		if recover() != nil {
			r.log.Warn("openspec reconciler panicked; ignoring the event")
		}
	}()
	if e.SessionID == "" {
		return
	}
	// The poller's own change.sync events and the context meter's
	// usage.tokens events pass through here too; counting either as activity
	// would keep an idle session polling forever (the meter reads for a
	// moment after session.end, and a session it has never seen would get a
	// poller from its own output). The poller's note about an invalid change
	// name is its output too.
	if e.Kind == event.KindChangeSync || e.Kind == event.KindUsageTokens || isPollerNote(e) {
		return
	}
	if e.Kind == event.KindSessionEnd {
		r.end(e.SessionID)
		return
	}
	// A later event of an ended session (a late hook, the meter's trailing
	// reading) must not bring its poller back; only a new session.start
	// does.
	if e.Kind == event.KindSessionStart {
		r.revive(e.SessionID)
	} else if r.hasEnded(e.SessionID) {
		return
	}
	cwd := ""
	if e.Kind == event.KindSessionStart {
		var v struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(e.Payload, &v)
		cwd = v.Cwd
	}
	r.touch(e, cwd)
}

// isPollerNote reports whether e is the note the poller sends for a change
// name that is not a valid identifier (type invalid_identifier, source
// openspec). Other notes, including the adapter's own invalid_identifier,
// are ordinary session activity.
func isPollerNote(e event.Event) bool {
	if e.Kind != event.KindNote {
		return false
	}
	var v struct {
		Type   string `json:"type"`
		Source string `json:"source"`
	}
	if json.Unmarshal(e.Payload, &v) != nil {
		return false
	}
	return v.Type == "invalid_identifier" && v.Source == "openspec"
}

// resolveCwd picks the directory the CLI runs in: always one of the served
// project directory's spellings. The payload's cwd picks a spelling only
// when it equals one, and is otherwise ignored; it needs no token, and the
// CLI reads files in its working directory (a repository's bunfig.toml
// preload), so a payload must never choose where a program runs.
func (r *reconciler) resolveCwd(payloadCwd string) string {
	var first string
	for _, d := range r.o.ProjectDirs {
		if !filepath.IsAbs(d) {
			continue
		}
		d = filepath.Clean(d)
		if payloadCwd == d {
			return d
		}
		if first == "" {
			first = d
		}
	}
	return first
}

// touch records activity for the session, starting its poller on the first
// event. A session.start naming a different trusted cwd restarts the poller
// there (a resumed session may have moved).
func (r *reconciler) touch(e event.Event, payloadCwd string) {
	cwd := r.resolveCwd(payloadCwd)
	if cwd == "" {
		return
	}
	var stops []*openspec.Poller
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.tick++
	ls := r.pollers[e.SessionID]
	if ls != nil && payloadCwd != "" && ls.cwd != cwd {
		stops = append(stops, ls.p)
		delete(r.pollers, e.SessionID)
		ls = nil
	}
	if ls == nil {
		if !r.allowStartLocked() {
			// Over the start rate: this event starts nothing, a later one
			// of the session tries again. It evicts nothing either: a
			// refused start must not cost a live session its poller.
			r.mu.Unlock()
			for _, old := range stops {
				r.stopAsync(old)
			}
			r.log.Debug("openspec poller start rate-limited")
			return
		}
		if len(r.pollers) >= r.o.MaxPollers {
			if p := r.evictLocked(); p != nil {
				stops = append(stops, p)
			}
		}
		ls = &liveSession{cwd: cwd, p: r.newPoller(e, cwd)}
		r.pollers[e.SessionID] = ls
		ls.p.Start()
	}
	ls.used = r.tick
	p := ls.p
	r.mu.Unlock()
	// Stopping takes r.mu again, so it happens after the unlock.
	for _, old := range stops {
		r.stopAsync(old)
	}
	p.NoteActivity()
}

func (r *reconciler) newPoller(e event.Event, cwd string) *openspec.Poller {
	return openspec.New(openspec.Options{
		SessionID:    e.SessionID,
		Harness:      e.Harness,
		Cwd:          cwd,
		PollInterval: r.o.PollInterval,
		Runner:       r.o.Runner,
		Clock:        r.o.Clock,
		ListDirs:     r.o.ListDirs,
		Logger:       r.log,
		Sink:         r.sink,
		Secret:       secretText,
	})
}

// sink hands a poller's event to the pipeline. Submit never waits and drops
// (counting) when the queue is full, so a slow pipeline cannot slow a poller;
// it reports the drop so the poller sends the change again on its next cycle.
func (r *reconciler) sink(e event.Event) bool {
	if p := r.pipe.Load(); p != nil {
		return p.Submit(e)
	}
	return false
}

// evictLocked removes and returns the least recently active poller.
func (r *reconciler) evictLocked() *openspec.Poller {
	var oldest string
	var used uint64
	for id, ls := range r.pollers {
		if oldest == "" || ls.used < used {
			oldest, used = id, ls.used
		}
	}
	if oldest == "" {
		return nil
	}
	p := r.pollers[oldest].p
	delete(r.pollers, oldest)
	return p
}

func (r *reconciler) end(sessionID string) {
	r.mu.Lock()
	ls := r.pollers[sessionID]
	delete(r.pollers, sessionID)
	r.endSeq++
	r.ended[sessionID] = r.endSeq
	r.endedQ = append(r.endedQ, endedRec{sessionID, r.endSeq})
	for len(r.endedQ) > maxEnded {
		old := r.endedQ[0]
		r.endedQ = r.endedQ[1:]
		if r.ended[old.id] == old.seq { // not re-ended since
			delete(r.ended, old.id)
		}
	}
	r.mu.Unlock()
	if ls != nil {
		r.stopAsync(ls.p)
	}
}

// hasEnded reports whether sessionID's session.end was seen and no later
// session.start has revived it.
func (r *reconciler) hasEnded(sessionID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.ended[sessionID]
	return ok
}

// revive forgets that sessionID ended: a new session.start (a resumed or
// restarted session reusing the id) gets a poller again.
func (r *reconciler) revive(sessionID string) {
	r.mu.Lock()
	delete(r.ended, sessionID)
	r.mu.Unlock()
}

// stopAsync stops a poller without holding the session goroutine: Stop kills
// a CLI run in flight and waits for the poller's goroutine.
func (r *reconciler) stopAsync(p *openspec.Poller) {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		p.Stop()
		return
	}
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		p.Stop()
	}()
}

// trigger asks one session's poller for a reconciliation now. A session with
// no poller needs none: a new poller runs a cycle at once.
func (r *reconciler) trigger(sessionID string, changeIDs []string) {
	r.mu.Lock()
	ls := r.pollers[sessionID]
	r.mu.Unlock()
	if ls != nil {
		ls.p.Trigger(changeIDs)
	}
}

// pump forwards the stage detector's coalesced requests until ctx ends.
func (r *reconciler) pump(ctx context.Context, reqs *stage.Requests, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-ctx.Done():
			return
		case <-reqs.Ready():
			for _, q := range reqs.Take() {
				r.trigger(q.SessionID, q.ChangeIDs)
			}
		}
	}
}

// close stops every poller (killing CLI runs in flight) and refuses new ones.
// The pollers stop in parallel, and the wait ends with ctx: a poller stuck
// outside the CLI (a hung directory listing) delays shutdown no longer than
// the caller allows.
func (r *reconciler) close(ctx context.Context) {
	r.mu.Lock()
	r.closed = true
	live := make([]*openspec.Poller, 0, len(r.pollers))
	for _, ls := range r.pollers {
		live = append(live, ls.p)
	}
	r.pollers = map[string]*liveSession{}
	r.mu.Unlock()
	var stopping sync.WaitGroup
	for _, p := range live {
		stopping.Add(1)
		go func(p *openspec.Poller) {
			defer stopping.Done()
			p.Stop()
		}(p)
	}
	done := make(chan struct{})
	go func() {
		stopping.Wait()
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		r.log.Warn("openspec pollers still stopping at shutdown")
	}
}
