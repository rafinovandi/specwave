# specwave-skill Specification

## Purpose

Gives Claude Code users one slash command that opens the Specwave dashboard, exports the session, or shows status without leaving the agent.

## Requirements

### Requirement: Skill offers three actions
The `/specwave` skill SHALL read `specwave status --json` and then offer exactly three actions: open live dashboard, export HTML, and show status (FR-90).

#### Scenario: Invoking the skill
- **WHEN** the user runs `/specwave`
- **THEN** the agent runs `specwave status --json` and presents the three actions

### Requirement: Open live dashboard
Choosing the live dashboard SHALL start the server when it is not running, print the local dashboard URL, and open the browser when the platform allows it (FR-91).

#### Scenario: Server not running
- **WHEN** the server is not running and the user chooses the live dashboard
- **THEN** the skill starts the server detached, prints the `http://127.0.0.1:<port>` URL, and opens it in the browser

#### Scenario: No browser available
- **WHEN** no browser can be opened, for example over SSH
- **THEN** the skill prints the URL and states that it could not open a browser

### Requirement: Export is redacted unless the user asks
Choosing export SHALL write a redacted HTML export of the latest session and print its path. The skill MUST add `--include-content` only when the user explicitly asks for content in the same request (FR-71, FR-90).

#### Scenario: Default export
- **WHEN** the user chooses export without mentioning content
- **THEN** the skill runs `specwave export --session latest` without `--include-content` and prints the output path

### Requirement: Show status
Choosing status SHALL print the server state, session, and each change with its current stage in the terminal (FR-90).

#### Scenario: Status with changes
- **WHEN** the user chooses status and two changes are tracked
- **THEN** the terminal shows the server state, the session id, and one line per change with its current stage

### Requirement: Works without an active change
The skill SHALL work when no OpenSpec change is active and when the OpenSpec CLI is not installed, and SHALL say that the stage pipeline is unavailable in that case (FR-92, FR-25).

#### Scenario: OpenSpec not installed
- **WHEN** the user runs `/specwave` in a project without the OpenSpec CLI
- **THEN** all three actions remain available and the output notes that the pipeline is hidden because OpenSpec was not found

### Requirement: Binary missing is not an error
When the `specwave` binary cannot be found or downloaded, the skill SHALL print one line explaining how to install it and MUST NOT fail the session (FR-06, NFR-05).

#### Scenario: Launcher cannot fetch the binary
- **WHEN** the launcher exits with its missing-binary message
- **THEN** the skill relays that message and the install command, and the agent session continues
