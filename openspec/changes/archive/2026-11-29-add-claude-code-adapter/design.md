# Design

## Context

See proposal.md. Payload shapes come from the hooks reference and the M0 spike recordings. The correlator (`add-parent-correlation`) needs `tool_use_id`, `subagent_type`, and a prompt hash, so the adapter must expose them in harness-neutral payload fields.

## Goals / Non-Goals

**Goals:** lossless mapping for FR-10; golden fixtures per version; neutral payload field names.

**Non-Goals:** parent inference, stage detection, approval holding, response rendering beyond stubs.

## Decisions

- **Decode into a loose struct of known common fields** (`session_id`, `transcript_path`, `cwd`, `permission_mode`, `agent_id`, `agent_type`, `hook_event_name`) plus `json.RawMessage` for event-specific parts. Alternative: one struct per event. Rejected: brittle to field additions.
- **Neutral payload keys** (`tool`, `call_id`, `input`, `output`, `summary`, `prompt_hash`, `prompt_len`) so downstream code never sees `tool_use_id` etc.
- **`raw_ref`** stores `hook:<event>#<hmac-prefix>` (HMAC-SHA-256 under the per-store key, user decision 2026-11-28) rather than the body; the raw body is persisted only for `note` events.
- **Tool summary** is a short neutral string (e.g. Bash command first line, file path for Edit) truncated to 200 chars, used for agent activity.
- **Golden tests**: `testdata/hooks/claude-code/<version>/<event>.json` → `<event>.golden.json`, regenerated with `-update`.
- **Capture-off hashing happens here**, before enrichment, so correlation by `prompt_hash` still works.

## Flows

### HLD

The adapter (new) is the only place Claude Code field names exist; everything after it sees neutral CrewEvents (decisions: loose struct decode, neutral payload keys).

```mermaid
flowchart LR
  cc["Claude Code hooks"] -- "native JSON" --> api["internal/api hook handler, later change"]
  api --> reg["internal/adapter registry (new)"]
  reg --> ccad["internal/adapter/claudecode Normalize (new)"]
  cfg["Config store.capture_content"] --> ccad
  ccad -- "[]event.Event, neutral keys" --> pipe["pipeline: enrichers, store, projector"]
  ccad -. "Decision stub: empty body" .-> api
  fx[("testdata/hooks/claude-code/version/*.json (new)")] -. "golden tests" .-> ccad
```

### LLD

Normalisation of one payload, including the fail-open branches (decisions: loose decode, capture-off hashing at the edge, `raw_ref` format).

```mermaid
flowchart TD
  in["raw bytes"] --> j{"valid JSON?"}
  j -- no --> n1["note: decode error"]
  j -- yes --> cm["decode common fields: session_id, transcript_path, cwd, permission_mode, agent_id, agent_type, hook_event_name"]
  cm --> ag{"agent_id present?"}
  ag -- no --> main["agent.id = main"]
  ag -- yes --> sub["agent.id = agent_id, agent.type = agent_type"]
  main --> ev{"hook_event_name known?"}
  sub --> ev
  ev -- no --> n2["note with raw payload"]
  ev -- yes --> map["map to kind: session.*, agent.*, tool.*, task.*, approval.request"]
  map --> ss{"SessionStart?"}
  ss -- yes --> ver{"version below 2.1.307?"}
  ver -- yes --> warn["also emit version-warning note"]
  ss -- no --> cap
  ver -- no --> cap
  warn --> cap{"capture_content false?"}
  cap -- yes --> hash["replace prompt, input, output with HMAC and length"]
  cap -- no --> out["events with raw_ref hook:event#hmac-prefix"]
  hash --> out
```

### User flow

What a tech lead sees once this lands with the later UI: every agent's activity attributed to the right card (decision: agent attribution).

```mermaid
flowchart LR
  a["Orchestrator spawns backend-engineer"] --> b["its tool calls carry agent_id"]
  b --> c["adapter attributes events to that agent"]
  c --> d["crew card shows activity: Bash first line or file path"]
  e["Engineer disables capture"] --> f["cards still show tool names, no prompt text stored"]
```

### System flow

Call order inside the handler for one hook (decision: adapter runs before enrichment so `prompt_hash` survives capture-off).

```mermaid
flowchart LR
  h["POST /v1/hooks/claude-code"] --> r["adapter.Lookup claude-code"]
  r --> n["Normalize raw, now"]
  n --> v["event.Validate each"]
  v --> q["enqueue to pipeline"]
  q --> e["enrichers: correlate, stage, transcript"]
```

### Data stores

What the adapter reads and what reaches disk (decision: raw body persisted only for `note` events).

```mermaid
flowchart LR
  body["hook body in memory"] --> ad["adapter"]
  cfg[("config: store.capture_content")] -- read --> ad
  ad -- "events, hashes when capture off" --> log[(".specwave/sessions/id/events.jsonl, written by store change")]
  ad -- "raw payload only for note" --> log
  fx[("testdata/hooks/claude-code/version/event.json and .golden.json")] -- "test input and expected" --> ad
```

## Risks / Trade-offs

- [Payload changes between versions] → fixture directory per version; CI runs all.
- [Hash-only mode hides useful activity text] → summary still includes tool name; documented trade-off.
