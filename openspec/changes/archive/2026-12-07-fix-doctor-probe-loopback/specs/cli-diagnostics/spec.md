# Spec Delta

## ADDED Requirements

### Requirement: Doctor reports a server record that names another machine
When `server.json` names a host that the server record rule does not dial, doctor SHALL fail the server health check with the reason `the server record cannot be used: it names a host that is not an address of this machine` and the remove fix the unusable-record rule prints, and MUST NOT send any request or DNS query for that host or print it (FR-05, NFR-10, SEC-01).

#### Scenario: Doctor refuses a record naming another machine
- **WHEN** on POSIX `server.json` is private, names the pid of a running process of this user, a port, and host `169.254.169.254` (not an address of this machine), and the user runs `specwave doctor`
- **THEN** no connection is attempted to that host, the server health line is `FAIL` with the reason above, the next line is `      fix: rm -f .specwave/run/server.json`, the output does not contain `169.254.169.254`, and doctor exits non-zero

#### Scenario: Doctor refuses a host name without resolving it
- **WHEN** `server.json` names host `127.0.0.1.nip.io` and the user runs `specwave doctor`
- **THEN** no name is resolved and no connection is attempted for that host, the server health reason is the one above, and the output does not contain `nip.io`

#### Scenario: Doctor probes a loopback record as before
- **WHEN** this project's server runs on `127.0.0.1` and `server.json` names host `127.0.0.1`, or `0.0.0.0`, and the user runs `specwave doctor`
- **THEN** the server health check passes and names the server's URL on `127.0.0.1`

### Requirement: A reason keeps a path outside the project as it is
When doctor shows a hooks reason relative to the project directory, it SHALL replace the project directory's path only where the next character is a path separator (`/`, and on Windows also `\`) or the end of the text; a path that only begins with the same characters, such as a sibling directory `<project>-claude`, MUST be shown unchanged. That is the only way a reason may hold the project path: as the start of another path (FR-05).

#### Scenario: Sibling path not rewritten
- **WHEN** the project is `/Users/me/work`, a hook wiring warning names `/Users/me/work-claude/settings.json`, and doctor builds the hooks reason
- **THEN** the reason holds `/Users/me/work-claude/settings.json` unchanged, not `.-claude/settings.json`

#### Scenario: Sibling path with Windows separators
- **WHEN** on Windows the project is `C:\Users\me\work`, the hook wiring sources are `C:\Users\me\work-claude\settings.json` and `C:\Users\me\work\.claude\settings.json`, and there is no warning
- **THEN** the hooks reason holds `C:\Users\me\work-claude\settings.json` unchanged and names the second source as `.claude\settings.json`

#### Scenario: Project settings file still shown relative to the project
- **WHEN** the project is `/Users/me/work` and a source is `/Users/me/work/.claude/settings.json`
- **THEN** the hooks reason names `.claude/settings.json`
