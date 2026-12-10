# Proposal

## Why

On 2026-12-10 the maintainer asked that the agent detail section to the right of the crew canvas become a drawer, so the crew canvas can be bigger and roomier. Today the detail panel is a permanent 340 px column beside the canvas (`.sw-crew` grid, `Region id="detail"`, region 06). Until a card is chosen it only shows an empty state, yet it takes about a quarter of the crew row. The sibling changes `crew-card-liveliness`, `crew-canvas-zoom`, and `crew-command-wires` make the cards richer and larger, so the width is needed more than ever.

## What Changes

- **The detail panel becomes a drawer.** Choosing a card (click, Enter, or Space) opens a right-side drawer over the crew canvas. It holds the same content as today (role, model, change, parent, timing, tasks, token usage, worktree, run list, note composer and pause, latest messages).
- **Non-modal on wide screens.** The canvas stays usable behind it: choosing another card updates the drawer, and the zoom, pan, and tree keys keep working. The drawer overlays the canvas area only, so the zoom toolbar and the command band stay uncovered.
- **No reserved column.** The "No agent selected" empty state is removed. With nothing chosen the canvas spans the full width of the crew region (no 340 px column and no gap).
- **Close and focus.** A close button and Escape (from inside the drawer or the card tree) close it, and focus returns to the card that opened it. Choosing the open card again keeps it open. Opening by keyboard moves focus into the drawer.
- **The drawer never hides the focused card.** While it is open, the canvas can scroll its last cards clear of the drawer, and keyboard focus scrolls a card into the free part (WCAG 2.4.11).
- **Sheet on narrow screens.** At 560 px and below, the drawer is a full-width modal sheet: the rest of the page is inert while it is open, and Escape or the close button return to the card.
- **A bigger canvas.** Besides the freed width, the crew canvas gets a minimum height of 24 rem when it holds agents and a larger cap (85% of the window height, up from the 75% that `crew-canvas-zoom` adds), and more inner padding.
- **Motion.** The drawer slides in for 160 ms (transform only). With `prefers-reduced-motion: reduce` it appears at once. Closing is instant.
- **Region numbering.** The detail panel is no longer a numbered region: the message stream becomes region 06 and the drawer carries no number.
- **State.** Whether the drawer is open, and for which card, lives in browser memory only (not the URL or storage). A reload starts closed.
- **Strings.** `detail.empty` and `detail.hint` are removed in both languages. No new string is needed; `detail.title` is the drawer's visible label.
- No server, API, event kind, projection, config key, or dependency changes.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `crew-canvas`:
  - MODIFIED "Agent detail panel": the panel is a right-side, non-modal drawer opened on demand (FR-35).
  - ADDED "Detail drawer takes no space until opened", "Detail drawer closes and returns focus", "Detail drawer never hides the focused card", "Detail drawer on a narrow screen", "Detail drawer is a named dialog", "Detail drawer opens without motion when reduced motion is preferred", "Roomier crew canvas", and "Detail drawer state kept in memory only".
- `dashboard-shell`: MODIFIED "Layout regions": the agent detail panel is no longer one of the always-present regions; it is a drawer that opens from the crew canvas (FR-80).

## Impact

- **Roadmap:** row 59, wave 6 UI follow-ups after rows 55 to 58, listed after row 58 in `openspec/ROADMAP.md`.
- **Owner:** `specwave-frontend`. Helpers: `specwave-qa-engineer` (stage 4 Playwright + axe spec, stage 5 gate), `specwave-docs-keeper` (Documentation group). Not SEC: no hook endpoint, auth, approval, steering, pause, redaction, export content, or launcher changes (the note composer and pause controls move with the content; their calls are unchanged).
- **Depends on:** builds on the merged 56 `crew-card-liveliness` (head and sub-cards, #96) and 57 `crew-canvas-zoom` (zoom viewport, #89), 55 `show-agent-models` (archived, #88), and on 58 `crew-command-wires` (command panel, wire walk), which is in progress (ordering only: shared `CrewCanvas.tsx`, `crew.css`, `AgentDetail.tsx`). This change sits one commit above 58's branch. Built on archived `add-crew-canvas`, `add-web-ui-shell`, `add-steer-composer-ui`, `add-ui-i18n`, `add-worktree-labels`, `add-workflow-runs`, and `add-html-export` (the export page renders the same app).
- **Covers (TRD):** FR-35 (amended: detail drawer), FR-80 (amended: no always-present detail region), FR-84, FR-85, NFR-09, SEC-09 (text only, relied on), SEC-08 (no inline style; relied on). No new FR id.
- **Affected paths (ARCHITECTURE §4):** `web/src/components/CrewCanvas.tsx`, `AgentDetail.tsx`, `Region.tsx` (the `aside` option goes), `MessageStream.tsx` (index 06), `crew.css`, `shell.css`; `web/src/i18n/{en,id}.json`; unit tests `CrewCanvas*.test.tsx`, `AgentDetail.test.tsx`, `App*.test.tsx`, `keyboard.test.tsx`, `crew-strings.test.ts`; e2e specs listed in design (D11). Nothing under `internal/` and no `testdata/sessions` change.
- **Documents:**
  - `docs/TRD.md` FR-35 and FR-80 text amended.
  - `docs/ARCHITECTURE.md` §12 (the Layout bullet, the `AgentDetail.tsx` and `CrewCanvas.tsx` file notes, region numbering) and a new ADR-080 row in §16.
  - `README.md` Crew feature line (mirrors TRD §3.1).
  - `.claude/skills/specwave-design-system/SKILL.md` (its `aside` for the agent detail panel line becomes the dialog drawer).
  - `docs/RESEARCH.md`, `docs/LOGO.md`, `docs/CONFIG.md`, `CLAUDE.md`: none (the docs-keeper verifies; CLAUDE.md names no detail region).
- **ADR:** ADR-080 "Agent detail as an on-demand drawer" is planned (a settled layout region of FR-80 becomes an overlay, with a native `dialog` element in two modes). The user accepted the design defaults on 2026-12-10 ("apply all").
- **Out of scope:** card content and zoom (rows 56, 57), the command band (58), model id text (55), a resizable or docked drawer, any URL deep link to a card, and the site prototype `site/index.html`.
- **Settled constraints:** none contradicted. No endpoint, config key, event kind, or CLI command is added, so no user question is blocking; the defaults in design D1 to D10 were accepted on 2026-12-10.
