# Hook fixtures

Recorded hook payloads, one directory per harness and version, and the expected CrewEvents for
each (ARCHITECTURE.md §13, TRD §11 "Normalizers").

```text
testdata/hooks/
└── claude-code/
    ├── 2.1.334/                         # partial: worktree sub-agent cwd, worktree hook inputs (add-worktree-labels)
    ├── 2.1.333/                         # partial: shapes 2.1.332 has no fixture for (README.md lists them)
    └── 2.1.332/
        ├── <event>[-<variant>].json         # one recorded payload, anonymised
        ├── golden/<same name>.golden.json   # expected events, capture on and off
        └── golden/responses/<event>.<decision>.json   # expected hook response bodies, byte for byte
```

Who reads them:

- `internal/adapter/claudecode` golden tests normalize every `*.json` in every version directory
  with `store.capture_content` on and off and compare the result, as parsed JSON, to
  `golden/<name>.golden.json`. `TestFixturesCoverFR10` requires one fixture per FR-10 event in
  `2.1.332/` (the full set), requires every fixture of another (partial) version directory to be
  listed in its `README.md`, and checks anonymisation; `TestGoldenFilesHaveFixtures` fails on a golden whose fixture is gone.
- `internal/adapter/claudecode` forwarder tests and `cmd/specwave` hook tests read
  `claude-code/2.1.332/*.json`.

Goldens sit in `golden/`, not beside the fixture, so the `*.json` globs above never read them.
`golden/responses/` holds the `PermissionRequest` decision bodies the adapter renders for a human
allow, deny, and deny with a message (`TestDecisionGolden`, add-approval-broker; same `-update`).

## Recording a payload

Record from a real Claude Code session. Never write or edit a payload by hand beyond the
anonymisation below.

1. In a scratch project outside this repository, load a throwaway plugin with
   `claude --plugin-dir <dir> --setting-sources project --strict-mcp-config` (user settings and
   MCP servers excluded). Its `hooks/hooks.json` registers a command hook per event that appends
   stdin to a log file, for example `cat >> "$LOG"`.
2. Drive the event with a cheap model (Haiku). `claude -p` covers most events; `Notification`
   fires only in an interactive session.
3. Note the version from `claude --version`; the payload does not carry it. The directory name is
   that version.
4. Copy each payload to `claude-code/<version>/<event>[-<variant>].json`, named after the hook
   event in kebab case (`pre-tool-use-agent-background.json`), pretty-printed.

## Anonymising

Before committing, rewrite in every fixture:

- **Session ids** to `00000000-0000-4000-8000-0000000000NN`, numbered by recording session
  (2.1.332 uses `…0001` to `…0011`; `…0008` to `…0011` are the `workflow-*` recordings, see
  `claude-code/2.1.332/README.md`; 2.1.333 uses `…0012`, see `claude-code/2.1.333/README.md`; 2.1.334 uses `…0013` to `…0015`, see `claude-code/2.1.334/README.md`). Use the same replacement inside `transcript_path`,
  `agent_transcript_path`, and `scratchpad_dir`.
- **Paths** to `/workspace`: `cwd` becomes `/workspace/project`, transcripts
  `/workspace/.claude/projects/-workspace-project/<session>.jsonl`, the scratchpad
  `/tmp/claude/-workspace-project/<session>/scratchpad`. No `/Users/`, `/home/`, `/private/var/`,
  or `/private/tmp/` may remain.
- **Secrets and personal text**: no API keys (`sk-ant-…`), tokens, user names, or e-mail addresses.
  Keep prompts and tool input short and synthetic when you record, so nothing needs rewriting.

Agent ids, `tool_use_id`, and `prompt_id` are random per run and stay as recorded.

Check before committing (both must print nothing; `task-notification` contains `sk-n`, so the
narrower pattern is used):

```bash
grep -lE '/Users/|/home/|/private/|sk-ant|sk-[A-Za-z0-9]{20}' testdata/hooks/claude-code/*/*.json
go test ./internal/adapter/claudecode -run 'TestFixturesCoverFR10' -count=1 | grep -v '^ok'
```

## Updating goldens

After adding a fixture, or after an intended change to the mapping:

```bash
go test ./internal/adapter/claudecode -run Golden -update
git diff testdata/hooks                     # review every changed event before keeping it
go test ./internal/adapter/claudecode -run Golden -count=1
```

`-update` rewrites `golden/<name>.golden.json` for every fixture (creating `golden/` when needed),
then compares as usual. Golden output uses fixed ids and a fixed ingest time, so it is
deterministic; rerunning `-update` on an unchanged adapter leaves every file byte for byte the
same. The golden run labels every fixture with `harness_version` `2.1.332` (`meta` in
`internal/adapter/claudecode/helpers_test.go`); when adding a second version directory, make
that label follow the directory.

## Adding a version

Record the FR-10 events again into a new `claude-code/<version>/` directory, anonymise, run
`-update`, and compare the new goldens with the previous version's. A field that appears or
disappears is a contract change: update `docs/RESEARCH.md` §5.1 (dated, tagged **[verified]**),
the adapter if it reads the field, and the tested version in `docs/TRD.md` §9.
