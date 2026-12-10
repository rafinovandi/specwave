# Proposal

## Why

On 2026-12-10 the maintainer asked for a crew canvas that can be zoomed. A crew of ten or more cards, run sub-cards, and workflow run cards no longer fits the region at 100%: today the canvas only scrolls sideways and grows the page, so the viewer cannot see the whole tree at once or look closely at one branch. The other three canvas changes of the same request (`crew-card-liveliness`, `crew-command-wires`, `show-agent-models`) make the cards richer and therefore larger, so zoom, pan, and fit are needed now.

## What Changes

- The crew canvas becomes a zoomable viewport:
  - Zoom from 25% to 200% with Ctrl or Cmd plus the wheel and with a trackpad or touch pinch, anchored at the pointer. A plain wheel is never intercepted.
  - Pan by dragging the canvas, or by holding Space and dragging, and also with the native scrollbars and touch scrolling.
- A toolbar on the canvas: zoom out (−), the zoom level as a percentage (a button that resets to 100%), zoom in (+), and Fit. With focus inside the canvas, the keys `+` (or `=`), `-`, and `0` work too. Every control has an accessible name in English and Bahasa Indonesia, and a level change is announced.
- Fit scales the whole crew into the viewport, never above 100% and never below 25%, and centres it.
- When keyboard focus moves to a card, the canvas scrolls just enough to show that card whole. The zoom level stays as it is. Arrow keys, Home, End, Enter, Space, and Escape keep their tree meaning at every zoom level.
- The viewport stays where the user left it:
  - New, removed, or updated agents do not change the zoom or jump the scroll.
  - A language switch or a change switch keeps the zoom level.
  - Nothing zooms or fits by itself.
- Wires stay attached to card edges (solid or dashed as today), and the hand-off spark still starts and ends on the right cards at every zoom level.
- The zoom level is browser memory only. It is not written to storage, the URL, or the server, and a reload starts at 100%.
- Zoom and pan never animate (NFR-09). Cards keep their full content, including the status word and icon, at every level.
- The exported HTML page gets the same controls, because it renders the same canvas.
- A new TRD requirement, FR-39 "Zoom, pan, and fit the crew canvas" (P1).
- A new ADR-078 records the zoom model:
  - a CSS transform on the existing DOM stage, inside a native scroll viewport;
  - the layout is computed at 100% and never re-flows on zoom;
  - no graph or pan-zoom library.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `crew-canvas`: ADDED requirements, all for FR-39:
  - "Zoom the crew canvas";
  - "Zoom controls without a gesture";
  - "Pan the crew canvas";
  - "Fit the crew to the canvas";
  - "Focused card kept in view";
  - "Viewport stays stable while the crew changes";
  - "Wires and hand-offs follow the zoom";
  - "Cards keep their content at every zoom level";
  - "Zoom and pan without motion";
  - "Zoom level kept in memory only".

  The existing requirements are unchanged. Keyboard traversal, the detail panel, status as a word and an icon, text-only rendering, and reduced motion now hold at every zoom level, and the new requirements say so in their scenarios.

## Impact

- **Owner:** `specwave-frontend` (`web/`). `specwave-qa-engineer` writes the Playwright + axe spec, and `specwave-docs-keeper` handles the Documentation group.
- **Depends on:**
  - None unmerged. This change lands before `crew-card-liveliness` (ROADMAP row 56), which rebases onto it (order changed 2026-12-10). Both edit `web/src/components/CrewCanvas.tsx` and `crew.css`, so row 56 puts its run sub-cards and larger cards inside the zoomed stage.
  - Already archived: `add-crew-canvas` (16), `add-message-stream` (17, the hand-off spark), `add-workflow-runs` (40), `add-ui-i18n` (35), `add-html-export` (29), and `add-web-ui-shell` (05).
- **Followed by:** `crew-command-wires` (row 58). Its chain spark and card glow use the stage coordinate model this change sets (ADR-078). `show-agent-models` (row 55) is independent.
- **Covers:**
  - new FR-39 (P1);
  - FR-30, FR-31 (display), FR-35, and FR-43, which stay correct under zoom;
  - FR-82 (EN/ID strings), FR-84 (keyboard, WCAG 2.2 AA: 2.5.7 dragging alternative, 2.4.11 focus not obscured, 1.4.10 reflow, 2.5.8 target size), FR-85, NFR-09, and SEC-08/SEC-09 (CSP-safe styling, text-only rendering).
  - FR-39 is the next free crew-canvas id after FR-38, which is left to `crew-card-liveliness` if it needs one. The docs-keeper confirms the id against the sibling changes before archive.
- **Not SEC.** The change touches no hook endpoint, auth, approval, steering, pause, redaction, export content, launcher, or signing.
  - The export page shows the new controls only because it reuses `App`.
  - Styles are set through the CSSOM (`element.style`), as `ContextMeter` already does. That is not an inline style attribute, so neither the served CSP nor the export page's hash-only `style-src` changes.
  - Nothing new is stored. In particular the token stays memory-only (ADR-052).
- **New endpoint, config key, event kind, or CLI command:** none. No projection change, so no reducer-parity or golden-file change.
- **Dependencies:** none added. "No UI or graph library beyond Preact" (`openspec/config.yaml` context) is kept, so pan-zoom libraries such as panzoom or d3-zoom are rejected in ADR-078.
- **Affected paths (ARCHITECTURE §4):**
  - `web/src/components/CrewCanvas.tsx` (viewport, sizer, stage transform, wire measurement in stage coordinates, focus into view);
  - new `web/src/components/crew-zoom.ts` (pure zoom and scroll math) and its test;
  - new `web/src/components/CanvasZoomBar.tsx` (the toolbar) and its test;
  - `web/src/components/crew.css`;
  - `web/src/state/wireGeometry.ts` (the card's own entry transform is scaled before it is taken out);
  - `web/src/state/view.ts` (the in-memory zoom level);
  - `web/src/components/icons.tsx` (zoom in, zoom out, and fit icons);
  - `web/src/i18n/en.json` and `id.json` (`crew.zoom.*` keys);
  - existing tests in `web/src/components/CrewCanvas*.test.tsx`, `HandoffSpark.test.tsx`, `crew-strings.test.ts`, and `web/src/motion.test.tsx`;
  - new `web/e2e/playwright.crew-canvas-zoom.config.ts`, `web/e2e/crew-canvas-zoom.setup.ts`, and `web/e2e/specs/crew-canvas-zoom.spec.ts`;
  - `web/e2e/durations.json`.
- **Documents:**
  - `docs/TRD.md`:
    - §5: new FR-39 row;
    - §3.1: the Crew row gains "zoom, pan, and fit";
    - §4 user flows: checked for a crew-canvas flow that mentions scrolling.
  - `docs/ARCHITECTURE.md`:
    - §12: the crew canvas "Layout" bullet gains the viewport, transform, and stage-coordinate wire rule, and the HandoffSpark geometry note;
    - §4: the new files;
    - §16: new ADR-078.
  - `README.md`: the "Crew" feature bullet, which mirrors TRD §3.1.
  - `CLAUDE.md`: the dashboard summary in "Current state" (crew canvas with zoom, pan, and fit).
  - `.claude/skills/specwave-design-system/SKILL.md`: the crew canvas paragraph (toolbar, keys, `crew.zoom.*` strings) and the Accessibility section (non-drag alternative, no animated zoom).
  - `docs/RESEARCH.md`, `docs/LOGO.md`, and the other `.claude/skills/specwave-*` files: none expected. The docs-keeper verifies that.
  - `site/index.html`: not changed. The prototype demo has no zoom, and this change adds no token.
- **ROADMAP:** row 57 is added by the orchestrator, not by this change.

### Out of scope

- Running animations on cards, header counts, the card footer with the last message, files touched, task progress, and run sub-cards. These belong to `crew-card-liveliness` (row 56).
- The hand-off light along the parent chain, card floor glow, briefs and reports as sparks, the prompt illustration panel, and message replay. These belong to `crew-command-wires` (row 58), which builds on the coordinate model set here.
- Model labels on cards. That is `show-agent-models` (row 55).
- These are not planned in any change:
  - a minimap;
  - moving cards by hand or a free layout;
  - zooming other regions (stage pipeline, message stream, change board);
  - zoom kept across reloads;
  - a "fit automatically" mode that follows the crew as it grows.
