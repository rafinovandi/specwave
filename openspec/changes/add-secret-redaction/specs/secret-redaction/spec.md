# Spec Delta

## Purpose

Keeps secrets that appear in agent prompts, tool input, and tool output out of the dashboard and exports, and lets users record metadata only.

## ADDED Requirements

### Requirement: Mask known secret patterns before streaming
The system SHALL replace known secret patterns in content fields with a fixed mask before an event is published to dashboard clients. Patterns MUST cover provider API keys, bearer tokens, private key blocks, `.env`-style `KEY=value` assignments for secret-like names, and credentials embedded in URLs (SEC-06).

#### Scenario: API key in a tool command
- **WHEN** a `tool.pre` event's command contains `sk-ant-api03-…` followed by key material
- **THEN** the streamed event shows `[redacted]` in place of the key

#### Scenario: Private key in tool output
- **WHEN** tool output contains a `-----BEGIN OPENSSH PRIVATE KEY-----` block
- **THEN** the whole block is replaced by the mask in the streamed event

### Requirement: Masked content is what gets stored for display
The content stored in the event log for display and export SHALL be the masked form; the unmasked secret MUST NOT be written to the log (SEC-06; ARCHITECTURE §11).

#### Scenario: Grep the log
- **WHEN** a fixture session containing known secrets is ingested
- **THEN** a search of `events.jsonl` for those secret values finds no match

### Requirement: Redaction is recorded
Each event whose content was masked SHALL carry a count of masked spans, without revealing the masked text or its pattern match (SEC-06).

#### Scenario: Count shown
- **WHEN** two secrets are masked in one brief
- **THEN** the event records a masked count of 2

### Requirement: Metadata-only capture
When `store.capture_content` is `false`, the system SHALL drop prompt, tool input, tool output, and message text before the event is written, keeping only a content hash and length so correlation still works (TRD §7.3 `store.capture_content`; ARCHITECTURE §9).

#### Scenario: Capture off
- **WHEN** `store.capture_content` is `false` and a sub-agent is briefed
- **THEN** the stored `msg.brief` has no text, has a hash and length, and parent correlation still links the agent

### Requirement: Redaction never blocks the agent
Redaction failure MUST NOT delay or fail the hook response; on an internal redaction error the content field SHALL be dropped and replaced by a hash and length (NFR-01, NFR-05).

#### Scenario: Pattern engine error
- **WHEN** masking panics on malformed input
- **THEN** the hook still returns its normal response and the event stores hash and length only
