# Proposal

## Why

HTTP hooks cannot interpolate the port into `url` (TRD R1, RESEARCH §5.8), so the plugin pins port 4777. Users who must run on another port, or whose admin restricts HTTP hook targets with `allowedHttpHookUrls`, need a fallback that reaches the server without editing every hook URL.

## What Changes

- Add `specwave hook [--harness claude-code]`: reads one hook payload on stdin, finds the running server's port in `.specwave/run/server.json`, POSTs the payload to `/v1/hooks/{harness}`, and prints the server's response body to stdout unchanged.
- Fail open in every error path: no server, unreadable runtime file, timeout, or non-JSON response all print nothing and exit 0.
- Document a command-hook variant of `hooks/hooks.json` that uses the forwarder.

## Capabilities

### New Capabilities
- `hook-forwarder`: the stdin-to-HTTP hook forwarding command and its fail-open contract.

### Modified Capabilities
- None.

## Impact

- **Owner sub-agent:** `specwave-harness-adapter`
- **Depends on:** `add-hook-ingest` (not yet archived)
- **Covers:** TRD §7.1 `specwave hook`, R1 fallback, ARCHITECTURE §10 port strategy, FR-06, NFR-05
- **Affected paths:** `cmd/specwave/` (`hook` subcommand), new `internal/forward/`, `hooks/hooks.command.json` (alternate wiring), docs for custom ports
- **Dependencies:** none new.
- **SEC:** yes. It carries every hook response, including approval decisions and steering, between the harness and the server; reviewed by `specwave-security-reviewer` before archive.
- **Docs:** TRD §7.1 (`specwave hook`), TRD §13 R1 (fallback now exists), ARCHITECTURE §10 (port strategy, `hooks/hooks.command.json`), README custom-port section, `.claude/skills/specwave-hook-contract` (forwarder timeouts).
- **Out of scope:** changing the default HTTP hook wiring (`add-claude-code-plugin`), a configurable default port (ADR-007 stays), retries or buffering while the server is down.
