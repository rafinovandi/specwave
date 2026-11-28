# Proposal

## Why

Hooks are Specwave's only input from the agent. The endpoint that receives them must never be the reason a session stalls (ARCHITECTURE §1 principle 1, NFR-05) and must acknowledge fast enough that users do not feel it (NFR-01). This change wires adapter → enrich → store → project into a running pipeline behind that endpoint.

## What Changes

- Add `POST /v1/hooks/{harness}`: loopback only, no token, body ≤ 1 MiB (SEC-04).
- Always answer 2xx with an empty body or a JSON object; malformed input gets `{}` and a `note` event (ARCHITECTURE §8).
- Decode with the registered adapter, push events onto a bounded channel (4,096), respond immediately.
- Run one pipeline goroutine per session: enrich → append → project → publish.
- On a full channel, drop the event, count the drop, record a `note` with the counter, still answer 200.
- Provide a response-composer seam so later changes (approvals, steering) can contribute a hook response without touching the handler.
- Unknown harness names answer `{}` and record a `note`.

## Capabilities

### New Capabilities
- `hook-ingest`: fail-open, low-latency reception of harness hook payloads and their ordered processing into the event log and projection.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend`; load test and fail-open checks with `specwave-qa-engineer`; fixture contract check by `specwave-harness-adapter`
- **Depends on:** `add-claude-code-adapter`, `add-event-store`, `add-state-projector` (none archived yet)
- **Covers:** FR-06, FR-11, FR-12, FR-13, SEC-04, SEC-07, SEC-12, FR-6D, NFR-01, NFR-05
- **Paths:** `internal/api/` (hook handler, responder seam), `internal/hub/` (publish seam), `cmd/specwave/` (wiring)
- **SEC:** yes (hook endpoint). Reviewed by `specwave-security-reviewer` before archive.
- **Docs:** ARCHITECTURE §6 Concurrency model (global channel + dispatcher to per-session goroutines), ARCHITECTURE §8 `POST /v1/hooks/{harness}` (responder guard that discards forbidden bodies), ARCHITECTURE §15 (ingest queue full), `.claude/skills/specwave-hook-contract` Allowed responses (verify), `.claude/skills/specwave-event-model` Pipeline (verify).
- **Non-TRD additions:** the responder output guard (a responder body containing `updatedInput` or `continue: false` is discarded and `{}` returned) enforces FR-6D/SEC-12 at the seam; recorded in ARCHITECTURE §8.
- **Out of scope:** SSE and state endpoints (`add-state-stream-api`), token auth (`add-api-auth-guard`; hooks carry no token), permission holds (`add-approval-broker`), note and pause responses (`add-steering-queue`, `add-soft-pause`), redaction (`add-secret-redaction`), command-hook forwarder (`add-hook-forwarder`).
