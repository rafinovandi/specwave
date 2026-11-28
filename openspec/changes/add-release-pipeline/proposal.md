# Proposal

## Why

Every install channel (plugin launcher, npm, Homebrew, `curl | sh`) depends on signed, reproducible release artifacts. FR-03, NFR-04, NFR-08, and NFR-12 define what a release must contain, and the TRD §11 release gate requires an install test and a demo replay on every platform before v0.1.0 ships.

## What Changes

- Add `.goreleaser.yaml` building `CGO_ENABLED=0`, `-trimpath`, `-ldflags "-s -w -X main.version=…"` binaries for darwin/arm64, darwin/amd64, linux/amd64, linux/arm64, windows/amd64, with the web UI built and embedded first.
- Publish five archives, `checksums.txt`, a cosign signature for `checksums.txt`, an SBOM, and GitHub provenance attestation on each tag.
- Add the CI workflow: lint (including the adapter import rule), unit and golden tests, reducer parity, Playwright against `specwave demo` with an axe scan, binary size check (< 25 MB), and an install-test matrix on macOS, Linux (glibc and musl), and Windows that installs from the built artifact and runs `specwave demo` headless.
- Add a Homebrew tap formula and a `curl | sh` installer that verifies checksums.
- Enforce one version across plugin, binary, and npm package.

## Capabilities

### New Capabilities
- `release-artifacts`: what a Specwave release contains, how it is verified, and the CI gates a release must pass.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-release-engineer`
- **Depends on:** `bootstrap-go-skeleton` (not yet archived); the install matrix and Playwright gate need `add-demo-session` before the first real tag
- **Covers:** FR-03, NFR-04, NFR-08, NFR-12, TRD §11 testing and release gate, ARCHITECTURE §14, R6 (name constant in build config)
- **Affected paths:** `.goreleaser.yaml`, `.github/workflows/ci.yml`, `.github/workflows/release.yml`, `Makefile`, `scripts/install.sh`, Homebrew tap repository `santekno/homebrew-tap`, `.claude-plugin/plugin.json` (version, pinned checksums)
- **Dependencies:** build-time only: GoReleaser, cosign, Syft (SBOM), Playwright, axe-core; all MIT/Apache-2.0.
- **SEC:** yes. Release signing, pinned checksums and installers are supply chain (NFR-12, ARCHITECTURE §11); reviewed by `specwave-security-reviewer` before archive. No tag is pushed and nothing is published without the user's explicit approval.
- **Docs:** TRD §11 (testing and release gate), TRD §12 M6, ARCHITECTURE §14 (build and release), `docs/RELEASING.md` (new: no existing document owns the release procedure), README install section, CLAUDE.md Commands section (`make build` becomes real).
- **Out of scope:** the npm launcher package (`add-npm-launcher`), the demo content (`add-demo-session`), macOS notarisation, auto-update.
