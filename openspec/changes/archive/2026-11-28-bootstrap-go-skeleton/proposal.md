# Proposal

## Why

No code exists yet. Every later change needs a buildable Go module, a `specwave` binary with a stable command surface, and a server that starts once per project on loopback. M0 (TRD §12) needs this skeleton before ingest, UI, or plugin work can begin.

## What Changes

- Go 1.23 module, `cmd/specwave/main.go`, the empty package layout of ARCHITECTURE §4, a `Makefile` (`build`, `test`, `lint`), and a CI workflow running lint + unit tests.
- A single name constant for binary, package, and directory names (TRD R6) so the working name can change before the first npm publish.
- `specwave version`: version, commit, build date injected through `-ldflags`.
- `specwave serve [--port 4777] [--host 127.0.0.1] [--detach] [--quiet] [--unsafe-bind]`: binds `127.0.0.1` only (`--host` with another IP needs `--unsafe-bind`; `--port 0` picks a free port), writes `.specwave/run/server.json`, attaches to an already-running instance instead of starting a second one, names the owning process when the port is taken.
- `specwave stop`: stops this project's server.
- `GET /healthz`: `{"ok":true,"version":…,"pid":…}` without a token.
- `.specwave/` created with `0700` dirs and `0600` files, and added to `.git/info/exclude` (never `.gitignore`).
- A lint check enforcing the dependency rule (no import of `internal/adapter/...` outside `internal/api`).

## Capabilities

### New Capabilities
- `server-lifecycle`: how the specwave server process starts, attaches, reports liveness, and stops for one project.

### Modified Capabilities
<!-- none -->

## Impact

- **Owner sub-agent:** `specwave-go-backend`; CI workflow with `specwave-release-engineer`
- **Depends on:** — (first change)
- **SEC:** no (not SEC-marked in ROADMAP; SEC-01 bind and SEC-05 modes are covered by specs and checked at the gate)
- **Covers:** FR-04, SEC-01, SEC-05, NFR-03, NFR-04, TRD §7.1 (`serve`, `stop`, `version`), TRD §8 git hygiene, ARCHITECTURE §8 `/healthz`, §9 `run/`
- **Affected paths:** `go.mod`, `cmd/specwave/`, `internal/` (empty packages per ARCHITECTURE §4), `internal/api/` (healthz only), `Makefile`, `.github/workflows/ci.yml`
- **Dependencies:** Go standard library only; `CGO_ENABLED=0`.
- **Docs:** ARCHITECTURE §4 (adds `internal/brand` and `internal/archtest`, not in the current layout), ARCHITECTURE §14 (Makefile targets now real); TRD §7.1 (`serve`, `stop`, `version` flags as shipped); README "Development" section (new); CLAUDE.md "Commands" (build commands become available; drop the "not yet available" note); `.claude/skills/specwave-invariants` (name constant lives in `internal/brand`).
- **Non-TRD additions (flagged):** packages `internal/brand` and `internal/archtest`, the `--quiet` flag (taken from ARCHITECTURE §10 hooks.json, not TRD §7.1), and the `--host` flag (the address `--unsafe-bind` applies to; SEC-01 named the flag but no way to choose the address). Both flags are now in TRD §7.1. None changes externally observable behaviour beyond TRD. TRD §7.1 `--open` is not implemented here; it is left to `add-specwave-skill` (FR-91).
- **Out of scope:** config loading (`add-config-loading`), token and Host/Origin guard (`add-api-auth-guard`), embedded UI (`add-web-ui-shell`), release packaging (`add-release-pipeline`), `status`/`doctor` (`add-cli-diagnostics`).
