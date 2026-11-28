# Design

## Context

Observed `openspec list --json` (2.2.0) entries carry `status` (e.g. `in-progress`), `completedTasks`, `totalTasks`. The reconciler emits these in `change.sync`; the projector must keep `status` on `Change` (additive field). The selection model from `add-stage-pipeline-ui` is reused.

## Goals / Non-Goals

**Goals:**
- Pure lane assignment testable without the DOM.

**Non-Goals:**
- Drag-and-drop, editing, or running OpenSpec actions from the board (TRD §1.4).
- Multi-repo boards (v0.3).

## Decisions

- **Lane function `laneOf(change)`**: archived → Archived; else `totalTasks == 0` → No tasks; else `completedTasks == totalTasks` → Complete; else In progress. The CLI `status` string is used as a tie-break only when counts are missing, so unknown status strings from future versions never hide a change.
- **Board vs crew view as two views of one page** toggled from the header, not separate routes; keeps one bundle and one store.
- **Lanes as labelled `<section>` regions** with headings that include the count; cards are buttons.

## Flows

Reconciliation that produces `change.sync` is drawn in `add-openspec-reconciler` and ARCHITECTURE §7.1; these diagrams start at the projection field this change adds.

### HLD

Parts this change adds or alters (marked), applying the "counts drive lanes, status string is fallback" and "two views of one page" decisions.

```mermaid
flowchart LR
  sync["change.sync events<br/>(add-openspec-reconciler)"] --> proj["Go projector Change<br/>(altered: + Status)"]
  sync --> tsr["TS reducer Change<br/>(altered: + status)"]
  proj --> api["/v1/state + /v1/stream"]
  api --> tsr
  tsr --> lanes["lanes.ts laneOf<br/>(new)"]
  lanes --> board["ChangeBoard 4 lanes<br/>(new)"]
  board --> card["ChangeCard<br/>(new)"]
  card -->|Enter| sel["selection.ts<br/>(add-stage-pipeline-ui)"]
  sel --> crew["Crew view: pipeline, canvas, stream"]
  toggle["Header board/crew toggle<br/>(new)"] --> board
  toggle --> crew
```

### LLD

Lane assignment, applying the `laneOf` decision order.

```mermaid
flowchart TD
  a{"archived?"} -- yes --> ar["Archived"]
  a -- no --> b{"counts present?"}
  b -- no --> s{"CLI status string"}
  s -->|complete| co["Complete"]
  s -->|"in-progress or unknown"| ip["In progress"]
  s -->|no-tasks| nt["No tasks"]
  b -- yes --> c{"totalTasks == 0?"}
  c -- yes --> nt
  c -- no --> d{"completedTasks == totalTasks?"}
  d -- yes --> co
  d -- no --> ip
```

View toggle and navigation, applying the shared selection model.

```mermaid
stateDiagram-v2
  [*] --> crew
  crew --> board: header toggle
  board --> crew: header toggle
  board --> crew: Enter on ChangeCard sets selection
```

### User flow

How a tech lead running several changes picks one, applying the board-then-drill-in decision.

```mermaid
flowchart TD
  a["Tech lead opens All changes"] --> b["Four lanes with counts"]
  b --> c["Spots add-auth In progress 3 / 8, 2 agents"]
  c --> d["Tab to card, Enter"]
  d --> e["Crew view for add-auth"]
  e --> f["Toggle back to board"]
```

### System flow

Order from a CLI change to a card moving lanes, applying additive projection and parity.

```mermaid
flowchart LR
  cli["openspec list --json status, counts"] --> sync["change.sync"]
  sync --> app["store append"] --> gp["project.Apply sets Change.Status"]
  gp --> hub["SSE publish"]
  hub --> ts["TS apply sets status"]
  ts --> lane["laneOf"]
  lane --> render["ChangeBoard render, counts"]
  render --> live["aria-live on lane move"]
```

### Data stores

Where board data lives; the board writes nothing.

```mermaid
flowchart LR
  cli["openspec CLI JSON"] --> log[(".specwave/sessions/&lt;id&gt;/events.jsonl")]
  log --> proj["Server projection Changes (+ Status)"]
  proj --> api["/v1/state + /v1/stream"]
  api --> bstore["Browser store Changes (memory)"]
  bstore --> board["Board lanes (derived, not stored)"]
  gold[("testdata/sessions golden state")] -.->|Go + TS parity incl. Status| proj
```

## Risks / Trade-offs

- [CLI status vocabulary changes] → Counts drive lanes; status string is only a fallback.
- [Large projects with many changes] → Lanes scroll independently; archived lane collapsed by default beyond 10 items.
