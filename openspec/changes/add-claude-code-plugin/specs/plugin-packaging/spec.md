# Spec Delta

## Purpose

Defines how specwave installs as a Claude Code plugin, which hooks it registers, and how its launcher locates a verified binary while never blocking an agent session.

## ADDED Requirements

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
The plugin SHALL register an HTTP hook to `http://127.0.0.1:4777/v1/hooks/claude-code` for every event listed in FR-10, with a 2 s timeout for observational events and a 150 s timeout for `PermissionRequest` (FR-10, FR-12, R1).

#### Scenario: Hook table
- **WHEN** `hooks/hooks.json` is parsed
- **THEN** each FR-10 event has exactly one HTTP hook to the specwave URL, `PermissionRequest` has timeout 150, and all others have timeout 2

### Requirement: Server started on session start
On `SessionStart` the plugin SHALL start or attach to the server through `bin/specwave serve --detach --quiet` before the HTTP hook for that event runs (FR-04, G1).

#### Scenario: First session
- **WHEN** a Claude Code session starts with no server running
- **THEN** a server is listening on 4777 within the SessionStart hook and the session proceeds normally

### Requirement: Fail-open launcher
The launcher SHALL exit 0 with a single line on stderr whenever it cannot provide a working binary, so a missing or broken binary never blocks a session (FR-06, NFR-05).

#### Scenario: Offline with no cached binary
- **WHEN** no binary is cached, none is on `PATH`, and the network is unavailable
- **THEN** the launcher exits 0, prints one stderr line, and the Claude Code session continues

#### Scenario: Server down mid-session
- **WHEN** the server is killed during a session
- **THEN** subsequent HTTP hooks fail and the agent continues without user-visible errors

### Requirement: Verified download
When the launcher downloads a binary it SHALL verify its SHA-256 against the checksum pinned for the plugin version and MUST refuse to execute a binary that does not match (ARCHITECTURE §10, §11, NFR-12).

#### Scenario: Tampered asset
- **WHEN** the downloaded asset's SHA-256 differs from the pinned value
- **THEN** the launcher deletes it, does not execute it, prints one stderr line naming the mismatch, and exits 0

#### Scenario: Cached binary reused
- **WHEN** a binary of the plugin's version exists in `~/.cache/specwave/<version>/`
- **THEN** the launcher executes it without network access
