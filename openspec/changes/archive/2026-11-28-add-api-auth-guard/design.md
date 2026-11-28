# Design

## Context

ARCHITECTURE §8 lists which routes need the token; §11 defines the threat model. The hook endpoint is deliberately token-free (SEC-04 compensates) but still passes Host validation.

## Goals / Non-Goals

**Goals:** one middleware chain applied to every route; opt-in token requirement per route.

**Non-Goals:** CSP headers (`add-web-ui-shell`), user accounts, token rotation during a run, non-loopback auth.

## Decisions

- **Token:** 32 bytes from `crypto/rand`, base64url. Stored in memory and in `.specwave/run/token` (0600, read by an attaching `serve --open`; user decision 2026-11-28); `server.json` holds `sha256(token)` so `specwave status` can confirm a token without knowing it. Alternative: persistent token — survives restarts and widens exposure.
- **Comparison** with `crypto/subtle.ConstantTimeCompare`.
- **Delivery:** dashboard URL `http://127.0.0.1:4777/#token=…`; the fragment is never sent to the server, so access logs cannot capture it. The UI reads it and keeps it in memory only, never in `sessionStorage`, `localStorage`, or logs (the `specwave-frontend` role rule). A reload therefore needs the link again, which `specwave serve --open`, `/specwave`, and `specwave status` print. Alternatives: `sessionStorage` — survives reloads but is readable by any script on the origin and outlives the need; cookie — needs CSRF handling and survives the tab.
- **Middleware order:** Host check → Origin check → (route) token check. Host/Origin run on all routes including `/v1/hooks` and `/healthz`.
- **Log hygiene:** request logger redacts `Authorization` and `token` query values before writing.

## Flows

### HLD

The guard is a middleware chain in front of every route; token generation happens at serve start (in-memory token, hash on disk decision).

```mermaid
flowchart LR
  br["Browser dashboard"] --> mw["Host check, Origin check<br/>NEW"]
  cc["Claude Code hooks"] --> mw
  mw --> tok["token-required wrapper<br/>NEW"]
  tok --> rt["mutating routes and /v1/stream"]
  mw --> open["/v1/hooks, /healthz"]
  srv["specwave serve"] -->|sha256 token| sj[("server.json 0600")]
  srv -->|URL with token fragment| br
```

### LLD

Decision path for one request (middleware order decision: Host, then Origin, then token).

```mermaid
flowchart TD
  r["request"] --> h{"Host is 127.0.0.1:port or localhost:port?"}
  h -- no --> f1["403"]
  h -- yes --> o{"Origin present?"}
  o -- yes --> om{"Origin matches?"}
  om -- no --> f2["403"]
  om -- yes --> t{"route token-required?"}
  o -- no --> t
  t -- no --> ok["handler"]
  t -- yes --> b{"Bearer valid, or token query on /v1/stream?"}
  b -- no --> f3["401, no side effect"]
  b -- yes --> ok
```

Token lifetime from start to the browser (fragment never reaches the server).

```mermaid
sequenceDiagram
  participant S as specwave serve
  participant F as server.json
  participant B as Browser
  S->>S: 32 bytes from crypto/rand
  S->>F: write sha256 of token
  S->>B: open 127.0.0.1:4777 with token in fragment
  B->>B: read fragment, keep in memory, replaceState
  B->>S: GET /v1/state with Authorization Bearer
  S-->>B: 200
```

### User flow

A user opens the dashboard from the printed link; a malicious page cannot act on their behalf (SEC-02, SEC-03).

```mermaid
flowchart LR
  u["Engineer runs specwave serve --open"] --> l["link with token opens"] --> d["dashboard works"]
  m["Other web page in the browser"] --> x["calls 127.0.0.1:4777"] --> rej["rejected by Origin or token"]
```

### System flow

Route registration and middleware composition at start.

```mermaid
flowchart LR
  st["serve start"] --> g["generate token"] --> w["write hash"] --> mux["build mux"] --> wrap["wrap all routes with Host and Origin"] --> tr["mark token-required routes"] --> lis["listen 127.0.0.1:4777"]
```

### Data stores

Where the token exists and where it must never appear (log redaction decision).

```mermaid
flowchart LR
  mem["token in server memory"] --> hash[("server.json: sha256 only")]
  mem --> tf[("run/token 0600, removed on stop")]
  tf --> att["attaching serve --open"]
  mem --> url["URL fragment"] --> bmem["browser memory"]
  mem -. never .-> log[("server.log, redacted")]
```

## Risks / Trade-offs

- [Token visible in browser history via fragment] → Fragment cleared with `history.replaceState` after the UI reads it.
- [Reload loses the in-memory token] → Accepted for safety; the UI shows a "reopen the dashboard link" notice on 401 and the CLI reprints the URL.
- [Other local processes can read the `0600` file only as the same user] → Accepted; hash is not usable as a token.
- [Some tools send `Origin: null`] → Treated as a mismatch and rejected.
