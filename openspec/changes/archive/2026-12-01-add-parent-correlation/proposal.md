# Proposal

## Why

Hooks carry no parent id (RESEARCH §5.2, Claude Code #100198), yet the crew tree and the brief/report flow are the core of the dashboard. The correlator infers who spawned whom and derives the inter-agent messages from spawn tool calls (ARCHITECTURE §7.2).

## What Changes

- Add a correlation enricher (`internal/enrich/correlate`) that records spawn intents from `tool.pre` of the `Agent`/`Task` tool and matches them to `agent.spawn`, writing its results into the log (ADR-043).
- Match preference: explicit call id → prompt hash → oldest intent of the same type → oldest untyped intent; mark links `explicit`, `inferred`, or `unknown`. On Claude Code 2.1.332 `SubagentStart` carries neither a call id nor a prompt, so links start `inferred` and become `explicit` from the spawn call's result (`tool.post` `child_id`, or the `task_notification` note for a background call).
- Emit `msg.brief` on match and `msg.report` on the spawn tool's `tool.post` (background: on its `task_notification` note); emit `msg.error` on `tool.fail` and on a failed status.
- Classify `msg.relay` (orchestrator brief quoting a recent report), `msg.followup`, and `msg.resume`.
- Drop unmatched intents after 60 s with a `note` of type `spawn_unmatched`; attach unmatched agents to `main` with `parent_source: "unknown"`.
- Define the run-grouping key (parent, agent type, change; FR-32) and classify a new run's brief as `msg.followup`.
- Project run groups (FR-32): a run-group step in `internal/project` after each kind rule puts every sub-agent with a parent and a type in `groups[id]` `{id, parent_id, type, change_id, agents, runs, latest}` by its current key, and names it in a new `agent.group` field. Claude Code gives each run a new agent id, so three sequential `reviewer` runs are three agents and one group with `runs: 3`. Parent links need no new rule: `add-state-projector`'s common step keeps the latest link per agent and its `msg.*` handler records messages (ARCHITECTURE §6). This changes the projection, so all goldens gain `groups` and `group`, and the `testdata/sessions/README.md` rule table carries the rule for the TypeScript reducer (`add-ui-live-state`, not yet built).

## Capabilities

### New Capabilities
- `crew-correlation`: inference of sub-agent parentage and derivation and classification of inter-agent messages from tool and lifecycle events.

### Modified Capabilities

## Impact

- **Owner sub-agent:** `specwave-go-backend`; fan-out fixtures with `specwave-qa-engineer`; Agent/Task payload contract check by `specwave-harness-adapter`
- **Depends on:** `add-state-projector` (archived 2026-11-29, #13), `add-hook-ingest` (merged 2026-11-30, #19; it owns the pipeline that calls `Enrich`, wired here by task 3.4)
- **Covers:** FR-31, FR-32, FR-40, FR-41, R2, ARCHITECTURE §7.2, TRD §11 correlation tests
- **Paths:** `internal/enrich/correlate/`, `internal/api/ingest.go` (the correlator as the first enricher, task 3.4), `internal/pipeline/session.go` (ids ordered before enrichment, so `raw_ref` names the logged id), `internal/api/correlation_fanout_test.go` (test-only fixture generator: only `internal/api` may import the adapter, test imports included), `internal/project/` (run-group step, `Group` type, `groups.go`), `internal/enrich/correlate/golden_oracle_test.go` (stage 3 oracle over the committed correlation goldens), `testdata/sessions/` (seven correlation goldens, the `run-groups` and `run-groups-members` goldens, every `.state.json` regenerated with `groups`/`group`, README rows and rule), `testdata/correlate/` (true trees).
- **SEC:** no.
- **Docs:** ARCHITECTURE §7.2 (match rules, run-grouping key, explicit link from the spawn result, derived events), ARCHITECTURE §5 (msg payload keys; new note type `spawn_unmatched`), ARCHITECTURE §16 (ADR-043), RESEARCH §5.2 and §9 (record the fan-out accuracy result with a **[verified]** tag), TRD R2 (update with the measured result), `.claude/skills/specwave-event-model` (verify).
- **Non-TRD additions:** the `note` payload type `spawn_unmatched` (ARCHITECTURE §5), the logging FR-31/R2 asks for. No new event kind, endpoint, config key, or CLI command.
- **Out of scope:** OTel `parent_agent_id` receiver (v0.2), crew wires and dashed links (`add-crew-canvas`), message stream view and animation (`add-message-stream`), TypeScript reducer handlers (`add-ui-live-state` mirrors via golden files).

## Open points

- **Run grouping as one card (FR-32), decided 2026-11-30 (orchestrator plan): in the projector.** `groups` in State, one per (parent, type, change), `runs` the members' sum (task 3.3). The spec's "Three runs" scenario reads "one `reviewer` agent with `runs: 3`"; the projection has one `reviewer` group with `runs: 3` and three agents with `runs: 1`, so the scenario wording should say group (spec wording left for the owner). Parallel runs of one role share a group too; `add-crew-canvas` must show each member's status on the card, not only `latest`'s.
- **Visible link correction, decided by the user 2026-11-30.** A correction to an already started agent's parent is logged only with that agent's next `msg.report` or `msg.error`; nothing is logged at link time in v0.1. Follow-up for `add-crew-canvas` (design Open questions).
- **FR-31 recorded fan-out, decided by the user 2026-11-30.** The six-way fan-out is accepted on re-addressed recorded 2.1.332 payloads for v0.1; a live parallel fan-out recording is a follow-up (RESEARCH §5.2/§9, TRD R2).
