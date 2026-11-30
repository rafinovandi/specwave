# Proposal

## Why

Claude Code workflows (the `Workflow` tool, watched with `/workflows`) start many sub-agents in the background. The crew view shows each of those agents as an ordinary sub-agent with an unknown or guessed parent, and nothing tells the viewer that they belong to one workflow run, what the run is called, or whether it has finished. Users asked (2026-11-30) for workflow runs to be visible and animated in Specwave like `Agent` fan-outs are.

## What Changes

- The Claude Code adapter recognises the `Workflow` tool call and maps its documented output (`runId`, `taskId`, `workflowName`, `status`, `error`, `scriptPath`) to harness-neutral payload keys, keeping the field names in `internal/adapter/`.
- A new event kind for a workflow run's lifecycle (working name `workflow.run`, status `launched`, `running`, `done`, `failed`, `unknown`). Its final shape, or whether existing kinds suffice, is decided from `spike-workflow-hooks` and recorded as an ADR (user decision 2026-11-30).
- The projector gains workflow run groups: one group per run with name, run id, status, timing, and member agents. Agents are linked to a run only on evidence; a link is `explicit` when the harness names the run and `inferred` under the rule the spike recommends; otherwise no link is made.
- The crew canvas shows a workflow run as a group card with its name, status (word plus icon) and member agents, animated with the existing canvas motion and honouring `prefers-reduced-motion`.
- New TRD requirements FR-36 and FR-37 (P1, v0.1; user decision 2026-11-30). P1, so the v0.1 release gate does not wait on this change.

## Capabilities

### New Capabilities
- `workflow-runs`: recognising Claude Code workflow runs, projecting them as groups with status and member agents, and showing them on the crew canvas.

### Modified Capabilities
- None. The adapter, projection and canvas behaviour this change adds is specified in `workflow-runs`; the existing `claude-code-adapter` and `state-projection` requirements do not change.

## Impact

- **Roadmap:** new row 40, wave 2 (M2), capability `workflow-runs`, added by this proposal.
- **Owner sub-agent:** `specwave-go-backend` (event kind, projector, golden sessions); helpers `specwave-harness-adapter` (adapter mapping, fixtures, stage 2), `specwave-frontend` (canvas group, TypeScript reducer), `specwave-qa-engineer` (goldens, parity, e2e).
- **Depends on:** `spike-workflow-hooks` (row 39, not archived; supplies the fixtures and the link rule), `add-parent-correlation` (row 13, not archived; links and run groups), `add-crew-canvas` (row 16, not archived; the canvas this extends), `add-hook-ingest` (row 10, not archived; events reach the store).
- **Covers:** new FR-36, FR-37 (P1); FR-30, FR-31, FR-34, FR-85 (display of runs and members); TRD R2 (parent inference) for the workflow spawn path; NFR-07 (replay compatibility of the new kind).
- **Affected paths:** `internal/adapter/claudecode/` (`Workflow` mapping, background-task entries), `testdata/hooks/claude-code/<version>/workflow-*.json` (from the spike), `internal/event/` (new kind), `internal/project/` (workflow groups), `testdata/sessions/` (new goldens), `web/src/state/` (reducer parity), `web/src/components/` (workflow group card), `web/e2e/specs/add-workflow-runs.spec.ts`.
- **SEC:** no. No hook response, route or auth change. The adapter change runs on the hook path, so the NFR-01 load test reruns; workflow names and summaries are agent-supplied text and are rendered as text nodes (SEC-09).
- **Docs:** TRD §3.1 table (new FR-36, FR-37), §13 risk row from the spike; ARCHITECTURE §5 (new kind and payload keys), §6 (projection rule, State fields, golden count), §7.2 (workflow link rule), §12 (canvas group), §16 new ADR for the kind; README feature list (mirrors TRD §3.1); `.claude/skills/specwave-event-model` (kind, State fields, rule), `.claude/skills/specwave-hook-contract` (`Workflow` payload fields read), `.claude/skills/specwave-design-system` (run status vocabulary if it adds a word); RESEARCH §5.2 only if the spike left a claim untagged. LOGO, CLAUDE.md: none (docs-keeper verifies).
- **Non-TRD additions (asked and approved 2026-11-30):** FR-36 and FR-37; one new event kind, working name `workflow.run`, final after the spike. No endpoint, config key or CLI command.
- **Out of scope:** phase lanes and per-phase progress (no hook carries phases; revisit if Claude Code adds a field); starting, stopping or resuming workflows (attach, never own); reading `transcriptDir` or run files under `~/.claude/projects/` (format not documented; CLI/hook-only rule); cloud `remote_launched` runs beyond showing them as launched; the spike itself (`spike-workflow-hooks`); hand-off animation between agents (`add-message-stream`).
