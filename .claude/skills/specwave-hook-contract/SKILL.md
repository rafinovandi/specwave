---
name: specwave-hook-contract
description: Claude Code hook request and response contract as Specwave uses it - which hook events are ingested, the payload fields the adapter reads, the only response shapes Specwave may return (empty, {}, additionalContext, decision block, permissionDecision deny, PermissionRequest decision object), and how the plugin wires them. Load when touching internal/adapter, the hook endpoint, the specwave hook forwarder (internal/forward), approvals, steering, hooks.json or hooks.command.json, the bin/ launchers, or fixtures.
---

# Hook contract

Sources: `docs/RESEARCH.md` §5.1, §5.6, §5.7, §5.8; `docs/ARCHITECTURE.md` §5, §7.4, §7.5, §8, §10, §13;
`docs/TRD.md` §7.1; `hooks/README.md`; `testdata/hooks/README.md` (recording, anonymising, `-update`).
Re-check the live hooks reference (https://code.claude.com/docs/en/hooks) before relying on a
field that is not in a recorded fixture. Record every new payload as a fixture under
`testdata/hooks/claude-code/<version>/`.

## Ingested events (FR-10)

`SessionStart`, `SessionEnd`, `UserPromptSubmit`, `UserPromptExpansion`, `PreToolUse`,
`PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `TaskCreated`,
`TaskCompleted`, `PermissionRequest`, `Stop`, `Notification`. Anything else → `note` of type
`unknown_event` with the raw payload; with capture off only its hash, length, and top-level key
names (FR-13). `SessionStart` and `SessionEnd` arrive through the `specwave hook` forwarder, all
others as HTTP hooks (`UserPromptSubmit` also has an `async` start command, below) (see Wiring below). A `WorktreeCreate`/`WorktreeRemove` payload that does arrive
stays an `unknown_event` note answered `{}` (`add-worktree-labels`, user decision 2026-12-02); the plugin never registers either event.

**Never register `WorktreeCreate` (ADR-030).** A `WorktreeCreate` hook replaces Claude Code's own
worktree creation: an HTTP hook must return `hookSpecificOutput.worktreePath`, and a failed hook or
a missing path makes creation fail. `WorktreeRemove` fires only for worktrees such a hook created, so
it is not registered either. Worktree labels (FR-75) come from the agent's `cwd`. Live reference
(checked 2026-12-02): `WorktreeCreate` input adds only `name` (a slug, no path), `WorktreeRemove` only
`worktree_path`; no hook input has a branch field (RESEARCH §5.1).

Common input fields: `session_id`, `transcript_path`, `cwd`, `permission_mode`, `agent_id`,
`agent_type`, `hook_event_name`, and in the live reference also `prompt_id`, `scratchpad_dir`
(2.1.257+), `effort` (RESEARCH §5.1; the adapter ignores these three). Tool events inside a sub-agent
carry that sub-agent's `agent_id`. No parent field exists (CC #100198): parent is inferred by the
correlator (ARCH §7.2). No payload carries the Claude Code version: command hooks inherit
`AI_AGENT=claude-code_<maj>-<min>-<patch>_harness` (undocumented), parsed by
`claudecode.VersionFromAgentEnv`; the forwarder sends it as `X-Specwave-Harness-Version` (digits and
dots, at most 64 bytes; `claudecode.VersionFromEnviron`) and the handler sets
`adapter.Meta.HarnessVersion` (ADR-033, ADR-042). HTTP hooks send `User-Agent: axios/<ver>`.

## Adapter mapping as shipped (`internal/adapter/claudecode`, ARCH §5, §13)

Harness field names stay in `internal/adapter/` (`internal/archtest` fails on them in non-test Go
string literals elsewhere). `agent.id` = `agent_id`, else `main`; `agent.type` = `agent_type`. A bad
`session_id`/`agent_id`, `agent_id: "main"`, or a `SubagentStart`/`SubagentStop` with no `agent_id`
→ `invalid_identifier` note on `main`. Not JSON → `decode_error` note. `ts` = ingest time, ms, UTC.

| Event | Kind | Fields read → neutral keys |
|---|---|---|
| `SessionStart` | `session.start` (+ `version_warning` note below 2.1.307) | `cwd`, `permission_mode`, `source`, `transcript_path`, `model` (also `agent.model`) |
| `SessionEnd` | `session.end` | `cwd`, `reason` |
| `UserPromptSubmit` | note `user_prompt` | `prompt` → `prompt`, `prompt_hash`, `prompt_len`; for the orchestrator the checked `transcript_path` (left out silently when it fails the shape check) |
| `UserPromptSubmit`, prompt starts with `<task-notification>` (ids read outside `<result>` only) | note `task_notification` (never user input) | tags `task-id` → `child_id`, `tool-use-id` → `call_id`, `status`, `summary`, `result` → `text`; for the orchestrator the checked `transcript_path` |
| `UserPromptExpansion` | note `skill` | `command_name` → `skill`, `expansion_type` → `expansion`, `command_source` → `source`, `command_args` → `args`, `prompt` |
| `PreToolUse` / `PostToolUse` / `PostToolUseFailure` | `tool.pre` / `tool.post` / `tool.fail` | `cwd` (clean absolute only, FR-75), `tool_name` → `tool`, `tool_use_id` → `call_id`, `tool_input` → `input` + `summary`, `tool_response` → `output`, `duration_ms`, `error`, `is_interrupt` → `interrupted`; for `Edit`, `Write`, `MultiEdit` (`file_path`) and `NotebookEdit` (`notebook_path`) also `file` (ADR-077; responses unchanged) |
| Agent/Task tool, extra | same | `tool_input.subagent_type` → `child_type`, `.run_in_background` → `background`, `.prompt` → `prompt*`; post: `tool_response.agentId` → `child_id`, `.status` → `status` (`async_launched` for background) |
| `SubagentStart` | `agent.spawn` | `cwd`, derived `transcript_path` (`<session>/subagents/agent-<id>.jsonl`) |
| `SubagentStop` | `agent.stop` (`exit: "done"`) | `cwd`, `agent_transcript_path` → `transcript_path`, `stop_hook_active` → `resumed`, `background_tasks` → `background_count`, `last_assistant_message` → `text` |
| `TaskCreated` / `TaskCompleted` | `task.created` / `task.completed` | `task_id`, `task_subject` → `subject`, `task_description` → `text` |
| `PermissionRequest` | `approval.request` | `request_id` = event id (no `tool_use_id` sent), `tool_name` → `tool`, `tool_input.command` → `command`, `tool_input` → `input` + `summary` |
| `Stop` | note `turn_end` | `stop_hook_active` → `resumed`, `background_tasks` → `background_count`, `last_assistant_message` → `text`; for the orchestrator the checked `transcript_path` |
| `Notification` | note `notification` | `notification_type` → `category`, `message` → `text` |

`Workflow` runs (recorded 2.1.332, `testdata/hooks/claude-code/2.1.332/workflow-*.json`, RESEARCH §5.2,
TRD R11): `Workflow` fires `PreToolUse`/`PostToolUse` like any tool; the `PostToolUse` `tool_response`
has `status`, `taskId`, `taskType`, `workflowName`, `runId`, `summary`, `transcriptDir`, `scriptPath`.
Workflow agents fire `SubagentStart`/`SubagentStop` (`agent_type` `workflow-subagent`, or the script's
`agentType`) with no run field; the run id is only in the `SubagentStop` `agent_transcript_path`
(`<session>/subagents/workflows/<runId>/agent-<id>.jsonl`, which the adapter accepts as a transcript path
and maps to `workflow_run_id` + `workflow_link: explicit` on `agent.stop`). The `Workflow` `PostToolUse`
also gives `workflow.run` (`launched`, or `failed` with `error`); `runId`, `taskId`, `workflowName`,
`summary`, `scriptPath` map to neutral keys and stay in the adapter. The run end is a `task_notification`
(`completed` or `failed`); `background_tasks` entries have `type` `workflow` and their ids go out as
`workflow_task_ids` on `Stop`/`SubagentStop`. A syntax-error script fires no hook; a cloud
`remote_launched` run has no `runId`, so no run card. Hook answers are unchanged (`{}`). ADR-059.

Summary keys tried in `tool_input`: `command`, `file_path`, `notebook_path`, `url`, `pattern`,
`path`, `query`, `description` (Agent: `description`, `subagent_type`); five of these are from the
reference only, not a fixture. Capture off (`Options.CaptureContent` false, the zero value):
`input`, `output`, `error`, `prompt`, `command`, `subject`, `text`, `args`, `raw`, `raw_text`, `file` become
`K_hash` + `K_len`; `prompt_hash`/`prompt_len` always kept; `summary` = tool name. Hashes are
HMAC-SHA-256 under `Options.HashKey` (per store; empty or < 32-byte key → no hash). Content capped at 64 KiB
encoded. `cwd` and transcript paths kept only if absolute and clean (`transcript_rejected: true`
otherwise); `agent_type`, `model`, `tool`, `call_id` printable, ≤ 128 chars. `raw_ref` =
`hook:<event>#<16 hex of body HMAC>`. `Permission` extracts session, agent, tool, and command of a `PermissionRequest`; `Decision`
renders only a human `allow` or `deny` (empty `By` or any other outcome is refused), else an empty
body (`add-approval-broker`, ADR-049).

## Allowed responses

| Situation | Body |
|---|---|
| Observational, nothing queued | `{}` |
| Malformed JSON / internal error / full queue / oversize body / unknown harness | `{}` (and a `note` event: `decode_error`, `pipeline_error`, `queue_full`, `hook_oversize`, `unknown_harness`); an empty body for `PermissionRequest` |
| Note queued, `PreToolUse`/`PostToolUse` | `{"hookSpecificOutput":{"hookEventName":"<event>","additionalContext":"Note from the user, sent through Specwave:\n<note verbatim>"}}` |
| Note queued, `SubagentStop` (first time for this agent) or `Stop` (orchestrator) | `{"decision":"block","reason":"Note from the user, sent through Specwave:\n<note>"}` |
| Paused agent, `PreToolUse`, any tool but `SubagentHandback` (wins over a queued note, which stays queued; a paused agent's `PostToolUse` gets `{}` and its `SubagentStop` is never blocked) | `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"Paused from Specwave. Wait for the user to resume."}}`: the reason is the constant `adapter.PauseReason`; `Adapter.Pause(e)` takes no text, and the output guard and forwarder (`claudecode.ResponseAllowed`) refuse a deny with any other reason |
| Paused agent, `PreToolUse` of `SubagentHandback` (an auto-mode sub-agent delivering its report, 2.1.271+; a repeated deny ends it without the report) | `{}`, no note; the agent stays paused and its notes stay queued (user decision 2026-12-01; the tool name is checked only in `internal/adapter/claudecode`, `pauseExempt`, fixture `2.1.333/pre-tool-use-subagent-handback.json`) |
| `PermissionRequest`, user decided | `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}` or `{"behavior":"deny","message":"…"}` — `decision` is an **object** |
| `PermissionRequest`, no viewer / timeout / last viewer left / harness gone / shutdown / error | empty body (recorded as `approval.decision` `expired` or `released`) |

Only `Broker.Hold` answers a `PermissionRequest`; the handler never asks the responders (SEC-07). The
deny `message` is optional. The decision route is `POST /v1/approvals/{id}/decision` (`200`, `400`,
`401`, `404`, `409`).

Forbidden everywhere: `updatedInput`, `continue: false`, `allow` from any path other than a human
dashboard decision. One note per response, oldest first. The forwarder also drops
`updatedPermissions` (SEC-12). The handler has the same output guard (`api.Responder`, ADR-041): a
responder body is sent only if `claudecode.ResponseAllowed` accepts it for the event; anything else
becomes `{}` (empty for `PermissionRequest`) and a `response_rejected` note. A non-loopback peer gets
`403` (the second 403 case besides the Host/Origin guard).

## Wiring and timeouts

Hooks live in the plugin's own `hooks/hooks.json`, never on a marketplace entry (ARCH §10).
`hooks/README.md` records the hooks-reference date and the facts relied on; the Go tests in
`internal/adapter/claudecode/plugin` check `hooks.json` against FR-10 and that record.

- **`SessionStart` and `SessionEnd` are command hooks (ADR-028).** Claude Code 2.1.332 skips HTTP
  `SessionStart` hooks (only `command`/`mcp_tool`; `Setup` only `command`) and shows the user
  `SessionEnd hook [...] failed: connect ECONNREFUSED` for a failed HTTP `SessionEnd` (RESEARCH §5.1).
  No HTTP hook on `SessionStart`, `Setup`, or `SessionEnd`. Both commands start with
  `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null;` so `serve` and `hook` use the
  project's `server.json` after the session changed directory. `$CLAUDE_PROJECT_DIR` is read by the
  shell from the environment. Claude Code 2.1.332 substitutes both `${CLAUDE_PLUGIN_ROOT}` and
  `$CLAUDE_PLUGIN_ROOT` into the command text (RESEARCH §5.1), so the quote guarantee covers the
  project dir only; the plugin root is Claude Code's cache path (risk: a home path with a `"`). Never
  write `${...}`; the tests reject `${`.
  `SessionStart`: one `async` command, that prefix, then
  `"$CLAUDE_PLUGIN_ROOT/bin/specwave" serve --detach --quiet </dev/null; "$CLAUDE_PLUGIN_ROOT/bin/specwave" hook || true`
  (handlers of one event run in parallel, so both steps share one command; `</dev/null` leaves the
  payload for `hook`; async hooks ignore `timeout`). `SessionEnd`: the prefix, then
  `"$CLAUDE_PLUGIN_ROOT/bin/specwave" hook || true`, `timeout: 3` (`SessionEnd` hooks share a 1.5 s
  budget raised to the highest per-hook timeout). Every command ends in `|| true`: the launcher passes
  the binary's exit code through.
- **Launcher (`bin/specwave`, `bin/specwave.ps1`; ARCH §10, ADR-029).** Prints nothing on stdout
  (plain `SessionStart` stdout becomes Claude context). For `hook` it never downloads, discards all
  stderr unless `SPECWAVE_DEBUG=1`, and exits 0 even if the binary cannot start; it never reads stdin.
  Any failure: exit 0. Keeps only absolute `PATH` entries; a `PATH` candidate gets about 1 s for
  `version`; the cache is used only if its dirs are real, user-owned, not group/other writable, and a cached binary
  is `0700`, user-owned, not group/other writable (else deleted, never run; a looser unwritable one is tightened, ADR-069);
  `curl -q`. On Windows the shell-form commands need Git Bash; without it they run in PowerShell and fail (the start command on every prompt).
- **First-prompt start (ADR-075).** `UserPromptSubmit` has a second handler after its HTTP hook: an
  `async` command, the same `$CLAUDE_PROJECT_DIR` prefix, then
  `"$CLAUDE_PLUGIN_ROOT/bin/specwave" serve --detach --quiet </dev/null >/dev/null 2>&1 || true`, keys
  `type`, `command`, `async` only. No `once` (Claude Code ignores it in plugin hooks, verified 2026-12-10):
  it runs every prompt, and `serve --detach` attaches to a same or newer server and replaces an older
  one by the verified `stop` path (ADR-083; a failed stop attaches, silent). It often overlaps the async `SessionStart` start;
  `serve` serializes starts of one project with an OS lock on `.specwave/run/serve.lock`, so the overlap
  leaves one server on any port, 0 included (ARCH §9); a file system without advisory locks (`ENOTSUP`,
  `ENOLCK`, …) starts unlocked rather than fail. It forwards nothing and prints nothing. It starts a
  server for a session whose `SessionStart` never ran (plugin installed mid-session), and restarts one
  stopped with `specwave stop` or crashed on the next prompt (disable the plugin to keep it off). While no server
  listens, Claude Code may show a non-blocking `hook failed (ECONNREFUSED)` notice per HTTP hook; no
  field hides it, and the agent is never blocked or altered (FR-06).
- **Every other event is HTTP.** Observational: `timeout: 2`. `PermissionRequest`: `timeout: 150`,
  above `approval.hold_seconds`
  (default 120, at most 140; a larger value is rejected at start, never clamped). URL is fixed
  `http://127.0.0.1:4777/v1/hooks/claude-code` (no env interpolation in `url`, R1).
- **`hooks/hooks.command.json` (any port):** the same 14 events, each one command hook
  `"$CLAUDE_PLUGIN_ROOT/bin/specwave" hook || true` (`SessionStart` runs `serve` then `hook`, as in
  `hooks.json`; `UserPromptSubmit` adds the `async` start command after its forwarder); harness timeouts 3 s, and 160 s for `PermissionRequest`. Every command carries the same
  `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null;` prefix as `hooks.json`.
- **`specwave hook [--harness claude-code]` (TRD §7.1):** ≤ 1 MiB stdin; port and pid from
  `.specwave/run/server.json` in the cwd, sent only while that pid is a running process of the same
  user (macOS `kern.proc.pid` sysctl and Linux `/proc/<pid>/status`: found, not a zombie, real and effective uid equal to the caller's, root included, ADR-071; other Unix `kill(pid, 0) == nil`, `EPERM` refused, a zombie and, for root, another user's process pass; Windows running + token user SID equal; no,
  zero, negative, or > 2147483647 pid refused before any system call; ADR-066; `serve`, `stop`, `status`, `doctor` use the same check on Unix), else nothing sent, exit 0; POSTs to `127.0.0.1` only (no proxy, no redirects, host in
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
  `agent_id`. Relay through the orchestrator only when the user resends an expired note.** Built by
  `add-steering-queue` with no `steer.delivery` key (ADR-050): direct is hard-wired.
  PreToolUse context arrives with the tool result, not before the call runs. A sub-agent that
  meets the pause `deny` may end its turn rather than wait.
- R8, resolved on 2.1.332: `continue: false` stops only the issuing sub-agent, silently. The tool
  call still runs, no `SubagentStop` fires, and the orchestrator sees `completed` with empty
  content. Still forbidden in v0.1 (ADR-013).
- Fixtures: `testdata/hooks/claude-code/2.1.332/` (24, every FR-10 event), goldens in its `golden/`
  (`go test ./internal/adapter/claudecode -run Golden -update`). 2.1.332 adds `prompt_id` (all but
  `SessionStart`), `effort` (tool, permission, stop events), `scratchpad_dir` (interactive), and
  `background_tasks`, `session_crons`, `last_assistant_message`, `stop_hook_active` (`SubagentStop`,
  `Stop`). A background Agent's result arrives as a `UserPromptSubmit` whose `prompt` is a
  `<task-notification>` block, which is not user input (RESEARCH §5.8). `Notification` fires only in
  interactive sessions, not under `claude -p`.
- `testdata/hooks/claude-code/2.1.334/` is partial (`add-worktree-labels`): an `isolation: "worktree"`
  sub-agent's `SubagentStart`, `PreToolUse`, `PostToolUse`, `SubagentStop` all carry `cwd` =
  `<root>/.claude/worktrees/agent-<agentId>`; the orchestrator's stay at the root; the `Agent` call has
  `tool_input.isolation: "worktree"`; no branch anywhere (branch `worktree-agent-<agentId>` only in
  model text). Also recorded through a throwaway hook (`worktree-*.json`, sessions `…0014`/`…0015`):
  `WorktreeCreate` has only `name` (`agent-<agentId>` for a sub-agent, no `agent_id`), `WorktreeRemove`
  only `worktree_path` (fired by `ExitWorktree`, not when a sub-agent ends); the orchestrator's
  `EnterWorktree`/`ExitWorktree` move its own `cwd` into the worktree and back. Both payloads stay
  `unknown_event` notes answered `{}` (user decision 2026-12-02); the plugin contract test exempts
  these two events from "every recorded event is registered" (`neverRegistered`).
- `testdata/hooks/claude-code/2.1.333/` is partial (listed in its `README.md`; `TestFixturesCoverFR10`
  requires the full FR-10 set only in `2.1.332/`): `pre-`/`post-tool-use-subagent-handback.json`,
  recorded in auto mode (`permission_mode: "auto"`), `tool_input.message` = the report,
  `tool_response` `{"success": true, "message": "Report delivered to your caller."}`. On 2.1.333 a
  repeated deny gave four attempts, a `SubagentStop` after each, then a task notification saying no
  report was delivered (RESEARCH §5.8).
