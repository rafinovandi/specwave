# Claude Code 2.1.333 fixtures

A partial directory: only the payloads recorded on 2.1.333 for a shape 2.1.332 has no fixture for.
`2.1.332/` stays the full FR-10 set (TRD §9 tested version); `TestFixturesCoverFR10` requires
every fixture here to be listed in this table. Recording and anonymising rules: `../../README.md`.

## `SubagentHandback` (`add-soft-pause`, 2026-12-01)

Recorded with `claude -p --model haiku --permission-mode auto --setting-sources project
--strict-mcp-config` and a throwaway log-only plugin loaded by `--plugin-dir`; the orchestrator
spawned one `general-purpose` sub-agent (auto mode made the `Agent` call background,
`status: "async_launched"`) that ran one `echo` and handed its report back through the
`SubagentHandback` tool, which Claude Code provides in auto mode (2.1.271+). Agent id,
`tool_use_id` and `prompt_id` are as recorded.

| File | Session | What it shows |
|---|---|---|
| `pre-tool-use-subagent-handback.json` | `…0012` | `PreToolUse` with `tool_name` `SubagentHandback`, the sub-agent's `agent_id`, `permission_mode` `auto`, and the report in `tool_input.message`. The soft pause never denies this call (add-soft-pause, user decision 2026-12-01) |
| `post-tool-use-subagent-handback.json` | `…0012` | `PostToolUse` for the same call: `tool_response` `{"success": true, "message": "Report delivered to your caller."}` |
