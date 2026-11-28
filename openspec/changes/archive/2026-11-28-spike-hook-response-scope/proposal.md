# Proposal

## Why

Two load-bearing claims are unverified (RESEARCH.md §5.8, §9; TRD R7, R8): whether `additionalContext` returned to a sub-agent's tool hook lands in that sub-agent's own conversation, and what `continue: false` stops inside a sub-agent. Steering (FR-67…FR-6C) and the deferred hard stop depend on the answers, so M0 must settle them by experiment before any steering code is written.

## What Changes

- A throwaway local plugin with command hooks that log payloads and return fixed responses for `PreToolUse`, `PostToolUse`, `SubagentStop`.
- Experiments run against the current Claude Code release, results recorded as **[verified]** in RESEARCH.md.
- Doc updates: TRD R7/R8, ARCHITECTURE §7.5 and ADR-012/013, and a decision on steering delivery (direct to sub-agent vs. relay through orchestrator).
- Recorded hook payloads saved as the first fixtures for `add-claude-code-adapter`.
- No product code. No spec change, so `skip_specs: true`.

## Capabilities

### New Capabilities
<!-- none: research spike -->

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-harness-adapter`
- **Depends on:** — (independent of every other change)
- **SEC:** no (no shipped code; the rig is throwaway)
- **Covers:** TRD M0 spikes, R7, R8; RESEARCH.md §5.8, §9; ADR-012, ADR-013
- **Affected paths:** `docs/RESEARCH.md`, `docs/TRD.md`, `docs/ARCHITECTURE.md`, `testdata/hooks/claude-code/<version>/` (recorded payloads); the throwaway plugin lives outside the repo or under a scratch directory and is not committed
- **Blocks:** `add-steering-queue` design depends on the delivery decision
- **Docs:** RESEARCH.md §5.8 (table rows), §9 (not-yet-verified list); TRD R7, R8 (§13), §9 tested column (Claude Code version), §5.8 `interaction.steer` note; ARCHITECTURE §7.5 "Open point" and ADR-012, ADR-013 (§16); `.claude/skills/specwave-hook-contract` "Open points".
- **Non-TRD additions:** none.
- **Out of scope:** the steer queue and pause (`add-steering-queue`, `add-soft-pause`), the adapter normaliser (`add-claude-code-adapter`, which consumes the recorded payloads).
