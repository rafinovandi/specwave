---
name: specwave-hook-contract
description: Claude Code hook request and response contract as Specwave uses it - which hook events are ingested, the payload fields the adapter reads, and the only response shapes Specwave may return (empty, {}, additionalContext, decision block, permissionDecision deny, PermissionRequest decision object). Load when touching internal/adapter, the hook endpoint, the specwave hook forwarder (internal/forward), approvals, steering, hooks.json or hooks.command.json, or fixtures.
---

# Hook contract

Sources: `docs/RESEARCH.md` §5.1, §5.6, §5.8; `docs/ARCHITECTURE.md` §7.4, §7.5, §8, §10; `docs/TRD.md` §7.1.
Re-check the live hooks reference (https://code.claude.com/docs/en/hooks) before relying on a
field that is not in a recorded fixture. Record every new payload as a fixture under
`testdata/hooks/claude-code/<version>/`.

## Ingested events (FR-10)

`SessionStart`, `SessionEnd`, `UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`,
`PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `TaskCreated`,
`TaskCompleted`, `PermissionRequest`, `Stop`, `Notification`. Also `WorktreeCreate`/`WorktreeRemove`
for FR-75. Anything else → `note` event with the raw payload (FR-13). `SessionStart` and `SessionEnd`
arrive through the `specwave hook` forwarder, all others as HTTP hooks (see Wiring below).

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
| Note queued, `SubagentStop` (first time for this agent) or `Stop` (orchestrator) | `{"decision":"block","reason":"Note from the user, sent through Specwave:\n<note>"}` |
| Paused agent, `PreToolUse` | `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Paused from Specwave. Wait for the user to resume."}}` |
| `PermissionRequest`, user decided | `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` or `{"behavior":"deny","message":"…"}` — `decision` is an **object** |
| `PermissionRequest`, no viewer / timeout / shutdown / error | empty body |

Forbidden everywhere: `updatedInput`, `continue: false`, `allow` from any path other than a human
dashboard decision. One note per response, oldest first. The forwarder also drops
`updatedPermissions` (SEC-12).

## Wiring and timeouts

Hooks live in the plugin's own `hooks/hooks.json`, never on a marketplace entry (ARCH §10).

- **`SessionStart` and `SessionEnd` are command hooks (ADR-028).** Claude Code 2.1.332 skips HTTP
  `SessionStart` hooks (only `command`/`mcp_tool`; `Setup` only `command`) and shows the user
  `SessionEnd hook [...] failed: connect ECONNREFUSED` for a failed HTTP `SessionEnd` (RESEARCH §5.1).
  `SessionStart`: one `async` command
  `"${CLAUDE_PLUGIN_ROOT}/bin/specwave" serve --detach --quiet </dev/null; "${CLAUDE_PLUGIN_ROOT}/bin/specwave" hook || true`
  (handlers of one event run in parallel, so both steps share one command; async hooks ignore
  `timeout`). `SessionEnd`: `"${CLAUDE_PLUGIN_ROOT}/bin/specwave" hook || true`, `timeout: 3`.
- **Every other event is HTTP.** Observational: `timeout: 2`. `PermissionRequest`: `timeout: 150`,
  above `approval.hold_seconds`
  (default 120, at most 140; a larger value is rejected at start, never clamped). URL is fixed
  `http://127.0.0.1:4777/v1/hooks/claude-code` (no env interpolation in `url`, R1).
- **`hooks/hooks.command.json` (any port):** the same 14 events, each one command hook
  `"${CLAUDE_PLUGIN_ROOT}/bin/specwave" hook || true` (`SessionStart` as in `hooks.json`); harness
  timeouts 3 s, and 160 s for `PermissionRequest`.
- **`specwave hook [--harness claude-code]` (TRD §7.1):** ≤ 1 MiB stdin; port from
  `.specwave/run/server.json` in the cwd; POSTs to `127.0.0.1` only (no proxy, no redirects, host in
  the file ignored). Budget 2 s, or `approval.hold_seconds` + 5 s for `PermissionRequest` (hold
  from `internal/config`, 120 on any config error or warning, clamped 1..140, so ≤ 145 s, inside
  160 s). Prints the reply only if 2xx and empty or exactly one
  JSON object that is a row of the table above for the payload's event (`{}` for any event); anything
  else (`continue`, `updatedInput`, `updatedPermissions`, `permissionDecision` allow/ask, legacy
  `approve`, extra keys, mismatched `hookEventName`) prints nothing. `server.json` and its dirs must be
  private (no symlink, FIFO, foreign owner, hard link, or group/other bits); read non-blocking within
  the deadline. Dials `127.0.0.1` only: a server bound to `::1` gets no forwarded hooks.
  Always exit 0; stderr only with `SPECWAVE_DEBUG=1`. Plain stdout from a `SessionStart` command hook
  becomes Claude context, so never print non-JSON.

## Open points

- R7, resolved on Claude Code 2.1.332 (spike `spike-hook-response-scope`, 28 Nov 2026):
  `additionalContext` for a sub-agent's `PreToolUse`/`PostToolUse` lands in that sub-agent only
  (foreground and background); the sibling and the orchestrator do not get it. **Delivery decision
  (ARCH §7.5, ADR-016): deliver each note directly to its target agent's own next hook, matched by
  `agent_id`. Relay through the orchestrator only when the user resends an expired note.**
  PreToolUse context arrives with the tool result, not before the call runs. A sub-agent that
  meets the pause `deny` may end its turn rather than wait.
- R8, resolved on 2.1.332: `continue: false` stops only the issuing sub-agent, silently. The tool
  call still runs, no `SubagentStop` fires, and the orchestrator sees `completed` with empty
  content. Still forbidden in v0.1 (ADR-013).
- Fixtures: `testdata/hooks/claude-code/2.1.332/`. 2.1.332 adds `prompt_id` (all but `SessionStart`),
  `effort` (tool, stop events), and `background_tasks`, `session_crons`, `last_assistant_message`,
  `stop_hook_active` (`SubagentStop`). A background Agent's result arrives as a `UserPromptSubmit`
  whose `prompt` is a `<task-notification>` block, which is not user input (RESEARCH §5.8).
