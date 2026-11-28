# Design

## Context

ARCHITECTURE §6 defines `State`, `Change`, `Agent` and requires `Apply` to be pure. The single pipeline goroutine per session is the only caller in live mode, so no locking. The TypeScript reducer must mirror this (ARCHITECTURE §12), so the rules must be simple enough to port.

## Goals / Non-Goals

**Goals:** pure, deterministic fold; golden test harness reusable by the TS reducer; extension points per kind.

**Non-Goals:** correlation logic (`add-parent-correlation`), stage computation (`add-openspec-reconciler`), steering note state (`add-steering-queue`). These add handlers later.

## Decisions

- **Dispatch table `map[event.Kind]func(*State, event.Event)`** inside `Apply`. Later changes register handlers in the same package. Alternative: big switch — harder to extend across changes without conflicts.
- **`Apply` mutates a copy-on-call state value owned by the caller.** For performance the live pipeline passes its own state; purity is defined as "output depends only on input state and event". Alternative: full persistent data structures — unnecessary allocation at 100k events.
- **Deterministic serialization:** maps serialized with sorted keys (Go's `encoding/json` already sorts map keys); timestamps taken only from events, never `time.Now()`.
- **Ring buffer capacity 1,000 messages** in the projection; the UI shows 150 (FR-42). Truncation adds `truncated: true`.
- **Golden harness:** `go test ./internal/project -update` rewrites `testdata/sessions/<name>.state.json`; CI runs without `-update`.

## Flows

### HLD

The projector is the pure fold every view shares (dispatch-table decision); the TypeScript reducer mirrors it through golden files.

```mermaid
flowchart LR
  log[("events.jsonl")] --> fold["project.Fold / Apply<br/>NEW"]
  pipe["Pipeline goroutine"] -->|Apply per event| fold
  fold --> st["State<br/>session changes agents messages requests cursor"]
  gold[("testdata/sessions<br/>events + state.json")] --> fold
  gold -. same files .-> ts["web store.ts reducer<br/>later change"]
```

### LLD

Dispatch of one event through the kind table (unknown kinds only advance the cursor).

```mermaid
flowchart TD
  e["event"] --> k{"kind registered?"}
  k -- no --> c["cursor = event.id"]
  k -- yes --> h["handler mutates State"]
  h --> c
```

Agent status transitions applied by handlers (FR-34).

```mermaid
stateDiagram-v2
  [*] --> queued
  queued --> running: agent.spawn
  running --> blocked: approval.request
  blocked --> running: approval.decision
  running --> done: agent.stop ok
  running --> failed: agent.stop error
```

### User flow

A presenter replays a recorded session and sees the same final screen as the live run (FR-72).

```mermaid
flowchart LR
  p["Presenter opens a recorded session"] --> f["events are folded"] --> v["dashboard shows final state"] --> same["identical to the live run"]
```

### System flow

Golden test path that proves determinism (golden harness decision).

```mermaid
flowchart LR
  t["go test ./internal/project"] --> r["read testdata/sessions/name.events.jsonl"] --> f["Fold"] --> j["marshal sorted JSON"] --> cmp{"equals name.state.json?"}
  cmp -- yes --> ok["pass"]
  cmp -- no --> fail["fail, or rewrite with -update"]
```

### Data stores

Where projection input comes from and where its output goes (no wall clock, no I/O inside Apply).

```mermaid
flowchart LR
  ev[("events.jsonl")] --> ap["Apply"]
  ap --> mem["State in memory"]
  mem --> api["/v1/state, later"]
  gs[("testdata/sessions/*.state.json")] <--> ap
```

## Risks / Trade-offs

- [Go/TS drift] → Golden files are the contract; `add-ui-live-state` runs the same set.
- [Accidental non-determinism from map iteration in list outputs] → Any slice derived from a map is sorted by id; a test folds with shuffled map seeds (`-count=5`).
