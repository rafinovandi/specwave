# Proposal

## Why

A first-time user who sees nothing on the dashboard has no way to tell whether the server, the hooks, the harness version, or OpenSpec is at fault. FR-05 requires `specwave doctor` with one remediation per failed check, and the `/specwave` skill (FR-90) needs `specwave status --json` to know what to offer.

## What Changes

- Add `specwave status [--json]`: server running or not, port, PID, version, dashboard URL (without the token), current session id, event count, and per-change stage summary.
- Add `specwave doctor`: checks harness version against the 2.1.307 minimum, OpenSpec CLI presence and version (≥ 1.11, warning only), port availability or ownership, hook wiring for every required event, `.specwave/` permissions, and server health; each failed check prints its reason and one remediation command.
- Both commands are read-only and exit quickly when the server is down.

## Capabilities

### New Capabilities
- `cli-diagnostics`: the `status` and `doctor` commands and their machine-readable output.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-go-backend`
- **Depends on:** `add-config-loading`, `add-state-stream-api`
- **Covers:** FR-05, TRD §7.1 (`status`, `doctor`), FR-14 (version check), FR-26 (never refuse because of OpenSpec version), ARCHITECTURE §15 failure modes
- **Affected paths:** `cmd/specwave/` (`status`, `doctor` subcommands), new `internal/doctor/`, reads `.specwave/run/server.json`, `/healthz`, `/v1/state`
- **Dependencies:** none new.
- **SEC:** yes. Reads the runtime files, including the plaintext token in `run/token`, and sends the token to the token-gated routes; reviewed by `specwave-security-reviewer` before archive.
- **User decision (2026-12-01, option C):** no new route. `specwave status` reads the token from `.specwave/run/token` (owner-only, no-follow checks, matched against `token_hash`) and calls the token-gated `GET /v1/state` (and `GET /v1/sessions` for the event count). Recorded as ADR-051 in ARCHITECTURE §16. The earlier `GET /v1/status` proposal is dropped.
- **Docs:** TRD §7.1 (`status`, `doctor`), ARCHITECTURE §8 (`status` as a `/v1/state` client), §9 (token file readers), §15 (failure modes point to `doctor` and `status`), §16 (ADR-051), README troubleshooting section.
- **Out of scope:** auto-fixing (`doctor --fix`), the `/specwave` skill that consumes `status --json` (`add-specwave-skill`), the command-hook forwarder that doctor may suggest (`add-hook-forwarder`).
