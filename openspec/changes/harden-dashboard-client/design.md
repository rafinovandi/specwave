# Design

## Context

See proposal.md (Why). Three places in the dashboard client fall short of rules the documents already state.

- **Token lifetime.** `web/src/state/token.ts` holds the session token in one module variable. `takeToken()` fills it from the URL fragment; `currentToken()` is read by `approval.ts` (`postDecision`) and `steer.ts` (note and pause calls) when no token is passed; `clearToken()` empties it and has no caller outside tests. `stream.ts` already stops retrying on `401` or `403` and reports `offline` with reason `unauthorized` or `forbidden` through `onConnection` (ARCHITECTURE §12, ADR-052), and `loadRecording` in `replay.ts` throws a `RecordingError` with the same reasons that `startReplay` reports the same way. `live.ts` passes `connection.set` straight through in both paths, so nothing ever reaches `clearToken()`. After a rejection, `postDecision` still finds a token in memory and sends it.
- **Replay request.** `loadRecording` builds its own `fetch` init. The four other call sites (`approval.ts`, `steer.ts`, and `stream.ts`'s one `request` helper that serves both `/v1/state` and `/v1/stream`) set `credentials: 'omit'`. No other non-test file in `web/src` calls `fetch` (`grep -rn "fetch(" web/src` lists the four drivers, plus tests and `web/e2e` Node-side helpers).
- **Framing.** `internal/web.SetHeaders` writes `CSP` on every dashboard response, including `404` and guard rejections (ARCHITECTURE §8). The string has no `frame-ancestors`. The directive is honoured only in an HTTP header, which is how the served UI gets its policy; the export page's `<meta>` policy (ADR-061) cannot carry it.

## Goals / Non-Goals

**Goals**

- A token the server rejected leaves memory at the moment the indicator goes `offline` with `unauthorized` or `forbidden`, in the live path and the replay path, and no later request carries it.
- Every `fetch` in `web/src` sends `credentials: 'omit'`, and a test asserts it for the replay request.
- Every dashboard response carries `frame-ancestors 'none'`, and the Go tests, the e2e spec, the main spec, and the documents quote the same string.

**Non-Goals**

- No change to the server's token model, the guard, the routes, or the SSE protocol.
- No change to the projection or the reducer; `testdata/sessions` is untouched.
- No change to the export page, `redirect`/`referrerPolicy` options of the replay request, or any other directive (proposal, Out of scope).

## Decisions

1. **One shared connection handler in `live.ts` clears the token.** `live.ts` already owns the module-level token flow (`takeToken()` at start) and both drivers' `onConnection` callbacks. A small exported function `handleConnection(c)` (name in the code is the implementer's) does `connection.set(c)` and, when `c.state === 'offline'` and `c.reason` is `unauthorized` or `forbidden`, calls `clearToken()`. `startDashboardLive` and `startDashboardReplay` both pass it as `onConnection`. After the clear, `postDecision` and the steering calls take their existing no-token branch (`{ kind: 'unauthorized' }`, no request), so no component changes. The live driver's own `token` argument is a closure value it no longer uses once it has stopped on a refusal, and a later `startDashboardLive()` call is already ignored (`live !== null`).
   - *Rejected: clear inside `stream.ts` and `replay.ts` when they see the refusal.* Both take the token as an explicit option (tests inject their own), and `token.ts` is the single owner of the page's token; reaching into it from the drivers would make a test of a driver clear shared module state.
   - *Rejected: clear on any `offline`.* `offline` after three failed reconnects (`failures`) means the server may simply be down, and the same token is valid again when it comes back (FR-83: "a server that comes back with the same token recovers without a reload"); only a refusal proves the token is dead.
   - *Rejected: have `approval.ts` and `steer.ts` clear the token when their own call gets `401`.* It would work for a user who acts, but a rejected token should leave memory when the page learns of the rejection, not when the user next clicks. The stream refusal is the earlier and only signal both paths share.
2. **Replay request gets `credentials: 'omit'`, nothing else.** `loadRecording` adds the one option, next to `cache: 'no-store'`. A test calls `loadRecording` with a recording `fetch` and asserts `init.credentials` is `'omit'` (as `live.test.ts` does for `/v1/state`), and the dashboard-level test starts the replay through `startDashboardReplay` to assert the same through the real path. The audit of every other call site is a recorded grep, not new code. `redirect: 'error'` and `referrerPolicy` are not added (proposal, Out of scope).
3. **`frame-ancestors 'none'` is appended to the header CSP constant.** `CSP` becomes `default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`. Every place that pins the string moves in the same change: `internal/web/web_test.go` (`wantCSP`), `internal/api/api_test.go` (`wantCSP`, the guard-rejection and 404 paths), `web/e2e/specs/add-web-ui-shell.spec.ts` (`CSP`), the main spec `dashboard-shell` (through the delta), ARCHITECTURE §11, and the design-system skill. `make smoke` greps only for the header's presence and needs no edit.
   - *Rejected: also send `X-Frame-Options: DENY`.* `frame-ancestors` supersedes it wherever CSP is enforced, which is every browser the dashboard supports (its bundle needs ES modules and `fetch` streaming), and a second header is a second string to keep in step in tests and docs.
   - *Rejected: `frame-ancestors 'self'`.* The dashboard has no use for being framed, even by itself; `'none'` is the tighter rule and costs nothing.
   - *Rejected: put it in the export's `<meta>` CSP.* A meta policy ignores `frame-ancestors` (CSP3), so the directive there would be dead text and the export-lib check that pins the meta policy would have to learn an exception. The export is opened from `file://` and holds no token.
4. **No ADR.** All three items apply rules the documents already state (SEC-02, ADR-052, SEC-08) without choosing between alternatives the ADR log has not settled, and no accepted ADR is contradicted. ADR-068 stays reserved and unused.
5. **No new dependency.** Preact, Vitest, and Playwright with `@axe-core/playwright` (the ADR-021 test-only exception) are already in use. No new Go module or npm package.

## Flows

Flows already drawn in ARCHITECTURE.md are linked: the live connection and reconnect flow is §12 "Live connection (ADR-052)" and the guard order is §8. They are shown here only as far as this change alters them.

### HLD

The parts the change touches, with what is new marked: `live.ts` gains the token clear, `replay.ts` gains the credentials option, and the web server's CSP header gains `frame-ancestors`. The hook route, adapter, pipeline, store, projector, hub, broker, and steer queue are not touched.

```mermaid
flowchart LR
  T[terminal: serve --open link] -->|#token=...| B[browser page]
  B -->|GET / and assets| W[internal/web: SetHeaders]
  W -.->|NEW: CSP gains frame-ancestors none| B
  B --> LV[state/live.ts]
  LV -->|NEW: clearToken on unauthorized or forbidden| TK[(state/token.ts memory)]
  LV --> ST[state/stream.ts: GET /v1/state, /v1/stream]
  LV --> RP[state/replay.ts: GET /v1/stream]
  RP -.->|NEW: credentials omit| API[internal/api guard: Host, Origin, token]
  ST -->|Authorization Bearer, credentials omit| API
  B --> AP[state/approval.ts and steer.ts]
  AP -->|reads token, none after clear: no request| TK
  X[page on another origin] -.->|iframe of the dashboard| B
  B -.->|NEW: browser refuses the frame| X
```

### User flow

What an engineer sees before and after the server rejects the page's token (Decision 1); the new part is that a later Approve or note makes no request.

```mermaid
flowchart TD
  A[engineer opens the link from serve --open] --> B[page reads token, removes it from the address bar]
  B --> C[dashboard live or replay]
  C --> D{server restarted, new token}
  D -->|no| C
  D -->|yes: stream answers 401 or 403| E[indicator: Offline + open the link again]
  E --> F[NEW: rejected token dropped from memory]
  F --> G{engineer presses Approve or sends a note}
  G -->|before: sent the old token again, got 401| H[no change for the user]
  G -->|NEW: no request, action reports session not accepted| I[engineer opens the new link from the terminal]
  I --> B
```

### System flow

One page load under the new header, in order, for a framed copy, the live path, the replay path, and a rejection (Decisions 1 to 3).

```mermaid
flowchart TD
  F1[page on another origin frames the dashboard address] --> F2[GET / : Host, Origin guard]
  F2 --> F3[200 with CSP including frame-ancestors none]
  F3 --> F4[NEW: browser refuses the frame, no dashboard shown]
  O1[engineer opens the dashboard in a tab] --> O2[GET / and assets: same CSP on every response]
  O2 --> O3[startDashboardLive or startDashboardReplay: takeToken from the fragment]
  O3 --> O4[GET /v1/state and /v1/stream: Bearer, credentials omit]
  O3 --> O5[replay link: GET /v1/stream: Bearer, NEW credentials omit]
  O4 --> O6{answer}
  O5 --> O6
  O6 -->|401 or 403| O7[connection offline, reason unauthorized or forbidden]
  O7 --> O8[NEW: clearToken]
  O6 -->|failures, server down| O9[offline, reason failures: token kept, retries continue]
  O8 --> O10[Approve, note, pause: currentToken is null, NEW no request]
```

### Data stores

Where the token and the CSP string live and which of them this change writes; no file, store, or projection is touched (ARCHITECTURE §9 is unchanged).

```mermaid
flowchart LR
  RT[.specwave/run/token and server.json] -->|serve --open prints link| FR[URL fragment]
  FR -->|takeToken, replaceState| MEM[(token.ts module memory)]
  MEM -->|Authorization Bearer| NET[requests: /v1/state, /v1/stream, decision, notes, pause]
  NET -->|401 or 403| LIVE[live.ts connection]
  LIVE -->|NEW clearToken| MEM
  GO[internal/web.CSP constant] -->|NEW frame-ancestors none| HDR[response header on every dashboard path]
  HDR --> TESTS[web_test.go, api_test.go, add-web-ui-shell.spec.ts, dashboard-shell spec]
  NOSTORE[localStorage, sessionStorage, cookies] -.->|never written with the token| MEM
```

### LLD

No runtime flow changes on the server: the guard, routes, SSE protocol, hooks, and store are as in ARCHITECTURE §8 and §12. The sequence below shows the client calls the change alters, in order (Decisions 1 and 2).

```mermaid
sequenceDiagram
  participant Br as Browser page
  participant L as live.ts
  participant T as token.ts
  participant S as specwave serve
  Br->>L: startDashboardLive or startDashboardReplay
  L->>T: takeToken() from the fragment
  L->>S: GET /v1/state, GET /v1/stream (Bearer, credentials omit)
  alt replay link
    L->>S: GET /v1/stream (Bearer, NEW credentials omit)
  end
  S-->>L: 401 or 403 (server restarted)
  L->>L: connection offline, reason unauthorized or forbidden
  L->>T: NEW clearToken()
  Note over L,T: failures or a server that is only down do not clear it
  Br->>T: Approve pressed: currentToken() is null
  T-->>Br: unauthorized, NEW no request to /v1/approvals
```

The state diagram below shows the token's life in the page, which is the data this change moves (Decision 1).

```mermaid
stateDiagram-v2
  [*] --> NoToken: page loads, no fragment token
  [*] --> Held: takeToken() reads the fragment token
  NoToken --> [*]: offline, reason no-token, no request
  Held --> Held: reconnect failures, server down (token still valid)
  Held --> Dropped: NEW offline with unauthorized or forbidden
  Dropped --> [*]: actions answer unauthorized locally, no request
```

Diagram rendering: each diagram is rendered with `npx -y @mermaid-js/mermaid-cli` before the artifact is finished; the result is recorded in tasks.md 1.1 (or "mermaid-cli unavailable" there).

## Risks / Trade-offs

- **A dropped token cannot be recovered without a new link.** That is the documented behaviour already (the indicator says to open the link again, and `stream.ts` stopped retrying), so the user sees no new loss. A `403` from a `Host` or `Origin` guard on a replay page that is merely mis-addressed also clears it; the page was refused as a whole, and the link is the fix.
- **`frame-ancestors 'none'` blocks a legitimate embed.** Nothing in the product frames the dashboard: the plugin, `serve --open`, `replay`, and `demo` open it in a top-level tab, and no e2e spec uses a frame. A user who frames it in their own tool (an IDE preview pane) loses that; the dashboard's token model gives them no way to authenticate a framed copy anyway (the fragment would have to be passed to the frame).
- **A browser that predates CSP3 `frame-ancestors`** shows the page in a frame. A framed copy still has no token, so the exposure is the clickjacking surface the review noted, as today. Accepted, with `X-Frame-Options` rejected above.
- **The Playwright frame check proves the browser's behaviour, not the server's.** The server side (the header string on `/`, `404`, and guard rejections) is asserted by the Go tests; the browser side by one Chromium run.

## Migration Plan

No migration. A running dashboard picks up the new header and client at the next page load; nothing is stored. Rollback is reverting the commit; no file format, route, or setting changes.
