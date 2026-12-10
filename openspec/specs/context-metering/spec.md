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
The system SHALL emit a `usage.tokens` event only when an agent's peak changes or its latest model id changes, and at most once per second per agent (FR-50, FR-30, G3).

#### Scenario: Burst of turns
- **WHEN** ten assistant turns raising the peak arrive within one second
- **THEN** at most one `usage.tokens` event is emitted for that second carrying the latest peak

#### Scenario: Model switch without a new peak
- **WHEN** an agent's transcript gains a turn from another model whose context is below the agent's peak
- **THEN** one `usage.tokens` event is emitted after the one-second interval with the unchanged peak and `agent.model` set to the new model id

#### Scenario: Nothing new
- **WHEN** an agent's transcript gains a turn with the same model and a context below the peak
- **THEN** no `usage.tokens` event is emitted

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
The system SHALL start tailing an agent's transcript on `agent.spawn` (and the orchestrator's on `session.start`), SHALL start a tail for an agent that has none when another event of that agent names its transcript path, and SHALL stop after `agent.stop` once the file has been read to its end (FR-50, FR-52). A path named that way MUST NOT replace an open tail, MUST pass the same confinement, and MUST NOT retry an agent refused for its path or version.

#### Scenario: Agent stops
- **WHEN** an agent stops
- **THEN** the remaining transcript is read, a final peak is emitted if changed, and the tailer is released

#### Scenario: Orchestrator start missed
- **WHEN** a server started mid-session receives no `session.start`, then a `note` of type `user_prompt` for `main` whose payload names `transcript_path`
- **THEN** the orchestrator's transcript is tailed from its start and a `usage.tokens` event for `main` follows with its peak and model

#### Scenario: Open tail kept
- **WHEN** the orchestrator is already tailed from `session.start` and a `turn_end` note names a different `transcript_path`
- **THEN** the open tail keeps its path and no second tail starts

#### Scenario: Adopted path outside the transcript directory
- **WHEN** a `user_prompt` note for an agent with no tail names a `transcript_path` outside the harness's transcript directory
- **THEN** the file is not read and the agent gets one `usage.tokens` with `unavailable: true`, a `reason`, and no token numbers

### Requirement: Agent model reported with each reading
Every `usage.tokens` event that carries token numbers SHALL set the envelope field `agent.model` to the model id of the latest counted turn in that agent's transcript, as the harness wrote it, and SHALL omit it when no counted turn named a model. A record with zero context (a placeholder or synthetic record) MUST NOT set the model, and an unavailable reading MUST NOT carry one (FR-30, FR-50, FR-52).

#### Scenario: Sub-agent model from its transcript
- **WHEN** a sub-agent's transcript has assistant turns from `claude-sonnet-4-5-20250929` with non-zero usage
- **THEN** each `usage.tokens` event for that agent has `agent.model` `claude-sonnet-4-5-20250929`

#### Scenario: Synthetic record ignored
- **WHEN** the latest record of a transcript has model `<synthetic>` and zero usage, after turns from `claude-opus-4-5-20251101`
- **THEN** the agent's next `usage.tokens` still has `agent.model` `claude-opus-4-5-20251101`

#### Scenario: Unavailable reading
- **WHEN** an agent's meter is unavailable
- **THEN** its `usage.tokens` event has `unavailable: true` and no `agent.model`

#### Scenario: Orchestrator ignores sub-agent records
- **WHEN** the orchestrator's transcript holds sidechain records from another model
- **THEN** the orchestrator's `agent.model` comes only from its own turns
