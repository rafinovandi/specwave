# Transcript fixtures

Harness transcript files for the context meter (`add-context-meter`,
ARCHITECTURE §7.3). One directory per harness and version:
`<harness>/<version>/*.jsonl`. The usage parser in
`internal/adapter/claudecode` and the tailer in `internal/enrich/transcript`
test against them.

## Claude Code 2.1.332

Shaped after transcripts recorded with Claude Code 2.1.332 on 2026-11-30:
the record types, top-level keys, `message` keys and `message.usage` keys
are the recorded ones. Everything else is anonymised: ids are placeholders,
paths are `/workspace/project`, and every piece of content (text, thinking,
tool input and results) is the string `redacted`. Only the token numbers and
the record layout matter to the meter.

Facts the meter relies on, seen in the recordings:

- One `assistant` record is written per content block, so one API message
  appears several times with the same `message.id` and the same
  `message.usage`. Counting must de-duplicate by `message.id`.
- `message.usage` has `input_tokens`, `cache_read_input_tokens`,
  `cache_creation_input_tokens` (and output and other counters the meter
  ignores).
- A sub-agent's transcript sits at
  `<session transcript without .jsonl>/subagents/agent-<id>.jsonl`; every
  record in it has `isSidechain: true`. The orchestrator's records have
  `isSidechain: false`.
- Claude Code writes `assistant` records with `message.model: "<synthetic>"`
  and all-zero usage (no API call). They carry no context size.

| File | What it holds | Expected (input + cache read + cache creation) |
|---|---|---|
| `2.1.332/subagent.jsonl` | a sub-agent: 6 API turns, the first three written as two records each, user, attachment and api-request records, one torn (unparseable) line, one `<synthetic>` zero turn | turns 41,043 · 48,455 · 59,633 · 66,672 · 74,169 · 75,289; peak **75,289**, 6 turns |
| `2.1.332/streaming-partials.jsonl` | three partial records for one `message.id` with growing usage, then a smaller turn | latest record of the first id 1,704 (not 1,504 or 1,604); peak **1,704**, 2 turns, last 1,204 |
| `2.1.332/main.jsonl` | an orchestrator transcript with one `isSidechain: true` record of 152,002 mixed in (older releases wrote sub-agent records into the main file) | 49,777 · 61,989 · 63,000; peak **63,000** for `main` (the sidechain record is not the orchestrator's) |

Model ids: `claude-opus-4-5-20251101` and `claude-sonnet-4-5-20250929`, both
with a 200,000-token window in the shipped table.
