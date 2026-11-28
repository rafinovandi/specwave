# Design

## Context

`server.json` (ARCHITECTURE §9) holds pid, port, token hash, and start time. `/healthz` returns version and pid without a token; `/v1/state` requires the token, so `status` cannot use it directly.

## Goals / Non-Goals

**Goals:**
- Fast, read-only diagnosis with one fix per failure.
- A stable JSON shape the `/specwave` skill can parse.

**Non-Goals:**
- Auto-fixing problems (`doctor --fix`).
- Diagnosing harnesses other than Claude Code.

## Decisions

- **Local status endpoint for summary data.** `status` reads `server.json`, calls `/healthz`, then calls a loopback-only `GET /v1/status` that returns session id, event count, and change stages without content. Alternative: put the token on disk in plaintext so the CLI can call `/v1/state`; rejected (SEC-02 keeps only a hash on disk). Alternative: give `status` its own log replay; rejected, slower and duplicates the projector.
- **Dashboard URL printed without fragment.** The token lives only in the URL the server opens itself; `status` prints the base URL and tells the user to run `specwave serve --open` for an authenticated tab.
- **Checks as a table of small functions.** Each check returns `{name, ok, warn, reason, fix}`; output and exit code are derived from the table, so every check is unit-testable with fakes.
- **Hook wiring read from Claude Code settings and the plugin's `hooks/hooks.json`.** Doctor reports which required events (TRD FR-10 list subset registered in ARCHITECTURE §10) are missing.
- **Harness version from `claude --version`** with a 2 s timeout; absence is a warning.

## Flows

### HLD

What `status` and `doctor` read; the `GET /v1/status` endpoint and the doctor checks are new, and nothing is written (decision: local status endpoint; pending user decision).

```mermaid
flowchart LR
  user(["Engineer"]) --> cli["specwave status / specwave doctor NEW"]
  cli --> rt[(".specwave/run/server.json")]
  cli --> hz["GET /healthz"]
  cli --> st["GET /v1/status NEW, metadata only"]
  cli --> cc["claude --version"]
  cli --> os["openspec --version"]
  cli --> hk[("hooks/hooks.json and Claude Code settings")]
  cli --> port["port 4777 owner"]
  st --> pj[("in-memory projection")]
```

### LLD

The `specwave status` sequence with and without a running server (decision: dashboard URL printed without the token).

```mermaid
sequenceDiagram
  participant U as Engineer
  participant C as specwave status
  participant F as server.json
  participant S as Server
  U->>C: specwave status --json
  C->>F: read pid and port
  alt no runtime file or connection refused
    C-->>U: running false, start command, exit within 1 s
  else server up
    C->>S: GET /healthz
    S-->>C: ok, version, pid
    C->>S: GET /v1/status with Host 127.0.0.1:4777
    S-->>C: session id, event count, change stages
    C-->>U: JSON object without token
  end
```

How one doctor check becomes output and an exit code (decision: checks as a table of small functions).

```mermaid
flowchart TD
  run["run each check with fakes or real probes"] --> r{"result"}
  r -- ok --> okl["print pass line"]
  r -- warn --> wl["print warning, does not fail: OpenSpec missing or unknown version"]
  r -- fail --> fl["print reason and exactly one fix command"]
  okl --> agg{"any fail?"}
  wl --> agg
  fl --> agg
  agg -- yes --> e1["exit non-zero"]
  agg -- no --> e0["exit 0"]
```

### User flow

A first-time user who sees an empty dashboard (FR-05).

```mermaid
flowchart LR
  a["Dashboard shows nothing"] --> b["Run specwave doctor"]
  b --> c{"all checks pass?"}
  c -- no --> d["Read the failed check and run its one fix command"]
  d --> b
  c -- yes --> e["Run specwave status to see session and changes"]
```

### System flow

The order of probes inside `doctor`; every probe is read-only with a short timeout (decision: harness version from `claude --version` with 2 s timeout).

```mermaid
flowchart LR
  d["cmd/specwave doctor"] --> v1["claude --version, 2 s"]
  v1 --> v2["openspec --version, 2 s"]
  v2 --> p["port 4777 owner lookup"]
  p --> h["parse hooks.json and settings for FR-10 events"]
  h --> m["stat .specwave/ modes 0700 and 0600"]
  m --> s["GET /healthz"]
  s --> out["table output and exit code"]
```

### Data stores

Every store the diagnostics read; none is written (requirement: diagnostics are read-only).

```mermaid
flowchart LR
  rt[(".specwave/run/server.json")] --> cli["status and doctor"]
  hooks[("hooks/hooks.json")] --> cli
  settings[("Claude Code settings")] --> cli
  modes[(".specwave/ dir and file modes")] --> cli
  proj[("server in-memory projection")] --> api["GET /v1/status"] --> cli
  cli --> out["stdout only"]
```

## Risks / Trade-offs

- [Claude Code settings layout changes] → Parse defensively; an unreadable settings file is a warning with the path, not a crash.
- [`/v1/status` widens the unauthenticated surface] → It returns metadata only (ids, counts, stage names) and enforces the same Host/Origin checks; reviewed by `specwave-security-reviewer`.
