# agent-pause Specification

## Purpose

Lets the token holder temporarily stop one agent from running tools by denying its tool calls with a fixed reason, without stopping the session or granting anything.

## Requirements

### Requirement: Pause and resume endpoints
The system SHALL accept `PUT /v1/agents/{id}/pause` and `DELETE /v1/agents/{id}/pause` with the session token, returning 204, and SHALL return 403 when `interaction.steer` is `false` and 401 without a valid token (FR-6C, SEC-02).

#### Scenario: Pause an agent
- **WHEN** a token holder sends `PUT /v1/agents/a1cf/pause` with steering enabled
- **THEN** the response is 204 and an `agent.pause` event with `reason` `user` is emitted

#### Scenario: Steering disabled
- **WHEN** `interaction.steer` is `false` and a pause is requested
- **THEN** the response is 403 and the agent is not paused

### Requirement: Paused agents have tool calls denied
While an agent is paused, the system SHALL answer each of its `PreToolUse` hooks except `SubagentHandback` with `hookSpecificOutput.permissionDecision: "deny"` and `permissionDecisionReason: "Paused from Specwave. Wait for the user to resume."` (FR-6C). The `PreToolUse` of the `SubagentHandback` tool, through which a sub-agent in auto mode delivers its report, SHALL pass with an empty body or `{}` and no note, so a paused sub-agent still hands back its report (user decision 2026-12-01).

#### Scenario: Tool call while paused
- **WHEN** a paused agent sends `PreToolUse`
- **THEN** the response denies the call with the fixed reason

#### Scenario: Report hand-back passes
- **WHEN** a paused sub-agent sends `PreToolUse` for the `SubagentHandback` tool
- **THEN** the response is `{}` (no deny, no note), the agent stays paused, and its queued notes stay `queued`

#### Scenario: Other agents unaffected
- **WHEN** agent A is paused and agent B sends `PreToolUse`
- **THEN** agent B receives its normal response

### Requirement: Resume restores normal flow
After resume, the agent's hooks SHALL receive their normal responses and an `agent.resume` event with `reason` `user` SHALL be emitted (FR-6C).

#### Scenario: Resume
- **WHEN** the user resumes a paused agent and it sends `PreToolUse`
- **THEN** the response is the normal one, not a deny

### Requirement: Pause expires automatically
A pause SHALL lift by itself after `interaction.pause_max_seconds` (default 600) and emit `agent.resume` with `reason` `expired` (FR-6C; TRD §7.3). A pause shown by the log of a session reopened after a restart SHALL get exactly one `agent.resume` with `reason` `expired` unless its agent or session ends first; if a full ingest queue drops it, the expiry check SHALL retry it every second until it is recorded. It MUST NOT deny a tool call or delay a hook (FR-6C, NFR-01, NFR-05).

#### Scenario: Forgotten pause
- **WHEN** an agent has been paused for 600 seconds without a resume
- **THEN** the pause lifts, `agent.resume` with `reason` `expired` is emitted, and the next `PreToolUse` is not denied

#### Scenario: Restart resume retried after a full queue
- **WHEN** the server restarts, the log of a reopened session shows agent `a1cf` paused, and the ingest queue is full at the moment the server submits `a1cf`'s `agent.resume`
- **THEN** `a1cf`'s next `PreToolUse` is answered `{}` (not the pause deny), and once the queue has room the log gains exactly one `agent.resume` with `reason` `expired` for `a1cf` and the projection shows `a1cf` not paused

#### Scenario: Restart resume recorded once
- **WHEN** the restart resume for `a1cf` is still pending and the session is reopened from its log again, and later the queue has room
- **THEN** the log holds exactly one `agent.resume` with `reason` `expired` for `a1cf` after the restart, and a further reopen of the session records none

#### Scenario: Agent or session ends before the restart resume is recorded
- **WHEN** the restart resume for `a1cf` is still pending, or `a1cf`'s `agent.stop` or its session's `session.end` is the first hook after the restart, and that end is recorded
- **THEN** no `agent.resume` for `a1cf` follows in the log, and the projection shows `a1cf` not paused

#### Scenario: Pause again before the restart resume is recorded
- **WHEN** the restart resume for `a1cf` is still pending and a token holder sends `PUT /v1/agents/a1cf/pause`
- **THEN** the response is 204, one `agent.pause` with `reason` `user` is recorded, no `agent.resume` with `reason` `expired` is recorded for the earlier pause, and `a1cf`'s next `PreToolUse` is denied with the fixed reason

#### Scenario: Resume request before the restart resume is recorded
- **WHEN** the restart resume for `a1cf` is still pending and a token holder sends `DELETE /v1/agents/a1cf/pause`
- **THEN** the response is 204 and, once the queue has room, the log holds exactly one `agent.resume` for `a1cf` after the restart, with `reason` `expired`

### Requirement: Pause can only deny
Pause responses MUST NOT set `updatedInput`, MUST NOT return `allow`, and MUST NOT emit `continue: false` (FR-6D, SEC-12, ADR-013).

#### Scenario: Response audit
- **WHEN** any pause response is rendered in the test suite
- **THEN** it contains none of `updatedInput`, `"allow"`, or `"continue": false`

### Requirement: Pause takes precedence over note delivery
When a paused agent sends `PreToolUse` with notes queued, the system SHALL return the pause deny and leave the notes queued (FR-6C, FR-68).

#### Scenario: Note waits for resume
- **WHEN** a paused agent with a queued note sends `PreToolUse`
- **THEN** the response is the pause deny and the note remains `queued`
