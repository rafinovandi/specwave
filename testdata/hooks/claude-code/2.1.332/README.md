# Claude Code 2.1.332 fixtures

Recorded on Claude Code 2.1.332 with throwaway log-only plugins loaded by `--plugin-dir`
(`../../README.md` has the recording and anonymising rules). The 24 FR-10 payloads come from
`spike-hook-response-scope` and `add-claude-code-adapter` (sessions `…0001` to `…0007`).

## Workflow runs (`spike-workflow-hooks`, 2026-12-01)

Recorded with `claude -p --model haiku --setting-sources project --strict-mcp-config` and saved
scratch workflows run through the `Workflow` tool. Agent ids, `tool_use_id`, `prompt_id`, task
ids (`w…`) and run ids (`wf_…`) are as recorded.

| File | Session | What it shows |
|---|---|---|
| `workflow-pre-tool-use.json` | `…0008` | `PreToolUse` for `Workflow`: `tool_input` is only what the model sent (`name`) |
| `workflow-post-tool-use.json` | `…0008` | `PostToolUse` for `Workflow`: `tool_input` gains `script`; `tool_response` has `status` `async_launched`, `taskId`, `taskType` `local_workflow`, `workflowName`, `runId`, `summary`, `transcriptDir`, `scriptPath` |
| `workflow-subagent-start.json` | `…0008` | `SubagentStart` of a workflow agent: `agent_type` `workflow-subagent`, no run, phase or label field |
| `workflow-pre-tool-use-bash-agent.json` | `…0008` | a tool call inside a workflow agent carries that agent's `agent_id` |
| `workflow-subagent-stop.json` | `…0008` | `SubagentStop` of a workflow agent: `agent_transcript_path` is `<session>/subagents/workflows/<runId>/agent-<agent_id>.jsonl` |
| `workflow-stop-background-tasks.json` | `…0008` | main `Stop` while the run is going: `background_tasks` entry `type` `workflow`, `id` = `taskId`, `name` = `workflowName` |
| `workflow-user-prompt-submit-task-notification.json` | `…0008` | run end: `<task-notification>` with `<task-id>` = `taskId`, `<tool-use-id>` = the `Workflow` call, `<status>completed</status>` |
| `workflow-user-prompt-submit-task-notification-failed.json` | `…0009` | run end after the script throws: `<status>failed</status>`, no `<result>` |
| `workflow-stop-background-tasks-mixed.json` | `…0010` | `background_tasks` with a background `Agent` (`type` `subagent`) and a workflow at once |
| `workflow-subagent-stop-typed.json` | `…0011` | a workflow agent started with `agentType: 'general-purpose'` reports that `agent_type`; only the transcript path marks it as a workflow agent |

A script that fails its syntax check fires no `PreToolUse`, `PostToolUse` or
`PostToolUseFailure` at all (the call is rejected before the tool runs), so there is no fixture
for it. The goldens record what the adapter does today: it derives the `SubagentStart`
transcript path as `<session>/subagents/agent-<id>.jsonl` and rejects the workflow
`agent_transcript_path` (`transcript_rejected: true`); `add-workflow-runs` changes that.
