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
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
	"github.com/santekno/specwave/internal/redact"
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
	// after the built-in parent correlator (correlatorFor), in order.
	Enrichers []func(sessionID string) pipeline.Enricher
	// Logger receives warnings. It never receives event content or the key.
	Logger *slog.Logger

	// Test hooks.
	queueSize    int
	sessionQueue int
	redact       pipeline.RedactFunc // overrides redactorFor
	noRedact     bool                // run without a redaction stage (tests the SEC-06 guard)
	now          func() time.Time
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
	responders atomic.Pointer[[]Responder]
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
// (internal/enrich/correlate, ARCHITECTURE §7.2, ADR-043). It is the first
// enricher of every session: it runs on the session goroutine before
// redaction and the store, so the parent links and the msg.* and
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
	in := &Ingest{registry: reg, store: opts.Store, log: log, now: now, capture: capture}
	enrichers := make([]func(string) pipeline.Enricher, 0, 1+len(opts.Enrichers))
	enrichers = append(enrichers, correlatorFor)
	enrichers = append(enrichers, opts.Enrichers...)
	in.pipe = pipeline.New(pipeline.Options{
		Store:        opts.Store,
		Enrichers:    enrichers,
		Redact:       rf,
		Publisher:    opts.Publisher,
		QueueSize:    opts.queueSize,
		SessionQueue: opts.sessionQueue,
		Now:          now,
		Logger:       log,
	})
	return in, nil
}

// Pipeline returns the running pipeline, for components that emit their own
// events (approval broker, steering queue, I/O enrichers) and for state
// snapshots.
func (in *Ingest) Pipeline() *pipeline.Pipeline { return in.pipe }

// CaptureContent reports whether content capture is in effect: the
// configured value, forced off only when no redaction stage is present.
func (in *Ingest) CaptureContent() bool { return in.capture }

// SetResponders replaces the responders, in the order they are asked. Call
// it before serving or at any time; a hook in flight keeps the list it read.
func (in *Ingest) SetResponders(rs ...Responder) {
	cp := append([]Responder(nil), rs...)
	in.responders.Store(&cp)
}

func (in *Ingest) responderList() []Responder {
	if p := in.responders.Load(); p != nil {
		return *p
	}
	return nil
}

// Close stops the pipeline after it has processed what was queued, then
// closes the store, which flushes every log.
func (in *Ingest) Close(ctx context.Context) error {
	err := in.pipe.Close(ctx)
	if in.store != nil {
		err = errors.Join(err, in.store.Close())
	}
	return err
}
