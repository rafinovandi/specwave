# Proposal

## Why

Specwave's differentiator over generic hook observability is knowing which OpenSpec stage each change is in (RESEARCH §1, §5.5). Skill invocations and `openspec …` Bash commands already flow through hook events; turning them into stage transitions gives a fast signal before the CLI reconciliation (`add-openspec-reconciler`) confirms it.

## What Changes

- Add a stage-detection enricher that emits `stage.enter` / `stage.exit` events with `source: "skill"` or `source: "bash"`.
- Discover installed OpenSpec skill names at `session.start` and build the skill → stage table from them, falling back to a built-in table for known OpenSpec versions.
- Recognise `openspec` sub-commands in Bash tool events (`new change`, `instructions`, `validate`, `archive`, …) and map them to stages.
- Attribute each signal to a change id when the skill arguments or command arguments name one.
- Request an immediate reconciliation after every detected signal, as a coalesced in-process request.
- Write stage events whose payload says how they were inferred (`source`, `signal`, `trigger_id`) so the projector, in `add-openspec-reconciler`, can rank them below `change.sync`.

## Capabilities

### New Capabilities
- `openspec-stage-detection`: inference of OpenSpec stage transitions from skill invocations and `openspec` commands seen in agent activity.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 18, wave 3 (M3), capability `openspec-stage-detection`.
- **Owner sub-agent:** `specwave-openspec-integration`; `specwave-harness-adapter` owns the adapter payload fields; `specwave-go-backend` owns the projector precedence rule in `internal/project/`.
- **Depends on:** `add-claude-code-adapter` and `add-state-projector` (both archived), `add-hook-ingest` (row 10, merged: it owns the pipeline, and this change wires the detector into it). Parallel sibling: `add-openspec-reconciler` (row 19) consumes the reconcile request and folds `change.sync`; the contract between the two is in design.md.
- **Covers:** FR-20, FR-21, R3, ARCHITECTURE §7.1 (priorities 2 and 3).
- **Affected paths:** `internal/enrich/stage/` (new code), `testdata/openspec/1.17.0/skills/` and `testdata/openspec/2.2.0/skills/` (captured skill and command directory names), `testdata/openspec/stage-detection/` (detector input and output golden), `internal/api/stage_seam_test.go` (new test: recorded hook payloads through the Claude Code adapter and the detector), `internal/api/ingest.go` and `cmd/specwave/ingest.go` (wiring), `internal/pipeline/session.go` (the id-order check moves before the enrichers so `trigger_id` stays valid), `internal/api/stage_wire_test.go`, `cmd/specwave/stage_wire_test.go`. The adapter already writes the skill note and the Bash command (see Preflight corrections below), so `internal/adapter/` is untouched.
- **Preflight corrections (2026-11-30, main has moved):**
  - The Claude Code adapter (merged) already turns `UserPromptExpansion` into `note` type `skill` with `skill`, `args`, `expansion`, `source`; no adapter change is needed, and the earlier plan to add `payload.skill`/`payload.args` is dropped. The `Skill` tool call is read from `tool.pre` `payload.input.skill`/`args`; no `Skill` tool payload has been recorded yet, so that field name is **[reported]** and the detector degrades to ignoring the event if it is absent.
  - A Bash `tool.pre`/`tool.post` has no `command` key. The command is in `payload.input.command` with capture on (and, when the input exceeds 64 KiB, only its first line in `payload.summary`). With capture off the adapter keeps only `input_hash`, `input_len`, and `summary` = `"Bash"`, so no command can be read. Detection degrades gracefully: Bash signals are not produced (the reconciler's poll covers them), skill signals still work because the skill name is short metadata kept with capture off, and only change attribution from the skill arguments is lost (`args_hash` only).
  - The projector does not fold `stage.*` or `change.sync` yet. The CLI-over-inference rule (previously tasks 5.1, 5.2) belongs with the `change.sync` fold in `add-openspec-reconciler`, which already has the requirement "CLI output wins over inference". Editing `internal/project/`, `web/src/state/store.ts`, and `testdata/sessions` in two parallel changes would conflict; this change instead guarantees that every inferred stage event is marked (`payload.source` is `skill` or `bash`), which is what the fold needs. The risk level drops from high to moderate.
- **SEC:** no — no hook response, auth, or interaction path changes; detection runs off the hook path.
- **Docs:** ARCHITECTURE §7.1 (discovery by `openspec-` prefix and suffix mapping, command → stage table, reconcile request as an in-process signal, capture-off degradation); ARCHITECTURE §5 (`unmapped_skill` note type, `signal`/`trigger_id` keys); RESEARCH §5.5 and §9 (OpenSpec 2.2 skill names: move from **[names unverified]** to **[verified]** with the fixture date once captured); TRD R3 (plan executed, risk resolved or narrowed); `.claude/skills/specwave-openspec-contract` (command table and fixture path). LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions:** payload keys `signal` and `trigger_id` on derived stage events, and one `note` payload type `unmapped_skill`. All additive (NFR-07). No new event kind, endpoint, config key, or CLI command.
- **Out of scope:** running the OpenSpec CLI, archive-folder detection, per-stage status from the artifact graph, and the CLI-over-inference fold in the projector and reducer (`add-openspec-reconciler`); pipeline display (`add-stage-pipeline-ui`); custom schemas (v0.3).
