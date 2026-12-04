package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/enrich/correlate"
	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/enrich/transcript"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/redact"
	"github.com/santekno/specwave/internal/steer"
	"github.com/santekno/specwave/internal/store"
)

// IngestOptions configures NewIngest.
type IngestOptions struct {
	// Config is the resolved configuration; store.capture_content is read
	// from it.
	Config config.Config
	// HashKey is the per-store HMAC-SHA-256 key for content hashes and
	// raw_ref (ARCHITECTURE §9), created by serve in .specwave/run. It is
	// given to the adapters and the redactor and never logged. A key shorter
	// than 32 bytes means no hashes at all (fail closed).
	HashKey []byte
	// Store is the event log. NewIngest takes ownership: Close closes it.
	// Nil runs every session in memory only.
	Store *store.Store
	// Publisher receives every appended, projected event (the SSE hub of
	// add-state-stream-api). Nil discards.
	Publisher pipeline.Publisher
	// Enrichers are built per session (pipeline.Options.Enrichers) and run
	// after the built-in stage detector (Stage) and parent correlator
	// (correlatorFor), in order.
	Enrichers []func(sessionID string) pipeline.Enricher
	// Transcripts are the context meter's transcript formats by harness
	// (TranscriptFormats, add-context-meter, ARCHITECTURE §7.3). When it is
	// not empty, NewIngest runs one transcript tailer beside the pipeline:
	// every live event is observed after it is appended and projected, and
	// the tailer's usage.tokens events are submitted like hook events
	// (dropped and counted when the queue is full). Events recovered from
	// the log are never observed. Nil or empty runs no meter.
	Transcripts map[string]transcript.Format
	// Stage is the OpenSpec stage detector (add-stage-detection, ARCHITECTURE
	// §7.1). One detector serves every session; NewIngest puts it first among
	// the enrichers, before the parent correlator, so each event reaches it before it is redacted and the
	// stage events it derives follow their trigger. Nil turns stage
	// detection off.
	Stage *stage.Detector
	// OpenSpec turns on the OpenSpec reconciler (add-openspec-reconciler,
	// ARCHITECTURE §7.1): a poller per live session whose change.sync events
	// enter the pipeline, triggered at once by the stage detector's
	// requests. Nil turns it off.
	OpenSpec *OpenSpecOptions
	// Logger receives warnings. It never receives event content or the key.
	Logger *slog.Logger

	// Test hooks.
	queueSize    int
	sessionQueue int
	noteInterval time.Duration       // queue_full note period (pipeline.Options.NoteInterval); zero means the default
	redact       pipeline.RedactFunc // overrides redactorFor
	noRedact     bool                // run without a redaction stage (tests the SEC-06 guard)
	now          func() time.Time
	meter        func(*transcript.Options) // adjusts the tailer's options
	steerMode    steer.Mode                // delivery mode; the server always uses steer.Direct (internal/steer doc)
	pauseTick    time.Duration             // pause expiry sweep period; zero means pauseSweepEvery
	beforeHold   func()                    // runs between submitting a held event and holding it

	// maxSessions is pipeline.Options.MaxSessions; zero means the default.
	maxSessions int
	// steerSubmit stands in for pipeline.Submit in steering's agent.resume
	// commits (steering.submit); it gets the real Submit to call.
	steerSubmit func(e event.Event, submit func(event.Event) bool) bool
}

// Ingest is the hook-ingest composition: the adapters, the pipeline, and
// the responders behind POST /v1/hooks/{harness} (ARCHITECTURE §6, §8).
type Ingest struct {
	registry   *adapter.Registry
	pipe       *pipeline.Pipeline
	store      *store.Store
	log        *slog.Logger
	now        func() time.Time
	capture    bool
	stage      *stage.Detector
	recon      *reconciler
	reconStop  context.CancelFunc
	reconDone  chan struct{}
	responders atomic.Pointer[[]Responder]
	steer      *steering // nil while interaction.steer is false
	pauseStop  context.CancelFunc
	pauseDone  chan struct{} // closed when the pause sweep has returned

	beforeHold func() // IngestOptions.beforeHold

	meter     *transcript.Tailer // nil without transcript formats
	meterStop context.CancelFunc
	meterDone chan struct{} // closed when the tailer's Run has returned
}

// stageEnricher adapts the detector to the pipeline's Enricher seam: the
// event passes through unchanged, followed by the stage events it caused
// (each already has an id after the trigger's). Observe never panics out and
// never blocks, so the hook path and the session goroutine are unaffected
// (NFR-05).
func stageEnricher(d *stage.Detector) pipeline.Enricher {
	return pipeline.EnricherFunc(func(e event.Event) []event.Event {
		derived := d.Observe(e)
		if len(derived) == 0 {
			return []event.Event{e}
		}
		return append([]event.Event{e}, derived...)
	})
}

// secretText reports whether the redactor would mask any part of s. It is
// the stage detector's test for a change id taken from untrusted text.
func secretText(s string) bool {
	_, n := redact.Text(s)
	return n > 0
}

// redactorFor returns the secret-redaction stage of the pipeline: one
// redact.Redactor per store, built with the store's hash key (the key is
// used only for the fail-closed K_hash values). Wiring rule of
// add-secret-redaction (ARCHITECTURE §6, §11, ADR-038): Event runs on every
// event in the session goroutine after the hook response is written and
// before append and publish, and the returned event is the one stored and
// published; a failure is reported so the pipeline counts it
// (Stats.RedactionFailed), and the fail-closed event is what is stored.
func redactorFor(key []byte) pipeline.RedactFunc {
	r := redact.New(redact.Options{HashKey: key})
	return func(e event.Event) (event.Event, bool) {
		out, res := r.Event(e)
		return out, res.Failed
	}
}

// correlatorFor builds the parent correlator of one session
// (internal/enrich/correlate, ARCHITECTURE §7.2, ADR-043). It runs right
// after the stage detector, whose stage events carry the change id the
// correlator's run groups need, on the session goroutine before redaction
// and the store, so the parent links and the msg.* and
// spawn_unmatched events it derives are written to the log, redacted like
// any other event, and replay never reruns its heuristics. Derived ids come
// from event.NewID, the pipeline's generator, which the session goroutine
// has already moved past the log's last id for the causing event, so ids
// increase along the log. Its state lives in memory only: a session that is
// reopened (restart, or least-recently-used eviction) starts it empty.
func correlatorFor(string) pipeline.Enricher {
	return correlate.New(correlate.Options{NewID: event.NewID})
}

// NewIngest builds the adapters and starts the pipeline. Close stops it.
func NewIngest(opts IngestOptions) (*Ingest, error) {
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	rf := opts.redact
	if rf == nil && !opts.noRedact {
		rf = redactorFor(opts.HashKey)
	}
	capture := opts.Config.Store.CaptureContent
	if capture && rf == nil {
		// SEC-06: capture-on content may reach the log only after masking
		// (user decision 2026-11-28, ROADMAP rows 10 and 28). The built-in
		// redactor is always present; this guard holds if a build or a test
		// ever runs without one.
		log.Warn("store.capture_content is true but no secret redaction stage is present; storing hashes and lengths only")
		capture = false
	}
	reg, err := adapter.NewRegistry(claudecode.New(claudecode.Options{CaptureContent: capture, HashKey: opts.HashKey}))
	if err != nil {
		return nil, err
	}
	now := opts.now
	if now == nil {
		now = time.Now
	}
	// Enricher order: the stage detector, then the OpenSpec reconciler, then
	// the parent correlator, then opts.Enrichers. The detector runs first so
	// the stage events it derives (which carry the change id) pass through
	// the reconciler, which reconciles at once after them, and the
	// correlator, whose run-group key and derived messages then see the
	// agent's change (ARCHITECTURE §7.2); the reconciler only observes. All
	// run before redaction and the store. The transcript tailer is not an
	// enricher: it observes after append (below).
	var recon *reconciler
	in := &Ingest{registry: reg, store: opts.Store, log: log, now: now, capture: capture, stage: opts.Stage, beforeHold: opts.beforeHold}
	enrichers := make([]func(string) pipeline.Enricher, 0, 3+len(opts.Enrichers))
	if opts.Stage != nil {
		det := opts.Stage
		// The detector copies change ids out of skill arguments and command
		// text into an envelope field the redactor never masks, so it asks
		// the redactor's own rules first (SEC-06).
		det.SetSecret(secretText)
		enrichers = append(enrichers, func(string) pipeline.Enricher { return stageEnricher(det) })
	}
	if opts.OpenSpec != nil {
		recon = newReconciler(*opts.OpenSpec, log)
		in.recon = recon
		enrichers = append(enrichers, func(string) pipeline.Enricher { return recon.enricher() })
	}
	enrichers = append(enrichers, correlatorFor)
	enrichers = append(enrichers, opts.Enrichers...)
	pub := opts.Publisher
	if len(opts.Transcripts) > 0 {
		to := transcript.Options{
			Formats: opts.Transcripts,
			// Runs on the tailer goroutine, which starts after in.pipe is set.
			Emit:   func(e event.Event) { in.pipe.Submit(e) },
			Logger: log,
		}
		if opts.meter != nil {
			opts.meter(&to)
		}
		in.meter = transcript.New(to)
		// The tailer observes what was appended, so it sees agent.spawn
		// with the parent link the correlator set (enrichers run before
		// the store), and only live events: the publisher is never called
		// for events recovered from the log.
		pub = in.observer(pub)
	}
	var recovered func(string, project.State)
	if opts.Config.Interaction.Steer {
		// Steering (add-steering-queue, ARCHITECTURE §7.5): the queue and
		// its hook responder exist only while interaction.steer is true, so
		// with the flag off no hook response can carry a note (TRD §5.8).
		// It is built before the pipeline so a session reopened from its log
		// reconciles the queue (steering.recovered) before its first
		// snapshot, which every note POST waits for.
		in.steer = &steering{
			q:       steer.New(opts.steerMode),
			pauses:  steer.NewPauses(time.Duration(opts.Config.Interaction.PauseMaxSeconds) * time.Second),
			rec:     steer.NewRecorder(steer.RecorderOptions{CaptureContent: capture, HashKey: opts.HashKey, Now: now}),
			holders: steer.NewHolders(),
			in:      in,
			submit:  opts.steerSubmit,
		}
		recovered = in.steer.recovered
		// The holder record sees every event folded into a projection, on
		// the session goroutine, before the session can be evicted (eviction
		// drains its inbox first), so a session that leaves memory is
		// already recorded (notes.go liveAgent, ARCHITECTURE §11).
		pub = in.steer.publisher(pub)
	}
	in.pipe = pipeline.New(pipeline.Options{
		Store:        opts.Store,
		Enrichers:    enrichers,
		Redact:       rf,
		Publisher:    pub,
		Recovered:    recovered,
		QueueSize:    opts.queueSize,
		SessionQueue: opts.sessionQueue,
		MaxSessions:  opts.maxSessions,
		NoteInterval: opts.noteInterval,
		Now:          now,
		Logger:       log,
	})
	if in.meter != nil {
		ctx, cancel := context.WithCancel(context.Background())
		in.meterStop, in.meterDone = cancel, make(chan struct{})
		go func() {
			defer close(in.meterDone)
			in.meter.Run(ctx)
		}()
	}
	if recon != nil {
		recon.pipe.Store(in.pipe)
		if reqs := in.StageRequests(); reqs != nil {
			ctx, cancel := context.WithCancel(context.Background())
			in.reconStop, in.reconDone = cancel, make(chan struct{})
			go recon.pump(ctx, reqs, in.reconDone)
		}
	}
	if in.steer != nil {
		in.SetResponders(in.steer)
		// The pause expiry sweep (add-soft-pause): a forgotten pause lifts
		// after interaction.pause_max_seconds even when its agent sends no
		// more hooks.
		tick := opts.pauseTick
		if tick <= 0 {
			tick = pauseSweepEvery
		}
		ctx, cancel := context.WithCancel(context.Background())
		in.pauseStop, in.pauseDone = cancel, make(chan struct{})
		go in.steer.sweep(ctx, tick, in.pauseDone)
	}
	return in, nil
}

// pauseSweepEvery is how often the pause expiry sweep runs, so a pause
// lifts at most this long after interaction.pause_max_seconds when its agent
// sends no hook (one that does lifts at its hook).
const pauseSweepEvery = time.Second

// observer returns the publisher that hands each appended, projected event
// to the context meter before next sees it. Observe only queues (no I/O,
// never blocks); a panic in it is logged and never reaches next or the
// session goroutine.
func (in *Ingest) observer(next pipeline.Publisher) pipeline.Publisher {
	return pipeline.PublisherFunc(func(e event.Event, data []byte) {
		func() {
			defer func() {
				if r := recover(); r != nil {
					in.log.Warn("transcript meter: observe panicked", "kind", string(e.Kind))
				}
			}()
			in.meter.Observe(e)
		}()
		if next != nil {
			next.Publish(e, data)
		}
	})
}

// Pipeline returns the running pipeline, for components that emit their own
// events (approval broker, steering queue, I/O enrichers) and for state
// snapshots.
func (in *Ingest) Pipeline() *pipeline.Pipeline { return in.pipe }

// submitHook submits one normalized event of a hook. With steering on, an
// agent.stop or session.end goes through steering.submitHook, which records
// it as an end in flight in the pause table first.
func (in *Ingest) submitHook(e event.Event) bool {
	if in.steer != nil {
		return in.steer.submitHook(e)
	}
	return in.pipe.Submit(e)
}

// StageRequests returns the coalesced reconcile requests of the stage
// detector, or nil when stage detection is off. The OpenSpec reconciler
// (OpenSpecOptions) is its only reader: on each Ready it takes the requests
// and triggers a cycle of the session's poller. With the reconciler off,
// unread requests are bounded and coalesced.
func (in *Ingest) StageRequests() *stage.Requests {
	if in.stage == nil {
		return nil
	}
	return in.stage.Requests()
}

// CaptureContent reports whether content capture is in effect: the
// configured value, forced off only when no redaction stage is present.
func (in *Ingest) CaptureContent() bool { return in.capture }

// SetResponders replaces the responders, in the order they are asked. Call
// it before serving or at any time; a hook in flight keeps the list it read.
// With interaction.steer true, NewIngest installs the steering responder;
// a caller that replaces the list and still wants note delivery includes
// SteeringResponder.
func (in *Ingest) SetResponders(rs ...Responder) {
	cp := append([]Responder(nil), rs...)
	in.responders.Store(&cp)
}

// SteeringResponder returns the steering queue's hook responder, or nil
// while interaction.steer is false.
func (in *Ingest) SteeringResponder() Responder {
	if in.steer == nil {
		return nil
	}
	return in.steer
}

func (in *Ingest) responderList() []Responder {
	if p := in.responders.Load(); p != nil {
		return *p
	}
	return nil
}

// MeterStats returns the context meter's counters, and false when no meter
// runs.
func (in *Ingest) MeterStats() (transcript.Stats, bool) {
	if in.meter == nil {
		return transcript.Stats{}, false
	}
	return in.meter.Stats(), true
}

// Close stops the context meter (closing its files; a final reading still
// lingering is not emitted), then the pipeline after it has processed what
// was queued, then closes the store, which flushes every log.
func (in *Ingest) Close(ctx context.Context) error {
	var err error
	if in.pauseStop != nil {
		// Stop the pause sweep first, so no agent.resume is submitted to a
		// closing pipeline. Pauses live in memory only and end with the
		// server (fail open).
		in.pauseStop()
		<-in.pauseDone
	}
	if in.recon != nil {
		// Stop the pollers first: each kills its CLI run in flight, and no
		// poller event is submitted to a closing pipeline.
		if in.reconStop != nil {
			in.reconStop()
			<-in.reconDone
		}
		in.recon.close(ctx)
	}
	if in.meterStop != nil {
		in.meterStop()
		select {
		case <-in.meterDone:
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	err = errors.Join(err, in.pipe.Close(ctx))
	if in.stage != nil {
		// Skill discovery goroutines are short; a read that hangs holds only
		// its own goroutine, so shutdown waits no longer than ctx allows.
		done := make(chan struct{})
		go func() { in.stage.Wait(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
	if in.store != nil {
		err = errors.Join(err, in.store.Close())
	}
	return err
}
