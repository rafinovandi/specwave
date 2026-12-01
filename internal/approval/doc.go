// Package approval holds permission requests until a human decides on the
// dashboard, and otherwise steps aside so the harness shows its own prompt
// (ARCHITECTURE §7.4, FR-60…FR-65, SEC-07, ADR-006).
//
// It imports only internal/event from this module (internal/archtest
// EventOnly): it knows no harness field name and no HTTP. The caller
// (internal/api) extracts the request with the harness adapter, hands Hold a
// render function that turns a human decision into the harness's response
// body, and gives Decide the decisions that arrived on the token-gated
// route.
//
// # Never decides for the user
//
// Hold returns a non-empty body only when Decide resolved the request with
// OutcomeAllow or OutcomeDeny, the render function produced a body, and the
// approval.decision event recording it was accepted by the pipeline. Every
// other path returns an empty body, so the harness shows its terminal
// prompt:
//
//	no viewer connected when the request arrives   released, by no_viewer (not held)
//	hold window elapsed                            expired,  by timeout
//	last viewer disconnected                       released, by viewer_left
//	the hook's request context ended               released, by cancelled
//	Close (server shutdown)                        released, by shutdown
//	render failed, or the decision not recorded    released, by error
//
// The hold window is the validated approval.hold_seconds (the configuration
// loader rejects a value above 140 s at start); the broker uses it as given
// and never clamps it (ADR-024).
//
// # Registry
//
// Requests are keyed by their id (the approval.request event id). A request
// is pending until exactly one of the paths above resolves it: resolution is
// a compare-and-set under the broker's lock, so of a decision, the timer, a
// viewer change, a cancelled context and Close, only the first wins and the
// rest see ErrResolved. The ids of the last ResolvedCapacity resolved
// requests are kept, so a late decision gets ErrResolved (HTTP 409) rather
// than ErrUnknown (404).
//
// A request must be pending from the moment any viewer can see its
// approval.request event. The caller therefore registers it with Reserve
// before submitting the event to the pipeline (which publishes it), then
// calls Reservation.Hold when the event was accepted, or
// Reservation.Cancel when it was not (nobody saw it: nothing is recorded
// and its id is unknown again). A decision that arrives between the two is
// kept and answers the hold; a decision whose harness has already gone is
// never sent and is recorded released by cancelled.
package approval
