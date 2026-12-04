---
name: specwave
description: Open the Specwave dashboard for this project, export the latest session as a redacted HTML file, or show the server and change status.
argument-hint: "[dashboard | export | status]"
disable-model-invocation: true
---

Run only the commands written below, each with the Bash tool, exactly as written. Do not install or download anything, edit files, run OpenSpec, or approve, deny, note, or pause anything. Nothing here may stop the session: whatever fails, report it in one or two sentences and stop.

## Step 1: read the status

```bash
cd "${CLAUDE_PROJECT_DIR}" && "${CLAUDE_PLUGIN_ROOT}/bin/specwave" status --json; command -v openspec >/dev/null 2>&1 || echo "openspec: not found"
```

If the first line is not one JSON object (empty, a line starting with `specwave:`, or command not found), the Specwave binary is not available. Quote the `specwave:` line if there is one, say the session goes on without the dashboard, and give the install command `curl -fsSL https://raw.githubusercontent.com/santekno/specwave/main/scripts/install.sh | sh` (macOS and Linux; on Windows, `npx @santekno/specwave version` fills the same cache; a bare `npx @santekno/specwave` only prints usage and exits 2). Stop there.

Otherwise keep the object: `running`, `url`, `session` (`null` or `{"id","events"}`), and `changes` (`[{"id","stage","status"}]`). If the last line is `openspec: not found`, OpenSpec is missing: whenever you answer below, add "The stage pipeline is hidden because OpenSpec was not found; agents and messages still show." Otherwise say nothing about OpenSpec.

## Step 2: pick the action

If the user's arguments name an action (dashboard, export, or status), run it. Otherwise list these three and wait for the reply:

1. Live dashboard
2. Export HTML
3. Status

All three work with no OpenSpec change active and without OpenSpec installed.

## Live dashboard

```bash
cd "${CLAUDE_PROJECT_DIR}" && "${CLAUDE_PLUGIN_ROOT}/bin/specwave" serve --detach --open
```

It starts the server when `running` is `false` and attaches to it otherwise. Show the user the `specwave dashboard: http://127.0.0.1:<port>/#token=…` line exactly as printed: the token is this server start's sign-in, so never write it to a file or anywhere else. If stderr says it could not open the browser, say so and ask the user to open that link. If no link was printed, quote the error and suggest `specwave doctor`.

## Export HTML

Redacted by default: add `--include-content` only when the user explicitly asked for prompts, tool input and output, or message text in this same request. Never add it on your own judgement.

```bash
cd "${CLAUDE_PROJECT_DIR}" && "${CLAUDE_PLUGIN_ROOT}/bin/specwave" export --session latest
```

Print the HTML file path and the events file path it reports, and say whether content is included. If it fails (for example, no session recorded yet), quote its one-line error.

## Status

```bash
cd "${CLAUDE_PROJECT_DIR}" && "${CLAUDE_PLUGIN_ROOT}/bin/specwave" status
```

Show the output as printed: whether the server runs, its URL, the session id, and one line per change with its current stage. With no change listed, say no OpenSpec change is tracked yet and the crew view still works.
