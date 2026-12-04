# Proposal

## Why

`fix-doctor-remove-quoting` (#64) made `specwave doctor` name a refused `.specwave/` entry in a remove fix only when every character is on an allowlist. A cloned repository chooses those names (SEC-05). The rule's claim is that an allowlisted name stays one exact argument in `sh`, `dash`, `bash`, `zsh`, fish, `cmd.exe`, Windows PowerShell 5.1, and PowerShell 7. No shell has ever checked that claim for the Windows fixes or for fish, so it rests on the shells' documented quoting rules. CI runs the doctor tests only on Ubuntu, so no Windows fix has ever met a Windows shell (follow-up F4 of that change's security review). This change makes the target shells check the printed fixes on every pull request.

## What Changes

- A new table-driven Go test in `internal/doctor` builds every remove fix that `doctor` prints. That covers `rm -f`, `rm -r`, `sudo rm -r`, the name-free `find …` and `ls -laR .specwave` on POSIX, and `del`, `rmdir`, `rmdir /S`, and the name-free `dir /AL /S .specwave` on Windows. It builds them for a table of allowlisted names (spaces included) and rejected names. It then checks that each installed target shell parses each fix into exactly the intended words, without running it:
  - `sh`, `dash`, `bash`, `zsh`, and fish: each fix's words become the arguments of a `printf` that prints them one per line. PATH holds only an empty directory.
  - `cmd.exe` (Windows only): a `for` loop echoes each word of the fix.
  - Windows PowerShell 5.1 and PowerShell 7: the PowerShell parser reads the fix, and nothing runs.
- A rejected name must not appear in its fix. Each shell also parses control lines that must fail in a known way, which proves the check can fail:
  - a name with an unquoted space must split into two words;
  - on POSIX, a hidden second `rm` must fail to start;
  - in PowerShell, two statements must be refused.
- A shell that is not available is skipped, and the skip message names it with the reason. fish runs only where it is already installed. It is GPL-2.0 and not preinstalled on the GitHub runners, and ADR-040 forbids installing it in CI, so CI does not cover fish.
- The `windows` job of `.github/workflows/ci.yml` gets one step. It runs the test with `-v` and fails unless the `cmd.exe`, Windows PowerShell 5.1, and PowerShell 7 parts passed. The Ubuntu `lint and test` job already runs the test with `sh`, `dash`, and `bash` through `make test`.
- No production code changes. The fix text and the allowlist stay as `fix-doctor-remove-quoting` left them. If a shell disagrees with a fix, the test stays red and the finding goes to `specwave-go-backend` as a code change.

## Capabilities

### New Capabilities

- None.

### Modified Capabilities

- `cli-diagnostics`: ADDED requirement "Printed fixes are checked by the shells they target". It is ADDED, not MODIFIED, because `fix-doctor-remove-quoting`, whose archive is in flight, modifies "Each failed check has one remediation". A separate requirement keeps the two deltas apart.

## Impact

- **Roadmap:** not part of the v0.1 waves. This proposal adds row 47 at the end of the "Post-v0.1 fixes" table in `openspec/ROADMAP.md` (capability `cli-diagnostics`, owner `specwave-qa-engineer` with `specwave-release-engineer`). It touches no other row.
- **Owner sub-agent:** `specwave-qa-engineer` (stage 1: the new test files in `internal/doctor/`). Helper: `specwave-release-engineer` (stage 1: the Windows step in `.github/workflows/ci.yml`; the files are disjoint). The docs belong to `specwave-docs-keeper`. Stage 5 is run by `specwave-qa-engineer` in a separate read-only run. `specwave-security-reviewer` also joins stage 5, because F4 came from its review and the change runs GPL-licensed shells in CI under ADR-040.
- **Depends on:**
  - `fix-doctor-remove-quoting`: merged as #64 (`fe9f2cb`); its OpenSpec archive is in flight in parallel. This change needs only the merged code.
  - `add-cli-diagnostics`: archived 2026-12-03 (#36).
- **Covers:** FR-05 (one remediation per failed check) and SEC-05 (a refused runtime entry is removed without being followed, and a cloned repository chooses its name), as test evidence. It closes F4.
- **Affected paths (ARCHITECTURE §4):**
  - `internal/doctor/fixparse_test.go` (new).
  - `internal/doctor/fixparse_windows_test.go` (new, `//go:build windows`).
  - `.github/workflows/ci.yml` (job `windows`: one step and one comment line).
  - Unchanged: `internal/doctor/checks.go`, `modes.go`, `checks_test.go`, and `cmd/specwave/`.
  - No new dependency; the test uses the Go standard library only. The shells are OS components or tools preinstalled on the runner images. PowerShell 7 is MIT. bash (GPL-3.0) runs as the runner's preinstalled copy, which ADR-040 allows.
- **SEC:** not marked. The change touches no hook endpoint, auth, approval, steering, pause, redaction, export, launcher, or release signing; it adds a test and a CI step. Stage 5 still includes the security reviewer (see Owner).
- **Docs:**
  - `docs/ARCHITECTURE.md` §14, CI paragraph, **plugin launchers** job: on `windows-latest` it also runs this test and fails unless the `cmd.exe`, Windows PowerShell 5.1, and PowerShell 7 parts passed; fish is never installed in CI (ADR-040).
  - No change expected in the following; the docs-keeper sweep checks this claim:
    - `docs/TRD.md` §7.1 (`specwave doctor` row), §11, and §14 (no new GPL tool runs in CI).
    - `docs/ARCHITECTURE.md` §15 (failure-modes row) and §16 (ADR-040 row).
    - `README.md` (doctor fixes table, and the note that the Windows fixes are cmd.exe commands).
    - `CLAUDE.md` (CI bullet and the plugin-test line).
    - `docs/RELEASING.md`, `docs/CONFIG.md`, `docs/RESEARCH.md`, `docs/LOGO.md`.
    - `.claude/skills/specwave-*/SKILL.md`.
- **ADR:** none. The change applies ADR-040 and contradicts no accepted ADR. It adds no endpoint, config key, event kind, or CLI command, so no user decision is needed. ADR-070 stays reserved and unused. No TRD risk is added.
- **Out of scope:**
  - Any change to the fix text or the allowlist, which `fix-doctor-remove-quoting` owns.
  - Whether a Windows fix works when pasted into PowerShell. README says to run the Windows fixes in cmd.exe. This check only proves that the name stays one exact word there.
  - PowerShell as a target for the POSIX fixes (`{}` is a script block in PowerShell).
  - `TestModesHostileName`, which stays as it is: it removes real links through `Modes` and runs the `find` fix in `sh` inside a temporary directory.
  - Installing any shell in CI, asserting zsh in CI, and the macOS CI job.
