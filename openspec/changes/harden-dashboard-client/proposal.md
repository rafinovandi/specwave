# Proposal

## Why

The archive security review of the v0.1 batch found three hardening gaps in the dashboard client. None is exploitable today, and each is a small step toward the documented rule instead of a new rule.

1. `clearToken()` in `web/src/state/token.ts` has no caller outside tests. After the server answers `401` or `403` (it restarted with a new per-start token, or a guard refused the page), the rejected token stays in module memory and the approval and steering calls keep sending it as `Authorization: Bearer`. SEC-02 says the token lives in memory only; a token the server has refused should not stay there, and a later action should fail locally with no request, as it does for a page opened without a token.
2. `loadRecording` in `web/src/state/replay.ts` (the replay driver's `GET /v1/stream`) is the one `fetch` in `web/src` without `credentials: 'omit'`. `approval.ts`, `steer.ts`, and both calls in `stream.ts` set it, and `live.test.ts` asserts it. The replay request carries a bearer header and no cookie is ever set for the dashboard's origin, so nothing leaks today; the rule should hold for every request the page makes.
3. The dashboard's header CSP (`internal/web.CSP`, SEC-08) has no `frame-ancestors`, so a page on another origin can frame the dashboard. A framed copy never has the token (the fragment is not shared with a framed page and the token is not stored anywhere), so it can only show an offline page, but a framed dashboard is a clickjacking surface the strict policy was meant to rule out.

## What Changes

- `web/src/state/live.ts`: one shared connection handler, used by the live path (`startDashboardLive`) and the replay path (`startDashboardReplay`), forwards every connection change to `connection` and calls `clearToken()` when the connection goes `offline` with reason `unauthorized` or `forbidden`. After that, `postDecision` and the steering calls find no token and answer `unauthorized` without a request (their existing no-token branch). A new link, which is a new page load, brings a new token. Tests cover both paths and the later action making no request.
- `web/src/state/replay.ts`: `loadRecording` sends `credentials: 'omit'`. A test asserts it, as `live.test.ts` does for the live snapshot. Every other `fetch` in `web/src` was read: `approval.ts`, `steer.ts`, and `stream.ts` (`/v1/state` and `/v1/stream` through one `request` helper) already set it, and no other non-test file calls `fetch`.
- `internal/web/web.go`: the `CSP` constant, sent as a header on every dashboard response, gains `frame-ancestors 'none'` as its last directive: `default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`. `internal/web/web_test.go`, `internal/api/api_test.go`, and `web/e2e/specs/add-web-ui-shell.spec.ts` pin the exact string and move with it. `make smoke` only checks that the header exists, so it is unchanged. The export page's `<meta>` CSP is unchanged: a meta policy ignores `frame-ancestors`, and the export opens from `file://` and holds no token.
- A Playwright check serves the built dashboard on a free loopback port, loads it under the new header with no console CSP violation, and shows that a page on another origin that frames it gets no dashboard (the browser blocks the frame). Never port 4777.
- Delta specs: MODIFIED "Token kept out of persistent storage" in `dashboard-live-state` (scenarios "Rejected token dropped" and "Replay fetch sends no credentials" added) and MODIFIED "Content Security Policy" in `dashboard-shell` (scenario "Dashboard cannot be framed" added; the exact header string changes).
- Docs: ARCHITECTURE §11 (the CSP threat row and the stale-token note), §12 live connection bullet (the rejected token is dropped), the design-system skill's Safety paragraph, and `openspec/ROADMAP.md` (row 45).

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `dashboard-live-state`: the requirement "Token kept out of persistent storage" also says the page drops a token the server rejected and sends every request without ambient credentials (cookies), and gains the scenarios "Rejected token dropped" and "Replay fetch sends no credentials".
- `dashboard-shell`: the requirement "Content Security Policy" carries the header with `frame-ancestors 'none'` and gains the scenario "Dashboard cannot be framed".

## Impact

- **Roadmap:** not a v0.1 row. Adds row 45 at the end of the "Post-v0.1 fixes" table in `openspec/ROADMAP.md`; no other row is touched (rows 41-43 are being archived and rows 44, 46, 47 are added by parallel changes).
- **Owner:** `specwave-frontend` (owns `web/` and `internal/web/`). Helpers: `specwave-go-backend` for the one string in `internal/api/api_test.go`; `specwave-qa-engineer` for the Playwright spec (stage 4).
- **Depends on:** `add-web-ui-shell` (archived 2026-11-28, `dashboard-shell`, the CSP), `add-ui-live-state` (archived 2026-12-03, `dashboard-live-state`, `token.ts`, `live.ts`, `stream.ts`), `add-session-replay` (archived 2026-12-03, `replay.ts`), `add-approval-inbox-ui` and `add-steer-composer-ui` (both archived 2026-12-03, the callers that read the token from memory).
- **Covers:** SEC-02 (token in memory only, sent as a bearer header), SEC-08 (strict CSP), SEC-09 (unchanged, the page still renders agent text as text nodes), FR-83 (a rejected token shows offline and stops), FR-72 and SEC-07 (replay stays read-only; the replay request carries no credentials).
- **SEC:** yes. Touches the dashboard's token handling and the CSP header; `specwave-security-reviewer` gates stage 5 and archive.
- **Affected paths (ARCHITECTURE §4):** `web/src/state/live.ts`, `web/src/state/live.test.ts`, `web/src/state/replay.ts`, `web/src/state/replay.test.ts`, `web/src/state/token.test.ts` (only if a test of the clear belongs there), `internal/web/web.go`, `internal/web/web_test.go`, `internal/api/api_test.go`, `web/e2e/specs/add-web-ui-shell.spec.ts` (pinned CSP string), and new `web/e2e/specs/harden-dashboard-client.spec.ts`, `web/e2e/playwright.harden-dashboard-client.config.ts`, `web/e2e/harden-dashboard-client.setup.ts` (CI runs every `playwright.*.config.ts`).
- **No new** endpoint, config key, event kind, CLI command, hook response, dependency, or ADR. ADR-068 stays reserved and unused. No TRD risk added. No projection change: the reducer, the Go projector, and `testdata/sessions` are untouched, so there is no parity impact.
- **Docs:**
  - `docs/ARCHITECTURE.md` §11 (the "Agent output injects script into the dashboard" row quotes the CSP: add `frame-ancestors 'none'` and one sentence on why the export's meta policy cannot carry it), §12 "Live connection (ADR-052)" bullet (a `401` or `403` also drops the rejected token from memory). §8 line on the security headers names the CSP without its directives and stays true.
  - `.claude/skills/specwave-design-system/SKILL.md` "Safety" (the quoted CSP); `.claude/skills/specwave-invariants/SKILL.md` names SEC-08 without directives (no change expected, verified by the sweep).
  - `docs/TRD.md` SEC-08 (one line, lists no directives; the docs-keeper decides whether to add "and cannot be framed"), `docs/RESEARCH.md`, `docs/LOGO.md`, `README.md`, `CLAUDE.md` (does not quote the CSP), `docs/CONFIG.md`: no change expected; the docs-keeper sweep verifies.
  - The main spec `dashboard-shell` quotes the CSP exactly; the delta changes it, and archive merges it.
- **Contradictions:** none with an accepted ADR or settled constraint. ADR-052 (fetch stream, token in memory, bearer header) and SEC-02 are applied, not changed; SEC-08 is tightened, not relaxed. No decision for the user.

## Out of scope

- A server-side change to the token (rotation, expiry, a cookie): the per-start token model of SEC-02 and ADR-023 is unchanged.
- `X-Frame-Options: DENY`: `frame-ancestors` supersedes it in every browser the dashboard supports, and a second header would add a second string to keep in step. Not added.
- `redirect: 'error'` and `referrerPolicy: 'no-referrer'` on the replay request (the other drivers set them): the brief and the review finding name credentials only. The page's `Referrer-Policy: no-referrer` header already covers the referrer, and the replay request is same origin.
- The export page's meta CSP (ADR-061): frame-ancestors is ignored in a meta policy, and the file holds no token. Unchanged unless a test says otherwise.
- Any other new directive (`form-action` does not fall back to `default-src`, but the dashboard submits no HTML form); only `frame-ancestors` is added.
- The replay and approval features themselves (`add-session-replay`, `add-approval-inbox-ui` own them); this change only changes what the client holds and sends.
