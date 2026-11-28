# crew-event-schema Specification

## Purpose

Defines the harness-independent CrewEvent record that every Specwave component reads and writes: its fields, kinds, ordering, validation, and compatibility rules.

## Requirements

### Requirement: Event envelope
Every CrewEvent SHALL carry `v`, `id`, `ts`, `harness`, `session_id`, `agent.id`, and `kind`, and MAY carry `harness_version`, `change_id`, the remaining agent fields, `stage`, `payload`, and `raw_ref`, serialised with the JSON names in ARCHITECTURE §5.

#### Scenario: Round trip
- **WHEN** a valid event is encoded to JSON and decoded again
- **THEN** the decoded event equals the original field for field

#### Scenario: Missing required field
- **WHEN** validation runs on an event without `session_id`
- **THEN** validation fails naming `session_id`

### Requirement: Orchestrator identity
The orchestrator SHALL always be represented with `agent.id` equal to `main` (ARCHITECTURE §5, FR-30).

#### Scenario: Main agent event
- **WHEN** an event originates from the main session rather than a sub-agent
- **THEN** its `agent.id` is `main`

### Requirement: Total order by id
Event ids SHALL be ULIDs assigned at ingest that sort lexicographically in ingest order within a session, including events created in the same millisecond (ARCHITECTURE §5, NFR-06).

#### Scenario: Same-millisecond events
- **WHEN** 1,000 ids are generated within one millisecond
- **THEN** sorting them as strings yields generation order with no duplicates

### Requirement: Closed kind set with fallback
`kind` SHALL be one of the kinds listed in ARCHITECTURE §5; producers MUST map anything else to `note` with the raw payload preserved (FR-13).

#### Scenario: Unknown harness event
- **WHEN** a producer receives a harness event with no defined mapping
- **THEN** it emits a `note` event whose payload contains the raw input

### Requirement: Parent source values
`agent.parent_source` SHALL be one of `explicit`, `inferred`, or `unknown` when present (FR-31).

#### Scenario: Invalid parent source
- **WHEN** validation runs on an event with `parent_source: "guessed"`
- **THEN** validation fails naming `agent.parent_source`

### Requirement: Stage identifiers
`stage.id` SHALL be one of `explore`, `propose`, `specs`, `design`, `tasks`, `apply`, `verify`, `archive`, and `stage.status` one of `queued`, `running`, `done`, `blocked`, `failed` (FR-23, TRD §2).

#### Scenario: Unknown stage
- **WHEN** validation runs on an event with `stage.id: "deploy"`
- **THEN** validation fails naming `stage.id`

### Requirement: Additive compatibility
Decoding SHALL preserve unknown top-level and payload fields, and `v` SHALL change only for breaking changes, so logs from older and newer v0 writers remain replayable (NFR-07).

#### Scenario: Event from a newer writer
- **WHEN** an event with an extra top-level field `x_future` is decoded and re-encoded
- **THEN** the output still contains `x_future` with its original value

#### Scenario: Unsupported major version
- **WHEN** an event with `v: 1` is read by a v0 reader
- **THEN** the reader reports it as unsupported instead of misinterpreting it

### Requirement: OpenTelemetry mapping
The schema SHALL document a mapping of `agent.id` to `gen_ai.agent.id`, `agent.type` to `gen_ai.agent.name`, and `agent.spawn`/`agent.stop` to an `invoke_agent` span, without emitting telemetry (ADR-005, NFR-10).

#### Scenario: Mapping lookup
- **WHEN** the mapping is queried for `agent.type`
- **THEN** it returns `gen_ai.agent.name`
