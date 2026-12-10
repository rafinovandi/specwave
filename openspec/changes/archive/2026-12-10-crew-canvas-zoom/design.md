# Design

## Context

See proposal.md (Why). Today's crew canvas, in `web/src/components/CrewCanvas.tsx` and `crew.css` (ARCHITECTURE §12, "Layout"), is built like this:

- **Plain DOM.** `.sw-crew__scroll` (`overflow-x: auto`, so it scrolls sideways and grows the page) holds `.sw-crew__stage`. The stage holds an absolutely positioned SVG of wires and the ARIA `tree` of cards, laid out as flex rows that wrap at the stage width.
- **Wires.** `useWires` measures card boxes with `getBoundingClientRect`, minus the stage's box and minus each card's own entry-animation translation. It measures once per animation frame, and only on a structure change or a `ResizeObserver` callback, never on an activity update (`crew-perf.test.tsx`). It routes the wires in stage pixels.
- **Hand-off spark.** `HandoffSpark` (FR-43) is mounted by `MessageStream`, not by the canvas. It animates one 12 px dot in a `position: fixed` layer, in viewport pixels, between card centres that `domGeometry` (`state/wireGeometry.ts`) finds through `getBoundingClientRect`. A centre outside a clipping ancestor skips the hand-off.
- **Keyboard.** The tree has one roving tab stop. Arrows, Home, and End call `move()`, which calls `el.focus()`. Enter and Space open the detail panel or toggle a workflow run. Escape closes the panel and returns focus to the card.
- **CSP.** The served CSP is `default-src 'self'; script-src 'self'; …`. The export page has a hash-only `style-src` (ADR-061). The code already sets sizes through the CSSOM: Preact's `style={{ width }}` in `ContextMeter` and `ChangeCard` writes `element.style`. CSP restricts style attributes in markup and `<style>` elements, not CSSOM writes, so this works under both policies today. Nothing uses `setAttribute('style', …)`.
- **View state.** `state/view.ts` holds view state as in-memory observables. Only the theme and the language are in `localStorage`, and the token is memory only (ADR-052).
- **Dependency.** This change lands before `crew-card-liveliness` (order changed 2026-12-10), which rebases onto it and changes the cards (run sub-cards, footer, animations) in the same two files. This design treats whatever the stage contains as opaque cards with `data-key` and `data-agent-id`.

## Goals / Non-Goals

**Goals:**
- One coordinate model, stage coordinates scaled by `s`, that wires, sparks, focus, and the later `crew-command-wires` all use.
- Zoom costs no re-measure and no re-render of the cards: one CSSOM write per frame.
- Zoom touches no projection, network, or storage.

**Non-Goals:**
- Changing the card layout algorithm. The rows still wrap at the width the canvas has at 100%.
- Zooming any other region.
- Scaling the spark dot, the toolbar, or the detail panel.
- Smooth or animated zoom.

## Decisions

### D1. CSS transform on the existing DOM stage, inside a native scroll viewport with a sizer (ADR-078)

The DOM becomes `.sw-crew__scroll` (the viewport) › `.sw-crew__sizer` › `.sw-crew__stage`.

- **Stage.** Its layout width `W` is the viewport's content width, measured by a `ResizeObserver` on the viewport (unchanged rule: rows wrap for the canvas width at 100%). Its height `H` is its own `offsetHeight`, which a transform does not change. It carries `transform: scale(var(--sw-zoom))` and `transform-origin: 0 0` in `crew.css`.
- **Sizer.** It gets `width: W·s` and `height: H·s`, so the browser's own scroll range matches the zoomed crew. When it is narrower than the viewport it is centred with `margin-inline: auto`.
- **CSSOM writes only.** Code writes `--sw-zoom` and the sizer size with `style.setProperty`, and the stage width with `style.width`. No `style` attribute is used.
- **Viewport.** It gets `overflow: auto`, `scrollbar-gutter: stable`, `max-height: 75vh`, and `touch-action: pan-x pan-y`:
  - `scrollbar-gutter: stable` keeps the content width constant when a scrollbar appears, so zoom can never re-wrap the rows.
  - `max-height: 75vh` lets a vertical overflow scroll inside the canvas.
  - `touch-action: pan-x pan-y` keeps one-finger touch scrolling native and leaves pinch to the page script.
- **Alternatives rejected:**
  - *Transform plus custom pan offsets with `overflow: hidden`* (the Figma model). It needs its own scrollbars, and without them panning without a drag (WCAG 2.5.7) has only Fit and focus. Native scroll gives scrollbars, touch scrolling, scroll chaining, and `scrollLeft` for free.
  - *The CSS `zoom` property.* It changes layout size, so at 50% the rows re-wrap into twice the columns. The crew moves under the pointer, and zoom-around-pointer breaks. Its geometry rules have only recently converged across browsers.
  - *An SVG `viewBox` canvas.* The cards are HTML (text wrapping, focus, `treeitem` roles, the detail-panel focus contract). Moving them into `foreignObject` would break text and accessibility handling.
  - *A library* (panzoom MIT, d3-zoom ISC, @panzoom/panzoom MIT). The licences would pass, but the project rule is "no UI or graph library beyond Preact". The math is about 150 lines of pure, unit-testable TypeScript, so no dependency is added.

### D2. Zoom math in a pure module `crew-zoom.ts`

The module has no DOM imports and holds:

- the range, `MIN = 0.25` and `MAX = 2`;
- the step ladder `[0.25, 0.33, 0.5, 0.67, 0.75, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2]`, the browser's familiar steps. `stepUp` and `stepDown` go to the next ladder value strictly above or below the current level, so a level set by the wheel, such as 0.83, steps to 0.9 or 0.75;
- `wheelFactor(deltaY, deltaMode)`. It normalises lines to 16 px and pages to 800 px, clamps each event to ±60 px, and uses `Math.exp(-delta · 0.002)`;
- `zoomAt(level, next, anchor, scroll, offset) → scroll'`. It keeps the content point `c = (scroll + anchor − offset) / level` under the anchor, so `scroll' = c·next + offset' − anchor`;
- `fitLevel(contentW, contentH, viewW, viewMaxH)`, which returns `clamp(min(viewW/contentW, viewMaxH/contentH), MIN, 1)`;
- `reveal(cardRect, viewRect, margin = 8) → {dx, dy}`. It returns the smallest scroll delta that shows the card, or its top-left corner when the card is larger than the viewport.

A `useCanvasZoom` hook in `CrewCanvas.tsx` wires the module to the DOM:

- Wheel and gesture events are coalesced into one `requestAnimationFrame`.
- The sizer size is written before the scroll is set, because the browser clamps a scroll to the old range otherwise.
- The level is published to the `crewZoom` observable. Only the toolbar subscribes, so the cards do not re-render.

*Rejected:* holding the level in Preact state. That re-renders the whole canvas on every wheel tick, and the perf test pins re-renders.

### D3. Which input zooms, pans, or is left alone

- **Wheel.**
  - A wheel event with `ctrlKey` or `metaKey` zooms around the pointer, and its default is prevented. The listener is registered with `{ passive: false }` for this one purpose.
  - Chrome, Edge, and Firefox send a trackpad pinch as a Ctrl-wheel.
  - A wheel event without a modifier is never prevented, so it scrolls the canvas and then chains to the page.
- **Safari trackpad.** Safari sends `gesturestart`, `gesturechange`, and `gestureend`. When `GestureEvent` exists, the hook prevents those over the viewport and zooms by `e.scale` around the gesture point.
- **Touch.** One finger scrolls natively. With two touch pointers, the ratio of their distances zooms around their midpoint. If the browser cancels the pointers (`pointercancel`), the gesture is dropped: pinch is best effort, and the buttons always work.
- **Mouse and pen drag.** A press on the viewport (card or background, button 0) is captured, and it becomes a pan once it has moved 4 px.
  - During the pan, `user-select: none` is set by a class.
  - When the pan ends, a capture-phase `click` listener on the viewport stops the one click that follows. Preact binds handlers on the elements themselves, so that click never reaches `AgentCard` or `WorkflowCard`.
  - A press that moves less than 4 px is an ordinary click, as today.
- **Space plus drag.**
  - Space arms pan mode only while the pointer is over the viewport and focus is not on a `treeitem`, a button, or an editable field. That Space keydown is prevented so the page does not scroll.
  - On a focused card, Space keeps its tree meaning (FR-35, spec "Space on a card keeps its meaning").
  - The cursor is `grab` while armed and `grabbing` during a pan, set by classes.
- **Keys `+`/`=`, `-`, `0`.** The `.sw-canvas` wrapper (toolbar and viewport) handles them on keydown.
  - Events with Ctrl, Meta, or Alt are ignored, so the browser's own zoom keeps working. Events from editable fields are ignored too.
  - `+` and `-` zoom one step around the focused card's centre, or the viewport centre when no card has focus. `0` resets to 100% around the same point.
  - The tree's own handler returns early without `preventDefault` for these keys, so they bubble up to the wrapper.

### D4. Toolbar `CanvasZoomBar`

- **Structure.** A `role="group"` labelled `crew.zoom.group`. It sits in the crew region above the viewport, right-aligned, and is outside the stage, so it is never scaled. It is not rendered while the canvas shows its empty state, so the empty-dashboard tab order (`keyboard.test.tsx`) stays as it is.
- **Buttons, in order:**
  1. zoom out (icon −, name `crew.zoom.out`);
  2. the level button, whose visible text is "75%" and whose name is `crew.zoom.reset`, "75%, reset zoom to 100%". The name starts with the visible text (WCAG 2.5.3);
  3. zoom in (icon +, `crew.zoom.in`);
  4. Fit (icon, `crew.zoom.fit`).
- **Limits.** At a limit the button gets `aria-disabled="true"` and ignores activation instead of `disabled`, so it stays focusable and the keyboard focus never drops to `body`.
- **Target size.** Every button is at least 32×32 CSS px, from the existing button tokens (WCAG 2.5.8 needs 24).
- **Not an ARIA `toolbar`.** A `toolbar` would oblige a roving tab stop with arrow keys. Four ordinary tab stops are simpler and fully valid in a `group`.
- **Announcements.** A polite `role="status"` region (`data-testid="crew-zoom-live"`) says `crew.zoom.announce` ("Zoom 75%"). Buttons and keys announce at once. Wheel and pinch announce 500 ms after the last event, so a gesture announces once.
- **Strings.** EN and ID keys `crew.zoom.group`, `.in`, `.out`, `.reset`, `.fit`, and `.announce` go in `en.json` and `id.json`.
  - Proposed ID text: "Perbesaran", "Perbesar", "Perkecil", "{level}%, kembalikan perbesaran ke 100%", "Muat seluruh kru di kanvas", and "Perbesaran {level}%".
  - They need the same native-speaker review as row 35.
- **Icons.** Three new icons in `icons.tsx` (minus, plus, fit-to-frame). They use `currentColor`, so no literal colours are added.

### D5. Fit

- **Content extent.** Fit measures the stage's `scrollWidth` and `scrollHeight`, in layout pixels at 100%. That covers rows that overflow `W` because of long unbreakable names.
- **Level.** `fitLevel` uses the viewport's client width and its maximum height (75vh minus padding). The viewport shrinks to its content, so its current height would understate the space.
- **Position.** Fit then sets the scroll to centre horizontally, through the sizer margin when the crew is narrower, and to the top vertically.
- **One shot.** Fit writes nothing that later renders read. *Rejected:* a sticky "auto-fit" mode, because the spec says Specwave never zooms by itself, and the user asked for a stable viewport.

### D6. Focused card into view (WCAG 2.4.11)

- **When.** `move()` and the Escape path call `el.focus({ preventScroll: true })`. The card's focus handler, which already calls `onFocusCard`, runs `reveal` only when `el.matches(':focus-visible')`. So a keyboard move, Tab arriving in the tree, or focus returning from the detail panel scrolls the card into view. A mouse press, which may be starting a drag, does not.
- **How.** The viewport scrolls by `reveal`'s delta. The page then scrolls by the smallest delta when the card is outside the window.
- **Never animated.** The scroll uses `behavior: 'auto'` (D8).
- *Rejected:*
  - The browser's default focus scroll. Its alignment under a transform differs between engines, and it moves the page as well.
  - `scrollIntoView({ block: 'nearest' })` alone. It does the same.

### D7. Wires and sparks under scale

- **Wire measurement.** `measure()` computes `s = stageRect.width / stage.offsetWidth`, which is 1 when the width is 0. A box in stage coordinates is then `(cardRect − stageRect) / s − ownTranslation`, where `ownTranslation` comes from the card's computed transform, as today. This is the only change to the measure.
- **No re-measure on zoom.** A transform fires no `ResizeObserver`, and the paths are in stage coordinates inside the scaled SVG, so zoom and pan re-measure nothing. That is the spec scenario "Zoom without a re-measure", and `crew-perf.test.tsx` keeps holding.
- **Stroke width.** `.sw-wire` keeps its token width but uses `stroke-width: max(<token>, calc(1px / var(--sw-zoom)))`, so at 25% a wire is still at least 1 screen pixel. Dashes scale with the stage, so a dashed wire stays dashed.
  - *Rejected:* `vector-effect: non-scaling-stroke`. Its effect under an ancestor HTML transform is not consistent across engines.
- **Sparks.** `domGeometry.centre` already works in viewport pixels from `getBoundingClientRect`, which includes the stage scale. Its one bug under zoom is the entry-animation translation, which is in the card's local pixels. It becomes `ownTranslation × (rect.width / el.offsetWidth)`.
  - A spark already in flight when the zoom changes finishes on its old path, which takes at most 700 ms. The next one uses the new geometry.
  - The dot stays 12 px because the fixed layer is not scaled.
  - `crew-command-wires` will route sparks along wires. It must map stage coordinates through `s` and the scroll; ADR-078 states this.

### D8. No motion, and the reduced-motion rule

- Zoom, Fit, reset, and reveal set the transform and the scroll in one step.
- The stage and the sizer have no `transition` property at all, so the global reduced-motion rule has nothing to zero.
- `scrollTo` and `scrollBy` are called with `behavior: 'auto'`, and the viewport keeps `scroll-behavior: auto`.
- The `@motion` e2e test checks that the computed `transition-duration` of the stage and the sizer is `0s`, in both motion settings.

### D9. Zoom level kept in memory only

- `state/view.ts` gains `crewZoom: Observable<number>` (default 1), next to `dashboardView`.
- It survives a change switch, a language switch, and the board/crew view toggle, because the module outlives the component. A reload resets it.
- The scroll position is DOM state only. It survives everything except an unmount, such as the view toggle, after which it starts at the top left.
- *Rejected:*
  - `sessionStorage` or `localStorage`. The zoom level is not secret, but the page's rule is "view state in memory, never in storage or the URL fragment" (Selection, ADR-052), and keeping the level across reloads is not asked for.
  - The URL fragment, because it carries the token.

### D10. Export page

`src/export.tsx` renders the same `App`, so the toolbar ships in the export. CSSOM writes are allowed under its hash-only `style-src`. The e2e spec opens an export with the existing `support/export.ts` helper, listens for `securitypolicyviolation`, zooms, and expects no violation.

### D11. Test strategy

- **Unit (Vitest):**
  - `crew-zoom.test.ts`: clamp, ladder steps from on-ladder and off-ladder levels, `wheelFactor` for each `deltaMode`, the `zoomAt` anchor invariant (the anchor content point is unchanged within 0.5 px), `fitLevel` (large, small, too large), and `reveal` (inside, each side, larger than the viewport).
  - `CanvasZoomBar.test.tsx`: names in EN and ID, `aria-disabled` at the limits, and the live-region text.
  - `CrewCanvas.test.tsx` additions:
    - Ctrl-wheel versus plain wheel, with `defaultPrevented` checked;
    - keys with and without modifiers;
    - drag versus click suppression;
    - Space on a focused card;
    - the stage coordinates of wires with a stubbed scale;
    - zoom causing no re-measure.
  - `HandoffSpark.test.tsx` and `wireGeometry` tests: the scaled entry translation.
  - `motion.test.tsx`: no transition on the stage or the sizer.
  - `crew-strings.test.ts`: the new keys.
- **E2E.** `web/e2e/specs/crew-canvas-zoom.spec.ts` has one `test()` per browser-visible scenario of the delta spec, titled "crew-canvas › <scenario>". It runs against recorded sessions built with `support/crew-sessions.ts` (fan-out 6, plus a 20-agent session for Fit, End, and scrolling) and served by the real binary on a free port, never 4777.
  - Projects: 1280 light, dark, and reduced motion, and 400 light and dark, because the layout changes (viewport max height and toolbar).
  - Axe runs at 100%, 50%, and 200%.
  - Every non-loopback request is blocked (NFR-10).
  - Touch pinch and Safari gestures are "not in e2e: Chromium headless has no trackpad gesture and synthesised two-point touch is not reliable". They are covered by unit tests on synthetic Pointer and Gesture events, plus one manual check recorded in the Review group.

## Flows

### HLD

The parts this change touches: everything server-side is unchanged, and the new and changed parts are all in the browser around the crew canvas (D1, D2, D4, D7, D9).

```mermaid
flowchart LR
  CC[Claude Code hooks] --> API["POST /v1/hooks/claude-code<br/>adapter, enrichers, store, projector"]
  API --> HUB["SSE hub<br/>GET /v1/stream"]
  HUB --> LIVE["browser live store<br/>(state/live.ts)"]
  LIVE --> CANVAS["CrewCanvasView<br/>cards, wires, tree"]
  LIVE --> MS["MessageStream<br/>hand-off queue"]
  MS --> SPARK["HandoffSpark<br/>fixed spark layer"]
  subgraph NEW["new or changed in crew-canvas-zoom (browser only)"]
    BAR["CanvasZoomBar (new)<br/>- , %, +, Fit"]
    ZOOM["crew-zoom.ts (new)<br/>clamp, steps, anchor, fit, reveal"]
    VP["viewport + sizer (changed)<br/>native scroll, stage scale(s)"]
    LEVEL["crewZoom observable (new)<br/>state/view.ts, memory only"]
    GEO["wireGeometry.ts (changed)<br/>scaled entry transform"]
  end
  CANVAS --> VP
  BAR --> ZOOM
  VP --> ZOOM
  ZOOM --> LEVEL
  LEVEL --> BAR
  LEVEL --> VP
  SPARK --> GEO
  GEO -. reads card boxes .-> VP
  USER((viewer)) -- "Ctrl/Cmd+wheel, pinch, drag, Space+drag, keys + - 0" --> VP
  USER -- "buttons" --> BAR
```

### LLD

How one zoom input becomes a new level and scroll, anchored at the pointer, and how a plain wheel is left alone (D2, D3, D8).

```mermaid
sequenceDiagram
  autonumber
  actor V as Viewer
  participant VP as viewport (sw-crew__scroll)
  participant Z as crew-zoom.ts
  participant L as crewZoom (memory)
  participant SZ as sizer + stage (CSSOM)
  participant LR as zoom live region
  V->>VP: wheel with ctrlKey or metaKey (or pinch, + key, button)
  alt plain wheel (no Ctrl or Cmd)
    VP-->>V: not cancelled, native scroll
  else zoom gesture
    VP->>VP: preventDefault, coalesce into one animation frame
    VP->>Z: zoomAt(s, factor, anchor px, scroll, sizer offset)
    Z-->>VP: s' = clamp(s x factor, 0.25, 2), content point under anchor
    VP->>SZ: stage --sw-zoom = s', sizer width/height = layout x s'
    VP->>VP: scrollLeft/Top = point x s' + offset' - anchor
    VP->>L: set(s')
    L-->>V: toolbar shows round(s' x 100)%
    VP->>LR: announce level (at once for keys and buttons, after the gesture settles for wheel and pinch)
  end
```

The pan state machine: drag, Space plus drag, click suppression, and pinch (D3).

```mermaid
stateDiagram-v2
  [*] --> Idle
  Idle --> Pressed: pointerdown (mouse or pen, button 0) on viewport
  Idle --> SpaceArmed: Space keydown, pointer over viewport, focus not on card, button or text field
  SpaceArmed --> Panning: pointerdown
  SpaceArmed --> Idle: Space keyup
  Pressed --> Panning: moved 4 px or more (pointer captured)
  Pressed --> Idle: pointerup under 4 px, click reaches the card (opens detail or toggles run)
  Panning --> Panning: pointermove, scrollLeft/Top -= delta
  Panning --> Suppress: pointerup or pointercancel
  Suppress --> Idle: next click on the viewport stopped in capture phase
  Idle --> Pinching: second touch pointer down
  Pinching --> Idle: a touch pointer up or pointercancel
```

How a keyboard focus move scrolls the focused card into view without changing the zoom (D6).

```mermaid
flowchart TD
  K["keydown on tree: arrow, Home, End"] --> M["move(key): focus card with preventScroll"]
  T["Tab into tree, Escape back from detail panel"] --> F
  M --> F{"card matches :focus-visible?"}
  F -- "no, mouse focus" --> N["no scroll"]
  F -- yes --> R["reveal: card rect vs viewport rect (screen px)"]
  R --> D{"card fully inside viewport minus 8 px margin?"}
  D -- yes --> N
  D -- no --> S["scroll viewport by the smallest delta; top-left first when the card is larger"]
  S --> P{"card inside the window?"}
  P -- yes --> E["done, zoom unchanged"]
  P -- no --> W["scroll the page by the smallest delta"] --> E
```

How wires and sparks stay on the cards under scale: a measure only on a layout change, stage coordinates, a minimum stroke, and the spark's scaled entry translation (D7).

```mermaid
flowchart TD
  A["layout change: card added or removed, ResizeObserver on stage or card"] --> B["measure() in one animation frame"]
  Z["zoom or pan only"] --> X["no measure: paths are in stage coordinates and scale with the stage"]
  B --> C["s = stage rect width / stage offsetWidth"]
  C --> D["box = (card rect - stage rect) / s - card own translation"]
  D --> E["route wires, set path d in stage coordinates"]
  E --> F["stroke-width = max(token width, 1px / s) so a wire is never under 1 screen px"]
  H["hand-off from MessageStream queue"] --> G["domGeometry.centre: card rect centre - own translation x (rect width / offsetWidth)"]
  G --> I{"centre inside clipping viewport?"}
  I -- yes --> J["spark animates in the fixed layer, viewport px, 12 px dot unscaled"]
  I -- no --> K["hand-off skipped as today"]
```

### User flow

A tech lead watching a large crew moves between the overview, a close look, and keyboard navigation, and ends on a card's detail panel (spec requirements Fit, Zoom, Pan, Focused card kept in view).

```mermaid
flowchart TD
  U["tech lead watches a 20-agent crew"] --> Q{"what do they need?"}
  Q -- "see the whole tree" --> FIT["Fit button"] --> W1["crew shown at the largest level that fits, at most 100%"]
  Q -- "look at one branch" --> ZI["Ctrl/Cmd+wheel or pinch over the branch, or + key or + button"] --> W2["branch enlarged around the pointer"]
  W2 --> PAN["drag, Space+drag, scrollbars, or touch scroll"] --> W3["neighbouring cards in view"]
  Q -- "keyboard only" --> KB["Tab to the tree, arrows, Home, End"] --> W4["focused card scrolled fully into view, zoom kept"]
  W1 --> SEL["click or Enter on a card"]
  W3 --> SEL
  W4 --> SEL
  SEL --> DP["detail panel opens beside the canvas; Escape returns focus to the card"]
  DP --> RESET["0 key or percentage button"] --> W5["back to 100%"]
```

### System flow

A hook event that adds an agent goes through the unchanged server path to the browser, where the new card joins the layout at 100% and the zoom and scroll are kept (D1, D7, spec "Viewport stays stable while the crew changes"). The hook response is untouched.

```mermaid
flowchart LR
  H["hook event, e.g. SubagentStart"] --> R["POST /v1/hooks/claude-code (unchanged)"]
  R --> Q["ingest queue, session goroutine"]
  Q --> S["events.jsonl append"]
  Q --> P["projector Apply"]
  P --> HB["hub, SSE frame on GET /v1/stream"]
  HB --> B["browser live store, State"]
  B --> CV["CrewCanvasView render: new card in stage layout at 100%"]
  CV --> RO["ResizeObserver on stage: sizer height = layout height x s (new)"]
  RO --> MW["wires measured in stage coordinates (changed)"]
  CV --> KEEP["zoom level and scroll kept (new rule)"]
  HR["hook response 200 {} (unchanged, nothing from the zoom)"]
  R --> HR
```

### Data stores

The zoom level and scroll live only in the browser tab's memory. They are never written to storage or the event log and never sent to the server, while the projection still flows in by SSE only (D9).

```mermaid
flowchart LR
  subgraph SERVER["server (unchanged, never sees zoom)"]
    EJ[("events.jsonl")]
    PJ[("in-memory projection")]
  end
  subgraph BROWSER["browser tab"]
    BS[("browser store State (read only here)")]
    ZL[("crewZoom observable, memory only (new)")]
    VS[("viewport scrollLeft/Top, DOM only (new)")]
    TK[("token, memory only (unchanged, ADR-052)")]
  end
  LS[("localStorage: theme, language only (unchanged)")]
  EJ --> PJ -- "SSE /v1/stream" --> BS
  BS --> CANVAS["crew canvas render"]
  ZL --> CANVAS
  VS --> CANVAS
  CANVAS -- "user zoom, pan, fit" --> ZL
  CANVAS -- "user pan, reveal" --> VS
  ZL -. "never written" .-x LS
  ZL -. "never sent" .-x EJ
```

## Risks / Trade-offs

- [The 75vh viewport cap changes the page at 100% for large crews: they now scroll inside the canvas instead of growing the page] → The behaviour is the same for crews that fit. A plain wheel chains to the page at the canvas edge. The user confirms this at review (decision list in the final report). The cap is one CSS value if they prefer another.
- [A pinch on touch may be cancelled by the browser under `touch-action: pan-x pan-y`] → Pinch is best effort. The buttons and keys are the guaranteed path (WCAG 2.5.7). A manual check runs on Android Chrome and iPadOS Safari.
- [Safari `GestureEvent` is non-standard] → It is feature-detected. Without it, Safari still has Ctrl-wheel from a mouse, the buttons, and the keys.
- [A pan that starts on a card swallows the click after it] → Only a press that moved 4 px or more is a pan. Unit and e2e tests pin both paths.
- [Space plus drag versus Space on a focused card] → Space arms pan mode only when focus is not on a card, button, or field. The spec pins the tree meaning.
- [`crew-card-liveliness` reshapes the cards in the same files] → This change lands first and `crew-card-liveliness` rebases onto it. The design depends only on `data-key` and `data-agent-id` and treats the cards as opaque boxes.
- [Sub-pixel blur of text in scaled cards] → Browsers rasterise a scale transform at the final size. No `will-change: transform` is used, because it can freeze a low-resolution layer.
- [Very large crews (over 120 cards use the elbow fallback)] → Zoom adds one CSSOM write per frame and no per-card work. The perf test keeps re-renders and measures pinned.
- [A spark in flight during a zoom ends at the old position] → It lasts at most 700 ms, and the next spark uses the new geometry. This is accepted.

## Migration Plan

- Browser-only and additive: no data, config, API, or projection migration.
- Rollback is a revert of the web files. Nothing persisted depends on the zoom.
- Apply on current `main`. `crew-card-liveliness` rebases onto this change.

## Open Questions

- Native-speaker review of the six Indonesian strings, together with the row 35 review. The keys and the layout do not depend on the wording.

## Accepted defaults (2026-12-10, user applied without override)

Every default this design proposes is accepted: the 25% to 200% range and the step ladder, Ctrl/Cmd+wheel and pinch (a plain wheel never captured), drag and Space+drag pan, the toolbar and the keys `+ - 0`, Fit capped at 100% with no automatic mode, the level in memory only, FR-39, and ADR-078. The Indonesian strings still await native-speaker review.
