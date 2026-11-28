---
name: specwave-design-system
description: Specwave UI rules - design tokens taken from site/index.html, status vocabulary with word plus icon, light/dark themes, accessibility (WCAG 2.2 AA, keyboard, reduced motion), text-only rendering of agent output, i18n en/id, and logo usage. Load before building or reviewing any web/ component or the landing page.
---

# Design system

Sources: `site/index.html` (token source of truth today), `docs/LOGO.md`, `docs/ARCHITECTURE.md` §12,
`docs/TRD.md` FR-80…FR-85, NFR-09, SEC-08, SEC-09.

## Tokens

CSS custom properties on `:root`, dark values under both `@media (prefers-color-scheme: dark)` and
`:root[data-theme="dark"]` (change both together). Families in use:

- Surface/text: `--bg`, `--surface`, `--surface-subtle`, `--border`, `--border-soft`, `--text`,
  `--text-strong`, `--text-muted`, `--text-faint`, `--primary`, `--on-primary`, `--focus`, `--wire`.
- Status: `--status-{run,wait,block,done,fail}` and matching `-bg`.
- Message kinds: `--kind-{brief,report,relay,followup,resume,error}`.
- Agent accents: `--agent-{blue,sky,teal,green,amber,pink,violet,slate}`.
- Scale: `--space-1…10`, `--radius-{xs,sm,md,lg,xl,full}`, `--shadow-{card,pop}`, `--font-sans`
  (Inter), `--font-mono` (JetBrains Mono).

`web/src/tokens.css` is generated from one tokens source; components never use literal colours.
Classes: `sw-` for design-system components.

## Status vocabulary

Agent: `queued`, `running`, `blocked`, `done`, `failed`. Stage: `queued`, `running`, `done`,
`blocked`, `failed`. Note: `queued`, `delivered`, `expired`. Every status shows a **word and an
icon**, never colour alone (FR-85). The word comes from i18n.

## Accessibility

WCAG 2.2 AA contrast, full keyboard operation, visible focus (`--focus`). `prefers-reduced-motion`
disables hand-off sparks; status changes go to an `aria-live` region instead. Axe must report no
serious issues (FR-84).

## Safety

Agent-originated text (briefs, reports, tool output, notes) is rendered as text nodes only — no
`innerHTML`, no `dangerouslySetInnerHTML`, no markdown rendering (SEC-09). CSP:
`default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'`; no inline handlers, no
`eval`, no remote fonts or scripts in the embedded UI (bundle fonts locally).

## i18n

`web/src/i18n/{en,id}.json`, switchable at runtime, `ui.language` = `en | id | auto`. Every
user-visible string goes through i18n, including status words and ARIA labels.

## Logo

Use `assets/logo/*.svg` unchanged: no redraw, recolour, stretch, effects. Lockup by default, mark
where the name is nearby, favicon below 32px. Never next to the OpenSpec logo or implying an official
OpenSpec product.
