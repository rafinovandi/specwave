# Design

## Context

`server.json` (ARCHITECTURE §9) holds pid, port, token hash, and start time. `/healthz` returns version and pid without a token; `/v1/state` and `/v1/sessions` require the token, which is kept in server memory and in `.specwave/run/token` (`0600`, ADR-023) for an attaching `serve --open`.

## Goals / Non-Goals

**Goals:**
- Fast, read-only diagnosis with one fix per failure.
- A stable JSON shape the `/specwave` skill can parse.

**Non-Goals:**
- Auto-fixing problems (`doctor --fix`).
- Diagnosing harnesses other than Claude Code.

## Decisions

- **Session and changes from the token-gated routes (user decision 2026-12-01, option C; ADR-051).** `status` reads `server.json`, calls `/healthz`, then reads this start's token from `.specwave/run/token` and calls `GET /v1/state` (session id, change ids, order, and stages) and `GET /v1/sessions` (the current session's `events`). The token is used only when `.specwave/` and `run/` are private directories of this user, the file is a private, user-owned regular file with one link opened without following a symlink, and it hashes to `token_hash`; it is sent only as `Authorization: Bearer` to a loopback address, with no proxy and no redirects, and is never printed. Any failure leaves `session` `null` and `changes` `[]` and exits 0. A change's current stage is the furthest stage in workflow order whose status is not `queued`, printed with that status (`changes[]` is `{"id","stage","status"}`; `stage` and `status` are `""` before any stage started). The event count comes from `meta.json` through `/v1/sessions`, so a session held only in memory (degraded store) reports `0`. Rejected: an unauthenticated metadata-only `GET /v1/status` (option A in the proposal, widens the token-free surface); a log replay in the CLI (slower, duplicates the projector).
- **Dashboard URL printed without fragment.** The token lives only in the URL the server opens itself; `status` prints the base URL and tells the user to run `specwave serve --open` for an authenticated tab.
- **Checks as a table of small functions.** Each check returns `{name, ok, warn, reason, fix}`; output and exit code are derived from the table, so every check is unit-testable with fakes.
- **Hook wiring read from Claude Code settings and the plugin's `hooks/hooks.json`.** Doctor reports which required events (TRD FR-10 list subset registered in ARCHITECTURE §10) are missing.
- **Harness version from `claude --version`** with a 2 s timeout; absence is a warning.
- **Fix commands never carry an untrusted name unquoted (stage 5 round 1).** Names under `.specwave/` can come from a cloned repository, so a fix that names an entry prints it relative to the project directory and quoted for the shell it targets (POSIX single quotes; on Windows double quotes for cmd.exe, `rmdir` for a link or junction to a directory); a name with a control, format, or separator character, or one cmd.exe or PowerShell cannot take inside double quotes, gets a command that names no entry. Reasons replace C0, C1, format (bidi), and separator characters. `kill <pid>` is printed for another server's port only when the OS names the same pid as `/healthz`.
- **A refused runtime entry is removed, never chmodded (stage 5 round 2).** When the server health check cannot use the runtime tree because `.specwave/`, `run/`, or a run file is a symbolic link, the wrong type, owned by another user, or hard-linked (SEC-05), its one fix removes that entry without following it, named relative to the project: `rm -f` for a link or a file, `rm -r` for a directory (with `sudo` when another user owns it), on Windows `del`, `rmdir` for a link or junction to a directory, `rmdir /S` for a directory. A mode change repairs none of these, and GNU `chmod` follows a link named on its command line, so `chmod -R go-rwx .specwave` on a linked `.specwave` would change a tree outside the project chosen by a cloned repository. The Windows fixes are cmd.exe commands; a name holding a character special to cmd.exe (`%`, `!`, `"`) or inside PowerShell double quotes (`$`, backtick, `[`, `]`) gets `dir /AL /S .specwave` instead, so a fix pasted into PowerShell cannot expand anything.
- **Mode check refinements (stage 5 round 1).** `.specwave/config.yaml`, the user's project configuration that a repository may commit, is a warning (fix `chmod 600 .specwave/config.yaml`) when group or others can read it, and a failure when they can write it; every other entry keeps the `0700`/`0600` rule.
- **Wiring reachability (stage 5 round 1).** The wiring check warns when events are wired only by HTTP hooks whose port is not the configured port (for example `hooks/hooks.json`, port 4777, with `port: 5000`); a forwarder command hook reaches any port.

## Flows

### HLD

What `status` and `doctor` read; the commands and the doctor checks are new, no route is added, and nothing is written (decision: session and changes from the token-gated routes).

```mermaid
flowchart LR
  user(["Engineer"]) --> cli["specwave status / specwave doctor NEW"]
  cli --> rt[(".specwave/run/server.json")]
  cli --> hz["GET /healthz"]
  cli --> tk[(".specwave/run/token, private checks")]
  cli --> st["GET /v1/state and /v1/sessions, Bearer token"]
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
    C->>F: read run/token (private, no-follow, matches token_hash)
    C->>S: GET /v1/state and /v1/sessions, Authorization Bearer, Host 127.0.0.1:port
    S-->>C: session id, change stages, event count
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
  token[(".specwave/run/token")] --> cli
  proj[("server in-memory projection")] --> api["GET /v1/state and /v1/sessions"] --> cli
  cli --> out["stdout only"]
```

## Risks / Trade-offs

- [Claude Code settings layout changes] → Parse defensively; an unreadable settings file is a warning with the path, not a crash.
- [`status` reads the plaintext token] → Only after the owner, link, mode, and no-follow checks and a `token_hash` match; sent to loopback only, never printed or logged; tests grep every output for the token. Reviewed by `specwave-security-reviewer`.
