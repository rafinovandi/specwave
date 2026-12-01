# live-stream-api Specification

## Purpose

Give dashboard clients a consistent starting snapshot and a gap-free live stream of CrewEvents, with resume after disconnect and protection of the pipeline from slow clients.

## Requirements

### Requirement: State snapshot
`GET /v1/state` SHALL return the current session's full projection as JSON, including `cursor`; with `?session=<id>` it SHALL return that recorded session's projection, or 404 if unknown (FR-83, TRD §7.2). The current session is the one of the latest `session.start` event received, else the newest recorded session; with no session recorded the response SHALL be the empty projection.

#### Scenario: Current session
- **WHEN** an authenticated client requests `/v1/state`
- **THEN** the response is 200 with the projection whose `cursor` is the last applied event id

#### Scenario: Unknown session
- **WHEN** `/v1/state?session=nope` is requested
- **THEN** the response is 404 with `{"error":"not found"}`

#### Scenario: Latest session start is current
- **WHEN** sessions `a` and `b` start in that order and `a` then records another event
- **THEN** `/v1/state` without `?session=` returns the projection of `b`

#### Scenario: Nothing recorded
- **WHEN** no session has been recorded and `/v1/state` is requested
- **THEN** the response is 200 with an empty projection whose `cursor` is `""`

### Requirement: Dashboard settings in the snapshot
Every 200 response of `GET /v1/state` SHALL carry a `settings` object beside the projection fields with `settings.ui.language` set to the resolved `ui.language` when it is `en` or `id`, and to `""` when it is `auto` (TRD §7.3). The block is read-only and is served only with a valid token, like the rest of the route (SEC-02).

#### Scenario: Configured language
- **WHEN** `ui.language` is `id` and an authenticated client requests `/v1/state`
- **THEN** the body contains `"settings":{"ui":{"language":"id"}}`

#### Scenario: Automatic language
- **WHEN** `ui.language` is `auto`
- **THEN** the body contains `"settings":{"ui":{"language":""}}`

#### Scenario: Settings not exposed without the token
- **WHEN** `/v1/state` is requested without a token
- **THEN** the response is 401 and the body does not contain the language

### Requirement: Live event stream
`GET /v1/stream` SHALL respond with `text/event-stream` and send each CrewEvent as a message with `id:` set to the event id, `event: crew`, and the event JSON as `data:`, after it has been projected (G3, NFR-01). It SHALL follow the current session, or the session named by `?session=<id>`.

#### Scenario: New event
- **WHEN** a client is connected and a hook event is ingested
- **THEN** the client receives a `crew` message with that event's id within 1 s

### Requirement: Resume from Last-Event-ID
On connect with `Last-Event-ID`, the stream SHALL first send every logged event after that id in order, then continue live, with no event missing or repeated (FR-83). Without `Last-Event-ID`, or with an empty one, the client has applied no event (its snapshot cursor was `""`), and the stream SHALL first send every logged event of the session from the first one.

#### Scenario: Reconnect after gap
- **WHEN** a client disconnects after event 10, events 11–15 are ingested, and it reconnects with `Last-Event-ID: <id of 10>`
- **THEN** it receives 11–15 in order followed by live events, each exactly once

#### Scenario: Empty snapshot cursor
- **WHEN** a client's `/v1/state` snapshot has `cursor` `""`, events are ingested, and it then opens the stream without `Last-Event-ID`
- **THEN** it receives every event of the session from the first one, in order, followed by live events, each exactly once

#### Scenario: Events ingested during the replay
- **WHEN** events are ingested while the server is replaying the log to a reconnecting client
- **THEN** the client receives every event after its `Last-Event-ID` exactly once, in log order

### Requirement: Resume of a session held only in memory
When `Last-Event-ID` is not in the session's log but equals the `cursor` of the session's projection held by the ingest pipeline (a session kept only in memory: a degraded store, or a session directory the store refused), the stream SHALL send no replay and SHALL continue live from the next event, with no event missing or repeated (FR-83; user decision 2026-12-01).

#### Scenario: Session held only in memory
- **WHEN** the store cannot record a session, a client's `/v1/state` snapshot has `cursor` X, which the log does not hold, and it opens the stream with `Last-Event-ID: X` before another event of that session is ingested
- **THEN** it receives no `resync` and no replayed event, and receives each event ingested afterwards exactly once, in order

### Requirement: Resync instead of an unsafe replay
The stream SHALL send one `event: resync` message without an `id:` line, whose `data` is `{"reason":"<reason>"}`, and then close, when `Last-Event-ID` is not in the session's log and is not the pipeline's `cursor` of a session held only in memory (`unknown_id`), when more than 10,000 events follow it, or make up the session without one (`behind`), or when the client follows the current session and a `session.start` makes another session current (`session`) (FR-83).

#### Scenario: Unknown id
- **WHEN** a client reconnects with a `Last-Event-ID` that is not in the session's log and is not the pipeline's `cursor` of that session
- **THEN** it receives a `resync` message with reason `unknown_id`, no `crew` message, and the stream closes

#### Scenario: Too far behind
- **WHEN** a client reconnects with a `Last-Event-ID` that more than 10,000 logged events follow
- **THEN** it receives a `resync` message with reason `behind` before any `crew` message, and the stream closes

#### Scenario: Current session changes
- **WHEN** a client is connected without `?session=` and another session starts
- **THEN** it receives a `resync` message with reason `session` and the stream closes, while a client connected with `?session=<old id>` keeps receiving that session's events

### Requirement: Keep-alive
The stream SHALL send a `: ping` comment at least every 15 s while connected (FR-83).

#### Scenario: Idle stream
- **WHEN** no events occur for 20 s
- **THEN** the client has received at least one `: ping` comment

### Requirement: Slow clients do not stall the pipeline
Each client SHALL have a bounded buffer; a client whose buffer is full SHALL be disconnected, and event processing for other clients and the log MUST continue unaffected (NFR-02, NFR-05). Publishing an event MUST NOT wait for any client.

#### Scenario: Stalled tab
- **WHEN** one client stops reading while 1,000 events are ingested
- **THEN** that client is disconnected, other clients receive all events, and hook latency stays within NFR-01

#### Scenario: Server stop with an open stream
- **WHEN** a client holds `/v1/stream` open and `specwave stop` is run
- **THEN** the stream ends and the server exits without waiting for its shutdown timeout

### Requirement: Viewer count
The server SHALL track the number of connected stream clients and expose it to other server components (seam for FR-60, FR-61).

#### Scenario: Count changes
- **WHEN** two clients connect and one disconnects
- **THEN** the viewer count is 1

### Requirement: Session listing
`GET /v1/sessions` SHALL list recorded sessions, newest first, with id, harness, start and last-event time, change ids, event count, and whether the session is current (TRD §7.2).

#### Scenario: Two sessions
- **WHEN** two sessions are recorded
- **THEN** the response lists both with their event counts

#### Scenario: Change ids
- **WHEN** a session's events name changes `add-b`, then `add-a`, then `add-b` again
- **THEN** its entry lists `change_ids` `["add-b","add-a"]`

### Requirement: Authentication
`/v1/state`, `/v1/stream`, and `/v1/sessions` SHALL require the session token; `/v1/stream` SHALL also accept it as `?token=`, and the other two MUST NOT (SEC-02). A rejected request MUST NOT stream, subscribe a viewer, or record an event (FR-64).

#### Scenario: Unauthenticated stream
- **WHEN** `/v1/stream` is requested without a token
- **THEN** the response is 401 and no events are sent

#### Scenario: Unauthenticated reads
- **WHEN** `/v1/state` or `/v1/sessions` is requested without a token, with a wrong token, or with the token only as `?token=`
- **THEN** the response is 401 with `{"error":"unauthorized"}` and no event is recorded
