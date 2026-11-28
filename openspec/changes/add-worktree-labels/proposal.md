# Proposal

## Why

Parallel apply runs several sub-agents in separate git worktrees (TRD §4.2). A viewer needs to see which worktree and branch each agent is working in; RESEARCH §4.5 adopts this slice of OpenSpecUI's git view for v0.1.

## What Changes

- Normalize Claude Code `WorktreeCreate` / `WorktreeRemove` hooks into `worktree.create` / `worktree.remove` events with `path` and `branch`.
- Attribute a worktree to an agent from the worktree event or, failing that, from the agent's `cwd` when it differs from the session root.
- Carry `Worktree` and `Branch` on each agent in the projection.
- Show a shortened worktree path and the branch on each agent card, with the full path available on focus/hover and in the detail panel.

## Capabilities

### New Capabilities
- `worktree-labels`: attribution of git worktrees and branches to agents and their display on agent cards.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 22, wave 3 (M3), capability `worktree-labels`.
- **Owner sub-agent:** `specwave-harness-adapter` (adapter, fixtures, `hooks/hooks.json`); `specwave-go-backend` (projection attribution in `internal/project/`); `specwave-frontend` (reducer mirror and card label).
- **Depends on:** `add-claude-code-adapter` (not yet archived), `add-crew-canvas` (not yet archived); `add-claude-code-plugin` (not yet archived) for `hooks/hooks.json`.
- **Covers:** FR-75, FR-13 (unknown fields stored raw), SEC-09, ADR-014.
- **Affected paths:** `internal/adapter/claudecode/`, `testdata/hooks/claude-code/<version>/Worktree*.json`, `hooks/hooks.json`, `internal/project/`, `web/src/state/store.ts`, `web/src/components/AgentCard.tsx`, `web/src/components/AgentDetail.tsx`, `web/src/components/WorktreeLabel.tsx`, `testdata/sessions/worktree-*.events.jsonl`, `web/e2e/specs/add-worktree-labels.spec.ts`.
- **SEC:** no — observational hooks only; the new registrations return `{}` like every observational hook and change no response shape.
- **Docs:** TRD FR-10 (ingested event list gains `WorktreeCreate`, `WorktreeRemove`); ARCHITECTURE §10 `hooks.json` (two registrations, 2 s timeout), §6 projection `Agent` (removed flag next to `Worktree`, `Branch`), §12 frontend tree (`WorktreeLabel.tsx`); `.claude/skills/specwave-hook-contract` (confirm the worktree events and fields from recorded fixtures). RESEARCH, LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Non-TRD additions — needs user confirmation:** registering `WorktreeCreate` and `WorktreeRemove` in `hooks/hooks.json`. FR-75 names `WorktreeCreate` as a source, but FR-10's ingest list and ARCHITECTURE §10 do not register it. Pending the user's answer, the plan registers both and updates FR-10 and §10; if declined, attribution falls back to `cwd` only and branch labels are not shown.
- **Out of scope:** creating, switching, or removing worktrees (TRD §1.4); running `git` for branch discovery; the crew canvas layout itself (`add-crew-canvas`).
