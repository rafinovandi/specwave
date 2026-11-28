// Package event defines the CrewEvent schema, ULID ids, and validation
// (ARCHITECTURE §5, ADR-005).
//
// It is the leaf package of the server: it imports only the standard
// library and nothing else from this repository, so every producer
// (adapters, enrichers) and consumer (store, projector, hub, export) can
// depend on it without cycles. Harness-specific field names never appear
// here; adapters translate them into an Event.
//
// # Compatibility (NFR-07)
//
// Schema evolution is additive. Adding a field or a kind does not change
// SchemaVersion; only a breaking change does. Readers therefore:
//
//   - keep unknown top-level fields in Event.Extra and write them back on
//     encode, and keep Payload as raw JSON, so nothing a newer writer added
//     is lost;
//   - accept kinds they do not know (Decode never rejects a kind), so logs
//     from newer writers replay; consumers that do not recognise a kind
//     (Known reports false) treat it like a note;
//   - reject an event whose v is not SchemaVersion with an error matching
//     ErrUnsupportedVersion, instead of misinterpreting it.
//
// Validate is the producer-side check run at ingest. It is stricter than
// Decode: it rejects unknown kinds so producers are forced through the
// KindNote fallback (FR-13). Replay never calls Validate.
//
// # Ordering
//
// Event ids are ULIDs assigned at ingest by NewID. They are monotonic within
// a process, so sorting ids as strings yields ingest order, including for
// events created in the same millisecond (NFR-06). The id doubles as the SSE
// event id.
//
// # Telemetry
//
// otel.go documents how fields map to OpenTelemetry GenAI names. The package
// emits nothing and makes no network calls (NFR-10).
package event
