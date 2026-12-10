# claude-code-adapter Specification

## Purpose

Converts Claude Code hook payloads into harness-independent CrewEvents, handling version detection, unknown input, and content-capture rules at the edge of the system.

## Requirements

### Requirement: Supported events normalized
The adapter SHALL normalize each FR-10 event (`SessionStart`, `SessionEnd`, `UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `TaskCreated`, `TaskCompleted`, `PermissionRequest`, `Stop`, `Notification`) into valid CrewEvents.

#### Scenario: Recorded fixtures
- **WHEN** every recorded fixture for a supported Claude Code version is normalized
- **THEN** each yields at least one event that passes schema validation and matches its golden output

### Requirement: Event kind mapping
The adapter SHALL map `SessionStart`/`SessionEnd` to `session.start`/`session.end`, `SubagentStart`/`SubagentStop` to `agent.spawn`/`agent.stop`, `PreToolUse`/`PostToolUse`/`PostToolUseFailure` to `tool.pre`/`tool.post`/`tool.fail`, `TaskCreated`/`TaskCompleted` to `task.created`/`task.completed`, and `PermissionRequest` to `approval.request` (FR-10, ARCHITECTURE §5).

#### Scenario: Sub-agent start
- **WHEN** a `SubagentStart` payload is normalized
- **THEN** the result contains an `agent.spawn` event with the payload's agent id and type

### Requirement: Agent attribution
Events from the main session SHALL carry `agent.id` `main`; events raised inside a sub-agent SHALL carry that sub-agent's `agent_id` and `agent_type` (FR-30, ARCHITECTURE §5).

#### Scenario: Tool call inside a sub-agent
- **WHEN** a `PreToolUse` payload includes `agent_id` `a1` and `agent_type` `backend-engineer`
- **THEN** the event's `agent.id` is `a1` and `agent.type` is `backend-engineer`

#### Scenario: Tool call in the orchestrator
- **WHEN** a `PreToolUse` payload has no `agent_id`
- **THEN** the event's `agent.id` is `main`

### Requirement: Unknown input tolerated
Unknown hook events SHALL become `note` events carrying the raw payload, and unknown fields on known events SHALL be ignored for mapping but kept in the raw reference; neither MAY produce an error (FR-13).

#### Scenario: Unknown event name
- **WHEN** a payload with `hook_event_name: "FutureEvent"` is normalized
- **THEN** one `note` event is returned and no error

#### Scenario: Extra fields
- **WHEN** a known event carries fields the adapter does not recognise
- **THEN** normalization succeeds with the same mapped fields as without them

### Requirement: Malformed input
A payload that is not valid JSON SHALL yield a `note` event describing the decode error and MUST NOT panic (FR-13, NFR-05).

#### Scenario: Truncated body
- **WHEN** the adapter receives `{"hook_event_name":`
- **THEN** it returns a single `note` event describing the decode error

### Requirement: Harness version detection
On `SessionStart` the adapter SHALL record the Claude Code version as `harness_version` and SHALL emit a `note` flagged as a version warning when it is below 2.1.307 (FR-14).

#### Scenario: Old harness
- **WHEN** a `SessionStart` reports version 2.1.300
- **THEN** a version-warning note naming minimum 2.1.307 is emitted

### Requirement: Content capture off
When `store.capture_content` is false, prompt text, tool input, tool output, and message bodies SHALL be replaced by a keyed hash (HMAC-SHA-256 with a per-store key; no hash without a key) and byte length before the event leaves the adapter (TRD §7.3 `store.capture_content`, ARCHITECTURE §9).

#### Scenario: Capture disabled
- **WHEN** capture is off, a hash key is configured, and a `PreToolUse` for the Agent tool with a prompt is normalized
- **THEN** the event contains the prompt's hash and length and no prompt text

### Requirement: Harness field isolation
Claude Code field names SHALL appear only in `internal/adapter/`; no other package MAY reference them (TRD §9).

#### Scenario: Isolation check
- **WHEN** the architecture test scans packages outside `internal/adapter/`
- **THEN** it finds no Claude Code payload field names such as `hook_event_name` or `tool_use_id`

### Requirement: Response rendering stays inside the hook contract
Until `add-approval-broker` implements it, the adapter's decision rendering SHALL return an empty body. The adapter MUST NOT render `updatedInput`, MUST NOT render `continue: false`, and MUST NOT render a permission `allow` unless handed a human decision from the token-gated API (NFR-05, SEC-07, FR-6D).

#### Scenario: Stubbed decision
- **WHEN** the adapter is asked to render a decision before the broker change lands
- **THEN** it returns an empty body and no error

#### Scenario: Forbidden fields absent
- **WHEN** every response the adapter can render is inspected
- **THEN** none contains `updatedInput` or `"continue": false`, and none contains `"behavior":"allow"` without a human decision input

### Requirement: Orchestrator transcript named on each turn
The `note` events the adapter makes for `main` from `UserPromptSubmit` and `Stop` SHALL carry the payload's `transcript_path` when it passes the session-transcript shape check (clean, absolute, `.jsonl`), and SHALL leave it out otherwise, with no `transcript_rejected` flag. The adapter MUST NOT change the hook response or any other payload key of those notes (FR-10, FR-50, NFR-05).

#### Scenario: Prompt names the transcript
- **WHEN** the recorded `UserPromptSubmit` fixture is normalized
- **THEN** its `note` of type `user_prompt` has `agent.id` `main` and the fixture's `transcript_path`

#### Scenario: Turn end names the transcript
- **WHEN** the recorded `Stop` fixture is normalized
- **THEN** its `note` of type `turn_end` carries the fixture's `transcript_path`

#### Scenario: Unusable path dropped
- **WHEN** a `Stop` payload has `transcript_path` `projects/x.jsonl` (relative) or `/tmp/x.txt`
- **THEN** the `turn_end` note has no `transcript_path` and no `transcript_rejected`

#### Scenario: Response unchanged
- **WHEN** a `UserPromptSubmit` or `Stop` payload is posted to the hook endpoint
- **THEN** the response is the same `200` body as before this change, and never contains `continue`, `updatedInput`, or a permission decision

### Requirement: File target of file-writing tool calls
For `PreToolUse`, `PostToolUse`, and `PostToolUseFailure` of `Edit`, `Write`, `MultiEdit`, and `NotebookEdit`, the adapter SHALL write the target path as payload key `file`. `file` is a content key: masked by redaction, replaced by `file_hash` and `file_len` with capture off, and absent when the input names no path. Other tools SHALL carry no `file`. The hook response MUST NOT change (FR-30, SEC-06, TRD §9).

#### Scenario: Edit names its file
- **WHEN** a `PostToolUse` for `Edit` with `tool_input.file_path` `/r/src/app.ts` is normalized with capture on
- **THEN** the `tool.post` event's payload has `file` `/r/src/app.ts`

#### Scenario: Notebook edit
- **WHEN** a `PreToolUse` for `NotebookEdit` with `tool_input.notebook_path` `/r/nb.ipynb` is normalized with capture on
- **THEN** the `tool.pre` event's payload has `file` `/r/nb.ipynb`

#### Scenario: Capture off
- **WHEN** capture is off, a hash key is configured, and a `PostToolUse` for `Write` is normalized
- **THEN** the payload has `file_hash` and `file_len` and no `file`

#### Scenario: Other tools
- **WHEN** a `PostToolUse` for `Read` or `Bash` is normalized
- **THEN** its payload has no `file`, `file_hash`, or `file_len`

#### Scenario: Hook response unchanged
- **WHEN** a `PostToolUse` for `Write` is posted to `POST /v1/hooks/claude-code`
- **THEN** the response is `200` with `{}` or an empty body, as for any other tool hook, and MUST NOT contain `updatedInput`, `continue`, or a permission decision
