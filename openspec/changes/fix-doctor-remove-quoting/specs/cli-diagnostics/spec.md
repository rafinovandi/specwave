# Spec Delta

## MODIFIED Requirements

### Requirement: Each failed check has one remediation
For every failed check, doctor SHALL print the reason and exactly one remediation command, and SHALL exit non-zero (FR-05). A remediation that removes a refused `.specwave/` entry SHALL name it only when its project-relative path does not start with `-`, holds only ASCII letters, digits, `.`, `_`, `-`, `/`, space, and on Windows `\` with no part ending in a space or dot, quoted when it holds a space; any other path MUST get a fix that names no entry, never an escaped name (SEC-05).

#### Scenario: Hooks not wired
- **WHEN** the plugin's hooks are not registered for `PermissionRequest`
- **THEN** doctor reports that check as failed, names the missing event, prints one command that fixes it, and exits non-zero

#### Scenario: Port owned by another process
- **WHEN** port 4777 is held by a process that is not Specwave
- **THEN** doctor names that process and prints one remediation command

#### Scenario: Refused entry with a plain name
- **WHEN** on POSIX `.specwave/run/a b` is a symbolic link and the user runs `specwave doctor`
- **THEN** the runtime-files check fails and its one remediation is `rm -f '.specwave/run/a b'`, which `sh` and fish both read as one argument naming that link, and doctor exits non-zero

#### Scenario: Backslash or quote in a name on POSIX
- **WHEN** on POSIX a symbolic link under `.specwave/` has a name holding a backslash, a single quote, or a double quote (for example `x\'` or `it's`) and the user runs `specwave doctor`
- **THEN** the runtime-files check fails and its one remediation is `find .specwave ! -type d ! -type f -exec rm -f {} +`, the remediation does not contain that name, and doctor exits non-zero

#### Scenario: Typographic quote in a name on Windows
- **WHEN** on Windows a link under `.specwave\` has a name holding a typographic quote (U+2018, U+2019, U+201A, U+201B, U+201C, U+201D, or U+201E) and the user runs `specwave doctor`
- **THEN** the runtime-files check fails and its one remediation is `dir /AL /S .specwave`, the remediation does not contain that name, and doctor exits non-zero

#### Scenario: Trailing space or dot in a name on Windows
- **WHEN** on Windows a refused entry's project-relative path has a part ending in a space or a dot (for example `.specwave\x ` or `.specwave\x.`) and the user runs `specwave doctor`
- **THEN** the one remediation is `dir /AL /S .specwave`, never a `del` or `rmdir` that Win32 would resolve to the neighbouring entry `.specwave\x`, and the remediation does not contain that name

#### Scenario: Name starting with a dash
- **WHEN** on POSIX the project-relative path of a refused link starts with `-`
- **THEN** the one remediation is `find .specwave ! -type d ! -type f -exec rm -f {} +`, never an `rm` that would read the path as an option

#### Scenario: Refused directory with an unprintable name
- **WHEN** the refused runtime entry is a directory whose path fails the allowlist (for example it holds `$`, a backtick, or a non-ASCII letter)
- **THEN** the server health check's one remediation is `ls -laR .specwave` on POSIX and `dir /AL /S .specwave` on Windows, and it does not contain that path
