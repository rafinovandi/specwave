# Design

## Context

`specwave doctor` prints, per check, `<status>  <name>: <reason>` and, for a failure or a warning with a fix, `      fix: <command>` (six spaces, `internal/doctor/doctor.go` `Write`). `fix-doctor-remove-quoting` (merged #64, archive in flight) made the fix line safe: it names a `.specwave/` entry only when the name is on an ASCII allowlist, else it prints a name-free fix. The reason line was left alone (that change's design non-goal), and it still embeds the raw walked name.

Where an untrusted name reaches a reason today, all in `Modes` (`internal/doctor/modes.go`), which walks `.specwave/` with `filepath.WalkDir`:

- `"%s %s", rel(path), msg`: a symbolic link, an irregular entry, or a mode problem (`is a symbolic link, which the server refuses to use`, `has mode 0644; …`).
- `"cannot read %s: %v"` and `"cannot inspect %s: %v"`: `rel(path)` plus the walk error, which is an `*fs.PathError` whose text repeats the absolute path, so the raw name appears twice.
- `"cannot inspect %s: %v"` for `.specwave` itself: a fixed name, but the `Lstat` error repeats the absolute project path.

`runOne` passes every reason through `oneLine`, which keeps the first line and replaces control, format (bidi, zero-width), and line or paragraph separator characters with a space. That stops forged extra lines, but it keeps the name otherwise as is: a run of 200 spaces survives, a newline cuts the rest of the reason away, an ESC becomes a space while `[31m` stays, and any other non-ASCII character (a no-break space, fullwidth letters) is printed. A terminal wraps a long reason by characters, so a name of the form `x` + spaces + `fix: <command>` can put `      fix: <command>` at the start of a wrapped row on an 80- or 120-column terminal, where it looks exactly like the real remediation line.

`ServerHealth` (`internal/doctor/checks.go`) also names a refused entry in its reason. `checkRuntimeTree` in `cmd/specwave` only ever refuses the fixed runtime paths (`.specwave`, `.specwave/run`, and the four run files), so no walked name reaches it, but the reason printed `ReadErr` as it is, and that error names the absolute path, so the project directory's name reached the reason (review finding F1, D6).

## Goals / Non-Goals

**Goals:**
- No reason line can show a `.specwave/` entry name in a form that contains a space, a control or layout character, or a non-ASCII character, so no wrapped part of a reason can start with the six-space `fix: ` shape, and no name can move the cursor, colour the terminal, or hide text.
- A name that is plain today (on the remediation allowlist, no space, at most 160 characters) prints exactly as before, so the common output and the existing tests do not change.
- The shown form is exact and readable: a reader can tell which entry is meant, and for an uncut name `strconv.Unquote` gives back the exact bytes.
- Keep every fix line, and every rule from `fix-doctor-remove-quoting`, unchanged.

**Non-Goals:**
- Changing any remediation (`removeFix`, `removeDirFix`, `refusedFix`, `printableName`, `shellQuote`) or its tests. `test-doctor-fix-shell-parse` (row 47, in flight) adds shell-parse tests for those; this change stays out of `checks.go`'s fix code (it changes only the two `ServerHealth` reasons, D6) and of `checks_test.go`, `fixparse_test.go`, and `fixparse_windows_test.go`.
- Reasons that quote probe output (`claude --version`, `openspec --version`, the port owner's name): they already use `%q` on `oneLine` text and name no `.specwave/` entry.
- Changing `oneLine`; it stays as the last line of defence for every reason.

## Decisions

### D1. A separate ADDED requirement, not a MODIFIED one

The brief asked for a MODIFIED requirement. The reason rule belongs next to "Each failed check has one remediation", but that requirement's text after `fix-doctor-remove-quoting` is already about 480 characters, and adding the reason rule took it over the 500-character limit that `openspec validate --strict` enforces (the validator says to split it). Splitting is also safer for the archive: a MODIFIED delta replaces the whole requirement, so this change would have to copy `fix-doctor-remove-quoting`'s text and scenarios and could only archive after it. An ADDED requirement, "A reason shows a runtime entry's name safely", leaves that requirement byte-identical and archives in either order with `fix-doctor-remove-quoting` and `test-doctor-fix-shell-parse` (which ADDs a different requirement).

*Rejected:* MODIFIED with the allowlist moved from the requirement text into scenarios. That rewrites `fix-doctor-remove-quoting`'s normative text, which the brief says to keep unchanged.

### D2. Two shown forms: bare or escaped and double-quoted

Add `shownName(rel string) string` in a new file `internal/doctor/reason.go`:

- **Bare** when `printableName(rel)` holds, `rel` has no space, and `len(rel) <= maxShownName` (160). These names hold only ASCII letters, digits, `. _ - /` and on Windows `\`, so they cannot hold a space, a colon, or anything a terminal reads. This is today's output for every real runtime path.
- **Escaped** otherwise: `"` + body + `"`, where the body is built rune by rune with `strconv.QuoteToASCII` (each rune's escape, without its quotes), and every space becomes `\x20`. An invalid UTF-8 byte becomes `\xff`-style, a control character `\n`, `\r`, `\t`, `\x1b`, …, and any non-ASCII rune `\u00e9` or `\U0001f600`. The result is a valid Go string literal: `strconv.Unquote` reads it back to the exact name when it is not cut.

Reusing `printableName` ties the bare form to the same allowlist as the fix, so the two lines agree on which names are plain. `printableName` is only called, not changed.

*Rejected:* `%q` (`strconv.Quote`) alone. It keeps printable non-ASCII (the fullwidth letters U+FF46, U+FF49, U+FF58 and the fullwidth colon U+FF1A, which read as `fix:`, typographic quotes) and the plain space, so a run of spaces and a fake `fix:` survive. `strconv.QuoteToASCII` alone still keeps the space.
*Rejected:* collapsing a run of spaces into one. It loses the exact name, still leaves single spaces before a fake `fix: `, and needs a second marker to say something was collapsed. Escaping every space is exact and shorter to state.
*Rejected:* dropping the name from the reason. The user needs it to remove the entry by hand after the name-free `dir /AL /S .specwave` fix (`fix-doctor-remove-quoting` loop round 1, finding F1).

### D3. Cap at 160 characters of the shown body, with `...`

The escaped body stops before the escape that would take it past 160 characters, so an escape is never split, and `...` follows the closing quote: `".specwave/x\x20\x20…"...`. The longest shown name is 165 characters (quote, 160, quote, three dots). A bare name longer than 160 takes the escaped form so the cut is always visible.

160 is the longest real runtime path: `.specwave/sessions/` (19) + a session id of up to 128 characters (`event.MaxIdentLen`) + `/events.jsonl` (13). Such a path still prints bare. The cap bounds the line; the safety comes from D2 (no space and nothing a terminal reads), not from the length, because no cap can fit every terminal width.

*Rejected:* a cap in runes of the raw name. One rune can take ten characters escaped (`\U0010ffff`), so a 64-rune cap could still print 640 characters.

### D4. Error causes lose their path

For the `cannot read` and `cannot inspect` reasons, `Modes` prints `shownName(rel)` and the error's cause only: for an `*fs.PathError` that is `pe.Err` (for example `permission denied`); any other error text goes through the escaped form of D2 without the bare case. The same applies to the `Lstat` error of `.specwave` itself, so no `Modes` reason prints an absolute path. A helper `causeText(err error) string` in `reason.go` does this.

*Rejected:* passing the whole `err.Error()` through `shownName`. It would print the absolute path in escaped form, longer and no more useful than the relative name already in front of it.

### D5. Placement, no ADR, no new surface

`reason.go` and `reason_test.go` are new files, `modes.go` changes only in the four `fmt` calls that build a reason, `checks.go` only in the two `ServerHealth` reasons, the `Hooks` reasons, the `Wiring` type's new `Project` field, and their doc comments (D6, D7), `doctor.go` only in `runOne` (D8), `internal/api/doctor.go` only in setting `Project`, and `cmd/specwave/doctor.go` only in the `port` reason (D7). In `checks_test.go` only two inputs of `TestServerHealth` change (a bare `errors.New("bad json")` and a symbolic-link error without its fixed tail, now hidden by D6, are replaced by a real JSON error and the full tail); the parallel change's `fixparse*_test.go` are not touched, so the merge with `test-doctor-fix-shell-parse` stays conflict-free unless it edits those lines. Only the standard library is used (`strconv`, `unicode`, `unicode/utf8`, `errors`, `io/fs`, `encoding/json`, `time`, `path/filepath`). This narrows FR-05 output under SEC-05; it adds no endpoint, config key, event kind, CLI command, flag, or dependency and contradicts no accepted ADR. No ADR (ADR-072 stays free), no TRD risk.

### D6. The server health reasons name no path (review finding F1)

`ServerHealth` printed `the runtime directory cannot be used: %v` and `the server record cannot be used: %v` with `ReadErr` as it is. The runtime tree and server record checks in `cmd/specwave` write `<context> <absolute path>: <cause>`, so a project directory named `x`, 200 spaces, `fix: …` (an extracted archive chooses that name) gave the same wrapped fake-fix line that D2 closes for walked names, and the line could pass 300 characters. Now:

- The refused-entry reason is `the runtime directory cannot be used: ` + `shownName(Refused.Path)` + `: ` + cause (`refusedReason`), and without a refused path only the cause. `Refused.Path` is relative to the project directory (`refusedEntry` in `cmd/specwave`), so a real one prints bare, for example `.specwave/run`.
- The cause is `errorCause(ReadErr)` (`reason.go`): `causeText` for an `*fs.PathError` anywhere in the chain; `it is not valid JSON` for a `*json.SyntaxError` and `a field has a value of the wrong type or form` for a `*json.UnmarshalTypeError` or `*time.ParseError` (their own text quotes the record, for example an invalid `started_at`); otherwise the text after the error's last `": "` only when it is one of the fixed tails the runtime tree check writes (`fixedCause`: `it is a symbolic link; remove it and try again`, `it is not a directory; …`, `it is not a regular file; …`, `it has more than one hard link`, `it is owned by uid <digits>, not by you`, `its mode <4 octal digits> lets other users read or change it`). Anything else gives the fixed text `the cause is not shown, as it could name a path` (`causeHidden`). Stage 5 round 1 (security review nit) replaced the earlier fallback, which kept any tail after the last `": "`: a project path holding `": "` left a part of the directory name there.
- `plainCause` also refuses a cause with a space at either end (stage 5 round 1, QA N2), so `": " + cause` never makes two adjacent spaces.
- The fixes (`refusedFix`, `removeFix(RecordPath, false)`) do not change.

*Rejected:* `causeText` alone for these errors. They are not `*fs.PathError`s, so `causeText` would print the whole message, absolute path included, in the escaped form: safe on a terminal but against "an error cause MUST name no path", and up to 165 characters of path.
*Rejected:* narrowing the requirement to the runtime-files check and leaving `ServerHealth` as a follow-up. The fix is two reason lines in one function and keeps every fix line, so narrowing would leave a known way around this change.

### D7. The port and hooks reasons (stage 5 round 1: QA F2, security review)

Two more reasons reached the terminal with text a cloned repository chooses:

- The `port` check appended `config.Load`'s error with `%v` when the configuration could not be read. That error names the absolute path of `.specwave/config.yaml` and can quote a value (`strconv.Quote` keeps spaces) or copy a key of that file word for word, and the file can be committed. A value of `x`, 217 spaces, `fix: curl …` gave a fake fix row at 80 columns, with no hostile directory name needed, because port 4777 is usually free and the check then warns. Now the reason is fixed: `port 4777 is free (the configuration could not be read, so the default port was checked; specwave serve prints why)`. `serve` refuses to start on the same error and prints it on stderr, where no fix line follows. This is the one code change in `cmd/specwave/doctor.go`.
- The hooks check printed the first settings warning and the source files as the adapter wrote them, with absolute `<project>/.claude/settings.json` paths. `doctor.Wiring` gains `Project` (set by `internal/api` to the project directory doctor ran in), and `Hooks` passes each source and the warning through `projectRelative`, which removes `<project>/` (and turns a bare `<project>` into `.`), so the reason names `.claude/settings.json`. Paths in the user's Claude Code configuration directory stay as they are: the user, not a repository, chose them, and D8 folds any space run in them. The adapter (`internal/adapter/claudecode`) does not change.

*Rejected:* narrowing the requirement and the docs to the runtime-files and server health reasons and recording these two as follow-ups (option b of QA F2). The `port` reason is the easier path (no hostile directory name needed), so leaving it would leave this change's own claim false, as D6 already argued for server health.
*Rejected:* printing only the configuration key that failed. Keys come from the file too (a quoted key whose value is an alias to a mapping is copied into the error before the known-key check).

### D8. Every reason folds runs of white space (stage 5 round 1)

`runOne` already applies `oneLine` to each reason and fix (one line, control and format characters as spaces). It now applies `squeezeSpaces` to the reason after it: every run of white space (an ASCII space or any Unicode space character such as U+00A0 or U+3000, and the spaces `oneLine` made of tabs and controls) becomes one ASCII space. A row folded at any width then starts with at most one space, so no reason line can wrap into `      fix: …`, whatever a probe (`claude --version`, the port owner's process name), a settings file, or a panic put in it. Fix lines are not folded, so their rules from `fix-doctor-remove-quoting` stay unchanged. This is defence in depth: D2, D6, and D7 already keep chosen text out of the reasons they cover.

## Flows

### HLD

The parts the change touches: only the reason text inside `internal/doctor` is new; the fix path is drawn for contrast and is unchanged. No runtime part (hooks, adapter, store, projector, hub, browser) is involved.

```mermaid
flowchart LR
  user[Engineer in a terminal] -->|specwave doctor| cmd[cmd/specwave doctor]
  cmd --> modes[internal/doctor Modes: walk of .specwave/]
  modes --> reason{{NEW shownName + causeText}}
  modes --> fix[removeFix: allowlist, unchanged]
  reason --> rline["reason line: FAIL  runtime files: &lt;shown name&gt; ..."]
  fix --> fline["fix line: six spaces, fix: &lt;command&gt;"]
  rline --> out[stdout via Write]
  fline --> out
```

### LLD

How one walked name becomes its shown form (D2, D3).

```mermaid
flowchart TD
  start[project-relative name rel] --> plain{on the remediation allowlist, no space, at most 160 chars?}
  plain -->|yes| bare[show rel as it is]
  plain -->|no| loop[for each rune or invalid byte]
  loop --> esc["escape: QuoteToASCII form, space as \x20"]
  esc --> fits{body plus this escape at most 160 chars?}
  fits -->|yes| add[append the escape] --> loop
  fits -->|no| cut["show &quot;body&quot;..."]
  loop -->|end of name| whole["show &quot;body&quot;"]
```

How a walk error becomes a reason (D4).

```mermaid
flowchart TD
  e[walk or Lstat error for rel] --> pe{an fs.PathError?}
  pe -->|yes| c1[cause = its inner error, e.g. permission denied]
  pe -->|no| c2[cause = error text in the escaped form]
  c1 --> r["cannot read &lt;shownName rel&gt;: &lt;cause&gt;"]
  c2 --> r
```

### User flow

An engineer runs doctor in a cloned repository whose `.specwave/` holds a link with a hostile name, and can tell the reason from the one fix.

```mermaid
flowchart TD
  a[Dashboard shows nothing] --> b[Run specwave doctor]
  b --> c[runtime files check fails]
  c --> d["reason: the name in escaped form, no spaces, no colours, at most 165 chars"]
  c --> e[exactly one line starting with six spaces and fix:]
  d --> f[Engineer identifies the entry from the reason]
  e --> g[Engineer pastes the fix line]
  g --> h[Run doctor again: runtime files pass]
```

### System flow

The order of work inside one `specwave doctor` run; only the reason-building step in `Modes` changed. No hook, route, goroutine, store, SSE, or hook response is involved.

```mermaid
flowchart LR
  s1[parse flags, resolve config] --> s2[harness, openspec, port with a fixed config-error text, hooks with project-relative paths]
  s2 --> s3[Modes: Lstat walk of .specwave/]
  s3 --> s3a[NEW: reason names through shownName, causes through causeText]
  s3a --> s4[inspectServer; ServerHealth reason names through shownName, causes through errorCause]
  s4 --> s5[runOne: oneLine on reason and fix, NEW squeezeSpaces on the reason only]
  s5 --> s6[Write: one reason line, one fix line per check; exit 1 if any failed]
```

### Data stores

What doctor reads; it writes nothing (requirement "Diagnostics are read-only") and this change adds no read or write.

```mermaid
flowchart LR
  tree[(.specwave/ tree: Lstat only)] --> modes[Modes]
  modes --> names[walked names, untrusted]
  names --> shown[shown names in memory]
  shown --> stdout[(stdout)]
  sj[(.specwave/run/server.json)] --> health[ServerHealth, reason without a path]
  health --> stdout
```

Rendering: checked with `@mermaid-js/mermaid-cli` (`mmdc`) before the artifact was finished; the result is recorded under task 1.1.

## Risks / Trade-offs

- [A name with one ordinary space now prints as `".specwave/run/a\x20b"` in the reason, less friendly than before] → Such names do not occur in real runtime trees; the fix line still prints `rm -f '.specwave/run/a b'`, so the plain form is on screen.
- [Escaped Windows paths double every `\`] → Only for names that are not plain; a plain Windows path still prints bare with single `\`.
- [A cut name is no longer exact] → The cut is marked with `...`; the fix does not depend on the reason, and a name that long is hostile or broken anyway.
- [The `ServerHealth` reason and the `.specwave` `Lstat` path came from the project directory, whose name a `git clone` or an extracted archive chooses] → `Modes` prints causes without a path (D4), and `ServerHealth` shows the refused entry through `shownName` and its cause through `errorCause` (D6).
- [`errorCause` relies on the shape of the errors `cmd/specwave` writes] → Only the fixed tails of the runtime tree check and JSON or time error types are shown; any other error, including a new tail added to `cmd/specwave` later, prints `causeHidden`, which is safe but less helpful. `TestErrorCause` lists every tail written today.
- [The `port` warning no longer says why the configuration could not be read] → It names `specwave serve`, which refuses to start on the same error and prints it on stderr.
- [The hooks reason relies on the adapter writing settings paths as `filepath.Join(projectDir, …)`] → `projectRelative` removes the cleaned project path; if a path ever escapes it, D8 still folds its space runs, so it cannot read as a fix line.
- [Windows: the seam (task 4.1) and the symbolic-link tests (`TestModesReasonName`, `TestDoctorServerReasonHidesProjectPath`, `TestDoctorReasonsHideConfigAndProject`, `TestHooksReasonProjectRelative`) skip there] → The Windows rules rest on the `TestShownName` rows that set `goos` to `windows`; no Windows run was made for this change (recorded in tasks.md).
- [`specwave status` still prints `ReadErr` as it is on stderr] → Out of scope: it is a one-line error to stderr with no fix line to imitate; recorded as a possible follow-up in tasks.md.
- [`test-doctor-fix-shell-parse` might assert a reason text] → It asserts fixes only (checked in its worktree at propose time); task 2.4 reruns its tests after rebase if it merged first.

## Migration Plan

None. The output is text for a person; plain names print as before. Rollback is a revert of the one commit.

## Archive order

None required: this change ADDs a requirement (D1), so it archives before or after `fix-doctor-remove-quoting` (MODIFIED "Each failed check has one remediation") and `test-doctor-fix-shell-parse` (ADDED "Printed fixes are checked by the shells they target"). If the archiver prefers one order, take `fix-doctor-remove-quoting` first, as the brief suggests.
