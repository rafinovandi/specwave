# Proposal

## Why

Claude Code workflows (the `Workflow` tool, watched with `/workflows`) run many sub-agents in the background, and users want to see them in the crew view. The official docs (read 2026-11-30: `code.claude.com/docs/en/workflows.md`, `hooks.md`, `agent-sdk/typescript.md`) document the `Workflow` tool's input and output and the sub-agent hooks. They do not say whether workflow agents fire `SubagentStart`/`SubagentStop` in the parent session, what the `Workflow` `tool_response` looks like in a hook, or how a run's end shows up. `add-workflow-runs` cannot be specified with confidence until these are answered by experiment, as `spike-hook-response-scope` did for R7 and R8.

## What Changes

- A throwaway local plugin with command hooks that log every payload (no response changes), run against the current Claude Code release.
- Experiments with a small saved workflow (two phases, three agents, one `parallel()` and one `pipeline()`), one run that fails its syntax check, and one run alongside a plain `Agent` call.
- Results recorded as **[verified]** in RESEARCH.md, with the Claude Code version and date.
- Anonymised payloads saved as fixtures under `testdata/hooks/claude-code/<version>/workflow-*.json` for `add-workflow-runs`.
- No product code. No spec change, so `skip_specs: true`.

## Capabilities

### New Capabilities
<!-- none: research spike -->

### Modified Capabilities
<!-- none -->

## Impact

- **Roadmap:** new row 39, wave 2 (M2), added by this proposal. Capability: none (`skip_specs`).
- **Owner sub-agent:** `specwave-harness-adapter`.
- **Depends on:** none. It reads only Claude Code's hook payloads, so it does not wait for `add-hook-ingest` or any other change.
- **Blocks:** `add-workflow-runs` (row 40), whose spec and design rest on the answers.
- **Covers:** TRD R2 (parent inference for a new spawn path) and a new risk row for workflow visibility; RESEARCH §5.2 (sub-agent correlation), §9 (not-yet-verified list). Prepares FR-36 and FR-37, which `add-workflow-runs` adds to the TRD (user decision 2026-11-30: P1, in v0.1).
- **Affected paths:** `docs/RESEARCH.md`, `docs/TRD.md` (§13 risk row, §9 tested version), `testdata/hooks/claude-code/<version>/` (recorded payloads, `README.md` there). The rig lives in the session scratchpad and is never committed.
- **SEC:** no. No shipped code; the rig only logs and returns an empty body.
- **Docs:** RESEARCH §5.2 and §9 (new **[verified]** rows: `Workflow` hook visibility, workflow agents and `SubagentStart`, `background_tasks` entries, run end signal); TRD §13 new risk row (workflow agents cannot be linked to a run without a harness field) and §9 tested version if a new fixture version is recorded; `.claude/skills/specwave-hook-contract` (payload fields for `Workflow`, if any are relied on later). ARCHITECTURE, LOGO, README, CLAUDE.md: none (docs-keeper verifies).
- **Non-TRD additions:** none. The spike adds no endpoint, config key, event kind or CLI command.
- **Out of scope:** recognising `Workflow` in the adapter, the projection and the canvas group (`add-workflow-runs`); reading `transcriptDir` or run files under `~/.claude/projects/`, whose format is not documented (ruled out by the CLI/hook-only constraint); starting, stopping or resuming workflows from Specwave (attach, never own).
