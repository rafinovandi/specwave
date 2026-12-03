# Proposal

## Why

Users without the Claude Code plugin manager need a one-command start (`npx @santekno/specwave`, TRD §4.1, G1). FR-02 requires that the launcher download the platform binary and verify its SHA-256 before executing it, so a tampered download is never run.

## What Changes

- Add the `@santekno/specwave` npm package (TRD R6, ADR-015: scoped, never the unscoped name) under `npm/`: a dependency-free Node (≥ 18) launcher of a few hundred lines with its tests.
- On run: pick the release asset for the current OS/arch, reuse a cached binary in `~/.cache/specwave/<version>/` when its checksum matches, otherwise download it from GitHub Releases, verify SHA-256 against checksums pinned in the package, then exec it with all arguments passed through (`npx @santekno/specwave --demo`, `npx @santekno/specwave serve`).
- Reject and delete any binary whose checksum does not match, with a clear error and non-zero exit.
- The package name, binary name, and cache folder come from one constant so the R6 naming decision changes one line.

## Capabilities

### New Capabilities
- `npm-launcher`: the npm package that fetches, verifies, caches, and runs the Specwave binary.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-release-engineer`
- **Depends on:** `add-release-pipeline` (publishes the assets and checksums the launcher pins; not yet archived)
- **Covers:** FR-02, G1, G6, TRD §9 Node ≥ 18, ARCHITECTURE §3 npm launcher, ARCHITECTURE §11 compromised-release control, R6
- **Affected paths:** `npm/` (`package.json`, `bin/specwave.js`, `lib/`, `checksums.json` written by `scripts/pin-npm-checksums.sh` from `bin/checksums.txt`, `README.md`, `LICENSE`, `spec/`), `scripts/pin-npm-checksums.sh`, `scripts/npm-package.sh`, `scripts/npm-install-test.sh`, `scripts/releasecheck/` (npm tests), `Makefile` (`npm-test`, `npm-pins`, `npm-dry-run`, `npm-install-test`), `.github/workflows/ci.yml` (launcher matrix, npm install matrix, dry run), `.github/workflows/release.yml` (pin check, gated `npm` job), `.gitattributes`. `.goreleaser.yaml` is unchanged: the publish hook is the `npm` job of `release.yml`.
- **Dependencies:** none at runtime; Node built-ins only (`https`, `crypto`, `fs`, `child_process`).
- **SEC:** yes. Launcher and supply chain (ARCHITECTURE §11 compromised-release row); reviewed by `specwave-security-reviewer` before archive. Nothing is published to npm without the user's explicit approval, and not before the R6 naming decision.
- **Docs:** TRD §4.1 (`npx @santekno/specwave`), TRD §9 (Node ≥ 18), ARCHITECTURE §3 (npm launcher), ARCHITECTURE §10 (shared `~/.cache/specwave/<version>/` with the plugin launcher), ARCHITECTURE §14 (npm channel), ARCHITECTURE §16 (ADR-046, added in stage 1), `docs/RELEASING.md` (pin step, `npm` environment, checklist), README install section, `npm/README.md` (new).
- **Out of scope:** building and signing the release (`add-release-pipeline`), the plugin launcher `bin/specwave` (`add-claude-code-plugin`), auto-update (NFR-10).
