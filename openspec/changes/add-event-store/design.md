# Design

## Context

ARCHITECTURE §6 runs one pipeline goroutine per session; it is the only writer. ADR-003 fixes JSONL as the format. `store` depends only on `internal/event`.

## Goals / Non-Goals

**Goals:** single-writer append, bounded durability, fast replay, read-after-id for SSE resume.

**Non-Goals:** indexing or SQLite (v0.3), compaction, content redaction (`add-secret-redaction`), cross-session queries.

## Decisions

- **`O_APPEND` file, one `write` per `Append`, fsync batched by an adaptive timer or a 256-event counter** (as built; amended 2026-11-28 from "buffered writer, flushed by a ticker"). Each line reaches the OS at once, so a process crash loses nothing acknowledged; a per-session flusher goroutine fsyncs outside the append lock. The timer is armed at `FlushInterval − (overhead estimate + 10 ms margin)`, at most half the interval early, so the fsync finishes inside 100 ms. A new log and its directory are fsynced at open. Alternative: fsync per event — exceeds NFR-01 under load. Alternative: a user-space buffer — a crash loses it. Alternative: a fixed 100 ms ticker — durable only at 100 ms plus the fsync. Alternative: mmap — no benefit for append-only text. ARCHITECTURE ADR-035.
- **Writer per session owned by the pipeline goroutine.** A per-session mutex, uncontended with a single writer, guards the append state; fsync never holds it; `ReadAfter` reads through its own read-only descriptor. Alternative: global writer with mutex — serialises unrelated sessions.
- **Read-after-id by linear scan from the start, with an in-memory offset index built during recovery and append.** 100k events is small enough; avoids a sidecar index file. Alternative: binary search on ULIDs — lines are variable length, needs the same index anyway.
- **Torn-line repair by truncating to the last `\n`.** Alternative: skip but keep — leaves a corrupt line for every future reader. Complete lines that cannot be used (over `MaxLineBytes` = 2 MiB, corrupt, `v` ≠ 0, another session's, non-canonical id) are skipped, counted, and kept in the file, never fatal (ADR-036).
- **Streaming recovery.** `OpenSessionFunc` hands each recovered event to a callback while reading (bounded buffers, parallel decode in log order), so the projector folds the log without holding it; the collecting `OpenSession` is test-only, enforced by `TestCollectingOpenSessionTestOnly_NFR02` (ADR-036).
- **Layout and trust.** Session logs follow `store.dir`; `run/` stays in `./.specwave/run/`. Session directories differing only in letter case are refused (`ErrCaseConflict`). Nothing under `store.dir` is trusted: no-follow opens, owner and hard-link checks, with helpers copied from `cmd/specwave` because of the dependency rule (ADR-037).
- **Retention uses `meta.json` last timestamp, falling back to directory mtime.** `meta.json` is a cache, rewritten by rename and not fsynced; opening a session rebuilds it from the log.
- **Degraded flag** surfaced to the caller (API shows the banner, export disabled) instead of returning an error that could leak to the hook response.

## Flows

### HLD

The store sits between the per-session pipeline goroutine and disk; it is the only new part (single-writer decision). Flows already drawn in ARCHITECTURE §6 are shown only as far as the store changes them.

```mermaid
flowchart LR
  pipe["Pipeline goroutine<br/>per session"] -->|append| st["internal/store<br/>NEW"]
  st -->|O_APPEND + batched fsync| log[("events.jsonl")]
  st -->|update| meta[("meta.json")]
  boot["specwave serve start"] -->|recover + prune| st
  st -->|read after id| api["internal/api<br/>later: /v1/stream, /v1/state"]
```

### LLD

Append path with the 100 ms / 256-event fsync batch (buffered writer decision).

```mermaid
sequenceDiagram
  participant P as Pipeline goroutine
  participant W as Session writer
  participant F as events.jsonl
  P->>W: Append(event)
  W->>F: write line (one write call)
  W->>W: index id to offset
  alt 256 events pending or adaptive timer fires
    W->>F: fsync on the flusher goroutine
  end
  alt write fails
    W-->>P: degraded = true
    Note over P,W: caller keeps going in memory
  end
```

Recovery on start, including torn-line repair and retention (truncate-to-last-newline decision).

```mermaid
flowchart TD
  s["serve starts"] --> pr{"session last ts older than 30 days<br/>and store.keep unset?"}
  pr -- yes --> del["delete session directory"]
  pr -- no --> rd["read events.jsonl line by line"]
  rd --> torn{"final line ends without newline?"}
  torn -- yes --> tr["truncate to last newline"]
  torn -- no --> idx["build id to offset index"]
  tr --> idx
  idx --> fold["hand events to projector"]
```

### User flow

The engineer never touches the store directly; they see its effect as a session that survives a restart (FR-11).

```mermaid
flowchart LR
  u["Engineer runs a Claude Code session"] --> h["hooks reach specwave"]
  h --> k["specwave crashes or restarts"]
  k --> r["dashboard reopens"]
  r --> o["same crew, messages and stages shown"]
```

### System flow

Order of operations from an accepted event to a durable line (batched fsync decision).

```mermaid
flowchart LR
  a["POST /v1/hooks/claude-code"] --> q["ingest channel"] --> g["session goroutine"] --> w["store.Append"] --> b["write to OS"] --> fs["fsync batch"] --> d[("events.jsonl")]
```

### Data stores

What the store reads and writes and who reads it back (offset index in memory, no sidecar file decision).

```mermaid
flowchart LR
  mem["in-memory offset index"] <--> st["internal/store"]
  st --> ev[("store.dir/sessions/id/events.jsonl")]
  st --> mt[("store.dir/sessions/id/meta.json")]
  ev --> pj["projection in memory"]
  ev --> sse["SSE replay, later change"]
  ev --> ex["HTML export, later change"]
```

## Risks / Trade-offs

- [Up to 100 ms of events lost on power failure] → Accepted by NFR-06; FR-11 acceptance is a process crash, which the OS page cache survives.
- [Offset index memory at 100k events] → 40 bytes per event (inline id plus offset), about 4 MB; measured recovery of 100k events adds about 40–46 MB RSS; within NFR-02.
- [fsync spikes larger than the timer's headroom (about 13 ms) under heavy load can make one event durable after 100 ms; the wall-clock `TestFsync*_NFR06` tests may be sensitive on CI] → Open, TRD R10; a process crash loses nothing either way.
- [Windows lacks POSIX modes] → Apply modes on POSIX; document Windows behaviour (user profile ACLs).
