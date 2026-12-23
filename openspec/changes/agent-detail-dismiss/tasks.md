# Tasks

## 1. Risk and gates

- [x] 1.1 Record the risk level and confirm the planning artifacts validate. Verify: the level and its reason are written here, and `openspec validate agent-detail-dismiss --strict` prints "Change 'agent-detail-dismiss' is valid".
  - Recorded 2026-12-10 at planning: risk **moderate**.
    - Why moderate: an ordinary behaviour change in one view (the crew canvas and its detail drawer), browser only, with focus handling.
    - Why not high: no SEC area is touched. That covers the hook endpoint, hook responses, broker, steering and pause calls, redaction, export content, token or guard, and launchers. There is no projector, event schema, pipeline, or hub change. The note composer is only read (its draft value), never changed.
    - Why not low: a new dismiss path and its focus rules change behaviour, not only styling.
  - Mermaid (2026-12-10, at planning): all seven diagrams in design.md rendered (re-run after the 2026-12-10 update) without error with `npx -y @mermaid-js/mermaid-cli`. The puppeteer browser download failed on this machine, so the run used the cached Chrome for Testing 159 through `-p` (`executablePath`).
  - `openspec validate agent-detail-dismiss --strict` (2026-12-10, at planning): "Change 'agent-detail-dismiss' is valid".
- [x] 1.2 Record the roles per stage. Verify: each role's report is summarised under this task before it is ticked.
  - Stage 1: `specwave-frontend` for all of `web/src`.
  - Stage 2 (contract check): skipped. No harness payload or OpenSpec output is read or returned.
  - Stage 3 (`specwave-qa-engineer`): skipped. The change involves no golden session, reducer parity, correlation fixture, NFR-01 load test, approval suite, or fail-open check, because the projection and the hook path do not move. Stage 1 owns the unit tests.
  - Stage 4: `specwave-qa-engineer`, because the change has a browser surface. Its own tests went in `web/e2e/specs/crew-wires-drawer.spec.ts` until task 3.6 moved them to `web/e2e/specs/agent-detail-dismiss.spec.ts` (PR #104 review); it also runs the regression titles of task 3.3.
  - Documentation: `specwave-docs-keeper`.
  - Stage 5: `specwave-qa-engineer` (the moderate gate).
  - `specwave-security-reviewer`: not required, because the change is not SEC.
  - Reports (2026-12-10/11):
    - Stage 1, `specwave-frontend`: tasks 2.1 to 2.9 and 3.1 (three rounds; see each task).
    - Stage 2: skipped, as recorded.
    - Stage 3: skipped, as recorded; stage 1 owns the unit tests.
    - Stage 4, `specwave-qa-engineer`: tasks 3.2 to 3.5 (3.4 red, then green; 3.5 and the three-project round B).
    - Documentation, `specwave-docs-keeper`: tasks 4.1 to 4.7, plus the loop round that narrows the F1 claims.
    - Stage 5, `specwave-qa-engineer`: round 0 do-not-ship (F1); round 1 void (the rule changed); rounds 2 and 3 do-not-ship on copy only; the final round is recorded under 5.1.
    - PR #104 review round (2026-12-19): stage 1 `specwave-frontend` tasks 2.10 and 2.11; stage 4 `specwave-qa-engineer` task 3.6; `specwave-docs-keeper` task 4.8 and the gate loop copy fixes; stage 5 `specwave-qa-engineer` gate, recorded under 5.1.
    - `specwave-security-reviewer`: not run; the change is not SEC.
- [x] 1.3 Record the skills. Verify: the skills applied and the skills missing are listed here.
  - Every role: `specwave-invariants`.
  - Frontend and QA: `specwave-design-system` and `frontend-design`.
  - Not needed: `specwave-event-model`, `specwave-hook-contract`, `specwave-openspec-contract`.
  - A skill missing from the session is named as missing, never as applied.
  - Applied by every role: `specwave-invariants`. Frontend and QA: `specwave-design-system`.
  - Missing from the session, never applied: `frontend-design` (each role reported it missing).
  - Loaded but not needed: `specwave-event-model`, `specwave-hook-contract`.
- [x] 1.4 Run the preflight and record each result here. Verify each check:
  - (1) `git status --short --branch` shows `change/agent-detail-dismiss` on top of `main`.
  - (2) Dependencies: rows 57 `crew-canvas-zoom`, 58 `crew-command-wires`, and 59 `agent-detail-drawer` are archived (`openspec/changes/archive/2026-12-10-*`).
  - (3) `openspec validate agent-detail-dismiss --strict` passes.
  - (4) `node --version` is 20.19 or later and `pnpm --version` is reported. Go is not needed: no Go file changes.
  - (5) `lsof -nP -iTCP:4777 -sTCP:LISTEN` is checked. Never stop a process this change did not start; every server and e2e run uses `--port 0`.
  - (6) A scratch `store.dir` under the session scratchpad is used, never the user's `.specwave/`.
  - Preflight recorded 2026-12-10 (orchestrator, before stage 1):
    - (1) `## change/agent-detail-dismiss`, HEAD `9113bba` (= `main`, ancestor check passes); uncommitted: this change's planning files and `openspec/ROADMAP.md` row 62.
    - (2) Rows 57, 58, 59 are archived: `openspec/changes/archive/2026-12-10-{crew-canvas-zoom,crew-command-wires,agent-detail-drawer}` exist.
    - (3) `openspec validate agent-detail-dismiss --strict`: "Change 'agent-detail-dismiss' is valid".
    - (4) node v22.23.4, pnpm 10.33.4, `web/node_modules` present. Go not needed.
    - (5) Port 4777 is held by the user's own `specwave serve` (pid 2329). It is never stopped and never used; every server and e2e run uses `--port 0`.
    - (6) Scratch dir: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/`.

## 2. Outside click, open-card toggle (removed by 2.10), action list, and icon close button (`specwave-frontend`)

- [x] 2.1 Add `CloseIcon` to `web/src/components/icons.tsx` (the `Icon` wrapper, path `M6 6l12 12M18 6L6 18`), and extend the file's header comment: an icon sits next to a word or names its button through `aria-label` (design D6). Verify: `rg "export const CloseIcon" web/src/components/icons.tsx` matches, and `pnpm --dir web lint` passes.
  - Stage 1 (`specwave-frontend`, 2026-12-10): `CloseIcon` added (path `M6 6l12 12M18 6L6 18`); the header comment names `aria-label` buttons. Lint ok.
- [x] 2.2 Rework the drawer's header in `AgentDetail.tsx` (design D6):
  - add a top row `div.sw-detail__top` holding the `detail.title` eyebrow and the close button `sw-btn sw-detail__close`;
  - the button gets `aria-label={t('detail.close')}`, `<CloseIcon />` as its only child, and no visible text;
  - `.sw-detail__head` keeps the name and the status badge.

  Verify with `AgentDetail.test.tsx` cases:
  - the button is named "Close agent details", and "Tutup detail agen" after a switch to Bahasa Indonesia;
  - its `textContent` is empty and it holds one `svg[aria-hidden="true"]`;
  - it is inside `.sw-detail__top` together with the eyebrow and comes before the `h3`;
  - the existing close-button and Escape cases still pass.
  - Stage 1: `div.sw-detail__top` holds the eyebrow and `sw-btn sw-detail__close` (`aria-label={t('detail.close')}`, `<CloseIcon />` only, no text, no `title`); `.sw-detail__head` keeps the `h3` and badge. `AgentDetail.test.tsx` 19 to 23 cases: "Name in both languages", "Icon only", "Top-right placement", "Keyboard", "Target size"; the existing close and Escape cases pass.
- [x] 2.3 Style the top row and the icon button in `web/src/components/crew.css` (design D6):
  - `.sw-detail__top` is a flex row, space-between, centred;
  - `.sw-detail__close` is at least 32 by 32 px with the icon centred, and stays 44 by 44 px in the `max-width: 560px` block;
  - `margin-left: auto` on the button is gone;
  - no sticky positioning, tokens only, no hard-coded colour.

  Verify:
  - the stylesheet assertions in `AgentDetail.test.tsx` (the drawer styles case) are extended to the 32 px and 44 px minimums and to no `position: sticky` on `.sw-detail__top`;
  - `pnpm --dir web lint` passes;
  - `grep -rn "setAttribute('style'" web/src` prints nothing.
  - Stage 1: `.sw-detail__top` flex row, space-between; `.sw-detail__close` at least 32 by 32 px (`padding: var(--space-1)`), 44 px kept in the `max-width: 560px` block (the base rule sits above it); `margin-left: auto` removed; no sticky. The assertions are in a new "Target size" case beside the drawer-styles case. Lint ok; `grep -rn "setAttribute('style'" web/src` prints nothing.
- [x] 2.4 (superseded by 2.9: only an empty area closes the drawer and `data-keeps-drawer` is gone) Mark the controls that keep the drawer open (design D1): add `data-keeps-drawer` to the zoom group in `CanvasZoomBar.tsx`, the language group in `LanguageSwitcher.tsx`, and the button in `ThemeToggle.tsx`. Verify: a unit case asserts that each of the three renders with the attribute, and `rg "data-keeps-drawer" web/src/components --glob '!*.test.*'` lists exactly those three components and `CrewCanvas.tsx`.
  - Stage 1: `data-keeps-drawer` on `.sw-zoom__group` (the group, not the wrapper, so the strip beside it counts as outside), `.sw-lang`, and the `.sw-theme` button. `rg` lists exactly those three plus `CrewCanvas.tsx`; a marker case asserts all three.
- [x] 2.5 (superseded by 2.9: only an empty area closes the drawer and `data-keeps-drawer` is gone) Add the outside-click listener and the no-reveal close to `CrewCanvas.tsx` (design D2 to D5).
  - **Close options.** `close` takes `{ returnFocus, reveal }`. The button, Escape, and `cancel` keep the reveal; Escape on a card keeps `returnFocus: false`.
  - **When the listener exists.** An effect adds a bubbling `click` listener on `document` only while a card is chosen and the window is wide (not `narrow`). It removes the listener on close, when the mode changes to sheet, and on unmount.
  - **What it ignores.** It returns early when any of these holds:
    - `detail === 0`;
    - the target is inside the drawer element;
    - the target is inside `[role="treeitem"]` or `[data-keeps-drawer]`;
    - `getSelection()` is not collapsed;
    - a `textarea` inside the drawer has a non-empty value.
  - **What it does otherwise.** It only closes; the clicked element's own action runs untouched, and Specwave focuses nothing for it. Focus is decided before closing:
    - when `document.activeElement` is neither `body` nor inside the drawer, focus stays where it is;
    - else the opening card is focused with `preventScroll` and no `revealCard`.

  Verify with `CrewCanvas.drawer.test.tsx` cases, one per delta scenario of "Detail drawer closes on a click outside", using `MouseEvent('click', { detail: 1, bubbles: true })` for pointer clicks:
  - canvas background: closes, focus on the card, `scrollLeft`/`scrollTop` and zoom unchanged, `revealCard` not called;
  - a message-stream heading: closes;
  - an outside button that the click focused: closes, its own action runs (a spy is called), and focus stays on it;
  - an outside button clicked while focus is inside the drawer and the click did not move it (the Safari case): closes, its action runs, and focus is on the card;
  - a region heading with `tabindex="-1"`: closes, and focus is on the card;
  - another card: switches to that agent;
  - a pan (pointer down, move more than 4 px, up, click): stays open;
  - zoom in, then the "ID" language option: stays open, with labels in Bahasa Indonesia;
  - a non-collapsed selection: stays open;
  - a draft "check the tests": stays open and keeps the text;
  - a `detail: 0` click: stays open;
  - narrow mode: no listener reacts;
  - after close: the listener is removed (a later click does nothing);
  - the existing close, Escape, vanished-agent, and focus-return cases still pass.
  - Stage 1: `close({ returnFocus, reveal })`; Escape on a card calls `close({ returnFocus: false })`. A passive effect adds the bubbling `document` click listener only while a wide drawer is open. It uses `e.composedPath()` so a drawer control that removes itself on click (Resend, Cancel, Withdraw) still counts as inside. It ignores `detail` 0, the drawer, `[data-keeps-drawer]` and `[role="treeitem"]`, a non-collapsed selection, and a drawer textarea with text; otherwise it closes without reveal, leaving focus that the click placed outside the drawer. New describe "Detail drawer closes on a click outside" (17 cases, one per scenario, plus the Safari case, the tabindex -1 heading, the marker check, a click inside the drawer, and the listener lifetime). Each guard was mutation-checked against a named failing test.
  - Reconciled: the tabindex -1 heading case follows D5 (focus that a real click placed on the heading stays there; a dispatched click with focus inside the drawer returns it to the card). The bullet above that said "focus is on the card" was wrong against D5.
- [x] 2.6 (superseded by 2.10: the open-card toggle is removed after the PR #104 review) Close the drawer when the open card is clicked again (design D9).
  - `AgentCard.tsx` passes the click's `detail` to `onOpen`.
  - In `CrewCanvas.tsx`, a click on the open card with `detail === 1` calls `close({ returnFocus: true, reveal: false })`.
  - `detail >= 2` and `detail === 0` keep it open.
  - Any click on a card that is not open opens it (or switches to it) as today.
  - Enter and Space in `onKeyDown` are unchanged.

  Verify with `CrewCanvas.drawer.test.tsx`:
  - the existing case "The open card chosen again: the drawer stays open for it, and a keyboard choice moves focus into the drawer" (line 110) is rewritten as three cases, titled after the delta scenarios:
    - "The open card chosen again": a `detail: 1` click closes it, focus is on the card, and `scrollLeft`, `scrollTop`, and zoom are unchanged;
    - "The open card chosen again by keyboard": Enter keeps it open and focus moves into the drawer;
    - "Double click on a card": `detail` 1 then 2 on a closed card leaves it open;
  - a double-click on the open card ends with the drawer open;
  - a workflow run card's click still shows or hides its members and opens no drawer;
  - "Open by pointer" and "Another card chosen while open" still pass.
  - Stage 1: `AgentCard` and `RunCard` pass the click's `detail` (`RunCard` too: run sub-cards are cards; design D9 updated). `choose(key, detail)` closes with `{ reveal: false }` for the open card at `detail` 1, otherwise `open(key, false)`. The line 110 case is split into the three scenario cases; added: `detail` 0 on the open card, the open run sub-card, a workflow card that still toggles members and opens no drawer. `RunCard.test.tsx` asserts `('run:b2', 1)` and `('run:b2', 0)`.
- [x] 2.7 Fix the page jump on open (design D10): give `.sw-crew__frame` `overflow-x: clip` in `web/src/components/crew.css` (`overflow-y` stays visible), and change nothing in the slide-in.

  Verify:
  - a `CrewCanvas.drawer.test.tsx` stylesheet case asserts `overflow-x: clip` on `.sw-crew__frame` and no `overflow: hidden` or `overflow-x: hidden` there;
  - the existing reduced-motion and 160 ms slide-in cases still pass;
  - `pnpm --dir web lint` passes;
  - the browser proof is the 3.2 scenario "Opening does not scroll the page", because happy-dom has no layout.
  - Stage 1: `overflow-x: clip` on `.sw-crew__frame`, `overflow-y` and the slide-in unchanged. The case "Opening does not scroll the page" asserts `clip` and no `hidden`; the reduced-motion and 160 ms cases pass. The browser proof is task 3.2.
- [x] 2.8 Fix the vertical page jump on a keyboard open (design D11): in `web/src/components/CrewCanvas.tsx`, both `panel.current.focus()` calls (the `[selected]` effect and `open()`) pass `{ preventScroll: true }`. Change nothing else.

  Verify:
  - a `CrewCanvas.drawer.test.tsx` case spies on `HTMLElement.prototype.focus` and asserts both keyboard-open paths (Enter on a closed card, and Enter while the dialog already exists) focus the dialog with `{ preventScroll: true }`;
  - the existing "Open by keyboard", "The open card chosen again by keyboard", and focus-into-drawer cases still pass;
  - `pnpm --dir web lint` passes;
  - the browser proof is task 3.4, because happy-dom has no layout.
  - Stage 1 (`specwave-frontend`, 2026-12-11): both calls now pass `{ preventScroll: true }` (`CrewCanvas.tsx` lines 271 and 302), nothing else changed. New case "a keyboard open focuses the dialog without scrolling the page: both paths pass preventScroll (D11)" fails without the fix (`expected [] to deeply equal [ { preventScroll: true } ]`), and again with only one path fixed. `CrewCanvas.drawer` 3 runs: 61 of 61; with CrewCanvas, CrewCanvas.zoom, CrewCanvas.runs, AgentDetail: 5 files, 186 passed. `pnpm --dir web lint` ok, `tsc --noEmit` exit 0. Orchestrator recheck: the case passes.
- [x] 2.9 Close only on an empty-area click (design D1, user decision 2026-12-11).
  - In `CrewCanvas.tsx`, the outside-click handler returns when the click path holds an action: a native control (`a[href]`, `button`, `input`, `select`, `textarea`, `summary`, `label`), a widget role (`button`, `link`, `tab`, `option`, `menuitem`, `checkbox`, `radio`, `switch`), or a `tabindex` element that is not a heading. Cards and the drawer keep their rules.
  - Remove `data-keeps-drawer` from `CanvasZoomBar.tsx`, `LanguageSwitcher.tsx`, and `ThemeToggle.tsx`, and its mention in `CrewCanvas.tsx`.

  Verify with `CrewCanvas.drawer.test.tsx`:
  - "Click on a control outside the drawer": a button, a link, and a message row each keep the drawer open, and their action runs (a spy is called);
  - "Click on a change in the switcher": the drawer stays open for an agent still shown, and closes when the agent leaves the canvas;
  - a region heading with `tabindex="-1"`, the canvas background, and a region background still close it;
  - the zoom, language, and theme cases still pass without the marker (the marker test is rewritten to assert the attribute is gone);
  - `rg "data-keeps-drawer" web/src` prints nothing;
  - `pnpm --dir web lint` and `tsc --noEmit` pass.
  - Stage 1 (`specwave-frontend`, 2026-12-11): `CrewCanvas.tsx` gains the `ACTION` selector list and `isAction(el)` (an `ACTION` match, or any `tabindex` element that is not h1 to h6). The listener returns when the click path holds a `[role="treeitem"]` or an action; the other guards and the focus rule are unchanged. `data-keeps-drawer` is removed from the three components, which now equal `main`.
  - Tests (`CrewCanvas.drawer.test.tsx`, 64):
    - rewritten: "Click on a control outside the drawer" (a button, a link, and a message row keep the drawer open and their spies run once), the Safari case, and the marker test (it now asserts the attribute is gone);
    - added: "every action kind keeps the drawer open" (all native controls, the 8 widget roles, `tabindex` 0 and -1; an `<a>` without `href`, a plain div, and headings with `tabindex` close it), a region-background close, and "Click on a change in the switcher" (it stays open for an agent still shown, and closes when the agent leaves the canvas);
    - against the old rule, 5 cases fail, so the new cases are sensitive.
  - Runs: the drawer file 3 times, 64 passed each; 17 files that import a changed module, 325 passed; `pnpm --dir web lint` ok; `tsc --noEmit` exit 0. `rg "data-keeps-drawer" web/src --glob '!*.test.tsx'` prints nothing; the only hits are in the test that asserts its absence. Orchestrator recheck: the drawer file passes, and `isAction` is present.
- [x] 2.10 Remove the open-card toggle (design D9, user decision 2026-12-14, PR #104 review).
  - In `CrewCanvas.tsx`, `choose` no longer closes the drawer: a pointer click on the open card calls `open(key, false)` as on `main`, whatever its `detail`. The comment above `choose` says so.
  - `AgentCard.tsx` and `RunCard.tsx` go back to `onOpen(key)`; the `detail` parameter is removed from their props, `CrewCanvas.tsx`, and every caller.
  - Enter and Space, the document click listener, and every other close path are unchanged.

  Verify with `CrewCanvas.drawer.test.tsx`, using `MouseEvent('click', { detail: n, bubbles: true })`:
  - "The open card chosen again": a `detail: 1` click on the open card keeps the drawer open for the same agent, focus is on the card, and `scrollLeft`, `scrollTop`, and zoom are unchanged;
  - "Double click on the open card": `detail` 1 then 2 on the open card keeps the drawer open, and the dialog element is the same node before and after (no remount);
  - "Unsent note kept on a click of the open card": with "check the tests" in the note box, a click and then a double-click on the open card leave the drawer open and the text in the box;
  - the open run sub-card behaves the same, and a `detail: 0` click on the open card keeps it open;
  - "Double click on a card" (closed), "The open card chosen again by keyboard", "Open by pointer", and "Another card chosen while open" still pass; a workflow run card's click still shows or hides its members and opens no drawer;
  - each new case fails against the toggle (the code before this task);
  - `RunCard.test.tsx` and any `AgentCard` test assert `onOpen` is called with the key only;
  - `git diff main -- web/src/components/AgentCard.tsx web/src/components/RunCard.tsx` shows no `detail` parameter;
  - `pnpm --dir web lint` and `pnpm --dir web exec tsc --noEmit` pass.
  - Stage 1 (`specwave-frontend`, 2026-12-19): `choose` is `(key) => open(key, false)`; `AgentCard.tsx` and `RunCard.tsx` back to `onOpen(card.key)` (`git diff --stat origin/main` on both: empty). `CrewCanvas.drawer.test.tsx`: rewritten "The open card chosen again" (same dialog node, focus on card, scroll and zoom unchanged) and "Double click on a card" (closed card only); added "Double click on the open card", "Unsent note kept on a click of the open card" (textarea node and text kept), and the open run sub-card (`detail` 1, 2, 0). `RunCard.test.tsx` asserts `onOpen` gets `['run:b2']` only. Against the toggle: 5 fail (the four new cases and the RunCard case). Runs: 14 files that import a changed module, 382 passed; the drawer file 3 times, 72 each; `pnpm --dir web test` 1775 passed, 1 skipped; lint ok; `tsc --noEmit` exit 0. Orchestrator recheck: drawer, RunCard, MessageStream, AgentCard tests 129 passed; lint exit 0; tsc ok.
- [x] 2.11 Stop counting `tabindex` as an action (design D1, user decision 2026-12-14, PR #104 review point 2).
  - In `CrewCanvas.tsx`, `ACTION` gains `[data-sw-action]`, and `isAction(el)` becomes `el.matches(ACTION)`: the `hasAttribute('tabindex')` branch and the heading exception are removed. Its doc comment says what an action is and that a focus target is not one.
  - In `MessageStream.tsx`, each message row (`li.sw-msg`) gets `data-sw-action`. Its role, `tabIndex`, and keyboard handling are unchanged.
  - No other component changes: the change switcher's items already have `role="option"`, and every other click handler is on a `<button>` or a card.

  Verify with `CrewCanvas.drawer.test.tsx`, using `MouseEvent('click', { detail: 1, bubbles: true })`:
  - "Focus targets are not actions": a click on the body of a resolved approval card (`tabindex="-1"` set after it resolves), on the body of a pending approval card, and on the connection indicator (`role="status"`, `tabindex` 0) each close the drawer; a click on a pending card's own button keeps it open;
  - a message row still keeps the drawer open and replays its hand-off (it has no widget role, only `data-sw-action`);
  - the "every action kind keeps the drawer open" case swaps its `tabindex` 0 and -1 rows for `[data-sw-action]`, and a plain element with `tabindex` 0 or -1 now closes it;
  - a region heading with `tabindex="-1"` still closes it;
  - a click on the change switcher's listbox outside any option (`ChangeSwitcher.tsx`, `ul role="listbox" tabIndex=0`, an action before only through its `tabindex`) is an empty area and closes the drawer, while a click on an option keeps it open;
  - each new closing case fails against the old `isAction` (the code before this task);
  - a `MessageStream` test asserts every rendered row carries `data-sw-action`;
  - `rg -n "hasAttribute\('tabindex'\)" web/src/components/CrewCanvas.tsx` prints nothing;
  - `pnpm --dir web lint` and `pnpm --dir web exec tsc --noEmit` pass.
  - Stage 1 (`specwave-frontend`, 2026-12-19): `ACTION` gains `[data-sw-action]`, `isAction = (el) => el.matches(ACTION)` (tabindex branch and heading exception removed, doc comment updated); `MessageStream.tsx` puts `data-sw-action` on each `li.sw-msg`. New "Focus targets are not actions" cases: a pending approval card's body closes (its Approve button keeps it open and decides once), a decided card with `tabindex="-1"` closes, the connection indicator closes, a message row keeps it open, a `tabindex=-1` heading closes; the switcher listbox outside an option closes, an option keeps it open; the "every action kind" case uses `data-sw-action` and plain `tabindex` 0/-1 elements now close. `MessageStream.test.tsx` asserts every row has `data-sw-action`. Against the old `isAction`: 5 fail; without `[data-sw-action]` in `ACTION`: 4 fail. `rg -n "hasAttribute\('tabindex'\)" web/src/components/CrewCanvas.tsx`: no output. Note: `ApprovalInbox` sets `tabindex="-1"` on the pending card's `article` (the card that takes focus after another resolves), not on a decided item, so the decided-card case sets it in the test; the pending-card cases cover the real one.
## 3. Tests (`specwave-frontend` for stage 1, `specwave-qa-engineer` for stage 4)

- [x] 3.1 Run the unit test scope (TEST SCOPE: the test files that import a changed module). Verify:
  - `grep -rlE "from '\./(AgentDetail|AgentCard|CrewCanvas|icons|CanvasZoomBar|LanguageSwitcher|ThemeToggle)'" web/src` lists the files, and `pnpm --dir web exec vitest run <those files>` passes, with the counts recorded here;
  - `pnpm --dir web lint` and `pnpm --dir web exec tsc --noEmit` pass.
  - Stage 1 (2026-12-10): `pnpm --dir web exec vitest run` on the 15 files that import a changed module (AgentCard.facts, AgentCard, AgentDetail, CanvasZoomBar, ChangeSwitcher, crew-perf, CrewCanvas.drawer, CrewCanvas.runs, CrewCanvas, CrewCanvas.zoom, RunCard, StagePipeline, SteerComposer, WorkflowCard, WorktreeLabel): 15 files, 373 tests passed. `CrewCanvas.drawer` and `AgentDetail` run 3 times: 83 passed each, no flake. `pnpm --dir web lint`: "lint ok: 15 stylesheets, 81 source files"; `tsc --noEmit` exit 0; `pnpm --dir web build` ok. The full `pnpm --dir web test` was also run by stage 1: 71 files, 1762 passed, 1 skipped.
  - Orchestrator check (2026-12-10): `vitest run` on CrewCanvas.drawer, AgentDetail, RunCard, AgentCard: 4 files, 113 passed; `pnpm lint` ok.
- [x] 3.2 Stage 4: extend `web/e2e/specs/crew-wires-drawer.spec.ts`, run through `web/e2e/playwright.crew-wires-drawer.config.ts`, with one `test()` per browser-visible delta scenario. Titles are "crew-canvas › <scenario>" exactly as in the delta, each WHEN/THEN is a `test.step()`, and a full-page screenshot is attached after each step.
  - Scenarios:
    - click on empty canvas (scroll and zoom unchanged);
    - click elsewhere on the page;
    - click on a control outside the drawer;
    - click on another card;
    - the open card chosen again (pointer closes), the open card chosen again by keyboard, double click on a card;
    - pan does not close;
    - zoom and language controls keep it open;
    - selecting text does not close;
    - unsent note kept;
    - keyboard activation outside;
    - narrow sheet unchanged (400 px);
    - closing is instant (reduced motion);
    - icon only;
    - top-right placement;
    - target size (1280 and 400);
    - keyboard;
    - name in both languages;
    - axe scan with the icon button, light and dark;
    - opening does not scroll the page: with the page scrolled to the canvas at 1280 px, record `scrollX`, `scrollY`, and the first card's `x` on every animation frame from the click to the end of the slide-in, by pointer and by Enter, with motion allowed and reduced; every value stays constant. Before the fix this reads `scrollX` 0, 361, …, 0.
  - Not in e2e: "Replay, demo, and export", beyond the demo the config serves. It is covered by the shared component and recorded as such.
  - Verify: `SW_E2E_OUT=<scratchpad>/agent-detail-dismiss-e2e pnpm --dir web exec playwright test -c e2e/playwright.crew-wires-drawer.config.ts` passes. Non-loopback requests are blocked and logged with none. `pnpm --dir web e2e:plan` is rerun, and `web/e2e/durations.json` is updated if the plan asks for it.
  - Stage 4 (`specwave-qa-engineer`, 2026-12-10/11): `crew-wires-drawer.spec.ts` +22 tests (21 delta scenarios plus "Replay, demo, and export"); the config first gained 400, dark, reduced-motion, and real-scrollbar projects (since cut to three, see the user decision below and the Round B record under 3.5); the setup enables `interaction.steer` in the scratch project. Final run: `51 passed (3.6m)` over 6 projects, `[e2e] blocked non-loopback requests: 0`, server stopped (code 0). Axe: 84 scans, no violations. Close button 32x32 at 1280 and 44x44 at 400; icon contrast 18.58:1 light, 15.13:1 dark.
  - Jump proof: per-frame records (26 frames, pointer and Enter, light, dark, reduced motion): `scrollX` 0, `scrollY` 564, first card x 664, 0 document scroll events; the drawer's edge went 1243 to 823 over the 160 ms slide. Sensitivity: with `overflow-x` forced to `visible`, the pointer half fails with `scrollX` `[0, 383, 313, 249, 189, 135, 86, 44, 8]` and the Enter half fails likewise; reduced motion passes without the clip (no slide). Real scrollbar press, drag, and track click send no click to the document: no defect.
  - Not in e2e: the exported page (covered by the shared component and `CrewCanvas.drawer.test.tsx`), the macOS overlay scrollbar, and a local Linux scrollbar run (CI's Linux run covers it).
  - Report: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/report/index.html` (`cd web && npx playwright show-report /private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/report`); raw: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/final.log`, `results.json`, `axe.jsonl`.
  - Open finding, see 5.1: Enter on a card scrolls the page vertically when the canvas is only partly in the window (`scrollY` 388 to 488).
- [x] 3.3 Stage 4 regression: run the existing titles that open the drawer and then click elsewhere, with `--grep`, in the 1280 light project only.
  - Specs: `add-crew-canvas`, `add-stage-pipeline-ui`, `add-steer-composer-ui`, `add-ui-i18n`, `add-web-ui-shell`, `add-change-board`, `add-worktree-labels`, `crew-canvas-zoom`, `crew-card-liveliness`, `show-agent-models`, and `crew-wires-drawer` (found with `grep -l "agent-detail" web/e2e/specs/*.ts`).
  - Verify: each passes. A step that relied on a pointer click outside, or a second click on the open card, leaving the drawer open is updated in the same change and named here (`grep -n "agent-card" <spec>` around each drawer step). The user gets the report table and the absolute path of the report's `index.html`.
  - Stage 4 (2026-12-11), 1280-light, titles that open the drawer: add-crew-canvas 5, add-stage-pipeline-ui 1, add-steer-composer-ui 11, add-ui-i18n 1, add-web-ui-shell 1, add-change-board 1, add-worktree-labels 3, crew-canvas-zoom 7, crew-card-liveliness 3, show-agent-models 3, crew-wires-drawer 2: 38 of 38 passed, 0 blocked requests each. No step relied on an outside click or a second click on the open card; no regression spec was edited. `pnpm --dir web e2e:plan` exit 0, `durations.json` unchanged. Reports: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/regression/<spec>/report/index.html`.
- [x] 3.4 Stage 4, the partly-visible variant of "Opening does not scroll the page" (design D11), in `web/e2e/specs/crew-wires-drawer.spec.ts`.
  - Scroll so the canvas frame's bottom is 100 px below the window at 1280 px, focus a card, press Enter, and record `scrollX`, `scrollY`, and the first card's `x` on every frame until 400 ms after. Every value stays constant, and focus is inside the drawer. Do the same by pointer.
  - Run it once before task 2.8 lands, to see it fail (stage 4 measured `scrollY` 388 to 488), and again after, to see it pass.
  - Verify: the full `playwright.crew-wires-drawer.config.ts` run passes (51 tests plus the new ones), with 0 blocked requests. Also rerun "Open by keyboard" in `add-crew-canvas` and "Full path by keyboard" in `add-worktree-labels`, 1280 light.
  - Stage 4 (`specwave-qa-engineer`, 2026-12-11): the existing test "crew-canvas › Opening does not scroll the page" gains the partly-visible steps (frame bottom 100 px below the window), pointer and Enter, and `startFrames` waits two frames so its own setup scroll is not counted. It stays one test, so the config still counts 51, not "51 plus the new ones".
  - Red, on the pre-fix binary (`7d407911…`): `2 failed`, both at step 8: `Enter, canvas partly in view: window.scrollY on every frame (before: 388)`, received `[388, 488]`, about 31 ms after Enter, in 1280-light and reduced motion. The pointer halves passed.
  - Green, after `make build` (binary `1747f265…`): `51 passed (4.1m)`, 0 blocked requests, server stopped (code 0). Axe: 90 scans, 0 violations. Step 8 in 1280-light, 1280-dark, and reduced motion: `scrollY` 388, `scrollX` 0, first card x 664 on all 26 frames, 0 document scroll events, and focus inside the drawer.
  - Regression, 1280-light: `add-crew-canvas` "Open by keyboard" `1 passed (7.6s)`; `add-worktree-labels` "Full path by keyboard" `1 passed (12.0s)`; 0 blocked requests.
  - Reports: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/green-3.4/report/index.html`; frames: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/green-3.4/frames-3.4.txt` and `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/red-3.4/frames-3.4.txt`. The second D11 path (Enter while the drawer is open) is covered by the task 2.8 unit case.
- [x] 3.5 Stage 4 for task 2.9, in `web/e2e/specs/crew-wires-drawer.spec.ts`.
  - Update "crew-canvas › Click on a control outside the drawer" so the drawer stays open: the "What appears here" button, a message row, and a link if one is reachable. Assert the action runs.
  - Add "crew-canvas › Click on a change in the switcher".
  - Check that the empty-area cases (canvas background, stream heading, region background) still close the drawer.
  - Verify: after `make build`, the full `playwright.crew-wires-drawer.config.ts` run passes with 0 blocked requests. Rerun the 3.3 regression titles on the new binary.
  - Stage 4 (`specwave-qa-engineer`, 2026-12-11):
    - "Click on a control outside the drawer" now expects the drawer to stay open. The button flips `aria-expanded` and shows its hint; a message row replays its hand-off. There is no link on the dashboard, which the test annotates; the task 2.9 unit test covers links.
    - Added "Click on a change in the switcher": the drawer stays open for the orchestrator and for an agent with no change, and closes when the planner leaves the canvas.
    - Added a region-background close, and a text selection on a line that no action holds.
  - Full run after `make build` (binary `e2548444…`, no `data-keeps-drawer` in it): `53 passed (4.3m)`, 0 blocked requests, server stopped (code 0). Axe: 100 scans, 0 violations.
  - Regression, 1280-light: 36 of 36 across 10 specs; no spec was edited.
  - No red run, because no pre-2.9 binary was kept. green-3.4 ran the same control clicks on `1747f265` with the opposite assertion and passed, so the steps tell the two rules apart.
  - Round B (2026-12-11, user decision: Playwright projects of `crew-wires-drawer` cut from six to three, "option B"): the config keeps `1280-light`, `1280-light-reduced-motion`, and `1280-light-scrollbars`; `1280-dark`, `400-light`, and `400-dark` and the `narrow` constant are gone. Their coverage moved into the tests: "Narrow sheet unchanged" sets 400x800 before the page loads and checks the sheet in dark too; "Target size" narrows and restores; "Axe scan with the icon button" scans four theme paths (light and dark from the system, light and dark saved through the toggle) with the X contrast at least 3:1 on all four; "Keyboard" reads the focus ring in both themes; "Unsent note kept" scans the steering states in dark. The other 18 tests are not repeated in dark. No assertion was weakened.
  - Full run on binary `e2548444…` (no source change): `30 passed (2.7m)`: 1280-light 27, reduced-motion 2, scrollbars 1; 0 unexpected, 0 flaky; 0 blocked requests; server stopped (code 0). Axe: 63 scans, 0 violations (6 dark). `pnpm --dir web e2e:plan` exit 0, `durations.json` unchanged (3 unmeasured units, weighed as the median).
  - Known cost: dark is now switched after load, so anything read at mount under a dark system (for example the theme toggle's initial state) is no longer exercised in e2e. The 36 regression titles of round 3.5 are unaffected (separate configs) and stay valid.
  - Report: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/round-B/report/index.html`; summary: `round-B-evidence.txt`.
- Reports: `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-e2e/round-3.5/report/index.html` and `round-3.5-regression/<spec>/report/index.html`.
- [x] 3.6 Stage 4 for tasks 2.10 and 2.11, in a spec file of its own (design D8, PR #104 review heads-up, user decision 2026-12-19).
  - Move every test this change added to `web/e2e/specs/crew-wires-drawer.spec.ts` into a new `web/e2e/specs/agent-detail-dismiss.spec.ts`, run by a new `web/e2e/playwright.agent-detail-dismiss.config.ts` with a new `web/e2e/agent-detail-dismiss.setup.ts` (the three round-B projects; `interaction.steer` on in the scratch project). Titles stay "crew-canvas › <scenario>".
  - What the PR added to the `crew-wires-drawer` files for these tests (the `readFileSync` import and the widened `state()` type in the spec, the `interaction.steer: true` project config in the setup) is copied into `agent-detail-dismiss.spec.ts` and `agent-detail-dismiss.setup.ts`, not moved to `web/e2e/support/`, so the files owned by `crew-wires-drawer` go back to `main` untouched.
  - `web/e2e/specs/crew-wires-drawer.spec.ts`, `web/e2e/playwright.crew-wires-drawer.config.ts`, and `web/e2e/crew-wires-drawer.setup.ts` go back to `main`: `git diff --stat origin/main -- web/e2e/specs/crew-wires-drawer.spec.ts web/e2e/playwright.crew-wires-drawer.config.ts web/e2e/crew-wires-drawer.setup.ts` prints nothing.
  - Then make these edits in the new spec:
  - Add "crew-canvas › Focus targets are not actions": with the drawer open, a click on the connection indicator closes it; reopen, and a click on the body text of an approval card (when the served session shows one) closes it. When the session shows no approval card, the test annotates that and the unit test of task 2.11 covers it.
  - "Click on a control outside the drawer" still passes for a message row (now through `data-sw-action`).
  - Rewrite "crew-canvas › The open card chosen again" so a pointer click on the open card keeps the drawer open, with focus on the card and the canvas scroll and zoom unchanged.
  - Add "crew-canvas › Double click on the open card": a real `dblclick` on the open card keeps the drawer open, and the drawer does not leave the DOM between the two clicks (a `MutationObserver` or a per-frame check records no removal); it also asserts that no new `sw-drawer-in` animation starts: `dialog.getAnimations()` after the second click is the same finished Animation object as before it (corrected 2026-12-19 from "empty": `.sw-detail` has `animation-fill-mode: both`, so the opening slide-in stays listed, finished, while the dialog exists), matching the spec's "the slide-in does not play".
  - Add "crew-canvas › Unsent note kept on a click of the open card": type "check the tests", click the open card, then double-click it; the drawer stays open and the box still holds the text.
  - Keep "Double click on a card" for a closed card.
  - Verify: after `make build`, the full `playwright.agent-detail-dismiss.config.ts` run passes with 0 blocked requests and no axe violations; `playwright.crew-wires-drawer.config.ts` (back to `main`) passes; and the 3.3 regression titles pass on the new binary. `pnpm --dir web e2e:plan` is rerun and picks up the new config (its units unmeasured in `durations.json`, weighed as the median). The user gets each report's absolute path.
  - Stage 4 (`specwave-qa-engineer`, 2026-12-19): created `web/e2e/specs/agent-detail-dismiss.spec.ts`, `web/e2e/playwright.agent-detail-dismiss.config.ts` (the three round-B projects), and `web/e2e/agent-detail-dismiss.setup.ts` (`interaction.steer: true`), with the helpers copied from crew-wires-drawer; the three crew-wires-drawer files were rewritten from `git show origin/main:<path>` and `git diff --stat origin/main` on them prints nothing. New or rewritten: "The open card chosen again", "Double click on the open card" (MutationObserver: no removal or add; the same dialog on 27 frames; animations equal before and after, `sw-drawer-in/finished/same`), "Unsent note kept on a click of the open card" (same textarea, text kept), "Double click on a card" (closed only), "Focus targets are not actions" (connection indicator, `#pipeline-title`, and a real held approval card's command text each close; the hold is released as `viewer_left` when the page leaves), "Click on a control outside the drawer" (message row through `data-sw-action`).
  - Runs after `make build` (one source state; the Makefile stamps the build time, so the binaries differ only in that stamp): agent-detail-dismiss `29 passed (2.5m)` on the binary its own setup built (05:19:49Z) (1280-light 26, reduced motion 2, scrollbars 1), axe 59 scans, 0 violations; crew-wires-drawer (back to `main`) `4 passed (34.3s)` on its setup's rebuild `855bc962…` (05:23:35Z), which the regression runs reused, axe 9, 0 violations; the 3.3 regression titles, 1280-light, 36 of 36 across 10 specs; 0 blocked requests everywhere; every server stopped (code 0). Red, on `HEAD` before 2.10/2.11 built from `git archive`: `5 failed, 1 passed` (only the closed-card double click passes). `pnpm --dir web e2e:plan` exit 0 (20 shards, 21 configs, 89 projects, 906 tests); `durations.json` unchanged (new units weighed as the median).
  - Environment: `make build` from the repo root picked pnpm 12.30.1 through corepack (`ERR_PNPM_BAD_PM_VERSION` against the pinned 10.33.4), so the runs used a scratchpad shim running `corepack pnpm@10.33.4`, and Chromium build 1255 was downloaded into the scratchpad (`PLAYWRIGHT_BROWSERS_PATH`). No repository change.
  - Orchestrator recheck: logs show `29 passed` and `4 passed` with 0 blocked requests, the red log `5 failed, 1 passed`, the restore diff empty.
  - Reports: `/private/tmp/claude-501/-Volumes-RafiNovandi-SSD-Documents-GitHub-specwave/0f771c42-be5e-46a9-992e-ca1bf4f13779/scratchpad/agent-detail-dismiss-e2e/dismiss/report/index.html`, `/private/tmp/claude-501/-Volumes-RafiNovandi-SSD-Documents-GitHub-specwave/0f771c42-be5e-46a9-992e-ca1bf4f13779/scratchpad/agent-detail-dismiss-e2e/crew-wires-drawer/report/index.html`, `/private/tmp/claude-501/-Volumes-RafiNovandi-SSD-Documents-GitHub-specwave/0f771c42-be5e-46a9-992e-ca1bf4f13779/scratchpad/agent-detail-dismiss-e2e/regression/<spec>/report/index.html`, `/private/tmp/claude-501/-Volumes-RafiNovandi-SSD-Documents-GitHub-specwave/0f771c42-be5e-46a9-992e-ca1bf4f13779/scratchpad/agent-detail-dismiss-e2e/red/report/index.html`.
- [x] 3.7 Fix "crew-canvas › Top-right placement" (PR #104 follow-up, maintainer comment 2026-12-23). On the merged head the test expects the close button inside the drawer's padding, but the button lines up with the last zoom button (design D6), so it fails with 4 px against at most 1. The run recorded in 3.6 does not hold for that head. Change the test only: compare the button's right edge with that of `zoom-fit`.
  - Verify: the test fails with 4 px before the edit; after it, the full `playwright.agent-detail-dismiss.config.ts` passes (29 tests); `pnpm --dir web lint` passes.
  - Run 2026-12-23 on `c825af3` (`make build`, Chromium 1255). Before the edit: "Top-right placement" failed, expected at most 1, received 4, as in CI. After it: 29 of 29 passed (1280-light 26, reduced motion 2, scrollbars 1), run in three parallel parts, each with its own server; 59 axe scans, 0 blocked requests; lint ok. Only the test changed: no CSS, component, or delta spec change, so the stage 5 gate was not rerun.
## 4. Documentation (`specwave-docs-keeper`)

- [x] 4.1 (superseded in part by 4.7: only an empty area closes the drawer, so the exception list is replaced) Amend `docs/TRD.md` FR-35: the close list gains "a pointer click outside the wide drawer (not on a card, the zoom, language, or theme controls, a pan, a text selection, or with an unsent note)" "a pointer click on the open card (not the second click of a double-click; Enter keeps it open)", and "an icon close button in the top-right corner". Verify: `rg -n "FR-35" docs/TRD.md` shows the amended row, and TRD §7 and ARCHITECTURE §8 need no change (no API).
  - Docs-keeper (2026-12-11): FR-35 (TRD line 228) now names the icon close button in the top-right corner, the outside click with its exceptions (cards, zoom, language and theme controls, a pan, a text selection, a keyboard click, an unsent note; it only closes, and lost focus returns to the card without scrolling), and the open-card click (single click closes, double click does not, Enter or Space keeps it open). TRD §7 and ARCHITECTURE §8 unchanged (no API).
- [x] 4.2 (superseded in part by 4.7: the `data-keeps-drawer` text is gone from §12) Update `docs/ARCHITECTURE.md` §12: the "Detail drawer" bullet (outside click and its exceptions, `data-keeps-drawer`, focus without reveal, icon button, and the frame's `overflow-x: clip` that keeps the slide-in from scrolling the page) and the `AgentDetail.tsx` file note ("close button, Escape, `cancel`" becomes "icon close button, Escape, `cancel`, outside click"). The bullet's "The open card chosen again keeps it open" becomes the click rule of design D9. In §16, amend the ADR-080 row: (2) is rewritten, and (6) and (7) are added (design D7). Note that row 59 design D5's "a click outside does not close it" and "no toggle" are superseded. Verify: `rg -n "ADR-080" docs/ARCHITECTURE.md` shows the amended row, and `rg -n "data-keeps-drawer" docs/ARCHITECTURE.md` matches §12.
  - Docs-keeper: §4 file note (line 1252) and §12 "Detail drawer" bullet (line 1269) describe the outside click, its ignore list, `data-keeps-drawer` on `.sw-zoom__group`, the language switcher and the theme toggle, focus without reveal, the icon button, `overflow-x: clip` on the frame, and `preventScroll` on the keyboard focus; "The open card chosen again keeps it open" is replaced by the D9 rule. §16 ADR-080 (line 1513) stays one row: (2) rewritten, (6) and (7) added, and row 59 D5's two points marked superseded 2026-12-11. `rg -c "data-keeps-drawer" docs/ARCHITECTURE.md`: 2.
- [x] 4.3 Check that `README.md` (the Crew line mirrors TRD §3.1), `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, `CLAUDE.md`, and `.claude/skills/specwave-design-system/SKILL.md` need no change, and keep the RESEARCH.md claim tags untouched. Verify: the docs-keeper reports "no change" or the edit for each, with the reason.
  - Docs-keeper: no change for README.md (the Crew line names no close paths and still mirrors TRD §3.1), docs/RESEARCH.md (no drawer claim, tags untouched), docs/LOGO.md, docs/CONFIG.md (no key), CLAUDE.md (no close paths), and the specwave-* skills (the design-system skill only says the detail is a `dialog` drawer).
- [x] 4.4 Keep roadmap row 65 `agent-detail-dismiss` in `openspec/ROADMAP.md`, added at planning, in step with what ships (capability, covers, owner, depends on). Verify: `rg -n "agent-detail-dismiss" openspec/ROADMAP.md` matches one row, and its text matches the final behaviour.
  - Docs-keeper: row 62 matched; one phrase added for the run sub-card toggle. `rg -c "agent-detail-dismiss" openspec/ROADMAP.md`: 1.
- [x] 4.5 Run the docs-keeper sweep. Verify: its report lists no stale "close button and Escape" list that omits the outside click across `docs/`, `README.md`, `CLAUDE.md`, and `.claude/skills/specwave-*`, apart from the history in earlier ADR rows.
  - Docs-keeper sweep: `rg -n -i "chosen again|close button and Escape|close button, Escape" docs README.md CLAUDE.md .claude/skills` returns only the three amended ARCHITECTURE lines (1252, 1269, 1513); the 1513 hit is labelled history.
- [x] 4.6 Verify the logo is untouched. Verify: `git diff --stat main -- assets/logo docs/LOGO.md` is empty.
  - `git diff --stat main -- assets/logo docs/LOGO.md`: empty (orchestrator recheck, 0 lines).
- [x] 4.7 Update the docs for the empty-area rule (design D1):
  - `docs/TRD.md` FR-35: the outside-click exceptions become "only an empty area closes it; any action keeps it open";
  - `docs/ARCHITECTURE.md` §12 "Detail drawer": the ignore list becomes the action list, and the `data-keeps-drawer` text is removed;
  - §16 ADR-080 (6): "only an empty area";
  - `openspec/ROADMAP.md` row 65 (row 62 until the rebase onto `main`, PR #104 review).

  Verify: `rg -n "data-keeps-drawer" docs openspec/ROADMAP.md` prints nothing, and FR-35 matches the delta requirement.
  - Docs-keeper (2026-12-11): TRD FR-35 now says only an empty-area pointer click closes the wide drawer and any action (a control, a list option, a message row) keeps it open; ARCHITECTURE §12 lists the action selectors and the switcher behaviour and drops the marker; §16 ADR-080 (6) is reworded (still one row); ROADMAP row 62 follows. `rg -n "data-keeps-drawer" docs openspec/ROADMAP.md`: no output. Orchestrator recheck: same, and `git diff --stat main -- assets/logo docs/LOGO.md` is empty.
- [x] 4.8 Update the docs for the removed toggle (design D7, D9, user decision 2026-12-14):
  - `docs/TRD.md` FR-35: drop the open-card click from the close list ("single click closes, double click does not"); the open card keeps the drawer open;
  - `docs/ARCHITECTURE.md` §4 `AgentDetail.tsx` file note: drop "open card clicked again";
  - §12 "Detail drawer": "The open card chosen again keeps it open" again, in place of the D9 click rule; the action list names native controls, widget roles, and `data-sw-action` (the message rows), and no longer "any `tabindex` element that is not a heading";
  - §16 ADR-080: (2) is back to its accepted text, not rewritten; the note that row 59 D5's "no toggle" is superseded is removed (only "no click-outside close" stays superseded);
  - `openspec/ROADMAP.md` row 65: drop the open-card click and "ADR-080 (2) changed by user decision"; the open card keeps the drawer open.

  Verify: `rg -n "tabindex" docs/ARCHITECTURE.md docs/TRD.md openspec/ROADMAP.md` shows no rule that counts a `tabindex` element as an action; `rg -n -i "open card|chosen again|double.click" docs openspec/ROADMAP.md` shows no rule in which a click on the open card closes the drawer, apart from history in earlier ADR rows; FR-35 matches the delta requirement; `git diff --stat main -- assets/logo docs/LOGO.md` is empty.
  - Docs-keeper (2026-12-19): TRD FR-35 now says the open card chosen again (a click, a double-click, Enter, or Space) keeps the drawer open; ARCHITECTURE §4 `AgentDetail.tsx` note drops "open card clicked again"; §12 "Detail drawer" restores "The open card chosen again keeps it open" and lists actions as native controls, widget roles, and `[data-sw-action]` (message rows), a `tabindex`-only element (region heading, approval card, connection indicator) closing it like an empty area; §16 ADR-080 (2) back to its accepted text, (6) without `tabindex` or open-card close, row 59 D5's "no toggle" stands; ROADMAP row 65 follows. README, CLAUDE.md, and the specwave-* skills need no change. Orchestrator recheck: `rg -n -i "open card|chosen again|double.click" docs openspec/ROADMAP.md` hits only FR-35, ARCHITECTURE 1269 and 1514, ROADMAP 135, all keep-open; `rg tabindex` hits only ARCHITECTURE §12 and ROADMAP 135, both "not an action"; logo diff empty; `openspec validate --strict` valid.
## 5. Review

- [x] 5.1 Stage 5 gate for the moderate level by `specwave-qa-engineer`: acceptance and test evidence against every scenario of the delta spec. Verify: it returns `ship`. Each loop round is recorded below as one line naming what was rerun (only the affected unit files and e2e titles).
  - **Reopened 2026-12-14 (PR #104 review, point 4).** `openspec/config.yaml` requires the stage 5 `specwave-qa-engineer` gate on the final snapshot for a moderate change, and the orchestrator check recorded below does not count as that gate. Run the gate after tasks 2.10, 2.11, 3.6, and 4.8 land on the branch rebased onto `main`, and record its verdict here before ticking.
  - Finding carried in from stage 4 (2026-12-11), before the gate: Enter on a card scrolls the page vertically when the canvas is only partly in the window. Fixed by tasks 2.8 and 3.4 (design D11).
  - Stage 5 gate, round 0 (`specwave-qa-engineer`, 2026-12-11): **do-not-ship**. All 29 delta scenarios met (units rerun: 15 files 374 passed; `pnpm --dir web test` 1763 passed, 1 skipped; lint ok; validate ok; no dependency or server diff; e2e reused from green-3.4, binary `1747f265…` unchanged).
    - F1 (major, blocking): when the canvas frame's top is above the window (1280x720, page scrolled to the bottom), opening the drawer by pointer or Enter scrolls the page up by about 390 px (`scrollY` 841 to 457). The cause is the focusing steps of the non-modal `show()` in `AgentDetail.tsx`, which focus the close button before focus is returned with `preventScroll`. The 1280x800 e2e window cannot reach this position, so green-3.4 stayed green.
    - F2 (low, docs): design D1 says `target.closest(...)`; the code uses `e.composedPath()`.
    - F3 (low, optional): the dialog's own focus ring is clipped on its right side by `overflow-x: clip` after a keyboard open.
    - F4 (needs a user decision): closing after a pan clamps the canvas scroll back (`scrollLeft` 400 to 0), because the open drawer's spacer adds scroll range that disappears on close.
    - Probes: `/private/tmp/claude-501/s/396469063116/scratchpad/gate-probe/`.
  - User decision (2026-12-11), after the orchestrator confirmed F1 in Chrome on the demo: the change is done when the delta spec passes and the live check passes. F1 is not fixed here; it is recorded as a known limitation (proposal Out of scope, design "Known limitations"), and the documents that over-claimed it are narrowed to the positions the spec names. F2 is fixed in design D1. F3 stays as a known limitation. F4 is accepted as intended behaviour.
  - User decision (2026-12-11), after round 1 was launched: only an empty-area click closes the drawer, and a click on any action keeps it open (design D1). Round 1's verdict is void for that reason. Gate round 3 (2026-12-11): do-not-ship on copy only; all 30 scenarios still met, round B's e2e evidence holds on the same binary. Fixed: the design "Listener lifetime" diagram label (it listed the old exception set), the two superseded tags on tasks 4.1 and 4.2, the D5 sub-bullet placement, the proposal focus clause, and the role summary of task 1.2. Two spec sentences were also updated at the user's request: `tabindex` elements count as actions, and the horizontal scroll clamp (F4) is stated in "never hides the focused card".
  - Round 1 (do-not-ship) still flagged two doc over-claims, now fixed: the design D11 heading, and the NFR-09 clause in the proposal.
  - Gate round 2 (2026-12-11): do-not-ship on copy only. All 30 delta scenarios met; unit 23 files 472 passed; e2e `53 passed (4.3m)` and regression 36/36 reused on binary `e2548444…`. Findings: F-A, `design.md` still described the old rule in several places (fixed: Goals, decisions list, D5, D7, D8, user flow and diagram, closing note); F-B, two focus targets (the approval card, the connection indicator) count as actions (recorded in design "Known limitations"); F-C, a leftover sentence in the proposal (fixed); F-D, tasks 2.4 and 2.5 tagged as superseded. New tasks 2.9, 3.5, and 4.7; the gate runs again once they land.
  - **Final gate replaced by a lightweight check, by user decision (2026-12-11).** The user chose to replace the fourth agent gate round with an orchestrator check to save usage (each round cost about 180 to 300 thousand tokens; the user's usage was at 81%). The project rule says a token saving is never a reason to skip a gate, so this is recorded as the user's decision, not as a gate verdict. Reason it is acceptable: gate rounds 2 and 3 found copy only and met all 30 scenarios; since round 3 only two spec sentences and one scenario ("Elements that take focus count as actions", plus the F4 clamp note) and notes changed; no code, no test run, and no browser evidence changed.
  - Orchestrator check (2026-12-11): `dist/specwave` sha256 `e2548444…` unchanged; no file under `web/src` is newer than it (the only newer files are `web/e2e/playwright.crew-wires-drawer.config.ts` and `web/e2e/specs/crew-wires-drawer.spec.ts`, the round B edits, which that run covered: `30 passed (2.7m)`); config has 3 projects; `openspec validate agent-detail-dismiss --strict` valid; `pnpm --dir web lint` ok; dependency and server diff 0 lines; logo diff 0 lines; the old-rule sweep (`rg` for "message-stream click closes", "anywhere except", the old diagram label, `data-keeps-drawer`, "scrolls nothing", "no longer moves the page") hits only history, superseded task tags, and rejected-option lists; unticked tasks are only 5.1 (this one) and 5.3.
  - Not re-verified this round: the full browser suite on other specs' 400 px and dark projects. CI's `browser checks` will run them (known risk, see the PR body).
  - Gate round 0 on the final snapshot (`specwave-qa-engineer`, 2026-12-19; working tree on `f88af3b`, binary `855bc962…`): **do-not-ship** on two docs findings. All 33 delta scenarios met (unit and e2e mapped), all five maintainer points met in code, tests, and the e2e split, CI open (fork run `action_required`). Rerun: 14 files 382 passed, 16 files 419 passed, drawer/AgentDetail/MessageStream/RunCard 3x 131 each; lint and `tsc` ok through `corepack pnpm@10.33.4`; validate ok; dependency and server diff 0 lines; 11 mutations on a copy all caught. Browser evidence reused from 3.6. Findings: (1) ADR-080 (2) lost its accepted parenthetical; (2) ARCHITECTURE §12 "the change switcher and its options" (tabindex leftover); (3) the 3.6 binary attribution; (4) FR-82 missing from the proposal Covers, row 65 missing the 2026-12-14 decision; (5) stale tasks lines 16, 51, 1.2; (6) CI, outside the gate (5.4); (7) spec "resolved approval's card"; (8) optional test header.
  - Loop (2026-12-19): docs-keeper fixed 1, 2, and row 65 of 4 (ADR-080 (2) now equals `origin/main` byte for byte); the orchestrator fixed 3, 5, 7, and the proposal part of 4. 8 not done (optional).
  - Gate round 1 (`specwave-qa-engineer`, 2026-12-19): **ship**. Reran only `openspec validate --strict` and the searches; `find web/src web/e2e -newer dist/specwave` 0 entries, so round 0's unit, mutation, and browser evidence is reused. Non-blocking, fixed after the verdict by the orchestrator: design D1 approval-card wording (pending card's article only), design D7 quote of ADR-080 (6) and the FR-35 phrase, the proposal's scroll-clamp mention and unit test file list.
- [x] 5.2 Confirm there is no dependency, server, or projection change. Verify: `git diff --stat main -- web/package.json web/pnpm-lock.yaml go.mod go.sum internal cmd testdata hooks bin .claude-plugin npm` is empty, and `openspec validate agent-detail-dismiss --strict` passes on the final state.
  - Orchestrator (2026-12-11): `git diff --stat main -- web/package.json web/pnpm-lock.yaml go.mod go.sum internal cmd testdata hooks bin .claude-plugin npm` prints 0 lines, and `git status --porcelain --untracked-files=all` on the same paths prints 0 lines. `openspec validate agent-detail-dismiss --strict`: "Change 'agent-detail-dismiss' is valid".
- [x] 5.3 Write the commit message (`agent-detail-dismiss-commit.txt`) and the PR body (`PR-<nn>-agent-detail-dismiss.md`) in the session scratchpad and show them raw. Verify:
  - the title is `feat(web): close the agent drawer on an outside click` or similar, at most 72 characters;
  - there are 3 to 6 bullets including the change name;
  - the PR body has exactly the five required sections;
  - nothing is committed, pushed, or posted until the user says so.
  - Drafts written 2026-12-11, nothing committed, pushed, or posted (user: "do not commit or open a PR until I check"): `/private/tmp/claude-501/s/396469063116/scratchpad/agent-detail-dismiss-commit.txt` (title `feat(web): close the agent drawer on an empty-area click`, 56 characters, 5 bullets, the change name in the first) and `/private/tmp/claude-501/s/396469063116/scratchpad/PR-agent-detail-dismiss.md` (the five required sections; two unchecked verification lines say what was not run and why).

- [x] 5.4 Update PR #104 for the review. Verify:
  - the PR body's Changes, Verification, and Risk sections drop "a single click on the open card closes it" and "Final agent gate round — not run", and name the removed toggle, the new scenarios, and the gate verdict;
  - draft replies to the two inline comments on `choose` (double click, unsent note) say the toggle is removed and name the tests that hold it, and the reply to the `isAction` comment names `data-sw-action` and the approval-card and indicator tests; the reply to the review also says that the CI run for the rebased head is `action_required` because the PR comes from a fork, so it waits for the maintainer's "Approve and run" (review point 1: "CI has not produced a result"). The task does not wait for CI: main branch protection requires `lint and test` and `browser checks` before the merge (`openspec/config.yaml`);
  - the drafts are written to the session scratchpad and shown raw; nothing is pushed, edited on GitHub, or posted until the user says so.

  - Drafts written 2026-12-19, nothing pushed, edited on GitHub, or posted: `/private/tmp/claude-501/-Volumes-RafiNovandi-SSD-Documents-GitHub-specwave/0f771c42-be5e-46a9-992e-ca1bf4f13779/scratchpad/PR-104-agent-detail-dismiss.md` (the five required sections; drops the toggle and the skipped-gate line, names the removed toggle, the new scenarios, both gate rounds, and the CI wait), `/private/tmp/claude-501/-Volumes-RafiNovandi-SSD-Documents-GitHub-specwave/0f771c42-be5e-46a9-992e-ca1bf4f13779/scratchpad/PR-104-review-replies.md` (a top-level reply with the "Approve and run" request, and the three inline replies naming the tests), and the commit message `/private/tmp/claude-501/-Volumes-RafiNovandi-SSD-Documents-GitHub-specwave/0f771c42-be5e-46a9-992e-ca1bf4f13779/scratchpad/agent-detail-dismiss-commit.txt` (title 66 characters, 4 bullets, the change name in the first).
## Workflow follow-up

- Archive the change after the stage 5 gate returns `ship` and the user has had the e2e report.
- After the merge, record here "PR #104 merged `<sha>`, CI green", as the archived changes do (`2026-12-10-support-openspec-2-3` task 7.4, `2026-12-10-crew-card-liveliness` task 7.3).
- Verify the archived result: `openspec/specs/crew-canvas/spec.md` carries "Detail drawer closes on a click outside" and "Detail drawer close button is an icon", and `openspec validate --specs --strict` passes.
