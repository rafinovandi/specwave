# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **low**: research spike whose shipped output is documentation and anonymised fixtures; no product code; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-harness-adapter` (rig, experiments, fixtures, doc edits); stage 2 skipped (this spike produces the contract evidence that stage 2 of `add-workflow-runs` checks against); stage 3 skipped (no tests); stage 4 skipped (no browser surface or shipped seam); Documentation `specwave-docs-keeper`; stage 5 = stage 1 evidence (low risk); verify each skip reason is stated
- [ ] 1.3 Record skills: `specwave-invariants`, `specwave-hook-contract`; note any missing from the session; verify the list is in the brief
- [ ] 1.4 Run preflight: branch `change/spike-workflow-hooks`, `openspec validate spike-workflow-hooks --strict`, `claude --version` recorded, workflows available in that version, a disposable scratch project with no valuable state; verify results are recorded here

## 2. Rig (`specwave-harness-adapter`)

- [ ] 2.1 Create a throwaway plugin in the session scratchpad with log-only command hooks (empty body) for `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `Stop`, `Notification`, `TaskCreated`, `TaskCompleted`, `SessionEnd`; verify a plain session logs one payload per event
- [ ] 2.2 Write three scratch workflows: a two-phase run with three agents (one `parallel()`, one `pipeline()`, labels set); a script that fails its syntax check; a one-agent run used next to a plain `Agent` call; verify each loads in `/workflows`

## 3. Experiments (`specwave-harness-adapter`)

- [ ] 3.1 Q1: run the two-phase workflow; verify by log whether `PreToolUse`/`PostToolUse` fire with `tool_name` `Workflow`, and record the `tool_input` and `tool_response` keys against the documented `WorkflowInput`/`WorkflowOutput`
- [ ] 3.2 Q2: from the same run, verify by log whether each workflow agent fires `SubagentStart` and `SubagentStop`; record `agent_type`, `agent_id`, any field naming the run, phase or label, and the delay after the `Workflow` `PostToolUse`
- [ ] 3.3 Q3: verify by log that tool calls inside a workflow agent carry that agent's `agent_id`
- [ ] 3.4 Q4: verify by log what marks the run's end (`background_tasks` entry with `type` `workflow` on `Stop`/`SubagentStop`, a `<task-notification>`, a `Notification`, or nothing); record the entry fields
- [ ] 3.5 Q5: run the syntax-error workflow; verify by log the `PostToolUse` body (`status`, `error`) and that no agents start
- [ ] 3.6 Q6: run a workflow and a plain `Agent` call together, twice; verify by log whether hook fields alone tell workflow agents from `Agent`-spawned ones, and record both runs
- [ ] 3.7 Write the recommendation for `add-workflow-runs` (explicit, inferred under one-run-in-flight, or no link; how the run end is shown) from the decision rule in design.md; verify it cites the log lines behind it
- [ ] 3.8 Save anonymised payloads as `testdata/hooks/claude-code/<version>/workflow-*.json` and list them in that directory's README; verify each file passes `python3 -m json.tool` and `grep -E '/Users/|/home/|private/tmp|scratchpad'` finds nothing

## 4. Documentation (`specwave-docs-keeper`)

- [ ] 4.1 Add **[verified]** rows with version and date to RESEARCH §5.2 (workflow agents and hooks, `Workflow` tool payloads, `background_tasks`) and update §9; verify every new claim carries a tag
- [ ] 4.2 Add the TRD §13 risk row for workflow visibility (agents may not be linkable to a run without a harness field; mitigation: inferred links under one run in flight, request a native field) and update §9 tested version if a new fixture directory was recorded; verify with `git diff docs/TRD.md`
- [ ] 4.3 Update `.claude/skills/specwave-hook-contract` with the recorded `Workflow` fields if `add-workflow-runs` will read them; verify against the fixtures
- [ ] 4.4 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
- [ ] 4.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 5. Review

- [ ] 5.1 Stage 5 gate (low): confirm the stage 1 evidence (log lines, payload files, version) is recorded for 3.1–3.7; verify each has a result line
- [ ] 5.2 Record each loop round here, or "no loop"; verify one line per round
- [ ] 5.3 Write `spike-workflow-hooks-commit.txt` and `PR-<nn>-spike-workflow-hooks.md` in the session scratchpad and show both raw; verify the PR has exactly the five sections and the commit title is at most 72 characters

## Workflow follow-up

- Cleanup before archive: delete the scratch plugin, workflows, project and logs; never touch real `~/.claude/` settings; add one ticked Review line.
- `openspec validate spike-workflow-hooks --strict`, then archive (no specs to merge); mark row 39 archived in ROADMAP.md.
