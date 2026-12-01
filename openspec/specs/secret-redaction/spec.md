# secret-redaction Specification

## Purpose

Keeps secrets that appear in agent prompts, tool input, and tool output out of the event log, the dashboard, and exports, and lets users record metadata only.

## Requirements

### Requirement: Mask known secret patterns
The redaction step SHALL replace known secret patterns in every string of an event's payload and unknown top-level fields, object keys included, with the fixed mask `[redacted]`, which reveals neither the secret's length nor its kind. Patterns MUST cover provider API keys, bearer tokens, private key blocks, values assigned to secret-like names (environment assignments, headers, flags, JSON members), and credentials embedded in URLs (SEC-06).

#### Scenario: API key in a tool command
- **WHEN** a `tool.pre` event's command contains an `sk-ant-api03-…` key and passes through redaction
- **THEN** the resulting event's `input.command` and `summary` show `[redacted]` in place of the key and contain no part of it

#### Scenario: Private key in tool output
- **WHEN** a `tool.post` event's output contains a `-----BEGIN OPENSSH PRIVATE KEY-----` block and passes through redaction
- **THEN** the whole block, BEGIN and END lines included, is replaced by one `[redacted]`

#### Scenario: Ordinary content is left alone
- **WHEN** an event from the recorded Claude Code 2.1.332 fixtures, which hold no secrets, passes through redaction
- **THEN** its payload is byte-for-byte unchanged and carries no `redacted` key

### Requirement: Keys in escaped and glued text
A provider key SHALL be masked when it follows a backslash escape (`\n`, `\t`, `\uXXXX`, …) in escaped JSON shown as text or a terminal colour code, and a key whose prefix is distinctive enough that no ordinary word contains it SHALL be masked even when glued to a letter or digit before it (SEC-06).

#### Scenario: Key in escaped JSON output
- **WHEN** a Bash `tool.post` event's stdout is a JSON file printed as text, with a GitHub token right after a `\n` escape, an OpenAI key after `\t`, a Slack token after `\u000a`, and an AWS key id right after a digit, and passes through redaction
- **THEN** each of the four keys is replaced by `[redacted]`, the escapes and the digit stay, and the event records `redacted: 4`

#### Scenario: Key after a colour code
- **WHEN** tool output holds an OpenAI key right after a terminal colour code, either the raw form `ESC [1m` or the escaped form `\u001b[1m` of JSON shown as text, and passes through redaction
- **THEN** the key is replaced by `[redacted]` and the colour code stays

### Requirement: Harness paths and ids are kept
The payload keys `cwd`, `transcript_path`, and `child_id` SHALL NOT be masked: they are harness-generated paths and ids that the adapter has already validated, and correlation and the transcript tailer need them verbatim. `child_type` SHALL be masked like any other payload string, with `store.capture_content` on and off, because the model writes it (SEC-06).

#### Scenario: Harness paths and ids kept, sub-agent type masked
- **WHEN** an Agent call's `subagent_type` is a provider key, its `tool.post` carries a `child_id`, and the events carry `cwd` and `transcript_path` values that contain a provider-key-like word, with `store.capture_content` on or off, and they pass through redaction
- **THEN** the stored `child_type` is `[redacted]`, and `cwd`, `transcript_path`, and `child_id` are unchanged

### Requirement: Envelope fields are out of scope
Redaction SHALL leave the envelope fields (`session_id`, `agent`, `harness`, `harness_version`, `change_id`, `stage`, `kind`, `id`, `ts`) unchanged: they are identifiers validated at ingest, not content (SEC-06).

#### Scenario: Envelope unchanged
- **WHEN** an event whose payload holds a secret passes through redaction
- **THEN** every envelope field of the result equals the input's, and only `payload` and unknown top-level fields differ

### Requirement: Cut content still masks
A secret cut off at the end of a stored value (the adapter's 64 KiB content cap or 200-character summary) SHALL still be masked: a provider token whose key characters reach the end of the value masks what is there, and a private key block without its END line masks to the end of the value (SEC-06).

#### Scenario: Token cut by the summary limit
- **WHEN** a `tool.pre` command is longer than the 200-character summary and the summary ends inside a bearer token
- **THEN** the summary ends in `Bearer [redacted]` and holds no part of the token

#### Scenario: Key block without END line
- **WHEN** a value ends after a `-----BEGIN RSA PRIVATE KEY-----` line and some key material, with no END line
- **THEN** everything from the BEGIN line to the end of the value is replaced by `[redacted]`

### Requirement: Masked content is what gets stored and streamed
Redaction SHALL run before an event is appended to the event log and before it is published to dashboard clients, so the unmasked secret is never written to `events.jsonl` nor streamed (SEC-06; ARCHITECTURE §6, §11). The pipeline wiring is delivered by `add-hook-ingest`.

#### Scenario: Grep the log
- **WHEN** synthetic hook payloads containing known secrets are normalized, redacted, and appended to an event store, with `store.capture_content` on and off
- **THEN** a search of the session's `events.jsonl` for those secret values, and for the last ten characters of each, finds no match

### Requirement: Redaction is recorded
Each event whose content was masked SHALL carry the number of masked spans as the payload key `redacted`, without revealing the masked text, its length, or which pattern matched. Overlapping matches count once, and redacting an already redacted event changes nothing (SEC-06).

#### Scenario: Count shown
- **WHEN** a `user_prompt` note's prompt contains two secrets and passes through redaction
- **THEN** the event's payload records `redacted: 2` and the prompt shows two `[redacted]` masks

#### Scenario: Masking twice
- **WHEN** an event that already went through redaction passes through it again
- **THEN** the payload, including its `redacted` count, is unchanged

### Requirement: Metadata-only capture
When `store.capture_content` is `false`, the stored events SHALL hold no prompt, tool input, tool output, error, task, or message text, only each value's content hash and length, so parent correlation still works (TRD §7.3 `store.capture_content`; ARCHITECTURE §9). The adapter implements this (`add-claude-code-adapter`); redaction runs on the result unchanged.

#### Scenario: Capture off
- **WHEN** `store.capture_content` is `false` and the orchestrator briefs a sub-agent through the Agent tool
- **THEN** the stored `tool.pre` has no prompt or input text but has `prompt_hash` and `prompt_len`, and the matching `tool.post` carries the same `call_id` and the sub-agent's id as `child_id`, so correlation can link parent and child

### Requirement: Redaction never blocks the agent
Redaction MUST NOT delay or fail the hook response: it runs after the response is written, in the pipeline goroutine (NFR-01, NFR-05). It MUST NOT panic to its caller or return an error. On an internal redaction error it SHALL fail closed: every content key is dropped and replaced by its hash and length, the payload gets `redaction_failed: true`, unknown top-level fields are dropped, and the event still passes validation.

#### Scenario: Pattern engine error
- **WHEN** masking panics on an event, or the event's payload is not valid JSON
- **THEN** redaction returns the event with content keys reduced to `K_hash` (with a hash key) and `K_len`, `redaction_failed: true`, and no unknown top-level fields, and the event passes validation
