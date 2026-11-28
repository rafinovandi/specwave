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
- **Depends on:** `add-config-loading`, `add-state-stream-api` (neither archived yet)
- **Covers:** FR-05, TRD §7.1 (`status`, `doctor`), FR-14 (version check), FR-26 (never refuse because of OpenSpec version), ARCHITECTURE §15 failure modes
- **Affected paths:** `cmd/specwave/` (`status`, `doctor` subcommands), new `internal/doctor/`, reads `.specwave/run/server.json`, `/healthz`, `/v1/state`
- **Dependencies:** none new.
- **SEC:** yes. Adds an unauthenticated loopback endpoint and reads the runtime file; reviewed by `specwave-security-reviewer` before archive.
- **Pending user decision (config rule: non-TRD addition):** `GET /v1/status` is not in TRD §7.2 or ARCHITECTURE §8. It returns metadata only (session id, event count, change stages), behind the same Host/Origin checks and without a token, so `specwave status` can work without the token on disk (SEC-02). If accepted, plan ADR-015 "Unauthenticated metadata-only status endpoint for the CLI" in ARCHITECTURE §16. If rejected, `status` falls back to `server.json` and `/healthz` only and drops `session` and `changes` from its JSON.
- **Docs:** TRD §7.1 (`status`, `doctor`), TRD §7.2 (add `GET /v1/status`), ARCHITECTURE §8 (endpoint contract), ARCHITECTURE §15 (failure modes point to `doctor`), ARCHITECTURE §16 (ADR-015), README troubleshooting section.
- **Out of scope:** auto-fixing (`doctor --fix`), the `/specwave` skill that consumes `status --json` (`add-specwave-skill`), the command-hook forwarder that doctor may suggest (`add-hook-forwarder`).
