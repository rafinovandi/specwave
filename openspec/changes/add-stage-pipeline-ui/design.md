# Design

## Context

Status vocabulary and `sw-step` styling already exist in `site/index.html` (`sw-step--fail`, `--status-*` tokens). `StatusBadge` comes from `add-crew-canvas`; if that change has not landed, this change introduces it with the same API.

## Goals / Non-Goals

**Goals:**
- A selection model (`selection.ts`) shared by pipeline, canvas, and stream.

**Non-Goals:**
- The all-changes board view (`add-change-board`).
- Custom schema stages (v0.3); the eight stages are fixed for v0.1.

## Decisions

- **Selection in the store, not the URL hash**: the hash carries the token on first load (`add-ui-live-state`). A later change can sync selection to a query parameter.
- **Default selection = most recent activity**, re-evaluated only until the user picks a change; then the user's choice sticks.
- **Pipeline as an ordered list (`<ol>`) with `aria-current="step"`** on the active stage, rather than custom roles; native semantics announce position.
- **Switcher as a listbox** with type-ahead; changes sorted by last activity, archived last.
- **Agents and messages with no change stay visible under every change** (FR-25, FR-33): the server writes a change only on stage events, `change.sync`, and correlator messages, and gives it to the agent that set the stage signal off, which in a real run is `main` alone; sub-agents and messages are Unassigned. Scoping to the selected change therefore keeps the orchestrator, that change's agents, and the Unassigned agents (the trailing Unassigned group of the canvas), and the stream shows the Unassigned messages beside the change's own. The orchestrator's change counts as activity for the default selection. Rejected: scoping only after an explicit pick (the default view would still lose the crew), and giving a sub-agent its parent's change in the correlator (a projection change in Go and TypeScript and the goldens, out of scope for a UI change).

## Flows

Stage status is computed server-side by `add-openspec-reconciler` (ARCHITECTURE §7.1); these diagrams start at the browser store.

### HLD

Components this change adds (marked new) and the shared selection they publish, applying the "selection in the store" decision.

```mermaid
flowchart LR
  store["store.ts State<br/>(add-ui-live-state)"]
  sel["selection.ts<br/>(new)"]
  sw["ChangeSwitcher listbox<br/>(new)"]
  pipe["StagePipeline ol<br/>(new)"]
  notice["OpenSpec notices<br/>(new)"]
  canvas["CrewCanvas<br/>(add-crew-canvas)"]
  stream["MessageStream<br/>(add-message-stream)"]
  store --> sel
  store --> pipe
  store --> notice
  sw --> sel
  sel --> pipe
  sel --> canvas
  sel --> stream
```

### LLD

Selection state, applying "default = most recent activity until the user picks".

```mermaid
stateDiagram-v2
  [*] --> auto: dashboard loads
  auto --> auto: activity on another change, follow it
  auto --> pinned: user selects a change
  pinned --> pinned: activity elsewhere, keep choice
  pinned --> auto: selected change disappears from projection
```

Pipeline render decision per region, applying the unavailable and version notice rules.

```mermaid
flowchart TD
  a{"session OpenSpec unavailable?"} -- yes --> n["hide pipeline, show reason as text"]
  a -- no --> b["render 8 steps with StatusBadge"]
  b --> c{"active stage"}
  c --> d["aria-current step on active"]
  b --> e{"apply step"}
  e --> f["show completedTasks / totalTasks"]
  a -- no --> v{"version notice?"}
  v -- yes --> w["dismissible notice, panels usable"]
```

### User flow

How a solo developer glances at progress and switches change, applying the listbox and sticky-choice decisions.

```mermaid
flowchart TD
  a["Developer opens dashboard"] --> b["Most active change selected"]
  b --> c["Pipeline shows apply running 3 / 8"]
  c --> d["Developer focuses switcher, arrows, Enter on add-billing"]
  d --> e["Pipeline, canvas, stream show add-billing"]
  e --> f["Selection stays while other changes are active"]
```

### System flow

Order from a reconciliation event to the updated step, applying per-frame batching.

```mermaid
flowchart LR
  ev["SSE change.sync / stage.enter / stage.exit"] --> apply["apply(state, event)"]
  apply --> sel["selection.ts re-evaluates if auto"]
  apply --> raf["frame batch notify"]
  raf --> pipe["StagePipeline render"]
  raf --> sw["ChangeSwitcher counts"]
  pipe --> live["aria-live on status change"]
```

### Data stores

Where the pipeline data comes from; selection is browser memory only, never the URL fragment.

```mermaid
flowchart LR
  cli["openspec CLI JSON"] --> log[(".specwave/sessions/&lt;id&gt;/events.jsonl")]
  log --> proj["Server projection Changes + session notices"]
  proj --> api["/v1/state + /v1/stream"]
  api --> bstore["Browser store (memory)"]
  bstore --> sel["selection (memory)"]
  frag["URL fragment"] -.->|token only, never selection| bstore
```

## Risks / Trade-offs

- [Selection jumps while the user reads] → Auto-selection stops after the first explicit choice.
- [Many changes overflow the switcher] → Scrollable list with counts always visible; full overview lives on the board.
