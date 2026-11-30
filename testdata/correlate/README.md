# Correlation trees

One `<name>.tree.json` per correlation log in `testdata/sessions/`
(`fanout-*`, `correlate-*`), written by `TestCorrelationFanOut` in
`internal/api/correlation_fanout_test.go` (`-update-correlation`).

- `agents`: every sub-agent with its true parent (the agent whose spawn call
  started it, or `main` for an agent no call explains) and the
  `parent_source` the projection ends with.
- `spawn_links_correct` of `spawn_links`: sub-agents whose parent was already
  right at `agent.spawn`, before any spawn call returned (risk R2).
- `spawn_briefs_correct`: sub-agents briefed at `agent.spawn` with the prompt
  of their own spawn call. Type order can swap the briefs of two parallel
  calls of the same type; the parent stays right when both calls come from
  one agent.

The sessions are built from the recorded Claude Code 2.1.332 payloads in
`testdata/hooks/claude-code/2.1.332/`, re-addressed (session, agent, and
tool-use ids, types, prompts) into multi-agent runs. The start orders are
chosen to be adversarial; a real parallel fan-out has not been recorded yet.

What the generator rewrites beyond ids (`internal/api/correlation_fanout_test.go`,
`sim` helpers, lines 88-273): the Agent `description`, `tool_response.content`,
`last_assistant_message`, transcript paths, the background `outputFile`, the
Bash input and response, and the whole `task_notification` prompt; the recorded
`<note>` tag is dropped from it.

Three shapes were invented and never recorded on 2.1.332:

- The Agent failure (`tool.fail` of a spawn call), built from the recorded Bash
  failure fixture (lines 265-273).
- The `killed` notification status (line 446).
- Agent calls made by a sub-agent: a root `PreToolUse` carrying an `agent_id`
  (`fanout-nested`). The shape is real per the docs (RESEARCH.md section 5.2),
  but no payload of it was recorded.
