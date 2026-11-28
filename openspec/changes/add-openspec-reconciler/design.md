# Design

## Context

Observed on OpenSpec 2.2.0: `openspec list --json` returns `{changes: [{name, completedTasks, totalTasks, lastModified, status}], root}`; `openspec status --all --json` returns `{changes: [{changeName, schemaName, artifacts: [{id, status, requires, missingDeps}], …}]}`. 1.x shapes must be covered by fixtures (FR-26). I/O enrichers run in their own goroutine and feed ordinary events back (ARCHITECTURE §6).

## Goals / Non-Goals

**Goals:**
- One `change.sync` event per change whose CLI view changed; nothing emitted when unchanged.
- Deterministic fold of `change.sync` in the projector.

**Non-Goals:**
- Custom schemas beyond the default `spec-driven` mapping (v0.3).
- Stores (`--store`) and multi-repo (v0.3).

## Decisions

- **Run CLI with `exec.CommandContext`, cwd = session `cwd`, 3 s context**. Using a Go library or reading `openspec/` directly was rejected (ADR-009).
- **Diff before emit**: keep the last CLI view per change in the enricher; emit `change.sync` only on change. Keeps the log small during 5 s polling.
- **Decode leniently**: unknown fields ignored, missing fields left zero; a decode failure becomes a `note` event, never a crash.
- **Artifact → stage map** from ARCHITECTURE §7.1; artifacts the map does not know are carried in the payload but produce no stage.
- **Archive detection by polling the archive directory listing** during the same cycle rather than an fsnotify watcher: no extra dependency, cadence already matches FR-22. Directory names only; file contents are never read.
- **Activity window** tracked from the last event timestamp seen by the pipeline.
- **Version check** once per session via `openspec --version`; result stored in session state. This is plain-text output, treated as metadata rather than OpenSpec state; it needs the user's confirmation as an ADR-009 clarification (see proposal Impact). Alternative if declined: read a version field from `--json` output when present, and otherwise show "version unknown".

## Flows

The four-priority signal model is in ARCHITECTURE §7.1; this change implements priority 1 (CLI) and 4 (archive folder) and consumes the reconcile request from `add-stage-detection`.

### HLD

Parts this change adds (marked new) and what it calls, applying the CLI-only and diff-before-emit decisions.

```mermaid
flowchart LR
  det["Stage detector<br/>(add-stage-detection)"] -.->|reconcile request| poll["OpenSpec poller<br/>internal/enrich/openspec (new)"]
  tick["Poll timer, openspec.poll_seconds<br/>(new)"] --> poll
  poll -->|"exec, 3 s, cwd = session cwd"| cli["openspec CLI<br/>status --all --json, list --json, --version"]
  poll -->|directory names only| arch[("openspec/changes/archive/")]
  poll -->|"change.sync, notes"| pipe["Pipeline goroutine"]
  pipe --> store["JSONL store"] --> proj["Projector change.sync fold<br/>(new)"]
  proj --> hub["SSE hub"] --> ui["Dashboard"]
```

### LLD

One reconciliation cycle, applying skip-if-running, timeout, lenient decode, and diff-before-emit.

```mermaid
sequenceDiagram
  participant T as Trigger
  participant P as Poller
  participant C as openspec CLI
  participant F as Archive dir
  participant L as Pipeline
  T->>P: reconcile request or tick
  alt cycle already running
    P->>P: skip
  else session idle over 60 s and not a request
    P->>P: skip
  else
    P->>C: status --all --json, 3 s timeout
    C-->>P: artifact graph per change
    P->>C: list --json, 3 s timeout
    C-->>P: completedTasks, totalTasks, status
    P->>F: list YYYY-MM-DD-id directories
    P->>P: lenient decode, compute stage status, diff with last view
    P->>L: change.sync for changed changes only
  end
```

Failure handling, applying the works-without-OpenSpec and version-tolerance decisions.

```mermaid
stateDiagram-v2
  [*] --> checking: session.start
  checking --> available: openspec --version ok and within tested range
  checking --> noticed: version outside tested range
  checking --> unavailable: binary not on PATH
  available --> available: cycle ok
  available --> failed_cycle: timeout or non-zero exit or bad JSON
  failed_cycle --> available: next cycle ok
  noticed --> noticed: cycles run, known fields used
  unavailable --> unavailable: no CLI runs, reason in session state
```

### User flow

What a solo developer sees when tasks change, applying CLI-wins and the 5 s cadence.

```mermaid
flowchart TD
  a["Developer ticks a task in tasks.md"] --> b["Within 5 s the poller runs openspec list --json"]
  b --> c["Apply shows 4 / 8"]
  d["Agent runs openspec archive add-auth"] --> e["Archive folder appears"]
  e --> f["Change marked archived, archive stage done"]
  g["OpenSpec not installed"] --> h["Pipeline hidden with reason, crew still works"]
```

### System flow

Order from trigger to dashboard, applying off-hook-path execution.

```mermaid
flowchart LR
  trig["tick or reconcile request"] --> gate{"running or idle?"}
  gate -- yes --> skip["skip"]
  gate -- no --> s["exec openspec status --all --json"]
  s --> l["exec openspec list --json"]
  l --> a["read archive directory names"]
  a --> d["decode, map artifacts to stages, diff"]
  d --> e["emit change.sync"]
  e --> ap["store append"] --> pr["project.Apply"] --> hub["SSE publish"]
```

### Data stores

What the reconciler reads and writes, applying "directory names only, never file contents".

```mermaid
flowchart LR
  cli["openspec CLI JSON stdout"] --> last["Last CLI view per change (memory)"]
  arch[("openspec/changes/archive/ directory names")] --> last
  last --> ev["change.sync events"]
  ev --> log[(".specwave/sessions/&lt;id&gt;/events.jsonl")]
  log --> proj["Projection: Changes, session OpenSpec notice"]
  fx[("testdata/openspec/&lt;version&gt;/cli/*.json")] -.->|tests| cli
  gold[("testdata/sessions/reconcile-*.events.jsonl")] -.->|Go + TS parity| proj
```

## Risks / Trade-offs

- [CLI JSON shape changes in a minor release] → Versioned fixtures under `testdata/openspec/<version>/cli/`; lenient decoding; notice instead of failure.
- [CLI spawn cost every 5 s] → Only while active; skip-if-running; diff suppresses events.
- [Archive folder name format changes] → Match suffix `-<change-id>` and fall back to the CLI no longer listing the change.
