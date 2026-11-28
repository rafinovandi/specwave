# Proposal

## Why

Specwave's differentiator over generic hook observability is knowing which OpenSpec stage each change is in (RESEARCH §1, §5.5). Skill invocations and `openspec …` Bash commands already flow through hook events; turning them into stage transitions gives a fast signal before the CLI reconciliation (`add-openspec-reconciler`) confirms it.

## What Changes

- Add a stage-detection enricher that emits `stage.enter` / `stage.exit` events with `source: "skill"` or `source: "bash"`.
- Discover installed OpenSpec skill names at `session.start` and build the skill → stage table from them, falling back to a built-in table for known OpenSpec versions.
- Recognise `openspec` sub-commands in Bash tool events (`new change`, `instructions`, `validate`, `archive`, …) and map them to stages.
- Attribute each signal to a change id when the skill arguments or command arguments name one.
- Request an immediate reconciliation after every detected signal.

## Capabilities

### New Capabilities
- `openspec-stage-detection`: inference of OpenSpec stage transitions from skill invocations and `openspec` commands seen in agent activity.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 18, wave 3 (M3), capability `openspec-stage-detection`.
- **Owner sub-agent:** `specwave-openspec-integration`; `specwave-harness-adapter` owns the adapter payload fields; `specwave-go-backend` owns the projector precedence rule in `internal/project/`.
- **Depends on:** `add-claude-code-adapter` (not yet archived), `add-hook-ingest` (not yet archived); the projector from `add-state-projector` (not yet archived).
- **Covers:** FR-20, FR-21, R3, ARCHITECTURE §7.1 (priorities 2 and 3).
- **Affected paths:** `internal/enrich/stage/`, `testdata/openspec/<version>/skills/` (1.17.x and 2.2.x layouts), `testdata/sessions/stage-*.events.jsonl` + golden state, `internal/adapter/claudecode/` (additive `payload.skill` / `payload.args` on skill events, no schema version bump, NFR-07), `internal/project/` and `web/src/state/store.ts` (CLI-over-inference precedence, both reducers).
- **SEC:** no — no hook response, auth, or interaction path changes; detection runs off the hook path.
- **Docs:** ARCHITECTURE §7.1 (discovery by `openspec-` prefix and suffix mapping, command → stage table, reconcile request as an in-process signal); ARCHITECTURE §5 (additive `skill`/`args` payload fields on skill events); RESEARCH §5.5 and §9 (OpenSpec 2.2 skill names: move from **[names unverified]** to **[verified]** with the fixture date once captured); TRD R3 (plan executed, risk resolved or narrowed); `.claude/skills/specwave-openspec-contract` (command table and fixture path). LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions:** additive `payload.skill` / `payload.args` fields on events derived from `UserPromptExpansion` and the `Skill` tool. No new event kind, endpoint, config key, or CLI command.
- **Out of scope:** running the OpenSpec CLI, archive-folder detection, and per-stage status from the artifact graph (`add-openspec-reconciler`); pipeline display (`add-stage-pipeline-ui`); custom schemas (v0.3).
