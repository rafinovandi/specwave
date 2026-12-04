# Proposal

## Why

The stage 5 gates of `fix-doctor-reason-line` (task 6.1, QA N7 and security round 2) left three follow-ups. The main one is older than that change: `.specwave/run/server.json` records `host`, and every CLI reader (`serve` attach and `--detach`, `stop`, `status`, `doctor`) dials whatever host it names for `GET /healthz` and prints it in the dashboard URL, with no loopback check. A record that a hand edit or an extracted archive put there (an archive keeps `0600` and the extracting user owns the file, so the private-file checks pass) can make the CLI send a request off the machine, against NFR-10 (no egress) and the loopback-only rule (SEC-01). A host name such as `127.0.0.1.nip.io` even makes a DNS query first. The other two are a display bug (`projectRelative` rewrites a sibling path such as `/Users/me/work-claude/settings.json` into `.-claude/settings.json`) and a missing verb in a README row.

## What Changes

- Every CLI reader of `server.json` dials a recorded host only when it is on this machine: a loopback IP literal (`127.0.0.0/8`, `::1`, also in IPv4-mapped form), `localhost`, the wildcard bind (`0.0.0.0`, `::`) or an empty host (both dialed on loopback, as today), and, by the user decision of 2026-12-04 (design D1, option B), an IP literal assigned to one of this machine's network interfaces (the `--unsafe-bind` LAN case that ARCHITECTURE §8 says the CLI probes still reach). The address dialed is the parsed literal (`localhost` becomes `127.0.0.1`), so no resolver runs.
- Any other host (a name such as `example.com` or `127.0.0.1.nip.io`, `10.0.0.1` or `169.254.169.254` when not this machine's, `[::ffff:10.0.0.1]`, `0x7f.1`, a zoned or link-local address) is never dialed and never printed as a URL. The record is treated as unusable:
  - `doctor`: the server health check fails with the reason `the server record cannot be used: it names a host that is not an address of this machine` and the remove fix the unusable-record rule already prints (`rm -f .specwave/run/server.json`; Windows `del`).
  - `status`: reports not running, `url` empty, prints the same cause on stderr, exits 1, as for any unusable record.
  - `serve` and `stop`: the record is stale, removed with the token file it names, and `serve` starts its own server (`stop` prints that nothing was running), without the probe retries.
- The `/healthz` probe's dialer refuses at connect time any remote address that is not on this machine, a second check behind the host rule.
- `doctor`'s hooks reason replaces the project directory only at a path boundary (the next character is a path separator or the end of the text), so a sibling such as `<project>-claude/settings.json` prints as it is, with `/` and, on Windows, `\` as separators.
- `README.md` line 110: "any other name escaped and double-quoted, cut at 160 characters" becomes "any other name is escaped and double-quoted, and cut at 160 characters with `...`", same meaning; the same row adds that a server record naming a host off this machine gets the same remove fix.

## Capabilities

### New Capabilities
- None.

### Modified Capabilities
- `server-lifecycle`: ADDED requirement "Dial a recorded server only on this machine" (serve, stop, status, doctor; no dial, no DNS query, no URL for another host; the record treated as unusable).
- `cli-diagnostics`: ADDED requirements "Doctor reports a server record that names another machine" (the failed server health check, its fixed reason, and the remove fix) and "A reason keeps a path outside the project as it is" (the sibling-path rule). Both are ADDED rather than MODIFIED so `fix-doctor-reason-line`'s ADDED requirement and `fix-doctor-remove-quoting`'s MODIFIED one stay byte-identical (design D6).

## Impact

- **Roadmap:** not part of the v0.1 waves. This proposal adds row 50 at the end of the "Post-v0.1 fixes" table of `openspec/ROADMAP.md` (capabilities `server-lifecycle` and `cli-diagnostics`, owner `specwave-go-backend`, **SEC**).
- **Owner sub-agent:** `specwave-go-backend` (stage 1: `cmd/specwave/`, `internal/doctor/`). Docs: `specwave-docs-keeper`. Stage 4 (CLI seam): `specwave-qa-engineer`. Stage 5 (high): `specwave-qa-engineer` and `specwave-security-reviewer`.
- **Depends on:**
  - `fix-doctor-reason-line` (row 49): on local branch `change/fix-doctor-reason-line`, one commit above `origin/main`, PR pending, not archived. This change is stacked on it and edits its `internal/doctor/reason.go` (`projectRelative`, `errorCause`) and `reason_test.go` (`TestHooksReasonProjectRelative`). Archive it first (design, Archive order).
  - `add-cli-diagnostics` (row 32, archived 2026-12-03, #36) and `bootstrap-go-skeleton` (row 01, archived 2026-11-28, #5), which own the capabilities amended here.
  - Runs beside `fix-forwarder-zombie-pid` (row 48, pending merge, ADR-071), which edits `liveServer`, `liveServerPatient`, `inspectServer`, `runningServer`'s comment, and `stop.go` near the lines this change touches. Stage 1 keeps its edits out of those lines (design D5) and rebases after it merges.
- **Covers:** NFR-10 (no network egress), SEC-01 (loopback only), FR-04 (idempotent start: a refused record is stale), FR-05 (doctor reason and one remediation), NFR-05 (fail open: a refused record never blocks `serve`).
- **Affected paths (ARCHITECTURE §4):** new `cmd/specwave/recordhost.go` and `cmd/specwave/recordhost_test.go` (the host rule, the connect-time check, and their seams); `cmd/specwave/serverfile.go` (`url`, `probeHealth` and its `probeCalls` counter, `probeClient` only); `cmd/specwave/diag.go` (`inspectServer`: refuse before the URL and the probe); `cmd/specwave/serve.go` (`runningServer`: no probe and no retries for a refused host); `internal/doctor/reason.go` (`projectRelative` boundary, the exported `ErrRecordHost`, and `errorCause`'s rule for it); `internal/doctor/checks.go` (the `Wiring.Project` doc comment only); `internal/doctor/reason_test.go` and `checks_test.go`; tests in `cmd/specwave/` for `serve`, `stop`, `status`, and `doctor`. `stop.go`, `status.go`, `statusdetail.go`, `internal/forward`, and `hook.go` are audited and not changed (design D4). No new dependency: `errors`, `net`, `syscall` (the dialer's `Control` signature), and `sync/atomic` (`probeCalls`) from the standard library.
- **SEC:** yes. It changes which address the CLI connects to (egress, NFR-10, SEC-01) and the text `doctor` prints for the server record. It touches no hook endpoint, hook response, auth, approval, steering, pause, redaction, export, launcher, or release signing code.
- **Docs:**
  - `docs/ARCHITECTURE.md` §8 "Limitation: loopback names only" paragraph and §15 rows "Server bound to `::1` or a LAN address" and "Stale `.specwave/run/server.json`": the CLI dials a recorded host only on this machine; any other host makes the record stale (serve, stop) or unusable (status, doctor), and a server bound with `--unsafe-bind` to a link-local address is not reached by the CLI. §15 row "Dashboard shows nothing": a reason holds the project path only as the start of another path (a sibling such as `<project>-claude/settings.json`). §11 threat table: one new row "A crafted `server.json` host makes the CLI connect off the machine", mitigated. The existing row on a tampered `server.json` and ADR-017 are not edited (`fix-forwarder-zombie-pid` edits them).
  - `docs/TRD.md` §7.1 rows `specwave status` and `specwave doctor`: one clause each that a record naming a host off this machine is reported as unusable and never contacted; the `doctor` row also gains the sibling-path exception to "no reason prints the project path".
  - `README.md` line 110 (`doctor` table): the grammar fix above, the off-machine host in the "unusable server record" wording, and the sibling-path exception to "No reason prints the project path".
  - `.claude/skills/specwave-invariants/SKILL.md` Security list: one line that CLI probes dial a recorded host only on this machine. `.claude/skills/specwave-hook-contract/SKILL.md` already says the forwarder ignores the host in the file; no change.
  - No change needed in `CLAUDE.md`, `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, or `skills/specwave/SKILL.md`; the docs-keeper sweep checks this claim.
- **ADR and user decision:** the user chose option B of design D1 on 2026-12-04: also this machine's non-link-local interface addresses, which keeps the documented `--unsafe-bind` behaviour of ARCHITECTURE §8 and §15; no name is resolved. It adds no endpoint, config key, event kind, CLI command, or flag. ADR-073 records it ("CLI probes dial only addresses of this machine"); ADR-067 to ADR-070 and ADR-072 stay unused. No TRD risk.
- **Out of scope:**
  - The `specwave hook` forwarder, which already dials `127.0.0.1` only and ignores the recorded host (ADR-066; `fix-forwarder-zombie-pid` owns the pid checks).
  - The pid liveness rules (`processAlive`, `serverProcessAlive`), owned by `fix-forwarder-zombie-pid`.
  - `serve --host` validation (`validateBind`, SEC-01) and what the server listens on: unchanged.
  - A left-hand path boundary in `projectRelative` (a project path that appears inside a longer path, such as `/mnt<project>/x`), which no adapter text produces (design Risks).
  - Other wording in README.md, TRD, or ARCHITECTURE beyond the rows named above.
