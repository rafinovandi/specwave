# Spec Delta

## Purpose

Give dashboard clients a consistent starting snapshot and a gap-free live stream of CrewEvents, with resume after disconnect and protection of the pipeline from slow clients.

## ADDED Requirements

### Requirement: State snapshot
`GET /v1/state` SHALL return the current session's full projection as JSON, including `cursor`; with `?session=<id>` it SHALL return that recorded session's projection, or 404 if unknown (FR-83, TRD §7.2).

#### Scenario: Current session
- **WHEN** an authenticated client requests `/v1/state`
- **THEN** the response is 200 with the projection whose `cursor` is the last applied event id

#### Scenario: Unknown session
- **WHEN** `/v1/state?session=nope` is requested
- **THEN** the response is 404

### Requirement: Live event stream
`GET /v1/stream` SHALL respond with `text/event-stream` and send each CrewEvent as a message with `id:` set to the event id, `event: crew`, and the event JSON as `data:`, after it has been projected (G3, NFR-01).

#### Scenario: New event
- **WHEN** a client is connected and a hook event is ingested
- **THEN** the client receives a `crew` message with that event's id within 1 s

### Requirement: Resume from Last-Event-ID
On connect with `Last-Event-ID`, the stream SHALL first send every logged event after that id in order, then continue live, with no event missing or repeated (FR-83).

#### Scenario: Reconnect after gap
- **WHEN** a client disconnects after event 10, events 11–15 are ingested, and it reconnects with `Last-Event-ID: <id of 10>`
- **THEN** it receives 11–15 in order followed by live events, each exactly once

### Requirement: Keep-alive
The stream SHALL send a `: ping` comment at least every 15 s while connected (FR-83).

#### Scenario: Idle stream
- **WHEN** no events occur for 20 s
- **THEN** the client has received at least one `: ping` comment

### Requirement: Slow clients do not stall the pipeline
Each client SHALL have a bounded buffer; a client whose buffer is full SHALL be disconnected, and event processing for other clients and the log MUST continue unaffected (NFR-02, NFR-05).

#### Scenario: Stalled tab
- **WHEN** one client stops reading while 1,000 events are ingested
- **THEN** that client is disconnected, other clients receive all events, and hook latency stays within NFR-01

### Requirement: Viewer count
The server SHALL track the number of connected stream clients and expose it to other server components (seam for FR-60, FR-61).

#### Scenario: Count changes
- **WHEN** two clients connect and one disconnects
- **THEN** the viewer count is 1

### Requirement: Session listing
`GET /v1/sessions` SHALL list recorded sessions with id, start time, change ids, and event count (TRD §7.2).

#### Scenario: Two sessions
- **WHEN** two sessions are recorded
- **THEN** the response lists both with their event counts

### Requirement: Authentication
`/v1/state`, `/v1/stream`, and `/v1/sessions` SHALL require the session token; `/v1/stream` SHALL also accept it as `?token=` (SEC-02).

#### Scenario: Unauthenticated stream
- **WHEN** `/v1/stream` is requested without a token
- **THEN** the response is 401 and no events are sent
