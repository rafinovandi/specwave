## ADDED Requirements

### Requirement: Files touched per agent
Each agent SHALL hold `files`, the distinct files it has written, in order of first write. A `tool.post` whose payload carries `file` (else `file_hash`) SHALL add that value, cut to 256 code points, unless it is already listed or the list holds 64. `tool.pre` and `tool.fail` SHALL add nothing. The Go and TypeScript reducers SHALL fold `files` identically, and a log without `file` keys SHALL fold to empty lists (FR-30, NFR-07).

#### Scenario: Distinct files in order
- **WHEN** `tool.post` events for agent X carry `file` values `/r/a.go`, `/r/b.go`, `/r/a.go`
- **THEN** X's `files` is `["/r/a.go", "/r/b.go"]`

#### Scenario: Failed and pending writes add nothing
- **WHEN** X has a `tool.pre` with `file` `/r/c.go` followed by a `tool.fail` for the same call
- **THEN** X's `files` does not contain `/r/c.go`

#### Scenario: Capture off
- **WHEN** a `tool.post` for X carries `file_hash` `9f2c…` and no `file`
- **THEN** X's `files` contains `9f2c…`

#### Scenario: List is bounded
- **WHEN** X's completed writes name 70 distinct files
- **THEN** X's `files` holds the first 64 of them and no event fails

#### Scenario: Older log
- **WHEN** a log written before this change, whose tool events carry no `file`, is folded
- **THEN** every agent's `files` is `[]` and every other field is as before

#### Scenario: Golden parity
- **WHEN** the golden session `files-touched` is folded by the Go projector and by the TypeScript reducer, whole, event by event, and from a mid-way snapshot
- **THEN** both produce the same `files` for every agent as `files-touched.state.json`
