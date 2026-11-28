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
| `openspec list --json` | `changes[]`: name, `completedTasks`, `totalTasks`, `status`; `root` |

Never read `proposal.md`, `tasks.md`, or any markdown. Folder layout is used only for archive
detection (`openspec/changes/archive/YYYY-MM-DD-<name>`). Parse defensively: unknown fields ignored,
missing fields degrade the view, never crash. Supported `>=1.11` through 2.x; tested against 1.17.x
and 2.2.x. Never refuse to start because of a version (FR-26). Capture real CLI output as fixtures
under `testdata/openspec/<version>/`.

## Stage signals (higher priority wins)

1. CLI reconciliation → `change.sync` (authoritative).
2. Skill invocation (`UserPromptExpansion` or `Skill` tool) → `stage.enter`.
3. Bash `openspec <verb> …` in `PostToolUse` → `stage.enter/exit`.
4. Change folder appears under `changes/archive/` → `stage.exit archive (done)`.

Skill names are **discovered** at `session.start` from installed skills (`.agents/skills`,
`~/.agents/skills`, `~/.claude/skills`) with a built-in fallback table. OpenSpec 2.x names look like
`openspec-explore`, `openspec-propose`, `openspec-apply-change`, `openspec-verify-change`,
`openspec-archive-change`, plus the `openspec` router (2.2). `/opsx:*` no longer exists.

## Stage mapping (spec-driven)

explore skill → `explore`; `proposal` → `propose`; `specs` → `specs`; `design` → `design`;
`tasks` → `tasks`; apply skill or task counts changing → `apply`; `openspec validate` or verify skill
→ `verify`; `openspec archive` or folder moved → `archive`.

Status: `done` if artifact done; `running` if active stage; `blocked` if missing deps; else `queued`.
`apply` is `running` while `0 < completedTasks < totalTasks`.

## Cadence

Reconcile immediately after any priority 2–4 signal, and every `openspec.poll_seconds` (default 5)
while the session had activity in the last 60 s. CLI timeout 3 s. Skip a cycle if the previous run
is still going. CLI missing or failing → pipeline hidden with a reason; crew and messages still work (FR-25).
