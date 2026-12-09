## MODIFIED Requirements

### Requirement: Idempotent start
`specwave serve` SHALL attach to a running server for the same project instead of starting a second process (FR-04). Starts that overlap in one project SHALL be serialized, so that exactly one of them starts a server and the others attach to it, whatever the configured port, `0` included. On a file system that does not support the OS file lock, `serve` SHALL start without it rather than fail.

#### Scenario: Second serve call
- **WHEN** `specwave serve` is run twice in the same project
- **THEN** exactly one server process remains and the second call reports the existing URL and exits 0

#### Scenario: Overlapping starts with port 0
- **WHEN** two or more `specwave serve --detach --quiet --port 0` start at the same moment in one project, as the plugin's `SessionStart` and first-prompt start commands can
- **THEN** every call exits 0 and exactly one server process remains
- **AND** `.specwave/run/server.json` names that process and its `/healthz` answers with its pid

#### Scenario: File system without advisory locks
- **WHEN** `specwave serve` runs in a project whose `.specwave/run/` file system rejects the start lock as unsupported (`ENOTSUP`, `EOPNOTSUPP`, `ENOSYS` or `ENOLCK` on Unix, `ERROR_NOT_SUPPORTED` or `ERROR_INVALID_FUNCTION` on Windows)
- **THEN** it starts the server without the lock, as before the lock existed, and does not exit 1 for the lock
- **AND** a lock file that fails the runtime-file check (SEC-05) still makes it exit 1
