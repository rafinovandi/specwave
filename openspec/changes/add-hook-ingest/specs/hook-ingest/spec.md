# Spec Delta

## Purpose

Receive harness hook payloads over HTTP without ever blocking or altering the agent session, and process them in order into the event log and projection.

## ADDED Requirements

### Requirement: Always-2xx hook response
`POST /v1/hooks/{harness}` SHALL answer every well-formed HTTP request with status 200 and a body that is either empty or a single JSON object (NFR-05).

#### Scenario: Observational event
- **WHEN** a valid `PostToolUse` payload is posted
- **THEN** the response is 200 with body `{}`

#### Scenario: Malformed JSON
- **WHEN** the body is not valid JSON
- **THEN** the response is 200 with body `{}` and a `note` event records the parse error

#### Scenario: Unknown harness
- **WHEN** a payload is posted to `/v1/hooks/unknown-harness`
- **THEN** the response is 200 with body `{}` and a `note` event is recorded

#### Scenario: Internal failure
- **WHEN** the adapter or pipeline panics while handling a payload
- **THEN** the response is still 200 with body `{}`

### Requirement: Loopback-only hook endpoint
The hook endpoint SHALL accept connections only from loopback addresses and SHALL reject any other source without processing the body (SEC-04).

#### Scenario: Non-loopback source
- **WHEN** a request arrives from a non-loopback address while `--unsafe-bind` is set
- **THEN** the request is refused and no event is recorded

### Requirement: Body size limit
The hook endpoint SHALL read at most 1 MiB of request body; a larger body SHALL be discarded and answered with 200 `{}` and a `note` event (SEC-04).

#### Scenario: Oversized body
- **WHEN** a 2 MiB payload is posted
- **THEN** the response is 200 `{}` and a `note` event records the oversize

### Requirement: Acknowledgement latency
Observational hooks SHALL be acknowledged in under 20 ms at p99 on localhost at a sustained 200 events/s (FR-12, NFR-01).

#### Scenario: Load test
- **WHEN** 200 events/s are posted for 60 s across 20 simulated agents
- **THEN** p99 response latency is below 20 ms and no response is non-2xx

### Requirement: Ordered processing per session
Events of one session SHALL be appended and projected in the order they were accepted, and every accepted event SHALL reach the event log (FR-11).

#### Scenario: Ordering
- **WHEN** events E1, E2, E3 for session S are posted sequentially
- **THEN** S's log and projection reflect E1, E2, E3 in that order

#### Scenario: Crash after acknowledgement
- **WHEN** the process is killed after a 200 response and restarted
- **THEN** the acknowledged event is present in the log after recovery (FR-11)

### Requirement: Drop instead of slowing the agent
When the ingest queue is full, the endpoint SHALL drop the event, increment a drop counter, record a `note` event carrying the counter, and still answer 200 without waiting (NFR-05, FR-12).

#### Scenario: Queue full
- **WHEN** the ingest queue is at capacity and a new payload is posted
- **THEN** the response is 200 `{}` immediately and the drop counter increases by one

### Requirement: Fail open when the server is absent
Hook configuration SHALL be such that an unreachable Specwave server leaves the agent session unaffected (FR-06).

#### Scenario: Server killed mid-session
- **WHEN** the server is stopped while an agent session continues
- **THEN** the agent proceeds and shows no hook error output

### Requirement: Response contribution seam
The endpoint SHALL let registered responders contribute a JSON object for a given hook; when none contributes, the body SHALL be `{}` (seam for FR-60, FR-68, FR-6C).

#### Scenario: No responder
- **WHEN** no responder contributes for a `PreToolUse` hook
- **THEN** the body is `{}`

### Requirement: Ingest never decides for the agent
The hook endpoint and every responder registered on it MUST NOT set `updatedInput`, MUST NOT emit `continue: false`, and MUST NOT return a permission `allow` that did not come from a token-authenticated human decision (NFR-05, SEC-07, SEC-12, FR-6D).

#### Scenario: Observational hook
- **WHEN** any observational hook payload is posted and no responder contributes
- **THEN** the body is `{}` and contains none of `updatedInput`, `"continue": false`, or `"behavior":"allow"`

#### Scenario: Responder output is checked
- **WHEN** a registered responder returns a body containing `updatedInput` or `"continue": false`
- **THEN** the endpoint discards that body, answers `{}`, and records a `note` event
