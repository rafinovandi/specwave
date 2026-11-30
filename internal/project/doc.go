// Package project folds CrewEvents into the State projection (ARCHITECTURE §6).
//
// State is a pure fold over the event log: Apply(state, event) returns the
// next state and depends only on its two arguments. It reads no clock, does
// no I/O, and uses no randomness; every time in State comes from event.ts.
// Live view, replay, and export all fold through Apply, so the same log always
// gives the same State (FR-72).
//
// Apply never fails. An event whose kind is not a v0 kind (event.Known is
// false) is treated as a note, and a note changes nothing but Cursor
// (NFR-07). A payload that is missing, not a JSON object, or has a field of
// the wrong type is read as if that field were absent.
//
// After each event's rule, its agent is placed in its run group (Group,
// FR-32): the sub-agents with one parent, type and change, which the
// dashboard draws as one card. Groups follow the logged links; the projector
// infers nothing.
//
// State is bounded whatever the log holds: strings are cut (MaxMessageText,
// MaxIdentText), and agents, changes and requests are capped (MaxAgents,
// MaxChanges, MaxPendingRequests, ResolvedRequestCapacity), with refusals
// counted in State.Dropped.
//
// The TypeScript reducer (web/src/state/store.ts, add-ui-live-state) applies
// the same rules. testdata/sessions holds the shared golden set; its README
// lists the rules a port has to match.
//
// Imports: the standard library and internal/event only (ARCHITECTURE §4,
// checked by internal/archtest).
package project
