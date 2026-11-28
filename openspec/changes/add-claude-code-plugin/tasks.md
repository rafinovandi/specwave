# Tasks

## 1. Risk and gates

- [ ] 1.1 Record risk level **high**: launchers download, verify and exec a binary (supply chain), and `hooks.json` decides every hook timeout; SEC-marked in this change's Impact; verify the level and reason are written here
- [ ] 1.2 Record roles: stage 1 `specwave-harness-adapter` (manifests, hooks.json, launchers, skill placeholder), `specwave-release-engineer` (Windows CI job for `.ps1`); stage 2 `specwave-harness-adapter` contract check of hook event names and timeouts against the live hooks reference; stage 3 skipped (no golden sessions, parity, or load test); stage 4 `specwave-qa-engineer` exercises the install and fail-open seam (no browser surface); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each role and skip reason is stated
- [ ] 1.3 Record skills: `specwave-invariants`, `specwave-hook-contract`; note any missing; verify the list is in each brief
- [ ] 1.4 Run preflight: branch `change/add-claude-code-plugin`, `bootstrap-go-skeleton` archived or accepted in flight, `openspec validate add-claude-code-plugin --strict`, `claude --version`, `shellcheck` available, `lsof -i :4777` free; verify results are recorded here

## 2. Manifests

- [ ] 2.1 Add `.claude-plugin/plugin.json` and `marketplace.json` per ARCHITECTURE §10; verify `claude plugin validate` (or a JSON schema check) passes and `marketplace.json` declares no hooks
- [ ] 2.2 Check hook field names against the current hooks reference and write `hooks/hooks.json` covering every FR-10 event; verify a Go contract test asserts event coverage, the URL, timeout 2 for observational events and 150 for `PermissionRequest`
- [ ] 2.3 Add placeholder `skills/specwave/SKILL.md`; verify `/specwave` appears after a local install

## 3. Launchers

- [ ] 3.1 Write `bin/specwave` (POSIX sh): PATH lookup, cache lookup, download, SHA-256 verify, atomic cache, exec, exit 0 on any failure; verify with `shellcheck` and a test against a local fake release (good, tampered, offline, cached reuse)
- [ ] 3.2 Write `bin/specwave.ps1` with the same behaviour; verify the same four cases on Windows CI (owner `specwave-release-engineer` for the CI job)
- [ ] 3.3 Add `bin/checksums.txt` format and a script that regenerates it from release assets; verify the launcher rejects a mismatching entry

## 4. Contract check (stage 2)

- [ ] 4.1 Compare every event name and field in `hooks/hooks.json` with the hooks reference; record the reference date in `hooks/README.md` and any finding in RESEARCH §5.1 with **[verified]**; verify the contract test from 2.2 passes against the recorded list

## 5. Seam check (stage 4)

- [ ] 5.1 Install the plugin from a local marketplace path and start a session; verify the server starts on 4777, hooks reach it, and the session is unaffected when the server is killed (FR-06)
- [ ] 5.2 Run the launcher offline with no cache and with a tampered asset; verify exit code 0, exactly one stderr line, and no binary executed

## 6. Tests

- [ ] 6.1 Run the TEST SCOPE for high risk: `go vet ./...`, `go test -race ./...` (includes the hooks.json contract test), `shellcheck bin/specwave`, and the launcher fake-release suite on macOS, Linux, Windows; verify all pass and record counts in the Review group

## 7. Documentation

- [ ] 7.1 Update ARCHITECTURE §10 with the verified `hooks.json`, launcher steps, and `bin/checksums.txt`; verify the doc's event list equals the contract test list
- [ ] 7.2 Update RESEARCH §5.1 and §5.7 with re-verified hook fields and plugin layout, dated; verify tags are present
- [ ] 7.3 Update TRD §4.1 and FR-01 install commands as shipped; verify the commands work on a clean profile
- [ ] 7.4 Turn README "Planned install" into install and uninstall instructions; verify the documented commands work on a clean profile
- [ ] 7.5 Update CLAUDE.md (plugin paths exist) and `.claude/skills/specwave-hook-contract` "Timeouts"; verify grep shows the shipped values
- [ ] 7.6 Run the `specwave-docs-keeper` sweep against the diff; verify its report lists every file as touched or "no drift"
- [ ] 7.7 Verify `git diff --stat -- assets/logo docs/LOGO.md` prints nothing

## 8. Review

- [ ] 8.1 Stage 5 gate (high): `specwave-qa-engineer` checks every `plugin-packaging` scenario against evidence, and `specwave-security-reviewer` checks checksum pinning, no exec on mismatch, fail-open exits, and no network beyond the release asset; verify both return ship (security: `VERDICT: pass`) or the minimum fix set
- [ ] 8.2 Record each loop round here (findings, owner, rerun, reused); verify one line per round or "no loop"
- [ ] 8.3 Write `add-claude-code-plugin-commit.txt` and `PR-04-add-claude-code-plugin.md` in the session scratchpad and show both raw; verify nothing is committed until the user says so

## Workflow follow-up

- Run the archive docs-keeper sweep; tick a Review line if it moved anything.
- Archive only after `specwave-security-reviewer` returned `VERDICT: pass` on the final state.
- Cleanup before the move: local marketplace install, servers started, fake-release files, scratch cache; never touch the user's real `~/.cache/specwave/` or `~/.claude/`; add one ticked Review line.
- `openspec validate add-claude-code-plugin --strict`, then archive; check `openspec/specs/plugin-packaging/spec.md` Purpose and mark row 04 archived in ROADMAP.md.
