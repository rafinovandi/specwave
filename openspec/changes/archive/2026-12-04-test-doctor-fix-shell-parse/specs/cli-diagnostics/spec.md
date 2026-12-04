# Spec Delta

## ADDED Requirements

### Requirement: Printed fixes are checked by the shells they target
The remove commands doctor prints for a refused `.specwave/` entry SHALL be checked by an automated test. The test parses each command, without running it, in every installed shell it targets: `sh`, `dash`, `bash`, `zsh`, and fish for the POSIX fixes, and `cmd.exe`, Windows PowerShell 5.1, and PowerShell 7 for the Windows fixes. Each MUST parse as exactly its intended words, with a named entry as one word (FR-05, SEC-05).

#### Scenario: A named entry with a space stays one word on POSIX
- **WHEN** the remediation for a refused symbolic link `.specwave/run/a b` is `rm -f '.specwave/run/a b'` and the check parses it in each installed shell among `sh`, `dash`, `bash`, `zsh`, and fish
- **THEN** each of them yields exactly the words `rm`, `-f`, and `.specwave/run/a b`, exits 0, and writes nothing to stderr

#### Scenario: A named entry with a space stays one word on Windows
- **WHEN** the remediation for a refused directory `.specwave\a b` is `rmdir /S ".specwave\a b"` and the check parses it in `cmd.exe`, Windows PowerShell 5.1, and PowerShell 7
- **THEN** each of them yields exactly the words `rmdir`, `/S`, and `.specwave\a b`

#### Scenario: A name off the allowlist gets a name-free fix that also parses
- **WHEN** a refused entry's name holds a character off the allowlist, for example `it's`, `x\'`, `a"b`, `%PATH%`, or the typographic quote U+201C
- **THEN** its remediation does not contain the name, and each target shell yields exactly the words of the name-free fix: `find`, `.specwave`, `!`, `-type`, `d`, `!`, `-type`, `f`, `-exec`, `rm`, `-f`, `{}`, `+` for a POSIX link, `ls`, `-laR`, `.specwave` for a POSIX directory, and `dir`, `/AL`, `/S`, `.specwave` on Windows

#### Scenario: The check runs no remove command
- **WHEN** a POSIX shell or `cmd.exe` parses the remediations in a temporary directory that holds an entry at every path they name
- **THEN** every one of those entries is still there afterwards

#### Scenario: A command hidden after the name fails the POSIX check
- **WHEN** a POSIX shell parses the control line `rm -f .specwave/a; rm -f .specwave/b`, which carries a second command after the name
- **THEN** the shell cannot start `rm`, because no program is reachable, so it exits non-zero with a message on stderr, the check reports the line as failed, and `.specwave/b` is still there

#### Scenario: The check sees a split word
- **WHEN** the check parses the control line `rm -f .specwave/a b` in a POSIX shell, or `del .specwave\a b` in `cmd.exe` or PowerShell, where the name is not quoted
- **THEN** that shell yields the name as two words, `.specwave/a` and `b`, or `.specwave\a` and `b`

#### Scenario: A shell that is not available is skipped by name
- **WHEN** a target shell is not available, for example fish where it is not installed or `cmd.exe` outside Windows
- **THEN** the check reports that shell as skipped with its name and the reason, and the available shells still run
- **AND** CI never downloads or installs a shell for the check, so fish (GPL-2.0, not preinstalled on the runners) is not covered in CI (ADR-040)

#### Scenario: CI requires the Windows shells
- **WHEN** the Windows CI job runs the check and its `cmd.exe`, Windows PowerShell 5.1, or PowerShell 7 part is skipped or fails
- **THEN** the job fails
