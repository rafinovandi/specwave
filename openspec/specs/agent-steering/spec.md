# agent-steering Specification

## Purpose

Lets the token holder send a typed note to one running agent and have it delivered verbatim through a documented hook response, without Specwave ever composing instructions, changing tool input, or granting permissions.

## Requirements

### Requirement: Steering is behind a flag
Steering endpoints SHALL be disabled unless `interaction.steer` is `true` (default `false`). When disabled, note endpoints MUST return 403 and hook responses MUST NOT carry steering content (TRD §5.8, R7).

#### Scenario: Flag off
- **WHEN** `interaction.steer` is `false` and a token holder posts a note
- **THEN** the endpoint returns 403 and nothing is queued

### Requirement: Queue a note through the token-gated API
The system SHALL accept `POST /v1/agents/{id}/notes` with `{"text":"…"}` of 1 to 2,000 characters and an optional session selector `?session=<session_id>`, require the session token, return 201 with a `note_id`, and append a `steer.queued` event (FR-67).

#### Scenario: Note queued
- **WHEN** a token holder posts "Use the scratch database, not staging." for a running agent
- **THEN** the response is 201 with a `note_id` and a `steer.queued` event is published

#### Scenario: Missing token
- **WHEN** a note is posted without a valid token
- **THEN** the response is 401 and nothing is queued

#### Scenario: Agent already ended
- **WHEN** a note is posted for an agent whose status is `done` or `failed`
- **THEN** the response is 409

#### Scenario: Text too long
- **WHEN** the note text exceeds 2,000 characters
- **THEN** the response is 400 and nothing is queued

### Requirement: One target session
A note SHALL be queued for one session. With a selector it SHALL be queued only when the agent is live in the selected session, whatever other sessions hold the same agent id. Without a selector, an agent id that is, or may be, live in more than one session is ambiguous and nothing is queued (ARCHITECTURE §7.5, §11).

#### Scenario: Session selected
- **WHEN** a note is posted with `?session=<id>` for `main` while `main` is live in that session and in another session that never ended
- **THEN** the response is 201, the note is queued for the selected session only, and only that session's next tool hook carries it

#### Scenario: Ambiguous without a session
- **WHEN** a note is posted without a selector for `main` while `main` is live in two sessions
- **THEN** the response is 409 `agent_ambiguous` and nothing is queued

#### Scenario: Agent not in the selected session
- **WHEN** a note is posted with `?session=<id>` for an agent that is not live in that session
- **THEN** the response is 409 `agent_not_running` and nothing is queued

### Requirement: Note refusals
The notes endpoint SHALL answer 400 `invalid_note` for a bad body, text, or selector, 403 `steering_disabled` while steering is off, 409 `agent_not_running` for an unknown agent or one that is not running, 409 `agent_ambiguous` as above, 409 `queue_full` when 20 notes are already queued for the agent, and 503 `busy` when the target cannot be looked up in time, its session is being reopened, or `steer.queued` cannot be recorded. Nothing is queued on any refusal (ARCHITECTURE §8 Steering).

#### Scenario: Unknown agent
- **WHEN** a note is posted for an agent id that no session holds
- **THEN** the response is 409 `agent_not_running` and nothing is queued

#### Scenario: Queue full
- **WHEN** a note is posted for an agent that already has 20 queued notes
- **THEN** the response is 409 `queue_full` and nothing is queued

#### Scenario: Target cannot be looked up
- **WHEN** the session holding the agent does not answer within the lookup time, or is not in memory and is being reopened
- **THEN** the response is 503 `busy` and nothing is queued

### Requirement: Notes come only from the API
Notes SHALL be created only by the token-gated notes endpoint. No hook payload, agent output, tool result, or file MAY enqueue, compose, or rewrite a note (SEC-11).

#### Scenario: Forged hook cannot steer
- **WHEN** a local process posts a hook payload containing text shaped like a note
- **THEN** no note is queued and the hook gets its normal response

### Requirement: Withdraw a queued note
The system SHALL accept `DELETE /v1/agents/{id}/notes/{note_id}` with the token, returning 204 and emitting `steer.withdrawn` if the note is still queued, 409 `not_queued` if it was already delivered, expired, or withdrawn, or is unknown, 403 while steering is off, and 503 `busy` when `steer.withdrawn` cannot be recorded, in which case the note stays queued (FR-6A; ARCHITECTURE §8 Steering).

#### Scenario: Withdraw in time
- **WHEN** the user withdraws a note before the agent's next hook
- **THEN** the response is 204 and the note is never delivered

### Requirement: Deliver at the next tool hook
On the target agent's next `PreToolUse` or `PostToolUse` hook, the system SHALL return the oldest queued note as `hookSpecificOutput.additionalContext`, one note per response, and emit `steer.delivered` with `via` `tool.pre` or `tool.post`. The lookup MUST keep the hook within NFR-01 (FR-68).

#### Scenario: Delivered on next tool call
- **WHEN** an agent with one queued note makes a tool call
- **THEN** the `PreToolUse` response carries the note in `additionalContext` and `steer.delivered` is emitted

#### Scenario: Two notes queued
- **WHEN** two notes are queued and the agent makes one tool call
- **THEN** only the older note is delivered and the newer waits for the next hook

#### Scenario: Nothing queued
- **WHEN** an agent with no queued note makes a tool call
- **THEN** the hook response is `{}`

### Requirement: Fixed envelope, verbatim text
Delivered text SHALL be the line `Note from the user, sent through Specwave:` followed by a newline and the note exactly as typed. The system MUST NOT add, remove, or rewrite any other text (FR-6B, SEC-11).

#### Scenario: Envelope applied
- **WHEN** the note "Use the scratch database." is delivered
- **THEN** the delivered string is `Note from the user, sent through Specwave:\nUse the scratch database.`

### Requirement: One block at SubagentStop
When an agent reaches `SubagentStop` with notes still queued, the system SHALL respond with top-level `decision: "block"` and the enveloped oldest note as `reason`, at most once per agent (FR-69).

#### Scenario: Note before finishing
- **WHEN** a sub-agent with a queued note sends `SubagentStop` for the first time
- **THEN** the response is `decision: "block"` with the note as `reason` and `steer.delivered` has `via` `agent.stop`

#### Scenario: Second stop is never blocked
- **WHEN** the same agent sends `SubagentStop` again with notes still queued
- **THEN** the response is `{}` and the agent finishes

### Requirement: Undelivered notes expire
When an agent ends, every note still queued for it SHALL be marked expired with a `steer.expired` event (FR-6A).

#### Scenario: Agent finished first
- **WHEN** an agent's final `SubagentStop` is answered while a note is still queued
- **THEN** a `steer.expired` event is emitted for that note

### Requirement: Steering never grants or alters
Steering responses MUST NOT set `updatedInput`, MUST NOT return a permission `allow`, and MUST NOT emit `continue: false` (FR-6D, SEC-12, ADR-013).

#### Scenario: Response audit
- **WHEN** any steering response is rendered in the test suite
- **THEN** it contains none of `updatedInput`, `"allow"`, or `"continue": false`

### Requirement: Delivery target follows the spike outcome
The system SHALL deliver a note directly to the target sub-agent's hooks when `spike-hook-response-scope` confirmed that `additionalContext` reaches that sub-agent. Otherwise it SHALL deliver at the orchestrator's next tool hook, prefixed with the target agent's type and id, so the orchestrator relays it (TRD R7, ADR-012).

#### Scenario: Relay mode
- **WHEN** relay mode is active and a note is queued for sub-agent `backend-engineer#a1cf`
- **THEN** the note is delivered in the orchestrator's next tool hook response and names `backend-engineer#a1cf` as the target
