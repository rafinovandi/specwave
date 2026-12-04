# Design

## Context

See proposal.md, Why. The fixes under test come from `internal/doctor/checks.go`, unchanged since #64:

- `refusedFix(Entry)` chooses among three builders. An empty path gets `inspectFix`. A directory gets `removeDirFix(rel, foreign)`. Anything else gets `removeFix(rel, linkToDir)`.
- `Modes` calls `removeFix` directly with the same arguments, and `ServerHealth` calls `refusedFix`.
- A name is printed only when `printableName(rel)` accepts it. On POSIX the name is bare, or in single quotes when it holds a space. On Windows it is always in double quotes.
- Any other name gets a name-free fix:
  - `find .specwave ! -type d ! -type f -exec rm -f {} +` for a POSIX link.
  - `ls -laR .specwave` for a POSIX directory or an empty path.
  - `dir /AL /S .specwave` on Windows.
- The package-level `goos` (tests set it with `withGOOS`) selects the platform. So one host can build both the POSIX and the Windows fixes.

`TestModesHostileName` already parses the fix for two allowlisted names with `printf '<%s>\n' <fix>` in each POSIX shell found on PATH (`posixShells`). That covers one entry kind (`rm -f`) and no Windows shell. CI runs `internal/doctor` only in the Ubuntu jobs. The `windows` job runs only `./internal/adapter/claudecode/plugin/`, but it already has Go set up and already requires `powershell` and `pwsh` runs of the launcher suite.

Probe on this machine (2026-12-04, macOS; `sh`, `dash`, `bash`, `zsh`, and `ksh` present; fish, `pwsh`, `powershell`, and `cmd.exe` absent):
- Under `env -i PATH=<empty dir> HOME=<temp> LANG=C`, `printf '<%s>\n' <fix>` gave exactly the intended words in all five shells, for each of these fixes:
  - `find .specwave ! -type d ! -type f -exec rm -f {} +`
  - `sudo rm -r '.specwave/a  b'`
  - `rm -f '.specwave/x '`
  - `rm -f '.specwave/run/a b'`
  - `ls -laR .specwave`
- Each run exited 0 with an empty stderr.
- The unquoted control `rm -f .specwave/a b` split into `.specwave/a` and `b`.
- A smuggled `; rm -f .specwave/sentinel` after the name exited 127, wrote `rm: not found` to stderr, and left the sentinel in place. printf's own words (`<rm> <-f> <.specwave/a>`) did not show it.

## Goals / Non-Goals

**Goals:**
- Every fix the builders can print for the table's names is parsed by every installed shell it targets. The test compares the words to the intended list.
- Nothing is run that could remove a file. This holds by construction and is also checked.
- CI runs the `cmd.exe`, Windows PowerShell 5.1, and PowerShell 7 parts on every pull request and fails if any of them did not pass.
- A shell that is absent is skipped with its name and the reason, never silently.

**Non-Goals:**
- Changing any fix, the allowlist, or `TestModesHostileName`.
- Checking what a fix does when it runs, for example whether `Remove-Item` accepts `rmdir /S` in PowerShell. README tells users to run the Windows fixes in cmd.exe.
- Names the walk can never produce. `filepath.Rel` and `filepath.Join` return cleaned, relative paths, so a name never has a trailing separator, never has a `..` part, and is never absolute. They stay out of the table (see Risks).
- Covering fish or zsh in CI.

## Decisions

### D1. The intended words come from the table, never from the fix

`TestFixShellParse` (in the new `internal/doctor/fixparse_test.go`) holds one table. Each row is a platform (`posix` or `windows`), a project-relative name, and whether that name is printed. It builds each fix with `refusedFix` for four entry kinds: a link, a link to a directory, a directory, and a directory owned by another user. POSIX rows are built under `goos` `linux` and `darwin`, and Windows rows under `windows`. The intended words follow from the platform, the kind, the printed flag, and the name:

| Platform | Kind | Name printed | Name-free |
|---|---|---|---|
| POSIX | link, link to a directory | `rm` `-f` N | `find` `.specwave` `!` `-type` `d` `!` `-type` `f` `-exec` `rm` `-f` `{}` `+` |
| POSIX | directory | `rm` `-r` N | `ls` `-laR` `.specwave` |
| POSIX | directory of another user | `sudo` `rm` `-r` N | `ls` `-laR` `.specwave` |
| Windows | link | `del` N | `dir` `/AL` `/S` `.specwave` |
| Windows | link to a directory | `rmdir` N | `dir` `/AL` `/S` `.specwave` |
| Windows | directory, of any owner | `rmdir` `/S` N | `dir` `/AL` `/S` `.specwave` |

An empty name gets the inspect fix for every kind (`ls -laR .specwave` or `dir /AL /S .specwave`). A rejected non-empty name must not appear anywhere in its fix. Each distinct fix is parsed once per shell. The test fails if two rows produce the same fix with different intended words, because that means the table is wrong or a fix lost a word. Both pairs are still parsed, so the shells show the difference too.

The allowlisted names cover:
- the fixed runtime paths;
- a space inside a name, two spaces, a leading space, and a trailing space (POSIX only);
- a trailing dot (POSIX only);
- a part starting with `--`;
- a project directory with a space.

The rejected names cover:
- each character class the allowlist refuses on that platform;
- the `cmd.exe` metacharacters and argument delimiters (`% ! ^ & | < > ( ) , ; =`);
- the typographic quotes U+2018 to U+201E;
- on Windows, a part ending in a space or a dot, and a `..` part;
- a leading `-`, the empty name, non-ASCII letters, and control characters.

Every non-ASCII or control character in the table is written as a `\u`, `\t`, or `\n` escape, never as a literal.

*Rejected:*
- Splitting the fix in Go to get the expected words: that would test Go's splitter, not the shell.
- Checking only that a fix parses without error: a name split in two parses fine.
- Taking the expected words from `printableName`: that would make the test agree with the code it checks. `TestPrintableName` already pins that function.

### D2. Target shells per platform

POSIX fixes go to `sh -c`, `dash -c`, `bash --norc --noprofile -c`, `zsh -f -c`, and `fish --no-config -c`, with the same flags as `posixShells`. Windows fixes go to `cmd.exe`, Windows PowerShell 5.1 (`powershell`), and PowerShell 7 (`pwsh`). These are the shells named in the `fix-doctor-remove-quoting` design goal. Each shell is one subtest, `TestFixShellParse/<sh|dash|bash|zsh|fish|cmd|powershell|pwsh>`. A subtest is skipped, with a message naming the shell and the reason, in these cases:
- A POSIX shell on a Windows host. Git Bash's MSYS runtime re-splits the command line it is given, and the POSIX fixes are printed on Linux and macOS only.
- `cmd.exe` outside Windows.
- Any shell that is not on PATH. fish's message adds "CI never installs fish (GPL-2.0, ADR-040)".

PowerShell parses the Windows fixes on any host where it is installed, since its parser is the same on every OS.

*Rejected:*
- PowerShell for the POSIX fixes. They are not documented as PowerShell commands, and the name-free `find … {} +` is not PowerShell syntax: `{}` is a script block there.
- `ksh` and `mksh`. They are not target shells of the allowlist decision.

### D3. POSIX: the fix's words become `printf`'s arguments

The script is `printf '<%s>\n' ` followed by the fix. The fix's command word, `rm`, `sudo`, `find`, or `ls`, becomes an argument to the `printf` builtin, which every target shell has. So no other command is run. Each output line is `<word>`, and the brackets keep empty words and edge spaces visible.

A fix passes only when the shell exits 0, writes nothing to stderr, and prints exactly the intended words. The words alone are not enough. A command separator after the name would hide a second command from printf's output, and only the exit status or stderr shows it (see the probe in Context).

The shell gets a fresh environment and inherits nothing, so `BASH_ENV`, `ENV`, and `SHELLOPTS` cannot take effect:
- `PATH` is an empty temporary directory, so `rm`, `find`, `sudo`, or anything smuggled in cannot run.
- `HOME`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME`, `XDG_DATA_HOME`, and `XDG_STATE_HOME` are temporary directories.
- `LANG` is `C`.

*Rejected:*
- `sh -n` or `set -n`. They report syntax errors only, not how the words split.
- A shell function named `rm` that prints its arguments. A mistake in the harness would then run the real command.
- Running the fix against a temporary tree. That runs `rm`, and `sudo` cannot run in a test at all.

### D4. `cmd.exe`: a `for` loop echoes the words

The line is `for %a in (<fix>) do @echo [%~a]`, run as `cmd.exe /d /e:on /v:on /s /c "<line>"`:
- `FOR` splits its set with the rules `cmd.exe` applies to the arguments of its internal commands: space, tab, `,`, `;`, and `=` separate, and double quotes group.
- `%~a` drops the surrounding quotes.
- `/d` skips the registry AutoRun command.
- `/v:on` turns on delayed expansion, the stricter of the two settings a user's registry can choose.
- `/s /c` strips only the outer quotes.

The fix's words are only elements of the set, so `del`, `rmdir`, and `dir` never run. A fix passes on exit 0, an empty stderr, and the intended words. The process runs with `PATH` set to an empty temporary directory and its working directory in the sentinel tree (D7).

Go would escape the inner quotes for the C runtime, and `cmd.exe` does not read that escaping. So the raw command line is set through `syscall.SysProcAttr.CmdLine`. That field exists only on Windows, so the helper lives in `internal/doctor/fixparse_windows_test.go` (`//go:build windows`) and fills a function variable that the shared test file declares. Elsewhere the variable stays nil and the `cmd` subtest is skipped.

*Rejected:*
- An argument-echo helper program, such as the test binary run again. The C runtime would split its arguments with backslash-and-quote rules, not by `cmd.exe`'s rules.
- `echo` of the whole line. It prints the text but not the word boundaries.
- A batch file. Its `%` rules differ from the prompt's.

### D5. PowerShell: the parser only, nothing runs

One process per PowerShell runs `-NoLogo -NoProfile -NonInteractive -EncodedCommand <script>`. The script holds every Windows fix and both PowerShell controls (D6) as base64 strings. It parses each one with `[System.Management.Automation.Language.Parser]::ParseInput`. For each fix it prints one line: the base64 of each word, separated by spaces. A fix yields its words only when:
- there is no parse error;
- there is exactly one statement, a pipeline with exactly one command;
- there is no invocation operator, no redirection, and no background `&`;
- every element is a string constant (bare, single-quoted, or double-quoted) or a double-quoted string with no embedded expression.

Anything else prints a marker word that can never match.

The script uses only .NET types and language statements, no cmdlets, so no module is loaded. It sets `$ProgressPreference = 'SilentlyContinue'` and works in both 5.1 and 7, with no syntax that only 7 has. A fix passes on exit 0, exactly one line per fix, and the intended words. stderr is shown in the failure message but does not fail the test by itself: nothing runs, and Windows PowerShell can write a CLIXML progress record there that is not part of the parse.

Environment:
- `POWERSHELL_TELEMETRY_OPTOUT=1` and `POWERSHELL_UPDATECHECK=Off`, so the test sends no telemetry and makes no update check (the spirit of NFR-10 and SEC-10).
- On Linux and macOS, `HOME`, `XDG_*`, and `TMPDIR` point to temporary directories.
- On Windows, the inherited environment, which Windows PowerShell needs (the launcher suite passes the same system variables).

On Windows the subtest also requires the version line to name the PowerShell it targets: Windows PowerShell 5 (`Desktop`) for `powershell`, and PowerShell 7 or later (`Core`) for `pwsh`. So the CI step's three PASS lines mean what they name. `TestFixShellParseDecoding` checks the parts of this harness that run on every host: the `-EncodedCommand` encoding, the decoding of a result line, and that version check. It exists because PowerShell itself may be absent.

Every fix starts with a fixed word (`del`, `rmdir`, or `dir`). So a `using` statement, the one construct PowerShell may act on while parsing, can never appear.

*Rejected:*
- Removing the `del` alias and defining a printing function. Aliases win over functions, so a failed removal would run `Remove-Item`.
- Echoing through a native helper. That would test how PowerShell passes arguments to native programs, which differs between 5.1 and 7.3+, not how it parses.

### D6. Control lines prove each harness can fail

Without control lines, a harness that always returned the intended words would pass. Each shell also parses:
- **Split control:** `rm -f .specwave/a b` (POSIX) or `del .specwave\a b` (`cmd.exe` and PowerShell). It must yield the name as two words.
- **Hidden-command control, POSIX shells:** `rm -f .specwave/a; rm -f .specwave/b`. Its printed words alone equal those of a real fix for `.specwave/a`. It must exit with status 127 (command not found) and name `rm` on stderr, the D3 verdict must fail it, and the sentinel `.specwave/b` must survive. This proves that the exit-status and stderr checks of D3 are wired and that `rm` cannot start.
- **Two-statement control, PowerShell:** `del .specwave\a; del .specwave\b`. It must print the marker word, not words, which proves the one-statement check of D5.

`cmd.exe` gets only the split control. A hidden-command control there would put a built-in `del` outside the `FOR` set, where it would run.

### D7. Nothing is deleted, by construction and by check

The fix's words are only arguments to `printf`, set elements of `FOR`, or input to the parser.
- **POSIX shells:** they cannot start any program, because `PATH` holds only an empty directory. None of the target shells has a built-in `rm` in the modes used here.
- **`cmd.exe`:** `del` and `rmdir` are built in, so `PATH` does not stop them. The protection is that a fix's words only ever sit inside the `FOR` set, which `cmd.exe` echoes and never runs. Printed names hold none of `& | < > ^ ( ) % !` or `"`, and the name is inside quotes.

Each POSIX shell and `cmd.exe` runs in a fresh `t.TempDir()` that holds a file or directory at every path the platform's printed fixes name (the sentinel tree, plus `.specwave/b` for the POSIX hidden-command control). After the subtest, every entry must still be there with its content. PowerShell runs in an empty `t.TempDir()`. Every printed name is relative and on the allowlist, so no fix could reach outside its temporary directory even if it did run.

The POSIX tree also holds a symbolic link, `.specwave/run/link` to `server.json` (added in round 1, stage 5 follow-up). The name-free link fix `find .specwave ! -type d ! -type f -exec rm -f {} +` removes only entries that are neither a directory nor a regular file, so without a link the check could not see that fix run. `checkSentinels` reads the link with `Lstat` and `Readlink`, never following it: it must still be a link with the same target. The Windows tree has no link, because the Windows name-free fix only lists and a link there needs a privilege. `TestFixShellParseSentinels` checks on Linux and macOS that the tree holds an entry the name-free fix would remove, and that `checkSentinels` reports the link once it is moved aside, replaced by a file, or pointed elsewhere. It only renames entries inside its temporary directory and removes nothing.

### D8. CI: one step in the existing Windows job

The new step in the `windows` job of `.github/workflows/ci.yml` uses `shell: bash`. It runs `go test -count=1 -v -run '^TestFixShellParse$' ./internal/doctor/ 2>&1 | tee doctor-parse.log`. It then fails unless `--- PASS: TestFixShellParse/<s> ` appears for `cmd`, `powershell`, and `pwsh`, the same pattern the job uses for `TestLauncherFakeRelease`. `shell: bash` runs with `-eo pipefail`, so a failing `go test` fails the step even through `tee`.

The Ubuntu `lint and test` job runs the test inside `make test`, with `sh`, `dash`, and `bash`, and with `pwsh` when the image has it. That job asserts no shell. No step installs or downloads a shell. fish and zsh are not asserted in CI.

*Rejected:*
- A new job. It would need another runner and another Go setup for one test.
- Asserting shells on Ubuntu. That would need a second `-v` run and depends on image contents this change does not pin.
- The macOS job. The only extra target shell there is zsh. Adding a step for zsh alone goes beyond the one step the Windows shells need, so zsh is not added to CI.

### D9. No ADR, no new surface

This is test evidence for FR-05 and SEC-05 that applies ADR-040. It adds no endpoint, config key, event kind, CLI command, or dependency. ADR-070 stays reserved and unused.

## Flows

### HLD

The parts the change touches. Everything marked NEW is test or CI code, and the doctor fix builders are unchanged.

```mermaid
flowchart LR
  subgraph T["go test ./internal/doctor: NEW TestFixShellParse"]
    table["NEW name table: allowlisted and rejected names, POSIX and Windows"] --> gen["refusedFix: removeFix, removeDirFix, inspectFix (unchanged), goos linux, darwin, windows"]
    table --> want["NEW intended words from the table"]
  end
  gen --> ph["NEW POSIX harness: printf takes the words, PATH empty"]
  gen --> ch["NEW cmd.exe harness: for loop echoes the words"]
  gen --> psh["NEW PowerShell harness: Parser ParseInput, nothing runs"]
  ph --> sh["sh, dash, bash, zsh, fish"]
  ch --> cmd["cmd.exe"]
  psh --> ps["powershell 5.1, pwsh 7"]
  sh --> cmp{"words match, exit 0?"}
  cmd --> cmp
  ps --> cmp
  want --> cmp
  cmp --> ci["CI: Ubuntu make test; NEW Windows step requires cmd, powershell, pwsh"]
```

### LLD

The per-fix parse in a POSIX shell or `cmd.exe` (D3, D4, D6, D7).

```mermaid
sequenceDiagram
  participant T as TestFixShellParse
  participant D as doctor fix builders
  participant F as temp dir with the sentinel tree
  participant S as sh, dash, bash, zsh, fish, or cmd.exe
  T->>D: refusedFix for each name, kind and goos
  D-->>T: fix text
  T->>F: create an entry at every printed path
  loop each distinct fix, then the control lines
    T->>S: printf prefix, or the for loop, with PATH an empty dir and cwd in F
    S-->>T: one word per line, exit status, stderr
    T->>T: a fix needs exit 0, empty stderr and the intended words, a control must split or fail on stderr
  end
  T->>F: every sentinel entry still present
```

The batch parse in Windows PowerShell 5.1 or PowerShell 7 (D5, D6).

```mermaid
sequenceDiagram
  participant T as TestFixShellParse
  participant P as powershell or pwsh
  T->>P: NoProfile NonInteractive EncodedCommand, every Windows fix and both controls in base64
  loop each fix in the script
    P->>P: Parser ParseInput, no execution
    P->>P: one pipeline, one command, no redirection, string elements only
    P-->>T: one line, the base64 of each word, or a marker word
  end
  T->>T: exit 0, one line per fix and the intended words, the controls split or give the marker
```

When each shell subtest runs or is skipped (D2).

```mermaid
flowchart TD
  s[shell subtest] --> k{which shell}
  k -->|sh, dash, bash, zsh, fish| w{Windows host?}
  w -->|yes| sk1[SKIP: POSIX fixes are parsed on Linux and macOS]
  w -->|no| p{on PATH?}
  k -->|cmd| c{Windows host?}
  c -->|no| sk2[SKIP: cmd.exe is Windows only]
  c -->|yes| p
  k -->|powershell, pwsh| p
  p -->|no| sk3[SKIP with the shell's name; fish: CI never installs it, ADR-040]
  p -->|yes| run[parse every fix and the control lines]
  run --> r{all match?}
  r -->|yes| pass[PASS]
  r -->|no| fail[FAIL: FR-05, SEC-05 finding for the fix owner]
```

### User flow

An engineer changes a doctor fix or the allowlist and learns before merging whether every target shell still reads each fix as intended.

```mermaid
flowchart TD
  a[Engineer edits the fix text or the allowlist in internal/doctor] --> b[go test -run TestFixShellParse -v ./internal/doctor/]
  b --> c{every installed target shell PASS?}
  c -->|no| d[Read the shell, fix and words in the failure; fix the code, never the expected words]
  d --> b
  c -->|yes| e[Open a pull request]
  e --> f[CI: Ubuntu make test parses with sh, dash, bash; Windows step with cmd.exe, powershell, pwsh]
  f --> g{Windows step: three PASS lines?}
  g -->|no| h[Job fails and names the shell that did not pass]
  g -->|yes| i[Merge]
```

### System flow

The order of work in one test run. No hook event, route, pipeline goroutine, store, SSE stream, or hook response is involved.

```mermaid
flowchart LR
  s1[go test starts TestFixShellParse] --> s2[build every fix under goos linux, darwin, windows]
  s2 --> s3[intended words from the table; rejected names absent]
  s3 --> s4[per shell: skip or run]
  s4 --> s5[temp cwd with sentinel tree; HOME, XDG and PATH in temp]
  s5 --> s6[exec the shell per fix, or one PowerShell per batch]
  s6 --> s7[compare words, exit status, stderr; controls fail as expected]
  s7 --> s8[sentinel tree intact]
  s8 --> s9[go test -v prints PASS or SKIP per shell]
  s9 --> s10[Windows CI step greps PASS for cmd, powershell, pwsh]
```

### Data stores

What the test reads and writes. It touches none of Specwave's stores.

```mermaid
flowchart LR
  tbl[(name table in the test source)] --> fix[fix text in memory]
  fix --> args[(shell arguments, or the encoded PowerShell script)]
  tmp[(t.TempDir: sentinel tree, HOME, XDG dirs, empty PATH dir)] --> procs[shell processes]
  args --> procs
  procs --> pipes[(stdout and stderr pipes)]
  pipes --> cmp[comparison in memory]
  cmp --> log[(go test -v output; doctor-parse.log in the Windows CI job)]
  none[events.jsonl, meta.json, server.json, config.yaml, transcripts, projection, browser store: not read or written]
```

Rendering: all seven diagrams above rendered without error with `@mermaid-js/mermaid-cli` 11.17.1, the copy already in the local npm cache, run as `mmdc -i <file> -o <file>.svg` (exit 0 for each, 2026-12-04).

## Risks / Trade-offs

- [`cmd.exe`, `powershell`, and `pwsh` are absent on the development machine, so their halves first run in CI] → `GOOS=windows go vet` and `GOOS=windows go test -c` compile the Windows-only file locally. The PowerShell script uses only syntax that works in 5.1. Before merge, the pull request's Windows job log must show `--- PASS` for `cmd`, `powershell`, and `pwsh` (task 6.4).
- [A shell disagrees with a fix, which would be a real defect] → The test stays red, and the report names the shell, the fix, the words, and FR-05 or SEC-05. The fix goes to `specwave-go-backend` as a code change. The expected words are never loosened. A fix that would need new behaviour beyond FR-05 goes to the user as a decision.
- [The runner image drops `pwsh` or `powershell`] → The Windows step fails instead of skipping silently.
- [fish and zsh are not covered in CI] → Both run wherever they are installed, and each stage records which shells ran. The fish claim also rests on its documented quoting rule: inside single quotes only `\'` and `\\` are escapes, and the allowlist admits neither `'` nor `\` on POSIX.
- [In a POSIX shell, a silent builtin after a separator (`; true`) passes the word and exit checks] → No target shell has a builtin that removes a file. External commands cannot start (empty PATH), and the hidden-command control proves that. A split name is still caught by the word check, and the sentinel tree catches any removal. In `cmd.exe` the words never leave the `FOR` set (D7).
- [`printableName` also accepts names the walk never produces: a trailing separator (`.specwave/x/`, `.specwave\x\`) and, on POSIX, `..` parts] → `filepath.Rel` and `filepath.Join` return cleaned, relative paths, so no such name reaches a fix. The table leaves them out. This is an observation for the security reviewer, with no code change here.
- [Test time] → PowerShell runs once per flavour (about 1 s each). About 40 POSIX processes per shell take a few milliseconds each. It is not a timing test, so it also runs under `-short`.
- [Child processes and the developer's home] → POSIX shells get a fresh environment. PowerShell keeps its cache in temporary directories outside Windows, and its telemetry and update check are off. Nothing writes to `.specwave/`, `~/.cache/specwave/`, or `~/.claude/`.

## Migration Plan

None. The change adds a test and a CI step. Rollback is a revert of the one commit.
