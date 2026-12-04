## MODIFIED Requirements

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
