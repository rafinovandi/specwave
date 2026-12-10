# demo-session Specification

## Purpose

Provides a bundled, offline demo session so anyone can see Specwave working, with sub-agents and an approval, on a machine with no agent installed.

## Requirements

### Requirement: Bundled demo session
The binary SHALL contain one recorded demo session that includes an orchestrator, at least three sub-agents spawned in parallel, brief, report and relay messages, stage transitions from explore to archive, context usage and a model id for each agent, and at least one approval request followed by a decision (FR-73, FR-30).

#### Scenario: Demo content is complete
- **WHEN** the bundled demo log is folded into a projection
- **THEN** the projection contains at least three sub-agents with a parent, at least one relay message, one decided approval request, and a change whose archive stage is done

#### Scenario: Demo agents have models
- **WHEN** the bundled demo log is folded into a projection
- **THEN** every agent has a non-empty model, the orchestrator's names the Opus family and at least one sub-agent's names another family

### Requirement: Demo command serves the session offline
`specwave demo` and `specwave serve --demo` SHALL serve the dashboard driven by the bundled session on the loopback address, without reading hooks, running the OpenSpec CLI, reading transcripts, or making any network request (FR-73, NFR-10).

#### Scenario: Demo on a clean machine
- **WHEN** a user runs `specwave demo` on a machine with no agent harness and no OpenSpec CLI installed
- **THEN** the dashboard opens on `127.0.0.1` and plays the demo session to completion

#### Scenario: No egress
- **WHEN** the demo runs with outbound network blocked
- **THEN** the demo plays to completion with no failed request

### Requirement: Demo uses the replay controls
The demo SHALL be played through the same replay engine as any recorded session, with the same speed, pause, and scrub controls (FR-72, FR-73).

#### Scenario: Scrub in the demo
- **WHEN** the user scrubs the demo timeline to its end
- **THEN** the dashboard shows the same final state as playing the demo at 1× to its end

### Requirement: Demo approval is never sent to a harness
Approval actions in the demo SHALL be part of the recording. The demo MUST NOT accept approval, note, or pause requests that could reach an agent (FR-73, SEC-07).

#### Scenario: Approval card in demo
- **WHEN** the demo reaches its approval request
- **THEN** the card shows the recorded decision being made and no decision endpoint call is sent to a harness

### Requirement: Deterministic final state
The demo's final projection SHALL be identical on every supported platform and equal to a committed expected projection (FR-73, TRD §11 release gate).

#### Scenario: Cross-platform golden check
- **WHEN** CI folds the demo log on darwin, linux, and windows
- **THEN** each result is byte-identical to `testdata/sessions/demo.expected.json`
