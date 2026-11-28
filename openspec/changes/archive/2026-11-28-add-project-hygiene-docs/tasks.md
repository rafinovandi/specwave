# Tasks

## 1. Risk and gates

- Risk level: **low**. Repository documents only; no code, endpoint, or runtime behaviour changes.
- Stage 1: `specwave-release-engineer` owns `LICENSE`, `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `README.md`, `.github/`. Stage 2: skipped, no payload or CLI contract. Stage 3: skipped, no tests. Stage 4: skipped, no browser surface or seam. Stage 5: stage 1 evidence (low).
- Skipped: Stages 2–4, reasons above.
- Skills: `specwave-invariants`, `specwave-design-system` (logo rules).
- Preflight result: 2026-11-28, worktree `.claude/worktrees/add-project-hygiene-docs` on `change/add-project-hygiene-docs`, clean; `openspec validate` pass.

- [x] 1.1 Run preflight: `git status --short --branch` on `change/add-project-hygiene-docs`; `openspec validate add-project-hygiene-docs` passes. Verify by filling the preflight line above

## 2. Legal and policy files

- [x] 2.1 Check `LICENSE` is MIT with holder "Santekno" and the current year; verify the GitHub licence detector reports MIT
  - Evidence: `LICENSE` unchanged ("Copyright (c) 2026 Santekno and Specwave contributors"); body identical to 5 independent MIT texts after whitespace normalisation; `gh api repos/santekno/specwave/license` → `spdx: MIT` (file unchanged from `main`).
- [x] 2.2 Add `SECURITY.md` with GitHub private vulnerability reporting, supported versions, response expectations, and the local threat model scope from ARCHITECTURE §11; verify private reporting is enabled (repository setting changed only with user approval) and the link opens the report form
  - 2026-11-28: private vulnerability reporting enabled by the orchestrator on user approval (`gh api repos/santekno/specwave/private-vulnerability-reporting` → {"enabled":true}).
  - Done locally: `SECURITY.md` written (link to `/security/advisories/new`, owner note on the setting, supported versions, response targets, in/out of scope from ARCHITECTURE §11). Pending settings: `gh api repos/santekno/specwave/private-vulnerability-reporting` → `{"enabled":false}`; the owner must enable it, then confirm the link opens the form.
- [x] 2.3 Add `CODE_OF_CONDUCT.md` (Contributor Covenant 2.1) with a contact method that is not a personal email; verify the GitHub community profile marks it present
  - 2026-11-28: GitHub community profile reports code_of_conduct present (health 75%).
  - Done locally: text equals upstream 2.1 apart from the contact line (whitespace-normalised diff); contact is the private reporting form plus GitHub report-content, no email address (grep). Pending push: community profile currently reports `code_of_conduct: null` for `main`. Owner decision: keep the interim contact or set a dedicated non-personal address.

## 3. Contributor guide

- [x] 3.1 Add `CONTRIBUTING.md` covering the OpenSpec change workflow, `openspec/ROADMAP.md`, the apply pipeline in `openspec/config.yaml`, sub-agent ownership, the settled constraints in CLAUDE.md, and the MIT/BSD/Apache-2.0/ISC-only dependency policy with no GPL/AGPL code; verify the community profile marks it present
  - 2026-11-28: GitHub community profile reports contributing present.
  - Done locally: `CONTRIBUTING.md` at the repository root covers every listed topic; link check 17/17 relative links ok. Pending push: community profile currently reports `contributing: null` for `main`.
- [x] 3.2 Add a release checklist item that blocks the first npm publish until the R6 naming decision is recorded; verify the item appears in `CONTRIBUTING.md` and is referenced from `docs/RELEASING.md` once that file exists
  - Evidence: `grep -n 'R6 naming checkpoint' CONTRIBUTING.md` → line 98. `docs/RELEASING.md` does not exist yet; the reference is carried by `add-release-pipeline` task 7.1 ("the R6 checkpoint") and noted in CONTRIBUTING and TRD R6.

## 4. Documentation

- [x] 4.1 README: add the independence statement ("not affiliated with or endorsed by the OpenSpec project; OpenSpec is a project of Fission AI"); verify the sentence appears once near the top
  - Evidence: `grep -c` → 1, at README line 20, before the first `##` heading (line 24).
- [x] 4.2 README: sync the feature list with TRD §3.1; verify every TRD §3.1 row has a matching README bullet
  - Evidence: script over the TRD §3.1 table → 12/12 rows matched by a `- **<Area>**` bullet; 12 bullets in the section, no extras.
- [x] 4.3 README: check logo use against docs/LOGO.md (lockup with dark `<picture>` source, unmodified SVGs, no OpenSpec logo nearby); verify by rendering the README in light and dark GitHub themes
  - 2026-11-28: GitHub-rendered README (`gh api …/readme` HTML) has the `<picture>` with the dark lockup source and the light lockup img at height 52; local light/dark screenshots from stage 1.
  - Done locally: `<picture>` with `specwave-lockup-dark.svg` dark source and `specwave-lockup.svg` default, height 52 (min 28), no OpenSpec image; `git diff --stat -- assets/logo docs/LOGO.md` empty; headless Chrome render on #ffffff and #0d1117 shows the correct lockup per LOGO.md colours. Pending push: render in GitHub's light and dark themes.
- [x] 4.4 README: link TRD, ARCHITECTURE, RESEARCH, LOGO, ROADMAP, SECURITY, and CONTRIBUTING; verify all links resolve with a markdown link check
  - Evidence: offline link check (relative paths and heading anchors) over README, SECURITY, CONTRIBUTING, CODE_OF_CONDUCT, TRD → 0 broken; checker negative-tested; 9 unique external URLs → HTTP 200.
- [x] 4.5 Mark the TRD §14 hygiene items as present and note the R6 checkpoint in TRD §13; verify with `git diff docs/TRD.md`
  - Evidence: `git diff docs/TRD.md` shows the R6 checkpoint sentence in §13 and Present/Pending sub-bullets under §14 hygiene; nothing else changed.
- [x] 4.6 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md and `.claude/skills/specwave-*`; verify its report lists each file as amended or "no drift"
  - Evidence: 2026-11-28 sweep report covers every file: CONTRIBUTING.md amended (the R6 checkpoint now cites where the dated decision is recorded); TRD, ARCHITECTURE, RESEARCH, LOGO, README, ROADMAP, SECURITY, CODE_OF_CONDUCT and the five skills show no drift. Out-of-scope drift reported, not edited: the docs-keeper agent still names README "What it will show"; CLAUDE.md and config.yaml still say "working name" (pre-existing since 7a5d52b).
- [x] 4.7 Logo usage is in scope but the files are not: verify `git diff --stat -- assets/logo docs/LOGO.md` is empty
  - Evidence: 2026-11-28 `git diff --stat -- assets/logo docs/LOGO.md` printed nothing (exit 0), and `git status --short` on both paths printed nothing.

## 5. Review

- [x] 5.1 Stage 5 gate (low): confirm the stage 1 evidence above (licence detector, community profile, link check, rendered README) on one stable snapshot; verify each check line is recorded
  - Gate 2026-11-28 (orchestrator): evidence recorded under 2.1, 3.2, 4.1, 4.2, 4.4, 4.5, 4.6, 4.7; 2.2, 2.3, 3.1, 4.3 remain open pending push and the private-reporting setting.
- [x] 5.2 Record each loop round (findings, what was rerun); verify one line per round, or "no loop"
  - Round 1: docs-keeper fixed CONTRIBUTING.md R6 line; orchestrator fixed drift in CLAUDE.md naming line, config.yaml naming line and ADR range, specwave-docs-keeper README heading. Rerun: none needed (docs-only).
- [x] 5.3 Write `add-project-hygiene-docs-commit.txt` and `PR-<nn>-add-project-hygiene-docs.md` in the scratchpad and show both raw; verify nothing is committed or pushed
- [x] 5.4 Archive sweep 2026-11-28: SECURITY.md lost the "not switched on yet" fallback and the maintainer note on enabling private reporting (enabled 2026-11-28, `gh api …/private-vulnerability-reporting` → `{"enabled":true}`), and "design phase" became "early development"; TRD §14 "Present" line updated to match; CONTRIBUTING fail-open constraint now covers the `specwave hook` forwarder.

## Workflow follow-up

- Archive after the gate: docs-keeper archive sweep, `openspec validate add-project-hygiene-docs`, `openspec archive add-project-hygiene-docs`, mark the ROADMAP row archived (no main spec, `skip_specs: true`).
