# OpenSpec CLI fixtures

Real output of the OpenSpec CLI, recorded on 2026-11-30 for `add-openspec-reconciler` (1.11.0, 1.17.0, 2.2.0) and on
2026-12-10 for `support-openspec-2-3` (2.3.0, plus the store and archived-list files of 1.11.0 and 1.17.0 listed below).
The poller's tests (`internal/enrich/openspec`) read them through a fake command runner; none runs an `openspec`
binary. The list of recorded versions is `Policy.Recorded` in `internal/enrich/openspec/version.go`, and
`TestRecordedFixturesInRange_FR26` keeps it equal to the directories here.

| Directory | CLI version | Installed from |
|---|---|---|
| `1.11.0/cli/` | 1.11.0 (first version with `status --all --json`) | `@fission-ai/openspec@1.11.0` |
| `1.17.0/cli/` | 1.17.0 (latest 1.17.x) | `@fission-ai/openspec@1.17.0` |
| `2.2.0/cli/` | 2.2.0 | the user's installed `openspec` |
| `2.3.0/cli/` | 2.3.0 (released 2026-12-02) | the user's installed `openspec`, recorded 2026-12-10 |

Each directory was recorded from a throwaway project built by the same steps (`openspec init --tools none`,
four `openspec new change` changes, hand-written artifacts, `openspec archive add-legacy --yes --skip-specs`),
run with an isolated `HOME` and `OPENSPEC_TELEMETRY=0`. The project root is rewritten to `/work/demo`;
nothing else is edited. `lastModified` values are as recorded.

| File | Command |
|---|---|
| `version.txt` | `openspec --version` (plain text) |
| `list.json` | `openspec list --json` (3 active changes: `add-auth` 3 of 8 tasks, `add-billing` and `add-search` with none) |
| `status-all.json` | `openspec status --all --json` (`add-auth` all planning artifacts done, `add-billing` tasks blocked, `add-search` design ready) |
| `status-change-<id>.json` | `openspec status --change <id> --json` |
| `status-change-missing.json` | the same for a change that does not exist (exit 1, `status[].code` `change_error`) |
| `instructions-apply-add-auth.json` | `openspec instructions apply --change add-auth --json` (recorded for reference; the reconciler does not read it) |
| `list-empty.json`, `status-all-empty.json` | an initialised project with no changes |
| `list-no-root.json` | `list --json` outside any project: exit 1, `root` null, `status[].code` `no_openspec_root` |
| `status-all-no-root.json` | `status --all --json` outside any project: exit 0, no changes, `root.source` `implicit` |
| `archive-dir.txt` | `ls openspec/changes/archive` after archiving `add-legacy` (`YYYY-MM-DD-<id>`) |

Added for `support-openspec-2-3` (recorded 2026-12-10; the store is `openspec store setup team --path <scratch>` with a change
`store-chg` and an archived `store-old`, and the project's `openspec/config.yaml` holds `store: team`; the store path is
rewritten to `/work/store-team`, the project to `/work/demo`):

| File | Command | Versions |
|---|---|---|
| `list-archived.json` | `openspec list --archived --json` (entries `YYYY-MM-DD-<id>` with `archived: true`) | 1.17.0, 2.3.0 |
| `list-archived.err.txt` | the stderr of the same command on 1.11.0: `error: unknown option '--archived'`, exit 1 | 1.11.0 |
| `list-store.json` | `openspec list --json` in the store-declaring project: `root{path, source: "declared", store_id: "team"}` | 1.11.0, 1.17.0, 2.3.0 |
| `list-store-archived.json` | `openspec list --archived --json` in the same project (the store's archive) | 2.3.0 |
| `status-all-store.json` | `openspec status --all --json` in the same project (the same `root`) | 2.3.0 |

`2.3.0/skills/layout.json` records directory names only (no `SKILL.md` read): the project-scope install
(`init --tools claude --scope project`) and the 2.3.0 default, a global install under `~/.agents/skills` with
`~/.claude/skills` symlinks and nothing in the project.

Contract drift found: none between 1.11.0, 1.17.0, 2.2.0 and 2.3.0 for the files above (`status-all.json` compares equal across the
four once `nextSteps` is ignored; `list.json` differs only in `lastModified`). Between 2.2.0 and 2.3.0, with `lastModified` removed, every
file compares equal (`jq -S`) except `version.txt`, `archive-dir.txt` (the archive date), the `status-change-missing.json` message sentence
("Available changes: ..." instead of "No changes exist."), and the `description` and `line` fields of `instructions-apply-add-auth.json`
(the recording project's own `tasks.md`). Facts the 2026-12-10 recording settled: stores (`root.source` `declared`, `root.store_id`) are
printed by 1.11.0, 1.17.0 and 2.3.0 alike, `list --archived` exists in 1.17.0 and 2.3.0 and is rejected by 1.11.0 (exit 1), and `list --all`
is rejected by 1.11.0 as well. The first release with `--archived` was not bisected (between 1.11.0 and 1.17.0).
