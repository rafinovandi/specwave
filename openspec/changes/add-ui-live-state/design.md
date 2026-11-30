# Design

## Context

ARCHITECTURE §12 requires one reducer feeding live, replay, and export. The Go projector (`add-state-projector`) is the reference; golden sessions live in `testdata/sessions`. EventSource cannot set headers, so the stream route also takes `?token=` (ARCHITECTURE §8); this change does not use that path (decision below, ADR-052).

## Goals / Non-Goals

**Goals:**
- A pure `apply(state, event)` in TypeScript plus a small store with subscribe.
- Stream lifecycle: snapshot, live, reconnect, resync.

**Non-Goals:**
- Rendering any panel beyond the connection indicator (later changes).
- Replay driver (`add-session-replay`) and export bootstrapping (`add-html-export`); they reuse this store.

## Decisions

Revised at apply time (2026-11-30, after `add-state-projector` merged with the golden set and `add-state-stream-api` was designed in parallel); each revision is marked.

- **Run groups, the context meter, and the OpenSpec sync are part of the port** (rebase 2026-12-01). The projector folds `groups` (FR-32, `add-parent-correlation`), `usage.tokens` (FR-50, `add-context-meter`), and `change.sync`, `stage.enter`, `stage.exit` with `State.openspec` (FR-22 to FR-26, `add-openspec-reconciler`); `store.ts` mirrors each rule for rule (`applyGroups` in the draft, `pcount` and `pflag` for counts and flags, `changeSync` and `stageEvent` with `setStage` for the CLI-over-inference rule, per the README "Counts" hazard and rule table). A `change.sync` skips the agent step. `approval.request` and `approval.decision` (the broker's `by` and `outcome` words) were already mirrored. `steer.*` and `agent.pause` have no Go rule on this base (`add-steering-queue` is not merged), so the reducer gives them only the common step; their TypeScript half lands with the Go rule.
- **Hand-written reducer mirrored from Go, verified by goldens** over generating TS from Go types. Generation tools add a build dependency and still would not cover fold logic; goldens test behaviour, not shape. The rule table in `testdata/sessions/README.md` is the port's source of truth. The reducer lives in `web/src/state/store.ts`, its string, count, and time helpers in `text.ts`, its types in `types.ts`.
- **Copy-on-write drafts instead of plain spread** (revised). `apply(state, event)` returns a new `State` and never touches its input, but one batch (`applyAll`) copies each collection and entry once and then changes the copies in place, so folding 100,000 events (replay, export) does not copy the 1,000-message ring per event, and everything a batch did not touch stays shared for cheap reference comparison in components. No state library: a small `subscribe` set keeps the bundle small (ARCHITECTURE §3). Maps keyed by log ids are null-prototype objects read with `Object.hasOwn` (`__proto__`, `constructor` are ids), per the README hazards.
- **Batch renders per animation frame**: events apply immediately (so `getState()` and the cursor are exact), subscribers are notified once per `requestAnimationFrame`, and the stream applies the events of one network chunk as one batch. Keeps 200 events/s cheap while staying under the 1 s budget.
- **Read the stream with `fetch`, not `EventSource`** (revised, ADR-052). `EventSource` cannot send `Last-Event-ID` on its first request, so events published between the snapshot and the stream opening would be lost; it cannot send `Authorization`, so the token would travel in the URL; and its own retry timing cannot be capped or counted for the 3-failure rule. A `fetch` reader plus a small SSE parser (`sse.ts`, about 70 lines) keeps the server contract unchanged (`?token=` stays accepted, unused) and makes every case in the spec testable with a fake `fetch`. A stream with no bytes for 45 s (three missed 15 s pings) is dropped and reconnected.
- **Snapshot first, then the stream after its cursor** (clarified). The client loads `/v1/state`, then opens `/v1/stream` with `Last-Event-ID` set to the snapshot's `cursor`, and drops any frame at or before the cursor. An empty session (cursor `""`) opens without the header; `add-state-stream-api` replays a stream with no `Last-Event-ID` from the session's first event (decided there, ARCHITECTURE §8), so an event published between the two requests is not lost. The client also reads the `resync` reasons `behind`, `unknown_id` and `session` alike (a fresh snapshot), and a `/v1/state` document's read-only `settings` block (for `add-ui-i18n`) is not part of the store: `hydrate` reads the projection only.
- **Resync rule** (clarified): a snapshot is refetched when the server sends an `event: resync`, or when a resumed stream's first event is at or before the cursor (the server did not find our id and replayed from the start). A session the server holds only in memory (degraded store) answers a resume from its own cursor by going live without replay (user decision 2026-12-01, ARCHITECTURE §8), so that case is no resync either. Anything else resumes from `Last-Event-ID` with no refetch; always refetching was rejected because it doubles load on every blip. Three resyncs in a row with no event in between back off like failures.
- **Backoff and states** (clarified): consecutive failures retry after 500 ms, doubling to 10 s. After 3 the state is `offline`, and it stays `offline` while retries continue, so a screen reader is not told "reconnecting" then "offline" every 10 s. A connection that carried an event or lasted 5 s resets the count. `loading` and `resyncing` are shown with the word "Reconnecting".
- **Token**: parse `location.hash`, then `history.replaceState` to drop the `token` parameter (other fragment parameters stay). Memory only (`token.ts`). The server's token is per start (ARCHITECTURE §8), so a server restart invalidates the one in the page: a `401` or `403` sets `offline` with a reason, shown as "open the dashboard link from your terminal again", and stops the retries. The spec's "server restart" resume therefore holds for a restart that keeps the token (a dropped connection, a proxy, a sleeping laptop), not for a fresh `serve`.
- **No token in the page** (clarified): a reload after the fragment was stripped has no token, so the client does not call the server and shows `offline` with the same instruction.

## Flows

The server-side half of these flows (hub, `/v1/state`, `/v1/stream`) is drawn in ARCHITECTURE §6 and owned by `add-state-stream-api`; the diagrams below show it only as far as the browser touches it.

### HLD

What this change adds (marked new) between the existing server API and the dashboard panels, applying the "one reducer, three drivers" decision.

```mermaid
flowchart LR
  subgraph server["specwave server (existing)"]
    st["GET /v1/state"]
    ss["GET /v1/stream (SSE)"]
  end
  subgraph browser["Browser dashboard"]
    tok["Token reader<br/>(new)"]
    stream["stream.ts<br/>(new)"]
    store["store.ts reducer<br/>(new)"]
    ind["ConnectionIndicator<br/>(new)"]
    panels["Panels<br/>(later changes)"]
  end
  replay["replay.ts<br/>(add-session-replay)"]
  tok --> stream
  st --> stream
  ss --> stream
  stream --> store
  replay -.-> store
  store --> ind
  store --> panels
```

### LLD

Connection lifecycle as a state machine, applying the resync rule and the 3-failure offline threshold.

```mermaid
stateDiagram-v2
  [*] --> loading
  loading --> connected: GET /v1/state ok and stream response 200
  loading --> reconnecting: snapshot or stream error
  loading --> offline: no token, or 401 or 403
  connected --> reconnecting: stream ended, errored, or idle 45 s
  connected --> offline: 401 or 403
  reconnecting --> connected: reopened with Last-Event-ID and no gap
  reconnecting --> resyncing: resync event, or stream starts at or before the cursor
  resyncing --> connected: fresh /v1/state applied, stream open
  reconnecting --> offline: 3 consecutive failures
  offline --> connected: a retry succeeds (backoff capped at 10 s, state stays offline meanwhile)
```

Snapshot-then-stream sequence, applying cursor filtering and per-frame batching.

```mermaid
sequenceDiagram
  participant P as Page load
  participant S as stream.ts
  participant API as specwave server
  participant R as store.ts
  participant UI as Subscribers
  P->>S: start, token read from fragment
  S->>S: history.replaceState removes fragment
  S->>API: GET /v1/state with Bearer token
  API-->>S: State with cursor C
  S->>R: replace state
  S->>API: GET /v1/stream with Bearer token and Last-Event-ID C
  API-->>S: event id less or equal C
  S->>S: drop, already in snapshot
  API-->>S: event id after C
  S->>R: apply(state, event)
  R->>UI: notify once per animation frame
```

### User flow

What a presenter sees from opening the URL to watching live updates, applying the connection indicator decision.

```mermaid
flowchart TD
  a["Presenter opens URL printed by serve --open"] --> b["Dashboard loads snapshot"]
  b --> c["Indicator shows Connected"]
  c --> d["Agents act in terminal"]
  d --> e["Panels update within 1 s"]
  e --> f{"Server restarted?"}
  f -- yes --> g["Indicator shows Reconnecting"]
  g --> h["State resumes, no reload"]
  h --> c
  f -- no --> d
```

### System flow

Order of calls from a hook event to pixels, applying the snapshot cursor and batching decisions.

```mermaid
flowchart LR
  hk["POST /v1/hooks/claude-code"] --> pipe["Pipeline goroutine<br/>enrich, append, project"]
  pipe --> hub["SSE hub publish"]
  hub --> es["SSE frame<br/>id = ULID"]
  es --> filt{"id after cursor?"}
  filt -- no --> drop["drop"]
  filt -- yes --> apply["apply(state, event)"]
  apply --> raf["requestAnimationFrame batch"]
  raf --> render["Preact render"]
```

### Data stores

Where state lives and how it moves into the browser, applying the token-in-memory decision.

```mermaid
flowchart LR
  log[(".specwave/sessions/&lt;id&gt;/events.jsonl")] --> proj["Server in-memory projection"]
  proj --> stateapi["/v1/state JSON"]
  log --> sse["/v1/stream replay after Last-Event-ID"]
  stateapi --> bstore["Browser store (memory)"]
  sse --> bstore
  frag["URL fragment token"] --> mem["Token in memory only"]
  mem -.->|Bearer / ?token| stateapi
  gold[("testdata/sessions/*.events.jsonl + golden state")] --> parity["parity.test.ts"]
  bstore -.->|same fold rules| parity
```

## Risks / Trade-offs

- [Go and TS reducers drift] → Parity test runs in CI on the same golden files; a projector change without a TS change fails the build.
- [A silent dead connection (sleep, NAT timeout) looks open] → The client drops a stream with no bytes for 45 s and reconnects; after 3 consecutive failures it shows `offline` and keeps retrying with backoff capped at 10 s.
- [Token lost on reload because it is stripped] → Expected; `/specwave` and `serve --open` print the URL again (FR-91). The indicator says so when it happens.
- [Server restarts with a new token] → The page's token is rejected (`401`); the indicator shows `offline` with the reason and the page stops retrying.
- [Invalid UTF-8 in a payload differs between Go and a browser for a truncated multi-byte sequence] → Documented in the golden README; the `utf8-replacement` golden uses only single stray bytes, where both agree.
- [A null `decided_at` and a year-0000 `decided_at`] → Go's zero time is year 1, so a year-0000 time sorts before a `null` one when evicting resolved requests, although the README says `null` sorts before every time. The reducer follows Go (null reads as Go's zero time); reported to the projector owner, not changed here.
