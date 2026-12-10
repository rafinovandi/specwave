# Tasks

## 1. Risk and gates

- [x] 1.1 Record the risk level and confirm the planning artifacts validate. Verify: the level and its reason are written here, and `openspec validate crew-canvas-zoom --strict` prints "Change 'crew-canvas-zoom' is valid".
  - Recorded 2026-12-10 at planning: risk **moderate**.
    - Why moderate: an ordinary behaviour change in one view (the crew canvas) and its shared wire geometry, browser only.
    - Why not high: no SEC area is touched (hook endpoint, hook responses, broker, steering, pause, redaction, export content, token or guard, launchers), and there is no projector or event schema change and no pipeline or hub concurrency.
    - Why not low: input handling, focus, and the coordinate model of wires and sparks change behaviour, not just copy or styling.
  - `openspec validate crew-canvas-zoom --strict`: "Change 'crew-canvas-zoom' is valid" (2026-12-10, worktree `.claude/worktrees/crew-canvas-zoom`, branch `change/crew-canvas-zoom` from `origin/main` `1152685`).
- [ ] 1.2 Record the roles per stage. Verify: each role's report is summarised under this task before it is ticked.
  - Stage 1: `specwave-frontend` for all of `web/src`.
  - Stage 2 (contract check): skipped. The change reads no harness payload and no OpenSpec output.
  - Stage 3 (`specwave-qa-engineer`): skipped. No golden session, reducer parity, correlation fixture, NFR-01 load test, or fail-open check is involved, because the projection does not move. Stage 1 owns the unit tests.
  - Stage 4: `specwave-qa-engineer` (Playwright + axe spec and regression).
  - Documentation: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` (the moderate gate).
  - `specwave-security-reviewer` is not required: the change is not SEC. The orchestrator may still ask for a read of the CSSOM-and-CSP claim (design D1, D10).
- [ ] 1.3 Record the skills. Verify: the skills applied and the skills missing are listed here.
  - Every role: `specwave-invariants`.
  - Frontend and QA: `specwave-design-system` and `frontend-design`.
  - Not needed: `specwave-event-model` (no projection change), `specwave-hook-contract`, and `specwave-openspec-contract`.
  - Any skill missing from the session is named as missing, never as applied.
- [ ] 1.4 Run the preflight and record each result here. Verify each check:
  - (1) `git status --short --branch` shows `change/crew-canvas-zoom`, based on `main` (this change lands before `crew-card-liveliness`, row 56, which rebases onto it);
  - (2) dependencies: `crew-card-liveliness` (row 56) is not a dependency: it lands after this change and rebases onto it. Rows 05, 16, 17, 29, 35, and 40 are archived;
  - (3) `openspec validate crew-canvas-zoom --strict` passes;
  - (4) `go version` is 1.23 or later, `node --version` is 20.19 or later, and `pnpm --version` is reported;
  - (5) `lsof -nP -iTCP:4777 -sTCP:LISTEN`. The port is held by the user's own `specwave serve`. Never stop it, and never use 4777. Every server and e2e run uses `--port 0` or a free port;
  - (6) a scratch `store.dir` under the session scratchpad, never the user's `.specwave/`.
  - Planning snapshot 2026-12-10:
    - branch `change/crew-canvas-zoom...origin/main`, only `openspec/changes/crew-canvas-zoom/` untracked;
    - go1.24.1, node v20.19.0, pnpm 10.33.4, openspec 2.3.0;
    - 4777 LISTEN by `specwave` pid 74872 (the user's server: leave it alone);
    - `crew-card-liveliness` not yet applied.

## 2. Zoom math (`specwave-frontend`)

- [x] 2.1 Add `web/src/components/crew-zoom.ts` with the pure functions of design D2: `clamp`, the step ladder with `stepUp` and `stepDown`, `wheelFactor`, `zoomAt`, `fitLevel`, and `reveal`. There are no DOM imports and the constants are `MIN = 0.25` and `MAX = 2`. Verify: `pnpm --dir web exec vitest run src/components/crew-zoom.test.ts` passes, with cases for:
  - on-ladder and off-ladder steps;
  - the clamp at both ends;
  - `deltaMode` 0, 1, and 2;
  - the anchor invariant within 0.5 px;
  - fit for a large crew, a small crew (gives 1), and a crew too large (gives 0.25);
  - reveal inside, off each side, and for a card larger than the viewport.
  - Done 2026-12-10 (stage 1, frontend): `web/src/components/crew-zoom.ts` and `crew-zoom.test.ts`; `pnpm --dir web exec vitest run src/components/crew-zoom.test.ts`: 18 tests passed (ladder on and off rung, clamp, `deltaMode` 0/1/2, anchor invariant under 0.5 px, fit large/small/too large, reveal inside, each side, larger than the viewport).
- [x] 2.2 Add `crewZoom: Observable<number>` (default 1) to `web/src/state/view.ts`, with a comment that it lives in memory only. Verify:
  - a unit test shows the value survives a re-import within the module's lifetime and defaults to 1;
  - `grep -rnE "localStorage|sessionStorage" web/src/state/view.ts web/src/components/crew-zoom.ts web/src/components/CanvasZoomBar.tsx` prints nothing.
  - Done 2026-12-10: `crewZoom` in `web/src/state/view.ts`; `src/state/crewZoom.test.ts` 3 tests passed (default 1, same value on re-import, no `localStorage`, `sessionStorage`, cookie, `location`, or network call in `view.ts`, `crew-zoom.ts`, `CanvasZoomBar.tsx`, `useCanvasZoom.ts`). The `grep -rnE "localStorage|sessionStorage"` over the three files named in the task prints nothing.

## 3. Canvas viewport, input and focus (`specwave-frontend`)

- [x] 3.1 Restructure the canvas DOM into viewport › sizer › stage (design D1):
  - the stage width is measured from the viewport, `--sw-zoom` is set on the stage, and the sizer size is `W·s` by `H·s`. All writes go through `style.setProperty` or `style.width`, never a `style` attribute;
  - `crew.css` gains `transform-origin: 0 0`, `transform: scale(var(--sw-zoom, 1))`, and for the viewport `overflow: auto`, `scrollbar-gutter: stable`, `max-height: 75vh`, and `touch-action: pan-x pan-y`;
  - the sizer is centred when it is narrower than the viewport;
  - tokens only.

  Verify:
  - `CrewCanvas.test.tsx` shows that at `s = 1` the cards, wires, sections, and tree roles render as before;
  - `grep -rn "setAttribute('style'" web/src` prints nothing;
  - `pnpm --dir web lint` passes (no literal colours).
  - Done 2026-12-10: `CrewCanvas.tsx` renders viewport > sizer > stage; `crew.css` has the transform, `overflow: auto`, `scrollbar-gutter: stable`, `max-height: 75vh`, `touch-action: pan-x pan-y`, `margin-inline: auto`. `CrewCanvas.zoom.test.tsx` (viewport, sizer, and stage) and the unchanged `CrewCanvas.test.tsx` cases pass; sizes and `--sw-zoom` are written with `style.setProperty` and `style.width` only (a test greps for `style=`, `setAttribute('style'`, `cssText`). `grep -rn "setAttribute('style'" web/src` prints nothing. `pnpm --dir web lint` passes. The hook is in `web/src/components/useCanvasZoom.ts` (a sibling module, not inside `CrewCanvas.tsx`, to keep the component readable).
- [x] 3.2 Add `useCanvasZoom` (design D2, D3):
  - a non-passive `wheel` listener that zooms only on `ctrlKey` or `metaKey`, around the pointer, coalesced into one frame;
  - Safari `gesture*` events when `GestureEvent` exists;
  - two-pointer touch pinch;
  - mouse and pen drag with the 4 px threshold, pointer capture, and capture-phase click suppression;
  - Space pan mode only when focus is not on a `treeitem`, button, or editable field;
  - the keys `+`/`=`, `-`, and `0` on the `.sw-canvas` wrapper, with no Ctrl, Meta, or Alt and not from editable fields.

  Verify with `CrewCanvas.test.tsx` cases:
  - a Ctrl-wheel is `defaultPrevented` and changes the level;
  - a plain wheel is not prevented and does not change it;
  - Ctrl `+` is not handled;
  - a drag of 50 px from a card pans and does not open the detail panel;
  - a 2 px press opens it;
  - Space on a focused card opens the detail panel;
  - synthetic pointer and gesture events zoom around their midpoint.
  - Done 2026-12-10: `useCanvasZoom.ts`; `CrewCanvas.zoom.test.tsx` cases: Ctrl and Cmd wheel `defaultPrevented` and zoom around the pointer (anchor held within 0.5 px), plain wheel not prevented and unchanged, clamps at 25% and 200%, wheel in lines, `-`/`0`/`+`/`=` keys, Ctrl/Meta/Alt `+` and `+` outside the canvas not handled, drag from a card pans and opens nothing, a 2 px press opens the detail panel, Space armed over the canvas, Space on a card opens the detail panel and arms nothing, Space on a button not taken, two-pointer touch pinch, pointercancel drops the gesture, Safari gesture events. Also checked once in real Chromium against `specwave demo --port 0` (scratch, own server stopped by PID): Ctrl+wheel, buttons, drag pan (scroll 201 to 151, detail panel stayed closed), click opens the panel.
- [x] 3.3 Keep the focused card in view (design D6): `move()` and the Escape path focus with `preventScroll: true`, and the card focus handler calls `reveal` only when the card matches `:focus-visible`, then scrolls the page by the smallest delta. Verify with `CrewCanvas.test.tsx`:
  - End at `s = 2` moves the viewport scroll to show the last card, with the level unchanged;
  - ArrowDown onto a visible card leaves the scroll unchanged;
  - Enter and then Escape at 50% returns focus to the card.
  - Done 2026-12-10: `focusCard` in `CrewCanvas.tsx` calls `revealCard` (only when `:focus-visible`); `move()` and `close()` focus with `preventScroll: true`. Cases: End at 200% scrolls the last card fully in and keeps 200%; ArrowDown onto a visible card leaves the scroll as it was; Home scrolls back by the smallest amount with the 8 px margin; Enter then Escape at 50% returns focus to the card; arrows, Home, and End reach all seven cards at 25%. Real Chromium: End at 175% put the focused card inside the viewport box.
- [x] 3.4 Keep the viewport stable (spec "Viewport stays stable while the crew changes"). The level is read from `crewZoom` on mount, and an agent added or removed, a change switch, or a language switch never writes the level or the scroll. Verify with `CrewCanvas.live.test.tsx`: a new agent spawned at 150% with the viewport scrolled leaves `scrollLeft`, `scrollTop`, and the level as they were, and an unmount and remount restores the level.
  - Done 2026-12-10: the level is read from `crewZoom` on mount and written only by the viewer's own zoom, Fit, and reset. Cases in `CrewCanvas.zoom.test.tsx`: a new agent at 150% with `scrollLeft` 222 and `scrollTop` 33 leaves all three as they were; a language switch (EN to ID) and a change of `changeId` keep 75%; unmount and remount restore 50%. (The remount case stands for the board-and-crew toggle; the live `CrewCanvas.live.test.tsx` was not changed.)
- [x] 3.5 Make wires and sparks follow the zoom (design D7):
  - `measure()` divides by `s = stageRect.width / stage.offsetWidth`;
  - `.sw-wire` uses `stroke-width: max(<token>, calc(1px / var(--sw-zoom, 1)))`;
  - `wireGeometry.ts` `centre()` scales the card's own translation by `rect.width / el.offsetWidth`.

  Verify:
  - a `CrewCanvas.test.tsx` case with a stubbed scale of 0.5 gives the same path `d` as at 1;
  - `crew-perf.test.tsx` passes unchanged, so zoom causes no re-measure and no card re-render;
  - `HandoffSpark.test.tsx` and the `wireGeometry` tests cover the scaled entry translation.
  - Done 2026-12-10: `measure()` divides by `s = stage rect width / stage offsetWidth`; `.sw-wire` stroke is `max(1.6px, calc(1px / var(--sw-zoom, 1)))`; `wireGeometry.ts` `centre()` scales the entry translation by `rect.width / offsetWidth`. Cases: the wire path is `M150 50L150 100` at scales 1, 0.5, and 2; a Ctrl-wheel zoom measures no card and no stage and leaves the path as it was; `wireGeometry.test.ts` has the scaled entry translation and the unscaled fallback. `crew-perf.test.tsx` passes unchanged. `HandoffSpark.test.tsx` passes unchanged (it uses its own geometry context); the scaled case lives in `wireGeometry.test.ts`.
- [x] 3.6 Make sure nothing animates (design D8): no `transition` on the stage, the sizer, or the viewport, and every scroll call uses `behavior: 'auto'`. Verify: `web/src/motion.test.tsx` gains an assertion that the computed `transition-duration` of `.sw-crew__stage` and `.sw-crew__sizer` is `0s` in both motion settings, and `grep -n "behavior: 'smooth'" web/src/components` prints nothing.
  - Done 2026-12-10: `src/motion.test.tsx` asserts `.sw-crew__scroll`, `.sw-crew__sizer`, and `.sw-crew__stage` have zero transition and animation durations with motion allowed and with `reduce`, no transitioned `transform`, `width`, or `height`, and that no component file contains `behavior: 'smooth'` or `scroll-behavior: smooth`. Note: happy-dom reports an unset transition duration as an empty string, which the test accepts with `0s`; the real-browser `0s` check stays with the stage 4 e2e.

## 4. Toolbar and strings (`specwave-frontend`)

- [x] 4.1 Add `web/src/components/CanvasZoomBar.tsx` (design D4):
  - a `role="group"` named by `crew.zoom.group`, with the buttons −, the level (visible "N%", name `crew.zoom.reset`), +, and Fit;
  - `aria-disabled="true"` at the limits, while the buttons stay focusable;
  - at least 32×32 CSS px;
  - a polite `role="status"` region (`data-testid="crew-zoom-live"`) that announces at once for buttons and keys, and 500 ms after the last wheel or pinch event;
  - not rendered while the canvas is empty.

  Verify:
  - `CanvasZoomBar.test.tsx` checks the names in EN and ID, the disabled state at 0.25 and 2, the reset to 1, and the announcement text;
  - `keyboard.test.tsx` passes unchanged (empty dashboard tab order).
  - Done 2026-12-10: `CanvasZoomBar.tsx` and `CanvasZoomBar.test.tsx` (7 tests): names in EN and ID, label-in-name for the level button, `aria-disabled` at 25% and 200% with the button still focusable and ignoring activation, reset, live-region text, no storage. Buttons are at least 32 by 32 CSS px (`.sw-zoom__btn`). The bar is not rendered while the canvas is empty. `keyboard.test.tsx` passes unchanged. `CrewCanvas.test.tsx` keyboard cases now tab past the four toolbar stops first (`tabToTree`), because the toolbar sits before the tree in tab order; web/e2e specs that tab into the tree already loop until a card has focus.
- [x] 4.2 Implement Fit (design D5): measure the stage `scrollWidth` and `scrollHeight` against the viewport client width and maximum height, apply `fitLevel`, centre, and scroll to the top. It is a one-shot. Verify with `CrewCanvas.test.tsx` using stubbed sizes: a 20-agent crew fits at the largest level, two cards fit at 1, and a crew that is too large gives 0.25 at the top.
  - Done 2026-12-10: `fit()` in `useCanvasZoom.ts`. Cases with stubbed sizes: a 2000 by 1000 crew in a 1000 px viewport fits at 50% at the top; a 400 by 300 crew gives 100% (from 50%); a 9000 by 9000 crew gives 25% at the top; a crew that grows afterwards is not refitted. Real Chromium: Fit on the demo crew reset to 100% (it already fit).
- [x] 4.3 Add the icons (minus, plus, fit) to `web/src/components/icons.tsx`, using `currentColor`. Add the keys `crew.zoom.group`, `.in`, `.out`, `.reset`, `.fit`, and `.announce` to `web/src/i18n/en.json` and `id.json`, with the ID text of design D4. Verify:
  - `crew-strings.test.ts` and `pnpm --dir web lint` pass (both locales have every key);
  - the ID strings are listed in the Review group for native-speaker review.
  - Done 2026-12-10: `MinusIcon`, `PlusIcon`, `FitIcon` (`currentColor`) in `icons.tsx`; `crew.zoom.group/in/out/reset/fit/announce` in `en.json` and `id.json` with the ID text of design D4. `crew-strings.test.ts` now also scans `CanvasZoomBar.tsx` and passes; `pnpm --dir web lint` passes. The six ID strings (`Perbesaran`, `Perbesar`, `Perkecil`, `{level}%, kembalikan perbesaran ke 100%`, `Muat seluruh kru di kanvas`, `Perbesaran {level}%`) are left for the Review group's native-speaker note (7.3).

## 5. Tests (`specwave-frontend` for stage 1, `specwave-qa-engineer` for stage 4)

- [x] 5.1 Stage 1 test scope (moderate, TEST SCOPE). Run the web test files that import a changed module, found with `grep -rlE "CrewCanvas|crew-zoom|CanvasZoomBar|wireGeometry|HandoffSpark|state/view|icons" web/src --include=*.test.ts --include=*.test.tsx`. At planning time these are:
  - `src/components/crew-zoom.test.ts` (new) and `CanvasZoomBar.test.tsx` (new);
  - `CrewCanvas.test.tsx`, `CrewCanvas.live.test.tsx`, `crew-perf.test.tsx`, and `crew-strings.test.ts`;
  - `HandoffSpark.test.tsx`, `WorkflowCard.test.tsx`, `StagePipeline.test.tsx`, and `ChangeSwitcher.test.tsx`;
  - `src/motion.test.tsx` and `src/keyboard.test.tsx`.
  - Archive-time (2026-12-10, orchestrator): Stage 1 evidence above stands; PR #89 merged 192cbb6, CI green after the Linux pinch-zoom fix.

  Then run `pnpm --dir web lint` and `pnpm --dir web build`. There are no Go packages, golden sessions, or fixtures: the projection does not move, so there is no parity run. `internal/web` gets only `make build` and `make smoke`, for the embedded bundle and the CSP header. Verify: the counts per command are recorded here.
  - Stage 1 evidence 2026-12-10 (frontend; `make build` and `make smoke` for `internal/web` are left for the orchestrator, this run used `pnpm --dir web build` only): the 21 test files that import a changed module, run together: 21 files, all tests passed. Whole web suite `pnpm --dir web test`: 63 files, 1,404 tests; the only failure in one run was `replay.test.ts` "scrubs a 100k-event log" (209 ms against a 200 ms limit) while other agents loaded the machine, and it passed alone (112 of 112). `pnpm --dir web lint` ok (14 stylesheets, 74 source files); `pnpm exec tsc --noEmit` ok; `pnpm --dir web build` ok (js 171.9 KB, 55.2 KB gzip; export page 205.4 KB, one hashed script). No Go package, golden session, or fixture touched: no parity impact.
- [x] 5.2 Stage 4 by `specwave-qa-engineer`. Write `web/e2e/playwright.crew-canvas-zoom.config.ts`, `web/e2e/crew-canvas-zoom.setup.ts`, and `web/e2e/specs/crew-canvas-zoom.spec.ts`:
  - sessions are built with `support/crew-sessions.ts` (the six-way fan-out plus a 20-agent session) and served by the real binary on a free port, never 4777, with a scratch store dir;
  - there is one `test()` per browser-visible scenario, titled "crew-canvas › <scenario>" exactly as in the delta spec, each WHEN and THEN a `test.step()` with a full-page screenshot;
  - the projects are 1280 light and dark, 400 light and dark (the layout changes: viewport cap and toolbar), and 1280 light with reduced motion for the `@motion` tests;
  - axe runs at 100%, 50%, and 200% with no serious or critical issue;
  - every non-loopback request is blocked and fails the run (NFR-10);
  - the export test listens for `securitypolicyviolation`;
  - the "Nothing stored" test compares `localStorage`, `sessionStorage`, `document.cookie`, and `location.hash` before and after, and checks that no request is made during zoom;
  - the report goes to `<scratchpad>/crew-canvas-zoom-e2e/report/` with `open: never`;
  - `web/e2e/durations.json` is refreshed for the new config.
  - Archive-time (2026-12-10, orchestrator): table delivered to user 2026-12-10; PR #89 merged 192cbb6, CI green after the Linux pinch-zoom fix.

  Not in e2e, each with the unit test that covers it instead:
  - Safari's `gesturestart` and `gesturechange` events: these configs run Chromium only. Covered by `CrewCanvas.zoom.test.tsx` ("Safari gestures zoom by their scale and are cancelled"). Stage 4 found that both other pinches do run in Chromium, so "Pinch zooms" is in e2e for them: the touch pinch as two CDP touch points (`Input.dispatchTouchEvent`) in a context with touch, and the trackpad pinch as `Input.synthesizePinchGesture`, which Chromium delivers as Ctrl-wheel events, as it does for a real trackpad.

  Verify: a scenario, viewport, theme, and pass/fail table, with absolute paths, is given to the user.
  - Stage 4 evidence 2026-12-10 (`specwave-qa-engineer`), first run. "Pinch zooms" failed here and passes after the fix (see "Rerun after the fix" below).
    - Files: the three above. There is one `test()` per scenario of the delta spec, 35 in all, titled "crew-canvas › <scenario>". Each WHEN and THEN is a step with a full-page screenshot. "Pinch zooms" sits in the named group `with touch input`, so the shard tool's per-test split can anchor its title.
    - Data: the six-way fan-out, the full fixture session, and crews of 8, 20, and 40 agents built with `SessionLog` (fixed ULIDs and timestamps). They are served by `dist/specwave` (`make build` in this worktree, then `SW_E2E_SKIP_BUILD=1`) from scratch stores on free loopback ports, never 4777. Tests that change the session post the recorded 2.1.332 hook payloads.
    - Run (from `web/`): `SW_E2E_SKIP_BUILD=1 SW_E2E_RECORD=full SW_E2E_OUT=<scratchpad>/crew-canvas-zoom-e2e pnpm exec playwright test -c <scratchpad>/…/playwright.video.config.mts`. That scratch file is this config with `video: 'on'`, for the table. Result: 142 runs, 138 passed, 4 failed (6.4 min). The 4 failures are "Pinch zooms" in all four projects. The plain config gave the same result (138 passed, 4 failed, 7.3 min).
    - axe: 117 scans at 25% to 200% (including 25%, 50%, 100%, and 200%), light and dark, EN and ID, and the export page: 0 violations. Blocked non-loopback requests: 0.
    - Report: `<scratchpad>/crew-canvas-zoom-e2e/stage4-full-run/report/`. Table: `<scratchpad>/crew-canvas-zoom-e2e/stage4-full-run/table.md`. Both were moved there from `crew-canvas-zoom-e2e/` before the rerun, and the table's paths were rewritten (713 paths, all present).
    - Product defect (FR-39, "Pinch zooms"): the point between the fingers drifts during a pinch, and the drift grows with the number of events.
      - Touch pinch to 160% in 48 moves: 11.8 px at 1280 and 3.9 px at 400.
      - Trackpad pinch (32 or 33 Ctrl-wheel events, to 115%): 0.4 to 7.6 px.
      - In exploration, 96 touch moves drifted 46 px and 122 trackpad events 42 px. One Ctrl-wheel notch drifts 0.24 px.
      - The window does not scroll. Only the canvas scroll position is off.
      - Cause: `applyAt` in `useCanvasZoom.ts` derives the content point from `vp.scrollLeft` and `vp.scrollTop` every frame. Chromium rounds a scroll position to whole pixels at DPR 1 (10.4 becomes 10, 10.5 becomes 11), so the rounding adds up over a gesture's frames. jsdom keeps the fractions, so the unit test does not see it.
      - Fix direction: keep the gesture's content point, or a fractional target scroll, across frames instead of reading the rounded position back.
    - Notes for the gate (no test was weakened):
      - (1) "Large crew": rows wrap at the canvas width at 100%, so a crew larger than the canvas is taller than it, never wider. The test uses 20 agents at 1280 and 8 at 400, because 20 agents at 400 need 22.6%, which is the "too large" case.
      - (2) Zooming out, a crew narrower than the canvas is centred and pinned to the top, so the point under the pointer moves. One notch from 100% keeps the card under the pointer (the scenario), but a second notch (79%) at 1280 does not. The strict anchor (1 px) is checked on zoom in.
      - (3) The focus outline is drawn inside the scaled stage: 0.5 px on screen at 25%.
      - (4) On the first live hook in a project without an `openspec/` folder, the stage pipeline turns into its OpenSpec notice and gets shorter (5 px at 1280, 369 px at 400). A hand-off spark already in flight does not follow that page shift. This also happens at 100%, in parts this change does not touch. The spark test lets the pipeline settle first.
      - (5) A trackpad pinch to 2× zooms 1.149×: `wheelFactor` uses 0.002 per pixel, and Chromium sends −100·ln(scale) per pinch step.
    - `web/e2e/durations.json`: five `crew-canvas-zoom/*` units from the final run. `node scripts/e2e-shard.mjs plan --shards 20` then `coverage`: "763 tests, 79 projects, each exactly once".
  - Rerun after the fix (2026-12-10, `specwave-qa-engineer`, LOOP):
    - Scope: only the titles whose evidence the fix invalidates.
      - The fix touches `useCanvasZoom.ts` only (the diff between the branch's earlier amends `09a3e3e` and `54eb606`, both in its reflog). It changes behaviour only when `wanted` is set as `applyAt` starts, that is, during a Ctrl or Cmd wheel or pinch zoom that has not settled.
      - Buttons, keys, Fit, focus reveal, and pans start `applyAt` with `wanted` null, because `announceNow`, `fit`, `revealCard`, and the pan move clear it. They compute what they did before the fix.
      - Five titles send Ctrl or Cmd wheel or pinch input, and these are rerun: "Ctrl plus wheel zooms around the pointer", "Pinch zooms", "Clamped range", "Zoom without a re-measure", and "Nothing stored".
      - No other spec in `web/e2e/specs/` sends wheel or pinch input (grep for `mouse.wheel`, `keyboard.down('Control'|'Meta')`, `synthesizePinchGesture`, `dispatchTouchEvent`, `ctrlKey`). The 5.3 regression evidence is therefore reused.
    - Binary: `GOTOOLCHAIN=go1.27.4 make build` from `54eb606` (`specwave v0.1.0-1-g54eb606`), whose `web/` and Go files are the ones this commit carries (only this `tasks.md` differs). The fix is in the dashboard bundle and in the export page (`Math.abs(…scrollLeft-….x)<=1`).
    - Run (from `web/`): `SW_E2E_SKIP_BUILD=1 SW_E2E_RECORD=full SW_E2E_OUT=<scratchpad>/crew-canvas-zoom-e2e pnpm exec playwright test -c <scratchpad>/wfA-crew-canvas-zoom/playwright.video.config.mts --grep 'crew-canvas › (Ctrl plus wheel zooms around the pointer|Pinch zooms|Clamped range|Zoom without a re-measure|Nothing stored)( @|$)'`.
      - This selects 20 tests: the five titles in 1280 and 400, light and dark. None of them is `@motion`.
      - Result: 20 passed (1.2 min), exit 0.
    - Drift of the point under the pointer or between the fingers, now:
      - touch pinch to 160% in 48 moves: 0.40 px at 1280 and 0.43 px at 400 (was 11.8 px and 3.9 px);
      - trackpad pinch (32 Ctrl-wheel events, to 115%): 0.22 to 0.44 px (was 0.4 to 7.6 px);
      - the bound is 2 px. The Ctrl-wheel zoom-in anchor is 0.26 px at 1280 and 0.57 px at 400 (bound 1 px).
    - axe: 16 scans (at 89%, 115%, 200%, and 25%), 0 violations. Blocked non-loopback requests: 0.
    - Report: `<scratchpad>/crew-canvas-zoom-e2e/report/index.html` (`npx playwright show-report <scratchpad>/crew-canvas-zoom-e2e/report`). It holds this rerun; the first run's report is in `stage4-full-run/`.
    - Table: `<scratchpad>/crew-canvas-zoom-e2e/table.md`, "142 runs: 142 pass, 0 fail. 20 rerun after the fix, 122 reused from the stage 4 full run".
      - Each row is labelled by its run.
      - All 713 video and screenshot paths exist.
    - `web/e2e/durations.json` is unchanged. The merged per-project totals differ from its units by 1.04% at most (1280-light: 94,378 ms against 95,370 ms).
    - Ready: tick 5.2 when the user has had the table and the report. The orchestrator ticks it after delivery.
- [x] 5.3 Stage 4 regression. Run only the existing titles that open the crew view, found by grep over `web/e2e/specs/` for `crew-canvas`, `crew-wires`, `handoff-spark`, `wire`, and `treeitem`. These are expected in `add-crew-canvas.spec.ts`, `add-message-stream.spec.ts`, `add-workflow-runs.spec.ts`, `add-worktree-labels.spec.ts`, `add-demo-session.spec.ts`, `add-html-export.spec.ts`, and `add-ui-i18n.spec.ts`. Run them with `--grep` per config, never the whole folder. Verify: each config's pass and fail counts are recorded here, or "e2e regression: none open the view".
  - Stage 4 evidence 2026-12-10 (`specwave-qa-engineer`):
    - Selection: a grep for those five patterns plus `agent-card` (the crew view's card), in a test's body or in a top-level helper the test calls. The JSON-clone helper some specs name `wire()` does not count. This found 70 titles in 10 specs, 304 runs across their projects.
    - Run: each title list went through its own config with an anchored `--grep` and `SW_E2E_SKIP_BUILD=1`, against the same `dist/specwave`.
    - Results, every config exit 0:

      | Config | Passed | Failed | Time |
      | --- | --- | --- | --- |
      | `add-change-board` | 12 | 0 | 35.6 s |
      | `add-crew-canvas` | 58 | 0 | 2.9 min |
      | `add-demo-session` | 10 | 0 | 6.3 min |
      | `add-html-export` | 18 | 0 | 17.9 s |
      | `add-message-stream` | 24 | 0 | 1.6 min |
      | `add-stage-pipeline-ui` | 67 | 0 | 2.4 min |
      | `add-steer-composer-ui` | 37 | 0 | 3.7 min |
      | `add-ui-i18n` | 8 | 0 | 27.9 s |
      | `add-workflow-runs` | 28 | 0 | 1.2 min |
      | `add-worktree-labels` | 42 | 0 | 2.4 min |
      | Total | 304 | 0 | |

    - Blocked non-loopback requests: 0 in every config.
    - No existing spec needed a change: the delta changed none of their expected behaviour.
- [ ] 5.4 Manual check of the gestures the browser checks cannot reach: trackpad pinch in Chrome and Safari on macOS, and touch pinch and one-finger scroll on Android Chrome or iPadOS Safari, against `specwave demo --port 0`. Verify: one line per device and browser is recorded here (works, or best effort as design D3 says). A device that is not available is recorded as not checked, with the reason.
  - Open: not checked, needs real devices (trackpad Chrome and Safari, touch devices); left for the user.

## 6. Documentation (`specwave-docs-keeper`)

- [x] 6.1 `docs/TRD.md`:
  - §5: add FR-39 "Zoom, pan, and fit the crew canvas" (P1), with an acceptance that points at the `crew-canvas` scenarios. First confirm FR-39 is still free against `crew-card-liveliness` and `crew-command-wires` (which land after this change), and take the next free crew id if not, updating the delta spec text to match;
  - §3.1: the Crew row gains "zoom, pan, and fit";
  - §4: check the crew flow.

  Verify: `grep -n "FR-39" docs/TRD.md` shows the row, and `openspec validate crew-canvas-zoom --strict` still passes.
- [x] 6.2 `docs/ARCHITECTURE.md`:
  - §12, crew canvas "Layout" bullet: the viewport, sizer, and stage transform; the layout at 100%; stage-coordinate wires with the minimum stroke; the toolbar and keys; the memory-only level; the HandoffSpark scaled entry translation;
  - §4: `crew-zoom.ts` and `CanvasZoomBar.tsx`;
  - §16: ADR-078 "Crew canvas zoom is a CSS transform on the DOM stage inside a native scroll viewport; layout stays at 100%; no pan-zoom library; level in memory only" (design D1, D9). The rejected options are custom pan offsets, CSS `zoom`, an SVG `viewBox`, and panzoom/d3-zoom.

  Verify: `grep -n "ADR-078" docs/ARCHITECTURE.md` shows the §16 row and the §12 reference.
- [x] 6.3 `README.md`: the "Crew" bullet under "What v0.1 will include" mirrors the TRD §3.1 Crew row. Verify: both say "zoom, pan, and fit".
- [x] 6.4 `CLAUDE.md`, "Current state" dashboard sentence: the crew canvas with zoom, pan, and fit. Verify: a grep for "zoom" in `CLAUDE.md`.
- [x] 6.5 `.claude/skills/specwave-design-system/SKILL.md`:
  - the crew canvas paragraph: the toolbar group, the keys `+ - 0`, Fit, `crew.zoom.*` strings, and the memory-only level;
  - the Accessibility section: drag always has a non-drag alternative (WCAG 2.5.7) and zoom never animates.

  Verify: a grep for `crew.zoom` in the skill.
- [x] 6.6 Run the docs-keeper sweep over `docs/`, `README.md`, `CLAUDE.md`, and `.claude/skills/specwave-*` against the code that ships. It confirms that `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, and the other skills need no change, and that TRD §7 and ARCHITECTURE §8 are untouched (no API change). Verify: the sweep's findings are listed here.
- [x] 6.7 Check that the logo was not touched. Verify: `git diff --stat main -- assets/logo/ docs/LOGO.md` prints nothing.
  - Evidence (docs-keeper, 2026-12-10): FR-39 free (no other change claims it) and added to TRD §5.4 and the §3.1 Crew row; ARCHITECTURE §4 files, §12 "Zoom, pan, and fit" bullet, §16 ADR-078; README, CLAUDE.md, and the design-system skill updated. RESEARCH, LOGO, CONFIG, TRD §7, ARCHITECTURE §8 and the other skills: no drift. Logo diff empty.

## 7. Review

- [x] 7.1 Stage 5 gate (moderate): `specwave-qa-engineer`, read-only on one stable snapshot. It checks acceptance and test evidence against every scenario of `specs/crew-canvas/spec.md` and ends with ship or do-not-ship and the minimum fix set. Verify: the verdict and the snapshot SHA are recorded here.
  - Stage 5 gate, round 0 (2026-12-10, `specwave-qa-engineer`), on snapshot `0636ebc` (`0636ebc9899a5d1f797cd90f628f4d0795872380`, the branch head). Its `web/` and Go files equal `54eb606`, which built the stage 4 binary `specwave v0.1.0-1-g54eb606`. Verdict: **ship**. Minimum fix set: none.
    - Acceptance: every one of the 35 scenarios in `specs/crew-canvas/spec.md` has a browser test titled "crew-canvas › <scenario>". The titles were diffed against the spec and are equal. 34 also have a unit test; "Exported page" is browser only. Safari gesture events are covered by a unit test only, because the configs run Chromium.
    - TEST SCOPE (moderate), rerun on the snapshot:
      - The 32 web test files that import a changed module (the grep includes `i18n` importers): 31 files passed and 1 skipped (`seam.test.ts`, which needs a live server and is untouched). 568 tests passed.
      - `pnpm --dir web lint` ok: 14 stylesheets, 74 source files, `tsc`, tokens.
      - `openspec validate crew-canvas-zoom --strict`: "Change 'crew-canvas-zoom' is valid".
      - `make smoke` (on a free port, smoke dir in the scratchpad): "GET / serves the built UI with a CSP", 9,811,426 bytes.
      - No Go, testdata, reducer, or lockfile change, so there is no parity run.
    - Browser: the whole `playwright.crew-canvas-zoom.config.ts` with `SW_E2E_SKIP_BUILD=1`: 142 passed (6.0 min). Blocked non-loopback requests: 0. axe: 117 scans (25%, 50%, 100%, 200%, the export page, ID) with 0 violations. Report: `<scratchpad>/wfA-crew-canvas-zoom/gate-e2e/report/`.
    - Invariants hold:
      - CSSOM writes only (no `style` attribute, `cssText`, or `innerHTML`), and the export page reports no CSP violation.
      - Markup in activity is shown as text at 200%.
      - Zoom touches no storage, cookie, URL, or server, and nothing has a transition.
      - No new dependency, endpoint, config key, event kind, or CLI command. No secret-shaped literal in the diff.
    - Non-blocking notes (no scenario fails):
      - (1) At 25% a dashed wire's gaps nearly close. The 1-screen-px minimum stroke (4 stage px) with round caps fills 4 of the 5 px gap. A probe of the exact `.sw-wire` rules found the weakest gap column 48% drawn at DPR 1 and 29% at DPR 2, against clean gaps at 40% and above. The 25% screenshots still show a dash texture. Optional fix in `crew.css`: scale the dash of non-explicit wires by `max(1, 0.625 / var(--sw-zoom, 1))`.
      - (2) The card focus ring scales with the stage: 0.5 px on screen at 25%. It is thin but visible (WCAG 2.4.7). Optional fix: `outline-width` and `outline-offset` of `max(2px, calc(2px / var(--sw-zoom, 1)))` for `.sw-crew__stage :focus-visible`.
      - (3) The header of `web/src/components/crew-zoom.test.ts` names no requirement id. Add FR-39.
      - (4) Zooming out past the point where the crew is narrower than the canvas cannot keep the point under the pointer, because of native scroll plus centring (stage 4 note 2). The scenario's single notch holds. The docs-keeper may qualify the requirement text at archive.
- [x] 7.2 Loop rounds: one line per round, naming the findings, the owning role, and what was rerun or reused (LOOP rule). Verify: the last round ends with the required gate returning ship on the final state.
  - Round (2026-12-10, browser findings, owner specwave-frontend): FR-39 'Pinch zooms' drifted the point between the fingers (touch 160% in 48 moves: 11.8 px at 1280, 3.9 px at 400; trackpad 0.4 to 7.6 px; 96 touch moves 46 px). Cause: `applyAt` in `web/src/components/useCanvasZoom.ts` read `scrollLeft`/`scrollTop` back every frame and Chromium rounds them to whole pixels at DPR 1. Fix: the controller keeps the fractional scroll its last zoom asked for (`wanted`) and uses it while the browser's value is within 1 px of it; it is dropped on pan, reveal, fit, and when the gesture settles. New unit test in `CrewCanvas.zoom.test.tsx` rounds scroll writes like Chromium (96 touch moves to 160%, drift at most 1 px; fails without the fix, 1.8 px). Rerun: `CrewCanvas.zoom.test.tsx` 43 passed, `pnpm --dir web test` 1405 passed (one earlier full run showed 1 failure that did not repeat in 3 later runs and was not identified), `pnpm --dir web lint` ok, `playwright.crew-canvas-zoom.config.ts` with 'Pinch zooms' 4 of 4 passed, then the whole config 142 passed, blocked non-loopback requests 0. No projection change, no golden or reducer impact. The stage 5 gate is not rerun here: 7.1 and 7.2 stay open.
  - Round (2026-12-10, PR run #89, owner specwave-frontend): PR run: Pinch zooms failed on Linux CI (1280-light, deterministic, first pass and rerun; the other 141 passed): touch drew the point at 477.60 for 472.50 and trackpad at 476.35, only X, with `scrollbar-gutter: stable` giving a 15 px classic scrollbar (client box 547 of 562). Reproduced in the Playwright 1.65.1 Linux container (arm64, same numbers: 477.60 and 475.32). Cause: not the gutter maths (every offset and size was right) but Chromium's whole-pixel scroll quantizer: on Linux, `scrollLeft = 1.67` read back 0 and `1.63` read back 2 (not nearest-pixel rounding), so the first frames of a gesture read back more than 1 px from `wanted`; the `<= 1` check then dropped the fraction and the lost 1 to 2 px stuck, 5 px by 160%. Fix in `useCanvasZoom.ts`: write whole pixels (`Math.round`) and keep `read`, the browser's value right after the write; `wanted` is used while the current scroll is within 1 px of `read` or of `wanted` (a viewer's scroll or a clamp still drops it). The 2 px bound is unchanged; drawn error is now 0.1 px (touch) and 0.15 px (trackpad) in the container. New unit test in `CrewCanvas.zoom.test.tsx` (viewport with a 15 px gutter, `clientWidth` 985 of `offsetWidth` 1000, a scroll setter that lands fractions on the wrong pixel): fails without the fix (53 px drift), passes with it. Rerun: `pnpm --dir web test`, `pnpm --dir web lint`, `make build`, the whole `playwright.crew-canvas-zoom.config.ts` on macOS and in the Linux container (142 passed, blocked non-loopback requests 0). No projection change, no golden or reducer impact.
    - Stage 4 rerun for this round (`specwave-qa-engineer`, 2026-12-10): only the five titles that zoom by Ctrl or Cmd wheel or pinch, 20 runs on a binary built from `54eb606`. Result: 20 passed, 0 blocked requests, 16 axe scans with 0 violations. Reused and labelled: the other 30 titles (122 runs) and the 5.3 regression, because their paths start `applyAt` with `wanted` null. Refreshed table: 142 of 142 pass (5.2).
  - Round (2026-12-10, stage 5 gate round 0, `specwave-qa-engineer`): no finding needs a fix, so no owning role was briefed.
    - Rerun on the final state `0636ebc`: the TEST SCOPE unit files, lint, strict validation, smoke, and the whole browser config (see 7.1).
    - Reused and labelled: the 5.3 regression, as in the stage 4 rerun (no `web/` change since `54eb606`).
    - The required gate returns ship on the final state.
    - Verdict line: stage 5 gate (moderate) round 0, `specwave-qa-engineer`, snapshot `0636ebc`: ship, no fix set. Accepted non-blocking note recorded without a code change: dashed (inferred) wire gaps nearly close at 25% zoom (`web/src/components/crew.css`, dash set in `CrewCanvas.tsx`), see note (1) under 7.1.
- [ ] 7.3 Native-speaker review note for the six `crew.zoom.*` Indonesian strings, together with the row 35 review. Verify: a line here records whether they were reviewed or left for the release checklist.
  - Open: left for the release checklist together with the row 35 review (needs a native speaker).
- [x] 7.4 Deliver the commit message `<scratchpad>/crew-canvas-zoom-commit.txt` (`feat(web): zoom, pan, and fit the crew canvas`, 3 to 6 bullets naming `crew-canvas-zoom`, with no Co-Authored-By trailer, per the maintainer's rule), then the PR body `<scratchpad>/PR-<nn>-crew-canvas-zoom.md` with exactly the five sections. Show both raw. Verify: both files exist and are shown, and nothing is committed or pushed until the user says so.
  - Open: the commit message and PR body files are written and the commit is amended; ticked after the PR run (needs the PR run).
  - Archive-time (2026-12-10, orchestrator): PR run done, PR #89 merged 192cbb6, CI green after the Linux pinch-zoom fix.

## Workflow follow-up

- After merge: the docs-keeper archive sweep, `openspec validate crew-canvas-zoom --strict`, archive (the delta merges into `openspec/specs/crew-canvas/spec.md`), and mark ROADMAP row 57 archived with the date.
- Cleanup per `openspec/config.yaml`:
  - remove the worktree only when it is clean and merged;
  - stop only the servers this change started, by PID;
  - remove the scratch e2e output and keep the PR body and commit message;
  - never touch the user's server on 4777, `.specwave/`, `~/.cache/specwave/`, or `~/.claude/`.
