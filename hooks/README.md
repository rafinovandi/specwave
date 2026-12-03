# hooks.json

`hooks.json` wires Claude Code to the local Specwave server. JSON has no comments, so the facts behind it are recorded here. `internal/adapter/claudecode/plugin` checks `hooks.json` against this file.

## Reference

- Hooks reference: https://code.claude.com/docs/en/hooks
- Plugin references: https://code.claude.com/docs/en/plugins-reference, https://code.claude.com/docs/en/plugins/marketplace-reference.md
- Checked: 2026-11-28, against Claude Code 2.1.332
- Recorded payloads: `testdata/hooks/claude-code/2.1.332/`

## Events in the hooks reference

Checked 2026-11-28. The reference lists 34 events:

`SessionStart` `Setup` `UserPromptSubmit` `UserPromptExpansion` `PreSkillShellCommand` `PreToolUse` `PermissionRequest` `PermissionDenied` `PostToolUse` `PostToolUseFailure` `PostToolBatch` `Notification` `MessageDisplay` `SubagentStart` `SubagentStop` `TaskCreated` `TaskCompleted` `Stop` `StopFailure` `TeammateIdle` `InstructionsLoaded` `ConfigChange` `CwdChanged` `DirectoryAdded` `FileChanged` `WorktreeCreate` `WorktreeRemove` `PreCompact` `PostCompact` `PreModelSwitch` `PostModelSwitch` `Elicitation` `ElicitationResult` `SessionEnd`

## Events registered

The FR-10 list, one handler each. `SessionStart` and `SessionEnd` are command hooks through the `specwave hook` forwarder (ADR-028). Every other event is an HTTP hook to `http://127.0.0.1:4777/v1/hooks/claude-code`.

| Event | Handler | `timeout` (s) |
|---|---|---|
| `SessionStart` | command, `async` | none |
| `SessionEnd` | command | 3 |
| `UserPromptSubmit` | http | 2 |
| `UserPromptExpansion` | http | 2 |
| `PreToolUse` | http | 2 |
| `PostToolUse` | http | 2 |
| `PostToolUseFailure` | http | 2 |
| `SubagentStart` | http | 2 |
| `SubagentStop` | http | 2 |
| `TaskCreated` | http | 2 |
| `TaskCompleted` | http | 2 |
| `PermissionRequest` | http | 150 |
| `Stop` | http | 2 |
| `Notification` | http | 2 |

The two commands:

- `SessionStart`: `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null; "$CLAUDE_PLUGIN_ROOT/bin/specwave" serve --detach --quiet </dev/null; "$CLAUDE_PLUGIN_ROOT/bin/specwave" hook || true`
- `SessionEnd`: `[ -z "$CLAUDE_PROJECT_DIR" ] || cd "$CLAUDE_PROJECT_DIR" 2>/dev/null; "$CLAUDE_PLUGIN_ROOT/bin/specwave" hook || true`

`hooks.command.json` is the opt-in variant that routes every event through the forwarder. It registers the same events with the same matchers, every command carries the same `$CLAUDE_PROJECT_DIR` prefix, and its `SessionStart` and `SessionEnd` commands are identical to the ones above.

## Facts the file relies on

- Claude Code 2.1.332 does not run HTTP hooks on `SessionStart` ("HTTP hooks are not supported for SessionStart"), so an HTTP `SessionStart` hook is never sent. A failed `SessionEnd` HTTP hook prints `SessionEnd hook [...] failed: connect ECONNREFUSED` to the user. Both events therefore use command hooks (stage 4, 2026-11-28; ADR-028). No HTTP hook may be registered on `SessionStart`, `Setup`, or `SessionEnd`.
- Handlers that match one event run in parallel, in no fixed order. Starting the server and forwarding the event are therefore one command: `serve --detach` returns once `/healthz` answers, then `hook` posts the payload. `</dev/null` keeps `serve` off stdin, so the payload is still there for `hook`.
- Command hooks receive `CLAUDE_PROJECT_DIR` in their environment. Both commands `cd` to it when it is set, so `serve` and `hook` use the project's `.specwave/run/server.json` even after the session has changed directory. The variable is read with `$CLAUDE_PROJECT_DIR`, not `${CLAUDE_PROJECT_DIR}`. Claude Code substitutes the braced form into the string as text, while the shell reads the plain form from the environment, inside quotes.
- The launcher path is written `"$CLAUDE_PLUGIN_ROOT/bin/specwave"`, but Claude Code 2.1.332 substitutes both `${CLAUDE_PLUGIN_ROOT}` and the unbraced `$CLAUDE_PLUGIN_ROOT` into the command text before the shell runs it: the debug log shows the plugin path already filled in, while `$CLAUDE_PROJECT_DIR` stays literal (2026-11-29). Only `$CLAUDE_PROJECT_DIR` is read by the shell from the environment, so the guarantee that a quote cannot break the command covers the project directory only. The plugin root is Claude Code's own cache path under the user's home, so the remaining risk is a home directory whose path contains a double quote. The contract tests reject `${` in the commands.
- HTTP hook fields used: `type`, `url`, `timeout` (seconds). The reference documents environment interpolation for `headers` (through `allowedEnvVars`) and not for `url`, so the port of the HTTP hooks is fixed at 4777 (TRD R1). Only the forwarder follows another port.
- A matcher that is omitted matches every occurrence. No group sets one.
- An HTTP hook that cannot connect, times out, or gets a non-2xx answer is a non-blocking error: the action goes ahead. No hook sets `onFailure`.
- Plain-text stdout of a `SessionStart` command hook becomes context for Claude. The launcher and `serve --quiet` print nothing on stdout, and the forwarder prints only a contract-shaped JSON reply.
- The `SessionStart` command hook is `async`: Claude Code does not wait for it, so a first-run download does not delay the session, and `timeout` would not apply. The launcher bounds its own download time.
- `SessionEnd` hooks share a 1.5 s budget by default, raised to the highest per-hook `timeout` (3 s here). For `hook` the launcher never downloads and prints nothing unless `SPECWAVE_DEBUG=1`.
- A shell-form command hook runs through `sh -c` on macOS and Linux and through Git Bash on Windows, where the launcher hands over to `bin/specwave.ps1`. On Windows without Git Bash it runs in PowerShell and fails: silently for the async `SessionStart`, as a non-blocking hook error for `SessionEnd`.
- `WorktreeCreate` is not registered: an HTTP `WorktreeCreate` hook must return `hookSpecificOutput.worktreePath`, and a hook that fails or returns no path makes worktree creation fail.
- `WorktreeRemove` is not registered either: it fires only for worktrees a `WorktreeCreate` hook made. The `WorktreeCreate` and `WorktreeRemove` payloads in `testdata/hooks/claude-code/2.1.334/` were recorded with a throwaway hook only to test that the adapter keeps such a payload an `unknown_event` note (`add-worktree-labels`); the contract test exempts these two events from its rule that every recorded event is registered, and fails if either is registered.
- Plugin `bin/` is on the Bash tool's `PATH`, after the user's own entries. The launcher skips its own directory, and relative entries, when it looks for a binary on `PATH`.
