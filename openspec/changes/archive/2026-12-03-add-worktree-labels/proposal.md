# Proposal

## Why

Parallel apply runs several sub-agents in separate git worktrees (TRD §4.2). A viewer needs to see which worktree and branch each agent is working in; RESEARCH §4.5 adopts this slice of OpenSpecUI's git view for v0.1.

## What Changes

- Apply `worktree.create` / `worktree.remove` events, from any producer, to the agent they name (`path`, `branch`). A Claude Code `WorktreeCreate` / `WorktreeRemove` payload that arrives stays an `unknown_event` note answered with `{}`; the plugin never registers either hook (ADR-030).
- Carry the agent's `cwd` on the Claude Code tool, `agent.spawn` and `agent.stop` events, and attribute a worktree to an agent from a worktree event or, failing that, from that `cwd` when it lies in a worktree rather than the session root.
- Carry `Worktree` and `Branch` on each agent in the projection.
- Show a shortened worktree path and the branch on each agent card, with the full path available on focus/hover and in the detail panel.

## Capabilities

### New Capabilities
- `worktree-labels`: attribution of git worktrees and branches to agents and their display on agent cards.

### Modified Capabilities
- None.

## Impact

- **Roadmap:** row 22, wave 3 (M3), capability `worktree-labels`.
- **Owner sub-agent:** `specwave-harness-adapter` (adapter, fixtures); `specwave-go-backend` (projection attribution in `internal/project/`); `specwave-frontend` (reducer mirror and card label).
- **Depends on:** `add-claude-code-adapter` (archived 2026-11-29), `add-crew-canvas` (merged, not yet archived); `add-claude-code-plugin` (archived 2026-11-29) for the hooks contract.
- **Covers:** FR-75, FR-13 (unknown fields stored raw), SEC-09, ADR-014.
- **Affected paths:** `internal/adapter/claudecode/` (incl. the `plugin/` contract test), `testdata/hooks/claude-code/2.1.334/`, `hooks/README.md` (one line, no registration), `internal/api/` (seam test, the 2.1.334 payloads in the NFR-01 load mix), `internal/project/`, `web/src/state/store.ts`, `web/src/components/AgentCard.tsx`, `web/src/components/AgentDetail.tsx`, `web/src/components/WorktreeLabel.tsx`, `testdata/sessions/worktree-*.events.jsonl`, `web/e2e/specs/add-worktree-labels.spec.ts` (with `web/e2e/playwright.add-worktree-labels.config.ts`, `web/e2e/add-worktree-labels.setup.ts`, `web/e2e/support/worktree-recordings.ts`).
- **SEC:** no — no new registration, no new response shape; a worktree payload that arrives gets `{}` like every observational hook.
- **Docs:** TRD FR-10 and ARCHITECTURE §10 unchanged (no registration, ADR-030); ARCHITECTURE §5 (`cwd` on tool and sub-agent events), §6 projection `Agent` (`worktree_source`, `worktree_removed` next to `worktree`, `branch`) and `Session` (`root`, the set-once attribution root, stage 5 round 1), §12 frontend tree (`WorktreeLabel.tsx`); RESEARCH §5.1 (**[verified]** worktree inputs on 2.1.334); `.claude/skills/specwave-hook-contract` (confirm the worktree events and fields from recorded fixtures). LOGO, README, CLAUDE.md: none (to verify by docs-keeper).
- **Hook registration (resolved):** not registered. ADR-030 (accepted 2026-11-28) and TRD FR-75 as amended say the plugin never registers `WorktreeCreate` or `WorktreeRemove`, so attribution comes from `cwd` (task 1.2). Claude Code reports no branch in any hook (RESEARCH §5.1 **[verified]**, 2.1.334), so Claude Code agents show a path without a branch.
- **User decision 2026-12-02 (accepted rewording of the spec delta):** requirement "Worktree lifecycle events" becomes "`worktree.create` and `worktree.remove` events, from any producer, set and mark an agent's worktree; a Claude Code `WorktreeCreate` or `WorktreeRemove` payload that arrives stays an `unknown_event` note answered with `{}` (ADR-030, FR-13)"; scenario "Six parallel agents" reads "its own shortened path, and the branch when one was reported". The scenario "Worktree created" now starts from a `worktree.create` event, and a scenario "Claude Code worktree payload" states the `unknown_event` half of the decided requirement.
- **Out of scope:** creating, switching, or removing worktrees (TRD §1.4); running `git` for branch discovery; the crew canvas layout itself (`add-crew-canvas`).
