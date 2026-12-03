# Proposal

## Why

The archive security review of `add-cli-diagnostics` found that the remove fix `specwave doctor` prints for a refused `.specwave/` entry can name a different path in some shells than in the one it was quoted for. A cloned repository chooses those names (SEC-05). On POSIX the name goes in single quotes for `sh`, but fish reads `\'` and `\\` inside single quotes as escapes, so a name with a backslash or a quote can become another path or end the quoted word. On Windows the fix leaves out names with `%!"$`[]`, but PowerShell also treats the typographic quotes U+2018 to U+201B and U+201C to U+201E as quote characters, and those are not on that list. Escaping one more character at a time keeps the gap open, so this change prints a name only when every character is safe in every target shell.

## What Changes

- The remove fixes for a refused runtime entry (`rm -f`, `rm -r`, `sudo rm -r` on POSIX; `del`, `rmdir`, `rmdir /S` on Windows) name the entry only when every character of its project-relative path is on a fixed allowlist: ASCII letters and digits, `.`, `_`, `-`, `/`, the platform separator (`\` on Windows), and the space. The path must also not start with `-`.
- A name on the allowlist is printed bare when it has no space. With a space it goes in single quotes on POSIX and double quotes on Windows. Inside those quotes the allowlist leaves nothing that `sh`, `bash`, `zsh`, fish, `cmd.exe`, or PowerShell reads differently.
- Any other name, including one with a backslash or quote on POSIX, a typographic quote on Windows, any non-ASCII character, or a name starting with `-`, gets the name-free fix that already exists for names `doctor` cannot print. For a link or irregular entry that is `find .specwave ! -type d ! -type f -exec rm -f {} +` on POSIX and `dir /AL /S .specwave` on Windows. For a directory it is `ls -laR .specwave` or `dir /AL /S .specwave`.
- The single-quote escaping (`'\''`) and the Windows deny list (`%!"$`[]`) are removed. Nothing is escaped any more.
- The doc sentences that say a `.specwave/` entry is printed "shell-quoted" are reworded to describe the allowlist and the name-free fallback.

## Capabilities

### New Capabilities
- None.

### Modified Capabilities
- `cli-diagnostics`: the requirement "Each failed check has one remediation" gains the rule for when a remediation may name a `.specwave/` entry, with scenarios for a backslash or quote name on POSIX and a typographic-quote name on Windows.

## Impact

- **Roadmap:** not part of the v0.1 waves. This proposal adds the row to a new "Post-v0.1 fixes" section of `openspec/ROADMAP.md` (capability `cli-diagnostics`, owner `specwave-go-backend`, depends on `add-cli-diagnostics`).
- **Owner sub-agent:** `specwave-go-backend` (stage 1, `internal/doctor/`). The docs belong to `specwave-docs-keeper`. Stage 5 is run by `specwave-qa-engineer`, and also by `specwave-security-reviewer` because this closes a security review finding.
- **Depends on:** `add-cli-diagnostics`, archived 2026-12-03 (#36).
- **Covers:** FR-05 (one remediation per failed check), SEC-05 (refused runtime entries are removed without being followed, and a cloned repository chooses their names). This is the security follow-up from the `add-cli-diagnostics` archive review.
- **Affected paths (ARCHITECTURE §4):** `internal/doctor/checks.go` (`removeFix`, `removeDirFix`, and the quoting helpers) and `internal/doctor/checks_test.go` (`TestRemoveFix`, `TestRefusedFix`, `TestModesHostileName`). `cmd/specwave/` does not change. No new dependency.
- **SEC:** yes. The change is about the remediation text for SEC-05 runtime entries, and `cli-diagnostics` is marked **SEC** in ROADMAP.md (#32). It touches no hook endpoint, auth, approval, steering, pause, redaction, export, launcher, or release signing code.
- **Docs:**
  - `docs/TRD.md` §7.1, `specwave doctor` row: "prints it relative to the project and shell-quoted" becomes the allowlist rule and the name-free fallback.
  - `docs/ARCHITECTURE.md` §15, failure-modes row "Dashboard shows nothing": the same sentence ("shell-quoted, since a cloned repository can choose those names") is reworded.
  - No change needed in `README.md` (its `doctor` line only says "one command that fixes it"), `CLAUDE.md`, `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, or `.claude/skills/specwave-*/SKILL.md`, since none describes how a fix quotes a name. The docs-keeper sweep checks this claim.
- **ADR:** none. This is a fix inside FR-05 and SEC-05 and contradicts no accepted ADR. It adds no endpoint, config key, event kind, or CLI command, so no user decision is needed. ADR-067 stays reserved and unused.
- **Out of scope:**
  - Other `doctor` fixes that print no untrusted name: `kill`, `taskkill`, `lsof`, `netstat`, `chmod -R go-rwx .specwave`, `icacls`, `chmod 600 .specwave/config.yaml`, `specwave serve --open`, and the hook wiring fix.
  - How `doctor` finds refused entries (owned by the archived `add-cli-diagnostics`).
  - Any other command's output.
