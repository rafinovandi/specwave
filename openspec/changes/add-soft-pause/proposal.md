# Proposal

## Why

Sometimes a person watching a sub-agent wants it to stop acting for a moment while they look at what it did, without killing the whole session (TRD §4.4). `continue: false` may stop the entire session (TRD R8), so v0.1 needs a pause that only ever denies.

## What Changes

- Add token-gated `PUT /v1/agents/{id}/pause` and `DELETE /v1/agents/{id}/pause`, behind `interaction.steer`.
- While an agent is paused, answer each of its `PreToolUse` hooks except `SubagentHandback` with `permissionDecision: "deny"` and the fixed reason `Paused from Specwave. Wait for the user to resume.`; the `SubagentHandback` `PreToolUse` passes (`{}`), so a paused auto-mode sub-agent still hands back its report.
- Lift a pause automatically after `interaction.pause_max_seconds` (default 600).
- Emit `agent.pause` and `agent.resume` events with `reason` `user` or `expired`.

## Capabilities

### New Capabilities
- `agent-pause`: a per-agent soft pause that can only deny tool calls and always lifts by itself.

### Modified Capabilities
- None.

## Impact

- **Owner:** `specwave-go-backend`; deny rendering with `specwave-harness-adapter`.
- **Depends on:** `add-steering-queue` (not yet archived).
- **Covers:** FR-6C, FR-6D, SEC-12, NFR-05; ARCHITECTURE §7.5, §8 Steering, §15 (forgotten pause), ADR-013; TRD R8.
- **Paths:** `internal/steer/` (pause flags), `internal/api/` (pause routes, PreToolUse branch), `internal/adapter/claudecode/` (deny rendering, `SubagentHandback` exemption), `internal/project/` (`Agent.Paused`), `testdata/sessions/`, `testdata/hooks/claude-code/2.1.333/` (recorded `SubagentHandback` payloads).
- **SEC:** yes — hook response (`permissionDecision: "deny"`). Stage 5 gate by `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Docs:** RESEARCH §5.8 and §9 (`SubagentHandback`, **[verified]**); TRD §5.8 FR-6C and §7.3 `interaction.pause_max_seconds` (verify); ARCHITECTURE §7.5 pause rule, §8 Steering pause routes, §15 forgotten-pause row (verify), §16 ADR-053 (soft pause and the `SubagentHandback` exemption, added by the docs-keeper sweep, task 7.1); `.claude/skills/specwave-hook-contract` (pause response shape, verify).
- **User decisions (2026-12-01):** (1) A pause never denies the `SubagentHandback` tool: its `PreToolUse` passes with `{}` (no deny, no note), so a paused sub-agent in auto mode still hands back its report. The delta spec says "each of its `PreToolUse` hooks except `SubagentHandback`"; ARCHITECTURE §7.5 and §15, RESEARCH §5.8 (**[verified]**, live hooks reference and a 2.1.333 recording), and `.claude/skills/specwave-hook-contract` record it; the exemption keys on the tool name in `internal/adapter/claudecode` only, tested with the recorded fixture `testdata/hooks/claude-code/2.1.333/pre-tool-use-subagent-handback.json`. (2) The TypeScript reducer half of task 4.1 (`agent.pause`/`agent.resume` and the `paused` lines of `agent.stop`/`session.end`) moves to `add-steer-composer-ui`.
- **Out of scope:** hard stop (`continue: false`, v0.2 pending R8); pause toggle UI (`add-steer-composer-ui`); pausing the orchestrator's prompt loop.
