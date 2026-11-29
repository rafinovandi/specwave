# Proposal

## Why

The primary install path is the Claude Code plugin marketplace (FR-01, G1: two commands, under 60 s). The plugin must wire hooks to the server, start the server on session start, and find or fetch the binary, all without ever blocking a session (FR-06).

## What Changes

- `.claude-plugin/plugin.json` and `.claude-plugin/marketplace.json` so `/plugin marketplace add santekno/specwave` + `/plugin install specwave@specwave` works.
- `hooks/hooks.json` in the plugin itself (marketplace-declared hooks do not run). `SessionStart` is one async command hook, `bin/specwave serve --detach --quiet </dev/null; bin/specwave hook`. `SessionEnd` is a command hook through `bin/specwave hook` with timeout 3. Both run from `$CLAUDE_PROJECT_DIR` (ADR-028). Every other FR-10 event is an HTTP hook to `http://127.0.0.1:4777/v1/hooks/claude-code`, 2 s timeout, `PermissionRequest` 150 s.
- `bin/specwave` (POSIX) and `bin/specwave.ps1` launchers: use a matching binary from `PATH` or `~/.cache/specwave/<version>/`, otherwise download the release asset, verify SHA-256 against a value pinned in the plugin, cache, exec. Any failure exits 0 with one stderr line.
- A placeholder `skills/specwave/SKILL.md` (full behaviour in `add-specwave-skill`).

## Capabilities

### New Capabilities
- `plugin-packaging`: how specwave is installed into Claude Code, which hooks it registers, and how the launcher locates a verified binary while failing open.

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-harness-adapter`; Windows CI for the `.ps1` launcher with `specwave-release-engineer`
- **Depends on:** `bootstrap-go-skeleton` (archived 2026-11-28, #5); `add-hook-forwarder` (merged, `specwave hook` and ADR-028); checksum values and raw-binary release assets from `add-release-pipeline` (not yet archived)
- **SEC:** yes — launchers verify and exec downloaded binaries (supply chain); reviewed by `specwave-security-reviewer` before archive
- **Covers:** FR-01, FR-06, FR-10 (hook registration), NFR-05, ARCHITECTURE §10, R1 (fixed port)
- **Affected paths:** `.claude-plugin/plugin.json`, `.claude-plugin/marketplace.json`, `hooks/hooks.json`, `hooks/README.md`, `bin/specwave`, `bin/specwave.ps1`, `bin/checksums.txt`, `scripts/pin-checksums.sh`, `skills/specwave/SKILL.md`, `internal/adapter/claudecode/plugin/` (tests), `internal/config` and `docs/CONFIG.md` (reserved `SPECWAVE_*` launcher variables), `.github/workflows/ci.yml` (shellcheck, Windows and macOS launcher jobs)
- **Note:** checksum pinning needs release assets from `add-release-pipeline`; until then the launcher is tested against a local fake release.
- **Docs:** ARCHITECTURE §10 (`hooks.json` replaced by the verified field names and event list; launcher steps; pinned-checksum location); RESEARCH §5.1, §5.7 (re-verify hook fields and plugin layout with date); TRD §4.1 and FR-01 (install commands as shipped); README "Planned install" stays planned until the first release and gains uninstall steps and a from-checkout path; CLAUDE.md (plugin paths now exist); `.claude/skills/specwave-hook-contract` "Wiring and timeouts" (as shipped) and `specwave-invariants` (name copies, launcher rules); ARCHITECTURE §16 ADR-029 (launcher lookup and trust) and ADR-030 (no `WorktreeCreate`).
- **Non-TRD additions (flagged):** `bin/checksums.txt` as the pinned-checksum file and `hooks/README.md` recording the hooks-reference date. Neither changes observable behaviour beyond ARCHITECTURE §10.
- **Out of scope:** the full `/specwave` skill (`add-specwave-skill`), the `specwave hook` forwarder itself (`add-hook-forwarder`; this change only wires it), release assets and signing (`add-release-pipeline`), the npm launcher (`add-npm-launcher`), the hook endpoint itself (`add-hook-ingest`).
