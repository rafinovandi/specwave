# Design

## Context

ARCHITECTURE §6 runs one pipeline goroutine per session; it is the only writer. ADR-003 fixes JSONL as the format. `store` depends only on `internal/event`.

## Goals / Non-Goals

**Goals:** single-writer append, bounded durability, fast replay, read-after-id for SSE resume.

**Non-Goals:** indexing or SQLite (v0.3), compaction, content redaction (`add-secret-redaction`), cross-session queries.

## Decisions

- **`O_APPEND` file + buffered writer, flushed by a ticker or a 256-event counter.** Alternative: fsync per event — exceeds NFR-01 under load. Alternative: mmap — no benefit for append-only text.
- **Writer per session owned by the pipeline goroutine.** No locks on the write path; a separate read handle serves replay. Alternative: global writer with mutex — serialises unrelated sessions.
- **Read-after-id by linear scan from the start, with an in-memory offset index built during recovery and append.** 100k events is small enough; avoids a sidecar index file. Alternative: binary search on ULIDs — lines are variable length, needs the same index anyway.
- **Torn-line repair by truncating to the last `\n`.** Alternative: skip but keep — leaves a corrupt line for every future reader.
- **Retention uses `meta.json` last timestamp, falling back to directory mtime.**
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
  W->>W: buffer line, index id to offset
  alt 256 events buffered or 100 ms tick
    W->>F: write + fsync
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
  a["POST /v1/hooks/claude-code"] --> q["ingest channel"] --> g["session goroutine"] --> w["store.Append"] --> b["buffer"] --> fs["fsync batch"] --> d[("events.jsonl")]
```

### Data stores

What the store reads and writes and who reads it back (offset index in memory, no sidecar file decision).

```mermaid
flowchart LR
  mem["in-memory offset index"] <--> st["internal/store"]
  st --> ev[(".specwave/sessions/id/events.jsonl")]
  st --> mt[(".specwave/sessions/id/meta.json")]
  ev --> pj["projection in memory"]
  ev --> sse["SSE replay, later change"]
  ev --> ex["HTML export, later change"]
```

## Risks / Trade-offs

- [Up to 100 ms of events lost on power failure] → Accepted by NFR-06; FR-11 acceptance is a process crash, which the OS page cache survives.
- [Offset index memory at 100k events] → ~1.6 MB of int64 pairs; within NFR-02.
- [Windows lacks POSIX modes] → Apply modes on POSIX; document Windows behaviour (user profile ACLs).
