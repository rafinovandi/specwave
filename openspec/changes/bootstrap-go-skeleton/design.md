# Design

## Context

Greenfield repository (see proposal.md). ARCHITECTURE §4 fixes the layout, §14 the build flags, §9 the runtime directory. Later changes add routes to the same `http.Server`, so the skeleton sets the mux and lifecycle shape.

## Goals / Non-Goals

**Goals:** one buildable module; a lifecycle every later change plugs into; dependency-rule lint in CI from day one.

**Non-Goals:** config file loading (change `add-config-loading`), token and Host/Origin checks (`add-api-auth-guard`), embedded UI (`add-web-ui-shell`), release packaging (`add-release-pipeline`).

## Decisions

- **CLI parsing with the standard `flag` package and a small subcommand switch.** Alternative: cobra. Rejected to keep zero third-party dependencies and a small binary.
- **Attach detection via `server.json` + `/healthz`.** Read pid/port from `server.json`, probe `/healthz`; if it answers with our pid, attach. Stale file (dead pid or no answer) is replaced. Alternative: lock file with `flock`. Rejected: not portable to Windows without extra code, and the health probe is needed anyway.
- **`--detach`** re-execs the binary with stdout/stderr redirected to `.specwave/run/server.log`, then waits until `/healthz` answers (max 2 s) before returning. The SessionStart hook depends on this returning fast.
- **Owning-process lookup** is best effort: `lsof`/`netstat` on Unix, `netstat -ano` on Windows; failure falls back to "port 4777 is in use".
- **Name constant** lives in `internal/brand` (`Name = "specwave"`); directory, binary, and messages derive from it.
- **Dependency lint** as a Go test (`internal/archtest`) that walks `go list -deps` output, so it needs no extra tool.

## Flows

### HLD

The parts this change creates (marked new): the binary, its lifecycle commands, the runtime directory, and `/healthz`, which every later change plugs into (decision: attach via `server.json` + `/healthz`).

```mermaid
flowchart LR
  user(["Engineer / SessionStart hook"])
  subgraph bin["specwave binary (new)"]
    cli["CLI: serve, stop, version (new)"]
    srv["http.Server on 127.0.0.1:4777 (new)"]
    hz["GET /healthz (new)"]
  end
  run[(".specwave/run/server.json, server.log (new)")]
  git[(".git/info/exclude")]
  user --> cli
  cli --> srv
  srv --> hz
  cli <--> run
  cli --> git
```

### LLD

How `specwave serve` decides between attaching, replacing a stale file, starting, or reporting a port conflict (decisions: attach detection, owning-process lookup, loopback-only bind).

```mermaid
flowchart TD
  start["specwave serve --port 4777"] --> bind{"non-loopback address?"}
  bind -- "yes, no --unsafe-bind" --> refuse["exit 2: explain --unsafe-bind"]
  bind -- "no, or flag given" --> rj{".specwave/run/server.json exists?"}
  rj -- yes --> probe{"pid alive and GET /healthz returns same pid?"}
  probe -- yes --> attach["print existing URL, exit 0"]
  probe -- no --> stale["remove stale server.json"]
  rj -- no --> listen
  stale --> listen{"listen 127.0.0.1:port"}
  listen -- "EADDRINUSE" --> owner["lsof / netstat owner lookup, best effort"] --> conflict["exit 1: port in use by owner"]
  listen -- ok --> write["write server.json 0600, add .specwave/ to .git/info/exclude"] --> detach{"--detach?"}
  detach -- yes --> child["re-exec child, logs to run/server.log, wait for /healthz up to 2 s"] --> done["exit 0"]
  detach -- no --> fg["serve in foreground"]
```

How `specwave stop` ends the recorded server (decision: pid from `server.json`).

```mermaid
sequenceDiagram
  participant U as User
  participant C as specwave stop
  participant F as server.json
  participant S as server process
  U->>C: specwave stop
  C->>F: read pid, port
  alt file missing or pid dead
    C-->>U: nothing was running, exit 0
  else running
    C->>S: SIGTERM, Windows: process kill
    S->>S: http.Server.Shutdown
    S->>F: remove server.json
    C-->>U: stopped, exit 0
  end
```

### User flow

What the engineer experiences from first start to stop (decision: idempotent start).

```mermaid
flowchart LR
  a["Engineer opens a project"] --> b["SessionStart hook runs specwave serve --detach --quiet"]
  b --> c{"server already running?"}
  c -- yes --> d["attaches, no second process"]
  c -- no --> e["server starts on 127.0.0.1:4777"]
  d --> f["dashboard URL available"]
  e --> f
  f --> g["engineer runs specwave stop when done"]
```

### System flow

Order of calls inside the binary on start (decisions: standard `flag` subcommands, detach re-exec).

```mermaid
flowchart LR
  m["cmd/specwave main"] --> p["flag parse, subcommand switch"]
  p --> rt["internal runtime dir: mkdir 0700"]
  rt --> ex["git exclude update"]
  ex --> lis["net.Listen tcp 127.0.0.1:port"]
  lis --> mux["http.ServeMux: /healthz"]
  mux --> sj["write run/server.json"]
  sj --> sv["http.Server.Serve"]
```

### Data stores

Files this change reads and writes; no event data yet (decision: runtime file as attach source, modes per SEC-05).

```mermaid
flowchart LR
  cli["specwave CLI"] -- "write pid, host, port, token_hash, started_at, version" --> sj[(".specwave/run/server.json 0600")]
  cli -- "read on serve and stop" --> sj
  srv["server"] -- "stdout, stderr when detached" --> log[(".specwave/run/server.log 0600")]
  cli -- "append .specwave/ once" --> ge[(".git/info/exclude")]
  hz["GET /healthz"] -- "version, pid from memory" --> client["client"]
```

## Risks / Trade-offs

- [Stale `server.json` after a crash] → always verify pid and `/healthz` before attaching.
- [Detached child outlives its project on Windows] → `stop` uses the recorded pid; documented limitation until `doctor` lands.
- [Port lookup tools missing] → message degrades gracefully; never blocks start.
