# session-export Specification

## Purpose

Turns a recorded Specwave session into a single offline HTML file plus its event log, redacted by default, so runs can be shared and replayed safely.

## Requirements

### Requirement: Export command
`specwave export` SHALL write an HTML file and an `events.jsonl` for the chosen session (`--session <id|latest>`, default `latest`) to `-o <file>` or a default name in the current directory (FR-70; TRD §7.1).

#### Scenario: Export latest
- **WHEN** the user runs `specwave export --session latest -o run.html`
- **THEN** `run.html` and `run.events.jsonl` are written and the command exits 0

#### Scenario: Unknown session
- **WHEN** the user exports a session id that does not exist
- **THEN** the command exits non-zero and names the missing session

### Requirement: Self-contained offline page
The exported HTML SHALL contain the UI code, styles, fonts or font fallbacks, and session events inline, and MUST NOT request any network resource when opened (FR-70, NFR-10).

#### Scenario: Open from file
- **WHEN** the export is opened from `file://` with networking disabled
- **THEN** the dashboard renders the session's final state and the browser logs no network request

### Requirement: Redacted by default
Unless content is explicitly included, the export SHALL contain only tool names, paths, stages, timings, statuses, and token counts, plus ids and labels that carry no content (agent type and model, permission mode, skill and workflow names, reason codes, call, request, and session ids), and MUST omit prompts, tool input, tool output, message bodies, and note text (FR-71, ADR-008).

#### Scenario: Default export has no content
- **WHEN** a fixture session containing known secrets and prompt text is exported without `--include-content`
- **THEN** a search of both output files finds none of the fixture secrets or prompt text

### Requirement: Content opt-in
With `--include-content` (or `content=1`), the export SHALL include content fields in their already masked form, and the page SHALL state that it contains content (FR-71).

#### Scenario: Include content
- **WHEN** the user exports with `--include-content`
- **THEN** message bodies appear in the export, secrets remain masked, and a visible label says the export includes content

### Requirement: Export over HTTP
`GET /v1/export?session=<id>&content=0|1` SHALL require the session token and return the HTML export as a download, defaulting to `content=0` (FR-70, FR-71, SEC-02).

#### Scenario: Without token
- **WHEN** `/v1/export` is requested without a valid token
- **THEN** the response is 401

### Requirement: Export respects configuration
When `export.redact` is `false` in configuration, content SHALL still require an explicit per-export opt-in from the command line or query parameter (FR-71; TRD §7.3 `export.redact`).

#### Scenario: Config does not silently include content
- **WHEN** `export.redact` is `false` and the user runs `specwave export` without `--include-content`
- **THEN** the export is redacted

### Requirement: Strict policy in the exported page
The exported page SHALL carry a Content-Security-Policy meta tag that forbids remote scripts, `eval`, and inline event handlers, and SHALL render agent text as text only (SEC-08, SEC-09).

#### Scenario: Injected markup in exported message
- **WHEN** an exported message body contains `<script>`
- **THEN** the page shows the literal text and no script runs
