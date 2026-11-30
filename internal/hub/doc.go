// Package hub fans projected CrewEvents out to the dashboard's Server-Sent
// Events clients (ARCHITECTURE §6 Concurrency model, §8 GET /v1/stream).
//
// It imports only internal/event from this module (internal/archtest
// EventOnly): it knows nothing about HTTP, the store or the projector.
//
// # Publishing
//
// The pipeline calls Publish once per event, after the event is in the log
// and has been applied to the projection (store before projector before
// hub, ARCHITECTURE §6). Publish never blocks and never fails: it builds
// one SSE frame from the event's canonical JSON (the pipeline passes the
// bytes it appended, so nothing is encoded twice) and hands the same bytes
// to every client of that session with a non-blocking send. Publish may be called from many
// session goroutines at once; each session's events must be published in
// log order, which the single pipeline goroutine per session guarantees.
//
// # Clients and slow-client eviction
//
// Each client has a buffered channel of Options.Buffer frames (256 by
// default). A client whose buffer is full when a frame arrives is evicted:
// its channel is closed with Evicted and it is removed, so one slow
// tab never stalls the pipeline or the other clients (NFR-02, NFR-05). An
// evicted client reconnects with Last-Event-ID set to the last frame it
// applied and resumes from the log.
//
// A client follows one session. Subscribe binds it to a named session;
// SubscribeCurrent binds it to the current session, the one of the latest
// session.start event published. Before any, it is the session passed to
// Seed (serve seeds the newest recorded session at start), else the
// fallback the caller passes, else the first session published; whichever
// comes first stays current until a session.start. When the current session
// changes, every client that followed the old one is closed with
// SessionChanged so the dashboard can refetch /v1/state for the new
// one. Close closes every client with Closed (server shutdown).
//
// # Viewer count
//
// Viewers is the number of subscribed clients; ViewerState also returns a
// channel that is closed at the next change, so a component that must react
// when the last viewer leaves (the approval broker, FR-60, FR-61) waits on
// it without polling.
//
// # Stream format
//
// Every frame is one SSE message (WHATWG HTML §9.2):
//
//	id: 01JDK3W8Q2M7X4T9B6N5R0C1ZA
//	event: crew
//	data: {"v":0,"id":"01JDK3W8Q2M7X4T9B6N5R0C1ZA","kind":"agent.spawn",…}
//
// id is the event id (a canonical ULID), data is the event as the server
// encodes it (event.Event.MarshalJSON, one line). Live frames and the frames
// /v1/stream replays from the log are produced by the same Encode, so a
// client cannot tell them apart. A ": ping" comment (Ping) keeps an idle
// stream open.
//
// /v1/stream replays from the log first: the events after Last-Event-ID,
// or, without it, the session from its first event (the client has applied
// nothing, for example after a snapshot whose cursor was empty). A
// Last-Event-ID the log does not hold that is the pipeline's cursor of a
// session kept only in memory (a degraded store, or a session directory the
// store refused) gets no replay: the client is current and goes live. A
// stream without Last-Event-ID to such a session whose log cannot be read
// goes live too, since nothing is logged to send.
//
// A resync message (Resync) carries no id, so the browser's Last-Event-ID
// stays at the last crew event it received:
//
//	event: resync
//	data: {"reason":"behind"}
//
// It tells the client to discard its state, refetch /v1/state, and
// reconnect. /v1/stream sends it, then closes the stream, when the client
// is more than 10,000 events behind (ResyncBehind), when its Last-Event-ID
// is not in the session's log and is not that in-memory cursor
// (ResyncUnknownID), and when the current
// session it followed has changed (ResyncSession).
package hub
