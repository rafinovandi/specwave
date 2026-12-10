---
name: specwave-design-system
description: Specwave UI rules - design tokens from web/tokens/tokens.json (extracted from the site/index.html prototype), status vocabulary with word plus icon, light/dark themes, accessibility (WCAG 2.2 AA, keyboard, reduced motion), text-only rendering of agent output, CSP-safe bundle and self-hosted fonts, i18n en/id, and logo usage. Load before building or reviewing any web/ component or the landing page.
---

# Design system

Sources: `web/tokens/tokens.json` (token source of truth), `site/index.html` (prototype the tokens
were extracted from), `docs/LOGO.md`, `docs/ARCHITECTURE.md` §11 and §12, `docs/TRD.md`
FR-80…FR-85, NFR-09, SEC-08, SEC-09.

## Tokens

`web/tokens/tokens.json` is the single source. `pnpm --dir web tokens` (also the first step of
`pnpm --dir web build`) generates `web/src/tokens.css`: CSS custom properties on `:root`, dark values
under both `@media (prefers-color-scheme: dark)` and `:root[data-theme="dark"]`, both rendered from
one list. Edit `tokens.json`, never `tokens.css`; `lint` and `test` fail when `tokens.css` is stale.
`pnpm --dir web tokens:diff-prototype` compares the result with `site/index.html`; when a value
changes on purpose, change the prototype's two dark blocks together. Families in use:

- Surface/text: `--bg`, `--surface`, `--surface-subtle`, `--border`, `--border-soft`, `--text`,
  `--text-strong`, `--text-muted`, `--text-faint`, `--primary`, `--on-primary`, `--focus`, `--wire`.
- Status: `--status-{run,wait,block,done,fail}` and matching `-bg`.
- Message kinds: `--kind-{brief,report,relay,followup,resume,error}`.
- Agent accents: `--agent-{blue,sky,teal,green,amber,pink,violet,slate}`.
- Scale: `--space-1…10`, `--radius-{xs,sm,md,lg,xl,full}`, `--shadow-{card,pop}`, `--font-sans`
  (Inter), `--font-mono` (JetBrains Mono).

Components never use literal colours: `pnpm --dir web lint` (in-repo `web/scripts/lint-lib.mjs`,
no stylelint) fails on hex, `rgb()`, `hsl()`, `oklch()`, named colours and the like in any
`web/src` stylesheet except `tokens.css`. Classes: `sw-` for design-system components.

**`--text-faint` is below 4.5:1** (about 3.2:1 light, 3.8–4.4:1 dark) and must never be used for
text, including placeholder or hint text. Use `--text-muted` for secondary text. The token contrast
test (`web/scripts/tokens.test.mjs`) lists the text and status pairs that must reach 4.5:1 and the
focus ring pairs that must reach 3:1; add a pair there when a component uses a new one.

## Shell

Shipped by `add-web-ui-shell` (`web/src/components/`): `App` (the six FR-80 regions), `Header`
(mark, name, connection indicator, language switcher, theme toggle, view toggle), `Region` (landmark labelled by its heading; `nav` for the change
switcher, no region for the agent detail, which is a `dialog` drawer opened from the crew canvas, ADR-080), `EmptyState`, `ThemeToggle`; `add-ui-live-state` adds `ConnectionIndicator`; `add-stage-pipeline-ui` adds `StagePipeline` (eight stages, status word + icon, `aria-current="step"`), `OpenSpecNotice`, and the shared selection (`state/selection.ts`, browser memory only, never the URL fragment), written by
`ChangeSwitcher` (listbox, arrows, Enter, type-ahead); `add-change-board` adds `ViewToggle` (crew or board view, in
memory only, `state/view.ts`), `ChangeBoard` (four labelled lanes from the pure `laneOf` in `state/lanes.ts`, archived
collapsed past 10) and `ChangeCard` (titles as text nodes); `add-message-stream` adds `MessageStream` (newest first,
at most 150 in the DOM) and `HandoffSpark` (queued hand-offs played one at a time inside the crew stage, walking the drawn wires card by card and
lighting each card reached; under reduced motion announced instead); `crew-command-wires` adds `CommandPanel` (the latest
prompt as a text node and the agents it started, status as word and icon; `state/command.ts`, memory only); `add-approval-inbox-ui` adds `ApprovalInbox` (pending cards, Approve, inline Deny reason, decided list),
`AgentText` (bidi and format controls shown as visible U+ escapes, SEC-09), `RequestBadge`, and `state/approval.ts`
(bearer header only); `add-worktree-labels` adds `WorktreeLabel` (short path, branch, the word "removed"; full path in
the accessible name); `add-steer-composer-ui` adds `SteerComposer` and `SteerCardBadges`; `add-session-replay` adds
`ReplayControls` (speeds, pause, scrub; playback state as word and icon); `add-html-export` adds `ExportNotice`
(redacted or with content, word and icon); `add-ui-i18n` adds `LanguageSwitcher`. Reuse `Region` and
`EmptyState` for new regions rather than new wrappers.

## Theme

System `prefers-color-scheme` by default; the manual override is stored under `localStorage` key
`specwave.theme` (`light` or `dark`) and applied as `data-theme` on `<html>` by `main.tsx`, the first
module in `<head>` (CSP forbids an inline script). With `specwave.lang` it is the only browser storage the UI uses:
never store the token, session data, or agent text. The toggle's accessible name carries the state
word ("Theme: Light" / "Theme: Dark").

## Status vocabulary

Agent: `queued`, `running`, `blocked`, `done`, `failed`, and `paused` (not a status value: the badge shows from the agent's `paused` flag on a queued or running agent, set by `agent.pause` and cleared by `agent.resume`, `agent.stop`, or `session.end`, FR-6C, ADR-053), and `unknown` (a workflow run with no end signal, FR-36; badge word and icon, `status.unknown`). Stage: `queued`, `running`, `done`,
`blocked`, `failed`. Note: `queued`, `delivered`, `expired`, `withdrawn`. Approval (`RequestBadge`): `Waiting for you`, `Approved`, `Denied`,
`Expired, sent to terminal` (`status.requestExpired`, not the note's `status.expired`), `Released, sent to terminal`, `Already resolved`, `No longer waiting`,
`Closed`; each kind has its own icon shape. Every status shows a **word and an
icon**, never colour alone (FR-85). The word comes from i18n.

Connection (`ConnectionIndicator`, FR-83): `Connected` (check), `Reconnecting` (turning arrows;
`loading` and `resyncing` also show this), `Offline` (slashed circle; a hint line says what to do).
It is a focusable `role="status"` with `aria-live="polite"` whose accessible name carries the word
("Connection: Connected"). Tab order: connection indicator, theme toggle, then the empty-state
controls in reading order. Strings are `conn.*` in `en.json` and `id.json`.

Peak context meter (`ContextMeter`, `meterLevel` in `meter.ts`, FR-51): labelled "Peak context", hidden when
there is no data; `ok` below 80%, `warning` from 80%, `critical` from 95% (whole-number comparison), and
`unknown` when the window is 0, which shows the token count without a percentage. Warning and critical
carry a word and an icon. Crew canvas (`add-crew-canvas`): an ARIA tree, one tab stop, `StatusBadge`
for every status, agent text as text nodes. Running cards (`crew-card-liveliness`, ADR-077): CSS only on
`opacity` and `transform` under `[data-status="running"]` (twinkling mark, `StatusBadge` `spin` ring beside the
unchanged icon, a band behind the activity), all `animation-name: none` and ring/band hidden under reduced
motion; the heading counts use the status words ("N running · N blocked · N agents", plain text, not live);
a card shows files, change tasks, and the last message to the agent as text nodes; a run group is a head card
with a `RunCard` sub-card per run (newest 6, `treeitem` one level down). Workflow run card (`add-workflow-runs`): `WorkflowCard` keyed `wf:<run id>`,
name, status badge, member count, members beneath it (dashed wire when `inferred`), Enter/Space toggles
them, no motion under reduced motion. Strings are `status.*`, `crew.*`, `card.*`, `meter.*`,
`detail.*`, `workflow.*`, `crew.zoom.*`, `crew.count.*` in both catalogs.
Crew canvas zoom (`crew-canvas-zoom`, FR-39, ADR-078): a CSS transform on the stage inside a native scroll
viewport, laid out at 100%; 25-200% by Ctrl/Cmd+wheel or pinch around the pointer (a plain wheel is never
captured), pan by drag, Space+drag, scrollbars, touch; the `CanvasZoomBar` group (-, level that resets to
100%, +, Fit) and the keys `+ - 0` inside the canvas; the level is memory only (`state/view.ts`).

## Accessibility

WCAG 2.2 AA contrast, full keyboard operation, visible focus (global `:focus-visible` outline in
`--focus`). A global `prefers-reduced-motion: reduce` rule zeroes transitions and animations, which
also disables the hand-off walk and the card glow, and the command panel shows its final frame; hand-offs (starts and
finishes included) and status changes go to an `aria-live` region instead. Prompt text is a text node only (SEC-09). Axe must report
no serious issues (FR-84); every drag has a non-drag alternative (WCAG 2.5.7) and zoom and pan never animate (NFR-09); `web/e2e` runs Playwright + axe against `specwave serve`.

## Safety

Agent-originated text (briefs, reports, tool output, notes) is rendered as text nodes only — no
`innerHTML`, no `dangerouslySetInnerHTML`, no markdown rendering (SEC-09). CSP:
`default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'`, sent with
`X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer` by `internal/web`. No inline
scripts, styles, or handlers, no `eval`, no `data:` assets (Vite `assetsInlineLimit: 0`), no remote
fonts or scripts. Fonts are self-hosted in `web/public/fonts` (Inter and JetBrains Mono Latin
subsets, OFL, under 300 KB total); `lint` and the build's dist check enforce all of this.

**Export page (ADR-061, user decision 2026-12-02).** The HTML export (`web/export.html`,
`src/export.tsx`) opens from `file://`, which sends no headers, so its CSP is a
`<meta http-equiv="Content-Security-Policy">` tag: `default-src 'none'`, `script-src` exactly the
SHA-256 hash of its one inlined script, `style-src` the hash of its inlined styles, `img-src data:`
(the logo). Never `'unsafe-inline'` or another script source. The events sit in a
`<script type="application/json">` data block, never executed. `scripts/build-export.mjs` refuses
a page with more than one executable script or a hash that does not match. The export uses the
system font stack (no bundled fonts) and requests nothing. The served UI keeps `script-src 'self'`.
A component used by the export shows content state as a word and an icon (`ExportNotice`).

## i18n

`web/src/i18n/{en,id}.json`, one flat key file per language. Every user-visible string goes through
`t(key, {slot})` or `tn(base, n)` (plurals `base.one`/`base.other`), including status words and ARIA
labels; `formatNumber`, `formatDateTime`, `formatRelativeTime` format values in the active language.
`pnpm --dir web lint` fails on a key in one file only, a `{slot}` mismatch, a literal in JSX text or in
`alt`/`title`/`aria-label`/`placeholder`, an unknown `t()` key, and `Intl`/`toLocale*String` outside
`i18n/`. Agent text is never looked up. Start language: stored choice (`localStorage` `specwave.lang`,
the second storage key after `specwave.theme`), else `ui.language`, else `auto` (first browser language
that is `en` or `id`), else English. `ui.language` arrives with each `/v1/state` snapshot (`stream.ts` `onSettings`, then `live.ts` calls `setConfiguredLang`). The header `LanguageSwitcher` shows the codes EN and ID with full accessible names ("EN: English") and calls `chooseLang`; `App` calls
`useLang()`, and a component that skips re-rendering must call it too. `StatusBadge` shows the
translated status word beside its icon (never colour alone); stage ids stay untranslated. Terblokir, Antre, and Kedaluwarsa await native-speaker review before v0.1.0.

## Logo

Use `assets/logo/*.svg` unchanged (imported through the `@logo` alias): no redraw, recolour,
stretch, effects. Lockup by default, mark where the name is nearby, favicon below 32px. Never next to
the OpenSpec logo or implying an official OpenSpec product.
