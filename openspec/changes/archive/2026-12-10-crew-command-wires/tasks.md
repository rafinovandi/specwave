# Tasks

## 1. Risk and gates

- [x] 1.1 Preflight, run at planning time on 2026-12-10 from `.claude/worktrees/crew-command-wires`:
  - `git status --short --branch`: `## change/crew-command-wires...origin/main`, with only `openspec/changes/crew-command-wires/` untracked.
  - `openspec validate crew-command-wires --strict`: `Change 'crew-command-wires' is valid`.
  - Toolchain: go1.24.1, node v20.19.0, pnpm 10.33.4, openspec 2.3.0. `web/node_modules` is absent, so `make build` installs it with `--frozen-lockfile`.
  - `lsof -i :4777`: **BUSY**. The user's own server has a Chrome tab and Claude Code 2.1.334 connected. It is never stopped or killed. Every server and e2e run uses `--port 0` or a free port.
  - Every run uses a scratch `store.dir` under the session scratchpad, never the user's `.specwave/`.
  - Apply reruns steps 1 to 5 of PREFLIGHT before stage 1 and records the result here.
- [x] 1.2 Before stage 1, confirm in `openspec/ROADMAP.md` that rows 56 `crew-card-liveliness` and 57 `crew-canvas-zoom` are archived, or that the user accepts them as merged and in flight. Status 2026-12-10: 57 is merged and archived (#89); 56 is in PR #96 (auto-merge pending) and this branch sits one commit above its head b77a806, so it builds on its head card and sub-card layout and on the zoom structure. Rebase this branch on them, then verify with `git log --oneline main..HEAD` and `git merge-base --is-ancestor <their merge commits> HEAD`. Row 55 `show-agent-models` is independent.
- [x] 1.3 Record the risk level **moderate** and its reason: an ordinary behaviour change in the dashboard (`web/` only). It changes the crew canvas, message stream, and replay views, with no projector, schema, hook path, auth, approval, steering, redaction, or export code. It is not SEC-marked. The privacy default for prompt text is a decision for the user (proposal), not a risk-level driver. Verified when this line names the level and the reason.
- [x] 1.4 Record the roles per stage:
  - stage 1: `specwave-frontend` (all of `web/src`);
  - stage 4: `specwave-qa-engineer` (`web/e2e`);
  - Documentation group: `specwave-docs-keeper`;
  - stage 5: `specwave-qa-engineer`, plus `specwave-security-reviewer` as a read-only helper check of the prompt display (SEC-09, SEC-10, FR-71).

  Verified when this line names each role.
- [x] 1.5 Record the skipped stages and gates, with reasons:
  - Stage 2 contract check: the change reads only neutral CrewEvent keys already in ARCHITECTURE §5 (`note` `user_prompt`: `prompt`, `prompt_len`; `msg.*`: `from`, `to`; `agent.parent_id`). It reads no harness payload field and no OpenSpec output.
  - Stage 3 golden and parity work: no projection or reducer rule moves.
  - NFR-01 load test and fail-open checks: the hook path is untouched.

  The 400 px viewport is **not** skipped, because the command panel adds layout. Verified when this line lists each skip.
  - Note (2026-12-10, stage 3): the orchestrator ran stage 3 anyway as a scoped test pass by `specwave-qa-engineer` (evidence under 4.4). Parity was not run: `git diff --stat b77a806 HEAD -- web/src/state/store.ts web/src/state/parity.test.ts testdata/ internal/ cmd/` prints nothing, so no reducer rule moved.
- [x] 1.6 Record the skills that apply:
  - `specwave-invariants` (every role);
  - `specwave-design-system` and `frontend-design` (all `web/` work);
  - `specwave-event-model` (the store `observe` notices and replay driver);
  - the `openspec-apply-change` and `openspec-archive-change` workflow skills.

  `specwave-hook-contract` and `specwave-openspec-contract` do not apply. Verified when the stage 1 brief names these skills and the handoff says which were loaded.

## 2. Hand-off feed and replay seeks (owner: specwave-frontend)

- [x] 2.1 After rows 56 and 57 land, confirm the DOM contract the walker relies on with `grep -n "data-agent-id\|data-agent-members\|data-key\|data-from\|data-to" web/src/components/*.tsx`:
  - each card carries `data-key`, `data-agent-id`, and, for a group, `data-agent-members`;
  - each wire is a `path.sw-wire` with `data-from` and `data-to`;
  - run sub-cards say whether they have their own wire;
  - the stage element under the zoom transform is named.

  Record the findings in the stage 1 handoff. Verified by the grep output quoted there.
  - Evidence (2026-12-10, stage 1): `grep -n "data-agent-id\|data-agent-members\|data-key\|data-from\|data-to" web/src/components/*.tsx` shows `AgentCard.tsx:117-120` (`data-key`, `data-agent-id`, `data-agent-members` when a group has more than one member), `WorkflowCard.tsx:45` (`data-key` only, no agent id), `RunCard.tsx:48-49` (`data-key` and `data-run-agent`, **no** `data-agent-id`), `CrewCanvas.tsx:443` (`.sw-crew__stage`, `data-testid="crew-canvas"`), `CrewCanvas.tsx:450-451` (`path.sw-wire` with `data-from` and `data-to`). Run sub-cards have no wire of their own (useWires skips `run:` keys), so a walk ends on the head card; the stage under the zoom transform is `.sw-crew__stage`.
- [x] 2.2 In `web/src/state/replay.ts`:
  - add `isSeeking()`: true while `show()` folds events for a seek, a scrub, `seekToTime`, or an export's initial seek; false for a play tick and for Step;
  - expose the current speed to observers.

  Verified by new cases in `web/src/state/replay.test.ts`: `isSeeking()` is observed as true inside a forward seek's `applyAll` and false inside a tick and a step, and as false after each.
  - Evidence: `web/src/state/replay.ts` exports `isSeeking()` (module counter, set by `show()` for a seek, scrub, `seekToTime`, play-from-end, and an export's first seek; not for a tick or `step()`) and `replaySpeed()`. `pnpm --dir web exec vitest run src/state/replay.test.ts`: 122 passed, including the new `isSeeking` block (true inside a forward seek and `seekToTime`, false inside a tick and a step, false after each, false after an observer throws).
- [x] 2.3 In `web/src/state/handoffQueue.ts`:
  - `Handoff` gains `ts` and the kinds `start`, `finish`, and `prompt` (light only), still with no body;
  - `feedHandoffs` becomes `store.observe` based (design D1): `msg.*` from the payload `from` and `to`, `agent.spawn` from its parent (`main` when empty) to the agent, and `agent.stop` from the agent to its State parent, with `main` skipped;
  - live freshness is the wall clock (`FRESH_MS`); in replay and export, events applied during a seek are history;
  - coalescing by sender, receiver, and direction within `COALESCE_MS = 5000` of recorded time: a message upgrades a waiting twin in place, and a twin that has played or is playing drops the later one;
  - the cap of 20 and `BUSY` are unchanged.

  Verified by `web/src/state/handoffQueue.test.ts` cases:
  - a snapshot `replace` plays nothing;
  - a live event older than 15 s plays nothing;
  - a replay tick with an old `ts` plays;
  - a seek plays nothing;
  - spawn plus brief gives one `brief`;
  - stop then report within 5 s gives one;
  - stop then report after 6 s gives two;
  - 30 in a burst gives 20 waiting and `dropped` 10.
  - Evidence: `web/src/state/handoffQueue.ts` (observe-based feed, kinds `start`, `finish`, `prompt`, `COALESCE_MS`, `has`/`prune`, `reset`), shared freshness rule `web/src/state/fresh.ts`. `vitest run src/state/handoffQueue.test.ts`: 25 passed (snapshot replace plays nothing; live event older than 15 s plays nothing; replay tick with an old `ts` plays; a seek plays nothing; spawn plus brief gives one `msg.brief` in either order; stop then report within 5 s gives one; after 8 s gives two; 30 in a burst give 20 waiting and `dropped` 10). `src/state/handoffReplay.test.ts` (5 passed) runs the bundled demo: play yields hand-offs by recorded time, a scrub yields none, at 8x the queue never exceeds 20. Refinement recorded: the queue stamps each hand-off with a wall-clock `born`, which the player uses (see 3.2).
  - Reopened by stage 3 (2026-12-10): message-stream › "Start with a brief" fails when the `agent.spawn` and its `msg.brief` arrive as two batches. The server flushes each SSE frame on its own (`internal/api/stream.go`), and `stream.ts` applies each read chunk as one `applyAll`, so the player's microtask takes the start before the brief is observed. The brief is then dropped, and the walk plays and is announced as "Start". Failing: `src/components/crew-command-wires.test.tsx` "under reduced motion the one announcement says \"Brief\"" (`expected [ 'main to qa-engineer: Start' ] to deeply equal [ 'main to qa-engineer: Brief' ]`) and "with motion the one walk plays in the brief's kind" (`expected [ 'start' ] to deeply equal [ 'brief' ]`). Owner: `specwave-frontend`.
  - Fixed (2026-12-10, frontend): `Handoff.phase` (`held`, `played`) and `HOLD_MS = 60`; `HandoffSpark` marks an item `held` when it takes it and holds a start or finish for the beat, and `feedHandoffs` upgrades a waiting or `held` twin. `vitest run src/components/crew-command-wires.test.tsx src/state/handoffQueue.test.ts`: the two "Start with a brief" cases pass (waits moved to `HOLD_MS` plus a margin), plus a new held-twin case.
- [x] 2.4 Start the feed once in `web/src/state/live.ts`, beside `trackPauseNotices`, for the live, replay, and export drivers. Remove the `feedHandoffs` effect from `MessageStream.tsx`, keeping the click and Enter replay push, which bypasses coalescing. Verified by `web/src/components/MessageStream.test.tsx` (click and Enter still push one hand-off; mounting the list pushes none) and `web/src/state/live.test.ts` (the feed is subscribed exactly once).
  - Evidence: `feedHandoffs(liveStore, handoffs)` and `trackPrompts(liveStore)` start once at the top of `web/src/state/live.ts`; `MessageStream.tsx` no longer feeds or renders the player and keeps the click and Enter push. `vitest run src/components/MessageStream.test.tsx`: mounting pushes none, click and Enter push one, the light and `stream-live` are gone from the list. `src/state/live.test.ts`: one hand-off per applied message, a snapshot replace plays none.

## 3. Wire walk, spark, and card glow (owner: specwave-frontend)

- [x] 3.1 Add `web/src/state/wireWalk.ts` (design D2), replacing `wireGeometry.ts`. It provides `WireWalkContext` with a DOM walker that does the following:
  - resolves cards by `data-agent-id`, then `data-agent-members`;
  - climbs parents through `path.sw-wire[data-to]`;
  - joins the climbs at the lowest common card;
  - samples each hop's path in stage coordinates, at most 48 points per hop, reversing an upward hop;
  - returns `{ points, stops }`, or `null` when a card is not drawn;
  - falls back to a straight segment with no common card, and to path end points without `getTotalLength`.

  Keep `translation()` for `useWires`. Verified by a new `web/src/state/wireWalk.test.ts`: chain main → `wf:` run → member gives three stops in order; a report from a depth-2 child gives one hop reversed; a grouped member ends at the group card; a missing card gives `null`; the same card lights only. `wireGeometry.test.ts` is migrated or removed with it.
  - Evidence: `web/src/state/wireWalk.ts` (`WireWalkContext`, `domWalker`, `translation`, `pathEnds`; `wireGeometry.ts` and its test removed with `git rm`). `vitest run src/state/wireWalk.test.ts`: 15 passed (main to a workflow member gives `main`, `wf:r1`, `member` in order; a depth-2 report is one reversed hop; a grouped member ends at the group card; a missing card gives `null`; one card lights only; no common card is one straight segment; a wire with no path is a straight hop with `settled: false`; at most 48 points a hop with `getTotalLength`; a cycle terminates).
- [x] 3.2 Move `HandoffSpark` into `CrewCanvas.tsx` (design D3, D5):
  - the spark element sits inside `.sw-crew__stage` (stage coordinates, above wires and cards);
  - the reduced-motion live region keeps `data-testid="stream-live"`;
  - pacing is `HOP_MS = 700` per hop, `WALK_MAX_MS = 2100`, half with 5 or more waiting, divided by the replay speed, floor `HOP_MIN_MS = 120`;
  - the player drops what is waiting on mount and when `visibilitychange` makes the tab visible;
  - a `prompt` item lights its card only and is not announced.

  Verified by `web/src/components/HandoffSpark.test.tsx`: hops play in order without overlap; the durations at 1×, busy, and 8× are 700, 350, and 120 ms per hop; a skip happens when the walker returns `null`; the backlog is dropped on mount; under reduced motion the walk is announced and no animation starts. Also verified by `web/src/components/CrewCanvas.test.tsx` and `web/src/components/crew-perf.test.tsx`, which must stay green.
  - Evidence: `HandoffSpark.tsx` mounted by `CrewCanvas.tsx` inside `.sw-crew__stage` (and in the empty canvas), `stream-live` kept. `vitest run src/components/HandoffSpark.test.tsx`: 25 passed (order without overlap; 700, 350 and 120 ms a hop at 1x, busy and 8x; a null walk is skipped; a hand-off waits up to `SETTLE_MS` for a card or wire drawn a frame later; a backlog older than 1 s is dropped on mount and on `visibilitychange`; reduced motion announces and animates nothing). `CrewCanvas.test.tsx` (28, incl. a real-DOM walk with the lit cards) and `crew-perf.test.tsx` are green. Refinement: the mount and visibility drop keeps a hand-off pushed in the last 1 s (`STALE_MS`), so the first start of a session, whose card is drawn a frame after the push, is not lost; older waiting ones are dropped as the task says.
  - Reopened by stage 3 (2026-12-10): session-replay › "Faster speed" ("At 4× and 8× each hand-off is shortened by the speed", at most a quarter of its 1× time at 8×) fails for walks of 5 or more wires. The `HOP_MIN_MS` floor applies per wire, but the 1× time is capped at `WALK_MAX_MS`. The canvas draws any depth (`crew-model.ts`), so such a walk can be drawn, although no recorded session or golden in the repo has one. Failing: `crew-command-wires.test.tsx` "at 4x and 8x a walk of 1 to 6 wires takes at most a quarter of its 1x time" (`5 wires at 8x: 600 ms > 525 ms`, `6 wires at 8x: 720 ms > 525 ms`, same at 4x). Fix either the floor in `walkMs`, or the spec and design D5 wording, which needs the spec owner's decision. Owner: `specwave-frontend`.
  - Fixed (2026-12-10, frontend; design D5 reworded): `walkMs` caps a walk at `span / min(speed, 4)`, so at 4x and 8x no walk exceeds a quarter of its 1x time; single-hop and busy numbers are unchanged (700, 350, 120). `walkMs(5, 0, 8)` is now 525 (was 600). The "Faster speed" case passes for 1 to 6 wires.
- [x] 3.3 Card glow (design D4):
  - the player sets `data-lit="<kind>"` on each reached card at its stop offset, removes it after `GLOW_MS = 1400`, and restarts on a re-light with a reflow;
  - `crew.css` gives the `[data-lit]::after` floor gradient a kind token (`--kind-*`, `--primary` for `start`, `finish`, and `prompt`), with no colour literal;
  - the spark rules move from `stream.css` to `crew.css`.

  Verified by `HandoffSpark.test.tsx` (attribute set and cleared on time, never under reduced motion), `pnpm --dir web lint` (no colour literal), and `make build` (the CSP-safe dist check passes).
  - Evidence: `data-lit` set on each reached card at its stop offset, cleared after `GLOW_MS = 1400`, restarted with a reflow, never under reduced motion (`HandoffSpark.test.tsx` glow block, fake timers). `crew.css` holds the spark and `[data-key][data-lit]::after` floor gradient from `--kind-*` and `--primary` (no colour literal); spark rules removed from `stream.css`. `pnpm --dir web lint`: `lint ok: 15 stylesheets, 80 source files`. `pnpm --dir web build`: `dist ok: 11 files, 337.2 KB total` and `export ok`.
- [x] 3.4 Add start and finish words for announcements:
  - `messageText.ts` `announcement()` gains the `start` and `finish` kinds;
  - `handoff.kind.start` and `handoff.kind.finish` go in `web/src/i18n/en.json` and `id.json`.

  Verified by `web/src/components/crew-strings.test.ts` or the i18n key test (both locales, same slots) and by a `MessageStream.test.tsx` or `HandoffSpark.test.tsx` case that reads "main to backend-engineer: Start".
  - Evidence: `messageText.ts` `kindWord` maps `start` and `finish` to `handoff.kind.start` and `handoff.kind.finish` (`en`: Start, Finish; `id`: Mulai, Selesai). `HandoffSpark.test.tsx` reads `main to backend-engineer: Start` and `a ke b: Mulai`; `src/i18n/i18n.test.ts` and `pnpm --dir web lint` check both locales have the same keys and slots.

## 4. Command panel (owner: specwave-frontend)

- [x] 4.1 Add `web/src/state/command.ts` (design D7, D8):
  - `latestPrompt`, an in-memory observable of `{ session, id, ts, text, len, fresh }`;
  - `trackPrompts(store)`, reading `note` events of type `user_prompt` only, with `fresh` from the D1 rules;
  - `rebuildPrompt(shown)`;
  - `exportContent`, set by `exported.ts`;
  - a pure `promptView(text)`: whitespace collapsed, leading `/command` token, 120 code points by `Array.from`, `…` when cut;
  - a pure `startedAfter(state, ts)`: agents with parent `main` and workflow runs launched by `main`, started at or after `ts`, in start order then id, capped at 8 with the rest counted.

  Wire `trackPrompts` in `live.ts`, and `rebuildPrompt` in the `onSeek` of `live.ts` and `exported.ts`. Verified by a new `web/src/state/command.test.ts`:
  - `task_notification` is ignored;
  - a newer prompt replaces the old one;
  - another session gives an empty prompt;
  - capture off gives `len` and no text;
  - a seek gives `fresh` false;
  - 300 code points with newlines become 120 plus `…`;
  - `/openspec-apply x` gives a token;
  - an emoji and a lone surrogate are counted as code points;
  - 12 started agents give 8 plus 4.
  - Evidence: `web/src/state/command.ts` (`latestPrompt`, `trackPrompts`, `rebuildPrompt`, `exportContent`, `promptView`, `startedAfter`, `noticeKind`); wired in `live.ts` (`trackPrompts`, `onReplaySeek` for `rebuildPrompt`) and `exported.ts` (`exportContent`, `onReplaySeek`). `vitest run src/state/command.test.ts`: 20 passed (`task_notification` ignored; a newer prompt replaces; capture off gives `len` and no text; a seek gives `fresh` false; 300 code points with newlines become 120 plus the ellipsis; `/openspec-apply x` gives a token; an emoji counts as one code point and a lone surrogate as U+FFFD; 12 started agents give 8 plus 4). `exported.test.ts` covers the export content flag and a backward scrub.
- [x] 4.2 Add `web/src/components/CommandPanel.tsx` and `command.css` (design D9), rendered by `CrewCanvas` between the crew header line and the zoom viewport, outside the zoom transform:
  - `role="group"` labelled by a visible `<h3>`;
  - the pill holds the command token, the text, and the time, all as text nodes;
  - an `aria-hidden` send button that is not focusable;
  - a `<ul>` of entries with an `aria-hidden` initials badge, the name as text, and `StatusBadge`, followed by "+N more";
  - CSS-dashed connectors in an `aria-hidden` layer;
  - the empty-state line;
  - the "not stored", "not in this export", and "not available" notices;
  - one-time Web Animations API motion only when `fresh` and motion is allowed, with the orchestrator light pushed as a `prompt` item;
  - tokens only, and the narrow-screen stacking rule.

  Verified by a new `web/src/components/CommandPanel.test.tsx`:
  - markup in a prompt stays literal with no element created;
  - the capture-off, redacted-export, and empty-state texts;
  - status word and icon on each entry;
  - no element with `tabindex >= 0` and no `button` in the tab order;
  - under reduced motion or with `fresh` false, `element.animate` is never called;
  - Indonesian strings after `chooseLang('id')`.
  - Evidence: `CommandPanel.tsx` and `command.css`, rendered by `CrewCanvas` above the zoom viewport. `vitest run src/components/CommandPanel.test.tsx`: 28 passed (markup in a prompt stays literal, no element created; capture-off, redacted-export and empty-state texts; status word and icon on every entry; no `button`, link or `[tabindex]` in the panel; no `animate` call under reduced motion or with `fresh` false; typing, press and the orchestrator light once for a fresh prompt; a late agent animates only its own entry and wire; Indonesian strings after `chooseLang('id')`). Not run here: the axe scan and the 400 px view, which are stage 4 browser checks (`web/e2e`).
  - Reopened by stage 3 (2026-12-10): session-replay › "Hand-offs play during playback" (the panel illustration plays on play and Step "as in a live session") fails whenever playback applies a prompt id the panel has already rendered. `played.current` keeps the id through a history render and through the empty state. So an export opened at its end and then played never types the prompt in, and a demo rewound and played again does not play it a second time. Hand-offs do play in both cases. Failing: `crew-command-wires.test.tsx` "Export opens at the end, then Play from the start" (`expected +0 to be 1`) and "a demo rewound and played again plays the illustration again" (`expected 1 to be 2`). The existing case "a prompt rendered twice plays once" sets a new fresh notice with the same id and expects no replay, so it needs revisiting with the fix: in practice that input only comes from playback after a rewind. Owner: `specwave-frontend`.
  - Fixed (2026-12-10, frontend): `CommandPanel` clears `played` when no prompt is shown, so the same prompt applied after a scrub back before it plays again; a prompt rendered twice with no gap still plays once (existing test unchanged, one new test added). Both failing cases pass.
- [x] 4.3 Add the `command.*` keys to `web/src/i18n/en.json` and `id.json` (design D10). Verified by `pnpm --dir web lint` (keys in both locales, slots match, no literal string) and by the i18n tests already in `web/src/i18n`.
  - Evidence: 13 `command.*` and 2 `handoff.kind.*` keys in `web/src/i18n/en.json` and `id.json`; `pnpm --dir web lint` passes (keys in both locales, slots match, no literal string in JSX). The Indonesian wording still needs the native-speaker check recorded in design.md Open Questions.
- [x] 4.4 Run the unit and build checks for this group and groups 2 and 3, following TEST SCOPE for a moderate change. There is no Go package change, so no `go test` is required beyond `make build`:
  - `pnpm --dir web exec vitest run src/state/handoffQueue.test.ts src/state/replay.test.ts src/state/live.test.ts src/state/wireWalk.test.ts src/state/command.test.ts src/state/exported.test.ts src/components/HandoffSpark.test.tsx src/components/MessageStream.test.tsx src/components/CrewCanvas.test.tsx src/components/CrewCanvas.live.test.tsx src/components/crew-perf.test.tsx src/components/crew-strings.test.ts src/components/CommandPanel.test.tsx src/components/App.test.tsx src/components/App.view.test.tsx src/components/ReplayControls.test.tsx`, plus every other file that `grep -rl "handoffQueue\|wireGeometry\|HandoffSpark\|replay'\|command'" web/src` finds;
  - `pnpm --dir web lint`;
  - `make build`;
  - `make smoke`, using a scratch dir and never port 4777.

  Verified when the handoff quotes each command with its pass count.
  - Evidence: `vitest run` over the listed files plus `ChangeSwitcher`, `ApprovalInbox`, `handoffReplay`: 19 files, 546 passed; `pnpm --dir web test`: 69 files passed, 1670 passed, 1 skipped; `pnpm --dir web lint`: ok; `pnpm --dir web exec tsc --noEmit`: clean; `pnpm --dir web build`: ok (CSP-safe dist check, export page hashed). `make smoke` was not run (it rebuilds the shared `dist/` while other roles work); its check was done by hand instead: `CGO_ENABLED=0 go build` of `./cmd/specwave` into the scratchpad (9.9 MB), `serve --port 0 --detach` with a scratch store dir, `GET /` answered `200` with the CSP, `nosniff` and `Referrer-Policy: no-referrer` and the new `assets/index-*.js`, then `stop`. Port 4777 was not touched.
  - Stage 3 (`specwave-qa-engineer`, 2026-12-10; skills specwave-invariants, specwave-event-model, specwave-hook-contract), TEST SCOPE scoped to moderate.
    - Files run: the 32 web test files that import a changed module, found by grep over `web/src` for imports of `CommandPanel`, `CrewCanvas`, `HandoffSpark`, `MessageStream`, `messageText`, `command`, `exported`, `fresh`, `handoffQueue`, `live`, `replay`, `wireWalk`, and `i18n/{en,id}.json`. Also `App.view.test.tsx`, which 4.4 names, and the one new file.
    - Baseline before the new tests: 33 files, `Tests 834 passed (834)`.
    - New file `web/src/components/crew-command-wires.test.tsx` has 7 tests, each named with its TRD id. It covers the seams no per-module test reaches:
      - spawn and brief in two stream chunks (FR-43, NFR-09);
      - the panel illustration on export Play and on a demo rewind (FR-72, FR-45);
      - 4× and 8× pacing for 1 to 6 wires (FR-72);
      - the light on a bent wire, start to end and back (FR-43);
      - nothing persisted: no storage, history, or fetch, and the URL unchanged (SEC-10).
    - After: 34 files, `Tests 5 failed | 836 passed (841)`. The 5 failures are the 3 defects recorded under 2.3, 3.2, and 4.2. "Light follows the wire" and "Nothing persisted" pass.
    - Parity not run: no reducer move (note under 1.5).
    - `pnpm --dir web lint`: `lint ok: 15 stylesheets, 80 source files, index.html`; `tsc --noEmit` clean.
    - Go evidence for the scenarios that depend on the server (no Go change):
      - `go test ./internal/export/ -run 'TestDefaultExportHasNoContent|TestRedactedExportKeepsModelDropsNotePath'`: both PASS (a default export has no prompt text, and a `user_prompt` note keeps only its type, so the panel says "not in this export");
      - `go test ./internal/redact/ -run TestEventTwoSecretsInBrief`: PASS (a `prompt` string is masked to `[redacted]`).
    - Reopened 4.4: rerun this file list once 2.3, 3.2, and 4.2 are fixed.

## 5. Browser checks (owner: specwave-qa-engineer, stage 4)

- [ ] 5.1 Add `web/e2e/specs/crew-command-wires.spec.ts`, `web/e2e/playwright.crew-command-wires.config.ts`, and `web/e2e/crew-command-wires.setup.ts`. SKIPPED: user decision 2026-12-10 ("skip e2e yg paling berat dan skip CI"); no Playwright spec written or run.
  - **Servers:** `specwave demo` or `specwave replay` of a recorded session for the replay scenarios, and `specwave serve --port 0` fed with recorded hook payloads for the live ones. Every server gets a scratch store dir on 127.0.0.1 and never port 4777.
  - **Tests:** one `test()` per delta-spec scenario the browser can show, titled `<capability> › <scenario>` exactly as in the specs, each WHEN and THEN a `test.step()`.
  - **Recording:** a full-page screenshot after every step; screenshot on, with video and trace `retain-on-failure`.
  - **Projects:** 1280 and 400 viewports (the panel changes layout), light and dark themes, and reduced-motion projects.
  - **Axe:** a scan per view with no serious issues.
  - **Network:** every non-loopback request is blocked with `page.route` and logged; any logged request fails the run.
  - **Report:** HTML report in `<scratchpad>/crew-command-wires-e2e/report/`, `open: never`.
  - **Not in e2e:** "Export file contains no prompt text" is covered by the existing `internal/export` redaction tests (`go test ./internal/export/ -run Redact`, run and quoted). "Secret in a prompt" is covered by `internal/redact` tests, which are quoted, and shown in the browser only if a recorded session carries a masked prompt.

  Verified by the run's `results.json` counts.
- [ ] 5.2 Update `web/e2e/specs/add-message-stream.spec.ts` for the moved spark: SKIPPED: user decision 2026-12-10 ("skip e2e yg paling berat dan skip CI"); no Playwright spec written or run.
  - keyframes are in stage coordinates along the wire path, so check that the first and last points lie on the sender's and receiver's card edges within 1 px, not at the centres;
  - the spark is inside `[data-testid="crew-canvas"]`;
  - the `stream-live` region is now in the crew region.

  Verified by running that config's titles touching hand-offs with `--grep "Two messages at once|Replay by click|Keyboard only|Reduced motion enabled"`, all passing.
- [ ] 5.3 Regression: `grep -l "handoff-spark\|stream-live\|crew-canvas\|agent-card\|sw-wire\|replay-controls" web/e2e/specs/*.ts`. Run only the titles that open the crew view or replay controls with `--grep`, per config: `add-crew-canvas`, `add-session-replay`, `add-demo-session`, `add-html-export`, `add-workflow-runs`, and any other config the grep lists. Verified when the run lists each config, title pattern, and pass count. SKIPPED: user decision 2026-12-10 ("skip e2e yg paling berat dan skip CI"); no Playwright spec written or run.
- [ ] 5.4 Add the new config's measured units to `web/e2e/durations.json` and confirm that `pnpm --dir web e2e:plan` packs every new test exactly once. Verified by the plan's coverage proof output. SKIPPED: user decision 2026-12-10 ("skip e2e yg paling berat dan skip CI"); no Playwright spec written or run.
- [ ] 5.5 Give the user a table of scenario, viewport, theme, motion, pass or fail, and the absolute video and screenshot paths, plus the absolute path of the report's `index.html` with `npx playwright show-report <dir>`, without opening the browser. Stage 4 is complete when the user has had it. Findings go back to groups 2 to 4. SKIPPED: user decision 2026-12-10 ("skip e2e yg paling berat dan skip CI"); no Playwright spec written or run.

## 6. Documentation (owner: specwave-docs-keeper)

- [x] 6.1 Update `docs/TRD.md`:
  - §3.1 Messages row: hand-offs animated along the wires, and the latest prompt with the agents it started;
  - §5.5: amend FR-43 (chain walk along the drawn wires, reached cards light, start and finish hand-offs coalesced with messages, replay playback by recorded time; acceptance: reduced motion announces instead);
  - add FR-45 (command panel: latest user prompt as text, within the 120-code-point default, the capture-off and redacted-export notices, the started agents).

  Verified with `grep -n "FR-43\|FR-45" docs/TRD.md`.
  Evidence (2026-12-10): TRD §3.1 Messages row, FR-43 amended, FR-45 added (no collision: FR-38 and FR-39 taken by zoom, FR-45 free); `grep -n "FR-43\|FR-45" docs/TRD.md` finds both.
- [x] 6.2 Update `docs/ARCHITECTURE.md`:
  - §12 tree: `wireWalk.ts` replaces `wireGeometry.ts`, and `CommandPanel.tsx` and `state/command.ts` are added;
  - §12 Motion bullet: observed feed, coalescing, chain walk, glow, pacing numbers, stage-mounted spark, backlog drop;
  - §12 "One reducer, three drivers" and Replay bullets: seeks are history, and play and step animate;
  - §5 `user_prompt` row: the dashboard reads it as a notice;
  - §11: the dashboard shows the latest prompt as text, already masked, and never persists it;
  - §16: add ADR-079 with the three decisions and the user's answer on the privacy default.

  Verified with `grep -n "ADR-079\|CommandPanel\|wireWalk" docs/ARCHITECTURE.md`.
  Evidence: §12 tree (wireWalk.ts, fresh.ts, command.ts, CommandPanel.tsx), Motion bullet, new Command panel bullet, Replay bullet (isSeeking), §5 `user_prompt` row, §11 Secrets row, ADR-079 row (079 free; 082 is the highest used) and ADR-078 amended in place (no mapping needed).
- [x] 6.3 Update the `README.md` "What v0.1 will include" Messages bullet so that it mirrors TRD §3.1. Verified by a diff of the two lines.
  Evidence: README Messages bullet equals the TRD §3.1 Messages cell.
- [x] 6.4 Update the `CLAUDE.md` "Current state" paragraph: the command panel, and hand-off walks in place of sparks. Verified with `grep -n "command panel" CLAUDE.md`.
  Evidence: CLAUDE.md "Current state" names the command panel and the wire walks.
- [x] 6.5 Update `.claude/skills/specwave-design-system/SKILL.md`: `CommandPanel` in the component list; under Accessibility, no glow, no walk, and the panel's final frame under reduced motion; the prompt shown as text only. Verified with `grep -n "CommandPanel" .claude/skills/specwave-design-system/SKILL.md`.
  Evidence: design-system skill lists `CommandPanel`, the reduced-motion line, and text-node prompt.
- [x] 6.6 Check `.claude/skills/specwave-event-model/SKILL.md` for the store `observe` notices (hand-off feed and prompt) and update it if it lists them. Confirm that `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, and `site/index.html` need no change. Verified when the sweep report records each file as updated or unchanged, with the reason.
  Evidence: event-model skill `user_prompt` mention updated (command panel notice). Unchanged: docs/RESEARCH.md (no new claim), docs/LOGO.md, docs/CONFIG.md (no config key), site/index.html (prototype, its "replay the hand-off" copy still true); ROADMAP row 58 FR-45 "(new)".
- [x] 6.7 Run the docs-keeper sweep over TRD, ARCHITECTURE, README, CLAUDE.md, and the `specwave-*` skills for any stale mention of "spark", "straight line", "wireGeometry", or "15 s" in the replay context. Verified by the sweep report.
  Evidence: swept TRD, ARCHITECTURE, README, CLAUDE.md, skills: stale "spark" in CLAUDE.md and design-system skill, wireGeometry and the 15 s rule in ARCHITECTURE §12 and ADR-078 were amended in place; remaining "15 s" hits are the live catch-up rule (correct) and the unrelated start-lock wait.
- [x] 6.8 Run `git diff --stat main -- assets/logo/ docs/LOGO.md`. Verified when it prints nothing.
  Evidence: `git diff --stat main -- assets/logo docs/LOGO.md` printed nothing.

## 7. Review

- [x] 7.1 Stage 5 gate for **moderate**: `specwave-qa-engineer` checks acceptance and test evidence against every scenario of `command-panel`, `message-stream`, and `session-replay` in this change. Helper: `specwave-security-reviewer` gives a read-only verdict on the prompt display (text nodes only, nothing persisted or requested, no prompt text in a default export, CSP-safe motion). Each ends with ship or do-not-ship and the minimum fix set. Verified when both verdicts are recorded here.
  - Security helper (2026-12-10, `specwave-security-reviewer`, read-only): **VERDICT: pass** on the prompt display (text nodes only, nothing persisted or requested, no prompt text in a default export, CSP-safe motion). Final gate: **ship**.
  - QA gate, round 0 (2026-12-10, `specwave-qa-engineer`, read-only; skills specwave-invariants, specwave-event-model, specwave-hook-contract): **do-not-ship**. 43 of 45 delta scenarios met with test evidence, 1 unmet, 1 browser-only.
    - Evidence reused, because no code changed after loop round 1: code mtimes are all 15:36 or earlier, and `git diff b77a806 HEAD -- internal/ cmd/ testdata/ web/src/state/store.ts web/src/state/parity.test.ts go.mod go.sum hooks/ bin/` is empty, so no Go, reducer, golden, hook, or dependency change and no parity run. Reused results: `pnpm --dir web test` (70 files, 1679 passed, 1 skipped), lint ok, `tsc` clean, build ok, and the Go export and redact tests PASS (under 4.4).
    - Rerun by the gate: `pnpm --dir web exec vitest run` over the 13 test files this change adds or edits: `Test Files 13 passed (13)`, `Tests 396 passed (396)`.
    - Probes ran in a scratch copy under `<scratchpad>/wfA-crew-command-wires/gate-web/`, with the worktree untouched.
    - Unmet: session-replay › Scrub plays nothing (the panel's final frame).
      - Repro: play or Step past a prompt, then drag the scrubber forward over spawns. The new entries pop in and their wires reveal. Probe A: `GATE-A typed=1 listed=3 entry+wire animations after forward scrub=6` (expected 0).
      - Cause: `CommandPanel.tsx:64-66` keeps `live`, `played`, and `seen` for each prompt id. The early return at `:76` keeps `live.current` true through a seek. `trackPrompts` (`command.ts:58-63`) changes the notice only on a new `user_prompt`, so a forward seek never reaches the panel.
      - Minimum fix: a seek ends the illustration. In `trackPrompts`, re-set a shown fresh notice with `fresh: false` when an observed event `isHistory`. In `CommandPanel`, set `live.current = false` whenever `fresh` is false, before the `played.current === promptId` return. Add probe A as a test.
    - Requirement text not met, though the scenario passes: message-stream › Start and finish hand-offs, "SHALL play once, under the message's kind" (`specs/message-stream/spec.md:54`, TRD FR-43, ARCHITECTURE §12 Motion).
      - A message whose twin has already played is dropped (`handoffQueue.ts:197-205`), and only a 60 ms hold waits for it (`HandoffSpark.tsx:153-160`). Design D1 states this rule.
      - The demo writes every `msg.report` 300 ms after its `agent.stop`, so at 1x, 2x, and 4x no report walks or is heard as "Report". Probe B: heard `"qa to main: Finish"`, walked `"finish"`.
      - Fix one of two ways, owner's choice: reword the three texts to D1, or hold a finish until its report can arrive (a design change).
    - Nits:
      - `docs/ARCHITECTURE.md:1163` reads "(§9) The dashboard" and needs a period.
      - Tasks 5.1 to 5.5 still need the mark "skipped: user decision 2026-12-10" (outside this gate's write scope).
      - Tasks 1.2 to 1.6 are unticked.
    - Not verified in a browser (skipped: user decision 2026-12-10): command-panel › Axe and themes, the `document.getAnimations()` clauses, 400 px, and themes.
    - Helper `specwave-security-reviewer` verdict: still to be recorded.
  - QA gate, round 1 (2026-12-10, `specwave-qa-engineer`, read-only except this group; skills specwave-invariants, specwave-event-model, specwave-hook-contract, and specwave-design-system read from its file): **ship**. 44 of 45 delta scenarios met with test evidence; command-panel › Axe and themes is browser-only and skipped by user decision 2026-12-10. No failing test, broken invariant, blocking defect, or secret-shaped literal.
    - Snapshot: HEAD `5840b73`, tree clean. Changed after round 0 (16:25): `web/src/state/command.ts`, `web/src/components/CommandPanel.tsx`, `command.test.ts`, `crew-command-wires.test.tsx`, and wording in `specs/message-stream/spec.md`, `proposal.md`, `docs/TRD.md`, and `docs/ARCHITECTURE.md`. `git diff --stat b77a806 HEAD -- internal/ cmd/ testdata/ web/src/state/store.ts web/src/state/parity.test.ts web/src/state/types.ts go.mod go.sum hooks/ bin/ web/package.json web/pnpm-lock.yaml web/e2e/ .github/ Makefile` prints nothing, so there is no `go test` or parity run; the Go export and redact results under 4.4 are reused.
    - Rerun: `pnpm --dir web exec vitest run` over 29 files (the 13 test files the change adds or edits, plus every test file that imports `command`, `CommandPanel`, `CrewCanvas`, `live`, `exported`, or `App`): `Test Files 29 passed (29)`, `Tests 643 passed (643)`. `pnpm --dir web lint`: `lint ok: 15 stylesheets, 80 source files, index.html`, `tsc --noEmit` clean, `src/tokens.css is up to date`. `openspec validate crew-command-wires --strict`: `Change 'crew-command-wires' is valid`.
    - Round 0 blocker closed (session-replay › Scrub plays nothing): the two new tests pass. A mutation check in a scratch copy confirms they guard the fix: removing the history branch at `command.ts:69` fails 2 committed tests, and removing `CommandPanel.tsx:77` fails 1. Both were restored, and the copy matches the worktree.
    - Probes in `<scratchpad>/wfA-crew-command-wires/gate-web/src/gate-r1.test.tsx`, 5 passed:
      - scrub over 4 spawns and 40 messages after a fresh prompt: `GATE-R1-A3 typed=1 listed=4 panelMoves=0 pushedAfterScrub=none` (the pending orchestrator light is cancelled too);
      - live, fresh events, then an agent 20 s later: `GATE-R1-D typed=1 panelMoves=2 fresh=true`, so command-panel › Agent joins later still holds;
      - a live catch-up older than 15 s: `GATE-R1-D2 typed=1 panelMoves=0 fresh=false`;
      - the bundled demo: `GATE-R1-E demo=157 prompt@3 freshAfterStep=true pushedForward=0 freshAfterForward=false pushedBack=0`;
      - stop, then its report 300 ms later, under reduced motion: `GATE-R1-B2 heard=["main to qa: Brief","qa to main: Finish"]`, one hand-off per direction, as the reworded requirement says.
    - Round 0 wording item closed: "Start and finish hand-offs" now reads as design D1 in `specs/message-stream/spec.md:54`, `proposal.md:10`, TRD FR-43, and ARCHITECTURE §12 Motion. The §11 period nit is fixed.
    - Smoke on this snapshot (the `make smoke` checks, run outside the worktree): `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w"` into `<scratchpad>/wfA-crew-command-wires/web-smoke-r1/` gives 9,894,226 bytes. `serve --port 0 --detach` with a scratch store answered `GET /` with `200`, `Content-Security-Policy: default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, and an `index.html` byte-identical to `web/dist/index.html` (`assets/index-Bd9XCjj4.js`, built 16:25:47, after the last code change). `stop` exited 0, no process was left, and port 4777 was not touched. The orchestrator may quote this for 4.4.
    - SEC-09, SEC-10: no non-test file the change adds or edits uses `innerHTML`, `dangerouslySetInnerHTML`, storage, the history API, `fetch`, or an inline `style`; the prompt and the names are JSX text. The diff has no secret-shaped literal (the only prefix hits are the existing rule names in ARCHITECTURE §11). Every text pair in `command.css` is in `web/scripts/tokens.test.mjs`.
    - Not blocking:
      - `docs/ARCHITECTURE.md:1272` says a default export's `user_prompt` "keeps no payload there". It keeps its known `type` (`docs/ARCHITECTURE.md:1264`, `internal/export/sanitize.go:145-149`), and the panel needs that type to say "not in this export". Fix: "keeps only its `type` there".
      - A start or finish that the player skipped (card not drawn within `SETTLE_MS`) or pruned still counts as the pair's one hand-off. So a message for the pair within 5 s plays none, even when the card is drawn by then (`web/src/state/handoffQueue.ts:197-205`). This is a decorative edge case, and the list still shows the message.
      - After a backward seek to a point between a prompt and its spawns, playback shows the re-applied entries without a pop or wire reveal (round 0 probe C: `GATE-C entry pops: first pass=2, after rewind and step=0`). Their hand-offs still walk. This matches "a prompt shown from history ... appears in its final frame".
      - Bookkeeping: 5.1 to 5.5 carry "skipped: user decision 2026-12-10" only in 7.2, not on each item, and 1.2 to 1.6 and 4.4 are unticked.
    - Not verified in a browser (skipped: user decision 2026-12-10): command-panel › Axe and themes, the `document.getAnimations()` clauses of Reduced motion and Start announced, the "within 3 s" clause of Live prompt, and the 400 px layout.
    - The `specwave-security-reviewer` helper verdict is still missing, so 7.1 stays open.
- [x] 7.2 Loop round 1: record what was rerun, or "none needed".
  - Verified by the QA gate, round 1 (under 7.1, 2026-12-10): its scoped rerun and mutation check confirm this round's claims.
  - Round 1 (2026-12-10, gate findings fixed in one pass by specwave-frontend):
    - Blocking, session-replay › Scrub plays nothing (probe A). `trackPrompts` (`web/src/state/command.ts`) now sets a shown fresh notice again as `{...notice, fresh: false}` when any observed event `isHistory`, so a forward seek ends the illustration. `CommandPanel.tsx` sets `live.current = false` whenever `fresh` is false, before the `played.current === promptId` return. Regression tests: `command.test.ts` (history after a fresh prompt clears `fresh`, a fresh event does not) and `crew-command-wires.test.tsx` (Step past the prompt, seek to the end across three spawns, no `animate` on `.sw-command__entry` or `.sw-command__wire`). Each half was reverted in turn and its test failed (2 failures with the state half reverted, 1 with the panel half reverted), then restored.
    - Non-blocking, message-stream › Start and finish hand-offs: option (a), the text now follows design D1 ("under the message's kind while the start or finish still waits or is held; once it has played, the later message plays none") in `specs/message-stream/spec.md`, `proposal.md`, `docs/TRD.md` FR-43, and `docs/ARCHITECTURE.md` §12 Motion. No code change, so the demo's reports (300 ms after the stop) still play none after a finish; hand-off timing is as before.
    - Nit: `docs/ARCHITECTURE.md` §11 Secrets row, period added after "(§9)".
    - Bookkeeping: tasks 5.1 to 5.5 are skipped by user decision 2026-12-10 (the user asked to skip the heavy e2e and CI); they stay unticked and no e2e was run. Task 4.4 stays open (`make smoke` not run). Task 7.1 still needs the `specwave-security-reviewer` verdict.
    - Rerun: `pnpm --dir web test` 70 files passed, 1 skipped, 1681 passed (was 1679, two tests added); `pnpm --dir web lint` ok (lint, `tsc --noEmit`, tokens); `pnpm --dir web build` ok (export one hashed script). No Go, reducer, golden, or parity file changed, so no projection-parity impact.

  - Loop line (2026-12-10, stage 3 defects fixed by specwave-frontend): the three defects (Start with a brief in two stream chunks; panel illustration after a prompt cleared; walk pacing at 4x and 8x) are fixed in `handoffQueue.ts`, `HandoffSpark.tsx`, and `CommandPanel.tsx`; the three tests that encoded the old timing or numbers were updated (`HandoffSpark.test.tsx`, `crew-command-wires.test.tsx`) and two cases added (held twin, panel replay after empty). Rerun: `pnpm --dir web test` 70 files passed, 1679 passed, 1 skipped; `pnpm --dir web lint` ok; `tsc --noEmit` clean; `pnpm --dir web build` ok (dist check, export hashed). `make smoke` not run (fixed port 4779 and a shared `dist/` while other worktrees build). No Go or reducer change, so no parity impact. 4.4 stays open until `make smoke` and stage 4 e2e (the hand-off e2e waits may need the 60 ms hold).
- [x] 7.3 Write the commit message to `<scratchpad>/crew-command-wires-commit.txt` and the PR body to `<scratchpad>/PR-<nn>-crew-command-wires.md`, in the format `openspec/config.yaml` requires, both shown raw. Nothing is committed or pushed until the user says so. Verified when both files exist and are shown.

## Workflow follow-up

- Archive (2026-12-10): merged as #99 and archived with row 59 `agent-detail-drawer` (#100); push, PR, merge and archive are done. Rows 58 and 59 used one combined final gate (e2e once, security VERDICT: pass once) by user decision 2026-12-10. Tasks 5.1 to 5.5 stay open: skipped by user decision, never run.
- Finalize (2026-12-10): gates returned ship and security VERDICT: pass; `pnpm --dir web test` 70 files passed, 1681 passed, 1 skipped; `pnpm --dir web lint` ok; `openspec validate crew-command-wires --strict` valid. Still open after this commit: push, PR, CI run (skipped by user decision), merge, archive, cleanup. `make smoke` replaced by the hand check under 4.4.

- Row 58 is in `openspec/ROADMAP.md`, after row 57 (done 2026-12-10).
- The prompt-text privacy default (120 code points) is accepted: the user applied it without override on 2026-12-10, recorded in design.md D8. ADR-079 may be accepted with it.
- Archive the change after the stage 5 ship verdict and the merge, then verify the archived specs with `openspec validate --specs --strict`.
