# Proposal

## Why

The archive security review of `fix-doctor-remove-quoting` found that `specwave doctor` still prints the raw name of a `.specwave/` entry in the reason line, although the fix line now names an entry only from an allowlist. A cloned repository chooses those names (SEC-05). A long run of spaces followed by `fix: <command>` makes a terminal wrap the reason so that a row starts with six spaces and `fix: `, which looks exactly like the one remediation line on an 80- or 120-column terminal. Other characters in a name (an ANSI escape, a no-break space, fullwidth letters) also reach the terminal as they are, because the reason is only cut to one line and its control and format characters turned into spaces. The same review gate (stage 5) found two more reasons that reached the terminal from a cloned repository: the `port` reason's configuration error (QA F2) and the hooks reason's absolute settings paths.

## What Changes

- When a `doctor` reason names an entry under `.specwave/`, the name is shown as it is only when it passes the remediation allowlist from `fix-doctor-remove-quoting`, holds no space, and is at most 160 characters long. Every real runtime path, including `.specwave/sessions/<128-character id>/events.jsonl`, stays as it prints today.
- Any other name is shown as a double-quoted, Go-style escaped string: every space becomes `\x20`, `"` and `\` are escaped, a control character becomes `\n`, `\r`, `\t`, `\x1b`, and so on, a non-ASCII character becomes `\uXXXX` or `\UXXXXXXXX`, and a byte that is not UTF-8 becomes `\xXX`. The shown name therefore holds no space, no layout character, and nothing but printable ASCII, so no part of the reason can read as `fix: <command>`.
- A shown name is cut after 160 characters, never inside an escape, with `...` after the closing quote, so it is at most 165 characters.
- The `cannot read` and `cannot inspect` reasons show the error cause without its path (for example `permission denied`), so the raw name does not come back through the error text.
- The `server health` reasons for a refused runtime entry or an unusable server record show the entry relative to the project and the cause without the absolute path, so the project directory's name never reaches those reasons (review finding F1, design D6; the `port` and hooks reasons are covered by D7).
- The `server health` cause is kept only when it is a fixed text (an OS error, the runtime tree check's fixed tails, or a fixed text for a server record that is not valid JSON or holds a wrong value); anything else is replaced by a fixed sentence, so neither the project directory's name nor the record's content reaches that reason (stage 5 round 1, design D6).
- The `port` reason no longer appends the configuration load error, which named the absolute path of `.specwave/config.yaml` and could quote a key or a value of that file; it says the configuration could not be read and that `specwave serve` prints why (stage 5 round 1, QA F2, design D7).
- The hooks reason names a settings file in the project relative to the project (`.claude/settings.json`), so the project directory's name does not reach it (design D7).
- Every reason has each run of white space folded into one space after the existing one-line filter, so no reason, whatever a probe or a file put in it, can wrap into a row that starts like a fix line. Fix lines are not changed (design D8).
- Remediation lines and their rules do not change.
- `README.md`'s `doctor` table row that says the path is printed "relative to the project and quoted" is corrected to the allowlist rule, and the reason rule is added beside the remediation rule in TRD §7.1 and ARCHITECTURE §15.

## Capabilities

### New Capabilities
- None.

### Modified Capabilities
- `cli-diagnostics`: ADDED requirement "A reason shows a runtime entry's name safely" with scenarios for a plain name, a name with a space, a long run of spaces, a newline or terminal escape, non-ASCII and invisible characters, a very long name, an error cause, and the server health reason. The brief asked for a MODIFIED requirement; design D1 explains why it is a separate ADDED requirement (the merged text would exceed the 500-character strict limit, and a MODIFIED delta would have to copy `fix-doctor-remove-quoting`'s requirement and wait for its archive). "Each failed check has one remediation" is not modified.

## Impact

- **Roadmap:** not part of the v0.1 waves. This proposal adds row 49 at the end of the "Post-v0.1 fixes" table of `openspec/ROADMAP.md` (capability `cli-diagnostics`, owner `specwave-go-backend`, depends on 42 and 32).
- **Owner sub-agent:** `specwave-go-backend` (stage 1, `internal/doctor/`). The docs belong to `specwave-docs-keeper`. Stage 4 (CLI seam) is `specwave-qa-engineer`. Stage 5 is `specwave-qa-engineer` and `specwave-security-reviewer`, because this closes a security review finding.
- **Depends on:** `fix-doctor-remove-quoting` (row 42, merged #64, archive in flight; this change reuses its allowlist and leaves its requirement as is) and `add-cli-diagnostics` (row 32, archived 2026-12-03, #36). Runs beside `test-doctor-fix-shell-parse` (row 47, in flight), which adds tests in `internal/doctor/fixparse*_test.go`; this change does not touch those files; in `checks_test.go` it changes only two inputs of `TestServerHealth`, and in `checks.go` only the `ServerHealth` and `Hooks` reasons and the `Wiring` type.
- **Covers:** FR-05 (doctor prints the reason for a failed check and one remediation), SEC-05 (refused runtime entries, whose names a cloned repository chooses).
- **Affected paths (ARCHITECTURE §4):** new `internal/doctor/reason.go` (the shown-name and cause helpers) and `internal/doctor/reason_test.go`; `internal/doctor/modes.go` (the four reasons that name an entry or print a walk error); `internal/doctor/checks.go` (the two `ServerHealth` reasons and the `Hooks` reasons, no fix; `Wiring` gains a `Project` field); `internal/doctor/doctor.go` (`runOne` folds white-space runs in the reason); `internal/api/doctor.go` (passes the project directory as `Wiring.Project`); `cmd/specwave/doctor.go` (the `port` reason's configuration error replaced by a fixed text, stage 5 round 1); `internal/doctor/checks_test.go` (two `TestServerHealth` inputs made real errors). `cmd/specwave/` gains one test file, `doctor_reason_test.go`. No new dependency: `strconv`, `unicode`, `unicode/utf8`, `errors`, `io/fs`, `encoding/json`, `time`, `path/filepath` from the standard library.
- **SEC:** yes. It changes text printed for SEC-05 runtime entries, and `cli-diagnostics` is marked **SEC** in ROADMAP.md (#32). It touches no hook endpoint, auth, approval, steering, pause, redaction, export, launcher, or release signing code.
- **Docs:**
  - `README.md` line 110 (`doctor` remediation table, row "`.specwave/` entry that is a symlink …"): "with the path relative to the project and quoted" becomes the allowlist rule (letters, digits, `. _ - /`, space, `\` on Windows; no leading `-`; quoted only when it holds a space), and the row says the reason shows any other name escaped.
  - `docs/TRD.md` §7.1, `specwave doctor` row: add one clause that a reason shows a `.specwave/` name bare only on the allowlist with no space, else escaped and double-quoted, at most 165 characters.
  - `docs/ARCHITECTURE.md` §15, failure-modes row "Dashboard shows nothing": the same clause, kept in step with TRD §7.1.
  - No change needed in `CLAUDE.md`, `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, `skills/specwave/SKILL.md`, or `.claude/skills/specwave-*/SKILL.md`, since none describes doctor's output format. The docs-keeper sweep checks this claim.
- **ADR:** none. This is a fix inside FR-05 and SEC-05 and contradicts no accepted ADR. It adds no endpoint, config key, event kind, CLI command, or flag, so no user decision is needed. ADR-072 stays free. No TRD risk.
- **Out of scope:**
  - Remediation lines, the allowlist itself, and their shell-parse tests (owned by `fix-doctor-remove-quoting` and `test-doctor-fix-shell-parse`).
  - The `specwave status` error line, which prints the same error on stderr with no fix line (design Risks).
  - Escaping probe output in reasons (`claude --version`, `openspec --version`, the port owner), which names no `.specwave/` entry; the white-space fold of design D8 still applies to those reasons.
  - The `oneLine` filter applied to every reason and fix, which stays as it is; the fold of D8 runs after it, on reasons only.
  - A configuration directory path (`~/.claude` or `$CLAUDE_CONFIG_DIR`) in the hooks reason, which the user, not a cloned repository, chooses; the fold of D8 still applies.
