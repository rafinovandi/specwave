# event-store Specification

## Purpose

Durable, append-only storage of CrewEvents per session, the single system of record from which live state, replay, and export are derived.

## Requirements

### Requirement: Append-only per-session log
The store SHALL write each accepted CrewEvent as exactly one JSON object per line to `<store.dir>/sessions/<session_id>/events.jsonl`, in ingest order, and MUST NOT rewrite or reorder existing lines (FR-11, TRD §8).

#### Scenario: Events appended in order
- **WHEN** three events for session `s1` are appended
- **THEN** `sessions/s1/events.jsonl` contains three lines in the order they were appended

#### Scenario: Separate sessions use separate files
- **WHEN** events for sessions `s1` and `s2` are appended
- **THEN** each session's events appear only in its own `events.jsonl`

### Requirement: Bounded fsync batching
The store SHALL flush appended events to stable storage within 100 ms of the append, or after 256 pending events, whichever comes first (NFR-06).

#### Scenario: Time-based flush
- **WHEN** one event is appended and no further events arrive
- **THEN** the event is synced to disk within 100 ms

#### Scenario: Count-based flush
- **WHEN** 256 events are appended within 10 ms
- **THEN** a sync occurs without waiting for the 100 ms timer

### Requirement: Crash recovery by replay
On start the store SHALL read an existing session log in order and return every complete event; a torn final line MUST be discarded and the file truncated to the last complete line (NFR-06, FR-11).

#### Scenario: Torn final line
- **WHEN** a log ends with a partial JSON line after a crash
- **THEN** recovery returns all complete events and the partial line is removed

#### Scenario: Large log
- **WHEN** a session log holds 100,000 events
- **THEN** recovery completes in under one second on a developer laptop

### Requirement: Ordered read after an event id
The store SHALL return the events of a session that follow a given event id, in log order, and all events when no id is given (FR-83). It SHALL also report whether a given event id is in a session's log, so a reader can tell a resume point from an unknown id.

#### Scenario: Resume after id
- **WHEN** events with ids A, B, C are stored and a read after B is requested
- **THEN** only C is returned

#### Scenario: Unknown id
- **WHEN** a read after an id not present in the log is requested
- **THEN** the store returns all events of the session

#### Scenario: Id lookup
- **WHEN** events with ids A, B are stored and the store is asked whether B and an id X not in the log are present
- **THEN** it answers yes for B and no for X, for an open session and for a closed one

### Requirement: Session metadata and listing
The store SHALL maintain `meta.json` per session with harness, harness version, first and last event timestamps, event count, and the distinct change ids of the log in first-seen order (at most 256), and SHALL list recorded sessions from it (TRD §7.2 `/v1/sessions`).

#### Scenario: Listing sessions
- **WHEN** two sessions have been recorded
- **THEN** listing returns both with start time and event count

#### Scenario: Change ids in the metadata
- **WHEN** a session's events carry change ids `add-b`, `add-a`, `add-b`, and events without one
- **THEN** its metadata lists `add-b` then `add-a`, also after the session is reopened

### Requirement: Retention pruning
At start the store SHALL delete session directories whose last event is older than 30 days, unless `store.keep` is set (TRD §8).

#### Scenario: Old session pruned
- **WHEN** the store starts and a session's last event is 31 days old
- **THEN** that session directory is removed

#### Scenario: Keep set
- **WHEN** `store.keep` is set and a session is 31 days old
- **THEN** the session is retained

### Requirement: Restrictive file permissions
The store SHALL create its directories with mode `0700` and its files with mode `0600` (SEC-05).

#### Scenario: New session files
- **WHEN** a new session is created on a POSIX system
- **THEN** its directory is `0700` and `events.jsonl` and `meta.json` are `0600`

### Requirement: Degraded mode when unwritable
If the log cannot be written, the store SHALL report a degraded state to its caller and MUST NOT block or fail the append path (ARCHITECTURE §15) (NFR-05, ARCHITECTURE §15).

#### Scenario: Disk unwritable
- **WHEN** a session is opened while `sessions/` is not writable, or its log cannot be opened for writing, or a write or fsync of the log fails
- **THEN** appends return without blocking and the store reports `degraded`
