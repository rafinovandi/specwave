# Proposal

## Why

TRD §14 lists repository hygiene that must exist before v0.1.0: a private security reporting channel, contribution rules, a code of conduct, and a README that states Specwave is independent of OpenSpec and Fission AI. The naming conflict (TRD R6, RESEARCH §8) must also be settled before the first npm publish.

## What Changes

- Confirm `LICENSE` is MIT with the correct holder and year.
- Add `SECURITY.md` with a private reporting channel (GitHub private vulnerability reporting), supported versions, and the scope of the local threat model (ARCHITECTURE §11).
- Add `CONTRIBUTING.md`: OpenSpec workflow for changes, the roadmap, sub-agent ownership, dependency licence policy (MIT/BSD/Apache-2.0/ISC only, no GPL/AGPL), and the settled constraints contributors must not work around.
- Add `CODE_OF_CONDUCT.md` (Contributor Covenant 2.1).
- Update `README.md`: independence statement and Fission AI attribution, feature list mirroring TRD §3.1, logo usage per `docs/LOGO.md`, links to docs and the roadmap.
- Record the R6 naming decision checkpoint before the first npm publish.

## Capabilities

### New Capabilities
- None. Documentation only; `skip_specs: true`.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-release-engineer`
- **Depends on:** none
- **Covers:** TRD §14 (licensing, attribution, repository hygiene), R6, TRD §1.2 (not affiliated with OpenSpec), docs/LOGO.md "Never" rules
- **Affected paths:** `LICENSE`, `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `README.md`, `.github/` (issue templates, private reporting enabled in repository settings)
- **Dependencies:** none.
- **SEC:** no. `SECURITY.md` documents the reporting channel only.
- **Docs:** README.md (independence statement, feature list mirroring TRD §3.1, links), TRD §14 (hygiene items now present), TRD §13 R6 (checkpoint recorded), docs/LOGO.md (read for the rules; not modified), CLAUDE.md (CONTRIBUTING.md points to its settled constraints; no change expected).
- **Out of scope:** choosing the final product name (only the checkpoint), the release procedure itself (`add-release-pipeline`, `docs/RELEASING.md`), a documentation site.
