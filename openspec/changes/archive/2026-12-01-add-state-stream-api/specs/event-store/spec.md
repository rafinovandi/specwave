# Spec Delta

## MODIFIED Requirements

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
