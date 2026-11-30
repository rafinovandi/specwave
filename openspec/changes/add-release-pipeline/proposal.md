# Proposal

## Why

Every install channel (plugin launcher, npm, Homebrew, `curl | sh`) depends on signed, reproducible release artifacts. FR-03, NFR-04, NFR-08, and NFR-12 define what a release must contain, and the TRD §11 release gate requires an install test and a demo replay on every platform before v0.1.0 ships.

## What Changes

- Add `.goreleaser.yaml` building `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, `-ldflags "-s -w -X main.version=…"` binaries for darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, windows/amd64, with the web UI built and embedded first.
- Publish, for each of the five platforms, a raw binary `specwave_<version>_<os>_<arch>` (`.exe` on Windows) **and** an archive (`.tar.gz`, `.zip` on Windows), plus `checksums.txt` covering every binary and archive, a cosign keyless signature bundle for `checksums.txt`, an SBOM per archive, and a GitHub build provenance attestation. The plugin launchers (`bin/specwave`, `bin/specwave.ps1`, from `add-claude-code-plugin`) download the raw binary and check it against `bin/checksums.txt`.
- Make release binaries content-reproducible (they carry only the version, no commit or build date), so the checksums the plugin pins can be committed **before** the tag: build a candidate in CI → pin with `scripts/pin-checksums.sh` → tag. The release job rebuilds at the tag and fails before publishing unless every binary equals its pinned SHA-256.
- Extend `.github/workflows/ci.yml` (pull requests and branch pushes only; `workflow_call` for the release): lint (including the adapter import rule and pinned actions), `go test -race ./...` and a non-race `go test -count=1 ./...` so wall-clock and scale bounds run, the NFR-03 cold-start test with `-v`, shellcheck for the shell scripts, Playwright + axe over every `web/e2e` config, a minimum-Go job, a GoReleaser snapshot build with the size gate, and an install-test matrix (macOS arm64 and amd64, Linux amd64 glibc, Linux arm64, Linux musl in Alpine, Windows) from the built artifacts.
- Add `.github/workflows/release.yml`, triggered by version tags only: version check, the CI gates, GoReleaser into a draft release, verification, attestation, then publish as the last step.
- Pin every GitHub Action to a full commit SHA with a version comment, and add Dependabot for `github-actions` and `gomod`.
- Add a `curl | sh` installer that verifies the archive against `checksums.txt` (and the cosign bundle when cosign is installed). A Homebrew tap formula is optional and post-v0.1 (user decision 2026-11-30): the release never needs a tap token, and `docs/RELEASING.md` documents how to add it.
- Enforce one version across plugin, binary, and npm package; the version comes from `.claude-plugin/plugin.json`.

## Capabilities

### New Capabilities
- `release-artifacts`: what a Specwave release contains, how it is verified, and the CI gates a release must pass.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-release-engineer`
- **Depends on:** `bootstrap-go-skeleton` (archived 2026-11-28); `add-claude-code-plugin` (archived 2026-11-29, PR #12; provides `.claude-plugin/plugin.json`, `bin/specwave`, `bin/specwave.ps1`, `bin/checksums.txt`, `scripts/pin-checksums.sh`); `add-demo-session` before the first non-prerelease tag (the install matrix and the release fail the TRD §11 demo check until it lands). This change merges without it: the demo replay and its comparison move to `add-demo-session` (user decision 2026-11-30).
- **Covers:** FR-03, NFR-04, NFR-08, NFR-12, TRD §11 testing and release gate, ARCHITECTURE §14, R6 (name constant in build config), ADR-029 (raw binaries for the launchers).
- **Affected paths:** `.goreleaser.yaml`, `.go-version`, `.node-version`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `.github/dependabot.yml`, `Makefile`, `scripts/release-version.sh`, `scripts/release-check.sh`, `scripts/install.sh`, `scripts/install-test.sh`, `scripts/releasecheck/` (Go tests for the release tooling), `docs/RELEASING.md`. Read, not written: `.claude-plugin/plugin.json` (version), `bin/checksums.txt` (written later by the pin step of each release, through `scripts/pin-checksums.sh`, owned by `add-claude-code-plugin`). Homebrew tap repository `santekno/homebrew-tap` (external).
- **Dependencies (CI and build time only, none in the binary):** GoReleaser v2.20.3 (MIT), cosign v3.1.6 (Apache-2.0), Syft v1.57.2 (Apache-2.0), actionlint v1.7.12 (MIT, `go run`, not in `go.mod`), Playwright (Apache-2.0) and axe-core (MPL-2.0, test-only, ADR-021, already present). Actions: `actions/checkout`, `actions/setup-go`, `actions/setup-node`, `actions/upload-artifact`, `actions/download-artifact`, `actions/attest-build-provenance`, `pnpm/action-setup`, `goreleaser/goreleaser-action` (MIT); `sigstore/cosign-installer`, `anchore/sbom-action/download-syft` (Apache-2.0). Container image `alpine:3.24.4` pinned by digest (test environment only). ShellCheck is GPL-3.0: **allowed by user decision 2026-11-30 as a CI-only tool** (ADR-040, TRD §14 second exception): only the copy preinstalled on the GitHub `ubuntu-latest` image, never vendored, downloaded into the repository or by a workflow, linked, or distributed. (For the local apply check only, the v0.11.0 release binary was run from the session scratchpad, outside the repository.)
- **SEC:** yes. Release signing, pinned checksums and installers are supply chain (NFR-12, ARCHITECTURE §11); reviewed by `specwave-security-reviewer` before archive. No tag is pushed and nothing is published without the user's explicit approval; the release job also runs in the `release` GitHub environment, which the user can protect with required reviewers.
- **Preflight corrections (2026-11-29), recorded here because the first draft contradicted later decisions:**
  1. "Five archives" / "exactly one archive per platform" was wrong: by user decision 2026-11-28 (ADR-029, `add-claude-code-plugin`) a release ships a raw binary and an archive per platform. Spec and design now say so.
  2. "Write pinned checksums into the plugin launcher table during release" was wrong: the launchers pin in `bin/checksums.txt`, generated by `scripts/pin-checksums.sh`, and a release cannot write into the commit it was built from. The pin is committed before the tag (build → pin → tag), which needs content-reproducible binaries; recorded as ADR-039.
  3. `npm/checksums.json` belongs to `add-npm-launcher`; this change only checks the npm package version when `npm/package.json` exists.
  4. Actions are pinned to commit SHAs and Dependabot added (security note from the `add-claude-code-plugin` gate).
- **ADR-040** (user decision 2026-11-30): the CI-only GPL-tool exception above, recorded beside ADR-021 in TRD §14 and CONTRIBUTING.md.
- **Deferred to the first release (user decision 2026-11-30):** required reviewers on the `release` environment, a prerelease test tag to verify signing and attestation end to end, and the Homebrew tap repository and token; documented as the first-release checklist in `docs/RELEASING.md`. Homebrew is optional and post-v0.1: the release never needs a tap token.
- **Planned ADR:** ADR-039 (ARCHITECTURE §16): release binaries carry only the version (`-X main.version`, `-buildvcs=false`, `-trimpath`, pinned Go from `.go-version`), so a build depends only on source content, version and toolchain; the plugin's `bin/checksums.txt` is pinned from a CI candidate build before tagging, and the tag build must reproduce it byte for byte or the release fails. `specwave version` on a release build prints `commit none, built unknown`; the tag and the provenance attestation identify the commit.
- **Docs:** TRD §11 (testing and release gate), TRD §12 M6, ARCHITECTURE §14 (build and release) and §16 (ADR-039), `docs/RELEASING.md` (new: no existing document owns the release procedure), README install and Development sections, CLAUDE.md "Planned, not yet available" line and Commands, CONTRIBUTING.md release checklist pointer, `openspec/ROADMAP.md` row 37.
- **Out of scope:** the npm launcher package and its pinned checksums (`add-npm-launcher`), the demo content, its expected projection, and the headless `specwave demo` replay with the final-projection comparison in the install matrix (`add-demo-session`; that change wires them into `scripts/install-test.sh` step 6 and the release-tag `SPECWAVE_REQUIRE_DEMO=1` check, user decision 2026-11-30), the TypeScript reducer-parity run (`add-ui-live-state`), macOS notarisation, auto-update.
