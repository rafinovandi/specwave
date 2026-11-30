# Design

## Context

Recorded from the real CLI on 2026-11-30 (isolated HOME, a scratch project; versions 1.11.0, 1.17.0, 2.2.0): `openspec list --json` returns `{changes: [{name, completedTasks, totalTasks, lastModified, status}], root: {path, source} | null}`; `openspec status --all --json` returns `{changes: [{changeName, schemaName, artifacts: [{id, status, requires, missingDeps?}], isComplete, applyRequires, …}], root}`, plus `message` when empty. The shapes are identical across the three versions (no drift); `missingDeps` appears on blocked artifacts only. Outside a project `list --json` exits 1 with `status: [{code: "no_openspec_root", …}]` on stdout, while `status --all --json` exits 0 with no changes. Fixtures in `testdata/openspec/<version>/cli/` cover all of it (FR-26). I/O enrichers run in their own goroutine and feed ordinary events back (ARCHITECTURE §6).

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
- **Activity window** is `Poller.NoteActivity()`, called by the pipeline for every event of the session and read against an injectable clock (not event timestamps, so a replayed or skewed log cannot keep a poller busy). A reconcile request ignores the window.
- **Stage mapping reports only what the CLI knows**: planning stages `done` / `blocked` / `queued` from the artifact graph (a `ready` artifact is `queued`), `apply` from the counts (`running`, `done`, `queued`; never `blocked`), `archive` `done` once archived; `explore` and `verify` are never reported. The spec's "running when it is the active stage" was ambiguous (specs and design are both ready at once); the CLI cannot say which an agent is working on, so `running` for a planning stage comes only from inference, and the delta spec says so.
- **Archive detection scope**: only a change this poller has already reported is looked for, and only when it leaves the CLI's list; the archive directory is listed (names only) at that moment, not every cycle. A vanished change with no folder is forgotten after 3 cycles. A change archived while the server was down is not reported (limitation; the log of the earlier run already holds its last `change.sync`).
- **Failure is a status, not an error**: any CLI failure becomes `openspec.state` `unavailable` with a reason word, emitted only when it changes. Both commands must succeed for a cycle to report changes; the last good views are kept, so recovery re-emits only real differences. A missing binary is retried every cycle (a path lookup, no spawn).
- **Version string as metadata** (ADR-047): one `openspec --version` per poller, parsed to `major.minor`; below 1.11, above 2.2, or unparseable gives a notice word, never a refusal. A failing `--version` does not stop the JSON commands.
- **Projection**: `change.sync` and `stage.*` are folded in `internal/project` (moved here from `add-stage-detection`). Precedence needs no record of who set a status: inference may only replace a stage that is unset, `queued`, or `running`; `done`, `blocked`, `failed` are replaced only by `change.sync`. A hidden per-stage "source" marker was rejected because it is not in the encoded state, so a reducer resynchronised from `/v1/state` would fold later events differently from the server. The cost: a stage that inference marked `done` (archive exit) is also final against inference, which is harmless.
- **Session status in `State`** (`openspec: {state, reason, version, notice}`): every state document gains the field, so all golden states are regenerated and the TypeScript reducer must add it. Alternative rejected: keeping it only as a `note`, which projects nothing and could not drive the pipeline-hidden notice.
- **Tests need no global `openspec`**: tests use a fake `Runner`; `ExecRunner` tests put a shell script named `openspec` alone on `PATH`, so no test needs a global `openspec`.
- **Version check** once per session via `openspec --version`; result stored in session state. This is plain-text output, treated as metadata rather than OpenSpec state; the user accepted it on 2026-12-01 as an ADR-009 clarification (ADR-047, proposal Impact). Rejected alternative: read a version field from `--json` output when present, and otherwise show "version unknown".

## Event contract

`change.sync` is emitted by the poller (`agent.id` `main`, `harness` and `session_id` of the session, ULID from `event.NewID`, `ts` to the millisecond). Two shapes, both with `payload.source: "cli"`:

- **Per change** (`change_id` set): `schema`, `completedTasks`, `totalTasks` (omitted when `openspec list` does not know the change), `artifacts` (`[{id, status, requires?, missingDeps?}]`, the CLI's own names, kept in the log only), `stages` (map of stage id to status as in Decisions), `archived` (boolean). Emitted when the payload differs from the last one emitted for that change.
- **Session** (no `change_id`): `openspec: {state, reason?, version?, notice?}`, emitted on the first cycle and whenever it changes.

A name that is not a valid identifier (`event.ValidIdent`) is skipped with one `note` of type `invalid_identifier` (no name in it). Change names are never put on a command line: the argv is the three fixed lists `--version`, `status --all --json`, `list --json`.

## Contract with `add-stage-detection` (row 18)

Agreed 2026-11-30 (its design.md holds the other half):

- 18 emits `stage.enter` (`running`) and `stage.exit` (`done`, archive only) with `payload {source: "skill" | "bash", signal, trigger_id}`; the fold here treats every `stage.*` event as inferred and never reads `source`.
- Reconcile request: 18's `(*Detector).Requests()` yields `stage.Request{SessionID, ChangeIDs}`; `internal/api` adapts it by calling `(*Poller).Trigger(changeIDs)` on that session's poller. The id list is advisory (`status --all` reads everything). This package imports `internal/event` only and does not import `internal/enrich/stage`.
- 18 learns change ids from the per-change `change.sync` events above (`change_id`).
- Priority 4 (archive folder) is a `change.sync` with `archived: true` and `stages.archive` `done`; it replaces the `stage.exit archive` ARCHITECTURE §7.1 listed for it.
- Departure from 18's wording, "an inferred event never replaces a status `change.sync` set": a CLI `queued` (artifact ready) says nothing about activity, so inference may still raise it to `running`; only `done`, `blocked`, `failed` are final against inference.

## Wiring (done in this change, on top of `add-hook-ingest`)

`internal/api/openspec.go` holds the `reconciler`; `api.IngestOptions.OpenSpec` (`*OpenSpecOptions`, nil = off) turns it on and `serve` sets it from `openspec.poll_seconds` and the project directory.

- It is a pipeline enricher placed right after the stage detector. It only observes: every event passes through unchanged. The first event of a session starts that session's `openspec.Poller` (`Start`, which returns at once); `NoteActivity()` runs for every event except the poller's own `change.sync` and its invalid-change-name `note` (`invalid_identifier`, source `openspec`) and the context meter's `usage.tokens` (counting those would keep an idle session polling, and the meter reads for a moment after `session.end`); `session.end` stops the poller off the session goroutine and records the id in a bounded set (1,024, oldest forgotten first); any later event of an ended session starts nothing, and only a new `session.start` of that id clears the record and starts a poller again.
- `Cwd` is always one of the served project directory's spellings (as the server knows it, and with symlinks resolved). The `session.start` payload `cwd` picks a spelling only when it equals one; any other cwd, and a session whose `session.start` was not seen in this run (server restarted mid-session), runs the CLI in the first spelling. A `session.start` naming another spelling restarts the poller there. The payload needs no token, and the CLI reads files in its working directory (the 2.2.0 standalone binary loads a `bunfig.toml` preload), so a payload must never choose where `openspec` runs; skill discovery's wider rule (`stage.trustedCwd`, which also trusts the home directory) is for reading directory names and is not reused. Changed in loop round 1 (security review): the first version also trusted a cwd inside the home directory.
- `Sink` is `Pipeline.Submit`: it never waits and drops (counting) on a full queue, and the poller's events are redacted, appended, projected and published like hook events. `Sink` returns whether the event was accepted; on a drop the poller puts back the view or status it had recorded (the previous view for a change, `announced` cleared for the status), so the next cycle sends the change again although the CLI output did not change. A Sink that panics counts as accepted.
- New pollers start at a bounded rate (a token bucket, burst 8, one more per second; `OpenSpecOptions.StartBurst` and `StartEvery`), because a session id in a hook that needs no token starts a poller and each poller spawns the CLI. A session over the limit gets its poller on a later event.
- A goroutine reads `Ingest.StageRequests()` (`Ready`, then `Take`) and calls `Trigger(changeIDs)` on each requested session's poller; a session with no poller needs no trigger because a new poller runs a cycle at once.
- At most 64 pollers live (`OpenSpecOptions.MaxPollers`); past that the least recently active one is stopped, but only when the new start passes the rate limit (a refused start evicts nobody). `Ingest.Close` stops the request goroutine and every poller (killing a CLI run in flight; pollers stop in parallel and the wait ends with the Close context) before the pipeline closes, so no poller event reaches a closing pipeline.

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
