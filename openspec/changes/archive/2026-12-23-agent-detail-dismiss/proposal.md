# Proposal

## Why

On 2026-12-10 the maintainer asked for three changes to the agent detail drawer, and reported one bug in it, that `agent-detail-drawer` (row 59, ADR-080) added. Today the drawer closes only with its close button, Escape inside the drawer, Escape on a card, or the sheet's native `cancel`. A click outside it does nothing, though that is how most overlays are dismissed, and clicking the card that opened it again does nothing either. (That second point was later dropped: the PR #104 review showed that closing on a click of the open card lost an unsent note and remounted the drawer on a double-click, so the open card keeps the drawer open as before; see What Changes.) Its close button is also a full text button ("Close agent details" / "Tutup detail agen") that shares the header row with the agent's name and status badge, where it takes room and reads as content.

The bug: opening the drawer makes the whole page jump sideways and slide back. Measured in Chrome at 1484 px wide, the document's `scrollX` jumps from 0 to 361 px on the first frame and returns to 0 over about 170 ms. The drawer's slide-in starts beyond the page's right edge, and `dialog.show()` focuses its close button, so the browser scrolls the document to reveal it. This breaks the existing requirement that opening does not change the layout or scroll position. It was not caught because row 59's browser checks were skipped by user decision.

## What Changes

- **A click on an empty area closes it** (wide, non-modal drawer only). A pointer click on an empty part of the page outside the drawer (the canvas background, a region's background, a heading, plain text) closes it. A click on any **action** never closes it: a button, a link, a form field, a list option such as a change in the switcher, a message row, or any other interactive element, including the zoom, language, and theme controls. That action runs and the drawer stays (user decision 2026-12-11). An element that only takes focus without being a control (a region heading, an approval card's body, the connection status indicator) is an empty area, not an action (PR #104 review, user decision 2026-12-14). Also:
  - A **card**: another card still moves the drawer to that agent, and a click on the open card keeps it open (both unchanged; see below).
  - Choosing another **change** keeps the drawer open unless its agent leaves the canvas; then it closes by the existing "Chosen agent disappears" rule.
  - The click that **ends a pan**, a Space+drag, or a **text selection** (for example in the message stream) never closes it.
  - With **text in the note box** (or the Resend box), the drawer stays open, so a draft is never lost. This matches the existing rule that Escape with a draft only leaves the box.
  - A click produced by the **keyboard** (Enter or Space on a control outside the drawer) does not close it.
- **An empty-area click only closes.** Specwave moves no focus for it. Focus is moved only when it would be lost (it was inside the drawer, or fell to the page body): then it returns to the card that opened the drawer, without scrolling the canvas.
- **Clicking the open card again keeps it open** (unchanged, ADR-080 (2)). A single click, a double-click, Enter, or Space on the open card never closes the drawer or shows it again, so a note in progress is never lost and the slide-in never replays. Enter or Space still moves focus into it; keyboard users close it with Escape. A pointer toggle (one click on the open card closes it) was planned and built first, then removed after the PR #104 review found that it dropped an unsent note and that a double-click closed and remounted the drawer (user decision 2026-12-14).
- **The close button becomes an icon.** It becomes an "X" icon button in the drawer's top-right corner, on the row with the "Agent details" eyebrow. Its accessible name is still `detail.close` in both languages. It scrolls with the drawer content. Its target is at least 32 px on the wide drawer and stays 44 px on the narrow sheet.
- **Fix: opening does not scroll the page sideways, and Enter does not scroll it when the canvas's bottom is below the window.** The drawer's frame clips it horizontally while it slides in, so the page never gains a horizontal scroll range. Moving focus into it by keyboard (Enter) no longer scrolls the page vertically when the canvas's bottom is below the window. Both hold in the positions the delta scenario "Opening does not scroll the page" names: the canvas fully in view, or with its bottom below the window. Known limitation, see Out of scope: with the canvas's top above the window, opening still scrolls the page up. The slide-in itself (160 ms, none under reduced motion) is unchanged.
- **The narrow sheet is unchanged** (560 px and less). It fills the window and makes the page inert, so it has no outside to click.
- **Unchanged:** the existing close paths (button, Escape in the drawer or on a card, `cancel`) and their focus rules. No strings are added or removed. No server, API, event kind, projection, config key, CLI command, or dependency changes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `crew-canvas`:
  - ADDED "Detail drawer closes on a click outside": a pointer click outside the wide drawer closes it, with the exceptions above, and focus moves only when it would be lost, to the opening card without scrolling.
  - ADDED "Detail drawer close button is an icon": the close control is an icon-only button in the drawer's top-right corner, named by `detail.close`.
  - MODIFIED "Agent detail panel": its scenario "The open card chosen again" now names the pointer click, which keeps the drawer open with focus on the card. New scenarios cover the keyboard choice (stays open, focus moves in), a double-click on a closed card (opens and stays open), a double-click on the open card (stays open, never removed and shown again), and an unsent note kept on a click of the open card.
  - MODIFIED "Detail drawer never hides the focused card": adds the scenario "Opening does not scroll the page" (the jump fix), so a browser check holds the page's scroll still during the slide-in, and states that a horizontal scroll made while the drawer was open is clamped back when it closes (see Out of scope).
  - The existing "Detail drawer closes and returns focus", "Detail drawer on a narrow screen", and "Detail drawer is a named dialog" stay as they are: their close paths, focus rules, and "visible close button" still hold, so they get no MODIFIED block.

## Impact

- **Roadmap:** adds row 65 `agent-detail-dismiss` under "Post-v0.1 fixes" in `openspec/ROADMAP.md`, after row 62 (rows 63 and 64 are reserved by changes in flight; renumbered from 62 at the rebase onto `main`, review of PR #104). Row 60 is held by `add-docs-site`.
- **Owner:** `specwave-frontend`. Helpers: `specwave-qa-engineer` (the stage 4 Playwright + axe check), `specwave-docs-keeper` (the Documentation group). **Not SEC.** It does not touch the hook endpoint, auth, approvals, steering or pause calls, redaction, export content, or launchers. The note composer only gains a reader of its draft state; its requests are unchanged.
- **Depends on:** 59 `agent-detail-drawer` (archived, #100), 57 `crew-canvas-zoom` (archived, #89; the pan click swallow), 58 `crew-command-wires` (archived, #99). Built on the archived `add-steer-composer-ui` and `add-ui-i18n`.
- **Siblings in flight (PR #104 review heads-up):** rows 63 `follow-active-session` and 64 `steady-agent-cards` are reserved by changes in flight. Row 64 also edits `AgentCard.tsx`, `RunCard.tsx`, `AgentDetail.tsx`, and `crew.css` (the activity line leaves the cards, the drawer gains an activity row and token totals, and the running animation changes). Whichever lands second rebases onto the other. With the toggle removed (design D9), `AgentCard.tsx` and `RunCard.tsx` equal `main` again, so the overlap left is `AgentDetail.tsx` (the top row and icon close button) and `crew.css` (the top row, the icon button, and `overflow-x: clip` on the frame), which the maintainer expects to carry over cleanly.
- **Covers (TRD):** FR-35 (amended: the close list), FR-82 (the close button's name in both languages), FR-84 (keyboard and focus; WCAG 2.5.8 target size, 4.1.2 name; the page no longer jumps when the drawer opens, in the positions the delta scenario names), FR-85, NFR-09 (nothing new animates, and the unintended page movement is removed in the positions the delta scenario names). No new FR id.
- **Affected paths (ARCHITECTURE §4):**
  - `web/src/components/CrewCanvas.tsx` (outside-click listener, `close()` without reveal; the open-card toggle is removed again)
  - `web/src/components/AgentCard.tsx` and `RunCard.tsx` (back to `onOpen(key)` as on `main`, once the toggle is removed)
  - `web/src/components/MessageStream.tsx` (`data-sw-action` on each message row, so it stays an action once `tabindex` no longer counts as one)
  - `web/src/components/AgentDetail.tsx` (top row, icon button)
  - `web/src/components/icons.tsx` (`CloseIcon`)
  - `web/src/components/crew.css` (top row, icon button, and `overflow-x: clip` on `.sw-crew__frame`)
  - unit tests `AgentDetail.test.tsx`, `CrewCanvas.drawer.test.tsx`, `MessageStream.test.tsx`, and `RunCard.test.tsx`
  - the e2e checks in their own files (PR #104 review heads-up): `web/e2e/specs/agent-detail-dismiss.spec.ts`, `web/e2e/playwright.agent-detail-dismiss.config.ts`, and `web/e2e/agent-detail-dismiss.setup.ts`; `web/e2e/specs/crew-wires-drawer.spec.ts`, its config, and its setup go back to `main`; `web/e2e/durations.json` follows `pnpm --dir web e2e:plan`

  Nothing under `internal/`, no `testdata/sessions` change, and no i18n key change.
- **Documents:**
  - `docs/TRD.md` FR-35 (the close list).
  - `docs/ARCHITECTURE.md` §12: the "Detail drawer" bullet (including that the frame clips the drawer horizontally) and the `AgentDetail.tsx` file note ("close button, Escape, `cancel`"). §16: ADR-080 amended with points (6) and (7).
  - `README.md`, `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, `CLAUDE.md`, and `.claude/skills/specwave-design-system/SKILL.md`: none expected. None names the close list or the close button; the docs-keeper verifies.
- **ADR:** ADR-080 is amended, not replaced.
  - **(2) still holds:** "the open card chosen again keeps the drawer open". The change first reversed it with a pointer toggle (user request 2026-12-10); the PR #104 review showed that reversal lost an unsent note and remounted the drawer on a double-click, so the toggle is removed and (2) is left as accepted (user decision 2026-12-14).
  - **(6) is new:** an outside click closes the drawer, with the exceptions and the draft guard.
  - **(7) is new:** the icon close button.
  - **(1) still holds:** the drawer is non-modal and the canvas stays usable. Zoom and pan never close it, and the arrow, Home, and End keys never close it.
  - **User decisions of 2026-12-10/11** (explore and update): "only an empty area closes it; a click on any action keeps it open" (2026-12-11, replacing the earlier "anywhere, except display controls"), "scrolls with the content", the draft guard, "opening card, no scroll", keyboard clicks ignored ("the keyboard closes with Escape"), "an outside click only closes, nothing else", and a text selection behaves as before (no close). The 2026-12-10 decision "the open card toggles on click" is withdrawn by the user decision of 2026-12-14 (PR #104 review): the open card keeps the drawer open. Also on 2026-12-14: an action is a native control, a widget role, or `data-sw-action`, never an element only because it has a `tabindex`.
- **Out of scope:**
  - a click-outside on the narrow sheet (it has no outside);
  - toggling the drawer from the open card, by pointer or keyboard (a click, a double-click, Enter, or Space on it keeps it open; the pointer toggle was removed after the PR #104 review);
  - a sticky close button;
  - closing on a scroll or wheel;
  - the site prototype `site/index.html`;
  - documentation site pages (row 60 `add-docs-site`);
  - **known limitation, left for a follow-up change (user decision 2026-12-11):** when the page is scrolled so the canvas frame's top is above the window, opening the drawer by pointer or Enter still scrolls the page up (measured in Chrome: `scrollY` 1020 to 512). The cause is the focusing steps of the non-modal `show()` (design "Known limitations"). It predates this change and no delta scenario covers it;
  - the canvas pan range shrinking back when the drawer closes (the open drawer's spacer adds scroll range): accepted as intended behaviour (user decision 2026-12-11).
- **Settled constraints:** none contradicted. ADR-080 (2) is kept (above). No endpoint, config key, event kind, or CLI command is added.
