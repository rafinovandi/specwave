# plugin-packaging Specification

## Purpose

Defines how specwave installs as a Claude Code plugin, which hooks it registers, and how its launcher locates a verified binary while never blocking an agent session.

## Requirements

### Requirement: Marketplace install
The repository SHALL be installable with `/plugin marketplace add santekno/specwave` followed by `/plugin install specwave@specwave`, yielding registered hooks and a `/specwave` skill (FR-01).

#### Scenario: Clean install
- **WHEN** a user on a clean machine runs the two install commands in Claude Code
- **THEN** the plugin is listed as installed, its hooks are active, and `/specwave` is available

### Requirement: Hooks declared in the plugin
All hooks SHALL be declared in the plugin's own `hooks/hooks.json`, not on the marketplace entry (FR-01, ARCHITECTURE §10).

#### Scenario: Marketplace entry has no hooks
- **WHEN** `.claude-plugin/marketplace.json` is inspected
- **THEN** it declares no hooks and `hooks/hooks.json` declares all of them

### Requirement: Event coverage
The plugin SHALL register exactly one hook for every event listed in FR-10, plus one start command on `UserPromptSubmit` (FR-04). `SessionStart` and `SessionEnd` SHALL be command hooks through the `specwave hook` forwarder (ADR-028). Every other FR-10 event SHALL be an HTTP hook to `http://127.0.0.1:4777/v1/hooks/claude-code`, with a 2 s timeout, 150 s for `PermissionRequest` (FR-10, FR-12, R1). No HTTP hook SHALL be registered on `SessionStart`, `Setup`, or `SessionEnd`.

#### Scenario: Hook table
- **WHEN** `hooks/hooks.json` is parsed
- **THEN** each FR-10 event other than `UserPromptSubmit` has exactly one handler
- **AND** `UserPromptSubmit` has exactly two handlers: one HTTP hook to the specwave URL with timeout 2, and one `async` command hook that starts the server
- **AND** `SessionStart` is one `async` command hook with no timeout
- **AND** `SessionEnd` is one command hook with timeout 3
- **AND** every other event has one HTTP hook to the specwave URL, with timeout 150 for `PermissionRequest` and timeout 2 for the rest

### Requirement: Server started and session forwarded on session start
On `SessionStart` the plugin SHALL run one background command that first runs `bin/specwave serve --detach --quiet` with stdin closed, then runs `bin/specwave hook` with the hook payload on stdin. That way the server is up before the event is forwarded, even though handlers of one event run in parallel (FR-04, G1, ADR-028). The `SessionStart` and `SessionEnd` commands SHALL run from `$CLAUDE_PROJECT_DIR` when it is set, so the forwarder finds the project's `.specwave/run/server.json`.

#### Scenario: First session
- **WHEN** a Claude Code session starts with no server running and a verified binary available
- **THEN** a server is listening on 4777 after the `SessionStart` command and the forwarder posts the `SessionStart` payload to it
- **AND** the session proceeds without waiting for the command

#### Scenario: Session started below the project root
- **WHEN** the session's working directory is a subdirectory and `CLAUDE_PROJECT_DIR` names the project root
- **THEN** `serve` and `hook` both run from the project root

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

### Requirement: Verified download
When the launcher downloads a binary it SHALL verify its SHA-256 against the checksum pinned for the plugin version and MUST refuse to execute a binary that does not match (ARCHITECTURE §10, §11, NFR-12). Off Windows the cached binary SHALL be owner-only (`0700`) and MUST NOT be executed when another user owns it or group or others can write it (SEC-05).

#### Scenario: Tampered asset
- **WHEN** the downloaded asset's SHA-256 differs from the pinned value
- **THEN** the launcher deletes it, does not execute it, prints one stderr line naming the mismatch, and exits 0

#### Scenario: Cached binary reused
- **WHEN** a binary of the plugin's version exists in `~/.cache/specwave/<version>/` and matches its pinned checksum
- **THEN** the launcher executes it without network access

#### Scenario: Downloaded binary is owner-only
- **WHEN** the launcher downloads and verifies a binary
- **THEN** the cached file has mode `0700` and no `.specwave.download.*` file is left in the cache directory

#### Scenario: Writable cached binary is not run
- **WHEN** the cached binary's mode lets group or others write it and its content matches the pinned checksum
- **THEN** the launcher deletes it and does not execute it
- **AND** a subcommand other than `hook` downloads a fresh verified copy with mode `0700`, while `hook` makes no network request, prints nothing on stdout (and nothing on stderr without `SPECWAVE_DEBUG=1`), and exits 0

#### Scenario: Looser mode is tightened after the checksum matches
- **WHEN** the cached binary has mode `0755` and matches the pinned checksum
- **THEN** the launcher sets its mode to `0700` and executes it without network access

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
