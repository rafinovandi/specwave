# Proposal

## Why

Every component after ingest (store, projector, enrichers, hub, UI, export) speaks `CrewEvent` (ARCHITECTURE §5, ADR-005). The schema must exist, be validated, and have a stable ordering id before any producer or consumer is written, so harness details never leak downstream.

## What Changes

- `internal/event`: `Event`, `Agent`, `Stage`, `Kind` types as in ARCHITECTURE §5, JSON round-trip.
- The closed list of v0 kinds (session, stage, change, agent, msg, tool, task, approval, steer, pause, worktree, usage, note).
- ULID ids: monotonic within a process, so they totally order events in a session and serve as SSE ids.
- Validation: required fields, known kind or `note`, `parent_source` enum, stage id enum.
- Forward compatibility: unknown fields and unknown kinds from newer logs are preserved on decode/encode (NFR-07).
- `internal/event/otel.go`: documented mapping to OTel GenAI attribute names, no exporter.

## Capabilities

### New Capabilities
- `crew-event-schema`: the harness-independent event record, its kinds, ordering, validation, and compatibility rules.

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-go-backend`; compatibility fixtures with `specwave-qa-engineer`
- **Depends on:** `bootstrap-go-skeleton` (not yet archived)
- **SEC:** no
- **Covers:** ARCHITECTURE §5, ADR-005, NFR-07, NFR-11 (coverage ≥ 80% on the package)
- **Affected paths:** `internal/event/` (new), `testdata/events/` (schema samples)
- **Dependencies:** ULID generation implemented in-package or via a permissive module (see design).
- **Docs:** ARCHITECTURE §5 (kind list and Go types as shipped, `Extra` field for unknown-field preservation, "adding a kind is additive" note), ARCHITECTURE §4 (`testdata/events/` directory); TRD NFR-07 (unsupported-major-version behaviour); `.claude/skills/specwave-event-model` (fields and kinds as shipped).
- **Non-TRD additions (flagged):** `testdata/events/` sample directory and the explicit "v: 1 is reported unsupported" reader behaviour. Both refine NFR-07 without changing it.
- **Out of scope:** payload structs per kind (each producing change), persistence (`add-event-store`), projection (`add-state-projector`), harness mapping (`add-claude-code-adapter`), redaction (`add-secret-redaction`).
