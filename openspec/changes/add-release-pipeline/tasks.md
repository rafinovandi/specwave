# Tasks

## 1. Risk and gates

- Risk level: **high**. Release signing, pinned checksums, and installers are supply chain (NFR-12, ARCHITECTURE §11).
- Stage 1: `specwave-release-engineer` owns `.goreleaser.yaml`, `.github/workflows/`, `Makefile`, `scripts/install.sh`, the Homebrew formula, and `docs/RELEASING.md`. Stage 2: skipped, no harness or OpenSpec field is read. Stage 3: `specwave-qa-engineer` wires the golden, parity, Playwright + axe, and install-matrix jobs to its existing suites. Stage 4: `specwave-qa-engineer` runs the snapshot install matrix (artifact seam). Stage 5: `specwave-qa-engineer` and `specwave-security-reviewer`.
- Skipped: Stage 2, reason above.
- Skills: `specwave-invariants`, `golang-patterns`.
- Approval: no tag is pushed, no release is created, and nothing is published without the user's explicit approval in the session. All checks run on snapshot builds and a throwaway test tag in a fork or draft release the user approves.
- Preflight result: _recorded at apply_.

- [ ] 1.1 Run preflight: `git status --short --branch` on `change/add-release-pipeline`; `bootstrap-go-skeleton` archived (and `add-demo-session` before the first real tag); `openspec validate add-release-pipeline --strict` passes; `go version`, `pnpm`, `goreleaser --version`, `cosign version` present. Verify by filling the preflight line above

## 2. Build configuration

- [ ] 2.1 Add `.goreleaser.yaml` for the five targets with `CGO_ENABLED=0`, `-trimpath`, `-ldflags "-s -w -X main.version=…"`, web build as a pre-hook, and the name from one variable; verify `goreleaser release --snapshot --clean` produces five archives and `checksums.txt`
- [ ] 2.2 Add `make build` and `make release-snapshot`; verify `make build` produces a binary that prints the version and runs in an Alpine container
- [ ] 2.3 Add reproducibility settings (commit timestamp, `SOURCE_DATE_EPOCH`, pinned Go and pnpm, frozen lockfile); verify two snapshot builds in clean checkouts yield identical checksums

## 3. CI gates

- [ ] 3.1 Add `ci.yml` with lint (including the `internal/adapter` import rule), unit, golden, and reducer-parity jobs; verify a PR with a forbidden adapter import fails the lint job
- [ ] 3.2 Add a binary size check failing at ≥ 25 MB; verify it fails against an artificially padded binary in a test job
- [ ] 3.3 Add the Playwright flow against `specwave demo` with an axe scan failing on serious or critical issues and non-loopback requests blocked; verify it fails on a fixture page with a contrast violation
- [ ] 3.4 Add the install-test matrix (macOS, Ubuntu glibc, Alpine musl, Windows) that installs the snapshot artifact and runs `specwave demo` headless comparing the final projection; verify all legs pass

## 4. Release and signing

- [ ] 4.1 Add `release.yml` on tags: re-run gates, check one version across `plugin.json`, binary, and npm package, then publish as the last step; verify a dry run with mismatched versions fails and names both
- [ ] 4.2 Enable cosign keyless signing of `checksums.txt`, Syft SBOM, and build provenance attestation; verify `cosign verify-blob` and `gh attestation verify` succeed on a user-approved test tag
- [ ] 4.3 Write pinned SHA-256 values into the plugin launcher table and `npm/checksums.json` during release; verify the plugin launcher accepts the published archives and rejects a modified one

## 5. Other channels

- [ ] 5.1 Add `scripts/install.sh` that verifies the archive against `checksums.txt` and refuses on mismatch; verify with a test that serves a corrupted archive
- [ ] 5.2 Add the Homebrew formula to `santekno/homebrew-tap` with the release checksum, pushed only with user approval; verify `brew install santekno/tap/specwave && specwave version` on macOS

## 6. Tests and seam check

- [ ] 6.1 High scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test`, parity in both languages, plus the CI workflow run on the PR; verify all pass and record counts in the Review group
- [ ] 6.2 Stage 4: `specwave-qa-engineer` downloads the snapshot artifacts, verifies checksums and signature, and runs `specwave demo` headless on each matrix OS; verify the final projection equals `testdata/sessions/demo.expected.json` and report what was executed versus read

## 7. Documentation

- [ ] 7.1 Create `docs/RELEASING.md` (no existing document owns the release procedure) with the release steps, the approval gate, the R6 checkpoint, and user-side verification commands; verify the documented commands succeed on the test tag
- [ ] 7.2 Align TRD §11 and §12 M6 with the shipped gates; verify with `git diff docs/TRD.md`
- [ ] 7.3 Update ARCHITECTURE §14 with the workflows, signing, and reproducibility settings and link `docs/RELEASING.md`; verify with `git diff docs/ARCHITECTURE.md`
- [ ] 7.4 Update the README install section and the CLAUDE.md Commands section now that `make build` exists; verify the documented commands run
- [ ] 7.5 Run the `specwave-docs-keeper` sweep; verify its report lists each file as amended or "no drift"
- [ ] 7.6 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 8. Review

- [ ] 8.1 Stage 5 gate (high): `specwave-qa-engineer` and `specwave-security-reviewer` on one stable snapshot; verify both return ship and the reviewer ends with `VERDICT: pass`
- [ ] 8.2 Record each loop round (findings, owning role, what was rerun or reused); verify one line per round, or "no loop"
- [ ] 8.3 Write `add-release-pipeline-commit.txt` and `PR-<nn>-add-release-pipeline.md` in the scratchpad and show both raw; verify nothing is committed, pushed, tagged, or published

## Workflow follow-up

- Archive only after `specwave-security-reviewer` returns `VERDICT: pass` on the final state: docs-keeper archive sweep, `openspec validate add-release-pipeline --strict`, `openspec archive add-release-pipeline`, check the main spec Purpose, mark the ROADMAP row archived.
- The first real `v0.1.0` tag needs the TRD §11 release gate met and the user's explicit go-ahead.
- Cleanup: delete snapshot `dist/` output and any test tag or draft release the user approved for testing, only when the user confirms.
