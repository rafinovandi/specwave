# Design

## Context

See proposal.md (Why). The parts this change touches, as they are on `main` (`bb024c8`):

- `steer.Pauses` (`internal/steer/pause.go`) holds one entry per paused agent, keyed by session and agent id, at most `MaxPaused` (4,096) entries. An entry is either denying (`lifted` false, with its `Until`) or **lifted with its resume owed**: an expired pause whose `agent.resume` (`expired`) commit failed. A lifted entry no longer denies (`Check` reports false), counts in `Len` and `Has`, and is retried by every `Expire` until a commit succeeds, then removed. `Pause` over a lifted entry replaces it (its owed resume is dropped: the new `agent.pause` follows in the log). `Resume`/`ResumeAgent` treat a lifted entry as not paused (no commit; the route answers `204`). `Drop` (at `agent.stop`) and `DropSession` (at `session.end`) remove it without an event. All of it runs under one mutex; commits run under that lock and only call the non-blocking `pipeline.Submit`.
- `steering.sweep` (`internal/api/steering.go`) calls `Expire` once a second (`pauseSweepEvery`, `pauseTick` in tests) on its own goroutine, off the hook path, under `recover`.
- `steering.recovered` runs as the pipeline's `Recovered` callback on the session goroutine when a session is reopened from its log (a restart, or an eviction past 256 live sessions). For each agent the recovered projection shows `paused`, it calls `ResumeUnheld(session, agent, commit)`: the commit (`Submit` of `agent.resume` `expired`) runs only when the table holds no entry for that agent. Its result is ignored today, so a `false` from a full queue loses the event for good.
- `pipeline.Submit` returns `false` without waiting when the ingest queue (4,096) is full or the pipeline is closed, and counts the drop in the session's `queue_full` note.

Constraints: fail open (NFR-05), nothing new on the hook path (NFR-01), `Recovered` must not block, the projector and the event schema do not change (NFR-07, parity), no new event kind, endpoint, config key, or dependency.

## Goals / Non-Goals

**Goals:**

- A restart resume that `Submit` refused is retried by the existing sweep until submitted, with the same once-only and cancellation behaviour as the owed expiry resume.
- Exactly one `agent.resume` (`expired`) per pause the reopened log shows, in every interleaving the table can see (reopen again while owed, stop, session end, user pause, user resume).

**Non-Goals:**

- Retrying `steer.delivered` or the recovery's `steer.expired` events (proposal, Out of scope).
- Guaranteeing durability past `Submit`: an event the queue accepted and a crash then loses is ADR-041's accepted window, unchanged.
- Any change to the projection, the reducer, the goldens, or the dashboard.

## Decisions

### 1. Reuse the owed-resume entry of `steer.Pauses`

When the restart resume's commit fails, `Pauses` stores a lifted entry for that agent (`lifted: true`, `Pause{SessionID, AgentID, Harness}` from the reopened session, zero `Until`), in the same locked step that ran the commit. From then on it is exactly an owed expiry resume: `Expire` (the sweep) retries it with the same `agent.resume` `expired` commit and removes it once the commit succeeds. `ResumeUnheld` keeps its contract (commit only when the table holds nothing for the agent) and gains the owed entry on failure; its signature may take the `Pause` (for the harness) so the entry and the commit share one value. `steering.recovered` passes the same commit it passes today.

Rejected:

- A separate retry list in `internal/api` (`steering`): it would need its own lock, its own cap, and its own wiring into `agent.stop`, `session.end`, `PUT`, and `DELETE` to keep the cancellation rules, which `Pauses` already applies to owed entries; two tables could also both submit for one agent.
- Waiting for queue room inside `Recovered` (a blocking or timed `Submit`): `Recovered` runs on the session goroutine before any new event of that session; blocking it stalls the session and, through its inbox, the dispatcher (ARCHITECTURE §6).
- Re-deriving the owed resumes from the projection at the next event or snapshot: needs a projection read per event or a second recovery pass, and races with the events the session goroutine is applying.
- Appending the event straight to the store, bypassing the queue: breaks the single path (enrich, redact, append, project, publish) and the per-session order.

### 2. Cancellation follows the owed-resume rules already in `Pauses`

- `agent.stop` (accepted) → `Drop`; `session.end` (accepted) → `DropSession`: the owed resume is removed without an event. The projector already sets `paused: false` at both events, so the log needs nothing more. An end the hook path queued before the reopen ran is covered by decision 6.
- `PUT /v1/agents/{id}/pause` → `Pause` replaces the lifted entry and drops the owed resume; the log then shows the new `agent.pause` (`user`), which is the flag the projection needs. If the new pause's own commit fails (`503`), the owed entry is left as it was.
- `DELETE /v1/agents/{id}/pause` → `Resume`/`ResumeAgent` see a lifted entry as not paused: `204`, nothing recorded, and the sweep records the owed `agent.resume` `expired`. The log so shows one resume, with the reason that is true (the restart lifted the pause, not the user).

Rejected: turning a user resume of an owed entry into an `agent.resume` `user` and dropping the owed one. It changes the existing owed-expiry behaviour too (pinned by `TestPauseOwedResume`), and the log would claim the user lifted a pause that was already gone.

### 3. The owed entry counts against `MaxPaused`

The table stays bounded. A restart resume refused while 4,096 entries are held is not stored: it stays best effort, as on `main`, and `steering` logs one `Warn` line without ids or content. An owed entry occupies a slot for at most about one sweep tick once the queue drains, so a `PUT` can meet `409` `pause_full` only when the table is already full.

Rejected: an unbounded owed list (memory grows with sessions reopened while the queue is full), or owed entries outside the cap (a forged session could fill memory with them through recovered logs).

### 4. Once-only

- The commit and the removal of the entry happen under one lock (`expireLocked`), so the sweep and a hook-path `Check` never submit the same owed resume twice.
- A reopen while the owed entry is held finds it (`ResumeUnheld` commits only when the table holds nothing) and submits nothing.
- Once the event is appended, the reopened projection shows the agent not paused, so a later reopen submits nothing.
- Remaining window (Risks): between a successful `Submit` and the append, an eviction and reopen of that session (more than 256 live sessions) folds a log that does not yet hold the resume, finds no entry, and submits a second one. The projector treats it as a no-op (`paused` already `false`). This window exists on `main` for the reopen path and is not widened.

### 5. Tests drive the full queue deterministically

`internal/steer`: table-driven unit tests with failing and succeeding commits (owed on failure, one commit on retry, none after; `Drop`, `DropSession`, `Pause`, `Resume` over it; cap; a reopen while owed), `-race` with concurrent `Expire`, `Check`, and `ResumeUnheld`. `internal/api`: a restart test in the style of `TestPauseClearedByRestart` where the restart resume's submit fails at reopen. The test first tries the full-queue harness of `TestPauseFailOpen_NFR05` (small `queueSize`/`sessionQueue`); if the queue cannot be held full exactly at reopen without timing, it uses a test-only submit seam in `steering` (unexported, nil in production, so production still calls `pipeline.Submit`) that reports a full queue for the first `agent.resume`. The test asserts the `{}` answer to the agent's `PreToolUse`, then exactly one `agent.resume` `expired` in the log after the sweep, and the projection not paused. The chosen mechanism is recorded in tasks.md.

### 6. Ends in flight hold the restart resume back (stage 5 round 1)

The stage 5 QA gate found one order decision 2 misses: when the end (`agent.stop` or `session.end`) is itself the first hook after the restart, the handler's `Drop`/`DropSession` runs before the session's recovery has held anything, and the recovery then holds (queue full) or submits (room) a resume that lands after the end in the log. The projection is unchanged (a resume after the end is a projector no-op), but the scenario "Agent or session ends before the restart resume is recorded" requires that no `agent.resume` follows the end.

Decision: `steer.Pauses` records ends in flight. The hook handler submits each normalized event through `Ingest.submitHook`; with steering on, an `agent.stop` or `session.end` goes through `steering.submitHook`, which calls `Pauses.BeginEnd(session, agent)` (agent `""` for a session end) **before** `pipeline.Submit`, and `CancelEnd` when the queue refuses it. The steering publisher calls `EndFolded` for every folded `agent.stop` and `session.end`: it removes one record and cancels the owed resumes that end lifts (a lifted entry never denies, so no hook answer changes; a denying pause is still dropped by the hook answer, since a paused agent's stop is never blocked with a note). While an end is recorded, `ResumeUnheld` neither commits nor holds a resume for that agent (any agent of the session for a session end), and `Expire` skips it. `BeginEnd` takes the table's lock, the same lock every resume commit runs under, and runs before the submit, so a resume is either already in the queue ahead of the end or is never submitted: the order is exact, not timing-dependent.

Bounds: records are counted per key (repeated `SubagentStop`s), at most `MaxEnding` (4,096) in all; past that an end is not recorded and a resume can follow it, a projector no-op, as before this change. A record lives from just before the submit to the fold; the dispatcher never drops an accepted event (it blocks on the session inbox), so every recorded end is folded or refused. `EndFolded` never decrements below zero, so an end the hook path did not record changes nothing. Every new method is O(1) on the hook path (`BeginEnd`, `CancelEnd`); `EndFolded` runs on the session goroutine.

Rejected: option (a) of the QA report (narrow the scenario and document the end-first order as remaining), because the fix is small and makes the order exact; tracking ends through `steer.Queue.Ended` (it records a session end even when the `session.end` event was dropped, so it would cancel a resume the log still needs); a record set after `Submit` in `RespondSettle` (the session goroutine can fold the end first, leaving a record nothing clears).

## Flows

### HLD

What the change touches: the recovery callback and the pause table gain an owed restart resume, which the existing sweep retries into the pipeline (new parts marked NEW).

```mermaid
flowchart LR
  CC[Claude Code] -->|hook POST| H[hook handler]
  H --> Q[ingest queue 4096]
  Q --> P[session goroutine]
  P --> ST[(events.jsonl)]
  P --> PR[projector]
  PR --> HUB[SSE hub] --> B[browser]
  P -->|reopen: Recovered| R[steering.recovered]
  R -->|ResumeUnheld| T[steer.Pauses]
  T -->|commit agent.resume expired| Q
  T -. NEW: commit refused, owed entry .-> T
  SW[pause sweep 1 s] -->|Expire retries owed, NEW for restart| T
  H -->|Check, Drop, DropSession| T
  API[PUT / DELETE pause] --> T
```

### LLD

Sequence of a restart resume refused by a full queue and retried by the sweep (decisions 1 and 4).

```mermaid
sequenceDiagram
  participant D as dispatcher
  participant G as session goroutine
  participant S as steering.recovered
  participant T as steer.Pauses
  participant Q as ingest queue
  participant W as pause sweep
  D->>G: first event after restart (PreToolUse of a1cf)
  G->>G: fold events.jsonl (a1cf paused)
  G->>S: Recovered(session, state)
  S->>T: ResumeUnheld(a1cf)
  T->>Q: Submit agent.resume expired
  Q-->>T: false (queue full)
  T->>T: NEW store lifted entry (owed)
  Note over G,T: hook answered {} (Check: lifted, not paused)
  loop every second
    W->>T: Expire(now)
    T->>Q: Submit agent.resume expired
    alt queue still full
      Q-->>T: false, keep owed entry
    else room
      Q-->>T: true, remove entry
    end
  end
  Q->>G: agent.resume expired, append, project paused=false
```

States of one agent's entry in the pause table across a restart (decisions 1 to 3).

```mermaid
stateDiagram-v2
  [*] --> NoEntry: restart (flags gone)
  NoEntry --> Recorded: reopen, Submit ok
  NoEntry --> Owed: reopen, Submit refused (NEW)
  NoEntry --> NoEntry: reopen at MaxPaused, Submit refused (best effort)
  Owed --> Owed: sweep, Submit refused
  Owed --> Recorded: sweep, Submit ok (entry removed)
  Owed --> Owed: reopen again (nothing submitted)
  Owed --> Owed: DELETE pause (204, nothing submitted)
  Owed --> Dropped: agent.stop or session.end accepted
  Owed --> Paused: PUT pause (agent.pause user replaces it)
  Recorded --> [*]
  Dropped --> [*]
  Paused --> [*]
```

Decision for a reopened session's paused agent (decisions 1, 3, 4).

```mermaid
flowchart TD
  A[reopened log shows agent paused] --> B{table holds an entry?}
  B -- yes --> C[submit nothing: the entry ends it]
  B -- no --> D[Submit agent.resume expired]
  D -- accepted --> E[done, nothing held]
  D -- refused --> F{entries held < 4096?}
  F -- yes --> G[NEW: hold owed entry, sweep retries]
  F -- no --> H[Warn once, best effort as before]
```

### User flow

The tech lead who paused an agent before a restart sees it resumed on the dashboard, even when the queue was full at reopen.

```mermaid
flowchart LR
  U[tech lead] --> P1[pauses agent a1cf on the dashboard]
  P1 --> R1[server restarts]
  R1 --> O[opens the new dashboard link]
  O --> Q{queue full at reopen?}
  Q -- no --> V[a1cf shown resumed]
  Q -- yes --> W[a1cf shown paused for at most about a second after the queue drains]
  W --> V
  V --> X[replay and export show the same resume]
```

### System flow

Hook, goroutines, store, and stream in order for the retried case.

```mermaid
flowchart TD
  H1[PreToolUse of a1cf, POST /v1/hooks/claude-code] --> H2["handler: Check -> not paused, answers {}"]
  H1 --> Q1[Submit tool.pre to ingest queue]
  Q1 --> G1[dispatcher opens session goroutine]
  G1 --> G2[recover events.jsonl into projection]
  G2 --> G3[Recovered: Submit agent.resume refused]
  G3 --> G4[owed entry in steer.Pauses]
  G4 --> S1[sweep goroutine, next tick: Submit accepted]
  S1 --> G5[session goroutine: redact, append events.jsonl, project paused=false]
  G5 --> HB[hub: SSE agent.resume to browser]
```

### Data stores

What is read and written: the log is read at reopen, the owed entry lives only in memory, and the retried event reaches the log, the projection, and the browser store through the usual path.

```mermaid
flowchart LR
  L[(events.jsonl)] -->|recover| PJ[in-memory projection]
  PJ -->|paused agents| TB[(steer.Pauses, memory: NEW owed restart entry)]
  TB -->|agent.resume expired via ingest queue| L
  L --> M[(meta.json cache)]
  PJ -->|SSE, /v1/state| BS[(browser store)]
  L -->|export, replay| BS
```

## Risks / Trade-offs

- [A second `agent.resume` `expired` when a session is evicted and reopened between the retry's `Submit` and its append] → Needs more than 256 live sessions churning within that sub-second window; the projector treats it as a no-op and a replay folds to the same state. Not widened by this change (decision 4).
- [The owed entry takes a pause slot] → Held only until the queue drains (about one sweep tick); a `PUT` gets `409` `pause_full` only at 4,096 entries, as today.
- [At `MaxPaused` the restart resume stays best effort] → One `Warn` line; the projection then shows the agent paused until its stop, session end, or a new pause and resume, as on `main`. Bounded memory is preferred.
- [Each failed retry counts a drop in the session's `queue_full` note] → Same as the owed expiry resume today; at most one retry per agent per second.
- [An end recorded in flight never folded] → Not possible for an accepted end (the dispatcher blocks, never drops); a store refusal (`ErrInvalidEvent`, `ErrEventTooLarge` after `Fit`, which cannot happen) would leave one record that holds back only that agent's restart resume. Bounded by `MaxEnding`.
- [A sweep panic] → Already recovered per tick; the owed entry survives and is retried at the next tick.

## Migration Plan

None: no data, config, or wire format changes. Rollback is reverting the commit; a log written with the retried resume replays the same on the old code.
