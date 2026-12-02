# Claude Code 2.1.334 fixtures

A partial directory: only the payloads recorded on 2.1.334 for a shape 2.1.332 has no fixture for.
`2.1.332/` stays the full FR-10 set (TRD §9 tested version); `TestFixturesCoverFR10` requires
every fixture here to be listed in this table. Recording and anonymising rules: `../../README.md`.

## Sub-agent in a git worktree (`add-worktree-labels`, FR-75, 2026-12-02)

Recorded with `claude -p --model haiku --setting-sources project --strict-mcp-config` in a scratch
git repository outside this one, with a throwaway `--settings` file whose command hooks appended
stdin to a log (no `WorktreeCreate` or `WorktreeRemove` hook, ADR-030) and one custom agent
`wt-worker` (`--agents`, `tools: ["Bash"]`, `isolation: "worktree"`). The orchestrator called the
`Agent` tool once in the foreground with `isolation: "worktree"`; the sub-agent ran `pwd` and
`git branch --show-current`, and the orchestrator ran `pwd` itself. Claude Code created the worktree
at `<root>/.claude/worktrees/agent-<agentId>` on branch `worktree-agent-<agentId>` and removed it at
the end (no changes). The branch appears only in the model's text, never in a hook field. Agent id,
`tool_use_id` and `prompt_id` are as recorded.

| File | Session | What it shows |
|---|---|---|
| `session-start-worktree-root.json` | `…0013` | `SessionStart` with `cwd` the repository root (the session root) |
| `pre-tool-use-bash-main-root.json` | `…0013` | The orchestrator's own `Bash` call: `cwd` stays the root while a sub-agent works in a worktree |
| `pre-tool-use-agent-isolation-worktree.json` | `…0013` | `PreToolUse` for `Agent` with `tool_input.isolation` `"worktree"`; `cwd` is the root |
| `subagent-start-worktree.json` | `…0013` | `SubagentStart`: `cwd` is already the worktree `/workspace/project/.claude/worktrees/agent-<agentId>` |
| `pre-tool-use-bash-worktree.json` | `…0013` | The sub-agent's `PreToolUse`: `cwd` is the worktree |
| `post-tool-use-bash-worktree.json` | `…0013` | The sub-agent's `PostToolUse`: `cwd` is the worktree |
| `subagent-stop-worktree.json` | `…0013` | `SubagentStop`: `cwd` is the worktree; no worktree or branch field |
| `post-tool-use-agent-isolation-worktree.json` | `…0013` | `PostToolUse` for `Agent`: `tool_response` has no worktree path or branch field when the worktree had no changes |

## WorktreeCreate and WorktreeRemove inputs (`add-worktree-labels`, ADR-030, 2026-12-02)

The plugin never registers either hook (ADR-030); these payloads exist so the adapter's
`unknown_event` handling of a payload that does arrive is tested against real input (FR-13, user
decision 2026-12-02). Recorded with the same flags as above in a second scratch git repository,
with a throwaway `--settings` file that added a `WorktreeCreate` command hook (log stdin, run
`git worktree add -b rec-<name> <root>/.claude/worktrees/<name>`, print the path) and a
`WorktreeRemove` command hook (log stdin, `git worktree remove --force`). Session `…0014`: the
orchestrator called the `Agent` tool once with an `isolation: "worktree"` agent; session `…0015`:
the orchestrator called `EnterWorktree` (name `rec-wt`), ran `pwd`, then `ExitWorktree` (`remove`,
`discard_changes: true`). A sub-agent's worktree fired no `WorktreeRemove` (the reference: Claude
Code keeps a hook-made sub-agent worktree).

| File | Session | What it shows |
|---|---|---|
| `worktree-create-subagent.json` | `…0014` | `WorktreeCreate` for a sub-agent's worktree: only `name` (`agent-<agentId>`) besides the common fields; no `agent_id`, path, or branch; `cwd` is the root |
| `session-start-enter-worktree.json` | `…0015` | `SessionStart` with `cwd` the root (the session root for the next four) |
| `worktree-create-enter-worktree.json` | `…0015` | `WorktreeCreate` for `EnterWorktree`: `name` `rec-wt`, `cwd` the root |
| `post-tool-use-enter-worktree.json` | `…0015` | `PostToolUse` for `EnterWorktree`: the orchestrator's `cwd` is already the worktree; `tool_response.worktreePath` |
| `worktree-remove-exit-worktree.json` | `…0015` | `WorktreeRemove` for `ExitWorktree`: only `worktree_path`; `cwd` is still the worktree |
| `post-tool-use-exit-worktree.json` | `…0015` | `PostToolUse` for `ExitWorktree`: `cwd` back at the root |
