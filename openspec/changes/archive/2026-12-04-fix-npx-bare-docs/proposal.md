# Proposal

## Why

The documents say a bare `npx @santekno/specwave` starts the live dashboard on `127.0.0.1:4777` and opens the browser (README.md, `npm/README.md`, TRD §4.1, and the `open_browser` rows of TRD §7.3 and `docs/CONFIG.md`, ARCHITECTURE §10 and ADR-027). It does not. The npm launcher passes every argument through unchanged (FR-02), so a bare call passes none, and the binary (`cmd/specwave/main.go`, `run`) prints its usage to stderr and exits `2`. The dashboard needs `serve`.

User decision 2026-12-03: keep the code, change the documents. A bare call stays a usage error; the documents name the command that starts the dashboard.

## What Changes

- Replace the claim "a bare `npx @santekno/specwave` starts the live dashboard" with `npx @santekno/specwave serve` in README.md, `npm/README.md`, TRD §4.1, TRD §7.3 (`open_browser` row), `docs/CONFIG.md` (`open_browser` row), ARCHITECTURE §10 ("No browser from the hook") and the ADR-027 row.
- Say in README.md, `npm/README.md` and TRD §4.1 what a bare call does: the binary receives no arguments, prints its usage, and the launcher exits with the binary's exit code (`2`).
- ADR-027 keeps its decision; its text gets the corrected command and the dated note "corrected 2026-12-03 (fix-npx-bare-docs): a bare npx call prints usage; the dashboard is `npx @santekno/specwave serve`".
- Spec delta: MODIFIED requirement "Pass arguments and exit code through" in `npm-launcher`, with a new scenario "No arguments".
- An npm launcher test asserts that zero arguments reach the binary unchanged and that its exit code comes back (none exists today: the existing tests pass `--demo` or a fixed list).
- Add the row to `openspec/ROADMAP.md` in a new "Post-v0.1 fixes" section.
- No code behaviour changes: no change under `cmd/`, `internal/`, `npm/lib/`, or `npm/bin/`.

## Capabilities

### New Capabilities
- None.

### Modified Capabilities
- `npm-launcher`: requirement "Pass arguments and exit code through" gains the scenario "No arguments" (zero arguments pass through unchanged and the binary's usage exit code is returned). The requirement's behaviour is the one the launcher already has.

## Impact

- **Owner sub-agent:** `specwave-release-engineer` (owns `npm/`: the launcher test and `npm/README.md`); helper `specwave-docs-keeper` (README.md, TRD, ARCHITECTURE, CONFIG, ROADMAP, the sweep).
- **Depends on:** `add-npm-launcher` (archived 2026-12-03, #26; capability `npm-launcher`); `add-config-loading` (archived 2026-11-28; ADR-027 `open_browser`, only its wording changes).
- **Covers:** FR-02 (pass arguments and exit code through), TRD §4.1, TRD §7.3 `open_browser`. No new TRD id.
- **Affected paths:** `README.md`, `npm/README.md`, `npm/spec/launcher.test.js` (and `npm/spec/cli.test.js` for the entry point), `docs/TRD.md`, `docs/CONFIG.md`, `docs/ARCHITECTURE.md`, `openspec/ROADMAP.md`, `openspec/specs/npm-launcher/spec.md` (by archive).
- **Dependencies:** none added.
- **SEC:** no. The launcher code, the checksum check and the cache are unchanged; the change is wording and one test of argument pass-through.
- **Docs:**
  - README.md (Install block, "npx @santekno/specwave" line).
  - `npm/README.md` (Use block).
  - TRD §4.1 (the first `npx` block and the paragraph after it) and §7.3 (`open_browser` row). §7.1 needs no change: the CLI table already lists `serve`, and the usage exit code is the binary's.
  - `docs/CONFIG.md` (`open_browser` row).
  - ARCHITECTURE §10 ("No browser from the hook") and §16 ADR-027 (corrected command, dated note, decision unchanged).
  - Checked, no claim found: `site/index.html` (only `--demo`), `skills/specwave/SKILL.md`, `.claude/skills/`, `scripts/`, CLAUDE.md, docs/RESEARCH.md, docs/LOGO.md.
- **Settled constraints and ADRs:** none contradicted. ADR-027 (`open_browser` applies only to an interactive foreground `serve`) is unchanged; only its example command is corrected. No ADR, TRD risk, endpoint, config key, event kind or CLI command is added.
- **Out of scope:** making a bare `npx @santekno/specwave` start the dashboard (a code change, rejected by the user decision above); the `npx @santekno/specwave --demo` claim (it is true: `--demo` is a binary flag, `add-demo-session`); the release itself (`docs/RELEASING.md`, R6 checkpoint).
