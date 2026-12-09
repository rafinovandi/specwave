package transcript

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/santekno/specwave/internal/event"
)

// Defaults and limits (ARCHITECTURE §7.3, NFR-02).
const (
	DefaultPoll        = 250 * time.Millisecond // stat interval
	DefaultMinInterval = time.Second            // at most one usage.tokens per agent per interval
	DefaultLinger      = time.Second            // reading continues this long after a stop
	DefaultIdle        = 10 * time.Minute       // a tail with no new bytes and no events this long is parked

	MaxTails       = 256     // agents tailed at once, across sessions
	MaxReadPerPoll = 1 << 20 // bytes read from one file per poll
	MaxLine        = 2 << 20 // longer lines are skipped

	maxPendingOps = 4096     // queued observations; more are dropped and counted
	readChunk     = 64 << 10 // read buffer
	maxVersions   = 4096     // sessions whose harness version is remembered
	maxRefused    = 8192     // agents remembered as reported unavailable
)

// maxParked caps parked tails; beyond it the least recently active one is
// forgotten. A variable so tests can lower it.
var maxParked = 1024

// Reason values of an unavailable meter (usage.tokens payload reason).
const (
	ReasonNoPath    = "no_path"     // the event named no transcript
	ReasonUnsafe    = "unsafe_path" // the path was rejected by the adapter or by confinement
	ReasonMissing   = "missing"     // the file did not appear before the agent stopped
	ReasonReadError = "read_error"  // stat or read failed
	ReasonVersion   = "version"     // the harness version writes unreliable usage
	ReasonLimit     = "limit"       // MaxTails agents are already tailed
)

// Format is what the tailer needs to know about one harness's transcripts.
// internal/api builds it from the harness adapter; this package never
// reads a harness record itself.
type Format struct {
	// Root is the directory every transcript of the harness lies under.
	// An empty or unusable root makes every meter of the harness
	// unavailable.
	Root string
	// Parse reads one line (without its newline). It returns false for a
	// line that is not a usage record, including a corrupt one.
	Parse func(line []byte) (Record, bool)
	// VersionOK reports whether a harness version writes reliable usage;
	// nil accepts every version.
	VersionOK func(version string) bool
}

// Options configures a Tailer. Only Formats and Emit are needed.
type Options struct {
	// Formats by event harness name. Events of other harnesses are ignored.
	Formats map[string]Format
	// Emit receives each usage.tokens event, on the Run goroutine. It must
	// not block: the pipeline enqueues the event like a hook event and
	// drops it when its queue is full. nil discards the events.
	Emit func(event.Event)
	// Now is the clock for event times and rate limits; nil is time.Now.
	Now func() time.Time
	// NewID returns event ids; nil is event.NewID.
	NewID func() string
	// Poll, MinInterval, Linger and Idle default to DefaultPoll,
	// DefaultMinInterval, DefaultLinger and DefaultIdle when zero.
	Poll, MinInterval, Linger, Idle time.Duration
	// Logger receives a recovered panic; nil is slog.Default().
	Logger *slog.Logger
}

// Stats are counters for diagnostics.
type Stats struct {
	Tails        int    // agents tailed now (parked ones included)
	Parked       int    // tails parked after DefaultIdle without activity (no open file)
	DroppedOps   uint64 // observations dropped because the queue was full
	Emitted      uint64 // usage.tokens events emitted
	SkippedLines uint64 // lines skipped: not a usage record, corrupt, or too long
}

// Tailer meters agents' context from their transcripts. Observe is safe for
// concurrent use; Run polls on one goroutine, which owns every file and all
// per-agent state.
type Tailer struct {
	opts Options

	mu      sync.Mutex // guards ops, touched and dropped
	ops     []op
	touched map[key]struct{} // agents with any other event since the last poll
	dropped uint64

	pollMu   sync.Mutex // serializes poll; guards everything below
	roots    map[string]root
	tails    map[key]*tail
	versions map[string]string
	// refused holds the agents whose meter was reported unavailable and
	// has had no reading since, with the reason, so a refused agent is
	// reported once (FR-52), however many events name it again.
	refused map[key]string
	buf     []byte
	out     []event.Event
	parked  int
	emitted uint64
	skipped uint64
}

type opKind int

const (
	opStart opKind = iota // session.start, agent.spawn
	opStop                // agent.stop
	opEnd                 // session.end
	opAdopt               // any other event that names a transcript_path
)

type op struct {
	kind     opKind
	harness  string
	version  string
	session  string
	agent    string
	path     string
	rejected bool
}

type key struct{ session, agent string }

// tail is one agent's transcript being read.
type tail struct {
	key       key
	harness   string
	path      string
	parse     func([]byte) (Record, bool)
	f         *os.File
	offset    int64
	partial   []byte
	skipping  bool // inside a line longer than MaxLine
	m         meter
	stopping  bool
	stopAt    time.Time
	sentPeak  int64
	sentModel string // the agent.model of the last reading sent
	sentAt    time.Time
	active    time.Time // last new bytes or event for the agent
	parked    bool      // idle: file closed, state kept, re-armed by the next event
}

// New returns a Tailer. It starts nothing; call Run.
func New(opts Options) *Tailer {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.NewID == nil {
		opts.NewID = event.NewID
	}
	if opts.Poll <= 0 {
		opts.Poll = DefaultPoll
	}
	if opts.MinInterval <= 0 {
		opts.MinInterval = DefaultMinInterval
	}
	if opts.Linger <= 0 {
		opts.Linger = DefaultLinger
	}
	if opts.Idle <= 0 {
		opts.Idle = DefaultIdle
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	formats := make(map[string]Format, len(opts.Formats))
	for h, f := range opts.Formats {
		if f.Parse != nil {
			formats[h] = f
		}
	}
	opts.Formats = formats
	return &Tailer{
		opts:     opts,
		roots:    map[string]root{},
		tails:    map[key]*tail{},
		versions: map[string]string{},
		refused:  map[key]string{},
		touched:  map[key]struct{}{},
		buf:      make([]byte, readChunk),
	}
}

// Observe hands the tailer one event from the pipeline. It only queues
// what the tailer needs from session.start, agent.spawn, agent.stop and
// session.end, and notes that any other event's agent is active (which
// re-arms a parked tail). Any other event whose payload names a
// transcript_path is queued too (opAdopt): it starts a tail for an agent
// that has none, so a server started mid-session meters the orchestrator
// from the next event the harness adapter puts its transcript on. It never
// does I/O and never blocks: when the queue is full the observation is
// dropped and counted.
func (t *Tailer) Observe(e event.Event) {
	if _, ok := t.opts.Formats[e.Harness]; !ok || e.SessionID == "" || e.Agent.ID == "" {
		return
	}
	var k opKind
	switch e.Kind {
	case event.KindSessionStart, event.KindAgentSpawn:
		k = opStart
	case event.KindAgentStop:
		k = opStop
	case event.KindSessionEnd:
		k = opEnd
	case event.KindUsageTokens: // the tailer's own output is no activity
		return
	default:
		k = opAdopt
	}
	path, rejected := transcriptOf(e.Payload)
	if k == opAdopt && path == "" {
		t.touch(key{e.SessionID, e.Agent.ID})
		return
	}
	o := op{kind: k, harness: e.Harness, version: e.HarnessVersion, session: e.SessionID,
		agent: e.Agent.ID, path: path, rejected: rejected}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.ops) >= maxPendingOps {
		t.dropped++
		return
	}
	t.ops = append(t.ops, o)
}

// touch records activity for k, bounded like the op queue.
func (t *Tailer) touch(k key) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.touched[k]; ok {
		return
	}
	if len(t.touched) >= maxPendingOps {
		t.dropped++
		return
	}
	t.touched[k] = struct{}{}
}

// transcriptOf reads the neutral payload keys transcript_path and
// transcript_rejected (ARCHITECTURE §5), by exact key.
func transcriptOf(raw json.RawMessage) (string, bool) {
	var p map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &p) != nil {
		return "", false
	}
	var path string
	if v, ok := p["transcript_path"]; ok {
		_ = json.Unmarshal(v, &path) // a non-string reads as no path
	}
	return path, string(p["transcript_rejected"]) == "true"
}

// Run polls until ctx is done, then closes every file. A panic inside one
// poll is recovered and logged; the next poll carries on (fail open).
func (t *Tailer) Run(ctx context.Context) {
	tick := time.NewTicker(t.opts.Poll)
	defer tick.Stop()
	defer t.closeAll()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t.safePoll()
		}
	}
}

func (t *Tailer) safePoll() {
	defer func() {
		if r := recover(); r != nil {
			t.opts.Logger.Warn("transcript meter: poll panicked", "panic", r)
		}
	}()
	t.poll()
}

// Stats returns the current counters.
func (t *Tailer) Stats() Stats {
	t.mu.Lock()
	dropped := t.dropped
	t.mu.Unlock()
	t.pollMu.Lock()
	defer t.pollMu.Unlock()
	return Stats{Tails: len(t.tails), Parked: t.parked, DroppedOps: dropped, Emitted: t.emitted, SkippedLines: t.skipped}
}

// poll applies the queued observations, reads every tail once, and emits
// the resulting events.
func (t *Tailer) poll() {
	t.pollMu.Lock()
	defer t.pollMu.Unlock()
	now := t.opts.Now()
	t.mu.Lock()
	ops := t.ops
	t.ops = nil
	touched := t.touched
	t.touched = map[key]struct{}{}
	t.mu.Unlock()
	for _, o := range ops {
		t.apply(o, now)
	}
	for k := range touched {
		if tl := t.tails[k]; tl != nil {
			tl.active = now
			if tl.parked {
				t.unpark(tl, now, false)
			}
		}
	}
	keys := make([]key, 0, len(t.tails))
	for k := range t.tails {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].session != keys[j].session {
			return keys[i].session < keys[j].session
		}
		return keys[i].agent < keys[j].agent
	})
	for _, k := range keys {
		// A park in an earlier step may have forgotten a tail later in keys.
		if tl := t.tails[k]; tl != nil {
			t.step(tl, now)
		}
	}
	out := t.out
	t.out = nil
	for _, e := range out {
		if e.Validate() != nil {
			continue
		}
		t.emitted++
		if t.opts.Emit != nil {
			t.opts.Emit(e)
		}
	}
}

// apply runs one observation.
func (t *Tailer) apply(o op, now time.Time) {
	if o.version != "" {
		t.noteVersion(o, now)
	}
	switch o.kind {
	case opStart:
		t.start(o, now)
	case opStop:
		tl := t.tails[o.key()]
		switch {
		case tl == nil && o.path != "" && t.retryAtStop(o.key()):
			// The spawn was not seen (server started mid-run), or it named
			// no path or found MaxTails tails open: agent.stop takes a path
			// again. start reports nothing for an agent already refused.
			tl = t.start(o, now)
		case tl != nil:
			t.follow(tl, o)
		}
		if tl != nil {
			t.unpark(tl, now, true)
			tl.stop(now)
		}
	case opAdopt:
		tl := t.tails[o.key()]
		if tl == nil && t.retryAtStop(o.key()) {
			// No tail, open or parked: the path the event names starts one,
			// with the same checks as a spawn. An agent refused for its
			// path or version is not tried again; start reports nothing
			// for an agent already refused.
			tl = t.start(o, now)
		}
		if tl != nil { // activity, as for any other event: never a new path
			tl.active = now
			t.unpark(tl, now, false)
		}
	case opEnd:
		for _, tl := range t.tails {
			if tl.key.session == o.session {
				t.unpark(tl, now, true)
				tl.stop(now)
			}
		}
		delete(t.versions, o.session)
		for k := range t.refused {
			if k.session == o.session {
				delete(t.refused, k)
			}
		}
	}
}

func (o op) key() key { return key{o.session, o.agent} }

// retryAtStop reports whether agent.stop (or an adopting event) may start a
// tail for k: an agent
// never refused, or one refused only because its spawn named no path or
// MaxTails tails were open. A path refused as unsafe, missing or
// unreadable, or a refused version, is not tried again.
func (t *Tailer) retryAtStop(k key) bool {
	reason, refused := t.refused[k]
	return !refused || reason == ReasonNoPath || reason == ReasonLimit
}

// follow switches tl to the path agent.stop names when it differs from the
// one being read and passes confinement (a path agent.stop cannot use is
// ignored and the current one kept). The new file is read from its start;
// the peak and de-duplication carry over.
func (t *Tailer) follow(tl *tail, o op) {
	if o.rejected || o.path == "" || o.path == tl.path {
		return
	}
	if _, err := t.root(o.harness).rel(o.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return
	}
	if tl.f != nil {
		_ = tl.f.Close()
		tl.f = nil
	}
	tl.path = o.path
	tl.offset, tl.partial, tl.skipping = 0, nil, false
}

// noteVersion records a session's harness version; a version whose usage is
// unreliable makes every meter of that session unavailable.
func (t *Tailer) noteVersion(o op, now time.Time) {
	if len(t.versions) >= maxVersions {
		clear(t.versions)
	}
	t.versions[o.session] = o.version
	if t.versionOK(o.harness, o.session) {
		return
	}
	for k, tl := range t.tails {
		if k.session == o.session {
			t.unavailable(tl.key, tl.harness, ReasonVersion, now)
			t.release(tl)
		}
	}
}

func (t *Tailer) versionOK(harness, session string) bool {
	f := t.opts.Formats[harness]
	v := t.versions[session]
	return f.VersionOK == nil || v == "" || f.VersionOK(v)
}

// start begins (or, for a known agent, resumes) tailing. It returns the
// tail, or nil when the meter is unavailable for the agent.
func (t *Tailer) start(o op, now time.Time) *tail {
	k := o.key()
	if tl := t.tails[k]; tl != nil {
		tl.stopping = false // respawn: keep offset, peak and de-duplication
		tl.active = now
		t.unpark(tl, now, false)
		return tl
	}
	switch {
	case !t.versionOK(o.harness, o.session):
		t.unavailable(k, o.harness, ReasonVersion, now)
		return nil
	case o.rejected:
		t.unavailable(k, o.harness, ReasonUnsafe, now)
		return nil
	case o.path == "":
		t.unavailable(k, o.harness, ReasonNoPath, now)
		return nil
	case len(t.tails)-t.parked >= MaxTails:
		t.unavailable(k, o.harness, ReasonLimit, now)
		return nil
	}
	if _, err := t.root(o.harness).rel(o.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.unavailable(k, o.harness, ReasonUnsafe, now)
		return nil
	}
	tl := &tail{key: k, harness: o.harness, path: o.path, parse: t.opts.Formats[o.harness].Parse, active: now}
	t.tails[k] = tl
	return tl
}

// root returns the harness's resolved transcript root. Only a usable root
// is cached: a root that does not exist yet (no transcript written so far)
// is resolved again on the next use.
func (t *Tailer) root(harness string) root {
	if r, ok := t.roots[harness]; ok {
		return r
	}
	r := resolveRoot(t.opts.Formats[harness].Root)
	if r.err == nil {
		t.roots[harness] = r
	}
	return r
}

func (tl *tail) stop(now time.Time) {
	if !tl.stopping {
		tl.stopping = true
		tl.stopAt = now
	}
}

// step advances one tail: open when needed, read what was appended, emit,
// and release once a stopped agent's file is read to its end.
func (t *Tailer) step(tl *tail, now time.Time) {
	if tl.parked {
		return
	}
	defer func() {
		if t.tails[tl.key] == tl && !tl.stopping && !tl.parked && now.Sub(tl.active) >= t.opts.Idle {
			t.park(tl)
		}
	}()
	lingered := tl.stopping && !now.Before(tl.stopAt.Add(t.opts.Linger))
	if tl.f == nil {
		f, err := t.root(tl.harness).open(tl.path)
		switch {
		case err == nil:
			tl.f = f
		case errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errUnsafe):
			if lingered {
				t.unavailable(tl.key, tl.harness, ReasonMissing, now)
				t.release(tl)
			}
			return
		default:
			reason := ReasonReadError
			if errors.Is(err, errUnsafe) {
				reason = ReasonUnsafe
			}
			t.unavailable(tl.key, tl.harness, reason, now)
			t.release(tl)
			return
		}
	}
	caughtUp, err := t.read(tl)
	if err != nil {
		t.unavailable(tl.key, tl.harness, ReasonReadError, now)
		t.release(tl)
		return
	}
	if lingered && caughtUp {
		t.finishLine(tl)
	}
	if t.due(tl, now) {
		t.sendUsage(tl, now)
	}
	if lingered && caughtUp && !t.pending(tl) {
		t.release(tl)
	}
}

// read reads what was appended since the last poll, at most MaxReadPerPoll
// bytes, and counts every complete line. It reports whether it reached the
// end of the file.
func (t *Tailer) read(tl *tail) (bool, error) {
	fi, err := tl.f.Stat()
	if err != nil {
		return false, err
	}
	if fi.Size() < tl.offset { // truncated or replaced: read again from the start
		tl.offset, tl.partial, tl.skipping = 0, nil, false
	}
	budget := MaxReadPerPoll
	for budget > 0 {
		n, err := tl.f.ReadAt(t.buf[:min(len(t.buf), budget)], tl.offset)
		if n > 0 {
			tl.active = t.opts.Now()
			tl.offset += int64(n)
			budget -= n
			t.lines(tl, t.buf[:n])
		}
		if errors.Is(err, io.EOF) || (err == nil && n == 0) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
	}
	return tl.offset >= fi.Size(), nil
}

// lines splits chunk into lines, joining a line cut by the previous read,
// and skipping lines longer than MaxLine without holding them.
func (t *Tailer) lines(tl *tail, chunk []byte) {
	for len(chunk) > 0 {
		i := bytes.IndexByte(chunk, '\n')
		if i < 0 {
			if tl.skipping {
				return
			}
			if len(tl.partial)+len(chunk) > MaxLine {
				tl.partial, tl.skipping = nil, true
				t.skipped++
				return
			}
			tl.partial = append(tl.partial, chunk...)
			return
		}
		seg := chunk[:i]
		chunk = chunk[i+1:]
		if tl.skipping {
			tl.skipping = false
			continue
		}
		if len(tl.partial) > 0 {
			if len(tl.partial)+len(seg) > MaxLine {
				t.skipped++
				tl.partial = nil
				continue
			}
			seg = append(tl.partial, seg...)
		}
		t.line(tl, seg)
		if cap(tl.partial) > readChunk {
			tl.partial = nil
		} else {
			tl.partial = tl.partial[:0]
		}
	}
}

// finishLine counts a last line that has no newline yet, once the agent
// has stopped and the harness has finished writing.
func (t *Tailer) finishLine(tl *tail) {
	if len(tl.partial) > 0 && !tl.skipping {
		t.line(tl, tl.partial)
	}
	tl.partial, tl.skipping = nil, false
}

// line counts one line. The orchestrator's meter ignores sub-agent
// (sidechain) records that a harness may write into its transcript.
func (t *Tailer) line(tl *tail, b []byte) {
	if len(bytes.TrimSpace(b)) == 0 {
		return
	}
	r, ok := tl.parse(b)
	if !ok || (r.Sidechain && tl.key.agent == event.MainAgentID) {
		t.skipped++
		return
	}
	tl.m.add(r)
}

// pending reports a peak or a model not yet emitted. A model switch (such
// as /model) whose turns stay below the peak is still a reading.
func (t *Tailer) pending(tl *tail) bool {
	p := tl.m.peak()
	return p > 0 && (p != tl.sentPeak || modelOf(tl) != tl.sentModel)
}

// modelOf is the agent.model a reading of tl carries: the model id of the
// latest counted turn, cut to event.MaxIdentLen code points (the parser has
// already cleaned it); "" when no counted turn named one.
func modelOf(tl *tail) string {
	m := tl.m.model
	n := 0
	for i := range m {
		if n == event.MaxIdentLen {
			return m[:i]
		}
		n++
	}
	return m
}

// due reports whether a pending peak may be emitted now (MinInterval).
func (t *Tailer) due(tl *tail, now time.Time) bool {
	return t.pending(tl) && (tl.sentAt.IsZero() || now.Sub(tl.sentAt) >= t.opts.MinInterval)
}

// usagePayload is the usage.tokens payload (ARCHITECTURE §5).
type usagePayload struct {
	Context     int64  `json:"context_tokens,omitempty"`
	Peak        int64  `json:"peak_context_tokens,omitempty"`
	Window      int64  `json:"window,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

func (t *Tailer) sendUsage(tl *tail, now time.Time) {
	p, model := tl.m.peak(), modelOf(tl)
	tl.sentPeak, tl.sentModel, tl.sentAt = p, model, now
	delete(t.refused, tl.key) // a reading: the meter is available again
	t.queue(tl.key, tl.harness, model, usagePayload{Context: tl.m.last, Peak: p, Window: windowFor(tl.m.model, p)}, now)
}

// unavailable reports k's meter unavailable, once: an agent already
// reported, with no reading since, is not reported again (FR-52).
func (t *Tailer) unavailable(k key, harness, reason string, now time.Time) {
	if _, done := t.refused[k]; done {
		return
	}
	if len(t.refused) >= maxRefused {
		clear(t.refused)
	}
	t.refused[k] = reason
	t.queue(k, harness, "", usagePayload{Unavailable: true, Reason: reason}, now)
}

// queue adds one usage.tokens event for k. model is the envelope
// agent.model: set on a reading with numbers, "" on an unavailable one.
func (t *Tailer) queue(k key, harness, model string, p usagePayload, now time.Time) {
	raw, err := json.Marshal(p)
	if err != nil {
		return
	}
	t.out = append(t.out, event.Event{
		V:         event.SchemaVersion,
		ID:        t.opts.NewID(),
		TS:        now.UTC().Truncate(time.Millisecond),
		Harness:   harness,
		SessionID: k.session,
		Agent:     event.Agent{ID: k.agent, Model: model},
		Kind:      event.KindUsageTokens,
		Payload:   raw,
	})
}

// park frees an idle tail's file and line buffer but keeps its offset,
// peak and de-duplication, so the next event for the agent resumes where
// it stopped (no re-read, no repeated event). Parking emits nothing: the
// last peak shown is still true. Beyond maxParked the least recently
// active parked tail is forgotten.
func (t *Tailer) park(tl *tail) {
	if tl.f != nil {
		_ = tl.f.Close()
		tl.f = nil
	}
	if !tl.skipping {
		tl.offset -= int64(len(tl.partial)) // read an unfinished line again on resume
	}
	tl.partial = nil
	tl.parked = true
	t.parked++
	for t.parked > maxParked {
		var oldest *tail
		for _, p := range t.tails {
			if p.parked && (oldest == nil || p.active.Before(oldest.active)) {
				oldest = p
			}
		}
		t.release(oldest)
	}
}

// unpark re-arms a parked tail; its file is reopened, with the same
// confinement checks, on the next step. Without force it stays parked
// while MaxTails tails are open.
func (t *Tailer) unpark(tl *tail, now time.Time, force bool) {
	if !tl.parked || (!force && len(t.tails)-t.parked >= MaxTails) {
		return
	}
	tl.parked = false
	tl.active = now
	t.parked--
}

// release closes the tail's file and forgets its state.
func (t *Tailer) release(tl *tail) {
	if tl.f != nil {
		_ = tl.f.Close()
		tl.f = nil
	}
	if tl.parked {
		tl.parked = false
		t.parked--
	}
	delete(t.tails, tl.key)
}

func (t *Tailer) closeAll() {
	t.pollMu.Lock()
	defer t.pollMu.Unlock()
	for _, tl := range t.tails {
		t.release(tl)
	}
}
