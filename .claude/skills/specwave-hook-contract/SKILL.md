---
name: specwave-hook-contract
description: Claude Code hook request and response contract as Specwave uses it - which hook events are ingested, the payload fields the adapter reads, and the only response shapes Specwave may return (empty, {}, additionalContext, decision block, permissionDecision deny, PermissionRequest decision object). Load when touching internal/adapter, the hook endpoint, approvals, steering, hooks.json, or fixtures.
---

# Hook contract

Sources: `docs/RESEARCH.md` §5.1, §5.6, §5.8; `docs/ARCHITECTURE.md` §7.4, §7.5, §8, §10.
Re-check the live hooks reference (https://code.claude.com/docs/en/hooks) before relying on a
field that is not in a recorded fixture. Record every new payload as a fixture under
`testdata/hooks/claude-code/<version>/`.

## Ingested events (FR-10)

`SessionStart`, `SessionEnd`, `UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`,
`PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `TaskCreated`,
`TaskCompleted`, `PermissionRequest`, `Stop`, `Notification`. Also `WorktreeCreate`/`WorktreeRemove`
for FR-75. Anything else → `note` event with the raw payload (FR-13).

Common input fields: `session_id`, `transcript_path`, `cwd`, `permission_mode`, `agent_id`,
`agent_type`, `hook_event_name`. Tool events inside a sub-agent carry that sub-agent's `agent_id`.
No parent field exists (CC #100198): parent is inferred by the correlator (ARCH §7.2).

Useful per-event fields: Agent/Task `PreToolUse` → `tool_input.prompt`, `tool_input.subagent_type`,
`tool_use_id`; matching `PostToolUse` → `tool_response`; `SubagentStop` → `agent_transcript_path`;
`UserPromptExpansion` matcher = skill name.

## Allowed responses

| Situation | Body |
|---|---|
| Observational, nothing queued | `{}` |
| Malformed JSON / internal error | `{}` (and a `note` event) |
| Note queued, `PreToolUse`/`PostToolUse` | `{"hookSpecificOutput":{"hookEventName":"<event>","additionalContext":"Note from the user, sent through Specwave:\n<note verbatim>"}}` |
| Note queued, `SubagentStop`, first time for this agent | `{"decision":"block","reason":"Note from the user, sent through Specwave:\n<note>"}` |
| Paused agent, `PreToolUse` | `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Paused from Specwave. Wait for the user to resume."}}` |
| `PermissionRequest`, user decided | `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` or `{"behavior":"deny","message":"…"}` — `decision` is an **object** |
| `PermissionRequest`, no viewer / timeout / shutdown / error | empty body |

Forbidden everywhere: `updatedInput`, `continue: false`, `allow` from any path other than a human
dashboard decision. One note per response, oldest first.

## Timeouts (hooks.json)

Observational hooks: `timeout: 2`. `PermissionRequest`: `timeout: 150`, above `approval.hold_seconds`
(default 120). Hooks live in the plugin's own `hooks/hooks.json`, never on a marketplace entry.
URL is fixed `http://127.0.0.1:4777/v1/hooks/claude-code` (no env interpolation in `url`, R1);
`specwave hook` command forwarder is the fallback.

## Open points

- R7: does `additionalContext` for a sub-agent's hook land in that sub-agent? Spike
  `spike-hook-response-scope` decides. Fallback: deliver to the orchestrator, naming the target agent.
- R8: scope of `continue: false` in a sub-agent. Not used in v0.1.
