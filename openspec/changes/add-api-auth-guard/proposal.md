# Proposal

## Why

The dashboard can approve permissions and steer agents, so any web page in the user's browser or other local process must be unable to call those routes (ARCHITECTURE §11). A per-start token plus Host/Origin validation is the guard every mutating route and the SSE stream will sit behind.

## What Changes

- Generate a random 256-bit token per server start (SEC-02).
- Deliver it only in the URL fragment of the opened dashboard link; never log it; store only its hash in `.specwave/run/server.json` (`0600`).
- Require `Authorization: Bearer <token>` on mutating routes; accept `?token=` only on `GET /v1/stream`.
- Validate `Host` (`127.0.0.1:<port>` or `localhost:<port>`) and `Origin` (when present, must match) on every request (SEC-03).
- Emit no CORS headers.
- Provide reusable middleware so later changes mark a route as `token-required`.

## Capabilities

### New Capabilities
- `api-security`: request authentication and origin validation for the local HTTP API.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend`; dashboard token handling coordinated with `specwave-frontend`
- **Depends on:** `bootstrap-go-skeleton` (not yet archived)
- **Covers:** SEC-02, SEC-03, FR-64 (401 path), ARCHITECTURE §11
- **Paths:** `internal/api/` (middleware), `cmd/specwave/` (token generation, URL printing), `.specwave/run/server.json`
- **SEC:** yes (token and Host/Origin guard). Reviewed by `specwave-security-reviewer` before archive.
- **Docs:** ARCHITECTURE §8 (auth paragraph: which routes require the token), ARCHITECTURE §11 (threat table: verify), ARCHITECTURE §9 (`server.json` holds the token hash: verify), TRD SEC-02/SEC-03 (verify), `.claude/skills/specwave-invariants` Security section (verify).
- **Non-TRD additions:** none. Note: the dashboard keeps the token in memory only, per the `specwave-frontend` role rule; the earlier `sessionStorage` idea is dropped (see design).
- **Out of scope:** CSP headers (`add-web-ui-shell`), the UI reading the fragment (`add-ui-live-state`), route handlers that use the guard (`add-state-stream-api`, `add-approval-broker`, `add-steering-queue`, `add-soft-pause`), `--unsafe-bind` (`bootstrap-go-skeleton`).
