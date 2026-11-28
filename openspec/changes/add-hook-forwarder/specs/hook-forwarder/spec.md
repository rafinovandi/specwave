# Spec Delta

## Purpose

Gives users a command-hook path to the Specwave server that works on any port, for setups where fixed-port HTTP hooks are not possible.

## ADDED Requirements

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
The forwarder SHALL use a 2 second timeout for observational events and a timeout longer than `approval.hold_seconds` for `PermissionRequest` payloads (FR-60, NFR-01).

#### Scenario: Held permission request
- **WHEN** a `PermissionRequest` payload is forwarded and the user decides after 60 seconds
- **THEN** the forwarder waits and prints the decision object

#### Scenario: Observational timeout
- **WHEN** the server takes longer than 2 seconds to answer a `PostToolUse` payload
- **THEN** the forwarder stops waiting, prints nothing, and exits 0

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
