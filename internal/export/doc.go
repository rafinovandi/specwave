// Package export writes a recorded session as one self-contained HTML file
// plus its events.jsonl (FR-70, FR-71; ARCHITECTURE §8 Others, §12).
//
// An export is the embedded export page (internal/web.ExportTemplate, the
// dashboard bundle built with its script and styles inline and a
// Content-Security-Policy meta tag that allows that one script by hash,
// ADR-061) with the session's events inlined in a JSON data block. The
// page feeds them to the same reducer as the live view through the replay
// driver, so live, replay, and export share one code path (ADR-003).
//
// Every event is re-encoded with event.Event.MarshalJSON after the store's
// event.Decode, never copied from the log (§6 canonical-log contract), and
// every '<', '>' and '&' in the data block is a JSON escape, so no event can
// close the block.
//
// Redaction (FR-71, ADR-008, SEC-06): by default an event keeps its
// envelope (ids, times, agent, kind, stage) and, per kind, only the payload
// members on an allowlist of metadata (tool names, paths, statuses,
// timings, token counts); raw_ref and unknown top-level fields are dropped,
// a note keeps only its type, and a kind this version does not know keeps
// no payload. Prompts, tool input and output, message bodies, note text,
// and content hashes are never on the list. With IncludeContent the events
// are kept whole, as stored. Either way every event passes through
// internal/redact once more, so a log written before secret masking still
// leaves no known secret pattern in the export. export.redact: false in the
// configuration never includes content by itself: content needs a
// per-export opt-in (FR-71).
package export
