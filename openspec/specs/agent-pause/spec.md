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
A pause SHALL lift by itself after `interaction.pause_max_seconds` (default 600) and emit `agent.resume` with `reason` `expired` (FR-6C; TRD §7.3).

#### Scenario: Forgotten pause
- **WHEN** an agent has been paused for 600 seconds without a resume
- **THEN** the pause lifts, `agent.resume` with `reason` `expired` is emitted, and the next `PreToolUse` is not denied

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
