# Design

## Context

See proposal.md. ARCHITECTURE §10 gives an illustrative `hooks.json` whose field names must be checked against the current hooks reference. The port is fixed at 4777 because HTTP hook `url` interpolation is undocumented (R1).

## Goals / Non-Goals

**Goals:** two-command install; hooks that never block; launcher with no runtime beyond `sh`/PowerShell and `curl`/`Invoke-WebRequest`.

**Non-Goals:** the real `/specwave` skill (later change); Homebrew and `curl | sh` installers; dynamic ports.

## Decisions

- **Pinned checksums in `bin/checksums.txt`**, generated at release time for the five FR-03 targets. Alternative: fetch `checksums.txt` from the release. Rejected: an attacker who controls the release controls both.
- **Version from `plugin.json`** read by the launcher with `sed`/`ConvertFrom-Json` to avoid a `jq` dependency.
- **Atomic cache write:** download to a temp file in the cache dir, verify, `chmod 0755`, rename.
- **One SessionStart group with the command hook first, HTTP hook second**, relying on in-order execution within a group; verify ordering during implementation and fall back to the HTTP hook tolerating a not-yet-ready server (it fails open anyway).
- **Field names validated** against the live hooks reference during implementation; record the doc date in a comment-free `hooks/README.md`.

## Flows

### HLD

The plugin files (new) between Claude Code and the specwave binary, and where the binary comes from (decisions: pinned checksums, hooks in the plugin's own `hooks.json`).

```mermaid
flowchart LR
  cc["Claude Code"] -- "loads" --> pl["plugin: .claude-plugin/plugin.json, hooks/hooks.json (new)"]
  pl -- "SessionStart command hook" --> la["bin/specwave or bin/specwave.ps1 launcher (new)"]
  la -- "exec" --> sw["specwave serve --detach --quiet"]
  la -- "download if missing" --> gh["GitHub Releases asset"]
  la -- "verify against" --> ck[("bin/checksums.txt (new)")]
  la <--> cache[("~/.cache/specwave/version/")]
  pl -- "HTTP hooks POST /v1/hooks/claude-code" --> sw
  sk["skills/specwave/SKILL.md placeholder (new)"] --- pl
```

### LLD

Launcher decision path; every failure branch exits 0 (decisions: version from `plugin.json`, atomic cache write, fail-open launcher).

```mermaid
flowchart TD
  s["bin/specwave args"] --> v["read version from plugin.json"]
  v --> p{"specwave of this version on PATH?"}
  p -- yes --> run["exec it with args"]
  p -- no --> c{"~/.cache/specwave/version/specwave exists?"}
  c -- yes --> run
  c -- no --> d{"download asset for OS and arch"}
  d -- "network error" --> f1["stderr one line, exit 0"]
  d -- ok --> h{"SHA-256 equals pinned value in bin/checksums.txt?"}
  h -- no --> f2["delete temp file, stderr mismatch, exit 0"]
  h -- yes --> mv["chmod 0755, rename into cache"] --> run
```

How a session start brings the server up before the first HTTP hook (decision: one SessionStart group, command hook first).

```mermaid
sequenceDiagram
  participant CC as Claude Code
  participant L as bin/specwave
  participant S as specwave server
  CC->>L: SessionStart command hook
  L->>S: serve --detach --quiet
  S-->>L: /healthz up
  L-->>CC: exit 0
  CC->>S: SessionStart HTTP hook POST /v1/hooks/claude-code
  alt server down
    CC->>CC: hook fails, session continues
  end
```

### User flow

The install experience from the engineer's side (decision: two-command marketplace install).

```mermaid
flowchart LR
  a["Engineer runs /plugin marketplace add santekno/specwave"] --> b["runs /plugin install specwave@specwave"]
  b --> c["starts a session"]
  c --> d["launcher finds or fetches verified binary"]
  d --> e["server running, /specwave available"]
  d -. "any failure" .-> f["one stderr line, session works without dashboard"]
```

### System flow

Hook registration order as Claude Code sees it (decision: event coverage and timeouts per FR-10).

```mermaid
flowchart LR
  hj["hooks/hooks.json"] --> ss["SessionStart: command then HTTP, timeout 2"]
  hj --> obs["PreToolUse, PostToolUse, PostToolUseFailure, SubagentStart, SubagentStop, UserPromptSubmit, UserPromptExpansion, TaskCreated, TaskCompleted, Stop, Notification, SessionEnd: HTTP timeout 2"]
  hj --> pr["PermissionRequest: HTTP timeout 150"]
  ss --> url["http://127.0.0.1:4777/v1/hooks/claude-code"]
  obs --> url
  pr --> url
```

### Data stores

Files the launcher reads and writes (decision: atomic cache write, pinned checksums in the plugin).

```mermaid
flowchart LR
  pj[("plugin.json: version")] -- read --> la["launcher"]
  ck[("bin/checksums.txt: pinned SHA-256")] -- read --> la
  gh["release asset"] -- download --> tmp[("cache temp file")]
  tmp -- "verify then rename" --> bin[("~/.cache/specwave/version/specwave 0755")]
  la -- exec --> bin
```

## Risks / Trade-offs

- [Hook schema drift] → contract test parsing `hooks.json` against the event list; re-check on each Claude Code minor.
- [Download on first session adds latency] → `--detach` start is backgrounded; first session may miss early events, acceptable.
- [PowerShell execution policy blocks `.ps1`] → document; launcher exits 0 either way.
