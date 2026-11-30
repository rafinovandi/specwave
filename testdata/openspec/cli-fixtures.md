# OpenSpec CLI fixtures

Real output of the OpenSpec CLI, recorded on 2026-11-30 for `add-openspec-reconciler`. The poller's tests
(`internal/enrich/openspec`) read them through a fake command runner; none runs an `openspec` binary.

| Directory | CLI version | Installed from |
|---|---|---|
| `1.11.0/cli/` | 1.11.0 (first version with `status --all --json`) | `@fission-ai/openspec@1.11.0` |
| `1.17.0/cli/` | 1.17.0 (latest 1.17.x) | `@fission-ai/openspec@1.17.0` |
| `2.2.0/cli/` | 2.2.0 | the user's installed `openspec` |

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

Contract drift found: none between 1.11.0, 1.17.0 and 2.2.0 for the files above (`status-all.json` compares equal across the
three once `nextSteps` is ignored; `list.json` differs only in `lastModified`).
