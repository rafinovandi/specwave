# Design

## Context

Replay (`add-session-replay`) already drives the store from a recorded log at a chosen speed, and the approval broker (`add-approval-broker`) defines the `approval.request` / `approval.decision` events. The demo is data plus a command, not a new engine. Same reducer, three drivers (ARCHITECTURE §12).

## Goals / Non-Goals

**Goals:**
- One curated log that exercises every visible panel.
- Byte-identical final state across platforms.

**Non-Goals:**
- Multiple demos, scripted narration, or an editor for demos.
- A live demo that talks to a real harness.

## Decisions

- **Curate a recorded session, not a synthetic generator.** Record a real Claude Code + OpenSpec run, then trim and scrub it by hand. A generator would drift from real payload shapes. Alternative considered: a Go program that emits events; rejected because it tests our assumptions rather than real behaviour.
- **Embed with `go:embed`.** Keeps "one static binary" (principle 5). Alternative: download on first use; rejected (no egress, NFR-10).
- **Fixed timestamps and ULIDs in the file.** Replay never re-stamps demo events, so the projection is deterministic.
- **Content is scrubbed and synthetic.** Prompts and tool output are rewritten to harmless text so the demo can be shown publicly and passes the redaction grep test.
- **Demo server mode is a read-only replay.** Decision, note, and pause endpoints return `409` with a read-only message, the same status `add-session-replay` uses, so both read-only modes share one code path; the recorded decision animates instead. Alternative: `403`; rejected because it would make demo and replay diverge for the same condition.

## Flows

### HLD

The parts `specwave demo` touches; the embedded log and the read-only API mode are new, and no harness, hook, or OpenSpec CLI is involved (decision: embed with `go:embed`).

```mermaid
flowchart LR
  user(["Presenter"]) --> cli["specwave demo / npx specwave --demo"]
  subgraph bin["specwave binary"]
    emb[("embedded demo.events.jsonl NEW")]
    rp["replay driver"]
    pj["projector"]
    hub["SSE hub"]
    api["HTTP API, read-only mode NEW"]
    ui["embedded UI"]
  end
  cli --> rp
  emb --> rp --> pj --> hub --> api
  ui --- api
  api --> br["Browser on 127.0.0.1:4777"]
  cc["Claude Code, hooks, OpenSpec CLI"] -. "not used" .- cli
```

### LLD

The demo serve sequence, including the read-only answer to a mutating request (decision: demo is a read-only replay, `409`).

```mermaid
sequenceDiagram
  participant U as Presenter
  participant CLI as specwave demo
  participant S as Server in demo mode
  participant B as Browser
  U->>CLI: specwave demo
  CLI->>S: load embedded log, listen on 127.0.0.1:4777
  S->>B: open dashboard URL with token fragment
  B->>S: GET /v1/state and GET /v1/stream
  S-->>B: replayed events at the chosen speed
  B->>S: POST /v1/approvals/ID/decision
  S-->>B: 409 read-only session
  Note over B: recorded approval.decision animates instead
```

The determinism check CI runs on every platform (decision: fixed timestamps and ULIDs in the file).

```mermaid
flowchart LR
  log[("testdata/sessions/demo.events.jsonl")] --> go["Go fold: project.Apply"]
  log --> ts["TS fold: web/src/state/store.ts"]
  go --> cmp{"equal to demo.expected.json?"}
  ts --> cmp
  cmp -- yes --> pass["golden test passes"]
  cmp -- no --> fail["CI fails with a diff"]
```

### User flow

What a presenter does with the demo, from install to the end of a talk (FR-73, G5).

```mermaid
flowchart LR
  a["Run npx specwave --demo"] --> b["Dashboard opens in the browser"]
  b --> c["Watch the change move explore to archive"]
  c --> d["Pause, scrub, change speed"]
  d --> e["Show the approval card and its recorded decision"]
  e --> f["Scrub to the end: same final state as playing at 1x"]
```

### System flow

The order in which the binary serves the demo (decision: same replay engine as any recorded session).

```mermaid
flowchart LR
  cmd["cmd/specwave demo"] --> embed["read go:embed log"]
  embed --> replay["replay goroutine with speed and scrub"]
  replay --> apply["project.Apply"]
  apply --> hub["hub publish"]
  hub --> sse["GET /v1/stream"]
  sse --> reducer["browser store.ts"]
  reducer --> view["crew canvas, pipeline, inbox, messages"]
```

### Data stores

Where demo data lives and moves; nothing is written to `.specwave/sessions/` (decision: content scrubbed and synthetic).

```mermaid
flowchart LR
  emb[("demo.events.jsonl in the binary, read-only")] --> mem[("in-memory projection")]
  mem --> sse["SSE events and /v1/state snapshot"]
  sse --> bs[("browser store")]
  exp[("testdata/sessions/demo.expected.json")] -. "compared in CI" .- mem
  disk[(".specwave/sessions/")] -. "not written in demo mode" .- mem
```

## Risks / Trade-offs

- [Demo log goes stale as the schema grows] → Schema evolution is additive (NFR-07); a CI test folds the demo with each build and fails on diff.
- [Recorded content leaks a real path or secret] → Run the redaction test suite over the demo file in CI; paths rewritten to `/home/demo/...`.
- [File size bloats the binary] → Budget ≤ 500 KB for the log; check in the release size test.
