# Tasks

## 1. Risk and gates

- Risk level: **low**. Repository documents only; no code, endpoint, or runtime behaviour changes.
- Stage 1: `specwave-release-engineer` owns `LICENSE`, `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`, `README.md`, `.github/`. Stage 2: skipped, no payload or CLI contract. Stage 3: skipped, no tests. Stage 4: skipped, no browser surface or seam. Stage 5: stage 1 evidence (low).
- Skipped: Stages 2–4, reasons above.
- Skills: `specwave-invariants`, `specwave-design-system` (logo rules).
- Preflight result: _recorded at apply_.

- [ ] 1.1 Run preflight: `git status --short --branch` on `change/add-project-hygiene-docs`; `openspec validate add-project-hygiene-docs` passes. Verify by filling the preflight line above

## 2. Legal and policy files

- [ ] 2.1 Check `LICENSE` is MIT with holder "Santekno" and the current year; verify the GitHub licence detector reports MIT
- [ ] 2.2 Add `SECURITY.md` with GitHub private vulnerability reporting, supported versions, response expectations, and the local threat model scope from ARCHITECTURE §11; verify private reporting is enabled (repository setting changed only with user approval) and the link opens the report form
- [ ] 2.3 Add `CODE_OF_CONDUCT.md` (Contributor Covenant 2.1) with a contact method that is not a personal email; verify the GitHub community profile marks it present

## 3. Contributor guide

- [ ] 3.1 Add `CONTRIBUTING.md` covering the OpenSpec change workflow, `openspec/ROADMAP.md`, the apply pipeline in `openspec/config.yaml`, sub-agent ownership, the settled constraints in CLAUDE.md, and the MIT/BSD/Apache-2.0/ISC-only dependency policy with no GPL/AGPL code; verify the community profile marks it present
- [ ] 3.2 Add a release checklist item that blocks the first npm publish until the R6 naming decision is recorded; verify the item appears in `CONTRIBUTING.md` and is referenced from `docs/RELEASING.md` once that file exists

## 4. Documentation

- [ ] 4.1 README: add the independence statement ("not affiliated with or endorsed by the OpenSpec project; OpenSpec is a project of Fission AI"); verify the sentence appears once near the top
- [ ] 4.2 README: sync the feature list with TRD §3.1; verify every TRD §3.1 row has a matching README bullet
- [ ] 4.3 README: check logo use against docs/LOGO.md (lockup with dark `<picture>` source, unmodified SVGs, no OpenSpec logo nearby); verify by rendering the README in light and dark GitHub themes
- [ ] 4.4 README: link TRD, ARCHITECTURE, RESEARCH, LOGO, ROADMAP, SECURITY, and CONTRIBUTING; verify all links resolve with a markdown link check
- [ ] 4.5 Mark the TRD §14 hygiene items as present and note the R6 checkpoint in TRD §13; verify with `git diff docs/TRD.md`
- [ ] 4.6 Run the `specwave-docs-keeper` sweep over docs/, README.md, CLAUDE.md and `.claude/skills/specwave-*`; verify its report lists each file as amended or "no drift"
- [ ] 4.7 Logo usage is in scope but the files are not: verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 5. Review

- [ ] 5.1 Stage 5 gate (low): confirm the stage 1 evidence above (licence detector, community profile, link check, rendered README) on one stable snapshot; verify each check line is recorded
- [ ] 5.2 Record each loop round (findings, what was rerun); verify one line per round, or "no loop"
- [ ] 5.3 Write `add-project-hygiene-docs-commit.txt` and `PR-<nn>-add-project-hygiene-docs.md` in the scratchpad and show both raw; verify nothing is committed or pushed

## Workflow follow-up

- Archive after the gate: docs-keeper archive sweep, `openspec validate add-project-hygiene-docs`, `openspec archive add-project-hygiene-docs`, mark the ROADMAP row archived (no main spec, `skip_specs: true`).
