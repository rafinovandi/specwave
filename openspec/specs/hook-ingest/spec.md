# hook-ingest Specification

## Purpose

Receive harness hook payloads over HTTP without ever blocking or altering the agent session, and process them in order into the event log and projection.

## Requirements

### Requirement: Always-2xx hook response
`POST /v1/hooks/{harness}` SHALL answer every well-formed HTTP request that passes the request guard and comes from a loopback peer with status 200 and a body that is either empty or a single JSON object (NFR-05). The only non-2xx answers are `403 {"error":"forbidden"}` for a foreign `Host` or `Origin` (the request guard, SEC-03) and for a non-loopback peer (SEC-04); real hook traffic has neither.

#### Scenario: Observational event
- **WHEN** a valid `PostToolUse` payload is posted
- **THEN** the response is 200 with body `{}`

#### Scenario: Malformed JSON
- **WHEN** the body is not valid JSON
- **THEN** the response is 200 with body `{}` and a `note` event of type `decode_error` records the parse error

#### Scenario: Unknown harness
- **WHEN** a payload is posted to `/v1/hooks/unknown-harness`
- **THEN** the response is 200 with body `{}` and a `note` event of type `unknown_harness` is recorded

#### Scenario: Internal failure
- **WHEN** the adapter or pipeline panics while handling a payload
- **THEN** the response is still 200 with body `{}` (an empty body for `PermissionRequest`, so the terminal prompt appears, SEC-07) and a `note` event of type `pipeline_error` names the stage

#### Scenario: Hook without a token
- **WHEN** a hook is posted with `Host: 127.0.0.1:<port>`, no `Origin`, and no `Authorization` header, as Claude Code sends it
- **THEN** the response is 200 with body `{}`

#### Scenario: Foreign Host or Origin
- **WHEN** a hook is posted with `Host: evil.example:<port>`, or with an `Origin` that is not the server's own
- **THEN** the response is 403 with body `{"error":"forbidden"}` and no event is recorded

### Requirement: Loopback-only hook endpoint
The hook endpoint SHALL accept requests only from loopback peer addresses, whatever address the server is bound to, and SHALL reject any other peer without processing the body (SEC-04).

#### Scenario: Non-loopback source
- **WHEN** a request arrives from a non-loopback address while `--unsafe-bind` is set
- **THEN** the response is 403 with body `{"error":"forbidden"}` and no event is recorded

### Requirement: Body size limit
The hook endpoint SHALL read at most 1 MiB of request body; a larger body SHALL be discarded and answered with 200 `{}` and a `note` event (SEC-04).

#### Scenario: Oversized body
- **WHEN** a 2 MiB payload is posted
- **THEN** the response is 200 `{}` and a `note` event of type `hook_oversize` records the limit, without the body

#### Scenario: Exactly 1 MiB
- **WHEN** a payload of exactly 1 MiB is posted
- **THEN** the response is 200 `{}` and its event is in the session log

### Requirement: Acknowledgement latency
Observational hooks SHALL be acknowledged in under 20 ms at p99 on localhost at a sustained 200 events/s (FR-12, NFR-01).

#### Scenario: Load test
- **WHEN** 200 events/s are posted for 60 s across 20 simulated agents, with secret-bearing 1 MiB payloads in the mix
- **THEN** p99 response latency is below 20 ms, no response is non-2xx, and every accepted event is in the log

### Requirement: Ordered processing per session
Events of one session SHALL be appended and projected in the order they were accepted, with event ids increasing in log order, and every accepted event SHALL reach the event log (FR-11). The hook response is written before the event is appended (ARCHITECTURE §6, ADR-041).

#### Scenario: Ordering
- **WHEN** events E1, E2, E3 for session S are posted sequentially
- **THEN** S's log and projection reflect E1, E2, E3 in that order, with increasing ids

#### Scenario: Crash after append
- **WHEN** the process is killed with SIGKILL after an acknowledged event's line is in the log, and restarted
- **THEN** the event is present after recovery, and new events of that session get larger ids (FR-11, NFR-06)

### Requirement: Cold start and recovery
A session SHALL be created by whichever event arrives first for it; nothing SHALL assume that `session.start` comes first. On creation the session's existing log SHALL be folded into the projection before new events, and at server start the most recently active session SHALL be recovered into memory (ARCHITECTURE §6 "Recovery at start", §9).

#### Scenario: First event is a tool call
- **WHEN** the first event of a session is a `PreToolUse` payload
- **THEN** the session exists in the projection with that agent `running`

#### Scenario: Restart mid-session
- **WHEN** the server restarts and a session's next hook arrives
- **THEN** the projection holds that session's earlier agents as well as the new event

### Requirement: Event store configuration
`serve` SHALL open the event store at `store.dir` resolved against the project directory, with `store.keep` controlling the retention prune, while runtime files stay in `./.specwave/run/` (TRD §7.3, ARCHITECTURE §9). An unusable store SHALL leave the server running in memory (ARCHITECTURE §15).

#### Scenario: Custom store directory
- **WHEN** `SPECWAVE_STORE_DIR` names another directory and a hook is posted
- **THEN** the event is written to `<store.dir>/sessions/<session_id>/events.jsonl` and nothing to `./.specwave/sessions/`

### Requirement: Content-hash key
`serve` SHALL keep one 32-byte random HMAC key per project in `.specwave/run/hash_key` (mode `0600`), create it on first start, keep it across restarts and `stop`, pass it to the adapters and the redactor, and never log, print, or export it. A key file that is not private SHALL be refused: a symlink, foreign-owned, or hard-linked file stops `serve`, and a group- or other-readable file leaves the server writing no hashes at all (ARCHITECTURE §9, SEC-05).

#### Scenario: Key kept across restarts
- **WHEN** the server is started, stopped, and started again
- **THEN** `.specwave/run/hash_key` exists with mode `0600`, holds the same key after each step, and `server.log` does not contain it

#### Scenario: Unsafe key file
- **WHEN** `.specwave/run/hash_key` is readable by group or others
- **THEN** it is not read or written, and no event carries a `*_hash` field

#### Scenario: Symlinked key file
- **WHEN** `.specwave/run/hash_key` is a symlink
- **THEN** `serve` refuses to start, as for the other runtime files, and the symlink target is not touched

### Requirement: Harness version from the forwarder
The `specwave hook` forwarder SHALL send the harness version found in its environment (`AI_AGENT` for Claude Code) as the `X-Specwave-Harness-Version` header, only when it is digits and dots of at most 64 bytes, and the hook handler SHALL pass it to the adapter as the harness version (FR-14, ADR-033).

#### Scenario: Old Claude Code
- **WHEN** a `SessionStart` payload is forwarded with `AI_AGENT=claude-code_2-1-300_harness`
- **THEN** the logged `session.start` has `harness_version` `2.1.300` and a `note` of type `version_warning` follows it

#### Scenario: HTTP hook
- **WHEN** a hook arrives without the header
- **THEN** its events have no `harness_version` and no warning is recorded

### Requirement: Content only after masking
With `store.capture_content: true`, content SHALL reach the log and the hub only after the redaction stage (`redact.Redactor.Event`, ADR-038) has masked it; the stage is always built in, and if a build or test ever runs without one, the adapters SHALL run with capture off (SEC-06, user decision 2026-11-28).

#### Scenario: No redactor
- **WHEN** capture is on, no redaction stage is present (test option only), and a `UserPromptSubmit` is posted
- **THEN** the log holds the prompt's hash and length only, not its text

#### Scenario: Redactor wired
- **WHEN** capture is on and a redaction stage is wired
- **THEN** every event is passed through it before append and publish, and the log holds the masked text

### Requirement: Events fit the log
An event whose line would exceed the store's 2 MiB limit SHALL have its largest payload values replaced by `<key>_truncated: true` before append, so the store never refuses it (ARCHITECTURE §9).

#### Scenario: Escaped content
- **WHEN** an event's payload holds a value that encodes to 3 MiB
- **THEN** the event is in the log with that value replaced by `<key>_truncated: true`

### Requirement: Drop instead of slowing the agent
When the ingest queue is full, the endpoint SHALL drop the event, increment a drop counter, record a `note` event carrying the counter in the dropped event's session at most once per second, and still answer 200 without waiting (NFR-05, FR-12).

#### Scenario: Queue full
- **WHEN** the ingest queue is at capacity and a new payload is posted
- **THEN** the response is 200 `{}` immediately, the drop counter increases by one, and a `note` of type `queue_full` with `dropped` and `dropped_total` is recorded

### Requirement: Fail open when the server is absent
Hook configuration SHALL be such that an unreachable Specwave server leaves the agent session unaffected (FR-06).

#### Scenario: Server killed mid-session
- **WHEN** the server is stopped while an agent session continues
- **THEN** the agent proceeds and shows no hook error output

### Requirement: Response contribution seam
The endpoint SHALL let registered responders contribute a JSON object for a given hook; when none contributes, the body SHALL be `{}`, or empty for `PermissionRequest` (seam for FR-60, FR-68, FR-6C; ARCHITECTURE §8).

#### Scenario: No responder
- **WHEN** no responder contributes for a `PreToolUse` hook
- **THEN** the body is `{}`

#### Scenario: Permission request without a decision
- **WHEN** no responder contributes for a `PermissionRequest` hook
- **THEN** the response is 200 with an empty body, so the terminal prompt appears

### Requirement: Ingest never decides for the agent
The hook endpoint and every responder registered on it MUST NOT set `updatedInput`, MUST NOT emit `continue: false`, and MUST NOT return a permission `allow` that did not come from a token-authenticated human decision (NFR-05, SEC-07, SEC-12, FR-6D).

#### Scenario: Observational hook
- **WHEN** any recorded hook payload is posted and no responder contributes
- **THEN** the body is `{}` (empty for `PermissionRequest`) and contains none of `updatedInput`, `"continue"`, `updatedPermissions`, or `"behavior":"allow"`

#### Scenario: Responder output is checked
- **WHEN** a registered responder returns a body that is not a hook-contract shape for the event, such as one containing `updatedInput`, `"continue": false`, `permissionDecision: "allow"`, or non-JSON text
- **THEN** the endpoint discards that body, answers `{}` (empty for `PermissionRequest`), and records a `note` event of type `response_rejected`
