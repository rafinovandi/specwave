# Spec Delta

## Purpose

Keeps the dashboard's in-browser view of a session consistent with the server's projection, live and after reconnects, using the same fold rules as the Go projector.

## ADDED Requirements

### Requirement: Reducer parity with the server projector
The browser state store SHALL produce, for any CrewEvent sequence, the same projection as the server projector produces for that sequence (ARCHITECTURE §12 reducer parity, NFR-07).

#### Scenario: Golden session folds identically
- **WHEN** each session in `testdata/sessions` is folded by the browser reducer
- **THEN** the resulting state equals the golden projection JSON used by the Go projector tests

#### Scenario: Unknown event kind
- **WHEN** the reducer receives an event whose `kind` it does not recognise
- **THEN** the state is unchanged except that the cursor advances to that event id

### Requirement: Initial snapshot then live events
On load the dashboard SHALL fetch the current projection from `/v1/state` and then apply only events with ids after that snapshot's cursor from `/v1/stream` (FR-83, G3).

#### Scenario: Events already in the snapshot are not applied twice
- **WHEN** the stream delivers an event whose id is less than or equal to the snapshot cursor
- **THEN** the store ignores it

### Requirement: Resume after a dropped connection
When the stream connection drops, the dashboard SHALL reconnect automatically and resume from the last applied event id without a page reload (FR-83).

#### Scenario: Server restart
- **WHEN** the server restarts while the dashboard is open
- **THEN** the dashboard reconnects with `Last-Event-ID` set to its cursor and the state matches `/v1/state` once reconnected

#### Scenario: Gap cannot be replayed
- **WHEN** the reconnected stream cannot continue from the cursor
- **THEN** the dashboard replaces its state with a fresh `/v1/state` snapshot

### Requirement: Live connection indicator
The dashboard SHALL show the connection state as one of `connected`, `reconnecting`, or `offline`, each with a word and an icon, and announce changes through an `aria-live` region (FR-83, FR-85, NFR-09).

#### Scenario: Connection lost
- **WHEN** the stream errors and a reconnect attempt starts
- **THEN** the indicator shows the word "Reconnecting" with its icon and screen readers are notified

#### Scenario: Indicator reachable by keyboard
- **WHEN** the user tabs through the header
- **THEN** the indicator's state word is exposed in its accessible name without requiring a pointer hover

### Requirement: Token kept out of persistent storage
The dashboard SHALL read the session token from the URL fragment, hold it in memory only, and remove the fragment from the address bar after reading it (SEC-02).

#### Scenario: Token not persisted
- **WHEN** the dashboard has loaded with a token in the URL fragment
- **THEN** the address bar no longer shows the token and neither `localStorage` nor `sessionStorage` contains it

### Requirement: Event-to-pixel latency
The dashboard SHALL render the effect of a streamed event within 1 second of the event being published by the server (NFR-01, G3).

#### Scenario: Burst of events
- **WHEN** the server publishes 200 events in one second
- **THEN** every event's effect is visible within 1 second of its publish time
