# Design

## Context

See `proposal.md` for the request.

**Close paths today.** After `agent-detail-drawer` (row 59, ADR-080), `CrewCanvasView` (`web/src/components/CrewCanvas.tsx`) holds the chosen card in `selected` (component state) and mounts `AgentDetail` (a native `<dialog>`, `data-mode` `drawer` or `sheet`) inside `.sw-crew__frame` while a card is chosen. The drawer closes through `close(returnFocus = true)`. That function clears `selected`, closes a modal sheet first, focuses the opening card with `preventScroll` while `quiet` is set, and then calls `zoom.revealCard(el, 0)`. The callers are the close button and Escape in `AgentDetail`, Escape on a card (`close(false)`), and the sheet's `cancel`. A pointer click on a card calls `onOpen(key)` from `AgentCard`, and `open(key, false)` keeps an already open card open (ADR-080 (2)); Enter and Space go through the tree's `onKeyDown`, which opens an agent card and toggles a workflow run card's members.

**Why a click outside never closed it.** The archived design rejected click-outside (`agent-detail-drawer` D5): a drag on the canvas pans, and a click on empty canvas is often a missed card. This change reverses that by user decision (2026-12-10). Row 57 has since made pan-versus-click reliable. `useCanvasZoom.ts` treats a press that moves 4 px, or any press while Space is held, as a pan. It then swallows the click that ends it in the **capture** phase on the viewport, with `stopPropagation`, so that click never reaches the document.

**The draft rule.** `SteerComposer` keeps the note text in its own state. Its textarea already treats Escape with a draft as "leave the box", not "close", so that a draft is never dropped (`SteerComposer.tsx`).

**The close button today.** It is a text `sw-btn` (`detail.close`) at the end of `.sw-detail__head` (name, status badge, button with `margin-left: auto`), below the `detail.title` eyebrow. `CanvasZoomBar` already has icon-only buttons (`aria-label` from i18n, `MinusIcon`/`PlusIcon` from `icons.tsx`, 32 px minimum).

**The narrow sheet.** At 560 px or less, the sheet (`showModal()`) fills the window and makes the page inert, so nothing outside it can be clicked.

**The page jump on open (bug).** This was measured in Chrome on 2026-12-10, at a 1484 px window and DPR 2, with the user's own session, by recording each animation frame from the click.
- **What moves.** The document's `scrollX` goes 0, 361, 293, 230, 170, 113, 65, 22, 0 over about 170 ms. Every card moves left by the same amount and back. The canvas's own `scrollLeft` stays 0, and no ancestor of the canvas scrolls.
- **Why.** `.sw-crew__frame` sets no `overflow`. On the first frame of `sw-drawer-in`, the drawer sits at `translateX(100%)`, which is past the page's right edge, so the document gains a horizontal scroll range. `dialog.show()` then focuses the drawer's first focusable element (the close button; a `focusin` on the button is recorded first), and the browser scrolls the document to reveal it. `AgentDetail` puts focus back on the card with `preventScroll`, but the scroll has already happened. As the transform runs back to 0, the scroll range shrinks and the browser clamps `scrollX` down each frame.
- **Which rule it breaks.** "Detail drawer never hides the focused card" says opening SHALL NOT change the layout or scroll position.
- **Why it was missed.** Unit tests run in happy-dom, which has no layout, and row 59's browser checks were skipped by user decision.

## Goals / Non-Goals

**Goals:**

- A pointer click on an empty area outside the wide drawer closes it, and a click on any action never does; a pan, a text selection, and an unsent note never cost it either.
- Keyboard and screen-reader behaviour is unchanged: no key press outside the drawer closes it, and Escape and the close button work as before.
- The close control becomes a recognisable icon with the same accessible name, so no string or locator changes.

**Non-Goals:**

- Changing the narrow sheet, the open path, or what the drawer shows.
- Closing on scroll, wheel, or focus leaving the drawer.
- A sticky header in the drawer.

## Decisions

Every decision below is a user decision of 2026-12-10/11, or of 2026-12-14 after the PR #104 review, taken in explore and in the updates that followed:

- the scope: only an empty area closes the drawer and any action keeps it open (2026-12-11, replacing the earlier "anywhere except display controls") (D1);
- a text selection behaves as before, with no close (D2);
- the draft guard (D3);
- keyboard clicks ignored, "the keyboard closes with Escape" (D4);
- "an outside click only closes, nothing else", with focus returned to the opening card without scrolling only when it would be lost (D5);
- a close button that scrolls with the content (D6);
- a click on the open card keeps it open: the toggle built first is removed (2026-12-14, D9).

### D1. Which clicks count as outside: only empty areas

- **Behaviour (user decision 2026-12-11).** While the wide drawer is open (`selected !== null`, not `narrow`), a pointer click closes it only when it lands on an empty area. It does not close when the click path holds:
  - the drawer;
  - a card (`[role="treeitem"]`), where the card's own click decides: another card moves the drawer to that agent as today, and the open card keeps it open (D9);
  - any **action**:
    - a native control: `a[href]`, `button`, `input`, `select`, `textarea`, `summary`, `label`;
    - an element with a widget role: `button`, `link`, `tab`, `option`, `menuitem`, `checkbox`, `radio`, `switch`;
    - an element marked `data-sw-action`: a clickable element that is neither a native control nor a widget role. Today that is only the message-stream row (`MessageStream.tsx`, an `<li>` whose click replays a hand-off). The change switcher's items already carry `role="option"`, and every other click handler on the dashboard sits on a `<button>` or a card.
- **`tabindex` is not an action (PR #104 review, user decision 2026-12-14).** An element can carry `tabindex` only to take focus from code: the region headings (`tabindex="-1"`, `App.tsx`), an approval card (the pending card's `<article tabIndex={-1}>`, `ApprovalInbox.tsx`, which takes focus after another request resolves; a resolved request becomes a decided item with no `tabindex`), and the connection indicator (`role="status"`, `tabindex` 0). A click on any of them counts as an empty area and closes the drawer. The first rule treated any `tabindex` element other than a heading as an action, which kept the drawer open on those focus targets and needed a heading exception; it is removed, and so is the exception.
- **How.** The handler walks the click's `e.composedPath()` and tests each element with `matches(...)` against that list. The path is fixed at dispatch, so a drawer control that removes itself on click still counts as inside.
- **The `data-keeps-drawer` marker goes.** The zoom, language, and theme controls are buttons, so the general rule already keeps the drawer open for them. One rule replaces the marker, and the attribute is removed from `CanvasZoomBar`, `LanguageSwitcher`, and `ThemeToggle`.
- **A change in the switcher.** Choosing another change does not close the drawer by itself. If the open agent is not shown for the new selection, the canvas drops it and the existing "Chosen agent disappears" rule closes the drawer. The orchestrator and unassigned agents stay shown.
- *Rejected:*
  - *Anywhere except display controls* (the rule before 2026-12-11). A click on an action such as a change in the switcher closed the drawer as a side effect; the user wants an action to do only its own job.
  - *Truly anywhere (no exceptions besides cards).* Every zoom step would close the drawer, which breaks ADR-080 (1), "the canvas stays usable".
  - *Empty canvas only.* It leaves empty parts of other regions, which the user also counts as empty.
  - *A `popover` with light-dismiss.* It closes on a card click and gives no hook for the draft guard. It was also rejected in row 59 D3.
  - *Keeping an opt-in marker per control.* Every new control would need it, and forgetting it would make that control close the drawer. (`data-sw-action` is not that marker: native controls and widget roles need nothing, and it is only for a clickable element that has neither.)
  - *Any `tabindex` element counts as an action, except headings* (the rule before 2026-12-14). `tabindex` says an element can take focus, not that a click on it does something, so focus targets such as an approval card and the connection indicator kept the drawer open, and each new focus target would need its own exception.
  - *A widget role on the message-stream rows instead of `data-sw-action`.* `button` would hide the row's structure (kind, sender, text) from assistive technology, and `option` or `menuitem` needs a list or menu parent with its own keyboard model; the rows already have their keyboard handling. The data attribute changes nothing that is announced.

### D2. One bubbling `click` listener on `document`

- **What.** An effect in `CrewCanvasView` adds a bubbling `click` listener on `document` while the wide drawer is open and removes it on close, on a mode change to sheet, and on unmount.
- **Why `click` and not `pointerdown`.**
  - At `pointerdown` it is not yet known whether the press is a pan.
  - At `click`, a pan's click has already been swallowed at the viewport (capture phase, `stopPropagation`), so the listener never sees it. No second threshold is needed.
  - A `click` also fires only when the press and release land on the same element, which filters most stray drags.
- **Text selection.** A drag that selects text (for example across a message in the stream) still produces a `click` when it starts and ends in one element. The handler returns when `getSelection()` is not collapsed. A plain click elsewhere first collapses any existing selection at `pointerdown`, so it still closes.
- **The opening click never closes.** It ends before the effect runs (effects run after render), and it lands on a card anyway.
- *Rejected:* a listener on the canvas only (that is the old empty-canvas scope), and a full-page transparent backdrop element (it would swallow card clicks and pans and make the canvas modal in effect).

### D3. Draft guard: read the drawer's text fields at click time

- **What.** The handler returns when any `textarea` inside the drawer element (`panel.current`) has a non-empty `value`. That covers the note box and the Resend box.
- **Why the DOM.** The draft lives in `SteerComposer`'s own state, keyed per session and agent. Lifting it into `CrewCanvasView`, or adding an `onDraftChange` callback through `AgentDetail`, would add props and re-renders on every keystroke for a check that runs only on a click. The DOM value is the same text the user sees.
- *Rejected:*
  - *A `hasDraft` callback.* It is more wiring for the same answer.
  - *Closing and keeping the draft in memory.* `SteerComposer` deliberately never carries a draft across mounts or agents (SEC-11 note in its doc comment).

### D4. Keyboard-generated clicks are ignored

- **What.** A `click` with `detail === 0` (Enter or Space on a button or link, and most assistive-technology activations) does not close the drawer.
- **Why.**
  - The request is about pointer clicks.
  - A keyboard user tabbing past the drawer to activate, for example, a notice's Dismiss button should not lose the drawer as a side effect. The existing `add-stage-pipeline-ui` e2e check does exactly that and expects the drawer to stay open.
  - Keyboard users already have Escape and the close button.
- *Rejected:* treating every `click` alike (silent close for keyboard and screen-reader users).

### D5. An outside click only closes

An empty-area click closes the drawer and adds no behaviour of its own (user decision). A click on an action never closes it (D1), so the rules below apply only to empty-area clicks, which usually leave focus on `body` or on a region heading. The clicked element's own action runs as it would with no drawer, and Specwave does not focus it. Focus is touched only when it would otherwise be lost:

1. **Focus already outside the drawer stays.** When `document.activeElement` is neither `body` nor inside the drawer, focus is left where it is. An empty-area click on a region heading (`tabindex="-1"`) lands here: Chromium focuses the heading, and focus stays there.
2. **Otherwise focus returns to the opening card.** When focus is inside the drawer or on `body`, the drawer's unmount would drop it to `body`. In that case `close` is called through a new options form, `close({ returnFocus, reveal })`, with `reveal: false`. That focuses the card with `preventScroll` while `quiet` is set and skips `zoom.revealCard`, so the canvas does not jump away from where the user clicked.

The button, Escape, and `cancel` keep `reveal: true`. The vanished-agent effect is unchanged.

*Rejected:*
- *Focus the clicked control explicitly.* That is behaviour beyond closing, which the user declined.
- *Always the opening card, with the reveal.* The canvas could scroll under the pointer, and a control that the click focused would lose focus.
- *Never touch focus.* Focus inside the drawer would fall to `body` on unmount (WCAG 2.4.3).

### D6. Icon-only close button in the top-right corner

- **Markup.** `AgentDetail` gets a top row `div.sw-detail__top` with the `detail.title` eyebrow on the left and the button on the right. The button is `sw-btn sw-detail__close`, with `aria-label={t('detail.close')}` and `<CloseIcon />`. `.sw-detail__head` keeps only the name and the status badge.
- **Icon.** `CloseIcon` is added to `icons.tsx`, drawn like `PlusIcon` (`Icon` wrapper, `aria-hidden`, `currentColor` stroke, path `M6 6l12 12M18 6L6 18`). The file's comment, "every icon sits next to a word", gains "or names its button through `aria-label`", as the zoom icons already do.
- **Size and placement.**
  - The target is at least 32 by 32 px on the wide drawer (above WCAG 2.5.8's 24 px, matching `sw-zoom__btn`). It stays 44 by 44 px in the `max-width: 560px` block.
  - On the wide drawer the button's right edge lines up with the last zoom button above it: `.sw-detail__top` has `margin-inline-end: calc(var(--space-4) - var(--space-6))`, which moves it 4 px into the drawer's padding. The sheet has no zoom bar above it, so there the margin is 0.
  - The icon is 16 px, in `currentColor` on `--surface`. The `sw-btn` border and focus ring are unchanged.
  - The row scrolls with the content (user decision). No `position: sticky`.
  - Tokens only; no `style` attribute (CSP).
- **No tooltip.** There is no `title` attribute. A tooltip is not keyboard-reachable, it doubles the announcement in some screen readers, and the zoom buttons have none.
- **Strings.** `detail.close` stays in `en.json` and `id.json`. Every unit and e2e test that finds the button by role name keeps working.
- *Rejected:*
  - *A sticky top row.* The user chose scroll-with-content.
  - *Keeping the visible text beside the icon.* That is the room the request wants back.
  - *A Unicode "×" glyph as text.* It is read aloud as "multiplication" by some screen readers when the `aria-label` is missing, and its weight depends on the font. The SVG matches the other icons.

### D7. Documents and the decision log

- **ADR-080 is amended, not replaced.**
  - (2) is unchanged: "the open card chosen again keeps the drawer open". The rewrite to a pointer toggle that this change first made is reverted (D9, 2026-12-14).
  - It gains (6), in substance: only an empty-area pointer click outside the wide drawer closes it; any action (a native control, a widget role such as a list option, or a message row marked `data-sw-action`, including zoom, language, and theme), a card (the open card chosen again keeps it open, as (2) says), a pan, a text selection, a keyboard click, and an unsent note keep it open, and focus that would be lost returns to the card without a scroll (user decisions 2026-12-11 and 2026-12-14). The exact wording is the ADR-080 row in `docs/ARCHITECTURE.md`.
  - It gains (7): "the close control is an icon-only X in the top-right corner".
- **The archived row 59 design D5 is noted as superseded** on one point only (no click-outside close), without editing the archive. Its "no toggle" still holds.
- **TRD FR-35** lists the outside click; it names no open-card click as a close path, and says the open card chosen again keeps the drawer open.
- **ARCHITECTURE §12:** the "Detail drawer" bullet keeps "The open card chosen again keeps it open" and gains the outside-click rule; the `AgentDetail.tsx` file note gets "outside click" and the icon button, not "open card clicked again".

### D8. Test strategy

- **Unit (vitest, happy-dom).**
  - `CrewCanvas.drawer.test.tsx`: one test per click scenario in the delta:
    - background click closes, with focus on the card and no reveal;
    - a button, a link, and a message row each keep the drawer open and their action runs; the stream heading and a region background close it;
    - focus targets close it: the body of a resolved approval card, the body of a pending one (not its buttons), and the connection indicator;
    - another card switches;
    - a pan (pointer events of more than 4 px, then a click) keeps it open;
    - zoom and language clicks keep it open;
    - a selection keeps it open;
    - a draft keeps it open;
    - a `detail: 0` click keeps it open;
    - the open card clicked (`detail` 1) keeps it open, with focus on the card and no reveal; a double-click on the open card (`detail` 1 then 2) keeps the same dialog element mounted, so the slide-in does not replay; a draft survives a click and a double-click on the open card; Enter on the open card keeps it open and moves focus in; a workflow run card click still toggles its members;
    - narrow mode registers no listener;
    - the listener is removed on close.
  - `CrewCanvas.drawer.test.tsx`: a stylesheet assertion that `.sw-crew__frame` has `overflow-x: clip` and not `hidden` (D10). Happy-dom has no layout, so the jump itself is a browser check.
  - `AgentDetail.test.tsx`: the button's name in both languages, no visible text node in the button, an `svg[aria-hidden]` inside it, and its position in the top row.
- **E2E (Playwright + axe).**
  - **Own spec file (PR #104 review heads-up, user decision 2026-12-19).** The dismiss tests live in `web/e2e/specs/agent-detail-dismiss.spec.ts`, run by `web/e2e/playwright.agent-detail-dismiss.config.ts` with `web/e2e/agent-detail-dismiss.setup.ts`, like every other change's e2e. The config keeps the three projects of round B (`1280-light`, `1280-light-reduced-motion`, `1280-light-scrollbars`), and the setup enables `interaction.steer` in its scratch project for the note box. `crew-wires-drawer.spec.ts`, its config, and its setup go back to `main`, so that file does not grow by about 1,800 lines and a dismiss failure is triaged on its own shard. *Rejected:* keeping the tests in `crew-wires-drawer.spec.ts` (one oversized file mixing two changes' checks).
  - The spec has "crew-canvas › <scenario>" tests for the scenarios a browser shows:
    - background click with unchanged `scrollLeft`/`scrollTop` and zoom;
    - drag-pan keeps it open;
    - zoom and language clicks;
    - focus targets (the connection indicator, an approval card's body) close it, and a message row keeps it open;
    - the open card clicked again stays open, a double-click on the open card stays open without a replayed slide-in, a double-click on a closed card opens and stays open, and a draft survives a click and a double-click on the open card;
    - draft kept;
    - icon button box at least 32 px at 1280 px and 44 px at 400 px;
    - "Opening does not scroll the page": with the page scrolled to the canvas at 1280 px, record `scrollX`, `scrollY`, and the first card's `x` on every animation frame from the click to the end of the slide-in. Run it by pointer and by Enter, with motion allowed and reduced. Every value stays constant (D10);
    - axe in light and dark.
  - Then run `pnpm --dir web e2e:plan` to refresh the shard plan; the new config's units start unmeasured in `durations.json` and are weighed as the median until CI measures them.
- **Regression.** The e2e specs that open the drawer and then click elsewhere are:
  - `add-crew-canvas`, `add-stage-pipeline-ui`, `add-steer-composer-ui`, `add-ui-i18n`, `add-web-ui-shell`, `add-change-board`, `add-worktree-labels`;
  - `crew-canvas-zoom`, `crew-card-liveliness`, `show-agent-models`, `crew-wires-drawer`.

  Each one is read for a pointer click outside the drawer, or a second click on the open card, that expects the drawer to stay open, and is run. A spec that relied on that is updated, and the update is recorded in `tasks.md`.

### D9. The open card keeps the drawer open (toggle removed)

- **What (user decision 2026-12-14, after the PR #104 review).** A pointer click on the card that is already open does what it did before this change: `open(key, false)`, so the drawer stays open for the same agent, the dialog element stays mounted, and the card keeps focus. This holds for any `detail` (1, 2 or more, and 0), so a single click, a double-click, and a screen reader's activation all keep it open. `AgentCard`'s click, and `RunCard`'s for a run sub-card, go back to `onOpen(key)` as on `main`, because nothing reads `detail` any more.
- **What stays.**
  - Enter and Space on the open card: the drawer stays open and focus moves into it. Keyboard users close with Escape (D4).
  - A click on another card still moves the drawer to that agent.
  - A click on a closed card opens it, and a double-click on a closed card opens it and leaves it open.
  - Workflow run cards never open the drawer (their Enter and click show or hide members), so they are unaffected.
  - The ways to close: an empty-area click (D1), the icon button (D6), Escape, `cancel`, and the agent leaving the canvas.
- **Why the toggle built first is removed.** This change first made one pointer click on the open card close the drawer (a `detail === 1` branch in `choose`). The PR #104 review found two defects in it:
  - **An unsent note was lost.** The draft guard (D3) lives only in the document click listener; `choose` closed the drawer without it, so a note typed in the composer was dropped by a click on the card.
  - **A double-click on the open card closed and remounted the drawer.** The first click (`detail` 1) closed it; the second (`detail` 2) found no open card and opened it again. The slide-in replayed, focus moved, and a draft was lost with the remount.

  Without the toggle, `choose` never closes the drawer, so neither path exists, and ADR-080 (2) holds as accepted.
- *Rejected:*
  - *Keep the toggle with a shared `canDismiss()` and a delayed close* (the fix the review suggested). The draft check would move into `close`, and a click on the open card would close only after the double-click interval passed with no `dblclick`. Every close by that click would then lag by an interval the browser cannot read (it is an OS setting), the unit tests would depend on timers, and a click on the card to read its facts again would still close the drawer.
  - *Toggle on Enter and Space too.* Enter is how a keyboard user moves into the drawer; a toggle would close it instead (row 59 D5).
  - *A separate toggle control on the card.* It adds a target to every card when the drawer already has a close button.

### D10. The frame clips the drawer horizontally (the jump fix)

- **What.** `.sw-crew__frame` gets `overflow-x: clip` in `crew.css`, and `overflow-y` stays `visible`. `clip` does not make the frame a scroll container. The drawer is cut at the frame's right edge while it slides in, so the document never gains a horizontal scroll range, and the focus that `show()` moves to the close button has nothing to scroll sideways. It does not stop a vertical scroll: see "Known limitations".
- **What stays.**
  - The slide-in: 160 ms, `transform`, none under reduced motion.
  - The drawer's shadow: it falls on the drawer's left side, inside the frame.
  - The narrow sheet: it is in the top layer (`showModal()`), so no ancestor's clip applies.
  - The spacer and the reveal inset (row 59 D6): both are inside the viewport, not the frame.
- *Rejected:*
  - *`overflow-x: hidden` on the frame.* It makes the frame a scroll container, so the focus would scroll the frame and the jump would move inside it.
  - *`overflow-x: hidden` on `html` or `body`.* It is global, hides other overflow bugs, and a `hidden` box can still be scrolled by focus.
  - *Stopping `show()` from focusing.* `show()` takes no `preventScroll`. `autofocus` on the dialog or heading would change the focus rules for a keyboard open.
  - *Sliding with `clip-path` or opacity instead of `transform`.* That changes the motion the existing requirement describes.

### D11. The canvas's keyboard focus into the drawer passes preventScroll (the vertical jump fix, canvas bottom below the window)

- **What stage 4 found.** With the canvas only partly in the window (its frame's bottom about 100 px below the fold), Enter on a card scrolls the page down: `scrollY` 388 to 488. A pointer click does not. The jump predates this change; the delta scenario "Opening does not scroll the page" now covers it.
- **Why.** A keyboard open moves focus into the drawer with `panel.current.focus()` in two places in `CrewCanvas.tsx`: the `[selected]` effect, and `open()` when the dialog already exists. Neither passes `preventScroll`. The dialog is as tall as the frame, so the browser scrolls the page to show it. Every other `focus()` in this flow already passes `preventScroll`.
- **What.** Both calls become `panel.current.focus({ preventScroll: true })`.
- **What stays.**
  - Focus still moves into the drawer on Enter (row 59 D5).
  - The rule that the focused card is never hidden under the drawer is done by `zoom.revealCard` inside the canvas viewport, not by the page scroll, so it is unaffected.
  - `AgentDetail.tsx` is unchanged: its pointer-open path already returns focus with `preventScroll`.
- *Rejected:* letting the browser reveal the dialog. It scrolls the whole page for a drawer that is already anchored to the frame, and the user is reading the card they pressed Enter on.

## Flows

The server, projection, stream, and stores do not change. The only runtime flow altered is the close path of the detail drawer, in the browser; the click on the open card is as on `main` (D9). The jump fixes (D10, D11) are a CSS rule and a focus option, and change no flow. The open and focus flows are drawn in row 59's design (`openspec/changes/archive/2026-12-10-agent-detail-drawer/design.md`, LLD), and only the new branch is shown here.

### HLD

The parts the change touches: a document-level click listener and the drawer's close button, both in the browser. Everything server-side is unchanged (D1, D2, D6).

```mermaid
flowchart LR
  subgraph server["specwave server (unchanged)"]
    EV[("events.jsonl")] --> PRJ["projector"] --> HUB["SSE hub"]
  end
  HUB -->|"GET /v1/stream"| STORE["browser store (state)"]
  subgraph browser["Browser dashboard"]
    STORE --> CANVAS["Crew canvas (zoom, pan, cards)"]
    CANVAS -->|"choose card; open card keeps it open (unchanged)"| SEL["selected agent (memory)"]
    SEL --> DRAWER["Agent detail drawer (dialog)"]
    DRAWER --> XBTN["Icon close button - CHANGED"]
    DOC["document click listener - NEW"] -->|"outside click"| SEL
    XBTN -->|"close"| SEL
    ACT["any action: buttons, links, options, message rows - kept open"] -.->|"ignored"| DOC
  end
```

### LLD

#### Outside-click decision

The decision the new listener makes for each click while the wide drawer is open (D1 to D5).

```mermaid
flowchart TD
  A["click reaches document (bubbling)"] --> B{"detail == 0? (keyboard or AT)"}
  B -- yes --> K["ignore, drawer stays open"]
  B -- no --> C{"target inside the drawer?"}
  C -- yes --> K
  C -- no --> D{"path holds a card or an action (native control, widget role, data-sw-action)?"}
  D -- yes --> K
  D -- no --> E{"text selection not collapsed?"}
  E -- yes --> K
  E -- no --> F{"a drawer textarea holds text?"}
  F -- yes --> K
  F -- no --> M{"focus outside the drawer and not on body?"}
  M -- yes --> N["close, leave focus where it is"]
  M -- no --> I["close, focus opening card with preventScroll, no reveal"]
  P["pan or Space+drag ends"] --> Q["viewport swallows the click (capture, stopPropagation)"]
  Q -.->|"never arrives"| A
```

#### Click on a card

What a pointer click on an agent card does (D9): the same as on `main`. Enter and Space are unchanged.

```mermaid
flowchart TD
  A["pointer click on an agent card (any detail: single, double, assistive tech)"] --> B{"is it the open card?"}
  B -- no --> C["open the drawer for it (or switch to it), focus stays on the card"]
  B -- yes --> F["drawer stays open, same dialog stays mounted, card keeps focus"]
  K["Enter or Space on the open card"] --> L["unchanged: stays open, focus moves into the drawer"]
```

#### Listener lifetime

When the listener exists (D2): only while a wide drawer is mounted.

```mermaid
stateDiagram-v2
  [*] --> Closed
  Closed --> Drawer: choose card (wide window)
  Closed --> Sheet: choose card (560 px or less)
  Drawer --> Sheet: window narrows (listener removed)
  Sheet --> Drawer: window widens (listener added)
  Drawer --> Closed: outside click, close button, Escape, agent gone (listener removed)
  Sheet --> Closed: close button, Escape, cancel
  state Drawer {
    [*] --> Listening
    Listening --> Listening: card (the open one included), any action (control, list option, message row), pan, selection, draft, keyboard click
  }
```

### User flow

An engineer looks into one agent and gets back to the whole crew with one click on an empty area, without losing a note in progress; clicking the same card again leaves the drawer as it is (D1, D3, D5, D9).

```mermaid
flowchart TD
  A["Engineer clicks a card"] --> B["Drawer opens on the right"]
  B --> C{"Next step"}
  C -- "zoom or pan to compare" --> D["Zoom bar or drag on canvas, drawer stays"]
  D --> C
  C -- "look at another agent" --> E["Clicks another card, drawer switches"]
  E --> C
  C -- "clicks or double-clicks the open card" --> J["Drawer stays as it is, card keeps focus"]
  J --> C
  C -- "starts a note, then clicks away" --> F["Draft in the note box, drawer stays"]
  F --> C
  C -- "done" --> G{"How"}
  G -- "clicks an empty area" --> H["Drawer closes, canvas does not move"]
  G -- "X button or Escape" --> I["Drawer closes, focus back on the card"]
```

### System flow

The order of work in the browser for one outside click. No hook, route, goroutine, or SSE frame is involved, and the stream keeps updating the drawer while it is open.

```mermaid
flowchart TD
  A["pointerdown on the page"] --> B{"on the crew viewport?"}
  B -- yes --> C["useCanvasZoom tracks the press (pan after 4 px)"]
  B -- no --> E
  C --> D{"panned?"}
  D -- yes --> S["click swallowed at the viewport (capture)"]
  D -- no --> E["click bubbles to document"]
  E --> F["CrewCanvasView outside-click listener (D1 to D5)"]
  F --> H2["decide focus (D5)"] --> G["close: selected = null"]
  G --> H["apply the focus decided: left as is, or opening card (preventScroll)"]
  H --> I["re-render: AgentDetail unmounts, spacer removed"]
  J["SSE frame (GET /v1/stream)"] --> K["store reduces event"] --> L["CrewCanvasView re-renders, drawer content updates"]
```

### Data stores

What the change reads and writes: no persistent data. It reads the drawer's textarea values and the selection, and writes only the in-memory `selected` key (D3).

```mermaid
flowchart LR
  EVJ[("events.jsonl (server, via the projection)")] -->|"snapshot and SSE"| MEM["browser store: State (memory)"]
  MEM --> VIEW["CrewCanvasView"]
  SELMEM["selected key (component state, memory)"] <-->|"read, cleared on outside click"| VIEW
  DRAFT["note box text (SteerComposer state, DOM value)"] -->|"read only, at click time"| VIEW
  SELN["document selection"] -->|"read only, at click time"| VIEW
  LS[("localStorage: specwave.theme, specwave.lang only")] -.->|"unchanged, drawer state never stored"| VIEW
  META[("meta.json, server.json, config.yaml, transcripts")] -.->|"not read or written"| VIEW
```

## Known limitations

- **F1, the page scrolls up when the canvas's top is above the window (not fixed; user decision 2026-12-11).** Found by the stage 5 gate and confirmed in Chrome on the demo. When the page is scrolled so the canvas frame's top is above the window (for example 1280x720, page at its bottom), opening the drawer by pointer or Enter scrolls the page up: `scrollY` 1020 to 512 on the demo, 841 to 457 on the gate's probe.
  - **Cause.** `AgentDetail` opens the wide drawer with `show()`. Its dialog focusing steps focus the close button at the drawer's top, and the browser scrolls the page to reveal it before the effect puts focus back with `preventScroll`. D10's clip is horizontal only, and D11 covers the keyboard focus that the canvas moves, not `show()`'s own.
  - **Scope.** It predates this change and no delta scenario covers that position. The scenario "Opening does not scroll the page" names only the canvas fully in view, or with its bottom below the window, and both pass.
  - **Fix candidate for a follow-up change.** Open the wide drawer by setting its `open` attribute instead of calling `show()`, so no focusing steps run; `showModal()` stays for the sheet. Rejected for that follow-up: restoring `scrollX`/`scrollY` after `show()`, which still fires a scroll event.
- **F4, closing after a pan clamps the canvas scroll (accepted; user decision 2026-12-11).** The open drawer's spacer (row 59 D6) adds scroll range; on close it goes, so a pan made while the drawer was open is clamped back.
- **F-B, two focus targets count as actions: fixed 2026-12-14** (PR #104 review). D1 no longer treats `tabindex` as an action, so a click on the approval card's text or on the connection indicator closes the drawer; the scenario "Focus targets are not actions" holds it.
- **F3, the dialog's own focus ring is clipped on its right side after a keyboard open (not fixed).** It comes from `overflow-x: clip` (D10). Three sides stay visible, so WCAG 2.4.7 is met.

## Risks / Trade-offs

- **[`overflow-x: clip` cuts something drawn past the frame's right edge]** → Only the sliding drawer and nothing else crosses that edge: the cards are in the viewport, and the zoom bar and command panel are outside the frame. The e2e axe and screenshot steps at 1280 and 400 px show the drawer whole once it has slid in. `clip` is supported by the three target browsers (Chromium, Firefox, Safari 16 or later).
- **[With the toggle gone, a user who expects the card to close its own drawer gets no response from it (D9)]** → The empty area right beside the card closes it, and so do the visible X button and Escape. The drawer never closing by accident (a draft, a double-click) is worth more than a second way to close it.
- **[A click just beside a card closes the drawer: the "missed card" case that row 59 D5 named]** → Accepted by user decision. Clicking the card again reopens it at once (one click, nothing lost), and the canvas does not scroll on close (D5), so the card is still under the pointer.
- **[Existing e2e specs click outside an open drawer and expect it to stay]** → D8 lists every spec that opens the drawer. Each is read and run, and an affected step is updated in the same change.
- **[An element that acts on click but is not marked up as a control (a bare `div` or `li` with a click handler) would close the drawer]** → The action list covers native controls, widget roles, and `[data-sw-action]`; the dashboard's clickable elements are buttons, options, treeitems, and the message-stream rows, which carry `data-sw-action`. A unit test clicks one of each, and a unit test asserts every message row carries the attribute. A new clickable element must use a control or a role, which the accessibility rules already require, or else `data-sw-action`; one that does neither closes the drawer, which is visible at once and loses nothing.
- **[A screen reader's virtual-cursor activation outside the drawer does not close it (D4)]** → Intended: it matches the keyboard. The close button and Escape remain, and the button is the first control in the drawer after the eyebrow.
- **[happy-dom fires synthetic clicks with `detail: 0`]** → Unit tests dispatch `MouseEvent('click', { detail: 1, bubbles: true })` for pointer clicks. The e2e checks use real pointer clicks.
- **[The selection test could keep the drawer open after a plain click if a selection survives `pointerdown`, for example in a text field]** → Low cost: the drawer just stays open. The next plain click closes it.

## Migration Plan

No data, API, or config migration. Ship as one change on `change/agent-detail-dismiss`. Rollback is reverting the commit; nothing persistent depends on it.

## Open Questions

None. Every decision above was confirmed by the user on 2026-12-10/11, and D9 again on 2026-12-14 after the PR #104 review. The Mermaid diagrams are checked with `npx -y @mermaid-js/mermaid-cli` (see task 1.1).
