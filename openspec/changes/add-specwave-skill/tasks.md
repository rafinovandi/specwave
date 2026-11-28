# Tasks

## 1. Risk and gates

- Risk level: **moderate**. Replaces a placeholder skill with instructions that call existing CLI commands; no new endpoint, response shape, or projection change.
- Stage 1: `specwave-harness-adapter` owns `skills/specwave/SKILL.md` and its test. Stage 2: `specwave-harness-adapter` confirms the skill branches only on fields of the `status --json` contract from `add-cli-diagnostics`. Stage 3: skipped, no golden, parity, or load work. Stage 4: `specwave-qa-engineer` runs the skill in a recorded Claude Code session (CLI seam). Stage 5: `specwave-qa-engineer`.
- Skipped: Stage 3, reason above. No browser surface of its own (the dashboard it opens is covered by the UI changes).
- Skills: `specwave-invariants`, `specwave-hook-contract`.
- Preflight result: _recorded at apply_.

- [ ] 1.1 Run preflight: `git status --short --branch` on `change/add-specwave-skill`; `add-claude-code-plugin`, `add-html-export`, `add-cli-diagnostics` archived; `openspec validate add-specwave-skill --strict` passes; `lsof -i :4777` free; scratch `store.dir`. Verify by filling the preflight line above

## 2. Skill content

- [ ] 2.1 Write `skills/specwave/SKILL.md` with frontmatter, the `status --json` call, and the three actions using `${CLAUDE_PLUGIN_ROOT}/bin/specwave`; verify the plugin validator accepts the skill and the file is under 60 lines
- [ ] 2.2 Add the live dashboard branch (start detached if not running, print URL, open browser, no-browser message); verify in Claude Code with the server stopped and running
- [ ] 2.3 Add the export branch with the redaction default and the explicit-content rule; verify a recorded session shows `specwave export --session latest` without `--include-content`
- [ ] 2.4 Add the status branch, the no-OpenSpec note, and the missing-binary message; verify in a project with no `openspec` on `PATH` and with the launcher unable to fetch the binary

## 3. Tests and seam check

- [ ] 3.1 Add a test that parses SKILL.md and asserts every command and flag it names exists in `specwave --help`; run only that test and `go test ./cmd/specwave/...`; verify both pass and record counts in the Review group
- [ ] 3.2 Stage 4: `specwave-qa-engineer` runs `/specwave` in a recorded session for each action and for the no-OpenSpec and missing-binary cases; verify the commands observed in `PreToolUse` Bash events match the spec scenarios

## 4. Documentation

- [ ] 4.1 Align TRD §4.2 and §5.12 wording with the shipped action names if they differ; verify with `git diff docs/TRD.md`
- [ ] 4.2 Update the `skills/specwave/SKILL.md` description in ARCHITECTURE §10 and the "Server not running" row in §15; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 4.3 Document `/specwave` in the README usage section; verify the README example uses the skill's action names
- [ ] 4.4 Run the `specwave-docs-keeper` sweep; verify its report lists each file as amended or "no drift"
- [ ] 4.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 5. Review

- [ ] 5.1 Stage 5 gate (moderate): `specwave-qa-engineer` checks evidence against every delta-spec scenario on one stable snapshot; verify it returns ship
- [ ] 5.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 5.3 Write `add-specwave-skill-commit.txt` and `PR-<nn>-add-specwave-skill.md` in the scratchpad and show both raw; verify nothing is committed or pushed

## Workflow follow-up

- Archive after the gate returns ship: docs-keeper archive sweep, `openspec validate add-specwave-skill --strict`, `openspec archive add-specwave-skill`, check the main spec Purpose, mark the ROADMAP row archived.
- Cleanup: stop any server the checks started by PID, remove the scratch store dir and export files written during checks.
