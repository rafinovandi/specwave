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

- **Lane function `laneOf(change)`**: archived → Archived; else `total_tasks > 0` → Complete when `completed_tasks == total_tasks`, otherwise In progress; else (no tasks counted) the CLI `status` word breaks the tie only when it says tasks exist (`complete` → Complete, `in-progress` → In progress), and anything else, including a word from a future OpenSpec, is No tasks. The projection holds counts as plain numbers (0 until a sync carries them), so "counts missing" is read as "0 of 0 while the word says tasks exist"; an unknown word with no tasks stays in No tasks rather than In progress, so a future word never moves a zero-task change somewhere the counts do not put it, and no change is ever hidden. Alternative rejected: unknown word → In progress (the first draft), which would put every zero-task change under a renamed `no-tasks` word into In progress.
- **The poller carries the word.** `openspec list --json` `status` was decoded by `add-openspec-reconciler` but never written to `change.sync`; this change adds it as an additive payload member `status` (a string, from the list entry, so it travels with the counts) in `internal/enrich/openspec/poller.go`, and the projector keeps it as `Change.Status` (a JSON string only, cut to 256 code points, anything else leaves it; `""` until one arrives). No new event kind. Alternative rejected: deriving the word in the browser from the counts, which leaves the fallback with nothing to fall back on.
- **Running agents per card** count the agents the projection ties to the change (`change_id`) whose status is `running`; blocked agents wait on the user and are not counted. A real session gives a change only to the agent that set off a stage signal (in practice `main`; FR-33), so sub-agents without a change are not attributed to any card: the count is honest, not inferred.
- **Board vs crew view as two views of one page** toggled from the header (`ViewToggle`, after the theme toggle in tab order), not separate routes; keeps one bundle and one store. The view is in memory only (`state/view.ts`), never in the URL fragment (which carries the token) and never in storage. The board region keeps its place in both views: the lanes with cards in the board view, one count per lane in the crew view, so the page keeps the FR-80 regions in reading order; the pipeline, crew canvas, and stream are replaced by the lanes in the board view. A card opened from the board pins the change in the shared selection, shows the crew view, and moves focus to the first heading of that view because the card that had focus is gone.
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

Lane assignment, applying the `laneOf` decision order. The Mermaid renderer (`@mermaid-js/mermaid-cli`) was not run for this diagram: it is not installed here and fetching it was not permitted in this session; the diagram uses only flowchart syntax already used by the other diagrams of this file.

```mermaid
flowchart TD
  a{"archived?"} -- yes --> ar["Archived"]
  a -- no --> b{"total_tasks greater than 0?"}
  b -- yes --> d{"completed_tasks == total_tasks?"}
  d -- yes --> co["Complete"]
  d -- no --> ip["In progress"]
  b -- no --> s{"CLI status word"}
  s -->|complete| co
  s -->|in-progress| ip
  s -->|"no-tasks, empty, or unknown"| nt["No tasks"]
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
