# Spec Delta

## ADDED Requirements

### Requirement: Hand-offs play during playback
During replay playback and stepping, including the demo, the dashboard SHALL play the hand-offs and the command panel illustration of the events it applies, as in a live session, judged by the recorded time and not the wall clock. At 4× and 8× each hand-off is shortened by the speed. A scrub, a seek, and opening an export play none and show the final frame (FR-72, FR-43, FR-45).

#### Scenario: Demo playback
- **WHEN** `specwave demo` plays at 1× and reaches the first `msg.brief`
- **THEN** a hand-off walks from the orchestrator's card to the receiver's card along the wire, although the recorded time is days in the past

#### Scenario: Step onto a start
- **WHEN** the user presses Step and the applied event is an `agent.spawn`
- **THEN** a hand-off plays from the parent's card to the new agent's card

#### Scenario: Faster speed
- **WHEN** the replay plays at 8×
- **THEN** each hand-off plays in at most one quarter of its 1× time and the queue never holds more than 20

#### Scenario: Scrub plays nothing
- **WHEN** the user drags the scrubber forward across 40 messages
- **THEN** no hand-off plays and the command panel shows its final frame for the prompt shown

#### Scenario: Export opens at the end
- **WHEN** an exported page opens at its final state
- **THEN** no hand-off plays and no animation of the command panel runs
