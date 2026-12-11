# Spec Delta

## ADDED Requirements

### Requirement: Status reports a server older than the binary
`specwave status` SHALL report a running server whose version is older than the binary's own, naming both versions and the command that replaces it (`specwave serve`), in the text form and as an `outdated` boolean in the JSON form; `dev`, an unparseable version, or a local `git describe` build on either side is never older; it MUST NOT stop or start anything (FR-05, FR-04).

#### Scenario: Older server
- **WHEN** a 0.1.0 server runs and the user runs `specwave status` of 0.2.0
- **THEN** the output shows `version: 0.1.0`, a line that the binary is 0.2.0 and `specwave serve` replaces the server, and the command exits 0 and signals nothing

#### Scenario: JSON form
- **WHEN** the user runs `specwave status --json` in that state
- **THEN** stdout is one JSON object with `"outdated":true` and `"version":"0.1.0"`, and with a same or newer server `"outdated":false`

### Requirement: Doctor reports a server older than the binary
`specwave doctor` SHALL warn on its `server health` check, with exactly one remediation (`specwave serve`), and not fail it, when the server answers and is older than the binary's own, naming both versions; an unparseable version or a local `git describe` build on either side passes with no note (FR-05).

#### Scenario: Older server warns on server health
- **WHEN** a 0.1.0 server runs and the user runs `specwave doctor` of 0.2.0
- **THEN** the `server health` line is a warning naming 0.1.0 and 0.2.0 with the fix `specwave serve`, and the command exits 0 and changes nothing

#### Scenario: Newer or equal server
- **WHEN** the server is of the same or a newer version, or either version is `dev` or a `git describe` build such as `v0.2.0-1-g8a7bed4`
- **THEN** the `server health` check passes as before
