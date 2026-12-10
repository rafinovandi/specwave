# Configuration

Specwave reads its settings once, when `specwave serve` starts. Nothing is written back and there is no reload: change a value, then `specwave stop` and `specwave serve` again. The keys and defaults are defined in [TRD §7.3](TRD.md#73-configuration); this page is the user reference. The loader is `internal/config` ([ARCHITECTURE §4](ARCHITECTURE.md#4-repository-layout), ADR-025).

## Where values come from

Each key is resolved on its own, from the first source below that sets it:

1. **Command-line flag.** Only flags you actually type count; a flag left at its default never overrides a file. Today two flags map to keys: `serve --port` (`port`) and `--open` / `--open=false` on `serve` and `replay` (`open_browser`).
2. **Environment variable** `SPECWAVE_<KEY>` (see the table). An empty value counts as unset.
3. **Project file** `./.specwave/config.yaml`, in the directory where you run `specwave serve`.
4. **User file**:
   - `$XDG_CONFIG_HOME/specwave/config.yaml` when `XDG_CONFIG_HOME` is set to an absolute path;
   - otherwise `$HOME/.config/specwave/config.yaml`;
   - on Windows, `%USERPROFILE%\.config\specwave\config.yaml` when `HOME` is not set.
5. **Built-in default.**

So a project file beats your user file, an environment variable beats both files, and a flag beats everything.

## Keys

| Key | Default | Environment variable | Allowed values | Meaning |
|---|---|---|---|---|
| `port` | `4777` | `SPECWAVE_PORT` | `0`–`65535` | Listen port on `127.0.0.1`. `0` picks a free port and records it in `.specwave/run/server.json`. Flag: `--port`. The plugin's hooks target 4777, so change it only for tests or with the `specwave hook` forwarder (TRD R1). |
| `open_browser` | `true` | `SPECWAVE_OPEN_BROWSER` | `true`, `false` | Open the dashboard on start. Only an interactive foreground `specwave serve` (also `npx @santekno/specwave serve`) or `specwave replay` (which always prints its link) opens it; `serve --detach` and `serve --quiet`, and so the plugin's `SessionStart` hook, never do unless you pass `--open` (ADR-027). Opening means printing the `specwave dashboard: …#token=…` link and handing it to the default browser, as `--open` does, also when `serve` attaches to a running server. `--open` always opens; `--open=false` turns it off for one run. |
| `approval.hold_seconds` | `120` | `SPECWAVE_APPROVAL_HOLD_SECONDS` | `1`–`140` | How long a permission request waits for a dashboard decision before the terminal prompt appears. Above 140 is rejected, not clamped, because the `PermissionRequest` hook times out at 150 s (ADR-024). |
| `interaction.steer` | `false` | `SPECWAVE_INTERACTION_STEER` | `true`, `false` | Enable steering notes and soft pause (experimental). |
| `interaction.pause_max_seconds` | `600` | `SPECWAVE_INTERACTION_PAUSE_MAX_SECONDS` | `1`–`86400` | A pause lifts by itself after this long. |
| `openspec.poll_seconds` | `5` | `SPECWAVE_OPENSPEC_POLL_SECONDS` | `1`–`3600` | How often OpenSpec state is reconciled while a session is active. No setting selects or overrides the supported OpenSpec version range (1.11 to 2.3, FR-26); it is fixed in the binary. |
| `store.dir` | `./.specwave` | `SPECWAVE_STORE_DIR` | a non-empty path without NUL | Where session event logs go: `<store.dir>/sessions/<session_id>/`. Relative paths are relative to the project directory. Runtime files (`run/server.json`, `run/token`, `run/server.log`, `run/hash_key`, `run/serve.lock`) always stay in the project's `./.specwave/run/`, so `specwave hook` can find the server. The store creates a missing directory `0700` (an existing one keeps its mode; a pre-existing `<store.dir>/sessions/` is set to `0700` for log privacy, so do not share `sessions/` with other tools) and refuses symlinks or entries owned by another user inside it. `serve` opens the event store here. A value from the project file (`.specwave/config.yaml`) must resolve, symlinks included, to a directory inside the project; otherwise `serve` logs a warning and uses `./.specwave`, so a cloned repository cannot point the store elsewhere. Values from your user file, the environment, or a flag are used as given. `run/hash_key` is the per-project content-hash key (`0600`, kept across restarts and `stop`, never logged). |
| `store.capture_content` | `true` | `SPECWAVE_STORE_CAPTURE_CONTENT` | `true`, `false` | Store prompts and tool input and output locally. `false` keeps only metadata (hashes and lengths). Either way, known secret patterns in stored content are replaced by `[redacted]` before the event is stored or sent to the dashboard (ARCHITECTURE.md §11). |
| `store.keep` | `false` | `SPECWAVE_STORE_KEEP` | `true`, `false` | `true` keeps every recorded session; by default a session whose last event is older than 30 days is deleted at start (TRD §8). The age comes from the session's `meta.json`, or from its directory's modification time when that file is missing. `serve` passes it to the event store. |
| `export.redact` | `true` | `SPECWAVE_EXPORT_REDACT` | `true`, `false` | Redact HTML exports unless a single export overrides it. `false` never includes prompts, tool input or output, or message bodies by itself: that needs `specwave export --include-content` or `content=1` on `GET /v1/export` (FR-71); secrets stay masked either way. |
| `ui.language` | `auto` | `SPECWAVE_UI_LANGUAGE` | `en`, `id`, `auto` | Dashboard language: English, Bahasa Indonesia, or the browser's choice. A language picked in the dashboard header is stored in that browser and wins. |

Environment variable names are `SPECWAVE_` followed by the key in upper case with `.` replaced by `_`.

### Reserved variables

These `SPECWAVE_*` variables are not configuration keys. They belong to the `specwave hook` forwarder and to the plugin launchers (`bin/specwave`, `bin/specwave.ps1`). The loader ignores them without a warning, so setting one never changes how other values load. In particular, `SPECWAVE_DEBUG=1` does not make the forwarder drop a configured `approval.hold_seconds`.

| Variable | Used by | Meaning |
|---|---|---|
| `SPECWAVE_DEBUG` | `specwave hook`, launcher hook mode | `1` prints diagnostics on stderr; without it both stay silent, because Claude Code shows hook stderr to the user. |
| `SPECWAVE_RELEASE_BASE_URL` | launchers | Replaces `https://github.com/santekno/specwave/releases/download` as the download base, for tests and mirrors. The pinned checksums in `bin/checksums.txt` still apply. |
| `SPECWAVE_LAUNCHER_PROBE` | launchers | Set by a launcher while it asks a candidate binary for its version; a launcher started with it set exits at once, so two launcher copies cannot recurse. Not meant to be set by hand. |

Only these exact names are reserved; a near miss such as `SPECWAVE_DEBUGG` is an unknown variable and warns.

## File format

Both files are YAML, at most 1 MiB. Keys can be nested or dotted, and the two styles can be mixed, but a key may be set only once per file:

```yaml
# .specwave/config.yaml
port: 4777
open_browser: true
approval:
  hold_seconds: 120
interaction:
  steer: false
  pause_max_seconds: 600
openspec:
  poll_seconds: 5
store:
  dir: ./.specwave
  capture_content: true
  keep: false
export:
  redact: true
ui:
  language: auto
```

This example sets every key to its default, so it loads without warnings and changes nothing. The same key in dotted form is `approval.hold_seconds: 120`.

Values are typed as YAML 1.2, strictly:

- Booleans are `true` or `false` (`True`, `TRUE`, `False`, `FALSE` also work). `yes`, `no`, `on` and `off` are strings and are rejected.
- Numbers must be plain integers; `"120"` in quotes is a string and is rejected.
- `ui.language` and `store.dir` take strings; quoting is optional.
- A key with an empty (`null`) value counts as unset. An empty file, or one with only comments, is fine.
- The top level must be a mapping. A section such as `approval:` must hold its keys, not a value. Anchors and aliases work only for plain values.

Environment and flag values are plain text: integers in decimal, booleans as `true`/`false` (also `1`/`0`, `t`/`f`, and `TRUE`/`FALSE`).

## Mistakes

**Unknown key.** A key or `SPECWAVE_*` variable that Specwave does not know, other than the [reserved variables](#reserved-variables), is ignored with a warning, and the server starts with the other values. The warning goes to the server log (stderr in the foreground, even with `--quiet`; `.specwave/run/server.log` with `--detach`) as a `level=WARN` line whose message suggests the closest known name within 2 edits, when there is one:

```text
unknown key "aproval.hold_seconds" in project file /path/to/project/.specwave/config.yaml, line 1 is ignored; did you mean "approval.hold_seconds"?
```

**Invalid value.** A value of the wrong type or out of range, a duplicate key, a malformed or unreadable file, or a file over 1 MiB stops `serve` before it creates any runtime file. Every problem is listed, each naming the key, the value, where it came from, and what is allowed:

```text
specwave serve: invalid configuration:
  ui.language: "fr" (from project file /path/to/project/.specwave/config.yaml, line 3) is not allowed; allowed values: en, id, auto
```

The exit code is `2` when a command-line flag holds the bad value and `1` when it came from a file or the environment (TRD §7.1).
