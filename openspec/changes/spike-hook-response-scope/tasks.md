# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **low**: research spike whose shipped output is documentation and anonymised fixtures; no product code; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-harness-adapter` (rig, experiments, fixtures, doc edits); stage 2 skipped (this spike produces the contract evidence stage 2 later checks against); stage 3 skipped (no tests); stage 4 skipped (no browser surface or shipped seam); Documentation `specwave-docs-keeper`; stage 5 = stage 1 evidence (low risk); verify each skip reason is stated
- [ ] 1.3 Record skills: `specwave-invariants`, `specwave-hook-contract`; note any missing; verify the list is in the brief
- [ ] 1.4 Run preflight: branch `change/spike-hook-response-scope`, `openspec validate spike-hook-response-scope`, `claude --version` recorded, a disposable scratch project directory with no valuable state; verify results are recorded here

## 2. Rig

- [ ] 2.1 Create a throwaway plugin in a scratch directory with command hooks for `PreToolUse`, `PostToolUse`, `SubagentStart`, `SubagentStop` that log stdin and return a response chosen by env var; verify a plain session logs payloads with `agent_id` for a sub-agent tool call
- [ ] 2.2 Save one anonymised payload per event under `testdata/hooks/claude-code/<version>/`; verify each file is valid JSON (`python3 -m json.tool`) and `grep -E '/Users/|/home/|sk-' ` finds nothing

## 3. Experiments

- [ ] 3.1 R7: return marker `additionalContext` to one sub-agent's `PreToolUse` and `PostToolUse`; verify by grepping both transcripts and record where the marker appears
- [ ] 3.2 Probe `decision: "block"` with `reason` on `SubagentStop`; verify the sub-agent resumes and a second stop (hook returns `{}`) ends it normally
- [ ] 3.3 Probe `permissionDecision: "deny"` with a reason inside a sub-agent; verify the reason text appears in the sub-agent transcript
- [ ] 3.4 R8: return `continue: false` from one of two parallel sub-agents; verify and record whether the sibling, the orchestrator, or the session stops

## 4. Documentation

- [ ] 4.1 Update `docs/RESEARCH.md` §5.8 rows and §9 list with **[verified]** results, date, and version; verify every previously unverified row now has a tag
- [ ] 4.2 Update TRD R7/R8 plans, §9 tested Claude Code version, and the §5.8 `interaction.steer` note; verify `grep -n 'R7\|R8' docs/TRD.md` shows the new outcome
- [ ] 4.3 Update ARCHITECTURE §7.5 "Open point" and ADR-012/013 status, and record the steering delivery decision (direct or orchestrator relay) in one sentence `add-steering-queue` can cite; verify the three docs agree
- [ ] 4.4 Update `.claude/skills/specwave-hook-contract` "Open points" with the outcome; verify it matches ARCHITECTURE §7.5
- [ ] 4.5 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
- [ ] 4.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 5. Review

- [ ] 5.1 Stage 5 gate (low): confirm the stage 1 evidence (transcript greps, payload files, version) is recorded for every experiment; verify each of 3.1–3.4 has a result line
- [ ] 5.2 Record each loop round here, or "no loop"; verify one line per round
- [ ] 5.3 Write `spike-hook-response-scope-commit.txt` and `PR-03-spike-hook-response-scope.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Cleanup before the move: delete the scratch plugin, scratch project, and payload logs; never touch real `~/.claude/` settings; add one ticked Review line.
- `openspec validate spike-hook-response-scope`, then archive (no specs to merge); mark row 03 archived in ROADMAP.md.
