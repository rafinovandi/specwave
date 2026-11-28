# Tasks

## 1. Risk and gates

- [x] 1.1 Record risk level **low**: research spike whose shipped output is documentation and anonymised fixtures; no product code; verify the level and reason are written here
- [x] 1.2 Record roles: stage 1 `specwave-harness-adapter` (rig, experiments, fixtures, doc edits); stage 2 skipped (this spike produces the contract evidence stage 2 later checks against); stage 3 skipped (no tests); stage 4 skipped (no browser surface or shipped seam); Documentation `specwave-docs-keeper`; stage 5 = stage 1 evidence (low risk); verify each skip reason is stated
- [x] 1.3 Record skills: `specwave-invariants`, `specwave-hook-contract`; note any missing; verify the list is in the brief
- [x] 1.4 Run preflight: branch `change/spike-hook-response-scope`, `openspec validate spike-hook-response-scope`, `claude --version` recorded, a disposable scratch project directory with no valuable state; verify results are recorded here
  - Preflight 2026-11-28: worktree `.claude/worktrees/spike-hook-response-scope` on `change/spike-hook-response-scope`, clean; validate pass; Claude Code 2.1.332; scratch project created by stage 1 at `<session scratchpad>/spike/project/` (one README, no git, no valuable state), throwaway plugin at `<session scratchpad>/spike/plugin/`, per-run logs at `<session scratchpad>/spike/runs/<run>/`; never committed.

## 2. Rig

- [x] 2.1 Create a throwaway plugin in a scratch directory with command hooks for `PreToolUse`, `PostToolUse`, `SubagentStart`, `SubagentStop` that log stdin and return a response chosen by env var; verify a plain session logs payloads with `agent_id` for a sub-agent tool call
  - Result: plugin loaded with `--plugin-dir`, hooks for `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `SubagentStart`, `SubagentStop`, `Stop`, `SessionEnd`; response chosen by `SPIKE_MODE`. Run 01 (mode `log`): `PreToolUse`/`PostToolUse` for `Bash` inside the sub-agent carry `agent_id=aeab4c8c0d8bb6e9e`, `agent_type=spike-a`; orchestrator events carry neither.
- [x] 2.2 Save one anonymised payload per event under `testdata/hooks/claude-code/<version>/`; verify each file is valid JSON (`python3 -m json.tool`) and `grep -E '/Users/|/home/|sk-' ` finds nothing
  - Result: 16 files in `testdata/hooks/claude-code/2.1.332/` from runs 02, 05, 06, 07; all pass `python3 -m json.tool`. Paths rewritten to `/workspace/...`, session ids to `00000000-0000-4000-8000-00000000000N`. The literal grep matches only the substring `task-` inside `<task-notification>`/`<task-id>` in `user-prompt-submit-task-notification.json` (false positive, no key); a strict check `grep -E '/Users/|/home/|(^|[^A-Za-z])sk-[A-Za-z0-9]|private/tmp|scratchpad|@'` finds nothing.

## 3. Experiments

- [x] 3.1 R7: return marker `additionalContext` to one sub-agent's `PreToolUse` and `PostToolUse`; verify by grepping both transcripts and record where the marker appears
  - Result **pass (direct delivery)**. Run 02 (two parallel foreground sub-agents) and run 06 (one background sub-agent): `SPIKE-7F3A-PRE`/`-POST` appear in sub-agent A's transcript as `attachment.type=hook_additional_context` (`agentId` = A) and in A's model request as a system message `PreToolUse:Bash hook additional context: …`; zero hits in sibling B's transcript; zero `hook_additional_context` records in the main transcript, where the marker appears only inside A's relayed report (Agent `tool_result`). PreToolUse context is delivered with the tool result, together with the PostToolUse context, not before the tool runs.
- [x] 3.2 Probe `decision: "block"` with `reason` on `SubagentStop`; verify the sub-agent resumes and a second stop (hook returns `{}`) ends it normally
  - Result **pass**. Runs 03 (background) and 07 (foreground): first `SubagentStop` (`stop_hook_active: false`) blocked; sub-agent transcript shows `hook_blocking_error` and a user turn `Stop hook feedback: … SPIKE-B10C …`; sub-agent then ran `echo SPIKE-B10C-RESUMED`; second `SubagentStop` arrived with `stop_hook_active: true`, hook returned `{}`, agent completed and its report reached the orchestrator.
- [x] 3.3 Probe `permissionDecision: "deny"` with a reason inside a sub-agent; verify the reason text appears in the sub-agent transcript
  - Result **pass**. Runs 04 (background) and 07 (foreground): sub-agent transcript `tool_result` with `is_error: true`, content `PreToolUse:Bash hook error: Paused from Specwave. Wait for the user to resume. [SPIKE-D3NY]`; no `PostToolUseFailure` fired. Behaviour: in run 04 the sub-agent did not wait or retry, it ended its turn; in run 07 (told to retry once) the retry went through `PreToolUse` again.
- [x] 3.4 R8: return `continue: false` from one of two parallel sub-agents; verify and record whether the sibling, the orchestrator, or the session stops
  - Result: **only that sub-agent stops**. Run 05: `continue: false` on A's first `Bash` `PreToolUse`; the tool still ran (`PostToolUse` fired, output `alpha-1`), then A stopped (`hook_stopped_continuation` is A's last transcript record, no `alpha-2`); **no `SubagentStop` fired for A**; the orchestrator got A's Agent result as `status: "completed"` with empty `content`, and `stopReason` never reached the main transcript. Sibling B ran all four calls after A stopped; the orchestrator wrote `ORCH-AFTER-AGENTS`; session `terminal_reason: completed`.

## 4. Documentation

- [x] 4.1 Update `docs/RESEARCH.md` §5.8 rows and §9 list with **[verified]** results, date, and version; verify every previously unverified row now has a tag
  - Result: §5.8 intro names the spike and 2.1.332; rows R7 scope, `continue: false` scope, `parent_agent_id` now **[verified]**; two new **[verified]** rows (block resumes sub-agent, deny reason visible); spike method and per-experiment bullets added with **[verified]** / **[inference]** tags; §5.2 gains the verified `tool_response.agentId` link; §9 strikes the two resolved items and adds three open ones. `awk '/^### 5.8/,/^## 6/' docs/RESEARCH.md | grep -ci unverified` → 0.
- [x] 4.2 Update TRD R7/R8 plans, §9 tested Claude Code version, and the §5.8 `interaction.steer` note; verify `grep -n 'R7\|R8' docs/TRD.md` shows the new outcome
  - Result: R7 and R8 rows say **Resolved** with version and date; §9 tested column `2.1.332` naming R7, R8 and the fixtures dir; §5.8 note says delivery is confirmed and the default stays `false` until a separate decision; §3.2 hard-stop row updated. `grep -n 'R7\|R8' docs/TRD.md` shows lines 115, 254, 390, 459, 460 with the outcome.
- [x] 4.3 Update ARCHITECTURE §7.5 "Open point" and ADR-012/013 status, and record the steering delivery decision (direct or orchestrator relay) in one sentence `add-steering-queue` can cite; verify the three docs agree
  - Result: §7.5 table rows updated; two rules added (PreToolUse timing, deny may end the turn); "Open point" replaced by "Resolved (TRD R7 …)" and the citable sentence **"Steering delivery decision:"** (direct to the target agent's own next hook, orchestrator relay only for a resent expired note); ADR-012/013 statuses updated. Cross-grep of RESEARCH §5.8, TRD R7/R8, ARCH §7.5/§16 agrees: direct delivery, `continue: false` scoped but silent and unused.
- [x] 4.4 Update `.claude/skills/specwave-hook-contract` "Open points" with the outcome; verify it matches ARCHITECTURE §7.5
  - Result: Open points rewritten as resolved R7 (same delivery decision as ARCH §7.5), resolved R8 (still forbidden), plus a fixtures note.
- [x] 4.5 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
  - Result 2026-11-28: amended CLAUDE.md (steering line), `specwave-invariants` item 6, `specwave-hook-contract` open points (ADR-016, deny may end turn), TRD §4.4 Pause, FR-6C acceptance, R7 default wording, ARCHITECTURE §7.5 sentence + new ADR-016; RESEARCH.md, README.md, ROADMAP.md, config.yaml, other `specwave-*` skills: no drift. `interaction.steer` default unchanged (`false`) everywhere.
- [x] 4.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing
  - Result 2026-11-28: `git diff --stat -- assets/logo docs/LOGO.md`, `git diff main --stat -- …` and `git status --short -- …` all print nothing.

## 5. Review

- [x] 5.1 Stage 5 gate (low): confirm the stage 1 evidence (transcript greps, payload files, version) is recorded for every experiment; verify each of 3.1–3.4 has a result line
  - Gate 2026-11-28 (orchestrator): 3.1–3.4 each carry a result line with transcript evidence; 16 fixtures parse with json.tool; no user paths; version 2.1.332 recorded. The only `sk-` grep hit is the word "task-notification" (false positive).
- [x] 5.2 Record each loop round here, or "no loop"; verify one line per round
  - No loop. Docs-keeper sweep added ADR-016 and aligned TRD R7, §4.4 pause note, FR-6C acceptance wording (flagged to the user).
- [x] 5.3 Write `spike-hook-response-scope-commit.txt` and `PR-03-spike-hook-response-scope.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move: delete the scratch plugin, scratch project, and payload logs; never touch real `~/.claude/` settings; add one ticked Review line.
- `openspec validate spike-hook-response-scope`, then archive (no specs to merge); mark row 03 archived in ROADMAP.md.
