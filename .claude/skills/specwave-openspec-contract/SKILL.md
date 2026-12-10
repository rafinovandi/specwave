---
name: specwave-openspec-contract
description: How Specwave reads OpenSpec - stage signals and their priority, skill-name discovery, the CLI JSON commands and fields it may depend on, reconciliation cadence, archive detection, and version tolerance. Load when working on internal/enrich/stage, internal/enrich/openspec, change board data, or OpenSpec fixtures.
---

# OpenSpec contract

Sources: `docs/ARCHITECTURE.md` §7.1; `docs/RESEARCH.md` §2, §4.4, §5.5; `docs/TRD.md` FR-20…FR-26, FR-74.

## Only these inputs

| Command | Fields used |
|---|---|
| `openspec status --all --json` | per change artifact graph: artifact id, `status` (`done/ready/blocked`), `requires`, `missingDeps` |
| `openspec status --change <id> --json` | same, one change |
| `openspec list --json` | `changes[]`: name, `completedTasks`, `totalTasks`, `status`; `root.path`; `status[].code` (`no_openspec_root`) |
| `openspec list --archived --json` | only when `list --json` reports a `root.path` outside the session directory (a store root): names `YYYY-MM-DD-<id>`; a CLI that rejects the flag (1.11.0) leaves the change unreported |
| `openspec --version` | plain text, once per session, metadata for a notice only (ADR-047) |

The reconciler runs `status --all --json` and `list --json` each cycle (`status --change` and
`instructions apply` are recorded as fixtures but not read). Fields read: `changes[].changeName|schemaName|artifacts[].id|status|requires|missingDeps`
and `changes[].name|completedTasks|totalTasks`. No shell, 4 MiB output cap, cwd = session cwd.

Never read `proposal.md`, `tasks.md`, or any markdown. Folder layout is used only for archive
detection (`openspec/changes/archive/YYYY-MM-DD-<name>`). Parse defensively: unknown fields ignored,
missing fields degrade the view, never crash. Supported 1.11 to 2.3: floor 1.11.0 (first
with `status --all --json`), tested through the minor 2.3 (ADR-082). One table, `Policy` in
`internal/enrich/openspec/version.go`, is the only range source; the poller and `specwave doctor` read it.
Never refuse to start because of a version (FR-26) and never gate behaviour on it. Capture real CLI output
as fixtures under `testdata/openspec/<version>/cli/` (1.11.0, 1.17.0, 2.2.0, 2.3.0 recorded; `cli-fixtures.md`
lists them). Bump rule: a new minor means record fixtures, then edit the table, the `openspec.notice.*`
strings in `web/src/i18n`, and the README range together. Outside the range the session notice is
`version_below_supported` (< 1.11), `version_above_tested` (>= 2.4), or `version_unknown`; supported has none; it is carried in the session-level `change.sync` (`openspec{state,reason,version,notice}`).

## Stage signals (higher priority wins)

1. CLI reconciliation → `change.sync` (authoritative).
2. Skill invocation (`UserPromptExpansion` or `Skill` tool) → `stage.enter`.
3. Bash `openspec <verb> …`: `tool.pre` → `stage.enter`; `archive`'s successful `tool.post` → `stage.exit`.
4. A tracked change leaves `openspec list` and `changes/archive/YYYY-MM-DD-<id>` exists (directory names
   only, no file read; for a store root, the names of `openspec list --archived --json`) → `change.sync` with `archived: true`, `archive` `done`. A change forgotten after
   3 absent cycles, or archived while the server was down, is not reported (TRD R12).

A change id the detector takes from skill arguments or command text must be kebab-case and `ValidIdent`, and the redactor must not mask any part of it (`stage.Options.Secret`); the envelope `change_id` is never masked, so a flagged id means no change.

Skill names are **discovered** at `session.start` from installed skills (`<cwd>/.agents/skills`,
`<cwd>/.claude/skills` only when the payload cwd is inside the served project or home directory, `~/.agents/skills`, `~/.claude/skills`; directory names only) with a built-in fallback table. OpenSpec 2.x names look like
`openspec-explore`, `openspec-propose`, `openspec-apply-change`, `openspec-verify-change`,
`openspec-archive-change`, plus the `openspec` router (2.2). `/opsx:*` no longer exists.
Fixtures: `testdata/openspec/{1.17.0,2.2.0,2.3.0}/skills/layout.json` (names only; 2.3.0 names are unchanged from 2.2.0). `internal/enrich/stage`
maps discovered names by suffix (`-explore`, `-propose`/`-new-change`/`-ff-change`, `-apply-change`,
`-verify-change`, `-archive-change`/`-bulk-archive-change`); `-continue-change`, `-sync-specs`, `-update-change`,
`-onboard`, and the router start no stage. Bash commands: `new change` propose; `instructions <artifact>`
that artifact's stage; `validate <id>` verify; `archive` archive (exit on successful `tool.post`);
`status|list|show|view` request a reconcile only. An unknown `openspec-*` name gives one `unmapped_skill` note, never a guessed stage. Stage events carry `payload.source` `skill|bash`, `signal`, `trigger_id` (never command text); the command
comes from `payload.input.command`, so with capture off no Bash signal exists.

## Stage mapping (spec-driven)

explore skill → `explore`; `proposal` → `propose`; `specs` → `specs`; `design` → `design`;
`tasks` → `tasks`; apply skill or task counts changing → `apply`; `openspec validate` or verify skill
→ `verify`; `openspec archive` or folder moved → `archive`.

CLI status: `done` if artifact done; `blocked` if blocked or missing deps; `queued` if ready (the CLI never
says `running` for planning). `apply` is `done` when all tasks complete, `running` while
`0 < completedTasks < totalTasks`, else `queued`. Precedence (§6): inference (`stage.*`) changes a
stage only while unset, `queued` or `running`; the CLI's `done`/`blocked` win; its `queued` never
lowers `running`.

## Cadence

Reconcile immediately after any priority 2–4 signal, and every `openspec.poll_seconds` (default 5)
while the session had activity in the last 60 s. CLI timeout 3 s. Skip a cycle if the previous run
is still going. Emit `change.sync` only for a changed view (diff before emit). CLI missing or failing → pipeline hidden with a reason; crew and messages still work (FR-25): reasons `cli_missing`, `no_openspec_root`, `no_cwd`, `timeout`, `exit_error`, `bad_json`,
`output_too_large`, `internal_error`.

The CLI runs only in the served project directory: a hook payload `cwd` never chooses where a program
runs (it needs no token, and the CLI reads files in its working directory). Each run sets
`OPENSPEC_TELEMETRY=0`, `DO_NOT_TRACK=1`, `OPENSPEC_NO_UPDATE_CHECK=1`, and the timeout kills the
whole process group. New pollers start at a bounded rate. A `change.sync` the pipeline dropped is sent
again on the next cycle (`Sink` returns false). CLI change names the redactor would mask are skipped
like invalid ones. The CLI-reported archive root is used only when it is the cwd or an ancestor, never
a UNC or `//` path.
