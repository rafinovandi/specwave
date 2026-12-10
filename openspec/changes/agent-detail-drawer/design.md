# Design

## Context

See `proposal.md` for the request. Today `CrewCanvasView` renders a `div.sw-crew` grid with two children: `Region id="crew"` (index 05) and `Region id="detail"` (index 06, an `aside`, 340 px wide, below 1100 px it stacks beneath the canvas). The detail region shows an `EmptyState` until a card is chosen, then `AgentDetail` (role `group`, `data-testid="agent-detail"`, focus moved in on Enter, Escape closes, the canvas returns focus to the card). The selection (`selected`) is local `useState` in `CrewCanvasView`, so it is browser memory only already.

Rows 55, 56 and 57 are merged (55 archived #88, 56 merged #96, 57 archived #89); row 58 is in progress and this branch sits one commit above it. This change builds on them:

- Row 55 `show-agent-models`: the drawer's Model row shows the exact model id. Its delta MODIFIES "Agent detail panel" too, and it is archived, so the delta here is rebased onto its archived text (task 2.1).
- Row 56 `crew-card-liveliness`: run sub-cards are `treeitem`s whose Enter opens the run's detail. The drawer shows that run's agent, and the head's member list; nothing in the drawer changes for it.
- Row 57 `crew-canvas-zoom`: the canvas is a scroll viewport (`.sw-crew__scroll`) with a transformed stage, `max-height: 75vh`, a toolbar, and a reveal-on-focus rule (D6 there). The drawer builds on the viewport, and revisits the cap (D4).
- Row 58 `crew-command-wires` (in progress): a command band at the top of the crew region, above the viewport. The drawer must not cover it (D2).

The export page renders the same `App` (`web/src/export.tsx` imports `App`, `crew.css`, and `shell.css`), so replay, the demo, and the export all get the drawer without separate work.

## Goals / Non-Goals

**Goals:**

- The canvas spans the full crew-region width until a card is chosen, and is taller by default.
- A keyboard user keeps every guarantee of today's panel: focus in on open, Escape out, focus back on the card, nothing hidden (WCAG 2.4.3, 2.4.11).
- No new dependency, no inline style, no layout reflow when the drawer opens.

**Non-Goals:**

- A resizable, docked, or pinned drawer; a URL deep link to a card; a second drawer for another content type.
- Changing what the detail shows (rows 55 and 56 own that) or how cards zoom (57).
- Any server, projection, event, or config change.

## Decisions

All of D1 to D10 are proposed defaults. The user accepts them unless they object; they are listed in the final report for confirmation.

### D1. A right-side, non-modal drawer overlaying the canvas (ADR-080)

- **Behaviour.** The drawer overlays the right edge of the canvas. The canvas stays live: arrow keys, zoom, and pan work, and choosing another card swaps the drawer's content (same drawer, no remount flash).
- **Width.** `min(420px, 80%)` of the canvas frame, set in `crew.css` as a custom property `--sw-drawer-width` on `.sw-crew__frame`. It is not a design token: `tokens.json` holds colour, space, radius, shadow, and font, and the shell's other layout sizes (272 px switcher, 340 px detail) are plain values in `shell.css`. Not resizable: a drag handle would need a non-drag alternative (WCAG 2.5.7) and a stored width, for little gain.
- **Surface.** `--surface` fill, `--border` left edge, `--shadow-pop`, `--radius-xl` on the inner corners.
- *Rejected:*
  - *Modal dialog on every width.* It would block the canvas the user wants to keep reading while an agent works, and a hand-off animation behind a scrim would be hidden.
  - *Docked column that collapses* (today's layout with a toggle). It still takes the width when open, and the request was for a bigger canvas.
  - *A drawer fixed to the window's right edge.* It would cover the sticky header's language and theme controls, and it needs the header height measured at runtime. An overlay inside the canvas frame needs neither.

### D2. Anchored to the canvas frame, not the whole region

A new wrapper `div.sw-crew__frame` (`position: relative`) holds the zoom viewport of row 57, and the drawer is a child of it, positioned `position: absolute; inset-block: 0; inset-inline-end: 0`. So the drawer is exactly as tall as the viewport and starts below the region heading, the command band (row 58), and the zoom toolbar (row 57), which therefore stay visible and reachable. The drawer scrolls inside itself (`overflow-y: auto`) when its content is taller than the frame. The frame's 24 rem minimum height (D4) is enough for the head, the rows, and the start of the note composer.

*Rejected:* positioning the drawer on `.sw-crew`. It would cover the toolbar, and a focused toolbar button hidden under the drawer breaks WCAG 2.4.11.

### D3. Semantics: a native `dialog`, named by the agent, in two modes

- **Element.** `AgentDetail` renders a `<dialog>` (implicit role `dialog`, `aria-labelledby` the agent's name heading). `data-testid="agent-detail"` and `data-agent` stay, so most existing specs keep their locators. It is not a `complementary` landmark: it opens on demand and takes focus, which is a dialog's job, and it is gone from the landmark list when closed.
- **Wide (above 560 px): `show()`.** Non-modal. The rest of the page is not inert and Tab order is canvas, then drawer (it follows the crew region in the DOM), then the stream. Native `cancel` is not fired for a non-modal dialog, so the existing Escape handlers (drawer and tree) stay.
- **Narrow (560 px or less): `showModal()`.** The browser makes the rest of the page inert, traps Tab, puts the dialog in the top layer, and fires `cancel` on Escape, which the component turns into the same close. CSS makes it a full-viewport sheet below `560px` (`dialog:modal`).
- **Crossing the breakpoint while open.** A `matchMedia('(max-width: 560px)')` listener closes and reopens the dialog in the other mode, keeping the selection and focus inside it.
- **Heading and name.** The heading stays `h3` in the drawer. The visible eyebrow above it is `detail.title` ("Agent details"), so the dialog still reads as agent details. `aria-modal` is left to the browser.
- *Rejected:*
  - *`div role="dialog"` with hand-written focus trap and `inert` toggling.* More code, and the same behaviour as `showModal()` without the top layer. The cost of `dialog` is happy-dom coverage (D11), and the fallback is a thin test shim, not a runtime branch.
  - *`complementary` aside that is shown and hidden.* A landmark that appears and disappears confuses landmark navigation, and it does not announce "dialog" when focus lands in it.
  - *`popover`.* Its light-dismiss closes on any outside click, which would close the drawer when the user clicks a card to change agents.

### D4. A bigger canvas: width, minimum height, and the 85% cap

- **Width.** The `.sw-crew` two-column grid and the 1100 px breakpoint rule go. The crew region is one block, so the canvas gains the 340 px column and the 16 px gap (about 356 px, roughly 50% more at 1280 px).
- **Minimum height.** The zoom viewport gets `min-height: 24rem` when the crew holds agents (the empty state keeps its own height). A two-agent crew is no longer a thin strip, and the drawer always has room for its head.
- **Cap.** Row 57's `max-height: 75vh` becomes `85vh`, and `100dvh` units are used so a mobile toolbar does not break it. With the width back, a given crew needs less height, so the 75% cap would rarely bind; 85% is for large crews, which now scroll less inside the canvas. Fit (row 57, D5) reads the viewport's maximum height from the same value, so it follows without code.
- **Padding.** The viewport padding goes from `--space-6` to `--space-8` (and `--space-4` stays at 560 px and below).
- *Rejected:* widening `.sw-shell`'s 1440 px maximum. That changes every region, and is a separate decision for the user.

### D5. Opening, closing, and dismissal

- **Open:** click, Enter, or Space on an agent card (workflow run cards keep their toggle meaning). Opening sets `selected`. A keyboard open focuses the dialog (as `focusPanel` does today); a click leaves focus on the card.
- **Choose the same card again:** the drawer stays open (no toggle). A toggle would make Enter, which a keyboard user presses to move into the drawer, close it instead. Closing is explicit: the close button or Escape.
- **Close:** the close button; Escape inside the drawer (the existing handler); Escape on a card (the existing tree handler); on a modal sheet, the `cancel` event. Clicking empty canvas or the drawer's outside does not close it, because a drag on the canvas pans (row 57) and a click on empty canvas is often a missed card.
- **Focus return:** to the card that opened it, with `preventScroll: true` followed by row 57's reveal. If that card is gone, the existing effect drops `selected` and focus goes to the tree's tab stop, never to `body`.
- **Unmount, not hide:** a closed drawer is removed from the DOM, so it is not in the accessibility tree or the tab order, and no hidden copy of agent text stays on the page.

### D6. The drawer must not hide the focused card (WCAG 2.4.11)

- **The problem.** An overlay covers the right 420 px of the viewport, and a crew narrower than the frame has no scroll range to bring a card out from under it.
- **Rule.** While the drawer is open, the viewport's scrollable range is extended at the inline end by the drawer's width, and row 57's reveal treats that width as an inset: a focused card is scrolled until it is whole and outside the drawer, or its top-left part when it is larger than the free area.
- **No reflow.** The extra range must not change the stage's layout width, so no row re-wraps and the zoom, which assumes a stable width, is unaffected. The mechanism is a trailing spacer inside the scroll content, sized from `--sw-drawer-width` and collapsed when closed, and the stage width is still read from the viewport's own width, not from the spacer. The spacer is `aria-hidden` and not focusable. The scroll position is left as it was when the drawer opens or closes.
- **Verification.** The tests assert, with the drawer open: the last card can be scrolled to a position left of the drawer edge; End and arrow moves bring the focused card outside the drawer's box; open and close leave `scrollLeft`, `scrollTop`, and every card's position unchanged (D11).
- *Rejected:* shrinking the canvas when the drawer opens (it re-wraps rows and breaks the "roomier" aim), and `scroll-padding` alone (row 57's reveal is a custom rectangle calculation, so native scroll padding would not apply to it).

### D7. Narrow screens: a full-width modal sheet

At 560 px or less (the shell's existing last breakpoint), the drawer is a modal `dialog` (D3) filling the viewport: `inset: 0`, `width: 100%`, `max-height: 100dvh`, content scrolls inside, the close button at the top with a 44 px minimum target. It is not a half-height bottom sheet: at 400 px the canvas is unreadable beside it, and a full sheet needs no obscuring rules. Between 561 and 860 px it is the non-modal 80%-capped overlay.

### D8. Motion

- The drawer enters with a 160 ms `transform: translateX(100%)` to `0` keyframe, easing from the existing motion values in `crew.css`, using `animation` longhands (like the other canvas motion) so the reduced-motion test sees explicit durations. Only `transform` is animated.
- The global `prefers-reduced-motion: reduce` rule already zeroes animations, and a test asserts the computed durations are zero. Closing never animates (the element is unmounted), which avoids an exit-animation lifecycle.
- Status keeps its word and icon (`StatusBadge`). Colours, spacing, radii, and shadows are tokens only; `pnpm --dir web lint` enforces no colour literal.

### D9. Strict CSP, strings, and region numbering

- **CSP.** No `style` attribute is added. The width is a stylesheet custom property, and any measured value (the spacer's size) is written with `style.setProperty` from code, the way row 57 writes `--sw-zoom` (`style-src` allows CSSOM writes; `script-src 'self'`).
- **Strings.** `detail.empty` and `detail.hint` are deleted from both `en.json` and `id.json` (the lint fails on a one-locale key, so they go together) and from the `crew-strings` test; no key is added. The existing `detail.close` is the close button.
- **Region numbering.** The detail region is removed from the numbered sequence, and the message stream becomes `06` (`MessageStream.tsx`). The numbers are decorative and `aria-hidden`; the spec scenario only requires 01 to 06 with no gap. The regions list in tests becomes `['inbox','switcher','board','pipeline','crew','stream']`. `Region`'s `as="aside"` option has no user left and is removed with its comment.
- **EN/ID.** Nothing new to translate; the Indonesian drawer labels are the existing `detail.*` strings.

### D10. State, replay, demo, export

- Drawer state is `selected` in `CrewCanvasView`, in memory, never in the URL fragment (which carries the token) or storage. A reload starts closed. The `selected` value survives language and theme switches because the component stays mounted.
- Replay, `specwave demo`, and the export page render the same `CrewCanvasView`, so they get the drawer; `409` on decision, note, and pause in replay is unchanged, and the export keeps its notice. No separate export work, but the export is in the e2e matrix (D11).

### D11. Test strategy

- **Unit (vitest, happy-dom).** `AgentDetail.test.tsx` (dialog role and name, status word and icon, text nodes), `CrewCanvas.test.tsx` and `CrewCanvas.live.test.tsx` (open by click and Enter, same card again, another card, Escape and close button return focus, vanished agent, no empty state, spacer present only while open), `App.test.tsx`, `App.view.test.tsx`, and `keyboard.test.tsx` (six regions, stream is 06, Tab order), `crew-strings.test.ts` (removed keys). If happy-dom's `HTMLDialogElement` lacks `show` or `showModal`, a small test shim sets them; the component does not branch for it.
- **E2E (skipped: user decision 2026-12-10; the plan below is kept for a later run) (Playwright + axe, `web/e2e/specs/agent-detail-drawer.spec.ts`).** One `test()` per delta scenario the browser can show, titled "crew-canvas › <scenario>" and "dashboard-shell › <scenario>"; 1280 always and 400 too (the layout changes); light and dark; a reduced-motion run; axe with the drawer open on both; non-loopback requests blocked and logged. Not in e2e: nothing; every scenario is browser-visible.
- **Regression (existing specs that open or list the panel; run only those titles with `--grep`):**
  - `add-crew-canvas.spec.ts`: the panel locators (`agent-detail`, `detail-messages`, rows), the Enter and Escape scenario, and the line `getByRole('complementary', { name: detail.title })` that expects the empty state (rewritten to "no detail region").
  - `add-web-ui-shell.spec.ts`: `REGIONS` loses `detail`; the empty-session and numbering checks.
  - `add-change-board.spec.ts` (line 797 region order), `add-ui-i18n.spec.ts` (`REGIONS` and the open drawer in both languages).
  - `add-steer-composer-ui.spec.ts` and `add-worktree-labels.spec.ts`: both open the panel by clicking a card and then click or tab inside it. A click on a second card must not be blocked by the drawer: the specs close the drawer or scroll first if a card is under it.
  - `add-stage-pipeline-ui.spec.ts` (detail stays open while a notice is dismissed), `add-workflow-runs.spec.ts`, `add-demo-session.spec.ts`, `add-session-replay.spec.ts`, `add-html-export.spec.ts`, and `axe-gate.spec.ts` (grep for `agent-detail`, `detail`, `complementary`, and the stream's index; those that never open the panel are recorded as unaffected).
  - Row 57's and 58's own specs, once on `main`, for the toolbar and band staying reachable beside the open drawer.
- The `durations.json` shard plan gets the new spec's entry (`pnpm --dir web e2e:plan`), and `playwright.agent-detail-drawer.config.ts` and `agent-detail-drawer.setup.ts` follow the one-config-per-UI-change rule.

## Flows

The server, projection, and stream do not change. The flows below are browser-only; the only runtime flow altered is the open, close, and focus path of the detail view. The full app data flow is in ARCHITECTURE.md §6 and §12.

### HLD

The parts the change touches: only the browser's crew canvas and detail view are new or changed; the drawer overlays the canvas (D1, D2).

```mermaid
flowchart LR
  subgraph server["specwave server (unchanged)"]
    EV[("events.jsonl")] --> PRJ["projector"] --> HUB["SSE hub"]
  end
  HUB -->|"GET /v1/stream"| STORE["browser store (state)"]
  subgraph browser["Browser dashboard"]
    STORE --> CANVAS["Crew canvas (viewport, full width) - changed"]
    CANVAS -->|"choose card"| SEL["selected agent (memory) - changed"]
    SEL --> DRAWER["Agent detail drawer (dialog) - NEW"]
    DRAWER --> STEER["Note composer / pause (unchanged calls)"]
    DRAWER -->|"close, Escape"| CANVAS
  end
  STEER -->|"POST /v1/agents/id/notes, PUT pause"| HUB
```

### LLD

#### Open, swap, and close (focus handling)

What happens from choosing a card to the focus return; applies D5 and D6.

```mermaid
sequenceDiagram
  actor U as Viewer
  participant C as Card (treeitem)
  participant V as CrewCanvasView
  participant D as Drawer (dialog)
  participant S as Canvas viewport
  U->>C: Enter, Space, or click
  C->>V: open(key, viaKeyboard)
  V->>V: selected = key (memory)
  V->>D: render AgentDetail, show() or showModal()
  V->>S: extend scroll range by drawer width (no reflow)
  alt keyboard open
    V->>D: focus dialog (announced as dialog, agent name)
  else pointer open
    Note over C: focus stays on the card
  end
  U->>C: choose another card
  C->>V: open(other)
  V->>D: same dialog, new content
  U->>D: Escape or close button
  D->>V: onClose
  V->>D: unmount (not hidden)
  V->>S: remove extra range, keep scroll
  V->>C: focus(preventScroll), reveal
```

#### Drawer mode by viewport width

Which dialog mode the drawer uses and what a resize does; applies D3 and D7.

```mermaid
stateDiagram-v2
  [*] --> Closed
  Closed --> Wide: choose card, width above 560
  Closed --> Sheet: choose card, width 560 or less
  Wide --> Closed: close, Escape, agent gone
  Sheet --> Closed: close, Escape (cancel), agent gone
  Wide --> Sheet: window narrows, same agent
  Sheet --> Wide: window widens, same agent
  Wide: non-modal show(), overlay 420px max
  Sheet: modal showModal(), full width, page inert
```

#### Keeping the focused card clear of the drawer

The decision made when focus moves to a card while the drawer is open; applies D6.

```mermaid
flowchart TD
  A["Focus moves to card (keyboard)"] --> B{"Drawer open and wide?"}
  B -- no --> R["Reveal as in row 57 (whole card in view)"]
  B -- yes --> C["Free area = viewport minus drawer width at the inline end"]
  C --> D{"Card whole inside free area?"}
  D -- yes --> N["No scroll"]
  D -- no --> E["Scroll by smallest delta to put card in free area"]
  E --> F{"Card larger than free area?"}
  F -- yes --> G["Show its top-left part"]
  F -- no --> H["Card whole beside the drawer"]
```

### User flow

An engineer watching a crew looks into one agent, then goes back to the whole canvas; applies D1 and D5.

```mermaid
flowchart TD
  A["Engineer watches the full-width crew canvas"] --> B["Wants to know more about one agent"]
  B --> C["Clicks the card or presses Enter on it"]
  C --> D["Drawer slides in on the right: role, model, tasks, tokens, messages, note box"]
  D --> E{"Next step"}
  E -- "look at another agent" --> F["Chooses another card, drawer updates in place"]
  F --> E
  E -- "send a note or pause" --> G["Types in the note box, sends (steering stays off by default)"]
  G --> E
  E -- "done" --> H["Close button or Escape"]
  H --> I["Focus is back on the card, canvas is full width again"]
```

### System flow

The order of events in the browser for one open and close; no hook, route, or goroutine is added. The stream keeps updating the open drawer.

```mermaid
flowchart TD
  A["SSE event frame (GET /v1/stream)"] --> B["live store reduces event into state"]
  B --> C["CrewCanvasView re-renders: buildCrew(scoped state)"]
  C --> D{"selected card still in model?"}
  D -- no --> E["selected = null, drawer unmounts, focus to tab stop"]
  D -- yes --> F["AgentDetail re-renders with the new agent data"]
  G["Viewer chooses card"] --> H["selected = key"]
  H --> C
  I["Viewer closes drawer"] --> J["selected = null"]
  J --> C
```

### Data stores

What the change reads and writes: it adds no persistent data, and the drawer reads only the in-memory projection copy.

```mermaid
flowchart LR
  EVJ[("events.jsonl (server, read only through the projection)")] -->|"snapshot and SSE"| MEM["browser store: State (memory)"]
  MEM --> VIEW["CrewCanvasView"]
  SELMEM["selected key (component state, memory)"] --> VIEW
  VIEW --> DRW["Agent detail drawer"]
  LS[("localStorage: specwave.theme, specwave.lang only")] -.->|"unchanged, drawer state never stored"| VIEW
  URL["URL fragment: token and replay only"] -.->|"unchanged, no card in URL"| VIEW
  META[("meta.json, server.json, config.yaml, transcripts")] -.->|"not read or written"| VIEW
```

## Risks / Trade-offs

- [The 24 rem minimum and 85% cap make a small crew's canvas tall, so the page is longer above the stream] → One CSS value each; the empty state is exempt. Defaults for the user to confirm.
- [The overlay covers a quarter to half of the canvas while open, which a docked column did not] → The extra scroll range (D6) and the reveal inset keep every card reachable and visible; a user who wants a side-by-side view can still read the left part, and close is one key.
- [`dialog` support in happy-dom or an older browser] → The three supported browsers (Chromium, Firefox, Safari) ship `show()` and `showModal()`; the unit shim is test-only. A failing `show()` call is caught so the drawer still renders as a plain block (fail open: content stays visible, only the modal behaviour is lost).
- [The spacer for the extra scroll range could change the stage width and make rows re-wrap (D6)] → The stage width is read from the viewport's width as row 57 does, never the spacer's; a unit test asserts card positions are unchanged on open and close.
- [Rebase conflicts with rows 55 to 58 in `CrewCanvas.tsx`, `crew.css`, `AgentDetail.tsx`] → This change lands last; task 2.1 re-reads each sibling's merged or archived text and re-applies the delta against it (the "Agent detail panel" requirement is MODIFIED by rows 55 and here).
- [The Indonesian copy was written without a native review] → No new copy here; the removed keys only shrink the surface.
- [Existing e2e specs click second cards that the drawer may cover] → They are listed in D11 and updated in the same change; the drawer's own spec covers the scroll-clear rule.

## Migration Plan

No data or API migration. Ship in one change after rows 55 to 58 (55 to 57 merged, 58 in progress). Rollback is reverting the commit; nothing persistent depends on the drawer.

## Accepted defaults (2026-12-10, user applied without override)

The user said "apply all" after seeing the open decisions, so every default in D1 to D10 is accepted: right-side non-modal drawer of 420 px (capped at 80%), no resize, choosing the open card again keeps it open, a modal full-width sheet at 560 px or less, no region number for the drawer (stream renumbered 06), 24 rem minimum canvas height, 85% cap, 160 ms slide-in (none under reduced motion), memory-only state, and ADR-080.

Browser checks are skipped by user decision 2026-12-10 ("skip e2e yg paling berat dan skip CI"): the Playwright and axe specs of D11 are not written or run in this apply; unit tests and the build carry the verification.

## Open Questions

None that change the specs. The Mermaid diagrams were rendered with `npx -y @mermaid-js/mermaid-cli` (see task 1.1 for the run).
