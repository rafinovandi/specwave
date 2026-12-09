## MODIFIED Requirements

### Requirement: Event coverage
The plugin SHALL register exactly one hook for every event listed in FR-10, plus one start command on `UserPromptSubmit` (FR-04). `SessionStart` and `SessionEnd` SHALL be command hooks through the `specwave hook` forwarder (ADR-028). Every other FR-10 event SHALL be an HTTP hook to `http://127.0.0.1:4777/v1/hooks/claude-code`, with a 2 s timeout, 150 s for `PermissionRequest` (FR-10, FR-12, R1). No HTTP hook SHALL be registered on `SessionStart`, `Setup`, or `SessionEnd`.

#### Scenario: Hook table
- **WHEN** `hooks/hooks.json` is parsed
- **THEN** each FR-10 event other than `UserPromptSubmit` has exactly one handler
- **AND** `UserPromptSubmit` has exactly two handlers: one HTTP hook to the specwave URL with timeout 2, and one `async` command hook that starts the server
- **AND** `SessionStart` is one `async` command hook with no timeout
- **AND** `SessionEnd` is one command hook with timeout 3
- **AND** every other event has one HTTP hook to the specwave URL, with timeout 150 for `PermissionRequest` and timeout 2 for the rest

### Requirement: Fail-open launcher
The launcher SHALL exit 0 with a single line on stderr whenever it cannot provide a working binary, so a missing or broken binary never blocks a session (FR-06, NFR-05). For the `hook` subcommand it SHALL NOT download anything and SHALL print nothing unless `SPECWAVE_DEBUG=1`. It SHALL pass stdin to the binary unread.

#### Scenario: Offline with no cached binary
- **WHEN** no binary is cached, none is on `PATH`, and the network is unavailable
- **THEN** the launcher exits 0, prints one stderr line, and the Claude Code session continues

#### Scenario: Forwarder without a binary
- **WHEN** `SessionEnd` runs `bin/specwave hook` and no verified binary is cached or on `PATH`
- **THEN** the launcher exits 0 at once with nothing on stdout or stderr and makes no network request
- **AND** it ends well inside the 3 s `SessionEnd` timeout

#### Scenario: Server down mid-session
- **WHEN** the server is killed during a session
- **THEN** subsequent HTTP hooks fail as non-blocking hook errors and every prompt and tool call of the agent goes ahead unchanged
- **AND** no hook blocks an action, returns a decision, or adds context
- **AND** Claude Code MAY show its own non-blocking notice for each failed HTTP hook, which the plugin cannot suppress (FR-06)
- **AND** the `SessionEnd` forwarder exits 0 without output

## ADDED Requirements

### Requirement: Server started on the first prompt
On every `UserPromptSubmit` the plugin SHALL run one background command, from `$CLAUDE_PROJECT_DIR` when it is set, that runs `bin/specwave serve --detach --quiet` with stdin closed and stdout and stderr discarded and always exits 0. This starts a server for a session whose `SessionStart` hook did not run, such as one where the plugin was installed mid-session (FR-04, FR-06, G1).

#### Scenario: Plugin installed mid-session
- **WHEN** the plugin is installed in a running session, so its `SessionStart` hook never ran, and a verified binary is available or can be downloaded
- **THEN** after the next prompt is submitted a server is listening on 4777 for the project
- **AND** HTTP hooks of later events in that session reach it

#### Scenario: Server already running
- **WHEN** the first prompt of a session is submitted and the project's server is already running
- **THEN** the command attaches to it and leaves exactly one server process (FR-04)

#### Scenario: Later prompts attach
- **WHEN** a second or later prompt is submitted in a session whose server is already running
- **THEN** the command attaches to that server, starts no other process that keeps running, and exits 0 without output

#### Scenario: Nothing reaches Claude
- **WHEN** the command runs, whether the server starts, attaches, or fails (port held by another process, no binary, offline)
- **THEN** it writes nothing to stdout or stderr, exits 0, and the prompt goes ahead without waiting for it
- **AND** it MUST NOT return a decision, `additionalContext`, or any JSON to Claude Code
