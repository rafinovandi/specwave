# approval-broker Specification

## Purpose

Lets a person approve or deny a coding agent's permission request from the Specwave dashboard, while guaranteeing Specwave never decides on its own and always falls back to the terminal prompt.

## Requirements

### Requirement: Hold permission requests while a viewer is connected
The system SHALL hold a `PermissionRequest` hook response open while at least one dashboard client is connected to the live stream, for at most `approval.hold_seconds` (default 120) (FR-60).

#### Scenario: Request held with a viewer
- **WHEN** a `PermissionRequest` hook arrives and one dashboard client is connected
- **THEN** the hook connection stays open and an `approval.request` event is published to the stream

#### Scenario: Hold window bounded below hook timeout
- **WHEN** `approval.hold_seconds` is 120 and the registered hook timeout is 150 s
- **THEN** the broker responds no later than 120 s after the request arrived

### Requirement: Fall back immediately when nobody is watching
The system SHALL respond to a `PermissionRequest` with HTTP 200 and an empty body without holding it when no dashboard client is connected (FR-61).

#### Scenario: Browser closed
- **WHEN** a `PermissionRequest` arrives and zero dashboard clients are connected
- **THEN** the response is 200 with an empty body within NFR-01 latency and the terminal prompt appears

### Requirement: Broker never decides by itself
The system MUST NOT produce an `allow` or `deny` outcome unless a token-authenticated human decision was received. Timeout, server shutdown, the last viewer disconnecting, and any internal error SHALL each produce HTTP 200 with an empty body (FR-62, SEC-07, NFR-05).

#### Scenario: Hold window expires
- **WHEN** a held request receives no decision within the hold window
- **THEN** the response is 200 with an empty body and an `approval.decision` event records outcome `expired`

#### Scenario: Last viewer disconnects
- **WHEN** a request is held and the only connected dashboard client disconnects
- **THEN** the held request is released with 200 and an empty body

#### Scenario: Server shuts down mid-hold
- **WHEN** the server receives a shutdown signal while requests are held
- **THEN** every held request is released with 200 and an empty body before the process exits

#### Scenario: Internal error
- **WHEN** rendering or recording a decision fails
- **THEN** the hook response is 200 with an empty body, never an allow or deny

### Requirement: Decision endpoint
The system SHALL accept `POST /v1/approvals/{id}/decision` with body `{"outcome":"allow"}` or `{"outcome":"deny","message":"…"}` and require the session bearer token (FR-64, FR-65).

#### Scenario: Valid decision
- **WHEN** a token-holding client posts `{"outcome":"allow"}` for a held request
- **THEN** the endpoint returns 200 and the held hook is answered with the allow decision

#### Scenario: Missing token
- **WHEN** a decision is posted without a valid token
- **THEN** the endpoint returns 401 and the held request is unchanged

#### Scenario: Unknown request
- **WHEN** a decision is posted for an id that was never seen
- **THEN** the endpoint returns 404

#### Scenario: Already resolved
- **WHEN** a decision is posted for a request that was already decided or expired
- **THEN** the endpoint returns 409

### Requirement: Decision response shape
The system SHALL answer a decided request with `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`, or `behavior` `"deny"` with the user's `message`. `decision` MUST be a JSON object, never a string (FR-65; ARCHITECTURE §7.4).

#### Scenario: Deny with reason
- **WHEN** the user denies with message "Use the scratch database instead."
- **THEN** the hook response body is `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"deny","message":"Use the scratch database instead."}}}`

### Requirement: Approval events are recorded
The system SHALL append an `approval.request` event when a request arrives and an `approval.decision` event when it resolves, including request id, tool, command or arguments, requesting agent, outcome (`allow`, `deny`, `expired`, `released`), who decided, and time to decide (FR-64).

#### Scenario: Audit trail after approval
- **WHEN** a request is approved after 8 seconds
- **THEN** the event log contains an `approval.decision` with outcome `allow`, `by` the dashboard user, and a duration of about 8000 ms

### Requirement: Requesting agent shows blocked
The projection SHALL set the requesting agent's status to `blocked` while its request is pending and restore the prior status when it resolves (FR-34).

#### Scenario: Blocked then running
- **WHEN** a sub-agent's request is held and then approved
- **THEN** the agent status is `blocked` during the hold and `running` after the decision

### Requirement: Settings-level rules are never overridden
The system MUST NOT attempt to bypass harness settings: it only answers the `PermissionRequest` hook and relies on the harness giving settings-level `deny` precedence over a hook `allow` (SEC-07).

#### Scenario: Settings deny wins
- **WHEN** a settings `deny` rule matches a tool call that the user approves in the dashboard
- **THEN** the harness still denies the call and Specwave records the decision without retrying or altering input

### Requirement: Approval responses never alter the call
Approval responses MUST NOT set `updatedInput`, MUST NOT emit `continue: false`, and MUST NOT carry any field other than `hookSpecificOutput.hookEventName` and `hookSpecificOutput.decision` (SEC-07, FR-6D; ARCHITECTURE §7.4).

#### Scenario: Response audit
- **WHEN** every approval response produced by the test suite is inspected
- **THEN** none contains `updatedInput` or `"continue": false`, and every non-empty body contains only `hookSpecificOutput` with `hookEventName` and `decision`
