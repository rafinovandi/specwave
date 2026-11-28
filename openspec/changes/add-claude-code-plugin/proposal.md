# Proposal

## Why

The primary install path is the Claude Code plugin marketplace (FR-01, G1: two commands, under 60 s). The plugin must wire hooks to the server, start the server on session start, and find or fetch the binary, all without ever blocking a session (FR-06).

## What Changes

- `.claude-plugin/plugin.json` and `.claude-plugin/marketplace.json` so `/plugin marketplace add santekno/specwave` + `/plugin install specwave@specwave` works.
- `hooks/hooks.json` in the plugin itself (marketplace-declared hooks do not run): a `SessionStart` command hook running `bin/specwave serve --detach --quiet`, and HTTP hooks to `http://127.0.0.1:4777/v1/hooks/claude-code` for every event in FR-10, 2 s timeout, `PermissionRequest` 150 s.
- `bin/specwave` (POSIX) and `bin/specwave.ps1` launchers: use a matching binary from `PATH` or `~/.cache/specwave/<version>/`, otherwise download the release asset, verify SHA-256 against a value pinned in the plugin, cache, exec. Any failure exits 0 with one stderr line.
- A placeholder `skills/specwave/SKILL.md` (full behaviour in `add-specwave-skill`).

## Capabilities

### New Capabilities
- `plugin-packaging`: how specwave is installed into Claude Code, which hooks it registers, and how the launcher locates a verified binary while failing open.

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-harness-adapter`; Windows CI for the `.ps1` launcher with `specwave-release-engineer`
- **Depends on:** `bootstrap-go-skeleton` (not yet archived); checksum values from `add-release-pipeline` (not yet archived)
- **SEC:** yes — launchers verify and exec downloaded binaries (supply chain); reviewed by `specwave-security-reviewer` before archive
- **Covers:** FR-01, FR-06, FR-10 (hook registration), NFR-05, ARCHITECTURE §10, R1 (fixed port)
- **Affected paths:** `.claude-plugin/plugin.json`, `.claude-plugin/marketplace.json`, `hooks/hooks.json`, `bin/specwave`, `bin/specwave.ps1`, `skills/specwave/SKILL.md`
- **Note:** checksum pinning needs release assets from `add-release-pipeline`; until then the launcher is tested against a local fake release.
- **Docs:** ARCHITECTURE §10 (`hooks.json` replaced by the verified field names and event list; launcher steps; pinned-checksum location); RESEARCH §5.1, §5.7 (re-verify hook fields and plugin layout with date); TRD §4.1 and FR-01 (install commands as shipped); README "Planned install" becomes real install and uninstall; CLAUDE.md (plugin paths now exist); `.claude/skills/specwave-hook-contract` "Timeouts" (as shipped).
- **Non-TRD additions (flagged):** `bin/checksums.txt` as the pinned-checksum file and `hooks/README.md` recording the hooks-reference date. Neither changes observable behaviour beyond ARCHITECTURE §10.
- **Out of scope:** the full `/specwave` skill (`add-specwave-skill`), the `specwave hook` forwarder (`add-hook-forwarder`), release assets and signing (`add-release-pipeline`), the npm launcher (`add-npm-launcher`), the hook endpoint itself (`add-hook-ingest`).
