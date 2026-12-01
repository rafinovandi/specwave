# Tasks

## 1. Risk and gates

- [x] 1.1 Record risk level **high**: hub fan-out concurrency and gap-free resume (NFR-02, NFR-05, FR-83); verify the line is filled in at preflight
  - 2026-11-30: high (hub concurrency, resume correctness, token-gated session-data routes, a store change). Final gate needs both QA and security.
- [x] 1.2 Record roles: stage 1 `specwave-go-backend`; stage 2 skipped; stage 3 `specwave-qa-engineer` (10-client load profile, exactly-once resume); stage 4 `specwave-qa-engineer` (SSE seam against a running server with curl); Documentation `specwave-docs-keeper`; stage 5 `specwave-qa-engineer` + `specwave-security-reviewer`; verify each named role reported
  - 2026-11-30: stage 1 `specwave-go-backend` reported (this change's implementation). QA, docs-keeper, and security still to report.
  - 2026-11-30: stage 3 `specwave-qa-engineer` reported: the Stage 3 record at the end of the Review group. Its findings F1 and F2 go to `specwave-go-backend`. The 10-client load profile (4.2) waits for the heavy-test slot. Still to report: stage 4, docs-keeper, and stage 5.
  - 2026-11-30: stage 5 `specwave-qa-engineer` reported. Its verdict is under 7.1 and its record is the Stage 5 QA record at the end of the Review group. In the same session it ran the stage 4 seam check (4.3) on the real binary. Still to report: `specwave-security-reviewer`.
  - 2026-12-01: stage 3 `specwave-qa-engineer` reported on loop round 2 (3.9). Its record is the Stage 3 round 2 record at the end of the Review group. Its findings S1 and S2 are both in tests, fixed in the same round. Still to report on the new snapshot: stage 5 (`specwave-qa-engineer` with the heavy-test slot, and `specwave-security-reviewer`), and the docs-keeper check of the ADR renumbering.
  - 2026-12-01: stage 5 `specwave-qa-engineer` (heavy-test slot) reported on e808a73. Its verdict is under 7.1 and its record is the Stage 5 QA record, round 2, at the end of the Review group. `specwave-security-reviewer`: no verdict recorded in this file when this line was written.
  - 2026-12-01: stage 5 `specwave-qa-engineer` (heavy-test slot) reported on 268ec53, round 3. Its verdict is under 7.1 and its record is the Stage 5 QA record, round 3, at the end of the Review group. Still to report on 268ec53: `specwave-security-reviewer` (no verdict recorded in this file when this line was written).
  - 2026-12-01, finalize: `specwave-security-reviewer` reported ship on 268ec53, as the workflow passed it to the finalize step ("gates returned ship"). Its probe overlay (`secgate-review/overlay.json` and `zz_secgate_planted_meta_test.go` in the session scratchpad, written 05:51, after 268ec53 at 05:41) was run against this worktree. The reviewer's report text is held by the workflow and is not copied into this file. Every named role has now reported: stage 1 go-backend, stages 3, 4 and 5 QA, docs-keeper (6.1–6.4), stage 5 security.
- [x] 1.3 Record skipped stages: stage 2 (no harness payload or OpenSpec output read), e2e browser run (client reconnect ships in `add-ui-live-state`); verify the reasons are written here
  - Stage 2 skipped: the routes read only CrewEvents, the store, and config; no harness field and no OpenSpec output. Browser e2e skipped: no browser surface here (the UI consumes the stream in `add-ui-live-state`); the SSE seam is covered by 4.3.
- [x] 1.4 Record skills: `specwave-invariants`, `specwave-event-model`, `golang-patterns`, `golang-pro`, `golang-testing`; note any missing from the session catalog
  - All five loaded in the stage 1 session, plus `specwave-hook-contract` (for the ingest seam). None missing.
- [x] 1.5 Run preflight: branch `change/add-state-stream-api`, `add-hook-ingest` and `add-api-auth-guard` archived or accepted in flight, `openspec validate add-state-stream-api --strict` passes, `go version` ≥ 1.23, `lsof -i :4777` free, scratch `store.dir`; record the results here
  - 2026-11-30: worktree `.claude/worktrees/add-state-stream-api` on `change/add-state-stream-api` from `origin/main` (d02eccc), clean. `add-api-auth-guard` archived 2026-11-28 (#8); `add-hook-ingest` in flight in parallel, accepted by the orchestrator. `openspec validate --strict`: valid (before and after the artifact edits). `go version go1.24.1 darwin/arm64`. `lsof -i :4777`: nothing. No server run on 4777; tests use `127.0.0.1:0` and `t.TempDir()` stores; the binary test uses a free port and a temp project dir.
  - Artifact fixes at preflight (recorded in proposal Impact and design Context): auth guard already archived; `/v1/sessions` change ids need a `meta.json` field (`event-store` delta); an unknown `Last-Event-ID` gets `resync` instead of a full replay (ARCHITECTURE §8 deviation, ADR-048); hub and live-state method sets aligned with `add-hook-ingest`'s `pipeline.Publisher` and `Pipeline.State`; `ui.language` settings block added (orchestrator scope addition from `add-ui-i18n` 2.3).
  - 2026-12-01, second rebase (stage 1, batch 2): `git fetch origin`; the WIP commit rebased from 6cfc7c5 onto `origin/main` d7a2218 (`add-parent-correlation` #22, `add-context-meter` #23, `add-stage-detection` #24, CI tolerance #21, workflow-run plans #20). Conflicts resolved keeping both sides: `cmd/specwave/ingest.go` (`startIngest(projectDir, paths, cfg, transcripts, logger, pub) (*api.Ingest, *store.Store)`: main's meter formats and stage detector plus this change's `Publisher` and returned store), `cmd/specwave/serve.go` (hub created before `startIngest(…, meterFormats(), logger, events)`), `cmd/specwave/ingest_wire_test.go`, `CLAUDE.md` (main's correlation text plus the live read API and `internal/hub`), `docs/ARCHITECTURE.md` §16. ADRs: main took ADR-043 (correlation), ADR-044 (meter), ADR-045 (stage detection), so this change's ADR is renumbered ADR-046 everywhere it is cited (ARCHITECTURE §4 tree, §6, §8, §16; `CLAUDE.md`; `specwave-event-model`; ROADMAP row 12; proposal; this file from here on; older records below keep the number they had then); numbers unique and in order. Enricher order unchanged from main (stage detector → correlator; `TestEnricherOrderStageBeforeCorrelator` passes). The correlator's derived events and the meter's `usage.tokens` reach the hub through the pipeline `Publisher` (the meter's observer wraps the hub). `zz_qagate_streams_load_test.go` now allows for derived events in its FR-11 counts, as main's `TestHookLoad_NFR01` does (it failed "708 events in the logs, 600 accepted" before). `GOTOOLCHAIN=go1.27.4` `go version go1.27.4 darwin/arm64`; `openspec validate add-state-stream-api --strict`: valid; `lsof -i :4777`: nothing; no server started (tests use `127.0.0.1:0` and temp stores). Load average 7.6–16.9 during the runs.
  - 2026-12-01, third rebase (CI follow-up, `specwave-go-backend`): onto `origin/main` `acb663d` (`add-npm-launcher` #26, which took ADR-046; spike #28). Conflicts: `CLAUDE.md` "Merged so far" (main's npm-launcher sentence kept, this change's live read API sentence added, the stale "no reader until `add-state-stream-api`" clause dropped) and `docs/ARCHITECTURE.md` §16 (both rows ADR-046). This change's ADR is now ADR-048 (ADR-047 is reserved for `add-openspec-reconciler`): §16 row after ADR-046, §4 tree `hub/`, §6 hub bullet, §8 stream paragraph, `CLAUDE.md` `internal/hub`, `specwave-event-model` Pipeline, ROADMAP row 12, proposal, and this file (the second-rebase record above keeps the number it had then). The ADR-046 references that remain all mean the npm launcher.
  - Mermaid: the six design diagrams render with `@mermaid-js/mermaid-cli` (`mmdc` from the npx cache).
  - 2026-11-30, rebase (stage 1 rerun): uncommitted stage 1 work committed as one WIP commit, `git fetch origin`, rebased onto `origin/main` 6cfc7c5 (`add-hook-ingest` merged as #19, with `add-secret-redaction` #18 and the release pipeline #17). Conflicts resolved keeping both sides: `cmd/specwave/serve.go` (main's `startIngest` and `newHTTPServer` plus this change's hub and `RegisterOnShutdown`), `internal/api/api.go` (hook endpoint and session-data package docs; `Options.Ingest` beside `Hub`, `Store`, `Live`), `internal/api/api_test.go` (route list with the hook route and the three read routes), `internal/api/race_on_test.go` (both comments), `internal/archtest/archtest.go` (`EventOnly` keeps `internal/redact` and adds `internal/hub`), `docs/ARCHITECTURE.md` §16 (ADR-038…042 from main, then this change's ADR-043; the highest ADR on the base is ADR-042, so no renumbering, numbers unique and in order). `openspec validate add-state-stream-api --strict`: valid. `GOTOOLCHAIN=go1.27.4`: `go version go1.27.4 darwin/arm64`. `lsof -i :4777`: nothing. Load average at the test runs 9.4–30 (emulator and Colima VM running).

## 2. Hub

- [x] 2.1 Implement `internal/hub` with per-session client registry, bounded buffers (256), non-blocking publish, and slow-client eviction; verify with a test where one client never reads
  - `internal/hub/hub.go`, `doc.go`; `internal/hub` added to `archtest.EventOnly`. `TestSlowClientEvicted_NFR05` (1,000 events, one client never reads: evicted, the other gets all 1,000 in order), `TestConcurrentUse` (4 publishers, 8 churners, `-race`), `TestPublishWithPipelineData`, `TestEncode`, `TestSessionSwitchClosesFollowers`, `TestClose`. `go test -race ./internal/hub`: ok, coverage 99.1%. `BenchmarkPublish10Clients`: 3.1 µs/op with the pipeline's line (1 alloc), 6.9 µs/op when the hub encodes (loaded host, load average ~60).
- [x] 2.2 Add viewer count and change notification; verify connect/disconnect counting test
  - `Viewers()`, `ViewerState() (n, changed)`. `TestViewerCount` (hub), `TestStreamViewerCount` (two HTTP clients, one leaves: 1).

## 3. Endpoints

- [x] 3.1 Implement `GET /v1/state` with snapshot via the session goroutine and `?session=` for recorded sessions (fold from store); verify 200 and 404 cases
  - `internal/api/live.go`: `api.LiveStates` (`State(ctx, id)`, matches `add-hook-ingest`'s `Pipeline.State`), fold from the store otherwise. `TestState_FR83` (current, named open, named closed, empty param, unknown 404, invalid id 404, over-long id 404, empty projection with nothing recorded), `TestStateCurrentFollowsSessionStart`, `TestStatePrefersLiveSnapshot`, `TestStateMatchesGoldenFold` (`testdata/sessions/single-agent` served equals its `state.json`), `TestStateWithoutStore`, `TestStoreErrorsGive500`.
- [x] 3.2 Implement `GET /v1/stream` framing (`id`, `event: crew`, `data`), flush per frame, `: ping` every 15 s; verify with an httptest client and fake clock
  - `internal/api/stream.go`. `TestStreamLiveEvent_G3` (headers, frame, data round-trips, < 1 s), `TestStreamPing` (fake ticker: interval 15 s, two pings, ticker stopped on disconnect).
- [x] 3.3 Implement gap-free `Last-Event-ID` resume (subscribe, replay, dedupe) and the `resync` event past 10,000 events; verify with a test that ingests during replay and checks exactly-once delivery
  - `TestStreamResumeAfterGap_FR83` (11–15 then live 16, once each), `TestStreamResumeIngestDuringReplay_FR83` (3 events between subscribe and replay land in log and buffer, 4 during the replay land in the buffer only: all received once, in log order), `TestStreamResumeClosedSession`, `TestStreamResync` (unknown, malformed, other session's id, unknown session → `unknown_id`; limit + 1 → `behind`; exactly the limit replays; current-session change → `session` while a `?session=` client continues), `TestStreamResyncWithoutStore`, `TestStreamResumeStoreErrors`. Store side: `Store.Has` (`TestHas_FR83`, `TestHasDegradedSessionReadsDisk`, `TestHasClosedSessionWithoutLog`, `TestHasAfterSessionClosed`).
- [x] 3.4 Implement `GET /v1/sessions`; verify with a two-session fixture
  - `TestSessions` (two sessions, counts 4 and 2, `change_ids` `["add-b","add-a"]` and `[]`, `current` on the latest started, every field present). Store side: `Meta.ChangeIDs` (`TestMetaChangeIDs`, `TestMetaChangeIDsCap`, `TestMetaCopyIsIndependent`).
- [x] 3.5 Apply the token guard to all three routes (`?token=` on stream only); verify 401 contract tests
  - Registered `GET /v1/state` and `GET /v1/sessions` `TokenRequired`, `GET /v1/stream` `TokenOrQuery` (`TestNewHandlerRoutes`). `TestLiveRoutesRequireToken_SEC02` (missing, wrong, query-only tokens → 401 `{"error":"unauthorized"}` with `WWW-Authenticate: Bearer`, no event stream, no viewer subscribed, store event count unchanged). Auth-guard follow-up on the real binary: `TestBinaryLiveRoutesRequireToken` (`cmd/specwave`; seven 401 cases, 200 with the token, no `events.jsonl` written).
- [x] 3.6 Add the read-only `settings` block (`settings.ui.language`: `en`, `id`, or `""` for `auto`) to every 200 of `GET /v1/state` (scope addition from `add-ui-i18n` task 2.3, orchestrator decision 2026-11-30); verify with a test per value and the 401 case
  - `StateResponse` embeds `project.State` plus `Settings`. `TestStateSettingsUILanguage` (`en`, `id`, `auto`, empty; current and named session; 401 body without the language). Projection fields unchanged: `TestStateMatchesGoldenFold` compares the body minus `settings` with the golden state. ARCHITECTURE §8 `GET /v1/state` documents the block.
- [x] 3.7 Wire the hub into `serve` and close it on shutdown so open streams do not hold `Shutdown`; verify an open stream ends at `specwave stop`
  - `cmd/specwave/serve.go`: `hub.New`, `api.Options.Hub`, `srv.RegisterOnShutdown(events.Close)`. `TestBinaryLiveRoutesRequireToken`: stop with an open stream ends it and exits in well under 3 s; with the `RegisterOnShutdown` line removed the test fails (stop took 5.09 s).
  - 2026-11-30, after the rebase onto `add-hook-ingest`: `serve` creates the hub before `startIngest`, which now takes the hub as the pipeline's `Publisher` (`api.IngestOptions.Publisher`) and returns the store it opened; `api.Options` gets `Hub`, `Store` (that store, nil when ingest runs without one) and `Live` (`ingest.Pipeline()`). Shutdown order unchanged: `srv.Shutdown` (closes the hub, ends streams), then `ingest.Close` (a closed hub drops what the pipeline still publishes; it is in the log). Compile-time seam checks in `internal/api/hook_stream_test.go`: `(*hub.Hub)` is a `pipeline.Publisher`, `(*pipeline.Pipeline)` is a `LiveStates`. `TestBinaryLiveRoutesRequireToken` passes on the wired binary.

- [x] 3.8 Match the `add-ui-live-state` client contract (orchestrator message 2026-11-30): Bearer on `/v1/state` and `/v1/stream`, `Last-Event-ID: <snapshot cursor>`, `crew` frames, `: ping`, `resync` on unknown id or gap; decide the empty-cursor case; record it in ARCHITECTURE §8 and the spec
  - Decision: a stream without `Last-Event-ID` (or with an empty one) replays the session from its first event, under the same 10,000 limit (`resync: behind`); a session with no log yet starts live. No floor-id cursor, no `?since=`. `TestStreamEmptyCursorReplaysFromStart_FR83` (empty snapshot, 3 events in between, no header and empty header both replay all 3 once; past the limit `resync: behind`; a named session without a log starts live). ARCHITECTURE §8 `GET /v1/stream` and ADR-048, spec scenario "Empty snapshot cursor", design decision. `add-ui-live-state` keeps omitting the header for an empty cursor and applies the replayed events to its empty state.
- [x] 3.9 Implement the user decision of 2026-12-01 (option a, stage 5 finding Q3): a `Last-Event-ID` the log does not hold that equals the pipeline's `cursor` of a session kept only in memory goes live without a replay; record it in the spec, ARCHITECTURE §8, ADR-048, design and proposal; verify with unit and end-to-end tests
  - `internal/api/stream.go` `replay`: when the id is not in the log, `liveCursor` asks `Options.Live`; at the cursor the stream goes live with that id in the skip set. A failed lookup while the pipeline holds the session now gets `resync: unknown_id` (the snapshot does not need the log), so a refused session entry cannot loop on silent closes; a failed lookup for a session the pipeline does not hold still ends the stream for a retry (`TestStreamResumeStoreErrors` unchanged).
  - Tests: `TestMemoryOnlySessionResume_FR83` (`internal/api/stream_memory_test.go`, 10 cases: degraded store, own publish pending, no store, refused entry at the cursor → live with the next event first; behind the cursor, no store behind it, session not in the pipeline, no pipeline, refused entry behind the cursor → `resync` `unknown_id`; failed lookup, session not in the pipeline → closed without a message) and `TestMemoryOnlySessionResumeEndToEnd_FR83` (serve composition, a regular file where the session directory belongs: `/v1/state` cursor not in the log, resume from it goes live and gets the next hook's `tool.pre` once, a stale cursor gets `resync`). `go test -race -count=1 -run 'TestMemoryOnlySession|TestStreamResume|TestStreamResync|TestUnrecorded|TestResume|TestReconnect|TestStreamEmpty' ./internal/api`: ok.
  - 2026-12-01, stage 3 round 2 (S1, S2): `TestMemoryOnlySessionResume_FR83` now has 11 cases. The new one is "ahead of the in-memory cursor", and the three behind cases now use an id older than the cursor. The pending case waits for the snapshot before publishing. `TestMemoryOnlySessionResumeEndToEnd_FR83` was made deterministic: it waits for the pipeline to hold the session, expects a marker frame first, and then expects a `tool.pre` and a `tool.post` once each. It failed 3 of 200 runs before and 0 of 600 after.
  - 2026-12-01, stage 5 round 2 loop (G1, G2): `replay` also goes live when the count read fails without `Last-Event-ID` while the pipeline holds the session (a refused entry or a store unusable since open); a session the pipeline does not hold still closes for a retry. `TestMemoryOnlySessionResume_FR83` now has 14 cases (3 new: no `Last-Event-ID` with a failing count → live when held, closed when not held or with no pipeline). New end-to-end tests on the serve composition: `TestMemoryOnlySessionUnusableStoreEndToEnd_FR83` (the gate probe for the unusable-store cause) and `TestMemoryOnlySessionNoLastEventIDEndToEnd_FR83` (both causes, `?session=` and the current session). See the Review group, Round 1 (stage 5 round 2).
  - Spec: new requirement "Resume of a session held only in memory" (scenario "Session held only in memory"); "Resync instead of an unsafe replay" and its "Unknown id" scenario exclude that cursor. Docs: ARCHITECTURE §6 hub bullet, §8 `GET /v1/stream`, §15 degraded-store row, ADR-048; `internal/hub` package doc; `specwave-event-model` Pipeline; design.md decision and degraded-store risk; proposal Impact. Gap noted in design.md (not changed): a stream without `Last-Event-ID` on a memory-only session starts live, so events between an empty snapshot and the subscribe are not sent (the spec's empty-cursor rule names logged events only).

## 4. Integration

- [x] 4.1 Add an integration test: post a hook fixture, observe the SSE message within 1 s (G3); verify in CI
  - Earlier: `TestStreamLiveEvent_G3` measures append + publish to a real SSE client over TCP (logged 1.4–54 ms on a loaded host).
  - 2026-11-30, after `add-hook-ingest` merged (this change merges second): `TestHookToStream_G3` (`internal/api/hook_stream_test.go`; the serve composition over a loopback socket: `session-start.json` posted, stream without `Last-Event-ID` replays the `session.start`, `pre-tool-use-bash-subagent.json` posted and its `tool.pre` crew frame read within 1 s (logged 1.7 ms, load average 9.4), the published event already in the log (`Store.Has`), `/v1/state` cursor = that id from the pipeline's live state, a second client resuming from the `session.start` id gets the `tool.pre` from the log and the `post-tool-use-bash-subagent.json` frame live, each once). `TestBinaryHookToStream_G3` (`cmd/specwave/integration_live_test.go`; same on the real binary: hook POST to crew frame within 1 s (logged 1.2 ms, load average 9.9), `/v1/state` cursor, `/v1/sessions` lists the fixture session as `current` with its events, `stop` exits). Both run in `go test -race ./...`, which CI runs.
- [x] 4.2 With `specwave-qa-engineer`, add a test with 10 concurrent stream clients during the NFR-01 load profile; verify hook p99 stays < 20 ms (NFR-02)
  - Needs the hook route (`add-hook-ingest`). Hub side measured: `BenchmarkPublish10Clients` 3.1 µs/op; `TestStreamStalledClient_NFR05` publish p99 1.5–3.4 ms without `-race`.
  - 2026-11-30: unblocked (the hook route and `TestHookLoad_NFR01` are on main, and `serve` now publishes into the hub). Left to `specwave-qa-engineer` (stage 3, heavy-test slot); not run in stage 1.
  - 2026-11-30, stage 5 gate (`specwave-qa-engineer`, heavy-test slot): run and passing, but the test is not on the branch.
    - Gap: no committed test puts SSE clients on the hook load. `TestHookLoad_NFR01` builds `NewHandler` without `Hub`, `Store` or `Live`, and its pipeline has no `Publisher`.
    - What the gate ran: its own test, kept outside the worktree and added with `go test -overlay` (session scratchpad `wf-add-state-stream-api/qagate/overlay/zz_qagate_streams_load_test.go`, `TestQAGateHookLoadWithStreams_NFR01_NFR02`).
      - Wiring as in `serve`: the hub is the pipeline's `Publisher`, and the handler gets `Hub`, `Store` and `Live`.
      - Clients: 10 readers, 2 per session with `?session=`, which reconnect with `Last-Event-ID` as `EventSource` does; and one stalled client with a 4 KiB receive buffer that never reads.
      - Load: the `TestHookLoad_NFR01` profile (20 agents, 200/s, a 1 MiB secret-bearing body every second).
    - Command: `env -u CI go test -overlay qagate/overlay.json -count=1 -run 'TestQAGateHookLoadWithStreams_NFR01_NFR02$' ./internal/api -args -hook-load=60s` (strict; load average 10.25 → 8.12). Result: PASS.
      - Hooks: 12,000 requests at 200/s. Round-trip p99 4.04 ms (max 38.3 ms); handler p99 0.87 ms. 0 dropped; 12,000 appended and 12,000 logged.
      - Readers: 24,000 frames. Each reader got exactly its session's log, once each and in order, with 0 reconnects and 0 resyncs. Event to frame: p99 3.05 ms, max 58 ms (G3).
      - Stalled client: evicted (hub `Evicted` 1); the server then closed its connection.
      - Memory: Go resident peak 35.9 MB (NFR-02).
    - Left unticked: the test is not on the branch. To tick, copy that file into `internal/api` unchanged and run it once (Stage 5 QA record, Q2).
  - 2026-11-30, loop round 1 (stage 5, Q2, `specwave-go-backend`): the gate's file is on the branch as `internal/api/zz_qagate_streams_load_test.go` (gate copy sha256 `1fb01bd5…0557`). Three changes, none on the 60 s path: the header comment; `//go:build unix`, since the stalled client's `syscall.SetsockoptInt` takes a `syscall.Handle` on Windows (`GOOS=windows go vet ./internal/api` failed with the file unchanged and passes now); and the stalled-client eviction is asserted only for `-hook-load` of 1 m or more, with a 1 s instead of 15 s read wait when nothing was evicted. Unchanged, the default 3 s `-race` run failed "the stalled client was never evicted": the stalled session got about 120 frames, fewer than the hub's 256-frame buffer plus the socket buffers hold.
    - Run once, default mode (`go test -race -count=1 -run 'TestQAGateHookLoadWithStreams_NFR01_NFR02$' -v ./internal/api`, 3 s, non-strict under `-race`, load 11.1 → 10.7): PASS. 600 requests, round-trip p99 11.7 ms, handler p99 4.0 ms; 0 dropped, 600 logged; 1,200 frames, each reader its session's log once and in order, 0 reconnects. It also passes inside the full `go test -race -count=1 ./...`.
    - The NFR-01 strict figure is the gate's 60 s run above (round trip p99 4.04 ms, handler p99 0.87 ms). It was not rerun on the amended snapshot: this round did not hold the heavy-test slot, and nothing in the round touches the hook path.
  - 2026-12-01, stage 5 gate round 2 (`specwave-qa-engineer`, heavy-test slot), e808a73. Rerun because the hook path moved with the rebase onto d7a2218 (`internal/api/ingest.go`, `cmd/specwave/ingest.go`: correlator, context meter and stage detector in the pipeline). Each run strict (`env -u CI`, no `-race`) and alone:
    - `go test -count=1 -run 'TestQAGateHookLoadWithStreams_NFR01_NFR02$' ./internal/api -args -hook-load=60s` (load 6.93 → 5.13): PASS. 12,000 requests at 200/s; round trip p99 1.58 ms (max 25.8 ms), handler p99 0.60 ms; 0 dropped; 14,048 appended and logged (2,048 derived). Readers: 28,096 frames, 0 reconnects; event to frame p99 2.41 ms (max 47.6 ms). Stalled client evicted (hub `Evicted` 1), its connection closed. Go resident peak 39.8 MB (NFR-02).
    - `TestHookLoad_NFR01 -hook-load=60s` (load 4.95 → 3.20): PASS. Round trip p99 2.18 ms, handler p99 0.73 ms, 1 MiB p99 6.85 ms; 0 dropped; Go resident peak 34.0 MB.
  - 2026-12-01, stage 5 gate round 3 (`specwave-qa-engineer`, heavy-test slot), 268ec53. The hook path, the pipeline, `internal/hub/hub.go` and `cmd/specwave` are byte-identical to e808a73; the stream route moved (G1 arm in `replay`), and the readers of this test go through it, so the test with streams ran again, strict (`env -u CI`, no `-race`) and alone:
    - `api.test -test.run 'TestQAGateHookLoadWithStreams_NFR01_NFR02$' -hook-load=60s` (load 4.97 → 3.88): PASS. 12,000 requests at 200/s (60 of 1 MiB); round trip p50 0.35 ms, p95 0.83 ms, p99 1.53 ms (max 8.15 ms); handler p99 0.63 ms (max 7.72 ms); accepted 12,000, dropped 0; 14,048 appended and logged (2,048 derived), 60 redacted. Readers: 28,096 frames, 0 reconnects; event to frame p50 0.76 ms, p99 2.72 ms (max 44.6 ms). Hub: published 14,048, evicted 1 (the stalled client, during the load), rejected 0; the server closed the stalled connection after 474,248 bytes. Go resident peak 41.9 MB (NFR-02: < 150 MB).
    - Reused, labelled: `TestHookLoad_NFR01 -hook-load=60s` from e808a73 above (the hook path is byte-identical).
- [x] 4.3 With `specwave-qa-engineer`, run `specwave serve` on a scratch store, `curl -N` the stream with a token, post a fixture, and reconnect with `Last-Event-ID`; verify the captured frames show no gap and no duplicate
  - Needs ingest wired into `serve` (store, pipeline publisher).
  - 2026-11-30: unblocked (wired in 3.7). Left to `specwave-qa-engineer` (stage 4); `TestBinaryHookToStream_G3` covers the same path in Go.
  - 2026-11-30, run by the stage 5 gate on the real binary. Script `wf-add-state-stream-api/qagate/seam.sh`, output `qagate/seam.log`: 34 checks pass, 0 fail.
    - Setup: `go build` of b52aabc into the scratchpad, then `serve --port 0 --detach --quiet` from a scratch project dir with a scratch `SPECWAVE_STORE_DIR`. Fixtures went to session `qa-seam-1`. The token was read into a `0600` header file and never printed.
    - Resume, verified: stream A (`curl -N`, no `Last-Event-ID`) got the `session.start`, replayed, then 3 live frames. Three hooks were posted while it was disconnected. Stream B (`Last-Event-ID` = A's last id) got those 3 from the log, then 2 live frames. The log holds 9 events: A = log[:4] and B = log[4:], with 0 duplicates and 0 missing.
    - Unknown `Last-Event-ID`: `event: resync` with `data: {"reason":"unknown_id"}`, no `id:` line, then the stream closed.
    - Token, verified: no token gives 401 `{"error":"unauthorized"}` on all three routes, and a wrong token gives 401. `?token=` gives 401 on `/v1/state` and `/v1/sessions` and 200 on `/v1/stream`.
    - Other checks: a foreign `Origin` gets 403, and no response carries an `Access-Control-*` header.
    - Reads: the `/v1/state` cursor is the last log id, and `settings` is `{"ui":{"language":""}}`. `/v1/sessions` lists `qa-seam-1` as `current` with 9 events. `?session=nope` gets 404.
    - Stop: `specwave stop` with a stream open took 0.04 s and exited 0. The stream ended, the process was gone and the port was released.
    - Keep-alive on the real clock: a stream left idle for 20 s on the binary got one `: ping`. Every server the gate started was stopped; port 4777 was never used.
  - 2026-12-01, stage 5 gate round 2, rerun on e808a73 because the resume path moved since b52aabc. Script `wf2-add-state-stream-api/gate5/seam.sh` (the round 1 script plus section 8), built with `CGO_ENABLED=0 go build -trimpath` into the scratchpad; output `gate5/seam.log`: 41 checks pass, 0 fail.
    - Resume: the log holds 11 events (main's correlator and meter add derived ones); A = log[:5], B = log[5:], 0 duplicates, 0 missing. Unknown id: `resync` `unknown_id`, no `id:` line, closed. Tokens, `?token=`, foreign `Origin` 403, no CORS headers, `/v1/state` cursor and `settings`, `/v1/sessions` (`current`, 11 events), `?session=nope` 404: as in round 1.
    - Section 8, the new requirement on the binary: session `qa-mem-1` with a regular file where its directory belongs. `/v1/state?session=qa-mem-1` gives cursor X, which no log holds. A stream with `Last-Event-ID: X` got no `resync` and no replay. It then got `usage.tokens` (the meter's unavailable event, `reason: unsafe_path`), `tool.pre` and `tool.post`, each once, ids after X and increasing, the last equal to the pipeline cursor read afterwards. X sent again after that gets `resync` `unknown_id` and the stream closes.
    - The first run of section 8 expected exactly `tool.pre` then `tool.post` and failed on the meter's `usage.tokens` frame, which was ingested after X. The check now follows the spec wording (each event ingested afterwards once, in order) and is stricter (the last frame must equal the pipeline cursor). The rerun passed.
    - Stop with an open stream: 0.04 s, exit 0; the stream ended, the process was gone, the port was released.
    - Keep-alive on the real clock: a stream idle for 21 s got one `: ping` (`gate5/ping/`). Every server the gate started was stopped; port 4777 was never used.
  - 2026-12-01, stage 5 gate round 3 on 268ec53 (the stream and sessions routes moved for G1 and G3). Script `wf2-add-state-stream-api/gate5r3/seam.sh`: the round 2 script, with its G1 INFO line turned into checks, plus section 9. Built with `CGO_ENABLED=0 go build -trimpath` into the scratchpad. Output `gate5r3/seam.log` (load 2.60 → 2.47): 62 checks pass, 0 fail.
    - Sections 1–8 pass as in round 2. Resume: the log holds 11 events, A = log[:5] and B = log[5:], 0 duplicates and 0 missing. Unknown id: `resync` `unknown_id`, no `id:` line, closed. Tokens, `?token=`, foreign `Origin` 403, no CORS headers, `/v1/state` cursor and `settings`, `/v1/sessions` (`current`, 11 events), `?session=nope` 404. Memory-only resume at X: no resync and no replay, then `usage.tokens`, `tool.pre`, `tool.post` once each, the last equal to the pipeline cursor. The stale cursor gets `resync`. Stop with an open stream: 0.04 s, exit 0.
    - G1 on the binary: a stream without `Last-Event-ID` on `qa-mem-1` (refused entry) stays open. It then gets the next hooks' `tool.pre` and `tool.post` once each, in order, all after the earlier cursor, the last equal to the pipeline cursor. In round 2 the same request ended with curl exit 0 after 0 bytes.
    - Section 9, G3 and the unusable-store cause on the binary: a second server whose store dir has a regular file where `sessions/` belongs.
      - `/v1/sessions` gives 200 `{"sessions":[]}` three times before a session starts and once after, and `/v1/state` gives 200.
      - After a `SessionStart`, `/v1/state` serves the session the pipeline holds, with its cursor.
      - Two streams go live: one resumed at that cursor with `?session=`, one following the current session without `Last-Event-ID`. Each gets `usage.tokens`, `tool.pre` and `tool.post` once, in order, the last equal to the pipeline cursor.
      - `server.log` has 0 `list sessions` lines. Stop exits 0, the process is gone and the port is released.
    - Reused, labelled: the round 2 keep-alive check on the real clock (21 s, one `: ping`). The live loop and the ping code are unchanged since e808a73, and `TestStreamPing` passed again in this round's race run. Both servers the gate started were stopped; port 4777 was never used.
- [x] 4.4 Document the stream format, resume rules, and the `resync` event in the `internal/hub` package doc, matching ARCHITECTURE §8; verify `go doc`
  - `go doc ./internal/hub` prints the Publishing, Clients and slow-client eviction, Viewer count, and Stream format sections (crew frame, ping, resync reasons). `go doc ./internal/api` names the session-data routes.

## 5. Tests

- [x] 5.1 Run the high-risk scope on the branch: `go vet ./...`, `go test -race ./...`, `pnpm --dir web test` if `web/` exists, Go golden test `go test ./internal/project`, and the NFR-01 load test with 10 stream clients from 4.2; verify counts and p99 are recorded in the Review group
  - Stage 1 runs (2026-11-30, branch only): `go vet ./...` clean; `gofmt -l` empty; `go test -race -count=1 ./...` see the stage 1 report; `make lint WEB_CHECKS=0` ok (licensecheck: 1 module passes). `pnpm --dir web test` and the 4.2 load test not run (no web change; load test needs the hook route).
  - Stage 1 rerun after the rebase (2026-11-30, `GOTOOLCHAIN=go1.27.4`, load average 9.4–30): `go vet ./...` clean; `gofmt -l .` empty; `go test -race -count=1 ./...` all 18 packages with tests ok (`internal/api` 78 tests, `internal/hub` 13, `cmd/specwave` 121; the default 3 s `TestHookLoad_NFR01` ran in its non-strict `-race` mode); coverage with `-race`: `internal/hub` 99.2 %, `internal/api` 96.4 %, `internal/store` 92.6 %. No web change, so no `pnpm` run. The high-risk scope with the 10-client NFR-01 load test stays for stage 3.
  - Stage 3 (2026-11-30, `specwave-qa-engineer`, `GOTOOLCHAIN=go1.27.4`): everything but the load test passes: `go vet ./...` clean, `gofmt -l .` empty, `go test -race -count=1 ./...` 18 packages ok with 609 top-level tests passing and 2 skipped, `make lint WEB_CHECKS=0` ok, and the Go golden tests pass. Counts and load averages are in the Stage 3 record in the Review group. `pnpm --dir web test` was not run because `web/node_modules` is absent. Left unticked for two reasons: the strict NFR-01 load test with 10 stream clients (4.2) runs in the heavy-test slot, and findings F1 and F2 are open.
  - Stage 5 (2026-11-30, `specwave-qa-engineer`, b52aabc, `GOTOOLCHAIN=go1.27.4`): the whole high-risk scope was run on the branch.
    - Static checks: `go vet ./...` exit 0. `gofmt -l .` (go1.27.4 gofmt) printed nothing. `openspec validate add-state-stream-api --strict`: valid. `make lint` exit 0 (licensecheck: 1 module passes; web lint ok).
    - `go test -race -count=1 ./...` (load 11.5 → 22.2): 18 packages ok, 0 FAIL. 614 top-level tests pass and 2 skip (2,716 with subtests). Per package: `internal/api` 84, `internal/hub` 15, `internal/store` 63 (+2 skipped), `cmd/specwave` 121.
    - Web: `pnpm --dir web install --frozen-lockfile --offline` created the gitignored `web/node_modules`. `pnpm --dir web test` then passed: 7 files, 107 tests.
    - Golden parity: only the Go half exists. The TypeScript reducer (`web/src/state`) arrives with `add-ui-live-state`. Go: `TestGoldenSessions`, `TestGoldenLogsAreCanonical`, `TestGeneratedSessionsUpToDate`, `TestGoldenDeterminism`, `TestGoldenStateInvariants` and `TestStateMatchesGoldenFold` pass.
    - Load: NFR-01 strict 60 s passes (Stage 5 QA record). The 10-client load test passes (4.2).
    - Left unticked: the stage 5 verdict is do-not-ship (7.1, Q1), so the scope runs again on the fixed snapshot. The 4.2 test is also not on the branch yet.
  - Stage 3 round 2 (2026-12-01, `specwave-qa-engineer`, `GOTOOLCHAIN=go1.27.4`; e1f5009 plus this round's test edits, amended into it): the scope passes except the strict load run, which was not run.
    - Static: `go vet ./...` exit 0, `gofmt -l .` empty, `GOOS=windows go vet ./internal/api` exit 0, `make lint WEB_CHECKS=0` exit 0.
    - `go test -race -count=1 ./...` on the amended tree (load 19.8 → 269.9): 21 packages ok, 0 FAIL; 771 top-level tests pass and 2 skip (2,472 subtests pass).
    - `pnpm --dir web test`: 7 files, 107 tests pass (no `web/` change).
    - Go golden tests pass. The TypeScript reducer is not on this base.
    - The 4.2 test ran in its default non-strict mode.
    - Left unticked: the strict NFR-01 run with 10 stream clients on the final snapshot belongs to the stage 5 gate's heavy-test slot. The gate's 60 s figures (4.2) are reused until then.

  - Stage 5 round 2 (2026-12-01, `specwave-qa-engineer`, e808a73, `GOTOOLCHAIN=go1.27.4`): the whole high-risk scope passes on the branch.
    - Static: `go vet ./...` exit 0; `gofmt -l .` empty; `GOOS=windows go vet ./internal/api ./internal/hub ./cmd/specwave` exit 0; `make lint` exit 0 (licensecheck: 1 module passes; web lint ok, tokens up to date); `openspec validate add-state-stream-api --strict`: valid.
    - `go test -race -count=1 ./...` (71 s, load 5.87 → 11.81): 21 packages ok, 5 without test files, 0 FAIL. 771 top-level tests pass and 2 skip (`TestCrashHelperProcess`, `TestRecover100kRSS_NFR02`); 2,472 subtests pass. Per package: `internal/api` 109, `internal/hub` 15, `internal/store` 63 (+2 skipped), `cmd/specwave` 123, `internal/pipeline` 32, `internal/project` 42, `internal/archtest` 7.
    - `pnpm --dir web test`: 7 files, 107 tests pass.
    - Golden parity, Go only (the TypeScript reducer `web/src/state` is not on this base): `TestGoldenSessions`, `TestGoldenLogsAreCanonical`, `TestGeneratedSessionsUpToDate`, `TestGoldenDeterminism` and `TestGoldenStateInvariants` pass; `TestStateMatchesGoldenFold` passes.
    - Load: both strict 60 s runs pass (4.2).
    - Left unticked: the stage 5 verdict is do-not-ship (7.1, G1), so the scope runs again on the fixed snapshot.

  - Stage 5 round 3 (2026-12-01, `specwave-qa-engineer`, 268ec53, `GOTOOLCHAIN=go1.27.4` = `go1.27.4 darwin/arm64`): the whole high-risk scope passes on the final snapshot. Ticked on this run.
    - Static: `go vet ./...` exit 0; `gofmt -l .` empty; `GOOS=windows go vet ./internal/api ./internal/hub ./cmd/specwave` exit 0; `make lint` exit 0 (licensecheck: 1 module passes; web lint ok; `src/tokens.css` up to date); `openspec validate add-state-stream-api --strict` (2.2.0): valid.
    - `go test -race -count=1 ./...` (61 s, load 5.02 → 10.27): 21 packages ok, 5 without test files, 0 FAIL. 774 top-level tests pass and 2 skip (`TestCrashHelperProcess`, `TestRecover100kRSS_NFR02`); 2,477 subtests pass. Per package: `internal/api` 112, `internal/hub` 15, `internal/store` 63 (+2 skipped), `cmd/specwave` 123, `internal/pipeline` 32, `internal/project` 42, `internal/archtest` 7.
    - `pnpm --dir web test`: 7 files, 107 tests pass (no `web/` change).
    - Golden parity, Go only, because the TypeScript reducer (`web/src/state`) is not on this base. These pass: `TestGoldenSessions`, `TestGoldenLogsAreCanonical`, `TestGeneratedSessionsUpToDate`, `TestGoldenDeterminism`, `TestGoldenStateInvariants` and `TestStateMatchesGoldenFold`.
    - NFR-01 load test with 10 stream clients, strict 60 s: PASS, round trip p99 1.53 ms, handler p99 0.63 ms, 0 dropped (4.2).

## 6. Documentation

- [x] 6.1 Update ARCHITECTURE §8 `GET /v1/stream` with the `resync` event and 10,000-event threshold; verify with `git diff docs/ARCHITECTURE.md`
  - Drafted by `specwave-go-backend`: §8 `GET /v1/state` (current session, 404, `settings` block), `GET /v1/stream` (resume order, `resync` reasons, eviction, 10 s write deadline, headers, shutdown), `GET /v1/sessions` row (shape), §16 ADR-048. For the docs-keeper to verify.
  - 2026-11-30 docs-keeper: verified against the code. §8 state/stream/sessions text matches `internal/api` (resync reasons, 10,000 threshold, 256 buffer, 10 s deadline); ADR-043 is the highest and follows ADR-042; no duplicate numbers.
- [x] 6.2 Check ARCHITECTURE §6 hub description and TRD §7.2 routes match; verify with the docs-keeper report
  - Known drift for the docs-keeper: §6 Concurrency model says an evicted client "resynchronizes with `/v1/state` on reconnect"; it now resumes from the log with `Last-Event-ID` (resync only past 10,000 events). §9 tree and Metadata bullet: `meta.json` gains `change_ids`.
  - 2026-11-30 docs-keeper: ARCHITECTURE §6 hub bullet amended (resume from the log, resync only in the three cases); §9 tree (`change_ids`), Metadata bullet and `Has` added; §4 hub comment; TRD §7.2 `/v1/state`, `/v1/stream`, `/v1/sessions` rows now match §8. Config key `ui.language` was already in TRD §7.3 and CONFIG.md.
- [x] 6.3 Check `.claude/skills/specwave-event-model` Pipeline section; verify with the docs-keeper report
  - Known drift: Pipeline ("slow client dropped and resyncs from `/v1/state`"), Storage (`change_ids`, `Store.Has`); `specwave-invariants` Structure lists `archtest.EventOnly` without `internal/hub`.
  - 2026-11-30 docs-keeper: `specwave-event-model` Pipeline (resume, not resync) and Storage (`Has`, `change_ids`) fixed; `specwave-invariants` Structure lists `redact` and `hub` in `archtest.EventOnly`, as `internal/archtest` does.
- [x] 6.4 Run the `specwave-docs-keeper` sweep over `docs/`, `README.md`, `CLAUDE.md`, `.claude/skills/specwave-*`; verify its report lists every file as changed or "no drift"
  - 2026-11-30 docs-keeper report. Amended: `docs/ARCHITECTURE.md` (§4, §6, §9), `docs/TRD.md` (§7.2), `CLAUDE.md` (current state, `internal/hub`), `openspec/ROADMAP.md` (row 12), `.claude/skills/specwave-event-model/SKILL.md`, `.claude/skills/specwave-invariants/SKILL.md`. No drift: `README.md` (§3.1 unchanged), `docs/CONFIG.md`, `docs/RESEARCH.md` (no claim checked), `specwave-hook-contract`, `specwave-design-system`, `specwave-openspec-contract`. No ADR reversed. `openspec validate add-state-stream-api --strict`: valid.
  - 2026-12-01 docs-keeper re-sweep after user decision 2026-12-01 (memory-only resume). No drift: `docs/ARCHITECTURE.md` (§6 hub bullet, §8 stream and resync reason, §15 degraded row, ADR-048 all carry the memory-only cursor rule), `docs/TRD.md` (§7.2 rows are summaries and need no change), `README.md` (TRD §3.1 unchanged), `docs/RESEARCH.md` (no claim checked), `docs/CONFIG.md`, `CLAUDE.md`, `openspec/ROADMAP.md` row 12, `.claude/skills/specwave-event-model` (Pipeline states the rule), `specwave-invariants`, `specwave-hook-contract`, `specwave-openspec-contract`, `specwave-design-system`. ADRs unique and ascending (ADR-048 follows main's ADR-045). Spec delta, design.md, and proposal Impact record the decision. `openspec validate add-state-stream-api --strict`: valid.
  - 2026-12-01 Docs loop (round 1), docs-keeper sweep of 7c6b529 (stage 5 fixes G1-G3). No drift: `docs/ARCHITECTURE.md` (§8 stream paragraph and `/v1/sessions` row, §15 degraded-store row, ADR-048 agree with `internal/api` on the memory-only cursor, no-`Last-Event-ID` live case, and the degraded empty listing), `docs/TRD.md` (§7.2 `/v1/sessions` row is a summary; SEC-02 unchanged), `README.md` (TRD §3.1 unchanged), `docs/RESEARCH.md` (no claim checked), `CLAUDE.md`, `openspec/ROADMAP.md` row 12, `internal/hub/doc.go`, `.claude/skills/specwave-event-model` (Pipeline and Storage), `specwave-invariants`. No new endpoint, config key, event kind, or id; no new ADR (G3 is within ADR-048 and the spec's "list recorded sessions"). `git diff --stat -- assets/logo docs/LOGO.md` empty. `openspec validate add-state-stream-api --strict`: valid.
- [x] 6.5 Verify `git diff --stat -- assets/logo docs/LOGO.md` is empty

## 7. Review

  - 2026-11-30: `git diff --stat origin/main -- assets/logo docs/LOGO.md` empty.
- [x] 7.1 Stage 5 gate on one snapshot: `specwave-qa-engineer` and `specwave-security-reviewer` (token on all three routes, query token only on stream, no CORS) both return ship; verify both verdicts are recorded here
  - 2026-11-30, `specwave-qa-engineer` on b52aabc: **do-not-ship**. One blocking finding, Q1: a session id differing only in letter case from a recorded one gets 500 on `/v1/state?session=` instead of 404, and on `/v1/stream` it gets an empty 200 instead of `resync`. The minimum fix is three lines plus one test. Q2–Q5 are follow-ups and do not block. Details are in the Stage 5 QA record below. `specwave-security-reviewer`: no verdict recorded when this line was written.
  - 2026-12-01, `specwave-qa-engineer` on e808a73 (round 2, heavy-test slot): **do-not-ship**. One blocking finding, G1. A session can be held only in memory because the store refused its entry or was unusable at open. A stream without `Last-Event-ID` on such a session ends at once without a message. A client that follows ARCHITECTURE §8 then reconnects the same way and never goes live, although design.md says such a client starts live. The minimum fix is about three lines in `replay` plus one test. G2 and G3 are follow-ups. Details are in the Stage 5 QA record, round 2. `specwave-security-reviewer`: no verdict recorded in this file when this line was written.
  - 2026-12-01, `specwave-qa-engineer` on 268ec53 (round 3, heavy-test slot): **ship**.
    - Every delta scenario passes on this snapshot. G1, G2 and G3 are closed, and G1 and G3 were also checked on the binary.
    - The high-risk scope passes (5.1), and the strict 60 s NFR-01 run with 10 stream clients passes (4.2).
    - No secret-shaped literal is in the diff.
    - Two follow-ups, R3-1 and R3-2, neither blocking; details are in the Stage 5 QA record, round 3. R3-1 is a one-condition fix plus one test case, worth folding into any further loop round.
    - 7.1 stays unticked until `specwave-security-reviewer` records ship on this snapshot. No security verdict was recorded in this file when this line was written.
  - 2026-12-01, `specwave-security-reviewer` on 268ec53: **ship** (reported through the workflow; see 1.2). Both stage 5 verdicts are ship on the same snapshot. The finalize commit 6531fa9 and its amend differ from 268ec53 only in this file (`git diff --stat 268ec53 6531fa9`: `tasks.md` only), so no code moved after the gate.
- [x] 7.2 Record each loop round (finding, owner, what was rerun, what was reused); verify one line per round or "no loop"
  - Round 1 (stage 3 findings, 2026-11-30): closed by `specwave-go-backend`. F1: `hub.Seed` sets the current session only while none is current; `newLiveAPI` (run once by `NewHandler` at `serve` start, before any hook is accepted) seeds it with the newest recorded session (`store.List` order), so the first-published rule applies only when nothing is recorded (`internal/hub/hub.go`, `internal/api/live.go`; design.md "Current session" and the `internal/hub` package doc now say so). F2: `replay` adds a non-empty `lastID` to the skip set (`internal/api/stream.go`). Probes adopted as `TestRestartFirstEventOfOlderSession_FR83` (sessions written by an earlier run, then the handler starts; hook first and stream first: `/v1/state`, `/v1/sessions` and a following stream stay on `s-z-newer`, a later `session.start` of the older session still switches) and `TestReconnectWithInFlightEvent_FR83`; also `TestStartWithNothingRecordedSeedsNothing`, hub `TestSeed` (8 cases) and `TestSeedClosesFollowerWithoutSession`. The scratch probe `TestProbeRestartFirstEventOfOlderSession` still fails as written: it records both sessions after the handler started, which `serve` cannot reach (every event appended after start is published); the adopted test records them before the start, as a restart does. `TestProbeReconnectWithInFlightEvent` passes. Rerun (`GOTOOLCHAIN=go1.27.4`, load 6.3 → 12.8): `go vet ./...` exit 0, `gofmt -l .` empty, `go test -race -count=1 ./...` 18 packages ok, 0 FAIL; the new tests `-race -count=10` pass; coverage `internal/hub` 99.2 %, `internal/api` 96.8 %. Mutants in a scratch copy (`mutate_r1.py`, load 10.0 → 7.1): M1, M15, M16, M21 killed again; new M24 (no seed), M25 (no `lastID` in the skip set), M26 (seed overrides a current session) killed by the new tests only. Binary check on a scratch store and `--port 0`: run 1 records `aaa-older` then `zzz-newer` (`SessionStart` hooks), stop; run 2 gets a `PreToolUse` from `aaa-older` first, then `/v1/state` serves `zzz-newer` and `/v1/sessions` marks only `zzz-newer` current; both servers stopped. Reused: the rest of the Stage 3 evidence; no spec, ARCHITECTURE or TRD text changed.
  - Round 1 (stage 5): closed by `specwave-go-backend` on 2026-11-30, except Q3, which waits for a user decision.
    - Q1 (blocking): new `notRecorded(err)` in `internal/api/live.go` treats `store.ErrNotFound`, `store.ErrInvalidSessionID` and `store.ErrCaseConflict` alike. It is used by `/v1/state` (404) and by both store reads of `/v1/stream` (`Has`: `resync: unknown_id`; count without `Last-Event-ID`: live). `ErrInvalidSessionID` was already a 404 on `/v1/state`, but on the stream a reserved name such as `CON` logged a WARN and closed, like the case variant. Test `TestUnrecordedSessionIDs_FR83` (`internal/api/stream_loop1_test.go`, cases `S1` beside recorded `s1`, and `CON`) checks the 404 body, `resync` `unknown_id` with no `id:` line then close, and a live frame without `Last-Event-ID`. The gate probe `TestQAGateProbeCaseVariantSession_FR83` passes with `-overlay` (it failed on b52aabc). Reverting the `ErrCaseConflict` arm fails the new test (500, and an empty stream).
    - Q2: see 4.2 (ticked).
    - Q3: not changed; a user decision is needed. Both options QA lists change the spec's resync rule ("`Last-Event-ID` not in the session's log" gives `unknown_id`) or move the fix to `add-ui-live-state`. design.md's degraded-store risk now names the loop and says it is open.
  - Round 2 (stage 1, 2026-12-01, `specwave-go-backend`): Q3 closed by the user decision of 2026-12-01 (option a), implemented under 3.9. Rebased onto d7a2218 (1.5). Rerun (`GOTOOLCHAIN=go1.27.4`, load 7.6–16.9): `go vet ./...` exit 0, `GOOS=windows go vet ./internal/api` exit 0, `gofmt -l .` empty, `go test -race -count=1 ./cmd/specwave ./internal/api ./internal/hub ./internal/store ./internal/archtest ./internal/pipeline` all ok (after the qagate FR-11 count fix), `openspec validate --strict` valid. Not run: heavy timing tests (no heavy-test slot), `pnpm` (no web change). Needs again: stage 5 QA and security on the new snapshot (resume path and spec text moved), docs-keeper check of the ADR renumbering.
    - Q4: `docs/ARCHITECTURE.md` §8 eviction paragraph and the §12 `stream.ts` line, `internal/hub/doc.go`, and design.md (eviction decision, flowchart) now say the client reconnects with `Last-Event-ID` set to the last frame it applied, not `EventSource`. The `?token=` rationale ("`EventSource` cannot set headers") is unchanged.
    - Q5: the live loop keeps its skip set until a frame's id sorts after the greatest id the client holds (the last replayed id, or `Last-Event-ID`). A frame not in the set is always sent. `replay` now returns that id. design.md "Gap-free resume", ADR-048 wording, and the `stream` doc comment follow. Test `TestResumeSkipsReplayedAfterUnloggedFrame_FR83` publishes logged x1, unlogged u and logged x2 between subscribe and replay; it expects x1, x2, u, then the next live event. Reverting to "drop the set at the first frame not in it" fails it (x2 sent twice).
    - ARCHITECTURE §8 `/v1/state` now also says that an id the store refuses (a reserved name, or a letter-case variant of a recorded id) is a 404.
    - Rerun (`GOTOOLCHAIN=go1.27.4`):
      - `go vet ./...` exit 0, `gofmt -l .` empty, `make lint WEB_CHECKS=0` ok (licensecheck: 1 module passes).
      - `go test -race -count=1 ./...` (load 10.35 → 27.97): 18 packages ok, 0 FAIL.
      - The new tests plus the resume tests (`TestReconnectWithInFlightEvent_FR83`, `TestStreamResumeIngestDuringReplay_FR83`, `TestStreamEmptyCursor*`) pass with `-race -count=10`.
      - Coverage with `-race`: `internal/api` 97.3 %, `internal/hub` 99.2 %.
      - `GOOS=windows go vet ./internal/api` passes. `GOOS=windows go vet ./...` still fails in `internal/store/prune_scope_test.go:108` (`undefined: mode`); that file came from `add-hook-ingest` (6cfc7c5) and this change does not touch it.
    - Reused: the Stage 5 QA evidence for everything outside the resume path and the two status lines; the 4.3 seam run on b52aabc; the gate's strict 60 s load figures. No spec or TRD text changed. Not run: heavy timing tests (no heavy-test slot), `pnpm` (no web change).
  - Round 2, stage 3 (2026-12-01, `specwave-qa-engineer`): S1, a flaky end-to-end test, and S2, weak unit cases, both in `internal/api/stream_memory_test.go`, were found and fixed in this stage; no product code changed. Rerun: the full TEST SCOPE high minus the strict load run, and 13 mutants (all killed). Reused: the stage 5 gate's strict NFR-01 figures (4.2) and its 4.3 seam run. The hook path did not move in round 2. Details are in the Stage 3 round 2 record.
  - Round 1 (stage 5), round 2 gate findings G1–G3 (2026-12-01, `specwave-go-backend`, gate snapshot e808a73 / 52a2603). No spec requirement text changed; no user decision needed.
    - G1 (blocking): `internal/api/stream.go` `replay`, new arm after `notRecorded(err) && lastID == ""`: a failed count read without `Last-Event-ID` goes live when `liveCursor` reports the pipeline holds the session; otherwise WARN and close for a retry, as before. Tests: three new cases in `TestMemoryOnlySessionResume_FR83` (held → live; not in the pipeline → closed; no pipeline → closed) and `TestMemoryOnlySessionNoLastEventIDEndToEnd_FR83` (refused entry and unusable store, each with `?session=` and following the current session; a marker frame published after the subscribe must come first). Mutants in the worktree, reverted after: arm disabled → the held case and both end-to-end subtests fail (stream closed); arm always live → the two closed cases fail.
    - G2: the gate probe `TestGate5UnusableStoreResumeAtCursor_FR83` adopted as `TestMemoryOnlySessionUnusableStoreEndToEnd_FR83` (`internal/api/stream_memory_test.go`), using a new `newServeEnvWith(t, store, opts)` that `newServeEnvAt` now calls (`internal/api/hook_stream_test.go`), and the marker check of the refused-entry test instead of the probe's polling. `TestMemoryOnlySessionResumeEndToEnd_FR83` now uses the same helpers (`refusedEntryStore`, `waitHeld`).
    - G3, decided here (degraded-mode behaviour, within the spec's "list recorded sessions"): `sessionStore` gains `Degraded()`. `/v1/sessions` answers 200 `{"sessions":[]}` when the listing fails on a degraded store (unusable since open) instead of a 500 on every call; a non-degraded listing failure is still a 500 (`TestStoreErrorsGive500` unchanged). `newestRecorded` no longer logs a WARN per request for a degraded store's failed listing (the store logged its first cause). A memory-only session is not recorded and is not listed. Test `TestDegradedStoreSessionsAndLog`; mutants: degraded arm off → 500; WARN unconditional → 4 log lines, both fail. Docs: ARCHITECTURE §8 `GET /v1/sessions` row and `GET /v1/stream` paragraph, §15 degraded-store row, `internal/hub/doc.go`, `specwave-event-model` Pipeline and Storage, design.md degraded-store risk, proposal Impact.
    - QA note on the seam run's `usage.tokens` frame: not a defect, recorded under 4.3; nothing changed.
    - Rerun (`GOTOOLCHAIN=go1.27.4`): `go vet ./...` exit 0; `GOOS=windows go vet ./internal/api` exit 0; `gofmt -l .` empty; `make lint WEB_CHECKS=0` ok (licensecheck: 1 module passes); `openspec validate add-state-stream-api --strict` valid; `go test -race -count=1 ./...` (load 4.2 → 10.2) 21 packages ok, 0 FAIL; the new and touched tests with `-race -count=10` (load 9.8) ok; coverage with `-race`: `internal/api` 97.5 %, `internal/hub` 99.2 %. Not run: heavy timing tests (no heavy-test slot), `pnpm` (no web change), the binary seam script (the hook path did not move; the resume path moved only for a failed count read without `Last-Event-ID`). Needs again: stage 5 QA and security on the new snapshot.
  - Round 3 (stage 5 gate, 2026-12-01, 268ec53): QA ship, security ship; no loop. R3-1 (a count read that fails on a store that is not degraded, while the pipeline holds the session, goes live instead of closing for a retry) and R3-2 (a store unusable since open answers 500, or closes the stream, for a `?session=` the pipeline does not hold) stay open as follow-ups for `specwave-go-backend`. Neither blocks, and the gate passed without them. Fixing them now would move code after both verdicts; R3-2 also needs a decision on degraded-mode reads.
  - Finalize (2026-12-01): no code changed. Reran on 6531fa9 (`GOTOOLCHAIN=go1.27.4`, `go version go1.27.4 darwin/arm64`): `go vet ./...` exit 0; `gofmt -l .` empty; `make lint WEB_CHECKS=0` ok (licensecheck: 1 module passes); `go test -race -count=1 ./...` (load 2.66 → 9.94) 21 packages ok, 5 without test files, 0 FAIL; `openspec validate add-state-stream-api --strict` valid. Secret-shaped literal grep over the added lines of `git diff origin/main...HEAD` (the nine prefixes of the finalize brief: Databricks, Slack, GitHub classic and fine-grained, OpenAI-style, AWS key id, GitLab, PEM header, JWT): 0 matches. Reused: the gate's strict NFR-01 run with 10 stream clients (4.2) and the 4.3 seam run; no heavy timing test was run here.
  - CI follow-up (2026-12-01, `specwave-go-backend`, PR #25 runs 46572765251 and 46572773185; amended into the one commit). Three failures, all in tests; no product code, spec, or doc changed.
    - `TestQAGateHookLoadWithStreams_NFR01_NFR02` failed only its NFR-02 bound in CI's non-race `go test -count=1 ./...` (Go resident peak 209–227 MB; the 3 s run's "stalled client not evicted" line was a log, not a failure). Cause: `internal/api/hook_test.go` kept every closed `ingestT` in a package-level `closedIngests sync.Map`, so each test's pipeline (about 1 MB of queue) stayed live (heap profile: 68 MB in `pipeline.New` held from `newIngestT`), plus freed heap from earlier tests not yet returned to the OS; the test alone peaks at about 31 MB. Fix: `ingestT.closed atomic.Bool` (`stage_stage3_test.go` sets it after closing in-test), and `settleHeap()` (`runtime.GC` + `debug.FreeOSMemory`) before the memory sampler in both load tests, which now log the baseline. Live heap at the end of the package: 0.9 MB (was 73 MB). The test carries the only 4.2 coverage (10 stream clients during the NFR-01 load), so it stays, renamed `TestHookLoadWithStreams_NFR01_NFR02` in `internal/api/streams_load_test.go` (`qaReader` → `streamReader`, `qaTS` → `frameTS`); the eviction assertion still applies from `-hook-load=1m` only. Earlier records above keep the old name.
    - `TestBinaryHookToStream_G3` (Go 1.23 job): got `resync {"reason":"session"}`. The hook is acknowledged before the pipeline handles it; a stream opened while no session is current follows "no session", and the `session.start` that makes the fixture session current ends it with resync `session` (spec "Current session changes"; reproduced in package `api` by a scratch probe that streams before posting `session-start.json`). The in-package `TestHookToStream_G3` already waits for `hub.Current()`; the binary test now polls `/v1/state` until its cursor is set (snapshot first, as the dashboard does) and then streams.
    - `internal/store` `TestRecover100kUnderOneSecond_NFR02_NFR06` tolerant bound (fastest 2.12 s against 2 s on the Go 1.23 job of PR #26): the fixed `recoveryTolerant` is replaced by `recoveryRefFactor` (2) times the fastest `referenceDecode` (Decode of every line on `decoders()` goroutines over byte ranges of the same log, interleaved with the three starts). Local ratios (best over best, Go 1.27.4, GOMAXPROCS 1–12): 0.68–1.09. Strict local bound (1 s on every start) unchanged. Mutation proof: `decodeLine` decoding each line three times (2.5–2.9× slower recovery), `CI=true`: GOMAXPROCS 2 ratios 2.92 and 2.78, GOMAXPROCS 4 2.60 and 2.54, both subtests FAIL; default (8 decoders) 1.91 (passes) and 2.07 (FAIL), so the test FAILs; mutant reverted.
    - Rerun: `GOTOOLCHAIN=go1.27.4`: `go vet ./...` exit 0; `gofmt -l .` empty; `go test -count=1 ./...` ok; `CI=true go test -count=1 ./...` ok (load peaks 32.0, 32.4, 35.8 MB; recovery ratios 0.89, 0.68); `go test -race -count=1 ./...` ok (21 packages); `make lint WEB_CHECKS=0` ok; `GOOS=windows go vet ./internal/api` ok; `openspec validate add-state-stream-api --strict` valid. `GOTOOLCHAIN=go1.23.12`: `go vet ./...` exit 0; `CI=true go test -count=1 ./...` ok (peaks 31.7, 30.6, 36.6 MB; ratios 0.78, 0.70). Flakiness: the 25 `TestBinary*` tests in `cmd/specwave` with `-count=10` ok on both toolchains; `TestBinaryHookToStream_G3` `-race -count=30` (Go 1.23.12) ok; `internal/api` and `internal/store` `CI=true -count=3` ok. Load average 3.9–17.0.
- [x] 7.3 Write `add-state-stream-api-commit.txt` and `PR-<nn>-add-state-stream-api.md` in the session scratchpad per config and show them raw; verify both files exist and nothing was committed
  - 2026-12-01, finalize: `add-state-stream-api-commit.txt` (title 64 characters, five bullets, no trailer) and `PR-add-state-stream-api.md` (five sections; no PR number yet, so no `<nn>`) written in the session scratchpad from the command output above. Per the workflow, the branch's single commit is amended with that message (`git commit --amend -F`); nothing was pushed.

Stage 3 record (`specwave-qa-engineer`, 2026-11-30). TEST SCOPE high, minus the heavy timing runs, which belong to the gate's heavy-test slot. Branch only: `d4538bf` plus `internal/api/live_stage3_test.go`. Toolchain `GOTOOLCHAIN=go1.27.4`. The load average is given with every timing figure; the host was running the user's Android emulator and Colima VM.

- `go vet ./...` exit 0. `gofmt -l .` (go1.27.4 gofmt) printed nothing. `make lint WEB_CHECKS=0` exit 0: vet, fmt-check, and licensecheck ("1 module passes the licence policy"); web lint skipped.
- `go test -race -count=1 ./...` before the stage 3 tests (load 9.6 → 47.5): 18 packages ok, 8 without test files, 0 FAIL; 606 top-level tests pass and 2 skip (2,698 with subtests). After adding them (load 14.4 → 18.8): 18 packages ok, 0 FAIL; 609 pass and 2 skip (2,701 with subtests). Per package: `internal/api` 81, `internal/hub` 13, `internal/store` 63, `cmd/specwave` 121. The two skips are `internal/store` `TestCrashHelperProcess` (the crash tests' child helper) and `TestRecover100kRSS_NFR02` (RSS is not asserted under `-race`).
- Timings logged in that run (`-race`, load 14–19; these are logs, not timing verdicts):
  - Hook POST to SSE frame: 1.2 ms in `TestHookToStream_G3` and 0.87 ms on the binary in `TestBinaryHookToStream_G3`, both inside the 1 s of G3.
  - Stalled-client publish p99: 3.0 ms (`TestStreamStalledClient_NFR05`).
  - The default 3 s `TestHookLoad_NFR01` ran non-strict under `-race`: p99 20.3 ms, handler p99 11.7 ms, 0 dropped. This is not the NFR-01 verdict. That verdict is the strict run with 10 stream clients (4.2).
- Golden parity, Go half: `go test -race -count=1 -run 'TestGoldenSessions|TestGoldenLogsAreCanonical|TestGeneratedSessionsUpToDate|TestGoldenDeterminism|TestGoldenStateInvariants' ./internal/project` ran 5 tests, all pass. `TestStateMatchesGoldenFold` passes: the `/v1/state` body minus `settings` equals `single-agent.state.json`. `pnpm --dir web test` was not run because `web/node_modules` is absent; this change moves no projection or reducer code.
- `openspec validate add-state-stream-api --strict` (openspec 2.2.0): valid.
- Coverage without `-race`: `internal/hub` 99.2 %, `internal/api` 96.4 %. Before stage 3, nothing ran the newest-recorded fallback, either in `currentSession` (`live.go:112`) or for the `current` flag of `/v1/sessions` (`live.go:250`).
- Added in `internal/api/live_stage3_test.go` (all pass):
  - `TestCurrentFallsBackToNewestRecorded_FR83`. Setup: two sessions written by an earlier run, none published to the hub.
    - `/v1/state` serves the session with the latest start (named so it sorts last by name), at its last event.
    - `/v1/sessions` lists newest first, sets `current` on that session only, and gives the right `started_at` and `events`.
    - Reads leave the hub with no current session.
    - A stream without `?session=` replays that session and claims it in the hub.
    - A later tool event from the older session changes nothing.
  - `TestStreamEmptyCursorIngestDuringReplay_FR83`: a stream without `Last-Event-ID`, with 3 events ingested during the count pass (they land in the log and the buffer) and 2 during the replay (buffer only). Every event arrives once, in log order, and live events follow.
  - `TestStreamStalledClientConnectionEnds_NFR05`: a client that never reads is evicted. Its handler then ends through the write deadline, 0.74–0.80 s after the eviction with a 1 s timeout, without the client reading, and the server closes the connection.
- Mutation check: run in a scratch copy in the session scratchpad (`wf-add-state-stream-api/mutate.py`), one mutant at a time, `-race`, targeted tests. 23 mutants, 23 killed. Three of them were killed only by the stage 3 tests:
  - M2: the empty-cursor replay returns no skip set. Killed only by `TestStreamEmptyCursorIngestDuringReplay_FR83`.
  - M5: no per-write deadline. Killed only by `TestStreamStalledClientConnectionEnds_NFR05`; `TestStreamStalledClient_NFR05` passes without the deadline.
  - M15: no newest-recorded fallback. Killed only by `TestCurrentFallsBackToNewestRecorded_FR83`.

  The other 20 mutants and the tests that killed them:

  | Mutant | Killed by |
  |---|---|
  | M1: no skip-set entries | both ingest-during-replay tests |
  | M3: the limit is off by one | `TestStreamResync`, `TestStreamEmptyCursorReplaysFromStart_FR83` |
  | M4: an unknown id replays | `TestStreamResync` (4 subtests) |
  | M6: no `resync: session` | `TestStreamResync/followed_session_changes` |
  | M7: blocking send in `Publish` | `TestSlowClientEvicted_NFR05`, by test timeout |
  | M8: followers kept when the current session switches | `TestSessionSwitchClosesFollowers`, `TestFollowerWithoutSession`, `TestStreamResync` |
  | M9: `?token=` allowed on `/v1/state` | the guard's registration panic |
  | M10: no `?token=` on the stream | `TestLiveRoutesRequireToken_SEC02`, `TestStreamViewerCount`, `TestNewHandlerRoutes` |
  | M11, M12: `Has` accepts any id (closed session, open session) | `TestHas_FR83` |
  | M13: no change-id dedupe | `TestMetaChangeIDs`, `TestSessions` |
  | M14: `auto` passed through | `TestStateSettingsUILanguage` |
  | M16: no switch on `session.start` | `TestCurrentSession`, `TestSessionSwitchClosesFollowers`, `TestStateCurrentFollowsSessionStart`, `TestStreamResync` |
  | M17: wrong ping interval | `TestStreamPing` |
  | M18: no `RegisterOnShutdown(events.Close)` | `TestBinaryLiveRoutesRequireToken` (stop took 5.46 s) |
  | M19: `serve` without `Hub` | `TestBinaryHookToStream_G3` |
  | M20: no `observeChange` | `TestMetaChangeIDs`, `TestSessions` |
  | M21: buffer drained after the replay, as if subscribed late | both ingest-during-replay tests |
  | M22: live snapshot ignored | `TestStatePrefersLiveSnapshot` |
  | M23: a named session without a log is not live | `TestStreamEmptyCursorReplaysFromStart_FR83` |
- Findings. Both come from scratch probes that are not committed (session scratchpad `wf-add-state-stream-api/mut/internal/api/zz_probe_test.go`), and both probes fail on this branch.
  - **F1, blocking (fixed, loop round 1).** Requirement: spec "State snapshot" and ARCHITECTURE §8 ("else the newest recorded session (`store.List` order)").
    - Reproduction: after a restart, with no viewer connected and no `session.start` yet, a tool event arrives from an older recorded session. That session becomes current: `/v1/state` serves `s-a-older`, and `/v1/sessions` marks it `current`, although `s-z-newer` started later (`TestProbeRestartFirstEventOfOlderSession`).
    - Cause: while `current` is `""`, `hub.Publish` adopts the first session it publishes. The design's "first session published" rule disagrees with the spec and §8.
    - The result also depends on arrival order: a stream that connects first claims the newest recorded session and keeps it (`TestCurrentFallsBackToNewestRecorded_FR83`).
    - Fix in code: seed the hub's current session with the newest recorded session when `serve` starts, so the first-published rule applies only when nothing is recorded. Keeping the code instead would change the spec requirement and the §8 wording, which needs a user decision.
  - **F2, blocking, low likelihood (fixed, loop round 1).** Requirement: spec "Resume from Last-Event-ID", no event missing or repeated (FR-83).
    - Reproduction: a client reconnects with `Last-Event-ID` set to an event that was appended but not yet published. When that publish lands in the new buffer, the client gets the event again, because the replay after it is empty and the skip set does not hold it (`TestProbeReconnectWithInFlightEvent`).
    - When it can happen: a client read the event from the log (in a replay, or in a `/v1/state` folded from the log) and reconnects between the pipeline's append and its publish of that same event.
    - Fix: add `lastID` to the replay's skip set when it is not empty (one line in `replay`).
- Scenario map: every delta-spec scenario and the tests that check it. "stage 3" marks tests added in this stage.

| Requirement › Scenario | Tests | Status |
|---|---|---|
| State snapshot › Current session | `TestState_FR83/current_session`; `TestHookToStream_G3` (cursor = the last published event, from the pipeline); `TestBinaryHookToStream_G3` | covered |
| State snapshot › Unknown session | `TestState_FR83/unknown_session`, `/invalid_session_id`, `/overlong_session_id` (404 `{"error":"not found"}`); `TestStateWithoutStore`; `TestUnrecordedSessionIDs_FR83` (`S1` beside recorded `s1`, and `CON`; loop round 1, Q1) | covered |
| State snapshot › Latest session start is current | `TestStateCurrentFollowsSessionStart`; hub `TestCurrentSession` | covered |
| State snapshot › Nothing recorded | `TestState_FR83` (empty projection, cursor `""`); `TestStateWithoutStore` | covered |
| State snapshot, requirement text "else the newest recorded session" | `TestCurrentFallsBackToNewestRecorded_FR83` (stage 3); `TestRestartFirstEventOfOlderSession_FR83` (loop round 1); hub `TestSeed` | covered (F1 fixed in round 1) |
| Dashboard settings › Configured language | `TestStateSettingsUILanguage/ui.language=id`, `/ui.language=en` | covered |
| Dashboard settings › Automatic language | `TestStateSettingsUILanguage/ui.language=auto`, `/ui.language=` | covered |
| Dashboard settings › Settings not exposed without the token | `TestStateSettingsUILanguage` (401 body without `language`) | covered |
| Live event stream › New event | `TestStreamLiveEvent_G3`, `TestHookToStream_G3`, `TestBinaryHookToStream_G3` (each under 1 s) | covered |
| Resume from Last-Event-ID › Reconnect after gap | `TestStreamResumeAfterGap_FR83`, `TestStreamResumeClosedSession`, `TestHookToStream_G3`; `TestReconnectWithInFlightEvent_FR83` (loop round 1) | covered (F2 fixed in round 1) |
| Resume from Last-Event-ID › Empty snapshot cursor | `TestStreamEmptyCursorReplaysFromStart_FR83`; `TestStreamEmptyCursorIngestDuringReplay_FR83` (stage 3). Memory-only session, nothing logged (G1, stage 5 round 2 loop): `TestMemoryOnlySessionNoLastEventIDEndToEnd_FR83` and the three no-`Last-Event-ID` cases of `TestMemoryOnlySessionResume_FR83` (row added by the stage 5 round 3 gate) | covered |
| Resume from Last-Event-ID › Events ingested during the replay | `TestStreamResumeIngestDuringReplay_FR83`; `TestResumeSkipsReplayedAfterUnloggedFrame_FR83` (an unlogged frame between two replayed ones; loop round 1, Q5) | covered |
| Resume of a session held only in memory › Session held only in memory (stage 3 round 2) | `TestMemoryOnlySessionResume_FR83`, cases at the cursor: degraded store, own publish pending, no store, refused session entry; each gets no resync and no replay, and the next event first. `TestMemoryOnlySessionResumeEndToEnd_FR83` on the serve composition, with a refused session entry: the `/v1/state` cursor is not in the log; a resume from it goes live (a marker frame comes first), then gets a `tool.pre` and a `tool.post`, once each and in order. The unusable-store cause end to end (G2, stage 5 round 2 loop): `TestMemoryOnlySessionUnusableStoreEndToEnd_FR83` (added to this row by the stage 5 round 3 gate) | covered |
| Resync › Unknown id | `TestStreamResync/unknown_id`, `/malformed_id`, `/another_session's_id`, `/unknown_session`; `TestStreamResyncWithoutStore`; `TestUnrecordedSessionIDs_FR83` (loop round 1, Q1). Not the pipeline's cursor (stage 3 round 2): `TestMemoryOnlySessionResume_FR83` behind and ahead of the in-memory cursor, no store, session not in the pipeline, no pipeline, refused entry behind the cursor; the stale cursor in `TestMemoryOnlySessionResumeEndToEnd_FR83` | covered |
| Resync › Too far behind | `TestStreamResync/more_than_the_limit_behind`, `/exactly_the_limit_replays`; `TestStreamEmptyCursorReplaysFromStart_FR83` (without `Last-Event-ID`) | covered |
| Resync › Current session changes | `TestStreamResync/followed_session_changes`; hub `TestSessionSwitchClosesFollowers` | covered |
| Keep-alive › Idle stream | `TestStreamPing` (fake ticker, 15 s interval) | covered |
| Slow clients › Stalled tab | `TestStreamStalledClient_NFR05`; hub `TestSlowClientEvicted_NFR05`; `TestStreamStalledClientConnectionEnds_NFR05` (stage 3); "hook latency stays within NFR-01": `TestQAGateHookLoadWithStreams_NFR01_NFR02` (4.2; strict 60 s at the stage 5 gate, default 3 s non-strict in every `go test -race ./...`) | covered; the strict run belongs to the heavy-test slot |
| Slow clients › Server stop with an open stream | `TestBinaryLiveRoutesRequireToken` (stop under 3 s); `TestStreamRefusals` (hub `Close` ends the stream) | covered |
| Viewer count › Count changes | `TestStreamViewerCount`; hub `TestViewerCount` | covered |
| Session listing › Two sessions | `TestSessions`; `TestCurrentFallsBackToNewestRecorded_FR83` (stage 3: newest first) | covered |
| Session listing › Change ids | `TestSessions` (`["add-b","add-a"]`) | covered |
| Authentication › Unauthenticated stream | `TestLiveRoutesRequireToken_SEC02`; `TestBinaryLiveRoutesRequireToken` | covered |
| Authentication › Unauthenticated reads | `TestLiveRoutesRequireToken_SEC02` (missing, wrong, and query-only tokens; no event recorded); `TestBinaryLiveRoutesRequireToken` | covered |
| event-store: Ordered read › Resume after id | `TestReadAfter` ("after B") | covered |
| event-store: Ordered read › Unknown id | `TestReadAfter` ("unknown id") | covered |
| event-store: Ordered read › Id lookup | `TestHas_FR83` (open and closed sessions); `TestHasDegradedSessionReadsDisk`; `TestHasClosedSessionWithoutLog` | covered |
| event-store: Session metadata › Listing sessions | `TestMetaAndList` | covered |
| event-store: Session metadata › Change ids in the metadata | `TestMetaChangeIDs` (including reopen; recovery rebuilds `meta` from the log); `TestMetaChangeIDsCap` | covered |

Stage 5 QA record (`specwave-qa-engineer`, 2026-11-30).
- Snapshot: `b52aabc`, one commit on `6cfc7c5`; the worktree was clean before and after. The only edit was this file.
- Toolchain: `GOTOOLCHAIN=go1.27.4`. The gate held the heavy-test slot.
- Load average is given with every timing figure; the host was running the user's Android emulator and Colima VM.
- Scratch output is under the session scratchpad, `wf-add-state-stream-api/qagate/`.

- TEST SCOPE high: see 5.1. The change's tests were also run again with `-race -count=5` (load average 8.0 → 6.6): `internal/api` state, stream, sessions, auth and hook-to-stream tests; all of `internal/hub`; and `internal/store` `Has`, `Meta` and `ReadAfter`. All pass.
- Heavy tests, strict (`env -u CI`, no `-race`), each run alone:
  - `TestHookLoad_NFR01 -hook-load=60s` (load 8.51 → 13.04): PASS. 12,000 requests; round-trip p99 4.04 ms, handler p99 1.04 ms; 0 dropped, 12,000 logged; Go resident peak 32.0 MB. This test runs without the hub; for the run with the hub see 4.2.
  - Ten SSE clients and one stalled client on the same profile: PASS, figures under 4.2.
  - `internal/store` timing tests, `-run 'NFR06|NFR02'` (load 8.07 → 7.66). They were run because the store's `observe` path now keeps `change_ids`. 8 PASS:
    - time-bound fsync: durable within 90.1 ms
    - 200/s sustained: worst append-to-durable 92.0 ms
    - 100k-event recovery: 50–56 ms for 35 MiB, 95–138 ms for 127 MiB; RSS peak 48.5 MB
  - The change's own timing tests without `-race`, `-count=3` (load 6.8 → 7.0):
    - stalled-client publish p99: 44–147 µs
    - hook POST to SSE frame: 0.45–0.80 ms, and 0.93 ms on the binary
    - a stalled handler ends 0.91–0.93 s after eviction, with a 1 s write deadline
- Seam and keep-alive on the binary: see 4.3.
- Scenario acceptance on this snapshot:
  - Every row of the Stage 3 scenario map passes. Its tests ran in the race run above, so that evidence is fresh, not reused.
  - The gate added direct evidence for: Stalled tab, "hook latency stays within NFR-01" (4.2); Reconnect after gap, Unknown id, Authentication, and Server stop with an open stream, all on the binary (4.3); and Idle stream on the real clock (4.3).
  - Reused, labelled: stage 3's round-1 binary check of F1 (restart, then a first event from an older session). Two reasons the evidence still holds:
    - `internal/api/live.go` and `stream.go` are byte-identical to that round's fix files (`wf-add-state-stream-api/live.go.fix` and `stream.go.fix`).
    - `TestRestartFirstEventOfOlderSession_FR83` and hub `TestSeed` passed again on this snapshot.
  - Exception: one class of input fails "State snapshot" (404 if unknown) and "Resync" (`unknown_id`). That is Q1.
- Findings:
  - **Q1, blocking.**
    - Requirement: spec "State snapshot" ("or 404 if unknown"), TRD §7.2 ("`404` for an unknown id"), and spec "Resync instead of an unsafe replay" (`unknown_id`).
    - Probe, not on the branch: `qagate/overlay/zz_qagate_probe_test.go`, `TestQAGateProbeCaseVariantSession_FR83`, run with `-overlay`.
    - What happens: session `s1` is recorded. `GET /v1/state?session=S1` answers `500 {"error":"internal error"}`.
    - The same id on the stream: `GET /v1/stream?session=S1` with any `Last-Event-ID` answers 200 and closes with no message. Without `Last-Event-ID` it also closes at once, where it should start live. A client that reconnects on close repeats this every few seconds, and each attempt logs a WARN line.
    - Cause: `store.findDir` returns `ErrCaseConflict` for an id that differs from a recorded session's only in letter case. The routes treat every error other than `ErrNotFound` as a store failure (`internal/api/live.go:158`, `internal/api/stream.go:137`, `internal/api/stream.go:163`).
    - Likelihood: low, because ids come from `/v1/sessions`; it takes a hand-edited URL.
    - Minimum fix: treat `errors.Is(err, store.ErrCaseConflict)` as not found in those three places. `/v1/state` then answers 404; the lookup sets `known = false`, so the stream sends `resync: unknown_id`; and the stream starts live without `Last-Event-ID`. Adopt the probe as a test.
  - Q2, follow-up, task 4.2: copy `qagate/overlay/zz_qagate_streams_load_test.go` into `internal/api` so the NFR-01/NFR-02 check with 10 SSE clients runs on the branch. It can go into the same loop round as Q1.
  - Q3, follow-up, needs an orchestrator decision: sessions held only in memory.
    - When: the session is not on disk (a degraded store, or a refused session directory, ARCHITECTURE §15).
    - What happens: `/v1/state` serves the pipeline's cursor, and every resume from it gets `resync: unknown_id`, because that id is not in the log (`internal/api/stream.go:136-147`, `internal/api/live.go:150-153`). A dashboard that follows the contract (refetch `/v1/state`, reopen with its cursor) then loops for as long as the session runs in memory.
    - Reproduced on the binary (`qagate/degraded/`): session `qa-mem-1` with a non-session directory in its place. `/v1/state` gave cursor `01M8P3RH6N4EMEYSDWF7N8T22C`; three resumes from it each got `resync: unknown_id`.
    - The server is following the spec text here. design.md's degraded-store risk names only "can miss those events".
    - Options:
      - In `replay`, when `Has` is false and `Options.Live` reports that the session's cursor equals `Last-Event-ID`, start live without a replay. This is gap-free, because the subscribe happens before that snapshot.
      - `add-ui-live-state` backs off after consecutive resyncs.
    - Either option changes the documented resync rule.
  - Q4, follow-up, docs: ARCHITECTURE §8 says the dashboard reads the stream with `fetch`, not `EventSource`. But the §8 eviction paragraph, the §12 tree (`stream.ts # EventSource…`) and `internal/hub/doc.go:24` say that `EventSource` reconnects. Say instead that the client reconnects with `Last-Event-ID` set to the last frame it applied.
  - Q5, follow-up, informational.
    - The live loop stops skipping at the first buffered frame that was not replayed (`internal/api/stream.go:102-107`). That assumes every published event is in the log.
    - After a recovered `store.Append` panic, the pipeline still publishes the event, and its `pipeline_error` note, without a log line (`internal/pipeline/session.go` `safeAppend`, and `commitNote` with `failed == "append"`). If this happens while a client is resuming, a later replayed frame reaches that client twice.
    - Optional fix: keep skipping ids that are in `seen` until a frame's id sorts after the replay's last id.
- Left in place:
  - the gitignored `web/node_modules` from the offline install
  - the scratch dirs `qagate/{seam,degraded,ping}` (stores and logs) and the gate's binary `qagate/bin/specwave`
  - No server is running.

Stage 3 round 2 record (`specwave-qa-engineer`, 2026-12-01).
- Scope: TEST SCOPE high, without the heavy timing runs, because this stage did not hold the heavy-test slot.
- Snapshot: e1f5009 (one commit on d7a2218), then the test edits below, amended into it.
- Toolchain: `GOTOOLCHAIN=go1.27.4`.
- Load average is given with every figure. The host was running the user's emulator and other agents' test runs, and the load reached 270.
- Scratch output is in the session scratchpad, `wf2-add-state-stream-api/`.

- Static checks, on the amended tree:
  - `go vet ./...` exit 0; `gofmt -l .` printed nothing; `GOOS=windows go vet ./internal/api` exit 0.
  - `make lint WEB_CHECKS=0` exit 0 ("licensecheck: 1 module passes the licence policy"; web lint skipped, no `web/` change).
  - `openspec validate add-state-stream-api --strict` (2.2.0): valid.
- `go test -race -count=1 ./...`:
  - On e1f5009 (load 37.5 → 29.4, 1 min 27 s): 21 packages with tests ok, 5 without test files, 0 FAIL. 771 top-level tests pass and 2 skip; 2,471 subtests pass.
  - The two skips are `internal/store` `TestCrashHelperProcess` and `TestRecover100kRSS_NFR02`.
  - Per package: `internal/api` 109, `internal/hub` 15, `internal/store` 63 (+2 skipped), `cmd/specwave` 123, `internal/pipeline` 32, `internal/project` 42, `internal/archtest` 7.
  - On the amended tree (load 19.8 → 269.9, 1 min 20 s): the same counts with 2,472 subtests (the new "ahead" case), 0 FAIL.
- Golden parity, Go only: the TypeScript reducer (`web/src/state`) is not on this base; it arrives with `add-ui-live-state`.
  - `TestGoldenSessions`, `TestGoldenLogsAreCanonical`, `TestGoldenStateInvariants` and `TestGoldenDeterminism` pass for all 27 sessions, and `TestGeneratedSessionsUpToDate` for its 7.
  - `TestStateMatchesGoldenFold` passes.
- `pnpm --dir web test` (load 261 → 245): 7 files, 107 tests pass. No `web/` change.
- Timings logged in the e1f5009 race run (`-race`, load 29–37). These are logs, not timing verdicts:
  - Hook POST to SSE frame: 3.2 ms in `TestHookToStream_G3` and 1.5 ms on the binary in `TestBinaryHookToStream_G3`, both inside the 1 s of G3.
  - The default 3 s `TestHookLoad_NFR01`: p99 30.9 ms, handler p99 22.4 ms. `TestQAGateHookLoadWithStreams_NFR01_NFR02`: p99 31.7 ms. Both ran non-strict under `-race`.
  - The strict NFR-01 run with 10 stream clients was not repeated. This stage had no heavy-test slot, and round 2 moved only the stream route, not the hook path. The stage 5 gate's 60 s figures (4.2) stay the reference, reused.
- Findings. Both are in tests and both are fixed in this round; no product code changed.
  - **S1: flaky test.** `TestMemoryOnlySessionResumeEndToEnd_FR83` failed 3 times in 200 runs on e1f5009 (`go test -count=100 -cpu=1,2`, load 43.9 → 47.3). Once it got `/v1/state: 500`; twice it got `resync unknown_id` where it expected the `tool.pre`. The product follows the spec in both cases.
    - The 500: a hook is answered once it is queued. The test read `/v1/state` before the pipeline held the session, so the route folded the refused entry, a store failure.
    - The resync: `waitFor(Viewers() == 1)` sees the subscribe, which comes before the stream's `liveCursor` check. The next hook was ingested in between, so the cursor had moved, and resync is the spec's answer.
    - A scratch probe, not committed (`probe/zz_probe_memcursor_test.go`, 450 iterations), found no other cause. The pipeline publishes nothing after a `SessionStart` except the `session.start` itself.
    - Fix:
      - Wait until the pipeline holds the session with a non-empty cursor.
      - After the viewer wait, publish a marker frame straight into the hub and expect it first, before the next hook is posted. The marker moves no cursor, and the stream writes it only after it has gone live.
      - Then post a `tool.post` as well and expect it next, so each event is checked to arrive once and in order.
    - After the fix: 600 runs (`-count=300 -cpu=1,2`, load 217 → 236) and 100 `-race` runs of both memory tests (load 236 → 245), 0 failures.
  - **S2: weak cases.** Two cases in `TestMemoryOnlySessionResume_FR83` did not test what their names said.
    - The three "behind the cursor" cases used an id made after the cursor. So an older id going live (M29) was caught only by the flaky end-to-end test.
    - "Own publish pending" caught a missing skip entry (M28) only when the stream took its snapshot before the test published the next event.
    - Fix: the ids are now made in order (behind < cursor < ahead), there is a new case "ahead of the in-memory cursor", and the pending case waits for the snapshot before it publishes. M28 then failed 20 of 20 runs.
- Mutation check: `go test -overlay`, one mutant at a time, `-race`, targeted tests (`mut/mutate.py`, logs in `mut/out2`, `mut/out3`). 13 mutants, all 13 killed on the final tests. Before the S1 and S2 fixes, M29 was killed only by the end-to-end test, and M32 also tripped it through the race (`/v1/state: 500`).

  | Mutant | Killed by |
  |---|---|
  | M27: no memory-only path (resync at the cursor) | `TestMemoryOnlySessionResume_FR83` (the 4 cases at the cursor), `TestMemoryOnlySessionResumeEndToEnd_FR83` |
  | M28: memory-only path without the `Last-Event-ID` skip entry | `TestMemoryOnlySessionResume_FR83/at_the_cursor,_own_publish_pending` (20 of 20 runs) |
  | M29: an id behind the cursor goes live | the 3 behind cases; the end-to-end stale cursor |
  | M39: an id ahead of the cursor goes live | `TestMemoryOnlySessionResume_FR83/ahead_of_the_in-memory_cursor` |
  | M30: any id goes live while the pipeline holds the session | the behind, ahead and refused-entry cases; end to end |
  | M31: a failed lookup closes the stream even when the pipeline holds the session | `refused_session_entry,_behind_the_cursor`; the end-to-end stale cursor |
  | M32: a failed lookup for a session not held gets a resync | `failed_lookup,_session_not_in_the_pipeline`; `TestStreamResumeStoreErrors/lookup` |
  | M33: `liveCursor` reports a session the pipeline does not hold | `failed_lookup,_session_not_in_the_pipeline` |
  | M34: memory-only path only after a lookup without error | `refused_session_entry,_at_the_cursor`; end to end |
  | M35 (Q1): a letter-case variant is a store failure | `TestUnrecordedSessionIDs_FR83/S1` |
  | M36 (Q5): skip set dropped at the first frame not in it | `TestResumeSkipsReplayedAfterUnloggedFrame_FR83` |
  | M37 (F2): `Last-Event-ID` not in the replay skip set | `TestReconnectWithInFlightEvent_FR83` |
  | M38 (F1): hub not seeded with the newest recorded session | `TestRestartFirstEventOfOlderSession_FR83` (both subtests) |
- Earlier findings, rechecked on this snapshot:
  - F1, F2, Q1, Q3 (3.9) and Q5 are each caught by their tests (table above).
  - Q2: `TestQAGateHookLoadWithStreams_NFR01_NFR02` is on the branch and passes in the race run.
  - Q4: `EventSource` now appears only in the `?token=` rationale (ARCHITECTURE §8 access table) and in "a `fetch` stream, not `EventSource`".
- Scenario map: the table in the Stage 3 record was updated in place.
  - New row: "Resume of a session held only in memory › Session held only in memory".
  - "State snapshot › Unknown session", "Events ingested during the replay", "Resync › Unknown id" and "Stalled tab" gained the tests of loop rounds 1 and 2.
  - Every delta scenario maps to at least one test, and all of them pass.
- Observations, not blocking:
  - O1 (design.md already records it as a gap): a stream without `Last-Event-ID` on a session held only in memory starts live, so events published between an empty snapshot and the subscribe are not sent.
    - The window is narrow. A follower with no session gets `resync: session` when the first session starts. So the gap needs that session to become current between the dashboard's `/v1/state` and its stream request.
    - The requirement text names logged events only. Closing the gap would change requirement text, which needs a user decision.
  - O2: `/v1/state?session=<id>` for a refused session entry that the pipeline does not hold answers 500, as a store failure (`TestStoreErrorsGive500`). The dashboard reaches such a session only as the current session, which the pipeline holds, so only a hand-written URL gets the 500.
- Left in place: the probe, the mutation script and the logs in the session scratchpad. No `specwave serve` was started, and port 4777 was never used.

Stage 5 QA record, round 2 (`specwave-qa-engineer`, 2026-12-01).
- Snapshot: e808a73, one commit on d7a2218, with no trailer. The worktree was clean before and after; the only edit was this file.
- Toolchain: `GOTOOLCHAIN=go1.27.4`. The gate held the heavy-test slot.
- Load average is given with every timing figure. The host was running the user's emulator; the load was 2.0–11.8 during this gate.
- Scratch output: session scratchpad `wf2-add-state-stream-api/gate5/`.
- What moved since the round 1 gate (b52aabc):
  - the stream route (Q1, Q5, and the 3.9 memory-only path);
  - the rebase onto d7a2218, which put the correlator, the context meter and the stage detector on the hook path;
  - tests.
  - `internal/store` non-test code is byte-identical to b52aabc. Product code is byte-identical to e1f5009 (stage 3 round 2).
- TEST SCOPE high: see 5.1. Strict heavy runs: see 4.2. Seam and keep-alive on the binary: see 4.3.
- The change's timing tests, without `-race`, `-count=3` (load 3.10 → 3.16):
  - stalled-client publish p99: 43–63 µs;
  - hook POST to SSE frame: 0.34–0.78 ms, and 0.31–0.39 ms on the binary;
  - a stalled handler ends 0.93–0.94 s after eviction (1 s write deadline);
  - publish to client: 80–112 µs.
- Repeat run (load 4.61 → 3.87): the resume, resync, memory-only, case-variant, restart, auth and viewer tests with `-race -count=30` all pass.
- Gate probes. They are scratch only, run with `-overlay`, not committed: `gate5/overlay/zz_gate5_probe_test.go`.
  - `TestGate5UnusableStoreResumeAtCursor_FR83` passes. It checks the third cause the new requirement names: a store that `store.Open` reports unusable (a regular file where `sessions/` belongs), on the serve composition. `/v1/state` serves the pipeline cursor. A resume from that cursor goes live and gets the next hooks' `tool.pre` and `tool.post` once each, in order. The committed tests reach this cause only through the `hasFails` stand-in.
  - `TestGate5NoLastEventIDOnMemoryOnlySession` fails (G1). `TestGate5NoLastEventIDReconnectLoop` shows the loop.
- Reused, labelled:
  - the round 1 gate's `internal/store` timing runs (8 PASS, Stage 5 QA record above), because store code is unchanged since b52aabc;
  - the stage 3 mutation tables, because product code is unchanged since e1f5009.
- Scenario acceptance on this snapshot:
  - Every row of the Stage 3 scenario map passes. Its tests ran in the race run of 5.1, so this evidence is fresh.
  - The gate added direct evidence for "Session held only in memory": on the binary (4.3, section 8) and for the unusable-store cause (probe).
  - It also added "Stalled tab" with hook latency within NFR-01 (4.2), and five scenarios on the binary (4.3): "Reconnect after gap", "Unknown id", "Authentication", "Server stop with an open stream" and "Idle stream".
  - Exception: G1, below.
- Secret scan of the 5,439 added lines: no provider-shaped token, key or private-key block. The load test's fake secret is built at run time (`fakeSecret` in `hook_test.go`, on main).
- Findings:
  - **G1, blocking.**
    - Requirement: spec "Resume from Last-Event-ID", scenario "Empty snapshot cursor" ("followed by live events"), for a session held only in memory.
    - The docs say otherwise than the code does: design.md:142, the degraded-store risk, says "A client without `Last-Event-ID` on a memory-only session starts live". ARCHITECTURE.md:846, in §8, says such a connection "gets the session from its first event, then live".
    - Setup: the store refused the session's entry, or was unusable at open, and the pipeline holds the session.
    - What happens: a stream without `Last-Event-ID` ends at once with no message, both with `?session=` and following the current session.
    - Cause: `replay`'s count pass fails with a store error that `notRecorded` does not match. So `case err != nil` (`internal/api/stream.go:202-206`) logs a WARN and closes. Only a session whose directory does not exist (`ErrNotFound`, `stream.go:200`) goes live.
    - Loop: after a close without `resync`, a client that follows §8 reconnects with the last frame it applied. Here there is none, so it reconnects again without `Last-Event-ID`.
    - Evidence: the probe made 5 reconnects and got 5 closes without a message and 5 WARN lines `resume count for /v1/stream`. On the binary (4.3, section 8): `curl` exit 0 after 0 bytes.
    - When: a dashboard whose snapshot cursor is `""`, taken before that session became current, opens the stream after it became current. The likelihood is low, but once a client is in that state it never goes live. This is the loop the user decision of 2026-12-01 set out to end, in its no-`Last-Event-ID` form. Hooks are unaffected; fail-open holds.
    - Minimum fix, with no spec text change:
      - In `replay`, after `case notRecorded(err) && lastID == "":`, treat a failed count read the same way when the pipeline holds the session (`if _, live := l.liveCursor(ctx, session); live { return nil, "", true }`). This is what design.md and §8 already say.
      - A failed read for a session the pipeline does not hold keeps closing for a retry (`TestStreamResumeStoreErrors`).
      - Adopt the probe as two cases of `TestMemoryOnlySessionResume_FR83`, both without `Last-Event-ID` and with a failing count: session held → live; session not held → closed.
    - Alternative: a `resync`, so the client refetches the pipeline snapshot without the O1 gap. That adds a condition to the spec's resync rule and needs a user decision.
  - G2, follow-up: adopt `TestGate5UnusableStoreResumeAtCursor_FR83` into `internal/api/stream_memory_test.go`, so the unusable-store cause of the new scenario is tested end to end and not only through `hasFails`.
  - G3, follow-up, degraded mode. No delta scenario covers it.
    - With a store unusable at open, `GET /v1/sessions` answers 500 on every call (`internal/api/live.go:266-270`; `store.List` returns the open error).
    - `newestRecorded` (`live.go:116-119`) logs a WARN on every `/v1/state` and stream request until a session becomes current.
    - A session held only in memory never appears in `/v1/sessions`, because `List` skips a refused entry.
    - To decide: whether `/v1/sessions` answers an empty list in degraded mode; record the choice in ARCHITECTURE §15.
- Left in place:
  - the scratch dirs `gate5/{seam,ping}` (stores and logs);
  - the gate's binary `gate5/bin/specwave`;
  - the probe and its overlay.
  - No server is running, and port 4777 was never used.

Stage 5 QA record, round 3 (`specwave-qa-engineer`, 2026-12-01).
- Snapshot: 268ec53, one commit on d7a2218, with no trailer. The worktree was clean before the gate; the only edit is this file.
- Toolchain: `GOTOOLCHAIN=go1.27.4`. The gate held the heavy-test slot.
- Load average is given with every timing figure; it was 2.47–10.27 during this gate.
- Scratch output: session scratchpad `wf2-add-state-stream-api/gate5r3/`.
- What moved since the round 2 gate (e808a73):
  - Product code: only `internal/api/stream.go` (the G1 arm in `replay`) and `internal/api/live.go` (G3: `sessionStore.Degraded`, the empty listing, no WARN per request).
  - Tests: `stream_memory_test.go` and `hook_stream_test.go`.
  - Docs: ARCHITECTURE §8 and §15, `internal/hub/doc.go`, `specwave-event-model`, design.md and the proposal.
  - Byte-identical to e808a73: the hook path, `internal/pipeline`, `internal/hub/hub.go`, `cmd/specwave`, and the load and timing test files.
  - `internal/store` non-test code is byte-identical to b52aabc.
- TEST SCOPE high: see 5.1. Strict load with streams: see 4.2. Seam check on the binary, with G1 and G3: see 4.3.
- The change's timing tests, without `-race`, `-count=3` (load 3.74 → 3.60):
  - stalled-client publish p99: 55–72 µs (slowest 139–178 µs);
  - hook POST to SSE frame: 0.30–0.71 ms, and 0.38–0.60 ms on the binary;
  - a stalled handler ends 0.940–0.944 s after eviction (1 s write deadline);
  - publish to client: 59–163 µs; the hub takes 1.3–1.6 ms for 1,000 publishes.
- Repeat runs (load 3.66 → 3.95), all passing with 0 failures:
  - with `-race -count=30` (41 s): the resume, resync, memory-only, degraded, case-variant, restart, auth, viewer, state and sessions tests;
  - 100 runs at `-cpu=1,2`: the four end-to-end memory-only and degraded tests.
- Mutants on this round's product code. Run with `gate5r3/mut/mutate.py` using `-overlay` and `-race` on targeted tests (load 3.97 → 3.00); 5 of 5 killed:

  | Mutant | Killed by |
  |---|---|
  | M40: G1 arm removed | `TestMemoryOnlySessionResume_FR83/no_Last-Event-ID,_failed_count,_session_held`; both `TestMemoryOnlySessionNoLastEventIDEndToEnd_FR83` subtests |
  | M41: G1 arm always live | the two "closed" no-`Last-Event-ID` cases of `TestMemoryOnlySessionResume_FR83` |
  | M42: G3 empty list off | `TestDegradedStoreSessionsAndLog` |
  | M43: G3 WARN unconditional | `TestDegradedStoreSessionsAndLog` |
  | M44: empty list for any listing error | `TestStoreErrorsGive500` |
- Reused, labelled:
  - `TestHookLoad_NFR01`, strict 60 s, from e808a73: the hook path is byte-identical.
  - The round 1 `internal/store` timing runs: store code is byte-identical to b52aabc.
  - The round 2 keep-alive check on the real clock: the live loop is unchanged.
  - The earlier mutation tables. The G1 arm is additive, and the tests that killed those mutants pass in this round's race run.
- Secret scan of the 5,743 lines added against d7a2218: no provider-shaped token, key or private-key block. The only long quoted literal is the fixture session UUID.
- Gate probes. They are scratch only, run with `-overlay`, not committed: `gate5r3/overlay/zz_gate5r3_probe_test.go`.
  - P1 fails: finding R3-1.
  - P2 fails: finding R3-2.
  - P3 shows that a refused session entry degrades the store (`Degraded()` is true) and that its count read fails with `store.ErrUnsafePath`.
- Scenario acceptance on this snapshot:
  - All 29 rows of the Stage 3 scenario map pass. The 42 tests they name all passed in this round's race run, so this evidence is fresh.
  - Two rows gained the tests of the round 2 loop; they were updated in place.
  - Direct evidence on the binary (4.3) was added for:
    - "Empty snapshot cursor" on a memory-only session (G1);
    - "Session held only in memory" with the unusable-store cause;
    - G3.
- Earlier findings, rechecked:
  - G1 is closed: unit, end-to-end and binary checks.
  - G2 is closed: `TestMemoryOnlySessionUnusableStoreEndToEnd_FR83`.
  - G3 is closed: `TestDegradedStoreSessionsAndLog`, and section 9 on the binary.
  - F1, F2, Q1, Q3 and Q5 are still caught by their tests in the race run.
- Findings. Neither is blocking.
  - **R3-1, follow-up: a fault path with low likelihood.**
    - Requirement: "Resume from Last-Event-ID" says that without `Last-Event-ID` the stream sends "every logged event of the session from the first one". design.md and ARCHITECTURE §8 limit the G1 rule to a session held only in memory.
    - What happens: the G1 arm (`internal/api/stream.go:202-211`) goes live on any failed count read while the pipeline holds the session. Every active session is held by the pipeline, so the arm cannot tell a memory-only session from a recorded one whose read failed once.
    - Probe P1, `TestGate5r3TransientCountFailureOnRecordedSession`. A recorded, healthy session has 3 logged events, and one count failure is injected.
      - A client without `Last-Event-ID` gets only the next live event. The 3 logged events are never sent, and no resync follows.
      - Without the fault, the client gets the 3 replayed events, then the live one.
      - On e808a73 the stream closed for a retry, and the retry replayed.
    - Trigger: an I/O error while reading an open session's log, or a narrow eviction race past `MaxSessions` (256). The gate could not reach it without fault injection. Q5, a fault path, was a follow-up in round 1; this is the same class.
    - Minimum fix:
      - Add `&& l.store.Degraded()` to the condition at `stream.go:202`. Both memory-only causes degrade the store (probe P3, and `unusableStore`).
      - Give the held case of `TestMemoryOnlySessionResume_FR83` a stand-in whose `Degraded()` is true.
      - Add a case "failed count, store not degraded, session held", which expects the stream closed.
      - No spec or doc text changes: §8 already says "such a session".
  - **R3-2, follow-up: degraded mode, edge input.**
    - Setup: a store unusable since open, and a `?session=` the pipeline does not hold.
    - What happens (probe P2):
      - `/v1/state` answers 500 `{"error":"internal error"}`; the spec scenario "Unknown session" says 404.
      - `/v1/stream` closes without a message with an unknown `Last-Event-ID`, where the scenario "Unknown id" says `resync`. It also closes without one.
      - Each of these requests logs a WARN.
      - Code: `internal/api/live.go:164-176`, `internal/api/stream.go:162-177` and `stream.go:212`.
    - The dashboard reaches this only with a stale or hand-written `?session=`: the listing is empty in that mode, and the current session comes from the pipeline.
    - Same class as stage 3's O2, and as the design rule "a failed lookup for a session the pipeline does not hold ends the stream for a retry".
    - To decide, and to record in ARCHITECTURE §15 as G3 was: treat reads from a store unusable since open as "not recorded" (404, `resync: unknown_id`, live), or keep the documented behaviour.
- Left in place:
  - the scratch dirs `gate5r3/{seam,mut,overlay}` and their logs;
  - the gate's binary `gate5r3/bin/specwave` and the compiled `gate5r3/api.test`.
  - No server is running, and port 4777 was never used.

## Workflow follow-up

- Archive only after 7.1 passes: docs-keeper sweep, `openspec validate add-state-stream-api --strict`, `openspec archive add-state-stream-api`, check the `live-stream-api` main spec Purpose, mark the ROADMAP row archived.
- Wiring with `add-hook-ingest` (whichever merges second): pass the `serve` hub as the pipeline's `Publisher`, `api.Options.Store` = the opened store, `api.Options.Live` = the pipeline; then run 4.1–4.3. Done 2026-11-30 in this change (3.7, 4.1); 4.2 and 4.3 remain with `specwave-qa-engineer`.
- Cleanup per config: servers this change started (by PID), load-test output, scratch store dirs.
