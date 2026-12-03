# dashboard-live-state Specification

## Purpose

Keeps the dashboard's in-browser view of a session consistent with the server's projection, live and after reconnects, using the same fold rules as the Go projector.

## Requirements

### Requirement: Reducer parity with the server projector
The browser state store SHALL produce, for any CrewEvent sequence, the same projection as the server projector produces for that sequence (ARCHITECTURE §12 reducer parity, NFR-07).

#### Scenario: Golden session folds identically
- **WHEN** each session in `testdata/sessions` is folded by the browser reducer
- **THEN** the resulting state equals the golden projection JSON used by the Go projector tests

#### Scenario: Unknown event kind
- **WHEN** the reducer receives an event whose `kind` it does not recognise
- **THEN** the state is unchanged except that the cursor advances to that event id

#### Scenario: Strings the browser reads differently from the server
- **WHEN** an event carries lone UTF-16 surrogates or invalid UTF-8 bytes in a payload string, or an identifier that differs from another only in which lone surrogate it holds
- **THEN** the reducer reads each as U+FFFD, counts limits in Unicode code points, and produces the golden projection for `utf8-replacement`

#### Scenario: OpenSpec status and the CLI over inference
- **WHEN** `change.sync` and inferred `stage.enter` or `stage.exit` events report different statuses for one stage
- **THEN** the reducer keeps the CLI's `done` and `blocked`, never lets `queued` lower `running`, replaces the session `openspec` status whole, reads task counts only as integers from 0 to 1,000,000, and creates no agent from a `change.sync`

### Requirement: Initial snapshot then live events
On load the dashboard SHALL fetch the current projection from `/v1/state` and then apply only events with ids after that snapshot's cursor from `/v1/stream`, opened with `Last-Event-ID` set to that cursor (FR-83, G3).

#### Scenario: Events already in the snapshot are not applied twice
- **WHEN** the stream delivers an event whose id is less than or equal to the snapshot cursor
- **THEN** the store ignores it

### Requirement: Resume after a dropped connection
When the stream connection drops, the dashboard SHALL reconnect automatically and resume from the last applied event id without a page reload (FR-83).

#### Scenario: Connection dropped
- **WHEN** the stream connection drops and the server is reachable again with the same token (a network blip, a sleeping laptop)
- **THEN** the dashboard reconnects with `Last-Event-ID` set to its cursor, applies the events it missed once each, and its state matches `/v1/state`

#### Scenario: Gap cannot be replayed
- **WHEN** the reconnected stream cannot continue from the cursor (the server sends a `resync` event, or the stream starts at or before the cursor)
- **THEN** the dashboard replaces its state with a fresh `/v1/state` snapshot

#### Scenario: Cursor the server holds only in memory
- **WHEN** the reconnected stream goes live without replay because the server holds the session only in memory (a degraded store)
- **THEN** the dashboard applies the events that follow, fetches no new snapshot, and shows no resync

#### Scenario: Retries back off and go offline
- **WHEN** reconnect attempts fail
- **THEN** they are spaced 500 ms, 1 s, 2 s, and so on up to 10 s, the indicator shows `offline` after 3 failures in a row and stays so while retries continue, and it shows `connected` again once one succeeds

#### Scenario: Server restarted with a new token
- **WHEN** the server answers `401` or `403` because it restarted and its per-start token changed
- **THEN** the indicator shows `offline` with an instruction to open the dashboard link from the terminal again, and the dashboard stops retrying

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
- **THEN** the address bar no longer shows the token, neither `localStorage`, `sessionStorage`, nor cookies contain it, and the server receives it only as an `Authorization: Bearer` header, never in a URL

#### Scenario: Page opened without a token
- **WHEN** the dashboard is opened (or reloaded) with no token in the fragment
- **THEN** it makes no request for session data, and the indicator shows `offline` with an instruction to open the dashboard link from the terminal again

### Requirement: Event-to-pixel latency
The dashboard SHALL render the effect of a streamed event within 1 second of the event being published by the server (NFR-01, G3).

#### Scenario: Burst of events
- **WHEN** the server publishes 200 events in one second
- **THEN** every event's effect is visible within 1 second of its publish time
