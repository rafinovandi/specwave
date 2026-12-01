# Design

## Context

On main: the request guard and token (`add-api-auth-guard`), the event store with `ReadAfterFunc` and `List` (`add-event-store`), and the projector with `Apply`, `Fold`, `Clone` (`add-state-projector`). The per-session pipeline goroutine that appends, projects and publishes belongs to `add-hook-ingest`, built in parallel. Its worktree (read on 2026-11-30) declares `pipeline.Publisher` as `Publish(e event.Event, data []byte)`, called on the session goroutine after append and Apply, with `data` the canonical JSON line, and `(*Pipeline).State(ctx, id) (project.State, bool)` as the snapshot taken on the session goroutine. This change matches both method sets so the second change to merge only passes values.

Artifact corrections at preflight (2026-11-30): the proposal said neither dependency was archived (the auth guard was, 2026-11-28); `meta.json` holds no change ids, so `/v1/sessions` needs a store change (ARCHITECTURE §8 left the choice to this change); the earlier §8 text replayed the whole log for an unknown `Last-Event-ID`, which double-applies events on a client that already has state; and `ui.language` was moved here from `add-ui-i18n`.

After `add-hook-ingest` merged (#19, 2026-11-30) this change was rebased onto it and does the wiring: `serve` creates the hub, passes it to `startIngest` as the pipeline's `Publisher`, and gives `api.Options` the hub, the store `startIngest` opened, and `ingest.Pipeline()` as `Live`.

## Goals / Non-Goals

**Goals:** gap-free resume, bounded fan-out, viewer count seam, read routes that work before and after ingest is wired.

**Non-Goals:** client reconnect logic (`add-ui-live-state`), WebSocket, multi-session live multiplexing, the hook route.

## Decisions

- **Hub** (`internal/hub`, imports only `internal/event`, added to `archtest.EventOnly`) holds one client set per session; each client a channel of 256 frames. `Publish` is a non-blocking send; a full client is closed (`Evicted`) and removed. Alternative: block on slow clients — violates principle 1.
- **Publish seam:** `(*Hub).Publish(e event.Event, data []byte)`. With `data` (the pipeline's appended line) the frame is built from those bytes, so an event is encoded once; with `nil` the hub encodes it. Frames are shared read-only by every client. An id that is not a canonical ULID, or data that is empty or contains CR/LF, is refused (counted in `Stats.Rejected`), so content can never end a message or forge an id.
- **Eviction resumes from the log:** an evicted client reconnects with `Last-Event-ID` set to the last frame it applied and the route replays from the log, so no `/v1/state` refetch is needed unless it is more than 10,000 behind. Each frame write has a 10 s deadline (`http.ResponseController`), so a handler blocked on a full socket ends after eviction. Alternative: write a resync before closing — the socket is what is full.
- **Gap-free resume:** subscribe first (buffering live frames), check `Store.Has(session, Last-Event-ID)`, count the events after it (stop at 10,001), replay them, then drain the buffer skipping the frames the replay sent. The pipeline publishes in log order on one goroutine per session, so the duplicates come first in the buffer: the skip set is dropped at the first frame whose id sorts after the last replayed id (or `Last-Event-ID`). A frame not in the set is always sent, also before that point: after a recovered append panic the pipeline publishes an event it did not log (loop round 1, Q5), and the replayed frames after it are still skipped. Alternative: replay then subscribe — loses events ingested in between; skip by id order alone — drops a frame that was published but never logged.
- **No `Last-Event-ID` means "nothing applied" (contract with `add-ui-live-state`, 2026-11-30):** the dashboard fetches `/v1/state`, then opens the stream with `Authorization: Bearer` and `Last-Event-ID: <cursor>`, or without the header when the cursor is `""` (a new or empty session). The stream then replays the session from its first event, so events published between the snapshot and the stream are not lost; the same 10,000 limit and `resync: behind` apply. Alternatives: a floor id as the cursor of an empty state (a value the log does not hold, so the projection's `cursor` would stop meaning "last applied event"); `?since=` (a second resume parameter for the same fact).
- **Memory-only session at its cursor goes live (user decision 2026-12-01, option a, stage 5 finding Q3):** when `Last-Event-ID` is not in the log, the route asks `Options.Live` for the session's projection; if the pipeline holds the session and its `cursor` equals `Last-Event-ID` (a degraded store, a session directory the store refused, or no store), the stream sends no replay and goes live, with `Last-Event-ID` in the skip set in case its publish is still pending. Gap-free because the subscribe precedes that snapshot, which the session goroutine takes between two events, after the publish of the one it names. A lookup that fails while the pipeline holds the session is treated as "not in the log" (resync unless at the cursor), because the client can refetch a snapshot that does not need the log; a failed lookup for a session the pipeline does not hold still ends the stream for a retry. Alternative (option b): `add-ui-live-state` backs off after consecutive resyncs — leaves the server answering a resync it knows is unnecessary.
- **Resync instead of a wrong replay:** `event: resync` with `data: {"reason":…}` and no `id` line, then close. `unknown_id` when the id is not in the log (replaying all would apply events twice) and is not the in-memory cursor above, `behind` past 10,000 events (count pass first, so no partial replay precedes it), `session` when the followed current session changed. Alternative: stream the whole log for an unknown id (the store's FR-83 read) — correct only for an empty client state.
- **Current session:** the session of the latest `session.start` the hub published; before any, the newest recorded session (`store.List` order), which `NewHandler` seeds into the hub at `serve` start (`Hub.Seed`, before any hook is accepted), so after a restart an older session's first event cannot become current; with nothing recorded, the first session published. `SubscribeCurrent(fallback)` claims the newest recorded session atomically when the hub still has none, so the route and the hub agree. A stream without `?session=` follows it and gets `resync: session` when it changes; `?session=<id>` pins one. Alternative: one stream for all sessions — the client folds one `State`.
- **Snapshot consistency:** `/v1/state` asks `Options.Live` (the pipeline's `State`, taken on the session goroutine) and otherwise folds the log with `project.Apply` (`store.ReadAfterFunc` from the start). Both give a cursor the log holds, so a following resume from it is gap-free. Alternative: RWMutex around state — adds locking to the single-writer design.
- **`/v1/state` settings block:** the body is `StateResponse{project.State (embedded), Settings}` so the projection fields stay exactly the golden-file shape and `settings.ui.language` rides beside them; `auto` encodes as `""`. Read-only, token-gated with the route. Alternative: a separate `/v1/settings` route — a new endpoint for one value the dashboard needs with its first fetch anyway.
- **`/v1/sessions` change ids:** `store.Meta` gains `ChangeIDs` (distinct, first-seen, valid identifiers only, at most 256 like the projector's `MaxChanges`), kept by `observe` and so rebuilt from the log at open. Alternative: fold every log per request — O(all events) per listing.
- **`Store.Has`:** index lookup for an open session, the `findAfter` scan for a closed one; `ReadAfterFunc` and its FR-83 semantics are unchanged.
- **Viewer count:** `Viewers()` and `ViewerState() (n, changed)`, where `changed` closes at the next change; taken together under the hub lock so no change falls between them (seam for FR-60, FR-61).
- **Shutdown:** `serve` creates the hub and registers `hub.Close` with `http.Server.RegisterOnShutdown`, so open streams end at stop instead of holding `Shutdown` for its 5 s timeout.
- **No new dependency.**

## Flows

### HLD

The hub and the three read routes are new; they consume the pipeline publish seam (`add-hook-ingest`) and the store's read-after-id and id lookup (pre-serialized frames decision).

```mermaid
flowchart LR
  sg["session goroutine<br/>add-hook-ingest"] -->|"Publish(event, line)"| hub["internal/hub<br/>NEW"]
  hub --> s1["GET /v1/stream client 1..10<br/>NEW"]
  st["store ReadAfterFunc + Has"] --> s1
  sg -->|"State(ctx, id)"| state["GET /v1/state<br/>NEW"]
  st --> state
  cfg["config ui.language"] --> state
  st --> sess["GET /v1/sessions<br/>NEW"]
  hub -->|viewer count| broker["approval broker, later"]
```

### LLD

Gap-free resume: subscribe first, check the id, count, replay, then drain, skipping the frames the replay sent (resume and resync decisions).

```mermaid
sequenceDiagram
  participant B as Browser
  participant API as GET /v1/stream
  participant H as Hub
  participant S as Store
  B->>API: GET with Last-Event-ID X and token
  API->>H: SubscribeCurrent or Subscribe(session)
  API-->>B: 200 text/event-stream
  API->>S: Has(session, X)
  alt X not in the log
    API-->>B: event resync, reason unknown_id, close
  else X found
    API->>S: count events after X, stop at 10001
    alt more than 10000
      API-->>B: event resync, reason behind, close
    else
      API->>S: ReadAfterFunc(session, X)
      S-->>API: events in log order
      API-->>B: replayed crew frames
      API->>API: skip buffered frames the replay sent
      API-->>B: live crew frames
    end
  end
  loop every 15 s
    API-->>B: ping comment
  end
```

Publish and slow-client eviction (non-blocking publish decision).

```mermaid
flowchart TD
  pub["Publish(event, line)"] --> cur{"session.start of another session?"}
  cur -- yes --> sw["make it current; close followers of the old one: SessionChanged"]
  cur -- no --> any{"clients for this session?"}
  sw --> any
  any -- no --> done["return"]
  any -- yes --> enc["build frame once"] --> each["for each client"]
  each --> full{"buffer 256 full?"}
  full -- no --> send["enqueue frame"]
  full -- yes --> drop["close and remove client: Evicted"] --> re["client reconnects with Last-Event-ID"]
```

### User flow

A viewer opens a tab, loses the network for a while, and returns to a correct screen (FR-83).

```mermaid
flowchart LR
  o["Viewer opens dashboard"] --> s["GET /v1/state then GET /v1/stream"] --> d["connection drops"] --> r["reconnect with Last-Event-ID"]
  r --> ok{"id in the log and at most 10000 behind?"}
  ok -- yes --> c["missed events replayed, no gaps, no repeats"]
  s -. "cursor empty: no Last-Event-ID" .-> full["session replayed from its first event"]
  ok -- no --> rs["resync: refetch /v1/state, new stream"]
```

### System flow

Order from hook to pixel for one event (G3).

```mermaid
flowchart LR
  hk["POST /v1/hooks"] --> g["session goroutine"] --> ap["append + Apply"] --> h["hub.Publish(event, line)"] --> f["handler writes and flushes the frame"] --> b["browser"]
```

### Data stores

Sources for each route (snapshot through the session goroutine, no shared lock).

```mermaid
flowchart LR
  mem["State in memory, pipeline"] --> st["/v1/state"]
  ev[("events.jsonl")] --> stream["/v1/stream replay"]
  ev --> fold["/v1/state for a session not live, folded"]
  ev -->|observe| meta[("meta.json with change_ids")]
  meta --> list["/v1/sessions"]
  cfg[("config.yaml / env ui.language")] --> st
  cnt["viewer count in memory"] --> brk["broker seam"]
```

## Risks / Trade-offs

- [Large replay on reconnect after long absence] → Replay is bounded: clients more than 10,000 events behind get `resync`; the count pass decodes up to 10,001 events once more, a few tens of milliseconds.
- [Proxy buffering] → `Cache-Control: no-store`, `X-Accel-Buffering: no`, flush after each frame.
- [Degraded store] → the pipeline keeps projecting and publishing in memory while appends fail, so a resume from the log can miss those events; the degraded banner (§15) already marks the session as unreliable. The same holds for a session whose directory the store refused. `/v1/state` then serves the pipeline's cursor, which is not in the log; a resume from exactly that cursor goes live (user decision 2026-12-01, decision above), so the refetch-and-reopen loop of stage 5 finding Q3 ends. A client whose cursor is older than the pipeline's still gets `resync: unknown_id`, refetches, and reopens; under a steady stream of events that can take more than one round. A client without `Last-Event-ID` on a memory-only session starts live (nothing is logged to replay; stage 5 round 2, G1: the failed count read of a refused entry or an unusable store now goes live when the pipeline holds the session, instead of closing without a message), so events published between its empty snapshot and the subscribe are not sent; the spec's empty-cursor rule names logged events only. `/v1/sessions` lists only recorded sessions: a store unusable since open answers `{"sessions":[]}` instead of a 500 on every call, and a memory-only session is never listed (G3, ARCHITECTURE §15).
- [A client that opens the stream with no state and no `Last-Event-ID` on a long session] → it gets `resync: behind` past 10,000 events and fetches `/v1/state` first; the dashboard always fetches the snapshot first anyway.
- [`add-openspec-reconciler` adds `State.openspec`] → `/v1/state` embeds `project.State`, so the field appears with no change here; `TestStateMatchesGoldenFold` compares against the golden state, which that change updates.
- [Wall-clock assertions on a shared host] → the Publish latency bound (< 20 ms p99) is asserted only without `-race`; with `-race` the tests assert only that no Publish waited for a stalled client, as the store does for NFR-06 (R10).
- Mermaid: all six diagrams render with `@mermaid-js/mermaid-cli` (`mmdc`, npx cache), 2026-11-30.
