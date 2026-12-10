## ADDED Requirements

### Requirement: File target of file-writing tool calls
For `PreToolUse`, `PostToolUse`, and `PostToolUseFailure` of `Edit`, `Write`, `MultiEdit`, and `NotebookEdit`, the adapter SHALL write the target path as payload key `file`. `file` is a content key: masked by redaction, replaced by `file_hash` and `file_len` with capture off, and absent when the input names no path. Other tools SHALL carry no `file`. The hook response MUST NOT change (FR-30, SEC-06, TRD §9).

#### Scenario: Edit names its file
- **WHEN** a `PostToolUse` for `Edit` with `tool_input.file_path` `/r/src/app.ts` is normalized with capture on
- **THEN** the `tool.post` event's payload has `file` `/r/src/app.ts`

#### Scenario: Notebook edit
- **WHEN** a `PreToolUse` for `NotebookEdit` with `tool_input.notebook_path` `/r/nb.ipynb` is normalized with capture on
- **THEN** the `tool.pre` event's payload has `file` `/r/nb.ipynb`

#### Scenario: Capture off
- **WHEN** capture is off, a hash key is configured, and a `PostToolUse` for `Write` is normalized
- **THEN** the payload has `file_hash` and `file_len` and no `file`

#### Scenario: Other tools
- **WHEN** a `PostToolUse` for `Read` or `Bash` is normalized
- **THEN** its payload has no `file`, `file_hash`, or `file_len`

#### Scenario: Hook response unchanged
- **WHEN** a `PostToolUse` for `Write` is posted to `POST /v1/hooks/claude-code`
- **THEN** the response is `200` with `{}` or an empty body, as for any other tool hook, and MUST NOT contain `updatedInput`, `continue`, or a permission decision
