// Browser check for the crew-canvas capability (OpenSpec change
// add-crew-canvas). One test per scenario of
// openspec/changes/add-crew-canvas/specs/crew-canvas/spec.md, titled
// "crew-canvas › <scenario>"; each WHEN/THEN is a step with a full-page
// screenshot, and every view gets an axe scan (FR-84). Projects: 1280 and
// 400, light and dark, plus a reduced-motion project for the @motion tests.
//
// Data: `specwave demo` and `specwave replay` are not built yet, so each test
// opens a recorded session (support/crew-sessions.ts: fixed ULIDs and
// timestamps) that the real `serve` folds with the Go projector and streams;
// nothing is mocked between the binary and the page. The WHEN step of each
// scenario reads the condition from the server's own GET /v1/state. Tests that
// change the session (Markup in activity, Reduced motion) post recorded Claude
// Code hook payloads (testdata/hooks/claude-code/2.1.332) to a server of their
// own, through the real adapter and pipeline.
//
// Selection (add-stage-pipeline-ui): the canvas shows the change selected in
// the switcher, the orchestrator and that change's crew; until the user picks,
// the change with the most recent activity (fix-login in the full session).
// Each test on the full session first picks the change it is about with a
// click on the switcher, as a viewer would. Agents with no change show under
// every entry, in the trailing Unassigned group, and alone under the
// switcher's "Unassigned" entry (user decision 2026-12-02, FR-33).
//
// Not in e2e (covered by component tests):
// - The paused badge (FR-85 lists it): no projection rule sets `paused` until
//   add-soft-pause; StatusBadge.test.tsx and AgentCard.test.tsx check its word
//   and icon. The five projected statuses are checked here (Blocked agent).
// - meterLevel at exactly 80% and 95%: meter.test.ts (boundaries 79/80/94/95%).
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page, TestInfo } from '@playwright/test';
import {
  CHANGE,
  FANOUT_ROLES,
  FULL,
  MARKUP_MESSAGE,
  OTHER_CHANGE,
  fanoutSession,
  fullSession,
  serveRecorded,
  type AgentRef,
  type Served,
  type SessionLog,
} from '../support/crew-sessions';
import { test as base, expect, settle } from '../support/fixtures';
import { outRoot, repoRoot } from '../support/server';

const en = JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Record<string, string>;
const msg = (k: string): string => {
  const v = en[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};
/** msg(k) with each {name} filled, as the components' fmt() does. */
const fill = (k: string, vars: Record<string, string | number>): string => msg(k).replace(/\{(\w+)\}/g, (m, n: string) => (Object.hasOwn(vars, n) ? String(vars[n]) : m));

const OUT = outRoot('add-crew-canvas');
const HOOKS = join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332');
const slug = (s: string): string => s.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 40);

// ---------------------------------------------------------------- fixtures

type TestFixtures = { fresh: Served };
type WorkerFixtures = { fanout: Served; full: Served };

const test = base.extend<TestFixtures, WorkerFixtures>({
  // Read-only tests share one server per worker for each recorded session.
  fanout: [
    async ({}, use, w) => {
      const s = await serveRecorded(join(OUT, 'servers', `w${w.workerIndex}-${w.project.name}-fanout`), fanoutSession());
      await use(s);
      await s.stop();
    },
    { scope: 'worker' },
  ],
  full: [
    async ({}, use, w) => {
      const s = await serveRecorded(join(OUT, 'servers', `w${w.workerIndex}-${w.project.name}-full`), fullSession());
      await use(s);
      await s.stop();
    },
    { scope: 'worker' },
  ],
  // A test that changes the session gets the full session on a server of its own.
  fresh: async ({}, use, info) => {
    const s = await serveRecorded(join(OUT, 'servers', `${info.project.name}-${slug(info.title)}`), fullSession());
    await use(s);
    await s.stop();
  },
});

// ------------------------------------------------------------------ server

interface AgentState {
  id: string;
  type: string;
  model: string;
  parent_id: string;
  parent_source: string;
  change_id: string;
  status: string;
  activity: string;
  peak_context: number;
  context_window: number;
  runs: number;
  group: string;
  started_at: string | null;
  ended_at: string | null;
}
interface ServerState {
  session: { id: string };
  agents: Record<string, AgentState>;
  groups: Record<string, { id: string; agents: string[]; runs: number; latest: string }>;
  requests: Record<string, { agent_id: string; status: string }>;
  changes: Record<string, { completed_tasks: number; total_tasks: number }>;
  cursor: string;
}

/** GET /v1/state as the dashboard reads it: the server's projection of its current session. */
async function serverState(s: Served): Promise<ServerState> {
  const res = await fetch(`${s.origin}/v1/state`, { headers: { authorization: `Bearer ${s.token}` } });
  expect(res.status, 'GET /v1/state').toBe(200);
  const st = (await res.json()) as ServerState;
  expect(st.session.id, 'the recorded session is current').toBe(s.session);
  return st;
}

/** Posts a recorded hook payload, with fields replaced, as Claude Code's HTTP hook would (FR-10). */
async function postHook(s: Served, fixture: string, set: Record<string, unknown>): Promise<void> {
  const body = { ...(JSON.parse(readFileSync(join(HOOKS, `${fixture}.json`), 'utf8')) as Record<string, unknown>), session_id: s.session, ...set };
  const res = await fetch(`${s.origin}/v1/hooks/claude-code`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) });
  expect(res.status, `POST ${fixture}`).toBe(200);
  const text = await res.text();
  if (text !== '') expect(JSON.parse(text), `${fixture} answer is a JSON object`).toEqual(expect.any(Object));
}

/** Polls the server's projection until `ok` holds for it. */
async function untilState(s: Served, what: string, ok: (st: ServerState) => boolean): Promise<ServerState> {
  let last: ServerState | undefined;
  await expect
    .poll(async () => {
      last = await serverState(s);
      return ok(last);
    }, { message: what, timeout: 15_000 })
    .toBe(true);
  return last!;
}

/** The time a log recorded for an agent's first spawn, as the panel shows it (UTC, 24 hour). */
function spawnClock(log: SessionLog, agent: string, which: 'first' | 'last' = 'first'): string {
  const ts = log.events
    .filter((e) => e.kind === 'agent.spawn' && (e.agent as AgentRef | undefined)?.id === agent)
    .map((e) => String(e.ts));
  const iso = which === 'first' ? ts[0] : ts[ts.length - 1];
  if (iso === undefined) throw new Error(`no spawn of ${agent}`);
  return new Intl.DateTimeFormat('en-US', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false, timeZone: 'UTC' }).format(new Date(iso));
}

function stopClock(log: SessionLog, agent: string): string {
  const e = log.events.filter((x) => x.kind === 'agent.stop' && (x.agent as AgentRef | undefined)?.id === agent).pop();
  if (e === undefined) throw new Error(`no stop of ${agent}`);
  return new Intl.DateTimeFormat('en-US', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false, timeZone: 'UTC' }).format(new Date(String(e.ts)));
}

// -------------------------------------------------------------------- page

const cards = (page: Page) => page.getByTestId('agent-card');
const card = (page: Page, key: string) => page.locator(`[data-testid="agent-card"][data-key="${key}"]`);
const wire = (page: Page, to: string) => page.locator(`path[data-testid="wire"][data-to="${to}"]`);
const panel = (page: Page) => page.getByTestId('agent-detail');
const tree = (page: Page) => page.getByRole('tree', { name: msg('crew.tree') });

/**
 * Closes the detail drawer when it is the modal sheet (560 px or less, agent-detail-drawer, ADR-080): the cards
 * behind a sheet are inert, so the viewer closes it with Escape before choosing another. A wide, non-modal drawer
 * stays open and the next card click switches it.
 */
async function closeSheet(page: Page): Promise<void> {
  if ((await panel(page).count()) > 0 && (await panel(page).getAttribute('data-mode')) === 'sheet') {
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
  }
}

/**
 * Opens the dashboard with the server's token, picks `change` in the switcher
 * when given ("" is Unassigned; the canvas shows the selected change), and
 * waits for `n` cards with every wire drawn (geometry is checked by the wire
 * scenarios).
 */
async function openCanvas(page: Page, s: Served, n: number, change?: string): Promise<void> {
  const res = await page.goto(s.url);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  if (change !== undefined) {
    const option = page.locator(`[data-testid="change-option"][data-change="${change}"]`);
    await option.click();
    await expect(option).toHaveAttribute('aria-selected', 'true');
  }
  await expect(cards(page)).toHaveCount(n, { timeout: 15_000 });
  await expect
    .poll(async () => (await readWires(page)).every((w) => w.len > 0), { message: 'every wire has a path', timeout: 10_000 })
    .toBe(true);
  await settle(page);
}

interface WireInfo {
  from: string;
  to: string;
  link: string;
  dashAttr: string | null;
  dash: string;
  d: string;
  len: number;
  /** Distance from the path's ends to the parent's bottom centre and the child's top centre, in CSS px. */
  startOff: number;
  endOff: number;
  /** Sample points along the path (10%..90%) that fall inside a card other than its two ends. */
  hidden: number;
  /** The wire paints with a visible stroke. */
  stroke: string;
  opacity: string;
}

/** Every wire, with its ends compared to the measured card boxes in viewport coordinates. */
function readWires(page: Page): Promise<WireInfo[]> {
  return page.evaluate(() => {
    const cardEls = [...document.querySelectorAll<HTMLElement>('[data-testid="agent-card"]')];
    const box = (k: string) => cardEls.find((c) => c.dataset.key === k)?.getBoundingClientRect();
    const dist = (a: { x: number; y: number }, b: { x: number; y: number } | null) => (b === null ? Infinity : Math.hypot(a.x - b.x, a.y - b.y));
    return [...document.querySelectorAll<SVGPathElement>('path[data-testid="wire"]')].map((p) => {
      const ctm = p.getScreenCTM();
      const d = p.getAttribute('d') ?? '';
      const len = d === '' ? 0 : p.getTotalLength();
      const at = (f: number) => {
        const q = p.getPointAtLength(len * f);
        const m = ctm === null ? q : new DOMPoint(q.x, q.y).matrixTransform(ctm);
        return { x: m.x, y: m.y };
      };
      const a = box(p.dataset.from ?? '');
      const b = box(p.dataset.to ?? '');
      const others = cardEls.filter((c) => c.dataset.key !== p.dataset.from && c.dataset.key !== p.dataset.to);
      const hidden =
        len === 0
          ? 0
          : [0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9]
              .map(at)
              .filter((s) => others.some((c) => {
                const r = c.getBoundingClientRect();
                return s.x > r.left + 1 && s.x < r.right - 1 && s.y > r.top + 1 && s.y < r.bottom - 1;
              })).length;
      const cs = getComputedStyle(p);
      return {
        from: p.dataset.from ?? '',
        to: p.dataset.to ?? '',
        link: p.dataset.link ?? '',
        dashAttr: p.getAttribute('stroke-dasharray'),
        dash: cs.strokeDasharray,
        d,
        len,
        startOff: len === 0 ? Infinity : dist(at(0), a === undefined ? null : { x: a.left + a.width / 2, y: a.bottom }),
        endOff: len === 0 ? Infinity : dist(at(1), b === undefined ? null : { x: b.left + b.width / 2, y: b.top }),
        hidden,
        stroke: cs.stroke,
        opacity: cs.opacity,
      };
    });
  });
}

const joins = (w: WireInfo): boolean => w.len > 0 && w.startOff <= 1.5 && w.endOff <= 1.5;

/**
 * The wires to `keys` (every wire when omitted), once every animation has
 * ended, run from the parent card's bottom centre to the child card's top
 * centre as the cards stand now (within 1.5 px), with a visible stroke, and no
 * part of them runs under another card: a wire hidden under a card leaves
 * visible pieces that join the wrong cards. Soft, so every wire that breaks a
 * rule is listed and the scenario's other checks still run.
 */
async function expectWiresConnect(page: Page, keys?: readonly string[]): Promise<WireInfo[]> {
  await settle(page);
  const pick = (ws: WireInfo[]) => (keys === undefined ? ws : ws.filter((w) => keys.includes(w.to)));
  let last = pick(await readWires(page));
  // A layout change is re-measured in the next frame; give it a moment before judging.
  for (const deadline = Date.now() + 3_000; Date.now() < deadline && !last.every(joins); ) {
    await page.waitForTimeout(100);
    last = pick(await readWires(page));
  }
  if (keys !== undefined) expect(last.map((w) => w.to).sort(), 'wires to the cards checked').toEqual([...keys].sort());
  for (const w of last) expect(w.stroke, `wire to ${w.to} has a stroke`).not.toBe('none');
  expect
    .soft(
      last.filter((w) => !joins(w)).map((w) => `${w.from} -> ${w.to}: starts ${w.startOff.toFixed(1)} px from the parent's bottom centre, ends ${w.endOff.toFixed(1)} px from the child's top centre`),
      'wires start and end on their cards (within 1.5 px)',
    )
    .toEqual([]);
  expect
    .soft(
      last.filter((w) => w.hidden > 0).map((w) => `${w.from} -> ${w.to}: ${w.hidden} of 9 points along it lie under another card`),
      'no wire runs under another card',
    )
    .toEqual([]);
  return last;
}

/** The detail panel's rows as label -> text. */
async function detailRows(page: Page): Promise<Record<string, string>> {
  return panel(page).evaluate((el) => {
    const out: Record<string, string> = {};
    for (const dt of el.querySelectorAll('dl > dt')) {
      const dd = dt.nextElementSibling;
      out[dt.textContent?.trim() ?? ''] = (dd?.textContent ?? '').replace(/\s+/g, ' ').trim();
    }
    return out;
  });
}

/** Tab from the top of the page until a card of the tree has focus (the tree is one tab stop). */
async function tabIntoTree(page: Page): Promise<string> {
  await page.locator('body').focus();
  for (let i = 0; i < 80; i++) {
    await page.keyboard.press('Tab');
    const key = await page.evaluate(() => {
      const a = document.activeElement as HTMLElement | null;
      return a?.getAttribute('role') === 'treeitem' ? (a.dataset.key ?? '') : null;
    });
    if (key !== null) return key;
  }
  throw new Error('Tab never reached the crew tree');
}

const focusedKey = (page: Page) => page.evaluate(() => (document.activeElement as HTMLElement | null)?.dataset.key ?? null);

/** Presses `key` until focus reaches the card `target` (arrow navigation only). */
async function arrowTo(page: Page, target: string, key = 'ArrowDown', max = 40): Promise<void> {
  for (let i = 0; i < max && (await focusedKey(page)) !== target; i++) await page.keyboard.press(key);
  expect(await focusedKey(page), `focus reached ${target} with ${key}`).toBe(target);
}

interface AxItem {
  key: string;
  name: string;
  description: string;
  level: number;
  focusable: boolean;
}

/** The tree items as Chromium exposes them to assistive technology (CDP accessibility tree). */
async function axTreeItems(page: Page): Promise<AxItem[]> {
  const cdp = await page.context().newCDPSession(page);
  try {
    await cdp.send('DOM.getDocument', { depth: -1 });
    await cdp.send('Accessibility.enable');
    const { nodes } = await cdp.send('Accessibility.getFullAXTree');
    const out: AxItem[] = [];
    for (const n of nodes) {
      if (n.ignored || n.role?.value !== 'treeitem' || n.backendDOMNodeId === undefined) continue;
      const { object } = await cdp.send('DOM.resolveNode', { backendNodeId: n.backendDOMNodeId });
      const r = await cdp.send('Runtime.callFunctionOn', { objectId: object.objectId!, functionDeclaration: 'function () { return this.dataset.key || ""; }', returnByValue: true });
      const prop = (name: string) => n.properties?.find((p) => p.name === name)?.value.value as unknown;
      out.push({
        key: String(r.result.value),
        name: String(n.name?.value ?? ''),
        description: String(n.description?.value ?? ''),
        level: Number(prop('level') ?? 0),
        focusable: prop('focusable') === true,
      });
    }
    return out;
  } finally {
    await cdp.detach();
  }
}

/** The status badge of a card: its word, its icon's markup, and whether the icon shows. */
async function badgeOf(c: Locator): Promise<{ word: string; icon: string; status: string }> {
  const b = c.locator('.sw-agent__state [data-testid="status-badge"]');
  await expect(b.locator('svg.sw-icon')).toBeVisible();
  return b.evaluate((el) => ({
    word: el.querySelector('.sw-status__word')?.textContent ?? '',
    icon: el.querySelector('svg')?.innerHTML ?? '',
    status: (el as HTMLElement).dataset.status ?? '',
  }));
}

/**
 * Text placed straight on the canvas background (not inside a card or a
 * section with its own opaque background), with its worst contrast against
 * every colour of that background: axe reports such text as "incomplete"
 * because the canvas background is a gradient (see the shell spec).
 */
function canvasTextContrast(page: Page) {
  return page.evaluate(() => {
    const parse = (c: string): [number, number, number, number] | null => {
      const m = c.match(/rgba?\(([^)]+)\)/);
      if (!m) return null;
      const p = m[1]!.split(/[ ,/]+/).filter(Boolean).map(Number);
      return [p[0]!, p[1]!, p[2]!, p[3] ?? 1];
    };
    const lum = ([r, g, b]: number[]) => {
      const f = (v: number) => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * f(r!) + 0.7152 * f(g!) + 0.0722 * f(b!);
    };
    const ratio = (a: number[], b: number[]) => {
      const [x, y] = [lum(a), lum(b)].sort((m, n) => n - m) as [number, number];
      return (x + 0.05) / (y + 0.05);
    };
    const canvas = document.querySelector<HTMLElement>('.sw-canvas');
    if (!canvas) return { rows: [], opaque: 0 };
    const cs = getComputedStyle(canvas);
    const base = parse(cs.backgroundColor)!;
    const stops = [base, ...[...cs.backgroundImage.matchAll(/rgba?\([^)]+\)/g)].map((m) => parse(m[0])!)].map((c) => (c[3] === 0 ? base : c));
    const rows: { text: string; worst: number; need: number }[] = [];
    let opaque = 0;
    const walker = document.createTreeWalker(canvas, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const el = n.parentElement;
      if (!el || !n.textContent?.trim()) continue;
      const ecs = getComputedStyle(el);
      if (ecs.visibility === 'hidden' || ecs.display === 'none' || el.closest('.sw-vh')) continue;
      let own = false;
      for (let a: HTMLElement | null = el; a && a !== canvas; a = a.parentElement) {
        const bg = parse(getComputedStyle(a).backgroundColor);
        if (bg && bg[3] > 0) own = true;
      }
      if (own) {
        opaque += 1;
        continue;
      }
      const fg = parse(ecs.color)!;
      const size = parseFloat(ecs.fontSize);
      const large = size >= 24 || (size >= 18.66 && Number(ecs.fontWeight) >= 700);
      rows.push({ text: n.textContent.trim(), worst: Math.round(Math.min(...stops.map((s) => ratio(fg, s))) * 100) / 100, need: large ? 3 : 4.5 });
    }
    return { rows, opaque };
  });
}

/**
 * Records, for every card and wire the moment it is inserted, its computed
 * animation and transition and the animations it runs, plus whether reduced
 * motion was preferred then (Reduced motion scenario).
 */
async function probeMotion(page: Page): Promise<void> {
  await page.addInitScript(() => {
    type Rec = { what: string; key: string; reduce: boolean; animationName: string; animationDuration: string; transitionDuration: string; anims: { type: string; name: string; state: string; duration: number }[] };
    const recs: Rec[] = [];
    (window as unknown as { __motion: Rec[] }).__motion = recs;
    const record = (el: Element, what: string) => {
      const cs = getComputedStyle(el);
      recs.push({
        what,
        key: (el as HTMLElement).dataset.key ?? (el as SVGElement).dataset.to ?? '',
        reduce: matchMedia('(prefers-reduced-motion: reduce)').matches,
        animationName: cs.animationName,
        animationDuration: cs.animationDuration,
        transitionDuration: cs.transitionDuration,
        anims: el.getAnimations({ subtree: true }).map((a) => ({
          type: a.constructor.name,
          name: (a as CSSAnimation).animationName ?? (a as CSSTransition).transitionProperty ?? '',
          state: a.playState,
          duration: Number(a.effect?.getComputedTiming().activeDuration ?? 0),
        })),
      });
    };
    new MutationObserver((muts) => {
      for (const m of muts) {
        for (const n of m.addedNodes) {
          if (!(n instanceof Element)) continue;
          for (const el of [n, ...n.querySelectorAll('*')]) {
            if (el.matches('[data-testid="agent-card"]')) record(el, 'card');
            else if (el.matches('path[data-testid="wire"]')) record(el, 'wire');
          }
        }
      }
    }).observe(document, { subtree: true, childList: true });
  });
}

type MotionRec = { what: string; key: string; reduce: boolean; animationName: string; animationDuration: string; transitionDuration: string; anims: { type: string; name: string; state: string; duration: number }[] };
const motionOf = (page: Page, key: string) =>
  page.evaluate((k) => (window as unknown as { __motion: MotionRec[] }).__motion.filter((r) => r.key === k), key);

/** Durations in a computed list such as "0.18s, 0s" are all zero. */
const allZero = (list: string) => list.split(',').every((d) => parseFloat(d) === 0);

const attach = (info: TestInfo, name: string, body: unknown) => info.attach(name, { body: JSON.stringify(body, null, 2), contentType: 'application/json' });

// ------------------------------------------------------------------- tests

// Cards in the full fixture session: the orchestrator, eleven agents, one run group of three.
// With add-auth selected: the orchestrator, nine agents and the run group, and the helper in the trailing Unassigned group
// (agents with no change show under every change, FR-33); with Unassigned: the orchestrator and helper.
const AUTH_CARDS = 12;
const UNASSIGNED_CARDS = 2;

test('crew-canvas › Six-way fan-out', { tag: ['@FR-30', '@FR-34', '@FR-85', '@motion'] }, async ({ page, step, scanView, fanout }, info) => {
  await probeMotion(page);
  let st: ServerState | undefined;

  await step(`WHEN the projection holds an orchestrator and six running sub-agents for change ${CHANGE}`, async () => {
    st = await serverState(fanout);
    const subs = Object.values(st.agents).filter((a) => a.id !== 'main');
    expect(subs.map((a) => a.type).sort()).toEqual([...FANOUT_ROLES].sort());
    for (const a of subs) {
      expect(a.status, a.id).toBe('running');
      expect(a.change_id, a.id).toBe(CHANGE);
      expect(a.activity, a.id).not.toBe('');
    }
    expect(st.agents.main?.status).toBe('running');
    await openCanvas(page, fanout, 7);
  });

  await step('THEN the canvas shows seven cards, each with its type, status, and activity', async () => {
    await expect(cards(page)).toHaveCount(7);
    const root = card(page, 'main');
    await expect(root.locator('.sw-agent__name')).toHaveText(msg('crew.orchestrator'));
    await expect(root).toHaveAttribute('aria-level', '1');
    for (const role of FANOUT_ROLES) {
      const a = st!.agents[`ag-${role}`]!;
      const c = card(page, a.id);
      await expect(c, role).toBeVisible();
      await expect(c.locator('.sw-agent__name')).toHaveText(role);
      // The card names the model's family; the detail panel keeps the exact id (show-agent-models, FR-30, design D4).
      expect(a.model, `model of ${role}`).toBe('claude-sonnet-4-5');
      await expect(c.locator('.sw-agent__meta')).toHaveText('Claude Sonnet');
      await expect(c.getByTestId('agent-activity')).toHaveText(a.activity);
      expect(await badgeOf(c)).toMatchObject({ word: msg('status.running'), status: 'running' });
      await expect(c).toHaveAttribute('aria-level', '2');
      await expect(c).toHaveAttribute('aria-setsize', '6');
    }
    expect(await badgeOf(root)).toMatchObject({ word: msg('status.running') });
    await expect(root.getByTestId('agent-activity')).toHaveText(st!.agents.main!.activity);
    await scanView('six-way fan-out');
  });

  await step('THEN the six cards hang from the orchestrator, each by its own wire, in one section for the change', async () => {
    await expect(page.getByTestId('crew-section')).toHaveCount(1);
    await expect(page.getByTestId('crew-section')).toHaveAttribute('data-change', CHANGE);
    await expect(page.getByTestId('crew-section').locator('.sw-crew__section-name')).toHaveText(fill('crew.section', { name: CHANGE }));
    const ws = await expectWiresConnect(page);
    await attach(info, 'wires', ws);
    expect(ws.map((w) => `${w.from}>${w.to}:${w.link}`).sort()).toEqual(FANOUT_ROLES.map((r) => `main>ag-${r}:inferred`).sort());
    // The cards appeared with motion unless the context prefers reduced motion (the @motion project).
    const reduce = await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches);
    const first = await motionOf(page, 'ag-planner');
    await attach(info, 'motion at first paint', { reduce, first });
    expect(first.length, 'the probe saw the card inserted').toBeGreaterThan(0);
    for (const r of first) {
      if (reduce) {
        expect(allZero(r.animationDuration) && allZero(r.transitionDuration), `${r.what} ${r.key} still on a timer`).toBe(true);
        expect(r.anims.filter((a) => a.duration > 0), `${r.what} ${r.key}`).toEqual([]);
      } else if (r.what === 'card') {
        expect(r.animationName).toBe('sw-agent-in');
        expect(parseFloat(r.animationDuration)).toBeGreaterThan(0);
      }
    }
    await scanView('six-way fan-out, wires');
  });
});

test('crew-canvas › Inferred parent', { tag: ['@FR-31'] }, async ({ page, step, scanView, full }, info) => {
  await step('WHEN an agent has parent_source: "inferred"', async () => {
    const st = await serverState(full);
    expect(st.agents[FULL.tester.id]).toMatchObject({ parent_id: FULL.planner.id, parent_source: 'inferred' });
    expect(st.agents[FULL.planner.id]).toMatchObject({ parent_id: 'main', parent_source: 'explicit' });
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
  });

  await step('THEN its wire is dashed', async () => {
    const ws = await expectWiresConnect(page, [FULL.tester.id, FULL.planner.id]);
    await attach(info, 'wires', ws);
    const inferred = ws.find((w) => w.to === FULL.tester.id)!;
    const explicit = ws.find((w) => w.to === FULL.planner.id)!;
    expect(inferred).toMatchObject({ from: FULL.planner.id, link: 'inferred' });
    expect(inferred.dashAttr).not.toBeNull();
    expect(inferred.dash, 'computed stroke-dasharray of the inferred wire').not.toBe('none');
    // The control: the explicit link is solid.
    expect(explicit).toMatchObject({ from: 'main', link: 'explicit', dashAttr: null, dash: 'none' });
    await expect(wire(page, FULL.tester.id)).toHaveAttribute('stroke-dasharray', /\d/);
  });

  await step('THEN the detail panel labels the parent as inferred', async () => {
    await card(page, FULL.tester.id).click();
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', FULL.tester.id);
    const rows = await detailRows(page);
    expect(rows[msg('detail.parent')]).toBe(fill('detail.parentLink', { parent: 'planner', link: msg('crew.link.inferred') }));
    await scanView('inferred parent, detail panel open');
  });
});

test('crew-canvas › Unknown parent', { tag: ['@FR-31'] }, async ({ page, step, scanView, full }, info) => {
  await step('WHEN an agent has parent_source: "unknown"', async () => {
    const st = await serverState(full);
    expect(st.agents[FULL.scout.id]).toMatchObject({ parent_source: 'unknown' });
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
  });

  await step('THEN its card is attached under the orchestrator with a dashed wire', async () => {
    const c = card(page, FULL.scout.id);
    await expect(c).toBeVisible();
    await expect(c).toHaveAttribute('aria-level', '2');
    await expect(c).toHaveAccessibleDescription(`${fill('crew.desc.child', { level: 2, parent: msg('crew.orchestrator') })}, ${msg('crew.link.unknown')}`);
    const ws = await expectWiresConnect(page, [FULL.scout.id]);
    await attach(info, 'wires', ws);
    const w = ws[0]!;
    expect(w).toMatchObject({ from: 'main', link: 'unknown' });
    expect(w.dashAttr).not.toBeNull();
    expect(w.dash).not.toBe('none');
    await c.click();
    expect((await detailRows(page))[msg('detail.parent')]).toBe(fill('detail.parentLink', { parent: msg('crew.orchestrator'), link: msg('crew.link.unknown') }));
    await scanView('unknown parent');
  });
});

test('crew-canvas › Role ran three times', { tag: ['@FR-32'] }, async ({ page, step, scanView, full }) => {
  await step('WHEN an agent entry has runs: 3', async () => {
    const st = await serverState(full);
    expect(st.agents[FULL.reviewer.id]?.runs).toBe(3);
    // A role run three times under three ids is one run group with runs 3 (FR-32).
    expect(st.groups[FULL.qa1.id]).toMatchObject({ agents: [FULL.qa1.id, FULL.qa2.id, FULL.qa3.id], runs: 3, latest: FULL.qa3.id });
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
  });

  await step('THEN its card shows "3 runs"', async () => {
    const three = fill('card.runs.other', { n: 3 });
    expect(three).toBe('3 runs');
    // The count is in the name line, "<type> · 3 runs" (crew-card-liveliness, ADR-077).
    const named = fill('card.nameRuns', { runs: three });
    expect(named).toBe('· 3 runs');
    await expect(card(page, FULL.reviewer.id).getByTestId('agent-runs')).toHaveText(named);
    await expect(card(page, FULL.reviewer.id).locator('.sw-agent__name')).toHaveText(`${FULL.reviewer.type} ${named}`);
    const group = card(page, FULL.qa1.id);
    await expect(group.getByTestId('agent-runs')).toHaveText(named);
    // The group shows every member's status, not only the latest one's: one run sub-card per member
    // replaced the member status badges (crew-card-liveliness, ADR-077).
    await expect(
      page.locator(`[data-testid="agent-stack"][data-stack="${FULL.qa1.id}"] [data-testid="run-card"] [data-testid="status-badge"]`),
    ).toHaveText([msg('status.done'), msg('status.failed'), msg('status.running')]);
    // A card of one run shows no count.
    await expect(card(page, FULL.planner.id).getByTestId('agent-runs')).toHaveCount(0);
    await scanView('run counts');
  });
});

test('crew-canvas › Agent without change', { tag: ['@FR-33'] }, async ({ page, step, scanView, full }) => {
  await step('WHEN an agent has an empty change_id', async () => {
    const st = await serverState(full);
    expect(st.agents[FULL.helper.id]?.change_id).toBe('');
    // The canvas shows the selected change; Unassigned is the switcher's last entry (add-stage-pipeline-ui).
    await openCanvas(page, full, UNASSIGNED_CARDS, '');
  });

  await step('THEN it appears under "Unassigned" in the crew view', async () => {
    const entries = await page.getByTestId('change-option').evaluateAll((els) => els.map((e) => e.getAttribute('data-change')));
    expect(new Set(entries), 'both changes and Unassigned are listed').toEqual(new Set([CHANGE, OTHER_CHANGE, '']));
    expect(entries[entries.length - 1], 'Unassigned is listed last').toBe('');
    await expect(page.locator('[data-testid="change-option"][data-change=""] .sw-change__name')).toHaveText(msg('crew.unassigned'));
    const sections = page.getByTestId('crew-section');
    await expect(sections).toHaveCount(1);
    await expect(sections.locator('.sw-crew__section-name')).toHaveText([msg('crew.unassigned')]);
    const unassigned = sections.last();
    await expect(unassigned).toHaveAttribute('data-change', '');
    await expect(page.getByRole('group', { name: msg('crew.unassigned'), exact: true })).toBeVisible();
    await expect(unassigned.getByTestId('agent-card')).toHaveCount(1);
    await expect(unassigned.locator(`[data-key="${FULL.helper.id}"]`)).toBeVisible();
    await expect(unassigned.locator(`[data-key="${FULL.helper.id}"] .sw-agent__name`)).toHaveText('helper');
    await scanView('unassigned group');
  });
});

test('crew-canvas › Blocked agent', { tag: ['@FR-34', '@FR-85'] }, async ({ page, step, scanView, full }) => {
  await step("WHEN an agent's status is blocked", async () => {
    const st = await serverState(full);
    expect(st.agents[FULL.backend.id]?.status).toBe('blocked');
    expect(Object.values(st.requests).filter((r) => r.agent_id === FULL.backend.id && r.status === 'pending')).toHaveLength(1);
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
  });

  await step('THEN its card shows the word "Blocked" and the blocked icon', async () => {
    const blocked = await badgeOf(card(page, FULL.backend.id));
    expect(blocked).toMatchObject({ word: 'Blocked', status: 'blocked' });
    expect(blocked.word).toBe(msg('status.blocked'));
    // Every status the projection can hold has its own word and its own icon shape (FR-85):
    // never colour alone.
    const shown = {
      queued: await badgeOf(card(page, FULL.auditor.id)),
      running: await badgeOf(card(page, FULL.planner.id)),
      blocked,
      done: await badgeOf(card(page, FULL.migrator.id)),
      failed: await badgeOf(card(page, FULL.linter.id)),
    };
    for (const [s, b] of Object.entries(shown)) expect(b.word, s).toBe(msg(`status.${s}`));
    expect(new Set(Object.values(shown).map((b) => b.icon)).size, 'five distinct icons').toBe(5);
    expect(new Set(Object.values(shown).map((b) => b.word)).size, 'five distinct words').toBe(5);
    await scanView('blocked agent');
  });
});

test('crew-canvas › Warning threshold', { tag: ['@FR-51'] }, async ({ page, step, scanView, full }) => {
  await step("WHEN an agent's peak context is 82% of its window", async () => {
    const a = (await serverState(full)).agents[FULL.tester.id]!;
    expect(a.peak_context / a.context_window).toBeCloseTo(0.82, 5);
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
  });

  await step('THEN the meter shows the warning state and the word "Warning"', async () => {
    const m = card(page, FULL.tester.id).getByTestId('context-meter');
    await expect(m).toHaveAttribute('data-level', 'warning');
    await expect(m.locator('.sw-meter__label')).toHaveText(msg('meter.label'));
    await expect(m.locator('.sw-meter__flag')).toHaveText(msg('meter.warning'));
    expect(msg('meter.warning')).toBe('Warning');
    await expect(m.locator('.sw-meter__flag svg')).toBeVisible();
    await expect(m.locator('.sw-meter__val')).toHaveText('82%');
    const bar = m.getByRole('meter', { name: msg('meter.label') });
    await expect(bar).toHaveAttribute('aria-valuetext', `${fill('meter.of', { peak: '164,000', window: '200,000', pct: 82 })}, ${msg('meter.warning')}`);
    // The other levels for contrast: below 80% has no word, 96% is critical.
    await expect(card(page, FULL.planner.id).getByTestId('context-meter')).toHaveAttribute('data-level', 'ok');
    await expect(card(page, FULL.planner.id).locator('.sw-meter__flag')).toHaveCount(0);
    await expect(card(page, FULL.backend.id).getByTestId('context-meter')).toHaveAttribute('data-level', 'critical');
    await expect(card(page, FULL.backend.id).locator('.sw-meter__flag')).toHaveText(msg('meter.critical'));
    await scanView('meter warning');
  });
});

test('crew-canvas › Window unknown', { tag: ['@FR-51'] }, async ({ page, step, scanView, full }) => {
  await step("WHEN the model's context window is unknown", async () => {
    const a = (await serverState(full)).agents[FULL.docs.id]!;
    expect(a).toMatchObject({ peak_context: 48_211, context_window: 0 });
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
  });

  await step('THEN the meter shows the token count without a denominator or percentage', async () => {
    const m = card(page, FULL.docs.id).getByTestId('context-meter');
    await expect(m).toHaveAttribute('data-level', 'unknown');
    await expect(m.locator('.sw-meter__label')).toHaveText(msg('meter.label'));
    await expect(m.locator('.sw-meter__val')).toHaveText(fill('meter.tokens', { n: '48,211' }));
    const text = (await m.textContent()) ?? '';
    expect(text).not.toContain('%');
    expect(text).not.toMatch(/\bof\b/);
    await expect(m.getByRole('meter')).toHaveCount(0);
    await expect(m.locator('.sw-meter__track')).toHaveCount(0);
    await scanView('meter without window');
  });
});

test('crew-canvas › Meter unavailable', { tag: ['@FR-52'] }, async ({ page, step, scanView, full }) => {
  await step('WHEN the projection has no context data for an agent', async () => {
    const st = await serverState(full);
    // migrator had a reading, then its transcript could not be read; the auditor never had one.
    expect(st.agents[FULL.migrator.id]).toMatchObject({ peak_context: 0, context_window: 0 });
    expect(st.agents[FULL.auditor.id]).toMatchObject({ peak_context: 0, context_window: 0 });
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
  });

  await step('THEN the meter is hidden rather than showing zero', async () => {
    for (const id of [FULL.migrator.id, FULL.auditor.id]) {
      const c = card(page, id);
      await expect(c).toBeVisible();
      await expect(c.getByTestId('context-meter'), id).toHaveCount(0);
      const text = (await c.textContent()) ?? '';
      expect(text, id).not.toContain(msg('meter.label'));
      expect(text, id).not.toMatch(/\b0 tokens|\b0%/);
    }
    await scanView('meters hidden');
  });
});

test('crew-canvas › Open by keyboard', { tag: ['@FR-35', '@FR-84', '@NFR-09'] }, async ({ page, step, scanView, full }) => {
  const log = fullSession();
  await openCanvas(page, full, AUTH_CARDS, CHANGE);

  await step('WHEN a card has focus and the user presses Enter', async () => {
    await tabIntoTree(page);
    await arrowTo(page, FULL.tester.id);
    await expect(card(page, FULL.tester.id)).toBeFocused();
    await page.keyboard.press('Enter');
  });

  await step('THEN the detail drawer opens and focus moves into it', async () => {
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', FULL.tester.id);
    await expect(panel(page)).toBeFocused();
    // agent-detail-drawer (ADR-080): a dialog over the canvas's right edge; the canvas stays on screen behind it.
    await expect(page.getByRole('dialog', { name: 'tester', exact: true })).toBeVisible();
    await expect(page.getByTestId('crew-canvas'), 'the canvas stays on screen with the drawer over its right edge').toBeVisible();
    await expect(card(page, FULL.tester.id)).toHaveAttribute('aria-selected', 'true');
    // FR-35: role, parent, start and end time, related tasks, token usage, latest messages.
    const rows = await detailRows(page);
    expect(rows).toMatchObject({
      [msg('detail.role')]: 'tester',
      [msg('detail.model')]: FULL.tester.model,
      [msg('detail.change')]: CHANGE,
      [msg('detail.parent')]: fill('detail.parentLink', { parent: 'planner', link: msg('crew.link.inferred') }),
      [msg('detail.started')]: spawnClock(log, FULL.tester.id),
      [msg('detail.ended')]: msg('detail.notEnded'),
      [msg('detail.tasks')]: fill('detail.tasksValue', { done: 2, total: 6, change: CHANGE }),
    });
    expect(rows[msg('detail.tokens')]).toContain(fill('meter.of', { peak: '164,000', window: '200,000', pct: 82 }));
    await expect(panel(page).getByTestId('context-meter')).toHaveAttribute('data-level', 'warning');
    const items = panel(page).getByTestId('detail-messages').locator('li');
    await expect(items).toHaveCount(2);
    await expect(items.nth(0).locator('.sw-detail__mk')).toHaveText(fill('detail.message', { kind: msg('msgkind.msg.brief'), from: FULL.planner.id, to: FULL.tester.id }));
    await expect(items.nth(1).locator('.sw-detail__txt')).toHaveText(MARKUP_MESSAGE);
    await scanView('detail drawer opened by keyboard');
  });

  await step('THEN Escape closes it and returns focus to the card', async () => {
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
    // The closed drawer is removed, and no detail region or empty state takes its place (agent-detail-drawer, FR-35, FR-80).
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(page.locator('[data-region="detail"]')).toHaveCount(0);
    await expect(page.getByRole('complementary')).toHaveCount(0);
    await expect(card(page, FULL.tester.id)).toBeFocused();
    await expect(card(page, FULL.tester.id)).toHaveAttribute('aria-selected', 'false');
  });

  await step('THEN a finished agent opened the same way shows its end time and run time', async () => {
    // migrator is in the row above the tester's: back to the first card, then down.
    await page.keyboard.press('Home');
    await arrowTo(page, FULL.migrator.id);
    await page.keyboard.press('Enter');
    await expect(panel(page)).toBeFocused();
    const rows = await detailRows(page);
    expect(rows[msg('detail.started')]).toBe(spawnClock(log, FULL.migrator.id));
    expect(rows[msg('detail.ended')]).toBe(stopClock(log, FULL.migrator.id));
    expect(rows[msg('detail.duration')]).toMatch(/^2m 0\ds$/);
    expect(rows[msg('detail.tokens')]).toBe(msg('detail.tokensNone'));
    await page.keyboard.press('Escape');
    await expect(card(page, FULL.migrator.id)).toBeFocused();
  });
});

test('crew-canvas › Markup in activity', { tag: ['@SEC-09'] }, async ({ page, step, scanView, fresh, requests }) => {
  const markup = '<img src=x onerror=alert(1)>';
  const dialogs: string[] = [];
  page.on('dialog', (d) => {
    dialogs.push(`${d.type()}: ${d.message()}`);
    void d.dismiss();
  });
  await openCanvas(page, fresh, AUTH_CARDS, CHANGE);
  const before = await page.evaluate(() => ({ img: document.images.length, script: document.scripts.length }));

  await step(`WHEN an agent's activity contains ${markup}`, async () => {
    // The tester runs a Bash command made of markup: the real adapter turns the
    // PreToolUse hook into tool.pre, whose summary becomes the activity.
    await postHook(fresh, 'pre-tool-use-bash-subagent', {
      agent_id: FULL.tester.id,
      agent_type: 'tester',
      tool_use_id: 'toolu_markup_1',
      tool_input: { command: markup, description: 'Echo markup' },
    });
    await untilState(fresh, 'the projection holds the markup as the activity', (st) => st.agents[FULL.tester.id]?.activity === markup);
  });

  await step('THEN the characters are displayed literally and no element is created', async () => {
    const act = card(page, FULL.tester.id).getByTestId('agent-activity');
    await expect(act).toHaveText(markup);
    expect(await act.evaluate((el) => el.childElementCount)).toBe(0);
    expect(await act.evaluate((el) => el.innerHTML)).toBe('&lt;img src=x onerror=alert(1)&gt;');
    // Recorded markup in a message is text in the detail panel too.
    await card(page, FULL.tester.id).click();
    await expect(panel(page).getByTestId('detail-messages').locator('.sw-detail__txt').last()).toHaveText(MARKUP_MESSAGE);
    await settle(page);
    const after = await page.evaluate(() => ({
      img: document.images.length,
      script: document.scripts.length,
      handlers: document.querySelectorAll('[onerror], [onload], [onclick]').length,
      pwned: (window as unknown as { __pwned?: number }).__pwned ?? null,
    }));
    expect(after).toEqual({ ...before, handlers: 0, pwned: null });
    expect(dialogs, 'no script ran (an alert opens a dialog)').toEqual([]);
    expect(requests.filter((u) => /\/x(\?|$)/.test(new URL(u).pathname + new URL(u).search)), 'no image was fetched').toEqual([]);
    await scanView('markup shown as text');
  });
});

test('crew-canvas › Axe scan', { tag: ['@FR-84', '@NFR-09'] }, async ({ page, step, scanView, full }, info) => {
  const found: Record<string, Awaited<ReturnType<typeof scanView>>> = {};

  await step('WHEN an axe scan runs against the canvas with a fixture session', async () => {
    await openCanvas(page, full, AUTH_CARDS, CHANGE);
    const theme = await page.evaluate(() => matchMedia('(prefers-color-scheme: dark)').matches);
    expect(theme, 'the project theme is in effect').toBe(info.project.name.includes('dark'));
    found['canvas'] = await scanView('crew canvas, full fixture session');
    await card(page, FULL.tester.id).click();
    await expect(panel(page)).toBeVisible();
    found['detail: tester'] = await scanView('detail panel: nested agent with messages');
    await closeSheet(page);
    await card(page, FULL.qa1.id).click();
    await expect(panel(page)).toHaveAttribute('data-agent', FULL.qa3.id);
    await expect(panel(page).getByTestId('detail-members').locator('li')).toHaveCount(3);
    found['detail: run group'] = await scanView('detail panel: run group');
  });

  await step('THEN it reports no serious or critical issues', async () => {
    for (const [view, all] of Object.entries(found)) {
      expect(all.filter((v) => v.impact === 'serious' || v.impact === 'critical'), view).toEqual([]);
    }
    // Text straight on the canvas background, which axe cannot judge against its gradient, meets WCAG 1.4.3.
    const contrast = await canvasTextContrast(page);
    await attach(info, 'canvas text contrast', contrast);
    expect(contrast.opaque, 'card and section text sits on opaque backgrounds').toBeGreaterThan(0);
    for (const r of contrast.rows) expect.soft(r.worst, `"${r.text}" on the canvas (needs ${r.need}:1)`).toBeGreaterThanOrEqual(r.need);
  });
});

test('crew-canvas › Keyboard-only traversal', { tag: ['@FR-84', '@NFR-09'] }, async ({ page, step, scanView, full }, info) => {
  await openCanvas(page, full, AUTH_CARDS, CHANGE);
  // Every item of the tree: the cards, and under the run group's head one sub-card per run (crew-card-liveliness, ADR-077).
  const all = await page
    .locator('[data-testid="agent-card"], [data-testid="run-card"]')
    .evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.key ?? ''));
  expect(all.filter((k) => k.startsWith('run:')), 'the run group of three has three run sub-cards').toEqual([FULL.qa1, FULL.qa2, FULL.qa3].map((a) => `run:${a.id}`));
  const visited: string[] = [];
  const focusVisible: string[] = [];

  await step('WHEN the user navigates with arrow keys, Home, and End only', async () => {
    const first = await tabIntoTree(page);
    expect(first, 'the tree is one tab stop, on the first card').toBe('main');
    visited.push(first);
    for (let i = 0; i < all.length + 2; i++) {
      await page.keyboard.press('ArrowDown');
      const k = await focusedKey(page);
      if (k === null || k === visited[visited.length - 1]) break;
      visited.push(k);
      if (await page.evaluate(() => document.activeElement?.matches(':focus-visible') && getComputedStyle(document.activeElement).outlineStyle !== 'none')) focusVisible.push(k);
    }
    await page.keyboard.press('Home');
    expect(await focusedKey(page), 'Home').toBe(visited[0]);
    await page.keyboard.press('End');
    expect(await focusedKey(page), 'End').toBe(visited[visited.length - 1]);
    await page.keyboard.press('Home');
    await arrowTo(page, FULL.planner.id);
    await page.keyboard.press('ArrowRight');
    expect(await focusedKey(page), 'ArrowRight moves to the first child').toBe(FULL.tester.id);
    await page.keyboard.press('ArrowLeft');
    expect(await focusedKey(page), 'ArrowLeft moves to the parent').toBe(FULL.planner.id);
    await page.keyboard.press('ArrowLeft');
    expect(await focusedKey(page)).toBe('main');
  });

  await step('THEN every card is reachable and its level and parent are announced', async () => {
    expect([...visited].sort(), 'every card is reached by ArrowDown').toEqual([...all].sort());
    expect(new Set(visited).size).toBe(all.length);
    expect(focusVisible.length, 'focus is visible on every card reached (NFR-09)').toBe(visited.length - 1);
    await expect(tree(page)).toBeVisible();
    // What Chromium exposes to a screen reader for each tree item.
    const ax = await axTreeItems(page);
    await attach(info, 'accessibility tree: treeitems', ax);
    expect(ax.map((x) => x.key).sort()).toEqual([...all].sort());
    const levels: Record<string, number> = { main: 1, [FULL.tester.id]: 3 };
    const parents: Record<string, string> = { [FULL.tester.id]: 'planner' };
    const links: Record<string, string> = { [FULL.planner.id]: 'crew.link.explicit', [FULL.scout.id]: 'crew.link.unknown' };
    for (const x of ax) {
      if (x.key === 'main') {
        expect(x, 'orchestrator').toMatchObject({ level: 1, description: msg('crew.desc.root') });
        continue;
      }
      if (x.key.startsWith('run:')) {
        // A run sub-card is announced one level below its head, as a run of the head's role (crew-card-liveliness).
        expect(x.level, `${x.key} level`).toBe(3);
        expect(x.description, `${x.key} description`).toBe(fill('crew.desc.run', { level: 3, parent: FULL.qa1.type! }));
        expect(x.name, `${x.key} name starts with the run`).toMatch(/^Run \d · /);
        continue;
      }
      const level = levels[x.key] ?? 2;
      const parent = parents[x.key] ?? msg('crew.orchestrator');
      expect(x.level, `${x.key} level`).toBe(level);
      expect(x.description, `${x.key} description`).toBe(`${fill('crew.desc.child', { level, parent })}, ${msg(links[x.key] ?? 'crew.link.inferred')}`);
      expect(x.name, `${x.key} name starts with the card's role`).not.toBe('');
    }
    await scanView('keyboard traversal');
  });
});

test('crew-canvas › Reduced motion', { tag: ['@NFR-09', '@motion'] }, async ({ page, step, scanView, fresh }, info) => {
  await probeMotion(page);
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  // The new agents below carry no change, so they join Unassigned: show it.
  await openCanvas(page, fresh, UNASSIGNED_CARDS, '');

  await step('control: with motion allowed, a new card and its wire animate', async () => {
    await postHook(fresh, 'subagent-start', { agent_id: 'ag-motion-control', agent_type: 'motion-control' });
    await expect(card(page, 'ag-motion-control')).toBeVisible();
    const recs = await motionOf(page, 'ag-motion-control');
    await attach(info, 'motion allowed', recs);
    const c = recs.find((r) => r.what === 'card')!;
    const w = recs.find((r) => r.what === 'wire')!;
    expect(c).toMatchObject({ reduce: false, animationName: 'sw-agent-in' });
    expect(c.anims.some((a) => a.name === 'sw-agent-in' && a.duration > 0), 'the card animates').toBe(true);
    expect(w).toMatchObject({ reduce: false, animationName: 'sw-fade-in' });
    expect(w.anims.some((a) => a.duration > 0), 'the wire animates').toBe(true);
  });

  await step('WHEN a new agent card appears with reduced motion preferred', async () => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(true);
    await postHook(fresh, 'subagent-start', { agent_id: 'ag-motion-reduced', agent_type: 'motion-reduced' });
    await expect(card(page, 'ag-motion-reduced')).toBeVisible();
    // With no entry animation the wire is measured on the card's resting box, so it ends on the card.
    await expect
      .poll(async () => {
        const w = (await readWires(page)).find((x) => x.to === 'ag-motion-reduced');
        return w !== undefined && joins(w);
      }, { message: 'the new wire joins the orchestrator to the new card', timeout: 10_000 })
      .toBe(true);
  });

  await step('THEN the card and its wire appear without a transition', async () => {
    const recs = await motionOf(page, 'ag-motion-reduced');
    await attach(info, 'reduced motion', recs);
    expect(recs.map((r) => r.what).sort()).toEqual(['card', 'wire']);
    for (const r of recs) {
      expect(r.reduce, r.what).toBe(true);
      expect(allZero(r.animationDuration), `${r.what} animation-duration ${r.animationDuration}`).toBe(true);
      expect(allZero(r.transitionDuration), `${r.what} transition-duration ${r.transitionDuration}`).toBe(true);
      expect(r.anims.filter((a) => a.duration > 0), `${r.what} runs no timed animation`).toEqual([]);
    }
    // Each running animation by its target and name, so a failure says what still moves.
    const running = await page.evaluate(() =>
      document
        .getAnimations()
        .filter((a) => a.playState === 'running')
        .map((a) => {
          const target = (a.effect as KeyframeEffect | null)?.target;
          const what = target instanceof Element ? `${target.tagName.toLowerCase()}.${target.getAttribute('class') ?? ''}[${(target as HTMLElement).dataset.key ?? ''}]` : '?';
          return `${what} ${(a as CSSAnimation).animationName ?? a.constructor.name} ${String(a.effect?.getComputedTiming().duration)}`;
        }),
    );
    expect(running, 'nothing on the page is animating').toEqual([]);
    // The appearance is still announced as text (the motion fallback).
    await expect(page.getByTestId('crew-announce')).toContainText(fill('crew.announce', { name: 'motion-reduced', status: msg('status.running') }));
    const w = (await readWires(page)).find((x) => x.to === 'ag-motion-reduced')!;
    expect(w).toMatchObject({ from: 'main', link: 'unknown' });
    await scanView('reduced motion, new card');
  });
});
