# Proposal

## Why

Tech leads running parallel apply need to approve or deny a sub-agent's permission request from the dashboard instead of hunting for the right terminal (TRD G4, §4.3). This must never weaken permission policy: Specwave holds the request only while a human is watching and otherwise steps aside so the terminal prompt appears.

## What Changes

- Add an approval broker that holds a Claude Code `PermissionRequest` hook while at least one dashboard client is connected, up to `approval.hold_seconds` (default 120).
- Respond immediately with an empty body when no client is connected; respond with an empty body on timeout, shutdown, the last viewer disconnecting, or any internal error.
- Add `POST /v1/approvals/{id}/decision` (token-gated) that resolves a held request with `allow` or `deny` plus an optional message.
- Render the decision as `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{...}}}` through the adapter.
- Emit `approval.request` and `approval.decision` events; mark the requesting agent `blocked` while its request is pending.

## Capabilities

### New Capabilities
- `approval-broker`: holding permission requests, resolving them from a human decision, and failing open to the terminal in every other case.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-go-backend`; adapter `Permission`/`Decision` rendering with `specwave-harness-adapter`; fake-harness suite with `specwave-qa-engineer`.
- **Depends on:** `add-hook-ingest` (not yet archived), `add-api-auth-guard` (not yet archived), `add-state-stream-api` (not yet archived).
- **Covers:** FR-60, FR-61, FR-62, FR-64, FR-65, FR-34 (`blocked`), SEC-07, NFR-05; ARCHITECTURE §7.4, §8, ADR-006.
- **Paths:** `internal/approval/`, `internal/api/` (decision route, hook handler branch), `internal/adapter/claudecode/` (Permission, Decision), `internal/project/` (request collection, blocked status), `testdata/hooks/claude-code/`, `testdata/sessions/`.
- **SEC:** yes — approval broker and hook response. Stage 5 gate by `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Docs:** TRD §5.7 (FR-60…FR-65, verify), TRD §7.3 (`approval.hold_seconds` maximum 140 s note, owned by `add-config-loading`); ARCHITECTURE §7.4 (rules: 140 s maximum, outcome values `expired`/`released`), §8 `POST /v1/approvals/{id}/decision` (verify), §10 hooks.json timeout note, §16 (new ADR row); `.claude/skills/specwave-hook-contract` (timeouts section: 140 s maximum).
- **Hold window rule:** Decided by the user 2026-11-28: values above 140 s are rejected at start by `add-config-loading` validation; no clamp. The broker trusts the validated value. ADR row is planned in `add-config-loading`.
- **Out of scope:** inbox UI (`add-approval-inbox-ui`); MCP `request_approval` semantic approvals (v0.2, TRD §3.2); persisting holds across restarts (a restart fails open); secret masking of the deny message (`add-secret-redaction`).
