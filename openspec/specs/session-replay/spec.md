# session-replay Specification

## Purpose

Lets anyone play back a recorded Specwave session through the same dashboard, at chosen speeds with pause and scrub, ending in exactly the state the live run reached.

## Requirements

### Requirement: Replay command
`specwave replay <events.jsonl> [--speed n]` SHALL serve the recorded session on the loopback address in read-only mode and open the dashboard in replay mode at the given speed (default 1) (FR-72; TRD §7.1).

#### Scenario: Replay a file
- **WHEN** the user runs `specwave replay run.events.jsonl --speed 4`
- **THEN** the dashboard opens and plays the session at 4×

#### Scenario: Invalid file
- **WHEN** the file is missing or contains no valid events
- **THEN** the command exits non-zero with a message naming the file

### Requirement: Playback speeds
Replay SHALL support 1×, 2×, 4×, and 8×, scaling the original gaps between event timestamps, and SHALL cap any single gap at 5 seconds of wall time (FR-72).

#### Scenario: Change speed during playback
- **WHEN** the user switches from 1× to 8× mid-replay
- **THEN** subsequent events are applied with gaps one eighth of the original

### Requirement: Pause, step, and scrub
Replay SHALL offer pause and resume, step to the next event, and a scrubber over the session timeline; scrubbing SHALL rebuild state by folding events from the start up to the chosen point (FR-72).

#### Scenario: Scrub backwards
- **WHEN** the user scrubs from 80% back to 20% of the timeline
- **THEN** the dashboard shows exactly the state after the last event at or before the 20% timestamp

### Requirement: Replay matches live
The final state after replaying a log SHALL equal the projection the server produced for the same log (FR-72; ARCHITECTURE §1 principle 2).

#### Scenario: Golden parity
- **WHEN** each golden session in `testdata/sessions` is replayed to the end
- **THEN** the replayed state equals the expected projection file

### Requirement: Replay is read-only
In replay mode, the dashboard MUST NOT offer approval, note, or pause actions, and the replay server MUST reject decision, note, and pause requests (FR-72, SEC-07).

#### Scenario: Approval card in a replay
- **WHEN** a replay reaches an `approval.request`
- **THEN** the card is shown without Approve and Deny, and a POST to the decision endpoint returns 409 with a read-only message

### Requirement: Reduced motion during replay
When `prefers-reduced-motion` is set, replay SHALL skip hand-off animations and announce status changes through the live region instead (FR-43, NFR-09).

#### Scenario: Reduced motion
- **WHEN** reduced motion is preferred and a brief is replayed
- **THEN** no spark animates and the hand-off is announced as text

### Requirement: Replay controls are accessible
Play/pause, step, speed and scrubber SHALL be operable by keyboard with visible focus, and the playback state SHALL be shown as a word and an icon (Playing, Paused, Ended) (FR-84, FR-85).

#### Scenario: Keyboard scrub
- **WHEN** a keyboard user focuses the scrubber and presses the arrow keys
- **THEN** the timeline moves by one event per key press and the state shown matches the new position

#### Scenario: Playback state is not colour only
- **WHEN** replay is paused
- **THEN** the controls show the word Paused with an icon

### Requirement: Replayed agent text stays text
Agent-originated text replayed from a log MUST be rendered as text nodes, never as HTML (SEC-09).

#### Scenario: Markup in a recorded brief
- **WHEN** a recorded `msg.brief` contains `<script>alert(1)</script>`
- **THEN** the replayed message shows the literal text and no script runs
