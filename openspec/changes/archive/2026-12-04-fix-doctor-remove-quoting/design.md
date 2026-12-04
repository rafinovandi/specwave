# Design

## Context

`specwave doctor` (archived change `add-cli-diagnostics`, `internal/doctor`) prints one remediation per failed check. When the runtime-files check (`Modes`) or the server health check (`ServerHealth` with a refused runtime entry) finds an entry under `.specwave/` that the server refuses (SEC-05), the fix removes it without following it: `rm -f` or `rm -r` on POSIX, `del`, `rmdir`, or `rmdir /S` on Windows. The name comes from a directory walk under `.specwave/`, which a cloned repository can fill, so it is untrusted.

Today the fix tries to make any name printable:

- POSIX: `shellQuote` leaves a name bare if it matches `[A-Za-z0-9._/+-]`. Otherwise it puts the name in single quotes and writes each `'` as `'\''`. That is right for `sh`, `bash`, and `zsh`. fish is different: inside single quotes it reads `\'` as a quote and `\\` as one backslash. So `'x\'` never closes in fish, and `'a\\b'` names `a\b` in fish but `a\\b` in `sh`. The user may paste the line into either shell.
- Windows: the name goes in double quotes unless it holds one of `%!"$`[]`. PowerShell, where `del` and `rmdir` are aliases of `Remove-Item`, also treats U+2018 to U+201B as single quotes and U+201C to U+201E as double quotes. A name holding one of them can end the quoted string.
- A name that `oneLine` would change (a control, format, or line or paragraph separator character) already gets a name-free fix: `find .specwave ! -type d ! -type f -exec rm -f {} +` or `dir /AL /S .specwave` from `removeFix`, and `ls -laR .specwave` or `dir /AL /S .specwave` from `removeDirFix` through `inspectFix`.

Which names reach these functions: `Modes` passes the walked name only for a symbolic link or an irregular entry (`modeProblem`'s `linkish`). `refusedFix` passes the fixed paths that `checkRuntimeTree` in `cmd/specwave/diag.go` checks (`.specwave`, `.specwave/run`, and the run files), relative to the project. `ServerHealth` passes the fixed `RecordPath`. So every untrusted name is a link or an irregular entry, and the existing name-free POSIX `find` fix removes exactly that class.

## Goals / Non-Goals

**Goals:**
- A printed remove fix names exactly the refused entry in `sh`, `bash`, `zsh`, `dash`, fish, `cmd.exe`, Windows PowerShell 5.1, and PowerShell 7, or it names no entry.
- Use one allowlist on both platforms, small enough to check by reading it.
- Keep every fix for a fixed runtime path (`.specwave`, `.specwave/run`, `.specwave/run/server.json`, and the other run files) exactly as it is.

**Non-Goals:**
- Escaping or encoding a name so that more names can be printed.
- Changing which entries are refused, the check order, or the reason text.
- Other fixes that print no untrusted name (see the proposal's Out of scope).

## Decisions

### D1. Allowlist instead of escaping

Use a predicate `printableName(rel) bool`. It holds when `rel` is non-empty, does not start with `-`, and every rune is in `A-Z a-z 0-9 . _ - /`, the space, or (on Windows only) `\`. Write it as a small rune switch, not a regular expression, so the set reads at a glance. `removeFix` and `removeDirFix` call it first and return the existing name-free fix when it fails. It replaces both the `oneLine(rel) != rel` test and the Windows `windowsUnquotable` test, because every character those tests catch is also off the allowlist.

*Rejected:*
- Per-shell escaping, for example fish-aware escaping or PowerShell backtick escaping. One printed line has to be right in every shell the user might paste it into. The escape sets conflict: `\` is literal in `sh` single quotes and an escape in fish. Each new shell or quote character would reopen the hole, as U+201C did here.
- Extending the deny lists with `\` and the seven typographic quotes. A deny list is only as complete as the last review, and Unicode has other quote-like characters that some shell may honour later.
- Printing a `./`-prefixed or `--`-separated name. That fixes option parsing only, not quoting.

### D2. The space is allowed, and quoted

A space in a project-relative path happens (`TestRefusedFix` already has `my proj/.specwave`). With the allowlist, the only characters inside the quotes are letters, digits, `. _ - /`, space, and on Windows `\`. None of these is special inside single quotes in `sh` or fish. None is special inside double quotes in `cmd.exe` (only `%`, `!` with delayed expansion, and `"` are) or PowerShell (only `$`, the backtick, and the double-quote characters are). Paths ending in `\` cannot occur on Windows because names cannot end in a separator after `filepath.Rel`, and on POSIX `\` is not allowed. A name with a space therefore keeps its fix: `rm -f '<name>'` on POSIX and `del "<name>"` on Windows. A name without a space is printed bare on POSIX, as today, and in double quotes on Windows, as today, so no output changes for plain names. `shellQuote` becomes "bare, or wrapped in single quotes". Its `'\''` replacement goes away because a `'` can no longer reach it.

*Rejected:* refusing the space as well. It would turn a common, harmless path into the less precise listing fix and gain no safety, since the space is inert inside quotes in all four shell families.

### D2a. No Windows path part ends in a space or a dot (stage 5 follow-up F2)

Win32 path handling strips a trailing space or dot from each path element, so `del ".specwave\x "` or `del ".specwave\x."` acts on `.specwave\x`, a neighbouring entry the walk already accepted. On Windows `printableName` therefore also refuses `rel` when any part between `\` or `/` separators ends in a space or a dot, and such a name gets the name-free fix. A part of `.` or `..` ends in a dot and is refused too. A leading dot, as in `.specwave`, and an inner dot, as in `a.b`, stay allowed. POSIX is unchanged: there a trailing space or dot is part of the name, and `rm -f '.specwave/x '` names exactly that entry.

*Rejected:* trimming the part before printing. That would name the neighbour on purpose.

### D3. A leading `-` gets the name-free fix

`rm -f '-x'` passes `-x` to `rm` as an option, and quoting does not help. Real paths start with `.specwave` or a project directory name, so this only refuses a case that the old code handled wrongly. It applies on both platforms so the predicate stays the same everywhere. The existing case `{"linux", "-x", false, "rm -f '-x'"}` in `TestRemoveFix` changes to the name-free `find` fix.

*Rejected:* `rm -f -- <name>`. That changes the shape of every POSIX fix for one case that does not occur.

### D4. `+` leaves the bare set

`plainArg` allowed `+`. The brief's allowlist does not include it and no runtime name uses it. Dropping it keeps one set for both platforms (`+` is harmless in every target shell, but nothing needs it).

### D5. No ADR, no new surface

This narrows FR-05 output under SEC-05. It adds no endpoint, config key, event kind, CLI command, or dependency, and contradicts no accepted ADR. ADR-067 stays reserved and unused.

## Flows

### HLD

The parts the change touches. The only changed part is the fix text inside `internal/doctor`. Nothing at runtime (hooks, store, projector, hub, browser) is involved.

```mermaid
flowchart LR
  user[Engineer in a terminal] -->|specwave doctor| cmd[cmd/specwave doctor]
  cmd --> diag[diag.go: checkRuntimeTree, refusedEntry]
  cmd --> modes[internal/doctor Modes walk of .specwave/]
  diag --> health[internal/doctor ServerHealth]
  modes --> fix[removeFix / removeDirFix]
  health --> fix
  fix --> allow{{NEW printableName allowlist}}
  allow -->|passes| named[named fix: rm -f / rm -r / del / rmdir]
  allow -->|fails| free[name-free fix: find ... / ls -laR / dir /AL /S]
  named --> out[stdout: one line per check]
  free --> out
```

### LLD

The decision for one refused entry, applying D1 to D3. `removeDirFix` follows the same decision with `rm -r` / `rmdir /S` and the `ls -laR` / `dir /AL /S` fallback.

```mermaid
flowchart TD
  start[refused entry, project-relative path rel] --> empty{rel empty or starts with '-'?}
  empty -->|yes| nf[name-free fix]
  empty -->|no| each{every rune in A-Z a-z 0-9 . _ - / space, plus backslash on Windows?}
  each -->|no| nf
  each -->|yes| trail{Windows and a part ends in space or dot?}
  trail -->|yes| nf
  trail -->|no| os{goos}
  os -->|windows| win{dir link?}
  win -->|yes| rmdir["rmdir &quot;rel&quot;"]
  win -->|no| del["del &quot;rel&quot;"]
  os -->|posix| sp{holds a space?}
  sp -->|yes| q["rm -f 'rel'"]
  sp -->|no| bare[rm -f rel]
  nf --> nfos{goos}
  nfos -->|windows| dir[dir /AL /S .specwave]
  nfos -->|posix| find["find .specwave ! -type d ! -type f -exec rm -f {} +"]
```

### User flow

An engineer runs `doctor` after a cloned repository brought a hostile `.specwave/` entry, and gets one command that is safe to paste into any shell.

```mermaid
flowchart TD
  a[Dashboard shows nothing] --> b[Run specwave doctor]
  b --> c{runtime files check}
  c -->|pass| d[other checks]
  c -->|fail: link or irregular entry| e{name on allowlist?}
  e -->|yes| f[Paste rm -f / del naming the entry]
  e -->|no| g[Paste find ... -exec rm, or dir /AL /S and remove the listed link by hand]
  f --> h[Run doctor again: runtime files pass]
  g --> h
```

### System flow

The order of work inside one `specwave doctor` run. Only the fix-building step changed. No hook, route, goroutine, store, SSE, or hook response is involved.

```mermaid
flowchart LR
  s1[parse flags, resolve config] --> s2[harness, openspec, port, hooks checks]
  s2 --> s3[Modes: Lstat walk of .specwave/]
  s3 --> s4[inspectServer: checkRuntimeTree, read server.json, GET /healthz once]
  s4 --> s5[build each Result.Fix; NEW allowlist step in removeFix/removeDirFix]
  s5 --> s6[print one line per check, exit 1 if any failed]
```

### Data stores

What `doctor` reads. It writes nothing (requirement "Diagnostics are read-only"), and this change adds no read or write.

```mermaid
flowchart LR
  tree[(.specwave/ tree: Lstat only)] --> modes[Modes]
  sj[(.specwave/run/server.json)] --> insp[inspectServer]
  cfg[(config.yaml, settings, hooks.json)] --> checks[other checks]
  modes --> fixtext[fix text in memory]
  insp --> fixtext
  fixtext --> stdout[(stdout)]
```

Rendering: all five diagrams above rendered without error with `@mermaid-js/mermaid-cli` 11.15.0 (the copy already in the local npm cache, run as `mmdc -i <file> -o <file>.svg`, exit 0 for each, 2026-12-03).

## Risks / Trade-offs

- [A legitimate name with a non-ASCII letter (for example `café`) now gets the less precise fix] → The fix still removes every link or irregular entry under `.specwave/` (POSIX) or lists them (Windows), and the reason line still names the entry, so the user can remove it by hand. Such names never come from Specwave itself.
- [The POSIX `find` fallback removes every link or irregular entry under `.specwave/`, not only the one named] → The server refuses all of them anyway (SEC-05), and `find` without `-L` never follows a link, so it cannot reach outside the tree.
- [A future caller passes a refused regular file with an untrusted name to `removeFix`, and the `find` fallback skips regular files] → Today only fixed names reach `removeFix` for regular files (Context). A test pins this: `TestRefusedFix` keeps the fixed-path cases, and the design records the invariant so a reviewer can catch a new caller.

## Migration Plan

None. The output is text for a person. Plain names print the same as before. Rollback is a revert of the one commit.
