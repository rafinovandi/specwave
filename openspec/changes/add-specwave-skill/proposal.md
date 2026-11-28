# Proposal

## Why

Inside Claude Code the user's natural entry point is a slash command, not a shell. FR-90…FR-92 require a `/specwave` skill that opens the dashboard, exports the session, or shows status, whether or not an OpenSpec change is active. The plugin change shipped only a placeholder.

## What Changes

- Replace the placeholder `skills/specwave/SKILL.md` with the real skill: it runs `specwave status --json`, then offers three actions: open live dashboard, export HTML, show status.
- Live dashboard: start the server if it is not running (`specwave serve --detach --open`), print the local URL, and open the browser when possible.
- Export: run `specwave export --session latest -o <file>` (redacted by default) and print the file path; content is included only when the user asks explicitly.
- Status: print the status summary in the terminal.
- Works with no OpenSpec change active and with OpenSpec not installed.

## Capabilities

### New Capabilities
- `specwave-skill`: the `/specwave` skill's actions and its behaviour with and without OpenSpec.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-harness-adapter`
- **Depends on:** `add-claude-code-plugin`, `add-html-export`, `add-cli-diagnostics` (none archived yet)
- **Covers:** FR-90, FR-91, FR-92, FR-71 (redacted default from the skill), ARCHITECTURE §10 `skills/specwave/SKILL.md`, ARCHITECTURE §15 "Server not running" row
- **Affected paths:** `skills/specwave/SKILL.md`, plugin fixtures under `testdata/`
- **Dependencies:** none new.
- **SEC:** no. The skill only calls documented CLI commands; the redacted export default it relies on is owned and reviewed in `add-html-export`.
- **Docs:** TRD §4.2 (live session flow), TRD §5.12 (FR-90…FR-92), ARCHITECTURE §10 (`skills/specwave/SKILL.md`), ARCHITECTURE §15 ("Server not running" row), README usage section.
- **Out of scope:** the `status --json` contract (`add-cli-diagnostics`), export content and redaction (`add-html-export`), running OpenSpec actions or approving, noting or pausing from the terminal (TRD §1.4).
