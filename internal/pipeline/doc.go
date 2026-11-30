// Package pipeline runs accepted CrewEvents through the ordered, per-session
// processing of ARCHITECTURE §6: enrich → redact → append → project →
// publish (ADR-041).
//
// # Shape
//
//	Submit (any goroutine, never blocks)
//	   │  bounded global queue (DefaultQueueSize = 4096); full → drop + count
//	   ▼
//	dispatcher goroutine (one)
//	   │  routes by session_id; creates a session on its first event
//	   ▼
//	session goroutine (one per live session), inbox DefaultSessionQueue
//	   enrich → redact → id order → fit → store.Append → project.Apply → Publish
//
// Submit is what the hook handler calls after normalizing a payload, and
// what I/O enrichers, the approval broker, and the steering queue will call
// to feed their own events back in. It never waits: when the global queue is
// full the event is dropped, the drop is counted per session, and the
// dispatcher records one note of type NoteQueueFull per session at most once
// per NoteInterval with the counts (NFR-05). The note is routed by the
// dispatcher itself, past the full queue, so it is never dropped.
//
// The dispatcher blocks on a session's inbox when that session falls behind,
// so a slow session delays the others; the global queue absorbs the delay
// and drops past 4096. It never blocks the handler. At MaxSessions live
// sessions the dispatcher closes the least recently used one and waits for
// it to drain and close its log before starting the next, so session
// goroutines and open logs never exceed MaxSessions (Stats.PeakSessions).
//
// # Cold start
//
// A session is created by whatever event arrives first for it; nothing
// assumes a session.start. Creating a session opens its log through
// store.OpenSessionFunc and folds the recovered events into the projection
// before the first new event, so a server restarted mid-session continues
// the same State (ARCHITECTURE §6 "Recovery at start", NFR-02). Warm opens a
// session that has no new event, so its state is in memory at start.
//
// # Ordering and ids
//
// One goroutine per session is the only writer of its log and its State, so
// both see events in one order. Event ids come from event.NewID at ingest,
// but two hooks of one session can be normalized concurrently and enqueued
// in the other order; the session goroutine therefore gives an event whose
// id is not greater than the last id it appended a fresh event.NewID, so the
// log, the projection cursor, and the SSE id always increase together. It
// does so before the enrichers run, so an enricher that names the event by
// id in what it derives (the parent correlator's raw_ref "event:<id>", the
// stage detector's trigger_id) names the id the event is logged under, and
// checks again before each append. A payload's request_id keeps the id the
// event was born with.
//
// # Fail open
//
// Each stage runs under recover. A panic in an enricher or its factory, the
// redactor, the store's Append, Apply, or the publisher becomes a note of
// type NotePipelineError naming the stage (enrich, redact, append, project,
// publish) with a count, committed after the event (or after open) by a
// path that skips the failing stage: panics of one stage for one event, or
// during one open's recovery, share one note, so a stage that fails on
// every event gives one note per event, a log that fails to fold gains one
// note per open, and nothing recurses. The event carries on without that stage: a redactor panic
// stores it fail-closed ({"redaction_failed": true}), an append panic keeps
// it in memory as a degraded write does, a panic in Apply leaves it in the
// log. A store that cannot write (store.ErrDegraded) or a session the store
// refuses to open leaves the session running in memory. Redaction that fails
// keeps the event as the redactor returned it (its content reduced to
// hashes and lengths) and is counted in Stats.RedactionFailed.
//
// An event whose canonical line would exceed store.MaxLineBytes has its
// longest payload values replaced by K_truncated before append
// (Fit), so the store never refuses it with store.ErrEventTooLarge.
//
// Time comes from Options.Now only for the notes this package makes; events
// keep the ts their producer gave them. The projector stays pure.
//
// Dependency rule: this package imports internal/event, internal/store,
// internal/project and internal/brand from this module, never
// internal/adapter (ARCHITECTURE §4); internal/api composes it.
package pipeline
