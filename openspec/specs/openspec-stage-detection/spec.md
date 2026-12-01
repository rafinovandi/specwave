# openspec-stage-detection Specification

## Purpose

Infers when an OpenSpec change enters or leaves a stage from the skills agents invoke and the `openspec` commands they run, ahead of authoritative CLI reconciliation.

## Requirements

### Requirement: Skill names discovered at session start
At `session.start` the system SHALL build its skill-to-stage table from the OpenSpec skills installed for the session's project and user, and SHALL fall back to a built-in table when none are found (FR-20, R3).

#### Scenario: Installed skills found
- **WHEN** the session's skill directories contain `openspec-propose` and `openspec-apply-change`
- **THEN** invoking those skills maps to the `propose` and `apply` stages

#### Scenario: No skills found
- **WHEN** no OpenSpec skills are installed
- **THEN** the built-in table is used and detection still works for known skill names

### Requirement: Stage entry from skill invocation
When an agent invokes an OpenSpec skill mapped to a stage, the system SHALL emit `stage.enter` for that stage with `source: "skill"` (FR-20).

#### Scenario: Apply skill invoked
- **WHEN** a session invokes `openspec-apply-change add-auth`
- **THEN** a `stage.enter` event for stage `apply` and change `add-auth` with `source: "skill"` is recorded

### Requirement: Stage progress from openspec commands
When a Bash tool event runs an `openspec` sub-command mapped to a stage, the system SHALL emit the matching stage event with `source: "bash"` (FR-21).

#### Scenario: Archive command
- **WHEN** a successful Bash tool event ran `openspec archive add-auth`
- **THEN** `stage.enter` for `archive` is recorded for `add-auth`, followed by `stage.exit` for `archive` once the command's post event reports success

#### Scenario: Validate command
- **WHEN** a Bash tool event runs `openspec validate add-auth`
- **THEN** `stage.enter` for `verify` is recorded for `add-auth`

#### Scenario: Failed archive
- **WHEN** the Bash tool event for `openspec archive add-auth` ends as a failed tool call or an interrupted post
- **THEN** `stage.enter` for `archive` was recorded and no `stage.exit` follows

#### Scenario: Command inside a pipeline
- **WHEN** the Bash command is `cd repo && openspec validate add-auth --strict`
- **THEN** the `openspec validate` invocation is still recognised

### Requirement: Change attribution
The system SHALL attach a change id to a stage event when the skill arguments or command arguments name a change, and SHALL record the event without a change id otherwise (FR-20, FR-21, FR-33).

#### Scenario: No change named
- **WHEN** a session invokes the explore skill with free text and no change id
- **THEN** a `stage.enter` for `explore` is recorded with an empty `change_id`

### Requirement: Inferred stage events are marked
Every stage event the detector emits SHALL carry `payload.source` of `skill` or `bash`, the `signal` that produced it, and the id of the event that triggered it, so the projection can rank it below CLI reconciliation (`source: "cli"`, `change.sync`) (FR-22, G2). The detector SHALL NOT put command text, skill arguments, or prompt text in the payload.

#### Scenario: Marked as inferred
- **WHEN** a session invokes `openspec-apply-change add-auth`
- **THEN** the `stage.enter` event's payload holds `source: "skill"`, `signal: "openspec-apply-change"`, and the `trigger_id` of the skill note, and no argument text

### Requirement: Reconciliation requested after a signal
After any skill or `openspec` command signal, whether or not it maps to a stage, the system SHALL request an immediate OpenSpec reconciliation as a coalesced in-process request, not as an event (FR-22, ARCHITECTURE §7.1 cadence).

#### Scenario: Signal triggers reconcile
- **WHEN** a `stage.enter` event with `source: "bash"` is emitted
- **THEN** a reconciliation run is requested without waiting for the poll interval

#### Scenario: Read-only command
- **WHEN** a Bash tool event runs `openspec status --change add-auth --json`
- **THEN** no stage event is emitted and a reconciliation is requested for `add-auth`

#### Scenario: Burst of signals
- **WHEN** five signals for one session arrive before the reconciler takes its requests
- **THEN** one request for that session is pending, naming the changes the signals named

### Requirement: Unmapped OpenSpec skill
An invoked skill named `openspec` or `openspec-*` that maps to no stage SHALL NOT produce a stage event, SHALL be recorded once per session as a `note` of type `unmapped_skill`, and SHALL still request a reconciliation (R3).

#### Scenario: Unknown skill name
- **WHEN** a session invokes `openspec-brand-new` twice
- **THEN** one `unmapped_skill` note is recorded and no stage event is emitted

### Requirement: Degraded detection without captured content
With `store.capture_content` false the adapter keeps no command text, so the system SHALL emit no Bash-derived stage event and SHALL still emit skill-derived events, without a change id when the arguments are only hashed (FR-20, FR-21, NFR-05).

#### Scenario: Capture off
- **WHEN** capture is off and a Bash tool event holds only `input_hash`, `input_len`, and `summary: "Bash"`
- **THEN** no stage event is emitted and no reconcile request is made

#### Scenario: Skill with capture off
- **WHEN** capture is off and `openspec-apply-change` is invoked with hashed arguments
- **THEN** `stage.enter` for `apply` is recorded with an empty `change_id`

### Requirement: Detection never blocks a hook
Stage detection SHALL run off the hook request path and SHALL NOT delay any hook response (NFR-01, NFR-05).

#### Scenario: Slow skill directory
- **WHEN** reading the skill directories takes longer than the hook timeout
- **THEN** hook responses are unaffected and the fallback table is used until discovery completes

### Requirement: No OpenSpec markdown read
Stage detection SHALL determine skill names from directory names only and SHALL NOT read or parse any skill or OpenSpec markdown file (ADR-009).

#### Scenario: Skill directory with SKILL.md
- **WHEN** discovery finds `openspec-propose/SKILL.md`
- **THEN** the mapping is derived from the directory name and the file's contents are never opened
