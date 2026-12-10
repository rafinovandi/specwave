# Design

## Context

See proposal.md for why. Current state, from the code and a probe of the real 2.3.0 CLI on 2026-12-10 (scratch project, isolated `HOME`, `OPENSPEC_TELEMETRY=0`; raw output kept in the session scratchpad `os23-probe/out/` for the apply phase):

- **Fields Specwave reads are unchanged in 2.3.0.** `list --json` (`changes[].name|completedTasks|totalTasks|lastModified|status`, `root{path,source}`), `status --all --json` and `status --change <id> --json` (`changeName`, `schemaName`, `artifacts[]`, `isComplete`, `applyRequires`, `nextSteps`, `planningHome`, `actionContext`, `root`) compare equal to the 2.2.0 fixtures after the project root is rewritten to `/work/demo`. Differences: `lastModified`, the missing-change message sentence ("Available changes: ..." instead of "No changes exist."), and `instructions apply` task descriptions and line numbers (an artifact of the probe's own `tasks.md`, not a schema change). `list --json` outside a project (`root: null`, `status[].code` `no_openspec_root`, exit 1) is byte-equal to the 2.2.0 fixture.
- **New in 2.3.0 (release notes 2026-12-02)**: lifecycle actions (`openspec lifecycle actions --json` returns `{root, hooks: []}`); a `version --json` command (`{schemaVersion:1, version, install{location, packageManager, scope}}`); `context --json`, `doctor --json`, `store list|setup --json`, `--store <id>` on `list`/`status`/`show`/`validate`. The stores, `context` and `doctor` commands are present in the probe's help but their first release is not established (not in the 2.0 to 2.3 notes read); recorded here as probed on 2.3.0 only. `--archived`/`--all` on `list` set `archived: true` on entries named `YYYY-MM-DD-<id>`.
- **Stores.** With `store: team` in `openspec/config.yaml` (or `--store team`) `list --json` and `status --all --json` return the store's changes and `root: {path: <store folder, outside the project>, source: "declared"|"store", store_id: "team"}`. The poller already works with this (it reads `changes[]` only). `safeRoot` in `archive.go` returns the session directory when the reported root is outside it, so archive detection then lists `<cwd>/openspec/changes/archive`, which is not where the store archives.
- **Skills.** `openspec init --tools claude` in 2.3.0 installs globally by default (`~/.agents/skills/`, with `~/.claude/skills/` links): `openspec`, `openspec-apply-change`, `openspec-archive-change`, `openspec-explore`, `openspec-propose`, `openspec-sync-specs`, `openspec-update-change` for the default profile. Names equal the 2.2.0 `layout.json`; stage-detection discovery already reads `~/.agents/skills` and `~/.claude/skills`. No stage-detection change.
- **Range today.** `version.go`: `MinSupportedMajor/Minor = 1, 11`, `TestedMaxMajor/Minor = 2, 2`. `internal/doctor/checks.go`: `OpenSpecMin = {1,11,0}`, `openSpecMaxMajor = 2` (a different upper bound). Strings: `web/src/i18n/{en,id}.json` `openspec.notice.*`. Release facts (GitHub releases API, 2026-12-10): `status --all` first shipped in 1.11.0 (2026-08-26); 2.0.0 (2026-11-11) removed `/opsx:*` commands and moved skills to `.agents/skills`; 2.1.0 (2026-11-17) added global skills; 2.2.0 (2026-11-24) added the `openspec` router skill; 2.3.0 (2026-12-02) added lifecycle actions.
- Constraints: `enrich` may import `event` only (`internal/archtest`), so the table lives in `internal/enrich/openspec` and `internal/doctor` (not in `EventOnly`) imports it. ADR-009/ADR-047: CLI JSON only, version is metadata. Fail open (NFR-05). Fixtures only in CI, no `openspec` binary needed.

## Goals / Non-Goals

**Goals:**

- One table answers "which OpenSpec versions does Specwave support": floor, tested-through minor, recorded fixture versions, `Classify`.
- 2.3.0 gets no notice and has a recorded fixture set; the poller and `doctor` agree on every version string.
- A change archived in a registered store is marked archived, through the CLI, without reading outside the project.

**Non-Goals:**

- No version-gated behaviour: no feature is enabled or disabled because of a number (capability is detected from what the CLI prints or accepts).
- No new event kind, `change.sync` field, config key, endpoint or CLI flag of Specwave's own.
- No UI for stores, lifecycle actions, `context`, `doctor` or `validate` (out of scope in the proposal).

## Decisions

**D1. The table is Go code in `internal/enrich/openspec/version.go`, exported, and `doctor` imports it.** `Policy{Floor Version, TestedThrough MajorMinor, Latest string, Recorded []string}` with `Classify(out string) (version string, band Band)` and `Band` mapping to the existing notice words (`NoticeBelow`, `NoticeNone`, `NoticeAboveTested`, `NoticeUnparseable`). `doctor` keeps its own `FindVersion` text parsing (it prints the probe output) but takes bounds and the band from `Classify`. Rejected: a new leaf package `internal/openspecver` (breaks the `EventOnly` rule for `enrich`), a JSON file embedded in the binary (a second parser for four numbers), duplicating constants with a test that compares them (the state today, kept in sync by memory).

**D2. Floor 1.11.0, tested-through minor 2.3.** Evidence for 1.11.0: `openspec status --all --json` first shipped in 1.11.0 (release notes 2026-08-26, **verified** 2026-12-10), the reconciler runs it every cycle, and a 1.11.0 fixture set exists and passes. 1.17.0 and 2.x give no new reason to raise it; a floor of 2.0 would drop the 1.x line that 1.17.0 fixtures prove works and that users still run. The upper bound is a minor, not a major: the table's own "tested through 2.3" line is what a user can check, and 2.4.0 warns until the table is bumped with a new fixture set (the "re-record on a new minor" rule of R12 becomes a one-line, one-fixture change). Rejected: "any 2.x" (the old doctor rule: it hid that 2.3 was untested), tested-through at patch level (every patch would warn).

**D3. Four bands, no gating, notices unchanged on the wire.** Below the floor still polls; the notice says stages may be missing; if the CLI lacks `status --all` the existing `exit_error` reason appears. The wire contract (`openspec{state,reason,version,notice}`, the four notice words) is untouched, so the projector, reducer, goldens and `change.sync` stay as they are and the risk stays moderate. A "supported but older than latest" band was considered and rejected for the dashboard (it would nag every 1.x and 2.0 to 2.2 user for no behavioural reason); `doctor`'s passing line states the tested version instead, which is where "the latest is supported better" is said.

**D4. Notice strings carry the range as text; a test ties them to the table.** `openspec.notice.version_below_supported` and `_above_tested` (EN, ID) name "1.11 to 2.3" (and the `{version}` placeholder they already have). A Go test reads `web/src/i18n/en.json` and `id.json` and fails when the range in them differs from `Policy`, so bumping the table forces the strings (and README) to follow. Rejected: sending the range in `change.sync` (changes the payload, the schema docs and the goldens for text that changes about twice a year).

**D5. Store roots: archived names from the CLI, only when the root is outside the session directory.** `safeRoot` gains a second result: `outside bool` (an absolute, non-UNC path that is not `cwd` or an ancestor). When `outside` is true the poller does not call `ListDirs`; it runs `openspec list --archived --json` through the existing bounded runner (same cwd, 3 s timeout, 4 MiB cap, same environment, same process-group kill) and takes `changes[].name` where `archived` is true, through `ArchivedIDs`, so the id rules (kebab-case, `ValidIdent`, redactor check) are shared. A non-zero exit (a CLI that has no `--archived`) is an empty set, `ok` true, exactly like a failed directory listing today. Inside the project the directory read is unchanged (it also works on a CLI without the flag, and keeps R12's behaviour). Rejected: reading the store directory directly (the CLI's root can be any path, reading it is the arbitrary-read the rule prevents), running `list --all --json` every cycle (a second call on every poll; the archived list is needed only on the cycle where a change vanished), always using the CLI (breaks 1.11.0, whose `list` flags were not probed; the floor stays proven by fixtures).

**D6. Fixtures and tests.** `testdata/openspec/2.3.0/cli/` holds the files named in `cli-fixtures.md` recorded by the same recipe (`init --tools none`, four changes, `archive add-legacy --yes --skip-specs`, isolated `HOME`, root rewritten to `/work/demo`) plus `list-archived.json` and `list-store.json` (a `declared` root with `store_id`); `2.3.0/skills/layout.json` records names only for the default global install and a `--scope project` install. The decode, reconcile and version tests become one table over `{1.11.0, 1.17.0, 2.2.0, 2.3.0}`; a test asserts each `Recorded` version has a directory, each directory is in `Recorded`, the floor and the tested-through minor each have a recorded fixture, and `ParseVersion` over every `version.txt` returns band supported. No `openspec` binary runs in CI.

**D7. ADR-082.** "One OpenSpec version policy; capability over version": amends ADR-047 (range single-sourced, four bands, doctor and poller share it, no gating) and notes the `--archived` list as CLI output under ADR-009. It needs the user's confirmation of D2 and D5 (listed in the proposal); it is not a new constraint, so it does not need ADR-009's replacement.

## Flows

### HLD

The parts the change touches, new or changed marked `NEW`/`CHANGED`; Claude Code and the hook path are untouched (Decision D1 to D5).

```mermaid
flowchart LR
  CC[Claude Code hooks] --> AD[adapter claudecode]
  AD --> PIPE[pipeline per session]
  PIPE --> STAGE[enrich/stage<br/>skill discovery - unchanged]
  PIPE --> POLL["enrich/openspec poller<br/>CHANGED"]
  POLL -->|"openspec --version, list, status --all, list --archived NEW"| CLI[OpenSpec CLI 1.11 to 2.3]
  POLL --> TABLE["version policy table NEW<br/>floor 1.11.0, tested 2.3"]
  DOC["specwave doctor CHANGED"] --> TABLE
  DOC -->|openspec --version| CLI
  POLL -->|change.sync with openspec notice| STORE[(events.jsonl)]
  STORE --> PROJ[projector - unchanged]
  PROJ --> HUB[SSE hub]
  HUB --> UI["browser OpenSpecNotice<br/>CHANGED strings en/id"]
  FIX[("testdata/openspec 2.3.0 NEW")] -.tests.-> POLL
  FIX -.tests.-> TABLE
```

### LLD

Version classification, shared by the poller (once per session) and `doctor` (D1, D2, D3).

```mermaid
flowchart TD
  A["openspec --version output"] --> B{"first line matches<br/>v?MAJOR.MINOR[.PATCH]"}
  B -- no --> U["band unreadable<br/>notice version_unknown, version empty"]
  B -- yes --> C{"below 1.11 ?"}
  C -- yes --> L["band below floor<br/>notice version_below_supported<br/>doctor warn + npm install fix"]
  C -- no --> D{"above 2.3 minor ?<br/>2.4+ or major 3+"}
  D -- yes --> H["band above tested<br/>notice version_above_tested<br/>doctor warn"]
  D -- no --> S["band supported<br/>no notice<br/>doctor pass: range 1.11 to 2.3, tested 2.3.0"]
  L --> P["polling still attempted"]
  H --> P
  S --> P
  U --> P
```

Archive detection with a store root (D5). The directory read of the project stays as it is; the new branch is the `outside` one.

```mermaid
sequenceDiagram
  participant Poll as poller (per session)
  participant CLI as openspec CLI
  participant FS as project archive dir
  Poll->>CLI: list --json (cwd = session dir)
  CLI-->>Poll: changes[] + root{path, source, store_id}
  Note over Poll: tracked change add-auth is gone
  Poll->>Poll: safeRoot(root.path, cwd) -> root, outside?
  alt root is cwd or an ancestor
    Poll->>FS: ListDirs(root/openspec/changes/archive) names only
    FS-->>Poll: 2026-12-10-add-auth
  else root outside the session dir (store)
    Poll->>CLI: list --archived --json (3 s, 4 MiB cap)
    alt CLI answers
      CLI-->>Poll: changes[] with archived true, names YYYY-MM-DD-id
    else flag unknown or error
      CLI-->>Poll: exit 1
      Note over Poll: empty set, ok true, change left unreported (R12)
    end
  end
  Poll->>Poll: ArchivedIDs(names) -> archived? -> change.sync archived true, archive done
```

### User flow

What an engineer sees after upgrading OpenSpec (decisions D2, D3).

```mermaid
flowchart TD
  T["Engineer upgrades OpenSpec to 2.3.0"] --> O["Opens the dashboard or runs specwave doctor"]
  O --> Q{"OpenSpec version"}
  Q -- "1.11 to 2.3.x" --> OK["No notice; stage pipeline and change board as the CLI reports;<br/>doctor line: supported 1.11 to 2.3, tested 2.3.0"]
  Q -- "2.4 or newer" --> N1["Notice: newer than tested, range named; stages still shown;<br/>doctor warns, exit 0"]
  Q -- "below 1.11" --> N2["Notice: older than supported, range named; pipeline may be empty;<br/>doctor warns with the npm install fix"]
  Q -- "unreadable" --> N3["Notice: could not read the version; stages still shown"]
  N1 --> R["Reads README Compatibility, or files an issue"]
  N2 --> U2["Runs npm install -g @fission-ai/openspec@latest"]
```

### System flow

Per session, in order, with the changed steps marked (D1, D3, D5).

```mermaid
flowchart TD
  S1["SessionStart hook -> POST /v1/hooks/claude-code -> 200"] --> S2["pipeline starts session goroutine and OpenSpec poller"]
  S2 --> S3["poller: openspec --version once"]
  S3 --> S4["Classify -> band -> notice (CHANGED: one table)"]
  S4 --> S5["poller: list --json and status --all --json every poll_seconds"]
  S5 --> S6{"tracked change vanished?"}
  S6 -- no --> S9
  S6 -- yes --> S7{"root outside session dir? (NEW)"}
  S7 -- no --> S8a["list archive dir names"]
  S7 -- yes --> S8b["list --archived --json (NEW)"]
  S8a --> S9["emit change.sync only when the view changed"]
  S8b --> S9
  S9 --> S10["redact -> append events.jsonl -> projector -> SSE hub"]
  S10 --> S11["browser reducer: openspec{state,reason,version,notice} -> OpenSpecNotice with en/id string"]
```

### Data stores

What each store holds for this change (D4, D6).

```mermaid
flowchart LR
  subgraph build [Build and test time]
    FX[("testdata/openspec/<version>/cli, skills")] --> TST["Go table tests"]
    TBL[("version.go policy table")] --> TST
    I18N[("web/src/i18n en.json, id.json")] --> TST
  end
  subgraph run [Run time]
    VER["openspec --version, list, status, list --archived output"] --> POLL2["poller memory: version, notice, views"]
    CFG[("openspec/config.yaml in project, store pointer - read by the CLI only")] -.-> VER
    POLL2 --> LOG[("events.jsonl change.sync")]
    LOG --> PROJ2["in-memory projection"]
    PROJ2 --> BR["browser store -> notice text from i18n"]
    TBL --> POLL2
    TBL --> DOC2["doctor output (stdout, nothing stored)"]
  end
```

Rendered with `npx -y @mermaid-js/mermaid-cli`; see tasks 1.2.

## Risks / Trade-offs

- [The table lags a new OpenSpec minor and shows a notice to users on it] → the notice is non-blocking and says "best effort"; bumping is one line plus one fixture set, documented in the openspec-contract skill and the Compatibility section; the supported-range string test fails loudly when the table moves and the strings do not.
- [`list --archived --json` may not exist on 1.11 to 1.17] → treated as a CLI error, empty set, change unreported (no regression: today a store change is never reported); only taken when the root is outside the project, and probed only on 2.3.0 here, so the task records the 1.11.0 and 1.17.0 behaviour if those binaries are available (otherwise reported, not verified).
- [A store root is a path outside the project] → never opened as a directory by Specwave; only CLI output is read, under the existing 4 MiB cap, the id rules, and the redactor check.
- [Notice strings hard-code a range that the table moves] → D4 test; README and strings share the wording.
- [Stores first appeared in a version between the floor and 2.3.0] → irrelevant to the policy (no gating); the fixtures and tests only claim what was recorded.

## Migration Plan

Additive. No event schema, config key, endpoint or stored data changes; existing `events.jsonl` replay unchanged (`openspec.notice` words are the same). Rollback is a revert; a session that was recorded with `version_above_tested` for 2.3.0 replays as recorded. The export and replay paths carry the notice as data.

## Open Questions

- Whether to also re-record the 1.11.0 and 1.17.0 fixtures with `list --archived --json` for the record: deferrable (needs the old binaries via `npx @fission-ai/openspec@<version>`; tasks note it as optional, and the claim stays **[reported]** if skipped).

## Accepted defaults (2026-12-10, user)

The user answered "61 pakai default semua, lanjutkan" on 2026-12-10, accepting the three decisions the proposal flagged:

1. The floor stays **1.11.0** (first release with `openspec status --all --json`).
2. "Tested through" moves to the minor **2.3**; 2.4.0 warns until the table is bumped with a recorded fixture set.
3. Archive detection for a store root (a CLI `root.path` outside the session directory) asks the CLI with `openspec list --archived --json` instead of reading a directory.

Recorded while applying (stage 1, 2026-12-10): a failing archived list (a CLI that rejects `--archived`, bad JSON, an oversized answer, a non-zero exit) is an empty set and the pipeline stays `available`, never the `output_too_large` or `exit_error` reason of the polling commands; a timeout is not counted as "change missing" and the next cycle asks again. Recordings of the older CLIs showed stores are printed by 1.11.0 as well as 1.17.0 and 2.3.0 (`root.source` `declared`, `store_id`), and `list --archived` exists from 1.17.0 (1.11.0 exits 1 with `unknown option '--archived'`), so the "an older CLI leaves a store change unreported" path is real for 1.11.0 and was recorded (`testdata/openspec/1.11.0/cli/list-archived.err.txt`).
