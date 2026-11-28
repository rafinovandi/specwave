# Design

## Context

ARCHITECTURE §12 fixes the layout approach: plain DOM (flex/grid) plus one absolutely positioned SVG for wires, no graph library. Status vocabulary and tokens come from the design system already prototyped in `site/index.html` (`--status-*`, `--agent-*`, `--wire`, `sw-` classes).

## Goals / Non-Goals

**Goals:**
- Tree layout that stays readable from 1 to 50 agents (NFR-02).
- Shared `StatusBadge` used by every later UI change.

**Non-Goals:**
- Hand-off animation along wires (`add-message-stream`).
- Note composer and pause toggle in the detail panel (`add-steer-composer-ui`).
- Worktree labels on cards (`add-worktree-labels`).

## Decisions

- **Layout: nested flex rows by depth**, wires computed from card bounding boxes with `ResizeObserver`. A force or dagre layout was rejected: extra dependency, unstable positions during live updates.
- **Semantics: cards are a `role="tree"` with `treeitem` children** so parent relationships are announced; arrow keys move between siblings and levels. Alternative of a flat list loses the hierarchy for screen readers.
- **Agent colour from `--agent-*` tokens by stable hash of agent type**; colour is decorative only, type name is always shown.
- **Meter thresholds computed in a pure helper** (`meterLevel(peak, window)`) so tests do not need the DOM.
- **Detail panel as a non-modal side panel** with focus management, not a dialog, so the canvas stays visible while the user reads.

## Flows

Parent inference and context metering are drawn in ARCHITECTURE §7.2 and §7.3 and owned by `add-parent-correlation` and `add-context-meter`; these diagrams start at the browser store.

### HLD

Components this change adds (marked new) and the store data they read, applying the plain-DOM-plus-one-SVG decision.

```mermaid
flowchart LR
  store["store.ts State<br/>(add-ui-live-state)"]
  subgraph canvas["CrewCanvas (new)"]
    cards["AgentCard x N<br/>(new)"]
    wires["Wire SVG overlay<br/>(new)"]
    badge["StatusBadge<br/>(new, shared)"]
    meter["ContextMeter<br/>(new)"]
  end
  detail["AgentDetail panel<br/>(new)"]
  store --> canvas
  cards --> badge
  cards --> meter
  cards -->|Enter| detail
  cards -->|ResizeObserver bounds| wires
```

### LLD

Wire recomputation, applying the "recompute only on layout-affecting changes, batched per frame" decision.

```mermaid
sequenceDiagram
  participant S as store.ts
  participant C as CrewCanvas
  participant RO as ResizeObserver
  participant W as Wire SVG
  S->>C: new State, agent added
  C->>C: render cards by depth
  RO-->>C: card bounding boxes changed
  C->>C: schedule requestAnimationFrame
  C->>W: draw paths, dashed if parent_source inferred or unknown
  S->>C: State, activity text changed only
  C->>C: re-render card text, no wire recompute
```

Meter level decision, applying the pure `meterLevel` helper.

```mermaid
flowchart TD
  a{"Context data present?"} -- no --> h["hidden"]
  a -- yes --> b{"Window known?"}
  b -- no --> u["unknown: tokens only, no percent"]
  b -- yes --> c{"peak / window"}
  c -->|below 80%| ok["ok"]
  c -->|80% to below 95%| w["warning + word"]
  c -->|95% or more| cr["critical + word"]
```

### User flow

How a tech lead finds a blocked agent among six, applying the tree semantics and detail panel decisions.

```mermaid
flowchart TD
  a["Tech lead selects change add-auth"] --> b["Canvas shows orchestrator and 6 cards"]
  b --> c["Scans status words"]
  c --> d{"Any card says Blocked?"}
  d -- yes --> e["Arrow keys to card, Enter"]
  e --> f["Detail panel: parent, timing, tasks, last messages"]
  f --> g["Escape returns focus to card"]
  d -- no --> h["Reads peak context meters"]
```

### System flow

Order of work from an event to an updated card, applying per-frame batching from `add-ui-live-state`.

```mermaid
flowchart LR
  ev["SSE event agent.spawn / usage.tokens / tool.pre"] --> apply["apply(state, event)"]
  apply --> raf["frame batch notify"]
  raf --> canvas["CrewCanvas render"]
  canvas --> card["AgentCard text nodes"]
  canvas --> ro["ResizeObserver"]
  ro --> wire["Wire SVG paths"]
```

### Data stores

Where the canvas data comes from; the canvas writes nothing.

```mermaid
flowchart LR
  log[(".specwave/sessions/&lt;id&gt;/events.jsonl")] --> proj["Server projection"]
  tr[("~/.claude/projects/…/subagents/agent-&lt;id&gt;.jsonl")] --> meterEnr["Context meter enricher"]
  meterEnr --> log
  proj --> api["/v1/state + /v1/stream"]
  api --> bstore["Browser store (memory)"]
  bstore --> ui["Canvas, cards, detail panel (read only)"]
```

## Risks / Trade-offs

- [Wire recompute cost with 50 agents on every event] → Recompute only on layout-affecting changes (agent added/removed, resize), batched per frame.
- [Wide fan-outs overflow horizontally] → Wrap siblings into rows past a breakpoint; wires follow measured positions.
- [Status icons not distinguishable] → Each status has a distinct shape, not only a distinct colour.
