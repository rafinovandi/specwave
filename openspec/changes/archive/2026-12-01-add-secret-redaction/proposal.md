# Proposal

## Why

Briefs, tool input, and tool output often contain API keys, tokens, and `.env` values. Specwave stores and streams this content, so secrets must be masked before they reach the event log, the UI, or an export (TRD SEC-06), and users must be able to keep content off disk entirely (`store.capture_content`).

## What Changes

- Add `internal/redact`: a reviewed table of literal-anchored rules that masks provider API keys, bearer tokens, private key blocks, values of secret-like names (`.env` assignments, headers, flags, JSON keys), and credentials in URLs with the fixed text `[redacted]`. It applies to every string of an event's payload and `Extra` fields, object keys included, so no kind or payload key is missed.
- Record the number of masked spans in the payload (`redacted`), never what was masked or which rule matched.
- Fail closed: when masking fails (invalid payload, panic), drop every content key and keep only its hash and length, mark the payload `redaction_failed: true`, and never panic to the caller.
- Declare the payload content keys in `internal/event` (`ContentKeys`, `DerivedContentKeys`) and the two new payload keys (`PayloadRedacted`, `PayloadRedactionFailed`).
- Verify `store.capture_content: false`, already delivered by `add-claude-code-adapter` (keyed HMAC-SHA-256 hash and length), end to end with redaction and the store.
- Add `internal/redact` to the `internal/archtest` `EventOnly` rule.

## Capabilities

### New Capabilities
- `secret-redaction`: masking secrets in captured content and supporting metadata-only capture.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-go-backend`. `specwave-harness-adapter` runs the stage 2 contract check (content fields against recorded fixtures); capture-off code is not changed here.
- **Depends on:** `add-claude-code-adapter` (archived 2026-11-29, #14; capture off, content keys, hash key). Uses `add-event-store` (archived 2026-11-29, #15) only in the integration test. No longer depends on `add-hook-ingest`: by user decision 2026-11-28 this change merges **before** `add-hook-ingest`, which wires it in (ROADMAP rows 10 and 28).
- **What `add-hook-ingest` must wire:** build one `redact.New(redact.Options{HashKey: <the per-store key it creates for the adapter>})` at start and call `Event` in the per-session pipeline goroutine on every event (adapter output, enricher output, and ingest notes) **after** the hook response is written and **before** `store` append and hub publish; append and publish the returned event, never the input. A `Result.Failed` may be counted in a diagnostic note but never blocks or drops the event. Ingest's NFR-01 load test and fail-open checks (masking panic, malformed JSON, full queue) include secret-bearing 1 MiB payloads.
- **Covers:** SEC-06 (masking before the log and the hub), TRD §7.3 `store.capture_content` (verified, not changed), NFR-05 (fail closed without blocking). NFR-01 is covered by running off the hook response path; its load test runs in `add-hook-ingest`. SEC-09 (agent text rendered as text nodes) stays a UI rule owned by each UI change and is not implemented here.
- **Paths:** `internal/redact/` (new code), `internal/event/content.go` (content keys, payload key names), `internal/archtest/archtest.go` (`EventOnly`), `internal/api/redact_integration_test.go` (test only: adapter → redact → store), `testdata/redact/` (synthetic secret payloads with placeholders; not under `testdata/hooks/`, whose fixtures must be recorded and secret-free).
- **SEC:** yes — redaction. Stage 5 gate by `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Docs:** ARCHITECTURE §4 (`EventOnly` gains `internal/redact`), §5 Payload keys (`redacted`, `redaction_failed`), §6 pipeline (redact step before append), §9 (content capture and masking), §11 (secrets row: rule list, fixed mask, fail closed), §15 (failure row), §16 (ADR-038); TRD SEC-06 and §7.3 `store.capture_content` (verify, no change expected); docs/CONFIG.md `store.capture_content` (verify); `.claude/skills/specwave-invariants` (security section), `.claude/skills/specwave-event-model` (storage line, payload keys); CLAUDE.md "What exists today"; `openspec/ROADMAP.md` rows 10 and 28 (scope).
- **ADR:** ADR-038 (masking design: one rule table over every payload string, literal-anchored matchers instead of `regexp`, fixed mask, count only, fail closed to hash and length).
- **No new endpoint, config key, event kind, or CLI command.** Two payload keys are added (additive, no `v` bump, ADR-020).
- **Out of scope:** entropy-based detection; masking envelope fields (identifiers validated at ingest) and the harness-generated payload keys `cwd`, `transcript_path`, and `child_id`, which correlation and the transcript tailer need verbatim (`child_type`, which the model writes, is masked; stage 3 loop round 1); export field stripping and `--include-content` (`add-html-export`); wiring into the pipeline, the NFR-01 load test, and the hook-path fail-open checks (`add-hook-ingest`); showing the masked count in the UI and projecting it (`add-message-stream`, ROADMAP row 17); counting redaction failures (`add-hook-ingest`); UI rendering rules (each UI change); masking of transcript-derived `msg.*` text happens through the same pipeline call once `add-parent-correlation` and `add-context-meter` emit it.
