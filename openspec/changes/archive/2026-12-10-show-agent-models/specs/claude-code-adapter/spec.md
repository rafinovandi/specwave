## ADDED Requirements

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
