# Tasks

## 1. Risk and gates

- Risk level: **high**. Launcher and supply chain: it downloads and executes a binary (FR-02, ARCHITECTURE §11).
- Stage 1: `specwave-release-engineer` owns `npm/` and the release publish hook. Stage 2: skipped, no harness or OpenSpec field is read. Stage 3: `specwave-qa-engineer` runs the tampered-binary and offline tests against a local HTTPS fixture. Stage 4: `specwave-qa-engineer` runs `npx` from a packed tarball on a clean machine (CLI seam). Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: Stage 2, reason above. No browser surface.
- Skills: `specwave-invariants`.
- Approval: nothing is published to npm and no tag is pushed without the user's explicit approval in the session, and not before the R6 naming decision.
- Preflight result: _recorded at apply_.

- [ ] 1.1 Run preflight: `git status --short --branch` on `change/add-npm-launcher`; `add-release-pipeline` archived; `openspec validate add-npm-launcher --strict` passes; `node --version` ≥ 18 and `npm` present; scratch cache dir in the session scratchpad (never the real `~/.cache/specwave/`). Verify by filling the preflight line above

## 2. Package scaffold

- [ ] 2.1 Create `npm/package.json` with the single `NAME` constant source, `bin`, `engines.node >=18`, no dependencies, no install scripts; verify `npm pack --dry-run` lists only the launcher, checksums, README, and LICENSE

## 3. Launcher

- [ ] 3.1 Implement platform mapping for the five targets with a clear unsupported-platform error; verify unit tests with mocked `process.platform` and `process.arch`
- [ ] 3.2 Implement HTTPS download from the pinned release URL with proxy support, temp file, SHA-256 verify, and atomic rename into the cache dir; verify tests against a local HTTPS fixture server
- [ ] 3.3 Reject mismatched checksums by deleting the file and exiting non-zero with expected and actual values; verify a test serving a tampered binary asserts it is never executed
- [ ] 3.4 Re-verify cached binaries and run offline; verify a test with the network disabled after one successful run
- [ ] 3.5 Spawn the binary with inherited stdio, forwarded signals, and passed-through exit code; verify a test that runs a fake binary with `--demo` and exit code 3

## 4. Release integration

- [ ] 4.1 Generate `npm/checksums.json` from `checksums.txt` and wire publishing with npm provenance into the release workflow behind the approval step; verify a dry-run release produces a package whose checksums match the archives and that no publish ran

## 5. Tests and seam check

- [ ] 5.1 High scope on the branch: all launcher tests (`node --test npm/`) and the release dry run; verify all pass and record counts in the Review group
- [ ] 5.2 Stage 4: install the packed tarball on a clean macOS, Linux, and Windows runner and run `npx specwave --demo` and `npx specwave version`; verify each starts, the cache is written, and a second run works offline

## 6. Documentation

- [ ] 6.1 Write `npm/README.md` with `npx specwave`, `npx specwave --demo`, cache location, and manual cosign verification; verify the commands run as written on a clean machine
- [ ] 6.2 Align TRD §4.1 and §9 with the shipped behaviour; verify with `git diff docs/TRD.md`
- [ ] 6.3 Describe the shared cache with the plugin launcher in ARCHITECTURE §3, §10 and the npm channel in §14; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 6.4 Update the README install section; verify the command matches `npm/README.md`
- [ ] 6.5 Run the `specwave-docs-keeper` sweep; verify its report lists each file as amended or "no drift"
- [ ] 6.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

- [ ] 7.1 Stage 5 gate (high): `specwave-qa-engineer` and `specwave-security-reviewer` on one stable snapshot; verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 7.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 7.3 Write `add-npm-launcher-commit.txt` and `PR-<nn>-add-npm-launcher.md` in the scratchpad and show both raw; verify nothing is committed, pushed, tagged, or published

## Workflow follow-up

- Archive only after `specwave-security-reviewer` returns `VERDICT: pass` on the final state: docs-keeper archive sweep, `openspec validate add-npm-launcher --strict`, `openspec archive add-npm-launcher`, check the main spec Purpose, mark the ROADMAP row archived.
- First npm publish waits for the R6 naming decision and the user's explicit go-ahead.
- Cleanup: stop the HTTPS fixture server by PID, remove the scratch cache dir and packed tarballs.
