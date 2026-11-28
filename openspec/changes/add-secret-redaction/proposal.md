# Proposal

## Why

Briefs, tool input, and tool output often contain API keys, tokens, and `.env` values. Specwave stores and streams this content, so secrets must be masked before they reach the UI or an export (TRD SEC-06), and users must be able to keep content off disk entirely (`store.capture_content`).

## What Changes

- Add `internal/redact`: masks known secret patterns (API keys, bearer tokens, private key blocks, `.env`-style assignments, URLs with credentials) in content fields.
- Apply masking in the pipeline before events reach the hub and the store's content fields.
- Honour `store.capture_content: false`: adapters drop prompt and tool I/O text and keep only a hash and length.
- Count masked spans per event so the UI can show that something was hidden.

## Capabilities

### New Capabilities
- `secret-redaction`: masking secrets in captured content and supporting metadata-only capture.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-go-backend`; capture-off in the adapter with `specwave-harness-adapter`.
- **Depends on:** `add-claude-code-adapter` (not yet archived), `add-hook-ingest` (not yet archived).
- **Covers:** SEC-06, SEC-09 (text-only rendering stays a UI rule), NFR-01, NFR-05; TRD §7.3 `store.capture_content`; ARCHITECTURE §9 content capture, §11 secrets row.
- **Paths:** `internal/redact/`, `internal/event/` (content field paths per kind), pipeline wiring in `internal/api/`, `internal/adapter/claudecode/` (capture-off), `testdata/hooks/claude-code/` (secret fixtures).
- **SEC:** yes — redaction. Stage 5 gate by `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Docs:** ARCHITECTURE §9 (content capture), §11 (secrets row: pattern list, fixed mask); TRD SEC-06 and §7.3 `store.capture_content` (verify); `.claude/skills/specwave-invariants` (security section), `.claude/skills/specwave-event-model` (storage line).
- **Out of scope:** entropy-based detection; export field stripping (`add-html-export`); UI rendering rules (each UI change).
