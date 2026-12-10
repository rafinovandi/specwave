# Proposal

## Why

OpenSpec 2.3.0 was released on 2026-12-02 and is the version on the maintainer's machine, but Specwave was last checked against 2.2.0 (2026-11-30). Running it against 2.3.0 shows three problems, and the user asked for the supported range to be written down (2026-12-10: adapt to 2.3.0, state the oldest supported version, support the latest better).

1. **A false notice on the newest release.** `internal/enrich/openspec/version.go` stops its tested range at 2.2, so a 2.3.0 CLI makes every session carry `version_above_tested` ("newer than the versions Specwave is tested with"), although every field Specwave reads is unchanged (probe below).
2. **Two disagreeing range tables.** `specwave doctor` (`internal/doctor/checks.go`, `OpenSpecMin`, `openSpecMaxMajor = 2`) passes 2.3.0 and would pass 2.9.0, while the poller warns from 2.3.0 up. The range is also written in six other places (TRD FR-26 and §9 compat table, ARCHITECTURE §7.1, the notice strings, README, the openspec-contract skill, risk R12). Nobody can answer "which OpenSpec versions are supported" from one place, and the floor (1.11) is a number with no recorded reason.
3. **Gaps the newest CLI exposes.** OpenSpec 2.3.0 can read a project's changes from a registered *store* (`store:` in `openspec/config.yaml` or `--store <id>`): `list --json` then reports `root.source` `declared` and `root.store_id`, and `root.path` is outside the project. The poller already reads such changes, but archive detection refuses a root outside the session directory (`safeRoot`), so a change archived in a store is never marked archived. Skills installed by 2.3.0 default to the global `~/.agents/skills` (since 2.1), which discovery already reads but no fixture records.

Probe of 2026-12-10 (scratch project, isolated `HOME`, `openspec` 2.3.0; details in design.md): `list --json`, `status --all --json`, `status --change <id> --json`, `status` for a missing change and `list --json` outside a project are field-for-field the same as the 2.2.0 fixtures (only `lastModified`, an error message sentence and task descriptions differ). So 2.3.0 needs no decoder change; it needs a recorded fixture set, a range that includes it, and the store-root archive gap closed.

## What Changes

- **One version policy table** in `internal/enrich/openspec` (the only package allowed to hold it: `enrich` may import `event` only, ARCHITECTURE §4): floor `1.11.0`, tested through `2.3` (latest tested `2.3.0`), the recorded fixture versions, and one `Classify(version)` that returns a band. `specwave doctor` imports that table instead of its own constants, so the poller and `doctor` can never disagree again.
- **Bands** (the version is metadata for a notice, never state, ADR-047; no feature is switched on or off by version): *below floor* (`< 1.11`): notice `version_below_supported`, doctor warning, polling still attempted and its failure shown by the existing `exit_error` reason; *supported* (`1.11` to `2.3.x`): no dashboard notice, doctor passes and says which version Specwave is tested with; *above tested* (`>= 2.4`, or any later major): notice `version_above_tested`, best effort, every field the CLI prints still read; *unreadable*: `version_unknown`. Boundaries are on the minor number, so `2.3.1` is supported and `2.4.0` is not yet.
- **Notice strings name the range** (EN and ID), e.g. "Specwave supports OpenSpec 1.11 to 2.3", filled from the same table by a test that fails when the strings and the table disagree (no new wire field, no change to the `change.sync` payload).
- **2.3.0 fixtures and tests**: `testdata/openspec/2.3.0/{cli,skills}` recorded from the real CLI and scrubbed; the fixture-contract tests become table-driven over `1.11.0`, `1.17.0`, `2.2.0`, `2.3.0`; a test asserts every recorded fixture version is inside the supported range and the range's two ends each have a fixture.
- **Store roots** (capability detection, not version gating): when the CLI reports a `root.path` outside the session directory (a registered store), archive detection asks the CLI (`openspec list --archived --json`, names `YYYY-MM-DD-<id>`, `archived: true`) instead of reading a directory outside the project; an older CLI that rejects the flag leaves the change unreported, as today (R12). Inside the project the directory-name read is unchanged.
- **Docs**: a "Compatibility" section in the README and `docs/CONFIG.md`-adjacent table, TRD FR-26 and the §9 compat table, ARCHITECTURE §7.1 and ADR-082, RESEARCH tasks with tagged claims, the openspec-contract skill. The docs site (`add-docs-site`, row 60) takes the same table when it lands; this change does not edit its files.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `openspec-reconciliation`: MODIFIED "Version tolerance" (the single policy table, the four bands, the range 1.11 to 2.3, 2.3.0 recorded, one source for doctor and poller); MODIFIED "Archive detection" (a root outside the session directory is read through the CLI's archived list, never as a directory).
- `cli-diagnostics`: MODIFIED "OpenSpec version never fails the install" (doctor uses the same table: below floor, above tested, and unreadable warn; supported passes and names the tested version).
- `openspec-stage-detection`: no requirement changes (skill names are unchanged in 2.3.0, probe below); a recorded 2.3.0 layout fixture only. Not a delta.

## Impact

- **Owner**: `specwave-openspec-integration`. Helpers: `specwave-go-backend` (`internal/doctor`, `cmd/specwave` wiring), `specwave-frontend` (the existing `OpenSpecNotice` strings in `web/src/i18n/{en,id}.json` only; no component change, no new key beyond text), `specwave-qa-engineer` (fixtures, table tests, contract check), `specwave-docs-keeper` (documents below).
- **Depends on**: none open. `add-openspec-reconciler` (row 21), `add-stage-detection` (row 20), `add-cli-diagnostics` (row 32) are archived. Siblings in flight: rows 55 to 59 (crew changes) and 60 `add-docs-site`; this change edits none of their files and keeps the UI edit to the two i18n JSON files.
- **Covers (TRD)**: FR-26 (range and notices), FR-24 (archive detection), FR-25 (no-OpenSpec mode, unchanged), FR-05 (doctor), NFR-05 (fail open), R3, R12. Not SEC-marked: no hook endpoint, auth, approval, steering, pause, redaction, export, launcher or signing path. Risk **moderate**: one enricher, `doctor`, notice text; no event kind, projection, or payload shape changes (`openspec{state,reason,version,notice}` keeps its fields and the four notice words).
- **Affected paths**: `internal/enrich/openspec/{version.go,poller.go,archive.go,runner.go}` and tests, `internal/doctor/checks.go` and tests, `testdata/openspec/2.3.0/`, `testdata/openspec/cli-fixtures.md`, `web/src/i18n/{en,id}.json`, `.claude/skills/specwave-openspec-contract/SKILL.md`.
- **Documents**: `docs/TRD.md` (FR-26 text and its acceptance column, §7 `specwave doctor` line, §9 compat table row for OpenSpec, R3 and R12 updates); `docs/ARCHITECTURE.md` (§7.1 "Version and availability", §15 failure table row "OpenSpec version outside ...", ADR-082 new row in §16, ADR-047 cross-link); `docs/RESEARCH.md` (§2 or §5.5 OpenSpec facts: 2.3.0 release, stores, floor evidence, tagged **[verified]** with the 2026-12-10 date for what the real CLI printed and the release notes said); `README.md` (new "Compatibility" section, `doctor` row at line 99 and the fix table at line 104); `docs/CONFIG.md` (no key; one line that no version key exists); `.claude/skills/specwave-openspec-contract/SKILL.md` ("Supported >=1.11 through 2.x; tested against ..." and the fixture list); `CLAUDE.md` ("OpenSpec through its CLI only" bullet is unchanged in rule, one clause added: the `--archived` list is CLI output, and the version table is the only range source). `docs/LOGO.md` and `assets/logo/` untouched.
- **ROADMAP**: row 61 (added by the caller to `openspec/ROADMAP.md`; this change does not edit it).
- **ADR**: new **ADR-082** "One OpenSpec version policy; capability over version" (amends ADR-047: range table single-sourced, bands, no gating). ADR-075 to ADR-081 belong to sibling changes.
- **Decisions to confirm (flagged, not assumed)**: (1) floor stays **1.11.0** (first release with `status --all --json`, release notes of 2026-08-26); (2) "tested through" moves to the minor **2.3**, so 2.4.0 will warn until the table is bumped; (3) archive detection for store roots adds one CLI call shape (`list --archived --json`) beyond the five commands in the openspec-contract skill, only when the root is outside the session directory. No version-gated behaviour is proposed, so no ADR-009 conflict; if the user prefers to leave store roots as "not reported" (R12), drop that one bullet and its tasks.

## Out of scope

- OpenSpec **lifecycle actions** (`openspec lifecycle actions --json`, 2.3.0): agent instructions, not state the dashboard needs; a candidate for v0.2.
- Showing `root.source` / `root.store_id` (stores) in the UI or event payload: that changes the `change.sync` payload and the projection, a separate high-risk change.
- Reading `openspec context --json`, `openspec doctor --json`, `openspec validate --json` or `instructions apply` progress: recorded in the probe, not needed by FR-20 to FR-26.
- Documentation site pages: row 60 `add-docs-site`.
- Crew canvas and message changes: rows 55 to 59.
