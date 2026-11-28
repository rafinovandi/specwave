# Proposal

## Why

Hold windows, steering, polling, capture, and redaction are all configurable (TRD §7.3). Without one loader every package would read flags or files its own way and precedence would drift. Loading must land before the features that read the keys.

## What Changes

- A typed configuration with every key and default from TRD §7.3: `port`, `open_browser`, `approval.hold_seconds`, `interaction.steer`, `interaction.pause_max_seconds`, `openspec.poll_seconds`, `store.dir`, `store.capture_content`, `store.keep`, `export.redact`, `ui.language`.
- Precedence: flags > environment (`SPECWAVE_*`) > `./.specwave/config.yaml` > `~/.config/specwave/config.yaml` > defaults.
- Validation with clear errors; unknown keys warn but never stop the server.
- `approval.hold_seconds` above 140 s is rejected at start (margin below the 150 s PermissionRequest hook timeout).

## Capabilities

### New Capabilities
- `configuration`: the set of user-tunable settings, their defaults, their sources, and how conflicts between sources resolve.

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-go-backend`; licence check in `make lint` with `specwave-release-engineer`
- **Depends on:** `bootstrap-go-skeleton` (not yet archived)
- **SEC:** no
- **Covers:** TRD §7.3, TRD §8 retention (`store.keep`), ARCHITECTURE §7.4 hold-window rule
- **Affected paths:** `internal/config/` (new package), `cmd/specwave/` flag wiring
- **Dependencies:** a YAML parser is required. Must be MIT/BSD/Apache-2.0/ISC and pure Go (see design).
- **Docs:** TRD §7.3 (add the `SPECWAVE_*` environment names and confirm `store.keep` is listed; today it appears only in TRD §8); ARCHITECTURE §7.4 (hold-window rule cites the config check); new `docs/CONFIG.md` linked from README; CLAUDE.md (docs list gains `docs/CONFIG.md`); `.claude/skills/specwave-invariants` (licence check now enforced in lint).
- **Non-TRD additions (flagged):** the `SPECWAVE_*` environment naming scheme, the new `docs/CONFIG.md` document, and the `go.yaml.in/yaml/v3` dependency (MIT/Apache-2.0, pure Go). Hold window rule: Decided by the user 2026-11-28: values above 140 s are rejected at start; no clamp. This change owns the validation; `add-approval-broker` relies on it. ADR row in ARCHITECTURE §16: ADR-024 "Reject approval hold above 140 s" (renumbered from ADR-019 at the rebase onto main, where ADR-019 to ADR-023 belong to other changes).
- **Out of scope:** reading the keys in feature code (each feature change), `specwave doctor` showing sources (`add-cli-diagnostics`), hot reload.
