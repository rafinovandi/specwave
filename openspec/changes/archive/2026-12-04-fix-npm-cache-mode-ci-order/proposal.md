# Proposal

## Why

The archive security review of `add-npm-launcher` raised two nits.

1. **The cached binary is `0755`.** The npm launcher (`npm/lib/launcher.js`) sets `0755` on the verified download before it renames it into the cache, and again on a cached file that has no execute bit; the plugin launchers (`bin/specwave`, `bin/specwave.ps1`) `chmod 755` the verified download (they never repair a cached file; one without the execute bit is deleted and fetched again). The folder around it is private (`0700`, owned by the user, ADR-029, ADR-046), but the file itself is readable and executable by everyone who can reach the folder, and no launcher looks at the mode of a cached binary at all. A cached binary that group or others can write passes every check: the SHA-256 is verified, then the file is executed, and a writer holding an open handle can change it in between. The folder check exists to stop exactly that class of problem for directories; the file needs the same rule (NFR-12, SEC-05).
2. **CI tests the export page before it is built.** In `.github/workflows/ci.yml` the job `lint and test` runs `make lint test` and `go test -count=1 ./...` before `make build`. `internal/web.TestExportTemplate` (SEC-08, ADR-061: one executable script, a CSP hash that matches it) therefore sees the committed placeholder, takes its "not built" branch, logs a line and passes. The check that matters, on the built page, never runs in CI. `make all` has the same order (`lint test build`).

## What Changes

- **One mode for the cached binary: `0700`** (owner read, write, execute), in both npm and plugin launchers. A new download is `chmod`ed `0700` before the rename (was `0755`); the temp file stays `0600` until the checksum matches (corrected 2026-12-04, archive docs sweep: `bin/specwave.ps1` under `pwsh` off Windows creates it with `FileMode.CreateNew`, .NET's default `0666` masked by the umask (`0644` under umask `022`), inside the version folder already checked to be this user's `0700` folder; `0600` holds for the npm launcher and `bin/specwave`). Windows has no mode bits to set; the folder's ACLs inherited from the user profile apply, as for the event store (ARCHITECTURE §9).
- **Every cache hit checks the file** (off Windows), after the existing "regular file, not a link" check and before the file is hashed:
  - owned by another user, or writable by group or others: the file is deleted and not run. npm exits 1 with a message naming the path and the mode; the plugin launchers treat it like an altered copy (delete, then fetch a fresh one; `hook` never downloads, so it fails open, silent without `SPECWAVE_DEBUG=1`).
  - otherwise, once the SHA-256 matches, a mode other than `0700` (the `0755` that earlier launcher versions wrote) is set to `0700` before the binary runs; the npm launcher also tightens a verified copy without the execute bit (a hand-saved `0600` or `0644` file), while the plugin launchers still require the execute bit and treat a copy without it as stale (deleted, then fetched again; `hook` fails open). If `chmod` fails, npm exits 1 and the plugin launchers fail open; the file is not run.
- The shared cache still works both ways: a `0700` binary written by either launcher is accepted by the other, and a `0755` one from an earlier version is accepted and tightened.
- **CI order.** In the `lint and test` job, `make build` and `make smoke` move before `make lint test WEB_CHECKS=0`, so the Go tests embed the built dashboard and export page. A new Makefile target `test-built` (also run by CI right after the build, and by `make all`) runs `TestExportTemplate` with a new test flag that turns "only the placeholder was seen" into a failure. `make all` becomes `lint build test test-built`.
- **Spec deltas:** MODIFIED "Cache verified binaries" in `npm-launcher`; MODIFIED "Verified download" in `plugin-packaging` (the `0700` rule and the writable-binary scenario); ADDED "Export template tested as built" in `release-artifacts`.
- New ADR-069 in ARCHITECTURE §16 (the cached binary is `0700`; a writable or foreign-owned one is deleted, not repaired). ARCHITECTURE §10, §11 and §14, the `specwave-invariants` skill, `npm/README.md`, `CLAUDE.md` and the Makefile header are updated. `openspec/ROADMAP.md` gets row 46.
- Not changed: the pins, the download path, the `PATH` candidate rule (a `specwave` on `PATH` stays trusted by its version string, ADR-029), the folder rule, exit codes other than the new refusal, and every hook response.

## Capabilities

### New Capabilities
- None.

### Modified Capabilities
- `npm-launcher`: requirement "Cache verified binaries" now fixes the cached binary's mode at `0700`, refuses and deletes a cached binary that others can write or another user owns, tightens a looser unwritable one after the checksum matches, and keeps the cache shared with the plugin launchers.
- `plugin-packaging`: requirement "Verified download" carries the same mode rule for the plugin launchers (the cache the two launchers share), with a scenario for a writable cached binary that is not run.
- `release-artifacts`: new requirement "Export template tested as built": CI runs the export template test against the built export page and fails when it saw only the placeholder (SEC-08, ADR-061).

## Impact

- **Owner sub-agent:** `specwave-release-engineer` (owns `npm/`, `Makefile`, `.github/`, `scripts/npm-install-test.sh`); helper `specwave-harness-adapter` (owns `bin/specwave`, `bin/specwave.ps1` and the plugin launcher tests in `internal/adapter/claudecode/plugin/`); helper `specwave-frontend` for the one flag in `internal/web/export_test.go` (it owns `internal/web/`); `specwave-docs-keeper` for the documents and the sweep. Roles edit disjoint files.
- **Depends on:** `add-npm-launcher` (archived 2026-12-03, #26; ROADMAP 36), `add-claude-code-plugin` (archived 2026-11-29, #12; ROADMAP 04), `add-html-export` (archived 2026-12-03, #47; ROADMAP 29), `add-release-pipeline` (archived 2026-12-01, #17; ROADMAP 37). All archived.
- **Covers:** FR-02 (npm install verifies before executing), NFR-12 (supply chain), SEC-05 (private files and directories), FR-70 and SEC-08 (the export page and its CSP), NFR-08 (the same on macOS, Linux, Windows). No new TRD id.
- **Affected paths:** `npm/lib/launcher.js`, `npm/spec/launcher.test.js`, `npm/README.md`, `bin/specwave`, `bin/specwave.ps1`, `internal/adapter/claudecode/plugin/launcher_test.go` (and its helpers), `scripts/npm-install-test.sh` (the seeded cache file), `.github/workflows/ci.yml`, `Makefile`, `internal/web/export_test.go`, `docs/ARCHITECTURE.md`, `CLAUDE.md`, `.claude/skills/specwave-invariants/SKILL.md`, `openspec/ROADMAP.md`, and `openspec/specs/{npm-launcher,plugin-packaging,release-artifacts}/spec.md` by archive.
- **Dependencies:** none added. Node built-ins, POSIX `sh` (`ls`, `id`, `chmod` already used), .NET APIs already used. The new test flag uses the standard library `flag` package.
- **SEC:** yes (launchers and supply chain, NFR-12). `specwave-security-reviewer` runs at stage 5; archive only after `VERDICT: pass` on the final state. The change adds no endpoint, no config key, no event kind, no CLI command, no hook response and no network access (NFR-10).
- **Docs:**
  - `docs/ARCHITECTURE.md` §10 (launcher steps 3 and 4: the mode check and `chmod 0700`; the shared-cache paragraph), §11 (the threat row "A tampered download, mirror, or cached copy reaches the plugin launcher": binary `0700`, writable or foreign copy deleted), §14 (Makefile targets: `test-built`, `all` order; CI: step order and the strict export check), §16 (new row ADR-069; ADR-029 and ADR-046 keep their decisions and get a one-line pointer).
  - `docs/TRD.md`: checked, no change: §4.1 and NFR-12 describe the pinned checksum and the shared cache folder, and none states the binary's mode.
  - `README.md`: the install text says the cache holds the binary, not its mode; checked, no change. `npm/README.md` "Cache" section: the mode and the refusal.
  - `CLAUDE.md`: the commands block (`make test-built`) and the launcher sentence in "Current state".
  - `.claude/skills/specwave-invariants/SKILL.md` ("Supply chain": the cached binary's mode); `.claude/skills/specwave-hook-contract/SKILL.md` line on the cache rule (one clause).
  - `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, `docs/RELEASING.md`: checked, no claim about the cached binary's mode or CI order; the docs-keeper sweep confirms.
- **Settled constraints and ADRs:** none contradicted. ADR-029 and ADR-046 fix the cache path, the pinned check and the folder rule; neither states the file mode (only ARCHITECTURE §10 step 4 "chmod 0755" and the §11 row do, and those are the text being corrected). ADR-069 records the new file rule. Fail open holds: the plugin launchers still print one stderr line and exit 0, silent for `hook`; the npm launcher keeps its documented exit 1 on a refused binary (ADR-046). No TRD risk is added.
- **Out of scope:** the hard-link count of a cached binary and a `chmod`-then-exec race on a file the user owns (the owner can already replace the file); Windows ACL inspection (no mode bits; the user profile's ACLs apply, as for the store); the signed-checksum and provenance work (`add-release-pipeline`); the TypeScript reducer-parity CI run (`add-ui-live-state`); making the dashboard assets test strict as well (the smoke target already fails the placeholder); the `go.mod minimum Go` job, which keeps testing the placeholder on purpose (no Node there).
