# context-metering Specification

## Purpose

Report how much context window each agent has used at its peak, read from the harness's own transcripts, without ever surfacing errors to the agent session.

## Requirements

### Requirement: Peak context per agent
For each agent with a readable transcript, the system SHALL compute the context size of every assistant turn as input plus cache-read plus cache-creation tokens, and SHALL report the maximum seen as the agent's peak context (FR-50).

#### Scenario: Fixture accuracy
- **WHEN** the meter reads the recorded fixture transcript
- **THEN** the reported peak is within 2% of the manually computed value

### Requirement: De-duplication by message id
Usage records sharing a message id SHALL be counted once, using the latest record for that id (FR-50).

#### Scenario: Streaming partial records
- **WHEN** a transcript contains three partial records for one message id
- **THEN** only one turn is counted for that message

### Requirement: Rate-limited updates
The system SHALL emit a `usage.tokens` event only when an agent's peak changes, and at most once per second per agent (FR-50, G3).

#### Scenario: Burst of turns
- **WHEN** ten assistant turns raising the peak arrive within one second
- **THEN** at most one `usage.tokens` event is emitted for that second carrying the latest peak

### Requirement: Context window denominator
The system SHALL include the model's context window in `usage.tokens` when the model is in its shipped table, and SHALL omit it for unknown models (FR-51).

#### Scenario: Unknown model
- **WHEN** an agent's model is not in the table
- **THEN** `usage.tokens` has no `window` field

### Requirement: Hidden meter on read failure
When an agent's transcript cannot be found or parsed, the system SHALL mark that agent's meter unavailable, MUST NOT report zero, and MUST NOT emit errors to the hook response or the agent (FR-52).

#### Scenario: Missing transcript
- **WHEN** a sub-agent's transcript path does not exist
- **THEN** the agent's projected meter is unavailable and no `usage.tokens` with zero is emitted

#### Scenario: Transcript outside the transcript directory
- **WHEN** an agent's transcript path lies outside the harness's transcript directory, or names a symbolic link, a FIFO, a device, or a directory
- **THEN** the file is not read and the agent gets one `usage.tokens` with `unavailable: true`, a `reason`, and no token numbers

#### Scenario: Corrupt line
- **WHEN** a transcript contains an unparseable line
- **THEN** the line is skipped and metering continues for that agent

### Requirement: Tailing lifecycle
The system SHALL start tailing an agent's transcript on `agent.spawn` (and the orchestrator's on `session.start`) and stop after `agent.stop` once the file has been read to its end (FR-50, FR-52).

#### Scenario: Agent stops
- **WHEN** an agent stops
- **THEN** the remaining transcript is read, a final peak is emitted if changed, and the tailer is released
