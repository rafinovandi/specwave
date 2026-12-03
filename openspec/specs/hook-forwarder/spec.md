# hook-forwarder Specification

## Purpose

Gives users a command-hook path to the Specwave server that works on any port, for setups where fixed-port HTTP hooks are not possible.

## Requirements

### Requirement: Forward a hook payload to the running server
`specwave hook` SHALL read one hook payload from stdin, read the server port from `.specwave/run/server.json`, POST the payload unchanged to `http://127.0.0.1:<port>/v1/hooks/<harness>`, and write the response body to stdout unchanged (TRD §7.1, R1).

#### Scenario: Server on a custom port
- **WHEN** the server runs on port 5900 and a `PreToolUse` payload is piped into `specwave hook`
- **THEN** the server receives the payload and the forwarder prints the server's response body and exits 0

#### Scenario: Steering response is passed through
- **WHEN** the server answers with an `additionalContext` object
- **THEN** stdout contains exactly that JSON object

### Requirement: Forwarder fails open
When the runtime file is missing or unreadable, the server does not answer, the request times out, or the response is not empty and not a JSON object, the forwarder SHALL print nothing to stdout and exit 0 (FR-06, NFR-05).

#### Scenario: No server running
- **WHEN** `specwave hook` runs with no server and no runtime file
- **THEN** stdout is empty and the exit code is 0

#### Scenario: Non-JSON response
- **WHEN** the server responds with a non-empty body that is not a JSON object
- **THEN** stdout is empty and the exit code is 0

### Requirement: Forwarder timeouts follow the hook kind
The forwarder SHALL use a 2 second timeout for observational events and `approval.hold_seconds` plus 5 seconds for `PermissionRequest` payloads. Both budgets MUST end before the harness timeouts registered for the command hooks (3 s and 160 s), so the harness never kills a forwarder that would exit 0 (FR-60, NFR-01, NFR-05).

#### Scenario: Held permission request
- **WHEN** a `PermissionRequest` payload is forwarded and the user decides after 60 seconds
- **THEN** the forwarder waits and prints the decision object

#### Scenario: Observational timeout
- **WHEN** the server takes longer than 2 seconds to answer a `PostToolUse` payload
- **THEN** the forwarder stops waiting, prints nothing, and exits 0

#### Scenario: Longest hold still inside the harness timeout
- **WHEN** `approval.hold_seconds` is at its maximum of 140 and the server holds the request for the full window
- **THEN** the forwarder gives up after 145 seconds, prints nothing, and exits 0 before the 160 second harness timeout

#### Scenario: Configured hold
- **WHEN** the project's configuration sets `approval.hold_seconds` to 130 and the server holds a `PermissionRequest` past the window
- **THEN** the forwarder gives up after 135 seconds, prints nothing, and exits 0; with an unreadable or invalid configuration it uses the default 120 and gives up after 125 seconds, silently

### Requirement: Forwarder drops forbidden response shapes
The forwarder MUST NOT pass through a response that contains top-level `continue: false`, or `updatedInput` or `updatedPermissions` inside `hookSpecificOutput` or its `decision`; it SHALL print nothing and exit 0 instead (FR-6D, SEC-12, ADR-013).

#### Scenario: Server returns updatedInput
- **WHEN** the server response contains `hookSpecificOutput.updatedInput`
- **THEN** the forwarder prints nothing and exits 0

#### Scenario: Server returns continue false
- **WHEN** the server response contains `"continue": false`
- **THEN** the forwarder prints nothing and exits 0

### Requirement: Forwarder passes only contract response shapes
The forwarder SHALL print a JSON object only when it is a contract shape for the payload's `hook_event_name`: `{}` for any event; `additionalContext` on `PreToolUse`/`PostToolUse`; `permissionDecision: "deny"` with a reason on `PreToolUse`; `decision: "block"` with `reason` on `SubagentStop`/`Stop`; `decision.behavior` `allow` or `deny` on `PermissionRequest`. Any other object MUST print nothing and exit 0 (FR-6D, SEC-12, ADR-012).

#### Scenario: permissionDecision allow on PreToolUse
- **WHEN** the server answers a `PreToolUse` payload with `permissionDecision: "allow"`
- **THEN** the forwarder prints nothing and exits 0

#### Scenario: decision.behavior on PostToolUse
- **WHEN** the server answers a `PostToolUse` payload with a `hookSpecificOutput.decision` object carrying `behavior`
- **THEN** the forwarder prints nothing and exits 0

### Requirement: Forwarder only talks to loopback
The forwarder MUST only connect to `127.0.0.1` and MUST ignore any host value found in the runtime file (SEC-01, SEC-04).

#### Scenario: Tampered runtime file
- **WHEN** `server.json` contains a non-loopback host
- **THEN** the forwarder still connects only to `127.0.0.1` on the recorded port

### Requirement: Payload size limit
The forwarder SHALL read at most 1 MiB from stdin and SHALL forward nothing when the payload is larger (SEC-04).

#### Scenario: Oversized payload
- **WHEN** 2 MiB is piped into `specwave hook`
- **THEN** nothing is sent, stdout is empty, and the exit code is 0
