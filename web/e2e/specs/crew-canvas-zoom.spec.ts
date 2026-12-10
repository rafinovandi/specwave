// Browser check for the crew-canvas zoom requirements (OpenSpec change
// crew-canvas-zoom; FR-39, ADR-078). One test per scenario of
// openspec/changes/crew-canvas-zoom/specs/crew-canvas/spec.md, titled
// "crew-canvas › <scenario>"; each WHEN/THEN is a step with a full-page
// screenshot, and axe scans run at 25%, 50%, 100%, and 200% (FR-84). Projects:
// 1280 and 400, light and dark, plus a reduced-motion project for the @motion
// tests.
//
// Data: recorded sessions (support/crew-sessions.ts: fixed ULIDs and
// timestamps, no wall clock) served by the real binary's `serve` from scratch
// stores on free loopback ports, never 4777: the six-way fan-out, the full
// fixture session, and crews of 8, 20, and 40 agents built here with
// SessionLog. Tests that change the session post recorded Claude Code hook
// payloads (testdata/hooks/claude-code/2.1.332) to a server of their own,
// through the real adapter, correlator, and pipeline. The exported-page test
// runs the real `export` command and opens the page from file:// offline.
// Nothing is mocked between the binary and the page.
//
// Input: wheel, keys, and drags are Playwright's (CDP Input.dispatch*). Pinch:
// a trackpad pinch is Chromium's own synthesised pinch (CDP
// Input.synthesizePinchGesture with a mouse source), which Chromium delivers
// to the page as Ctrl-wheel events, as it does for a real trackpad; a touch
// pinch is two touch points (CDP Input.dispatchTouchEvent) in a context with
// touch. Not in e2e: Safari's gesturestart/gesturechange events (these
// configs run Chromium only); covered by web/src/components/CrewCanvas.zoom.test.tsx
// ("Safari gestures zoom by their scale and are cancelled") and tasks.md 5.4.
//
// Layout the scenarios rest on (measured 2026-12-10 on this branch): the rows
// wrap at the canvas width at 100% (design non-goal), so a crew larger than the
// canvas at 100% overflows its height, not its width. With the agent detail a
// drawer over the canvas (agent-detail-drawer, ADR-080) the canvas spans the
// crew region and is at most 85% of the window tall: at 1280 x 800 its viewport
// is 918 px wide (up to 680 px tall) with three cards per row; at 400 x 860 it
// has one card per row. Headless Chromium hides scrollbars, so the scrollbar
// path is checked through the native scroll range with a plain wheel.
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { CDPSession, Page, TestInfo } from '@playwright/test';
import { CHANGE, FULL, MARKUP_MESSAGE, fanoutSession, fullSession, serveRecorded, SessionLog, type AgentRef, type Served } from '../support/crew-sessions';
import { fileUrl, makeProject, runExport, test as exportTest } from '../support/export';
import { expect, settle, test as base } from '../support/fixtures';
import { outRoot, repoRoot } from '../support/server';

type Catalog = Record<string, string>;
const catalog = (lang: 'en' | 'id'): Catalog => JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', `${lang}.json`), 'utf8')) as Catalog;
const EN = catalog('en');
const ID = catalog('id');
const msgIn = (c: Catalog, k: string): string => {
  const v = c[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};
/** msgIn(c, k) with each {name} filled, as the components' fmt() does. */
const fillIn = (c: Catalog, k: string, vars: Record<string, string | number>): string =>
  msgIn(c, k).replace(/\{(\w+)\}/g, (m, n: string) => (Object.hasOwn(vars, n) ? String(vars[n]) : m));
const msg = (k: string): string => msgIn(EN, k);
const fill = (k: string, vars: Record<string, string | number>): string => fillIn(EN, k, vars);
const ZOOM_KEYS = ['crew.zoom.group', 'crew.zoom.in', 'crew.zoom.out', 'crew.zoom.reset', 'crew.zoom.fit', 'crew.zoom.announce'];

const OUT = outRoot('crew-canvas-zoom');
const HOOKS = join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332');
const slug = (s: string): string => s.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 40);
const attach = (info: TestInfo, name: string, body: unknown) => info.attach(name, { body: JSON.stringify(body, null, 2), contentType: 'application/json' });

// ---------------------------------------------------------------- sessions

const MAIN: AgentRef = { id: 'main', model: 'claude-opus-4-5' };
const CWD = '/workspace/project';

function begin(log: SessionLog): SessionLog {
  return log
    .add('session.start', MAIN, { payload: { cwd: CWD, permission_mode: 'default', source: 'startup', model: MAIN.model } })
    .add('stage.enter', { id: 'main' }, { change: CHANGE, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } });
}

/** A crew of n running sub-agents under the orchestrator, all for change add-auth, links alternating explicit and inferred. */
function crewSession(n: number): SessionLog {
  const log = begin(new SessionLog(`00000000-0000-4000-8000-0000000c${String(n).padStart(4, '0')}`));
  for (let i = 1; i <= n; i++) {
    const nn = String(i).padStart(2, '0');
    const agent: AgentRef = { id: `ag-w${nn}`, type: `worker-${nn}`, parent_id: 'main', parent_source: i % 2 === 1 ? 'explicit' : 'inferred', model: 'claude-sonnet-4-5' };
    log.add('agent.spawn', agent, { change: CHANGE, payload: {} });
    log.add('tool.pre', { id: agent.id }, { payload: { tool: 'Read', call_id: `toolu_w${nn}`, summary: `docs/part-${nn}.md` } });
  }
  return log;
}

/** The orchestrator alone (the spark test starts its sub-agent live). */
const soloSession = (): SessionLog => begin(new SessionLog('00000000-0000-4000-8000-0000000c5001'));

// ---------------------------------------------------------------- fixtures

type TestFixtures = { freshFanout: Served; freshFull: Served; freshSolo: Served };
type WorkerFixtures = { fanout: Served; full: Served; crew8: Served; crew20: Served; crew60: Served };

const test = base.extend<TestFixtures, WorkerFixtures>({
  // Read-only tests share one server per worker for each recorded session (zoom is page memory only).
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
  crew8: [
    async ({}, use, w) => {
      const s = await serveRecorded(join(OUT, 'servers', `w${w.workerIndex}-${w.project.name}-crew8`), crewSession(8));
      await use(s);
      await s.stop();
    },
    { scope: 'worker' },
  ],
  crew20: [
    async ({}, use, w) => {
      const s = await serveRecorded(join(OUT, 'servers', `w${w.workerIndex}-${w.project.name}-crew20`), crewSession(20));
      await use(s);
      await s.stop();
    },
    { scope: 'worker' },
  ],
  // Sixty agents: on the canvas that spans the crew region (three cards per row at 1280, agent-detail-drawer) a
  // crew of forty is short enough to fit at 25%, so "Crew too large for 25%" needs more rows.
  crew60: [
    async ({}, use, w) => {
      const s = await serveRecorded(join(OUT, 'servers', `w${w.workerIndex}-${w.project.name}-crew60`), crewSession(60));
      await use(s);
      await s.stop();
    },
    { scope: 'worker' },
  ],
  // A test that changes the session gets a server of its own.
  freshFanout: async ({}, use, info) => {
    const s = await serveRecorded(join(OUT, 'servers', `${info.project.name}-${slug(info.title)}`), fanoutSession());
    await use(s);
    await s.stop();
  },
  freshFull: async ({}, use, info) => {
    const s = await serveRecorded(join(OUT, 'servers', `${info.project.name}-${slug(info.title)}`), fullSession());
    await use(s);
    await s.stop();
  },
  freshSolo: async ({}, use, info) => {
    const s = await serveRecorded(join(OUT, 'servers', `${info.project.name}-${slug(info.title)}`), soloSession());
    await use(s);
    await s.stop();
  },
});

// ------------------------------------------------------------------ server

interface ServerState {
  session: { id: string };
  agents: Record<string, { id: string; status: string; activity: string }>;
  messages: { kind: string; from: string; to: string }[];
}

/** GET /v1/state as the dashboard reads it. */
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

// -------------------------------------------------------------------- page

const cards = (page: Page) => page.getByTestId('agent-card');
const card = (page: Page, key: string) => page.locator(`[data-testid="agent-card"][data-key="${key}"]`);
const panel = (page: Page) => page.getByTestId('agent-detail');
const viewport = (page: Page) => page.getByTestId('crew-viewport');
const bar = (page: Page) => page.getByTestId('crew-zoom');
const btn = (page: Page, which: 'in' | 'out' | 'level' | 'fit') => page.getByTestId(`zoom-${which}`);
const live = (page: Page) => page.getByTestId('crew-zoom-live');
const cardKeys = (page: Page): Promise<string[]> => cards(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.key ?? ''));
const focusedKey = (page: Page): Promise<string | null> =>
  page.evaluate(() => {
    const a = document.activeElement as HTMLElement | null;
    return a?.getAttribute('role') === 'treeitem' ? (a.dataset.key ?? '') : null;
  });

interface Point {
  x: number;
  y: number;
}
interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
  width: number;
  height: number;
}
const centreOf = (b: Box): Point => ({ x: (b.left + b.right) / 2, y: (b.top + b.bottom) / 2 });
const dist = (a: Point, b: Point): number => Math.hypot(a.x - b.x, a.y - b.y);
const inside = (b: Box, v: Box, tol = 0.5): boolean => b.left >= v.left - tol && b.top >= v.top - tol && b.right <= v.right + tol && b.bottom <= v.bottom + tol;

/**
 * Opens the dashboard with the server's token, picks `change` in the switcher
 * when given ("" is Unassigned; the canvas shows the selected change), waits
 * for `n` cards with every wire drawn, and brings the canvas into the window.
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
  await expect(bar(page), 'the zoom toolbar').toBeVisible();
  await settle(page);
  await showCanvas(page);
}

/**
 * Scrolls the page so the canvas (its toolbar and its whole viewport) sits
 * just below the sticky header, in the window: at 1280 x 800 and 400 x 860 both
 * fit. A toolbar hidden under the header would make a click scroll the page.
 */
async function showCanvas(page: Page, whole = true): Promise<void> {
  const out = await page.evaluate(() => {
    const el = document.querySelector('.sw-canvas--live');
    const vp = document.querySelector('[data-testid="crew-viewport"]');
    if (el === null || vp === null) return null;
    const header = document.querySelector('.sw-top')?.getBoundingClientRect().bottom ?? 0;
    window.scrollBy({ left: 0, top: el.getBoundingClientRect().top - header - 8, behavior: 'instant' });
    const vr = vp.getBoundingClientRect();
    return { header, top: el.getBoundingClientRect().top, bottom: vr.bottom, height: vr.height, window: innerHeight };
  });
  expect(out, 'the canvas is on the page').not.toBeNull();
  expect(out!.top, 'the canvas starts below the sticky header').toBeGreaterThanOrEqual(out!.header);
  // The canvas viewport is up to 85% of the window tall (agent-detail-drawer, ADR-080), and the toolbar and the
  // sticky header come on top. At 1280 x 800 all of it fits in the window. At 400 x 860 the header wraps to two
  // rows (about 125 px), so header + toolbar + a full-height viewport is taller than the window and the viewport
  // ends below it: a crew taller than the cap scrolls inside the viewport, so the cap is what is checked there.
  const fits = out!.bottom <= out!.window;
  if (whole && !fits) {
    expect(out!.height, 'a viewport that does not fit the window is at the 85% cap').toBeLessThanOrEqual(out!.window * 0.85 + 1);
    expect(out!.height, 'and is at least 24 rem tall').toBeGreaterThanOrEqual(384);
  }
}

interface Level {
  text: string;
  pct: number;
  zoomVar: string;
  scale: number;
}

/** The level as the toolbar shows it, the stage's --sw-zoom, and the scale the stage is drawn at. */
function readLevel(page: Page): Promise<Level> {
  return page.evaluate(() => {
    const st = document.querySelector<HTMLElement>('[data-testid="crew-canvas"]');
    const text = document.querySelector('[data-testid="zoom-level"]')?.textContent ?? '';
    const r = st?.getBoundingClientRect();
    return {
      text,
      pct: Number.parseInt(text, 10),
      zoomVar: st?.style.getPropertyValue('--sw-zoom') ?? '',
      scale: st !== null && st !== undefined && st.offsetWidth > 0 && r !== undefined ? r.width / st.offsetWidth : Number.NaN,
    };
  });
}

/** The toolbar shows `pct`% and the stage is drawn at that scale. */
async function expectLevel(page: Page, pct: number): Promise<Level> {
  await expect(btn(page, 'level'), `the level button shows ${pct}%`).toHaveText(`${pct}%`);
  await expect.poll(async () => Math.round((await readLevel(page)).scale * 100), { message: `the stage is drawn at ${pct}%` }).toBe(pct);
  return readLevel(page);
}

/** The level once a gesture has settled: two reads in a row agree. */
async function settledLevel(page: Page): Promise<Level> {
  let last = '';
  await expect
    .poll(async () => {
      const l = await readLevel(page);
      const k = `${l.zoomVar}|${l.text}`;
      const same = k === last;
      last = k;
      return same;
    }, { message: 'the level settles', intervals: [150, 150, 250, 250, 500], timeout: 10_000 })
    .toBe(true);
  return readLevel(page);
}

/** Steps the toolbar buttons until the level is `pct` (a step of the ladder 25 33 50 67 75 90 100 110 125 150 175 200). */
async function setLevel(page: Page, pct: number): Promise<void> {
  for (let i = 0; i < 16; i++) {
    const now = (await readLevel(page)).pct;
    if (now === pct) {
      await expectLevel(page, pct);
      return;
    }
    await btn(page, now < pct ? 'in' : 'out').click();
    await expect.poll(async () => (await readLevel(page)).pct, { message: `a step from ${now}%` }).not.toBe(now);
  }
  throw new Error(`the toolbar never reached ${pct}%`);
}

interface Vp {
  sl: number;
  st: number;
  cw: number;
  ch: number;
  sw: number;
  sh: number;
  /** The viewport's client box in window coordinates. */
  view: Box;
  winX: number;
  winY: number;
}

function vpState(page: Page): Promise<Vp> {
  return viewport(page).evaluate((vp) => {
    const r = vp.getBoundingClientRect();
    const left = r.left + vp.clientLeft;
    const top = r.top + vp.clientTop;
    return {
      sl: vp.scrollLeft,
      st: vp.scrollTop,
      cw: vp.clientWidth,
      ch: vp.clientHeight,
      sw: vp.scrollWidth,
      sh: vp.scrollHeight,
      view: { left, top, right: left + vp.clientWidth, bottom: top + vp.clientHeight, width: vp.clientWidth, height: vp.clientHeight },
      winX: window.scrollX,
      winY: window.scrollY,
    };
  });
}

/** The viewport state once a scroll has come to rest (a wheel scroll may be animated by the browser). */
async function restingVp(page: Page): Promise<Vp> {
  let last = '';
  await expect
    .poll(async () => {
      const v = await vpState(page);
      const k = `${v.sl}|${v.st}|${v.winX}|${v.winY}`;
      const same = k === last;
      last = k;
      return same;
    }, { message: 'the scroll comes to rest', intervals: [100, 100, 200, 200, 400], timeout: 10_000 })
    .toBe(true);
  return vpState(page);
}

/** How far the viewport can scroll on each axis (0 and 0: no scrollbar is needed), found by asking it to scroll past its end. */
function scrollRange(page: Page): Promise<{ x: number; y: number }> {
  return viewport(page).evaluate((vp) => {
    const [sl, st] = [vp.scrollLeft, vp.scrollTop];
    vp.scrollLeft = 1e7;
    vp.scrollTop = 1e7;
    const out = { x: vp.scrollLeft, y: vp.scrollTop };
    vp.scrollLeft = sl;
    vp.scrollTop = st;
    return out;
  });
}

/** Scrolls the canvas back to its left edge (a drag left then has the whole scroll range to move into). */
async function scrollToLeft(page: Page): Promise<void> {
  await viewport(page).evaluate((el) => {
    el.scrollLeft = 0;
  });
  await expect.poll(async () => (await vpState(page)).sl, { message: 'the canvas is at its left edge' }).toBe(0);
}

function boxOf(page: Page, key: string): Promise<Box> {
  return card(page, key).evaluate((el) => {
    const r = el.getBoundingClientRect();
    return { left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height };
  });
}

/** The stage coordinates (layout pixels at 100%) of a window point. */
function toStage(page: Page, p: Point): Promise<Point> {
  return page.evaluate(({ x, y }) => {
    const st = document.querySelector<HTMLElement>('[data-testid="crew-canvas"]')!;
    const r = st.getBoundingClientRect();
    const s = r.width / st.offsetWidth;
    return { x: (x - r.left) / s, y: (y - r.top) / s };
  }, p);
}

/** Where a stage point is drawn now, in window coordinates. */
function toScreen(page: Page, p: Point): Promise<Point> {
  return page.evaluate(({ x, y }) => {
    const st = document.querySelector<HTMLElement>('[data-testid="crew-canvas"]')!;
    const r = st.getBoundingClientRect();
    const s = r.width / st.offsetWidth;
    return { x: r.left + x * s, y: r.top + y * s };
  }, p);
}

/** The card under a window point, or null. */
function cardAt(page: Page, p: Point): Promise<string | null> {
  return page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-testid="agent-card"]')?.dataset.key ?? null, p);
}

/** A point on the canvas background (inside the viewport, on no card) with `room` px to its left inside the viewport. */
async function backgroundPoint(page: Page, room: number): Promise<Point> {
  const p = await page.evaluate((room) => {
    const vp = document.querySelector<HTMLElement>('[data-testid="crew-viewport"]')!;
    const r = vp.getBoundingClientRect();
    const left = r.left + vp.clientLeft;
    const top = r.top + vp.clientTop;
    for (let y = top + 6; y < Math.min(top + vp.clientHeight, innerHeight) - 6; y += 12) {
      for (let x = Math.min(left + vp.clientWidth, innerWidth) - 6; x >= left + room + 6; x -= 12) {
        const el = document.elementFromPoint(x, y);
        if (el !== null && vp.contains(el) && el.closest('[data-testid="agent-card"]') === null) return { x, y };
      }
    }
    return null;
  }, room);
  expect(p, 'a point on the canvas background').not.toBeNull();
  return p!;
}

/** A point on a card, inside the viewport and the window, with `room` px to its left inside the viewport. */
async function cardPoint(page: Page, room: number): Promise<{ p: Point; key: string }> {
  const found = await page.evaluate((room) => {
    const vp = document.querySelector<HTMLElement>('[data-testid="crew-viewport"]')!;
    const r = vp.getBoundingClientRect();
    const left = r.left + vp.clientLeft;
    const top = r.top + vp.clientTop;
    for (let y = top + 20; y < Math.min(top + vp.clientHeight, innerHeight) - 20; y += 10) {
      for (let x = left + room + 20; x < Math.min(left + vp.clientWidth, innerWidth) - 20; x += 10) {
        const key = document.elementFromPoint(x, y)?.closest<HTMLElement>('[data-testid="agent-card"]')?.dataset.key;
        if (key !== undefined) return { p: { x, y }, key };
      }
    }
    return null;
  }, room);
  expect(found, 'a point on a card inside the canvas').not.toBeNull();
  return found!;
}

/** Keyboard focus into the tree from the last toolbar button: one Tab lands on the tree's one tab stop. */
async function tabIntoTree(page: Page): Promise<string> {
  await btn(page, 'fit').focus();
  await page.keyboard.press('Tab');
  const key = await focusedKey(page);
  expect(key, 'Tab from the toolbar reaches a card').not.toBeNull();
  return key!;
}

/** Presses `key` until focus reaches the card `target` (arrow navigation only). */
async function arrowTo(page: Page, target: string, key = 'ArrowDown', max = 60): Promise<void> {
  for (let i = 0; i < max && (await focusedKey(page)) !== target; i++) await page.keyboard.press(key);
  expect(await focusedKey(page), `focus reached ${target} with ${key}`).toBe(target);
}

/**
 * Where a focused card stands against the canvas (design D6): the whole card
 * inside the viewport, or, on an axis where it is larger than the viewport
 * (less its 8 px margins), its leading edge 8 px inside. Empty when shown.
 */
function shownInCanvas(b: Box, v: Box): string[] {
  const out: string[] = [];
  if (b.width > v.width - 16) {
    if (Math.abs(b.left - (v.left + 8)) > 1) out.push(`wider than the canvas, left edge at ${b.left.toFixed(1)}, not ${(v.left + 8).toFixed(1)}`);
  } else if (b.left < v.left - 0.5 || b.right > v.right + 0.5) out.push(`x ${b.left.toFixed(1)}..${b.right.toFixed(1)} outside ${v.left.toFixed(1)}..${v.right.toFixed(1)}`);
  if (b.height > v.height - 16) {
    if (Math.abs(b.top - (v.top + 8)) > 1) out.push(`taller than the canvas, top edge at ${b.top.toFixed(1)}, not ${(v.top + 8).toFixed(1)}`);
  } else if (b.top < v.top - 0.5 || b.bottom > v.bottom + 0.5) out.push(`y ${b.top.toFixed(1)}..${b.bottom.toFixed(1)} outside ${v.top.toFixed(1)}..${v.bottom.toFixed(1)}`);
  return out;
}

/** The card is on screen: inside the window vertically, and from its left edge on (a card wider than the window shows its left part). */
async function shownInWindow(page: Page, b: Box): Promise<string[]> {
  const w = await page.evaluate(() => ({ w: innerWidth, h: innerHeight }));
  const out: string[] = [];
  if (b.top < -0.5 || b.bottom > w.h + 0.5) out.push(`y ${b.top.toFixed(1)}..${b.bottom.toFixed(1)} outside the window 0..${w.h}`);
  if (b.left < -0.5 || (b.width <= w.w && b.right > w.w + 0.5)) out.push(`x ${b.left.toFixed(1)}..${b.right.toFixed(1)} outside the window 0..${w.w}`);
  return out;
}

// ------------------------------------------------------ instrumentation

interface InputRec {
  type: string;
  key: string;
  ctrl: boolean;
  meta: boolean;
  alt: boolean;
  prevented: boolean;
  inCanvas: boolean;
}

/**
 * Records every wheel and keydown event once it has bubbled to the window,
 * with whether a handler cancelled it (test-only init script; the listeners
 * are passive, so they change nothing).
 */
async function recordInput(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const recs: unknown[] = [];
    (window as unknown as { __swInput: unknown[] }).__swInput = recs;
    const push = (e: KeyboardEvent | WheelEvent, key: string): void => {
      recs.push({
        type: e.type,
        key,
        ctrl: e.ctrlKey,
        meta: e.metaKey,
        alt: e.altKey,
        prevented: e.defaultPrevented,
        inCanvas: e.target instanceof Element && e.target.closest('.sw-canvas') !== null,
      });
    };
    window.addEventListener('wheel', (e) => push(e, ''), { passive: true });
    window.addEventListener('keydown', (e) => push(e, e.key), { passive: true });
  });
}

/** The input recorded since the last call (and clears it). */
const takeInput = (page: Page): Promise<InputRec[]> => page.evaluate(() => (window as unknown as { __swInput: InputRec[] }).__swInput.splice(0));

interface Play {
  kind: string | null;
  from: string;
  to: string;
  /** Every keyframe's transform, first to last (crew-command-wires: the light walks the wire). */
  frames: string[];
  /** The spark is drawn inside the crew stage, so the zoom scales it and the viewport clips it. */
  inStage: boolean;
  end: number | null;
  atStart: Record<string, { x: number; y: number; moving: number }>;
  scroll: { winX: number; winY: number; sl: number; st: number };
  /** The canvas viewport's top in the window when the spark starts and when it ends. */
  vpTopStart?: number;
  vpTopEnd?: number;
}

/** Wraps Element.animate to record each hand-off spark play with its first and last keyframe (as add-message-stream does). */
async function recordSparks(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const plays: Play[] = [];
    (window as unknown as { __swPlays: Play[] }).__swPlays = plays;
    const animate = Element.prototype.animate;
    Element.prototype.animate = function (this: Element, keyframes: Keyframe[] | PropertyIndexedKeyframes | null, options?: number | KeyframeAnimationOptions) {
      const anim = animate.call(this, keyframes, options);
      if (this.classList.contains('sw-spark')) {
        const list = Array.isArray(keyframes) ? keyframes : [];
        // Where every card is drawn when the spark starts, and the window and canvas scroll then.
        const atStart: Record<string, { x: number; y: number; moving: number }> = {};
        for (const el of document.querySelectorAll<HTMLElement>('[data-testid="agent-card"]')) {
          const r = el.getBoundingClientRect();
          atStart[el.dataset.agentId ?? ''] = { x: r.left + r.width / 2, y: r.top + r.height / 2, moving: el.getAnimations().length };
        }
        const vp = document.querySelector<HTMLElement>('[data-testid="crew-viewport"]');
        const p: Play = {
          kind: this.getAttribute('data-kind'),
          from: String(list[0]?.transform ?? ''),
          to: String(list[list.length - 1]?.transform ?? ''),
          frames: list.map((k) => String(k.transform ?? '')),
          inStage: this.closest('[data-testid="crew-canvas"]') !== null,
          end: null,
          atStart,
          scroll: { winX: window.scrollX, winY: window.scrollY, sl: vp?.scrollLeft ?? 0, st: vp?.scrollTop ?? 0 },
        };
        plays.push(p);
        const vpTop = (): number => document.querySelector('[data-testid="crew-viewport"]')?.getBoundingClientRect().top ?? 0;
        p.vpTopStart = vpTop();
        anim.finished.then(
          () => {
            p.end = performance.now();
            p.vpTopEnd = vpTop();
          },
          () => {
            p.end = -1;
          },
        );
      }
      return anim;
    };
  });
}

async function waitPlays(page: Page, n: number): Promise<Play[]> {
  await expect
    .poll(async () => {
      const p = await page.evaluate(() => (window as unknown as { __swPlays: Play[] }).__swPlays);
      return p.length >= n && p.every((x) => x.end !== null) ? p.length : -p.length;
    }, { timeout: 20_000, message: `${n} spark plays started and ended` })
    .toBe(n);
  return page.evaluate(() => (window as unknown as { __swPlays: Play[] }).__swPlays);
}

const translate = (t: string): Point => {
  const m = /translate\(([-\d.e]+)px, ([-\d.e]+)px\)/.exec(t);
  if (m === null) throw new Error(`not a translate: ${t}`);
  return { x: Number(m[1]), y: Number(m[2]) };
};

/** The centres of the cards for these agents, in window coordinates, once none is still moving. */
async function restingCentres(page: Page, ids: string[]): Promise<Record<string, Point>> {
  const read = (): Promise<Record<string, Point> | null> =>
    page.evaluate((ids) => {
      const out: Record<string, { x: number; y: number }> = {};
      for (const id of ids) {
        const el = [...document.querySelectorAll('[data-testid="agent-card"]')].find((e) => e.getAttribute('data-agent-id') === id);
        if (el === undefined || el.getAnimations().length > 0) return null;
        const r = el.getBoundingClientRect();
        out[id] = { x: r.left + r.width / 2, y: r.top + r.height / 2 };
      }
      return out;
    }, ids);
  await expect.poll(async () => (await read()) !== null, { timeout: 15_000, message: `cards of ${ids.join(', ')} drawn and at rest` }).toBe(true);
  return (await read())!;
}

interface WireInfo {
  from: string;
  to: string;
  link: string;
  dashAttr: string | null;
  dash: string;
  d: string;
  len: number;
  /** Distance from the path's ends to the parent's bottom centre and the child's top centre, in screen px. */
  startOff: number;
  endOff: number;
  /** Sample points along the path (10%..90%) that fall inside a card other than its two ends. */
  hidden: number;
  stroke: string;
  /** The stroke width as drawn on screen: the computed width times the stage scale. */
  screenStroke: number;
}

/** Every wire, with its ends compared to the card boxes on screen (getScreenCTM includes the stage scale). */
function readWires(page: Page): Promise<WireInfo[]> {
  return page.evaluate(() => {
    const cardEls = [...document.querySelectorAll<HTMLElement>('[data-testid="agent-card"]')];
    const box = (k: string) => cardEls.find((c) => c.dataset.key === k)?.getBoundingClientRect();
    const dist = (a: { x: number; y: number }, b: { x: number; y: number } | null) => (b === null ? Infinity : Math.hypot(a.x - b.x, a.y - b.y));
    const st = document.querySelector<HTMLElement>('[data-testid="crew-canvas"]');
    const scale = st !== null && st.offsetWidth > 0 ? st.getBoundingClientRect().width / st.offsetWidth : 1;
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
        screenStroke: Number.parseFloat(cs.strokeWidth) * scale,
      };
    });
  });
}

const joins = (w: WireInfo): boolean => w.len > 0 && w.startOff <= 1.5 && w.endOff <= 1.5;

/**
 * Every wire, once every animation has ended, runs from the parent card's
 * bottom centre to the child card's top centre as drawn on screen (within
 * 1.5 px), with a visible stroke, and no part of it runs under another card.
 * Soft, so every wire that breaks a rule is listed.
 */
async function expectWiresConnect(page: Page): Promise<WireInfo[]> {
  await settle(page);
  let last = await readWires(page);
  // A layout change is re-measured in the next frame; give it a moment before judging.
  for (const deadline = Date.now() + 3_000; Date.now() < deadline && !last.every(joins); ) {
    await page.waitForTimeout(100);
    last = await readWires(page);
  }
  for (const w of last) expect(w.stroke, `wire to ${w.to} has a stroke`).not.toBe('none');
  expect
    .soft(
      last.filter((w) => !joins(w)).map((w) => `${w.from} -> ${w.to}: starts ${w.startOff.toFixed(1)} px from the parent's bottom centre, ends ${w.endOff.toFixed(1)} px from the child's top centre`),
      'wires start and end on their cards on screen (within 1.5 px)',
    )
    .toEqual([]);
  expect.soft(last.filter((w) => w.hidden > 0).map((w) => `${w.from} -> ${w.to}: ${w.hidden} of 9 points lie under another card`), 'no wire runs under another card').toEqual([]);
  return last;
}

interface AxItem {
  key: string;
  name: string;
  description: string;
  level: number;
  focusable: boolean;
}

/** The tree items as Chromium exposes them to assistive technology (CDP accessibility tree), sorted by key. */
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
    return out.sort((a, b) => (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
  } finally {
    await cdp.detach();
  }
}

/** The buttons Chromium exposes to assistive technology, by accessible name: disabled and focusable. */
async function axButtons(page: Page): Promise<Record<string, { disabled: boolean; focusable: boolean }>> {
  const cdp = await page.context().newCDPSession(page);
  try {
    await cdp.send('Accessibility.enable');
    const { nodes } = await cdp.send('Accessibility.getFullAXTree');
    const out: Record<string, { disabled: boolean; focusable: boolean }> = {};
    for (const n of nodes) {
      if (n.ignored || n.role?.value !== 'button') continue;
      const prop = (name: string) => n.properties?.find((p) => p.name === name)?.value.value as unknown;
      out[String(n.name?.value ?? '')] = { disabled: prop('disabled') === true, focusable: prop('focusable') === true };
    }
    return out;
  } finally {
    await cdp.detach();
  }
}

/** What each card shows: name, model, status word and icon, activity, and the whole text. */
function cardContent(page: Page): Promise<Record<string, { status: string; word: string; icon: string; iconShown: boolean; activity: string; text: string }>> {
  return cards(page).evaluateAll((els) => {
    const out: Record<string, { status: string; word: string; icon: string; iconShown: boolean; activity: string; text: string }> = {};
    for (const el of els as HTMLElement[]) {
      const badge = el.querySelector('.sw-agent__state [data-testid="status-badge"]');
      const svg = badge?.querySelector('svg');
      const r = svg?.getBoundingClientRect();
      out[el.dataset.key ?? ''] = {
        status: (badge as HTMLElement | null)?.dataset.status ?? '',
        word: badge?.querySelector('.sw-status__word')?.textContent ?? '',
        icon: svg?.innerHTML ?? '',
        iconShown: r !== undefined && r.width > 0 && r.height > 0 && getComputedStyle(svg!).visibility === 'visible',
        activity: el.querySelector('[data-testid="agent-activity"]')?.textContent ?? '',
        text: (el.textContent ?? '').replace(/\s+/g, ' ').trim(),
      };
    }
    return out;
  });
}

/** Computed motion of the viewport, sizer, and stage, and the animations each runs. */
function canvasMotion(page: Page) {
  return page.evaluate(() =>
    ['[data-testid="crew-viewport"]', '.sw-crew__sizer', '[data-testid="crew-canvas"]'].map((sel) => {
      const el = document.querySelector(sel)!;
      const cs = getComputedStyle(el);
      return {
        el: sel,
        transitionProperty: cs.transitionProperty,
        transitionDuration: cs.transitionDuration,
        animationName: cs.animationName,
        animationDuration: cs.animationDuration,
        scrollBehavior: cs.scrollBehavior,
        animations: el.getAnimations().length,
      };
    }),
  );
}

/** Durations in a computed list such as "0.18s, 0s" are all zero. */
const allZero = (list: string) => list.split(',').every((d) => parseFloat(d) === 0);

/**
 * Activates a toolbar button from inside the page and reads the stage and the
 * scroll in the same task, right after the click, then again 300 ms and a
 * frame later: a change that applies in one step reads the same both times.
 */
function activateAndRead(page: Page, testid: string) {
  return page.evaluate((id) => {
    const vp = document.querySelector<HTMLElement>('[data-testid="crew-viewport"]')!;
    const st = document.querySelector<HTMLElement>('[data-testid="crew-canvas"]')!;
    const sizer = vp.firstElementChild as HTMLElement;
    const read = () => ({
      transform: getComputedStyle(st).transform,
      zoomVar: st.style.getPropertyValue('--sw-zoom'),
      sizerWidth: getComputedStyle(sizer).width,
      sizerHeight: getComputedStyle(sizer).height,
      scrollLeft: vp.scrollLeft,
      scrollTop: vp.scrollTop,
      // Transitions and animations of the canvas itself (its viewport, sizer, and stage), not of the cards inside.
      running: [vp, sizer, st].flatMap((el) => el.getAnimations()).filter((a) => a.playState === 'running').length,
    });
    const before = read();
    document.querySelector<HTMLElement>(`[data-testid="${id}"]`)!.click();
    const now = read();
    return new Promise<{ before: ReturnType<typeof read>; now: ReturnType<typeof read>; later: ReturnType<typeof read> }>((ok) =>
      setTimeout(() => requestAnimationFrame(() => ok({ before, now, later: read() })), 300),
    );
  }, testid);
}

/** A touch pinch: two touch points either side of `at`, spread from `from` to `to` px apart on each side (CDP touch input). */
async function touchPinch(cdp: CDPSession, at: Point, from: number, to: number, steps = 12): Promise<void> {
  const points = (d: number) => [
    { x: at.x - d, y: at.y, id: 1 },
    { x: at.x + d, y: at.y, id: 2 },
  ];
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: points(from) });
  for (let i = 1; i <= steps; i++) await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: points(from + ((to - from) * i) / steps) });
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] });
}

/** Stage size at 100% and the room Fit has: the viewport's client width and its maximum height, less the padding (design D5). */
function fitInputs(page: Page) {
  return viewport(page).evaluate((vp) => {
    const st = vp.querySelector<HTMLElement>('[data-testid="crew-canvas"]')!;
    const cs = getComputedStyle(vp);
    const px = (v: string) => Number.parseFloat(v) || 0;
    const padX = px(cs.paddingLeft) + px(cs.paddingRight);
    const padY = px(cs.paddingTop) + px(cs.paddingBottom);
    const maxH = px(cs.maxHeight);
    return {
      contentW: st.scrollWidth,
      contentH: st.scrollHeight,
      viewW: vp.clientWidth - padX,
      room: cs.boxSizing === 'border-box' ? maxH - padY : maxH,
    };
  });
}

const AUTH_CARDS = 12; // the full session with add-auth selected: the orchestrator, nine agents, the run group, and the unassigned helper

// ------------------------------------------------------------------- tests
// Zoom the crew canvas

test('crew-canvas › Ctrl plus wheel zooms around the pointer', { tag: ['@FR-39'] }, async ({ page, step, scanView, fanout }, info) => {
  await recordInput(page);
  await openCanvas(page, fanout, 7);
  let at: Point = { x: 0, y: 0 };

  await step('WHEN the canvas is at 100% and the viewer holds Ctrl (Cmd on macOS) and turns the wheel towards them with the pointer over a card', async () => {
    await expectLevel(page, 100);
    at = centreOf(await boxOf(page, 'ag-backend'));
    await page.mouse.move(at.x, at.y);
    expect(await cardAt(page, at), 'the pointer is over a card').toBe('ag-backend');
    await takeInput(page);
    await page.keyboard.down('Control');
    await page.mouse.wheel(0, 100);
    await page.keyboard.up('Control');
  });

  await step('THEN the canvas zooms out, the toolbar shows a lower percentage, and the card under the pointer stays under the pointer', async () => {
    const l = await settledLevel(page);
    expect(l.pct, 'the toolbar shows a lower percentage').toBeLessThan(100);
    expect(l.scale, 'the stage is drawn smaller').toBeLessThan(1);
    expect(Math.round(l.scale * 100), 'the toolbar shows the drawn level').toBe(l.pct);
    expect(await cardAt(page, at), 'the card under the pointer stays under the pointer').toBe('ag-backend');
    const wheels = (await takeInput(page)).filter((r) => r.type === 'wheel').map((r) => ({ ctrl: r.ctrl, prevented: r.prevented }));
    expect(wheels, 'the Ctrl-wheel was taken (cancelled), not left to the browser zoom').toEqual([{ ctrl: true, prevented: true }]);
    await expect(live(page), 'announced politely once the gesture settles').toHaveText(fill('crew.zoom.announce', { level: l.pct }));
    await scanView(`zoomed out with Ctrl-wheel to ${l.pct}%`);
  });

  await step('AND from 100% again, with Cmd (Meta) held instead of Ctrl, the same turn zooms out with the card still under the pointer', async () => {
    await btn(page, 'level').click();
    await expectLevel(page, 100);
    at = centreOf(await boxOf(page, 'ag-backend'));
    await page.mouse.move(at.x, at.y);
    await takeInput(page);
    await page.keyboard.down('Meta');
    await page.mouse.wheel(0, 100);
    await page.keyboard.up('Meta');
    const l = await settledLevel(page);
    expect(l.pct).toBeLessThan(100);
    expect(await cardAt(page, at)).toBe('ag-backend');
    expect((await takeInput(page)).filter((r) => r.type === 'wheel').map((r) => ({ meta: r.meta, prevented: r.prevented }))).toEqual([{ meta: true, prevented: true }]);
    await expect(live(page)).toHaveText(fill('crew.zoom.announce', { level: l.pct }));
  });

  await step('AND from 100%, turning the wheel away from them zooms in with the point under the pointer kept in place (within 1 px)', async () => {
    // Zooming out, a crew smaller than the canvas is centred across and pinned to the top, so the point can
    // move while the card stays under the pointer (above). Zooming in from 100% leaves scroll room on both
    // axes, so the point itself must stay put (requirement: "keeping the point under the pointer in place").
    // The canvas now spans the crew region and is up to 85% of the window tall (agent-detail-drawer), so this
    // fan-out fits at 100% and zooming in grows the viewport first: the vertical scroll room one step gives is
    // only what the crew then overflows (27 px at 113% at 1280 x 800). The point is therefore taken on the orchestrator's
    // card at the top of the crew, which moves less than that; a point lower down cannot be kept in place.
    await btn(page, 'level').click();
    await expectLevel(page, 100);
    const p = centreOf(await boxOf(page, 'main'));
    await page.mouse.move(p.x, p.y);
    const content = await toStage(page, p);
    await page.keyboard.down('Control');
    await page.mouse.wheel(0, -100);
    await page.keyboard.up('Control');
    const l = await settledLevel(page);
    expect(l.pct).toBeGreaterThan(100);
    const now = await toScreen(page, content);
    await attach(info, 'anchor on zoom in', { pointer: p, stagePoint: content, drawnAt: now, level: l, viewport: await vpState(page) });
    expect(dist(now, p), 'the content point under the pointer is still under it').toBeLessThanOrEqual(1);
    expect(await cardAt(page, p)).toBe('main');
  });
});

test('crew-canvas › Plain wheel is not taken', { tag: ['@FR-39'] }, async ({ page, step, fanout }) => {
  await recordInput(page);
  await openCanvas(page, fanout, 7);
  let before: Vp | undefined;

  await step('WHEN the viewer turns the wheel over the canvas without Ctrl or Cmd', async () => {
    const at = centreOf(await boxOf(page, 'ag-planner'));
    await page.mouse.move(at.x, at.y);
    before = await vpState(page);
    await takeInput(page);
    await page.mouse.wheel(0, 120);
  });

  await step('THEN the zoom level does not change and the wheel event is not cancelled, so the canvas or the page scrolls', async () => {
    await expect
      .poll(async () => {
        const v = await vpState(page);
        return v.st + v.winY;
      }, { message: 'the canvas or the page scrolled' })
      .toBeGreaterThan(before!.st + before!.winY);
    await page.waitForTimeout(600); // past the 500 ms a wheel zoom waits before it is announced
    const l = await expectLevel(page, 100);
    expect(l.zoomVar).toBe('1');
    const wheels = (await takeInput(page)).filter((r) => r.type === 'wheel').map((r) => ({ ctrl: r.ctrl, meta: r.meta, prevented: r.prevented }));
    expect(wheels, 'the plain wheel was left to the browser').toEqual([{ ctrl: false, meta: false, prevented: false }]);
    await expect(live(page), 'nothing announced').toHaveText('');
  });
});

// A named group (not an anonymous one): web/scripts/e2e-shard.mjs splits a long project per test with an
// anchored --grep of the title path, which an empty group title would break.
test.describe('with touch input', () => {
  // Touch input for the touch pinch; the layout has no coarse-pointer rule, so it is the same layout.
  test.use({ hasTouch: true });

  test('crew-canvas › Pinch zooms', { tag: ['@FR-39'] }, async ({ page, step, scanView, fanout }, info) => {
    await recordInput(page);
    await openCanvas(page, fanout, 7);
    const cdp = await page.context().newCDPSession(page);
    try {
      let at: Point = { x: 0, y: 0 };
      let content: Point = { x: 0, y: 0 };
      let before: Vp | undefined;

      await step('WHEN the viewer spreads two fingers on a touch screen over the canvas', async () => {
        await expectLevel(page, 100);
        at = centreOf(await boxOf(page, 'ag-planner'));
        content = await toStage(page, at);
        before = await vpState(page);
        // 1.6 times apart in 48 moves, about 0.8 s of a real pinch at 60 Hz.
        await touchPinch(cdp, at, 40, 64, 48);
      });

      await step('THEN the canvas zooms in around the point between the fingers', async () => {
        const l = await settledLevel(page);
        expect(l.pct, 'zoomed in').toBeGreaterThan(100);
        const now = await toScreen(page, content);
        const after = await vpState(page);
        const scroll = (v: Vp) => ({ winX: v.winX, winY: v.winY, sl: v.sl, st: v.st });
        await attach(info, 'touch pinch', { between: at, stagePoint: content, drawnAt: now, level: l, scrollBefore: scroll(before!), scrollAfter: scroll(after) });
        expect.soft(dist(now, at), `touch: the point between the fingers stays between them (within 2 px); drawn at ${now.x.toFixed(2)},${now.y.toFixed(2)} for ${at.x.toFixed(2)},${at.y.toFixed(2)}`).toBeLessThanOrEqual(2);
        await expect(live(page)).toHaveText(fill('crew.zoom.announce', { level: l.pct }));
      });

      await step('WHEN the viewer pinches outward on a trackpad over the canvas (Chromium delivers the pinch as Ctrl-wheel events)', async () => {
        await btn(page, 'level').click();
        await expectLevel(page, 100);
        await showCanvas(page);
        at = centreOf(await boxOf(page, 'ag-planner'));
        content = await toStage(page, at);
        before = await vpState(page);
        await takeInput(page);
        // Chromium's own trackpad pinch, as Ctrl-wheel events (about 30 of them at this speed, as a real pinch sends).
        await cdp.send('Input.synthesizePinchGesture', { x: at.x, y: at.y, scaleFactor: 2, relativeSpeed: 400, gestureSourceType: 'mouse' });
      });

      await step('THEN the canvas zooms in around the point between the fingers', async () => {
        const l = await settledLevel(page);
        expect(l.pct, 'zoomed in').toBeGreaterThan(100);
        const wheels = (await takeInput(page)).filter((r) => r.type === 'wheel');
        expect(wheels.length, 'the pinch arrived as wheel events').toBeGreaterThan(0);
        expect(wheels.filter((w) => !w.ctrl || !w.prevented), 'every pinch wheel event had Ctrl and was taken').toEqual([]);
        const now = await toScreen(page, content);
        const after = await vpState(page);
        const scroll = (v: Vp) => ({ winX: v.winX, winY: v.winY, sl: v.sl, st: v.st });
        await attach(info, 'trackpad pinch', { between: at, stagePoint: content, drawnAt: now, level: l, wheelEvents: wheels.length, scrollBefore: scroll(before!), scrollAfter: scroll(after) });
        expect.soft(dist(now, at), `trackpad: the point between the fingers stays between them (within 2 px); drawn at ${now.x.toFixed(2)},${now.y.toFixed(2)} for ${at.x.toFixed(2)},${at.y.toFixed(2)}`).toBeLessThanOrEqual(2);
        await scanView(`after a trackpad pinch, ${l.pct}%`);
      });
    } finally {
      await cdp.detach();
    }
  });
});

test('crew-canvas › Clamped range', { tag: ['@FR-39'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);

  /** Every way to zoom in (or out): the button (also from the keyboard), the keys, and Ctrl-wheel. */
  const tryAll = async (dir: 'in' | 'out'): Promise<void> => {
    // force: a real mouse click on a button marked aria-disabled, which Playwright would otherwise wait on.
    await btn(page, dir).click({ force: true });
    await btn(page, dir).press('Enter');
    await tabIntoTree(page);
    for (const k of dir === 'in' ? ['+', '='] : ['-']) await page.keyboard.press(k);
    await showCanvas(page);
    const v = (await vpState(page)).view;
    await page.mouse.move((v.left + v.right) / 2, (v.top + v.bottom) / 2);
    await page.keyboard.down('Control');
    for (let i = 0; i < 3; i++) await page.mouse.wheel(0, dir === 'in' ? -100 : 100);
    await page.keyboard.up('Control');
    await page.waitForTimeout(200);
  };

  await step('WHEN the canvas is at 200% and the viewer zooms in again by any means', async () => {
    await setLevel(page, 200);
    await tryAll('in');
  });

  await step('THEN the zoom level stays at 200%', async () => {
    const l = await expectLevel(page, 200);
    expect(l.zoomVar).toBe('2');
    expect(l.scale).toBeCloseTo(2, 3);
    await scanView('200%, the upper limit');
  });

  await step('AND likewise it never goes below 25%', async () => {
    await setLevel(page, 25);
    await tryAll('out');
    const l = await expectLevel(page, 25);
    expect(l.zoomVar).toBe('0.25');
    expect(l.scale).toBeCloseTo(0.25, 3);
    await scanView('25%, the lower limit');
  });
});

// Zoom controls without a gesture

test('crew-canvas › Buttons step through levels', { tag: ['@FR-39', '@FR-84'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);

  await step('WHEN the canvas is at 100% and the viewer activates zoom in with the keyboard', async () => {
    await expectLevel(page, 100);
    await expect(bar(page)).toHaveRole('group');
    await expect(bar(page)).toHaveAccessibleName(msg('crew.zoom.group'));
    await expect(btn(page, 'out')).toHaveAccessibleName(msg('crew.zoom.out'));
    await expect(btn(page, 'level')).toHaveAccessibleName(fill('crew.zoom.reset', { level: 100 }));
    await expect(btn(page, 'in')).toHaveAccessibleName(msg('crew.zoom.in'));
    await expect(btn(page, 'fit')).toHaveAccessibleName(msg('crew.zoom.fit'));
    for (const w of ['out', 'level', 'in', 'fit'] as const) {
      const b = (await btn(page, w).boundingBox())!;
      expect(Math.min(b.width, b.height), `${w} button is at least 32 x 32 CSS px`).toBeGreaterThanOrEqual(32);
    }
    await scanView('toolbar at 100%');
    await btn(page, 'out').focus();
    await page.keyboard.press('Tab'); // the level button
    await page.keyboard.press('Tab'); // zoom in
    await expect(btn(page, 'in')).toBeFocused();
    await page.keyboard.press('Enter');
  });

  await step('THEN the level becomes the next step above 100%, the percentage button shows it, and a polite live region announces it', async () => {
    const l = await expectLevel(page, 110);
    expect(l.zoomVar).toBe('1.1');
    await expect(btn(page, 'level')).toHaveAccessibleName(fill('crew.zoom.reset', { level: 110 }));
    await expect(live(page)).toHaveRole('status'); // role status: a polite live region
    await expect(live(page)).toHaveText(fill('crew.zoom.announce', { level: 110 }));
    await expect(btn(page, 'in'), 'focus stays on the button').toBeFocused();
    // Space activates it too, to the next step.
    await page.keyboard.press('Space');
    await expectLevel(page, 125);
    await expect(live(page)).toHaveText(fill('crew.zoom.announce', { level: 125 }));
    await scanView('toolbar at 125%');
  });
});

test('crew-canvas › Keys inside the canvas', { tag: ['@FR-39', '@FR-84'] }, async ({ page, step, scanView, fanout }) => {
  await recordInput(page);
  await openCanvas(page, fanout, 7);
  let key = '';
  const seen: number[] = [];

  await step('WHEN a card has focus and the viewer presses `-`, then `0`', async () => {
    key = await tabIntoTree(page);
    await takeInput(page);
    await page.keyboard.press('-');
    await expect.poll(async () => (await readLevel(page)).pct).toBeLessThan(100);
    seen.push((await readLevel(page)).pct);
    await expect(card(page, key)).toBeFocused();
    await page.keyboard.press('0');
    await expect.poll(async () => (await readLevel(page)).pct).toBe(100);
    seen.push((await readLevel(page)).pct);
  });

  await step('THEN the canvas zooms out one step, then returns to 100%, and focus stays on the card', async () => {
    expect(seen, 'one step down the ladder, then 100%').toEqual([90, 100]);
    await expectLevel(page, 100);
    await expect(card(page, key)).toBeFocused();
    await expect(live(page)).toHaveText(fill('crew.zoom.announce', { level: 100 }));
    const keys = (await takeInput(page)).filter((r) => r.type === 'keydown').map((r) => ({ key: r.key, prevented: r.prevented }));
    expect(keys, 'both keys were taken by the canvas').toEqual([
      { key: '-', prevented: true },
      { key: '0', prevented: true },
    ]);
    // `+` and `=` zoom in from a card as well.
    await page.keyboard.press('+');
    await expectLevel(page, 110);
    await page.keyboard.press('=');
    await expectLevel(page, 125);
    await expect(card(page, key)).toBeFocused();
    await scanView('keys inside the canvas, 125%');
  });
});

test('crew-canvas › Browser shortcuts left alone', { tag: ['@FR-39'] }, async ({ page, step, fanout }) => {
  await recordInput(page);
  await openCanvas(page, fanout, 7);
  const chords = ['Control++', 'Control+=', 'Control+-', 'Control+0', 'Meta++', 'Alt++'];
  const outside = ['+', '=', '-', '0'];

  await step('WHEN the viewer presses Ctrl and `+`, or presses `+` while focus is outside the canvas', async () => {
    await tabIntoTree(page);
    await takeInput(page);
    for (const k of chords) await page.keyboard.press(k);
    await page.getByTestId('view-toggle').focus(); // a header button, outside the canvas
    for (const k of outside) await page.keyboard.press(k);
  });

  await step('THEN the canvas zoom does not change and the key event is not cancelled', async () => {
    await page.waitForTimeout(150);
    const l = await expectLevel(page, 100);
    expect(l.zoomVar).toBe('1');
    const keys = (await takeInput(page)).filter((r) => r.type === 'keydown' && !['Control', 'Meta', 'Alt', 'Shift'].includes(r.key));
    expect(keys.map((k) => k.key), 'every key reached the window').toHaveLength(chords.length + outside.length);
    expect(keys.slice(0, chords.length).every((k) => k.inCanvas), 'the chords were pressed on a card').toBe(true);
    expect(keys.slice(chords.length).some((k) => k.inCanvas), 'the plain keys were pressed outside the canvas').toBe(false);
    expect(keys.filter((k) => k.prevented).map((k) => `${k.ctrl ? 'Ctrl+' : ''}${k.meta ? 'Meta+' : ''}${k.alt ? 'Alt+' : ''}${k.key}`), 'no key event was cancelled').toEqual([]);
    await expect(live(page), 'nothing announced').toHaveText('');
  });
});

test('crew-canvas › Limits shown on the buttons', { tag: ['@FR-39', '@FR-84'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);

  await step('WHEN the canvas is at 25%', async () => {
    await setLevel(page, 25);
  });

  await step('THEN zoom out is disabled and says so to assistive technology, and zoom in stays enabled', async () => {
    await expect(btn(page, 'out')).toHaveAttribute('aria-disabled', 'true');
    await expect(btn(page, 'out')).toBeDisabled();
    await expect(page.getByRole('button', { name: msg('crew.zoom.out'), exact: true, disabled: true })).toHaveCount(1);
    await expect(btn(page, 'in')).toBeEnabled();
    await expect(btn(page, 'in')).not.toHaveAttribute('aria-disabled', 'true');
    const ax = await axButtons(page);
    expect(ax[msg('crew.zoom.out')], 'zoom out in the accessibility tree').toEqual({ disabled: true, focusable: true });
    expect(ax[msg('crew.zoom.in')], 'zoom in in the accessibility tree').toEqual({ disabled: false, focusable: true });
    // Still focusable (keyboard focus never drops to the page), and activating it does nothing.
    await btn(page, 'out').focus();
    await expect(btn(page, 'out')).toBeFocused();
    await page.keyboard.press('Enter');
    await expectLevel(page, 25);
    await scanView('zoom out disabled at 25%');
  });

  await step('AND at 200% zoom in is disabled the same way and zoom out is enabled', async () => {
    await setLevel(page, 200);
    await expect(btn(page, 'in')).toHaveAttribute('aria-disabled', 'true');
    await expect(btn(page, 'in')).toBeDisabled();
    await expect(btn(page, 'out')).toBeEnabled();
    const ax = await axButtons(page);
    expect(ax[msg('crew.zoom.in')]).toEqual({ disabled: true, focusable: true });
    expect(ax[msg('crew.zoom.out')]).toEqual({ disabled: false, focusable: true });
  });
});

test('crew-canvas › Bahasa Indonesia', { tag: ['@FR-39', '@FR-82'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);

  await step('WHEN the dashboard language is Bahasa Indonesia', async () => {
    await page.getByRole('button', { name: `${msg('lang.code.id')}: ${msg('lang.name.id')}` }).click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'id');
  });

  await step("THEN every toolbar name, the announced level, and the toolbar's label are in Bahasa Indonesia", async () => {
    for (const k of ZOOM_KEYS) expect(msgIn(ID, k), `${k} has its own Indonesian text`).not.toBe(msgIn(EN, k));
    await expect(bar(page)).toHaveAccessibleName(msgIn(ID, 'crew.zoom.group'));
    await expect(btn(page, 'out')).toHaveAccessibleName(msgIn(ID, 'crew.zoom.out'));
    await expect(btn(page, 'level')).toHaveAccessibleName(fillIn(ID, 'crew.zoom.reset', { level: 100 }));
    await expect(btn(page, 'in')).toHaveAccessibleName(msgIn(ID, 'crew.zoom.in'));
    await expect(btn(page, 'fit')).toHaveAccessibleName(msgIn(ID, 'crew.zoom.fit'));
    await btn(page, 'in').click();
    await expectLevel(page, 110);
    await expect(live(page)).toHaveText(fillIn(ID, 'crew.zoom.announce', { level: 110 }));
    await expect(btn(page, 'level')).toHaveAccessibleName(fillIn(ID, 'crew.zoom.reset', { level: 110 }));
    await scanView('toolbar in Bahasa Indonesia, 110%');
  });
});

exportTest('crew-canvas › Exported page', { tag: ['@FR-39', '@FR-70', '@SEC-08'] }, async ({ page, step, scanView, requests, problems, cspViolations }, info) => {
  const log = fanoutSession();
  const file = info.outputPath('fanout.events.jsonl');
  writeFileSync(file, log.jsonl(), { mode: 0o600 });
  const dir = makeProject(info.outputPath('project'), [{ id: log.id, log: file }]);
  const run = runExport(dir, ['-o', 'zoom.html']);
  await info.attach(`$ ${run.cmd}`, { body: `exit ${run.code}\n--- stdout\n${run.stdout}--- stderr\n${run.stderr}`, contentType: 'text/plain' });
  expect(run.code, run.stderr).toBe(0);
  const html = join(dir, 'zoom.html');
  const csp = /<meta http-equiv="Content-Security-Policy" content="([^"]*)"/.exec(readFileSync(html, 'utf8'))?.[1] ?? '';
  const styleSrc = csp.split(';').map((d) => d.trim()).find((d) => d.startsWith('style-src')) ?? '';
  const levels: Level[] = [];

  await step('WHEN an exported HTML page is opened from disk and the viewer uses the zoom buttons', async () => {
    // The page allows styles by hash only, so a style attribute or <style> element would be refused (ADR-061).
    expect(styleSrc, 'the export page allows styles by hash only').toMatch(/^style-src 'sha256-[^']+'$/);
    const res = await page.goto(fileUrl(html));
    expect(res?.status() ?? 200, 'file:// load').toBe(200);
    await expect(page.getByTestId('export-notice')).toBeVisible();
    await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended');
    await expect(cards(page)).toHaveCount(7);
    levels.push(await expectLevel(page, 100));
    await showCanvas(page, false); // only the toolbar is used here; at 400 the export page's viewport ends below the window
    await btn(page, 'in').click();
    levels.push(await expectLevel(page, 110));
    await btn(page, 'out').click();
    await btn(page, 'out').click();
    levels.push(await expectLevel(page, 90));
    await btn(page, 'fit').click();
    levels.push(await settledLevel(page));
    await btn(page, 'level').click();
    levels.push(await expectLevel(page, 100));
  });

  await step('THEN the canvas zooms as on the live dashboard and the page reports no Content-Security-Policy violation', async () => {
    await attach(info, 'levels', levels);
    expect(levels.map((l) => l.zoomVar).filter((v, i) => i !== 3), 'the ladder steps, as on the dashboard').toEqual(['1', '1.1', '0.9', '1']);
    expect(levels[3]!.pct, 'Fit never goes above 100%').toBeLessThanOrEqual(100);
    for (const l of levels) expect(Math.round(l.scale * 100), `stage drawn at ${l.text}`).toBe(l.pct);
    const sizer = await viewport(page).evaluate((vp) => {
      const s = vp.firstElementChild as HTMLElement;
      return { width: s.style.width, height: s.style.height };
    });
    expect(sizer, 'the sizer was sized through the CSSOM').toEqual({ width: expect.stringMatching(/px$/), height: expect.stringMatching(/px$/) });
    expect(await cspViolations(), 'Content-Security-Policy violations').toEqual([]);
    expect(problems, 'console errors, page errors, dialogs').toEqual([]);
    expect(requests, 'the only request is the export file itself (NFR-10)').toEqual([fileUrl(html)]);
    await scanView('export page after zooming');
  });
});

// Pan the crew canvas

test('crew-canvas › Drag pans', { tag: ['@FR-39'] }, async ({ page, step, scanView, fanout }, info) => {
  await openCanvas(page, fanout, 7);
  let before: Vp | undefined;
  let ref: Box | undefined;

  await step('WHEN the crew is larger than the canvas and the viewer presses the mouse on the canvas background and drags left by 200 px', async () => {
    await setLevel(page, 200);
    await showCanvas(page);
    await scrollToLeft(page);
    before = await vpState(page);
    expect(before.sw - before.cw - before.sl, 'the crew reaches more than 200 px past the right edge of the canvas').toBeGreaterThan(200);
    const start = await backgroundPoint(page, 200);
    ref = await boxOf(page, 'main');
    await attach(info, 'drag', { start, before });
    await page.mouse.move(start.x, start.y);
    await page.mouse.down();
    await page.mouse.move(start.x - 200, start.y, { steps: 20 });
    await page.mouse.up();
  });

  await step('THEN the canvas content moves left by 200 px and no card is opened', async () => {
    const after = await vpState(page);
    const moved = await boxOf(page, 'main');
    expect(moved.left - ref!.left, 'a card moved left by 200 px').toBeCloseTo(-200, 0);
    expect(moved.top - ref!.top, 'and not up or down').toBeCloseTo(0, 0);
    expect(after.sl - before!.sl, 'the canvas scrolled by 200 px').toBeCloseTo(200, 0);
    await page.waitForTimeout(150);
    await expect(panel(page), 'no detail panel').toHaveCount(0);
    await expect(page.locator('[data-testid="agent-card"][aria-selected="true"]'), 'no card selected').toHaveCount(0);
    await expectLevel(page, 200);
    await scanView('panned at 200%');
  });
});

test('crew-canvas › Drag that starts on a card', { tag: ['@FR-39'] }, async ({ page, step, fanout }) => {
  await openCanvas(page, fanout, 7);
  let before: Vp | undefined;
  let key = '';

  await step('WHEN the viewer presses on a card, moves the pointer 50 px, and releases', async () => {
    await setLevel(page, 200);
    await showCanvas(page);
    await scrollToLeft(page);
    before = await vpState(page);
    expect(before.sw - before.cw - before.sl, 'room to pan by 50 px').toBeGreaterThan(50);
    const hit = await cardPoint(page, 50);
    key = hit.key;
    await page.mouse.move(hit.p.x, hit.p.y);
    await page.mouse.down();
    await page.mouse.move(hit.p.x - 50, hit.p.y, { steps: 10 });
    await page.mouse.up();
  });

  await step("THEN the canvas pans and the card's detail panel does not open", async () => {
    const after = await vpState(page);
    expect(after.sl - before!.sl, 'the canvas scrolled by 50 px').toBeCloseTo(50, 0);
    await page.waitForTimeout(150);
    await expect(panel(page), 'no detail panel').toHaveCount(0);
    await expect(card(page, key)).toHaveAttribute('aria-selected', 'false');
  });
});

test('crew-canvas › Click still selects', { tag: ['@FR-39', '@FR-35'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);
  let before: Vp | undefined;
  let key = '';

  await step('WHEN the viewer presses and releases on a card without moving the pointer', async () => {
    await setLevel(page, 150);
    await showCanvas(page);
    before = await vpState(page);
    const hit = await cardPoint(page, 0);
    key = hit.key;
    await page.mouse.move(hit.p.x, hit.p.y);
    await page.mouse.down();
    await page.mouse.up();
  });

  await step("THEN the card's detail panel opens as before", async () => {
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', key);
    await expect(card(page, key)).toHaveAttribute('aria-selected', 'true');
    const after = await vpState(page);
    expect({ sl: after.sl, st: after.st }, 'a click does not pan').toEqual({ sl: before!.sl, st: before!.st });
    await expectLevel(page, 150);
    await scanView('detail panel opened by a click at 150%');
  });
});

test('crew-canvas › Space and drag', { tag: ['@FR-39', '@FR-84'] }, async ({ page, step, scanView, fanout }) => {
  await recordInput(page);
  await openCanvas(page, fanout, 7);
  let before: Vp | undefined;
  let during: Vp | undefined;
  let cursor = '';

  await step('WHEN focus is not on a card, button, or text field and the viewer holds Space while dragging over the canvas', async () => {
    await setLevel(page, 200);
    await showCanvas(page);
    await scrollToLeft(page);
    await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
    expect(await page.evaluate(() => document.activeElement === document.body), 'focus is on the page itself').toBe(true);
    // Over a card: with Space held, a press anywhere on the canvas pans at once.
    const hit = await cardPoint(page, 120);
    await page.mouse.move(hit.p.x, hit.p.y);
    before = await vpState(page);
    expect(before.sw - before.cw - before.sl, 'room to pan by 120 px').toBeGreaterThan(120);
    await takeInput(page);
    await page.keyboard.down('Space');
    await expect(viewport(page), 'pan mode is armed').toHaveClass(/sw-crew__scroll--armed/);
    cursor = await viewport(page).evaluate((el) => getComputedStyle(el).cursor);
    await page.mouse.down();
    await page.mouse.move(hit.p.x - 120, hit.p.y, { steps: 12 });
    await page.mouse.up();
    during = await vpState(page);
    await page.keyboard.up('Space');
  });

  await step('THEN the canvas pans, and releasing Space ends pan mode', async () => {
    expect(cursor, 'the cursor shows pan mode').toBe('grab');
    expect(during!.sl - before!.sl, 'the canvas scrolled by 120 px').toBeCloseTo(120, 0);
    expect(during!.winY, 'Space did not scroll the page').toBe(before!.winY);
    const space = (await takeInput(page)).filter((r) => r.type === 'keydown' && r.key === ' ');
    expect(space.map((r) => r.prevented), 'the Space press was taken for pan mode').toEqual([true]);
    await expect(viewport(page), 'pan mode ended').not.toHaveClass(/sw-crew__scroll--armed/);
    await expect(panel(page), 'the drag opened nothing').toHaveCount(0);
    // A press and release on a card is a click again.
    await page.waitForTimeout(150);
    const hit = await cardPoint(page, 0);
    await page.mouse.click(hit.p.x, hit.p.y);
    await expect(panel(page)).toHaveAttribute('data-agent', hit.key);
    await scanView('after Space and drag, a click opens a card');
  });
});

test('crew-canvas › Space on a card keeps its meaning', { tag: ['@FR-39', '@FR-35', '@FR-84'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);
  let key = '';
  let armed = true;

  await step('WHEN a card has focus and the viewer presses Space', async () => {
    const over = centreOf(await boxOf(page, 'main'));
    await page.mouse.move(over.x, over.y); // the pointer over the canvas, where Space would arm pan mode
    key = await tabIntoTree(page);
    await page.keyboard.down('Space');
    armed = await viewport(page).evaluate((el) => el.classList.contains('sw-crew__scroll--armed'));
    await page.keyboard.up('Space');
  });

  await step('THEN the card opens its detail panel as before and no pan mode starts', async () => {
    expect(armed, 'no pan mode while Space was held').toBe(false);
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', key);
    await expect(panel(page), 'focus moved into the panel').toBeFocused();
    await expect(viewport(page)).not.toHaveClass(/sw-crew__scroll--armed/);
    await scanView('Space on a card opened its panel');
  });
});

test('crew-canvas › Pan without dragging', { tag: ['@FR-39', '@FR-84'] }, async ({ page, step, scanView, crew20 }, info) => {
  await openCanvas(page, crew20, 21);
  const keys = await cardKeys(page);
  const last = keys[keys.length - 1]!;

  await step('WHEN a viewer who cannot drag needs to reach a card outside the visible part', async () => {
    await setLevel(page, 200);
    await showCanvas(page);
    expect(inside(await boxOf(page, last), (await vpState(page)).view), `${last} is outside the visible part`).toBe(false);
  });

  await step('THEN they can use the canvas scrollbars, Fit, or move keyboard focus to the card, and no part of the crew is reachable only by dragging', async () => {
    // Keyboard focus: every card, reached by arrows from the first, is shown in the canvas when it gets focus.
    const first = await tabIntoTree(page);
    const visited = [first];
    const missed: string[] = [];
    for (let i = 0; i < keys.length + 2; i++) {
      const k = (await focusedKey(page))!;
      const problems = shownInCanvas(await boxOf(page, k), (await vpState(page)).view);
      if (problems.length > 0) missed.push(`${k}: ${problems.join('; ')}`);
      await page.keyboard.press('ArrowDown');
      const next = await focusedKey(page);
      if (next === null || next === k) break;
      visited.push(next);
    }
    expect([...visited].sort(), 'every card is reached by keyboard focus').toEqual([...keys].sort());
    expect(missed, 'each card is shown in the canvas when it gets focus').toEqual([]);
    await expectLevel(page, 200);

    // Scrollbars: the canvas is a native scroll container whose range covers the crew; a plain wheel (the
    // scrolling a scrollbar, touchpad, or touch screen gives) brings the last card's top-left corner into view.
    const cs = await viewport(page).evaluate((el) => ({ x: getComputedStyle(el).overflowX, y: getComputedStyle(el).overflowY, gutter: getComputedStyle(el).scrollbarGutter }));
    expect(cs, 'a native scroll container on both axes').toMatchObject({ x: 'auto', y: 'auto' });
    await viewport(page).evaluate((el) => {
      el.scrollLeft = 0;
      el.scrollTop = 0;
    });
    await showCanvas(page);
    const v0 = (await vpState(page)).view;
    await page.mouse.move((v0.left + v0.right) / 2, (v0.top + v0.bottom) / 2);
    let corner = false;
    for (let i = 0; i < 80 && !corner; i++) {
      const v = (await vpState(page)).view;
      const b = await boxOf(page, last);
      corner = b.left >= v.left && b.top >= v.top && b.left < v.right - 20 && b.top < v.bottom - 20;
      if (corner) break;
      const dx = b.left < v.left ? -80 : b.left > v.right - 60 ? 80 : 0;
      const dy = b.top < v.top ? -120 : b.top > v.bottom - 60 ? 120 : 0;
      await page.mouse.wheel(dx, dy);
      await page.waitForTimeout(30);
    }
    expect(corner, `scrolling without a drag brings ${last} into view`).toBe(true);

    // Fit: the whole crew in the canvas when it fits at 25% or more; otherwise 25% from the top, the rest by scrolling (above).
    await btn(page, 'fit').click();
    const l = await settledLevel(page);
    const f = await fitInputs(page);
    const need = Math.min(1, f.viewW / f.contentW, f.room / f.contentH);
    await attach(info, 'fit', { level: l, need, inputs: f });
    if (need >= 0.25) {
      const v = (await vpState(page)).view;
      const out: string[] = [];
      for (const k of keys) if (!inside(await boxOf(page, k), v)) out.push(k);
      expect(out, 'after Fit every card is in the canvas').toEqual([]);
    } else {
      expect(l.zoomVar, 'Fit stops at 25%').toBe('0.25');
    }
    await scanView(`after Fit, ${l.pct}%`);
  });
});

// Fit the crew to the canvas

test('crew-canvas › Large crew', { tag: ['@FR-39'] }, async ({ page, step, scanView, crew20, crew8 }, info) => {
  // A 20-agent crew needs 22.6% to fit a 400 px canvas (one card per row), below the 25% floor: that is the
  // "Crew too large for 25%" case. At 400 the large-crew case is shown with 8 agents.
  const narrow = (page.viewportSize()?.width ?? 1280) < 560;
  const n = narrow ? 8 : 20;
  if (narrow) info.annotations.push({ type: 'data', description: '400 px: a 20-agent crew does not fit at 25% (it needs 22.6%), so this run uses an 8-agent crew, which needs 51.8%' });
  info.annotations.push({ type: 'spec', description: 'The scenario says "wider than the canvas"; rows wrap at the canvas width at 100% (design non-goal), so a crew larger than the canvas is taller than it, never wider.' });
  await openCanvas(page, narrow ? crew8 : crew20, n + 1);
  let f: Awaited<ReturnType<typeof fitInputs>> | undefined;

  await step(`WHEN a ${n}-agent crew is larger than the canvas at 100% and the viewer activates Fit`, async () => {
    await expectLevel(page, 100);
    f = await fitInputs(page);
    const r = await scrollRange(page);
    expect(r.y, 'at 100% the crew overflows the canvas (taller than it)').toBeGreaterThan(0);
    await btn(page, 'fit').click();
  });

  await step('THEN the zoom level drops to the largest level at which every card is visible, and no scrollbar is needed', async () => {
    const l = await settledLevel(page);
    const level = Number.parseFloat(l.zoomVar);
    const largest = Math.min(1, f!.viewW / f!.contentW, f!.room / f!.contentH);
    await attach(info, 'fit', { level: l, largest, inputs: f });
    expect(level, 'below 100% and not below 25%').toBeLessThan(1);
    expect(level).toBeGreaterThanOrEqual(0.25);
    expect(Math.abs(level - largest), `the largest level that fits (${largest.toFixed(5)}), to four decimals`).toBeLessThanOrEqual(0.00005);
    expect(f!.contentH * (level + 0.005) > f!.room || f!.contentW * (level + 0.005) > f!.viewW, 'half a percent more would not fit').toBe(true);
    expect(await scrollRange(page), 'no scrollbar is needed').toEqual({ x: 0, y: 0 });
    const v = (await vpState(page)).view;
    const out: string[] = [];
    for (const k of await cardKeys(page)) if (!inside(await boxOf(page, k), v)) out.push(k);
    expect(out, 'every card is visible in the canvas').toEqual([]);
    await scanView(`large crew after Fit, ${l.pct}%`);
  });
});

test('crew-canvas › Small crew', { tag: ['@FR-39'] }, async ({ page, step, scanView, full }, info) => {
  await openCanvas(page, full, 2, '');

  await step('WHEN a crew of two cards already fits at 100% and the viewer activates Fit', async () => {
    await expectLevel(page, 100);
    expect(await scrollRange(page), 'the two cards fit at 100%').toEqual({ x: 0, y: 0 });
    await setLevel(page, 50); // from another level, so Fit has something to do
    await btn(page, 'fit').click();
  });

  await step('THEN the zoom level is 100%, not larger', async () => {
    const l = await expectLevel(page, 100);
    expect(l.zoomVar).toBe('1');
    const f = await fitInputs(page);
    await attach(info, 'fit inputs', f);
    expect(f.room / f.contentH, 'there is height to spare at 100%').toBeGreaterThan(1);
    const v = (await vpState(page)).view;
    for (const k of await cardKeys(page)) expect(inside(await boxOf(page, k), v), `${k} in the canvas`).toBe(true);
    await scanView('small crew after Fit, 100%');
    // From above 100% too, Fit comes down to 100%.
    await setLevel(page, 150);
    await btn(page, 'fit').click();
    await expectLevel(page, 100);
  });
});

test('crew-canvas › Crew too large for 25%', { tag: ['@FR-39'] }, async ({ page, step, scanView, crew60 }, info) => {
  await openCanvas(page, crew60, 61);
  const keys = await cardKeys(page);
  const last = keys[keys.length - 1]!;

  await step('WHEN the crew does not fit even at 25%', async () => {
    const f = await fitInputs(page);
    await attach(info, 'fit inputs', f);
    expect(f.contentH * 0.25, 'at 25% the crew is still taller than the canvas').toBeGreaterThan(f.room);
    // Scrolled down first, so showing the top is Fit's doing.
    await viewport(page).evaluate((el) => {
      el.scrollTop = 400;
    });
    await btn(page, 'fit').click();
  });

  await step('THEN Fit sets 25% and shows the top of the crew, which remains reachable by scrolling', async () => {
    const l = await expectLevel(page, 25);
    expect(l.zoomVar).toBe('0.25');
    const v = await vpState(page);
    expect(v.st, 'scrolled to the top').toBe(0);
    expect(inside(await boxOf(page, 'main'), v.view), 'the top of the crew (the orchestrator) is shown').toBe(true);
    expect((await scrollRange(page)).y, 'the rest is below, in the scroll range').toBeGreaterThan(0);
    await scanView('crew too large, Fit at 25%');
    const at = { x: (v.view.left + v.view.right) / 2, y: (v.view.top + v.view.bottom) / 2 };
    await page.mouse.move(at.x, at.y);
    for (let i = 0; i < 40 && !inside(await boxOf(page, last), (await vpState(page)).view); i++) {
      await page.mouse.wheel(0, 200);
      await page.waitForTimeout(30);
    }
    expect(inside(await boxOf(page, last), (await vpState(page)).view), `scrolling reaches ${last}`).toBe(true);
    await expectLevel(page, 25);
  });
});

// Focused card kept in view

test('crew-canvas › Arrow to a card off screen', { tag: ['@FR-39', '@FR-84', '@FR-35'] }, async ({ page, step, scanView, crew20 }, info) => {
  await openCanvas(page, crew20, 21);
  const keys = await cardKeys(page);
  const last = keys[keys.length - 1]!;

  await step('WHEN the canvas is at 200% and the viewer presses End on the first card', async () => {
    await setLevel(page, 200);
    await showCanvas(page);
    const first = await tabIntoTree(page);
    expect(first, 'focus is on the first card').toBe(keys[0]);
    expect(inside(await boxOf(page, last), (await vpState(page)).view), `${last} is off screen`).toBe(false);
    await page.keyboard.press('End');
  });

  await step('THEN focus moves to the last card, the canvas scrolls until that card is fully visible, and the zoom level stays 200%', async () => {
    await expect(card(page, last)).toBeFocused();
    const v = await vpState(page);
    const b = await boxOf(page, last);
    await attach(info, 'revealed', { card: b, view: v.view });
    if (b.width > v.view.width - 16) {
      info.annotations.push({ type: 'layout', description: `at this width a card at 200% (${b.width.toFixed(0)} px) is wider than the canvas (${v.view.width} px): its top-left part is shown, as the requirement says` });
    }
    expect(shownInCanvas(b, v.view), 'the card is shown in the canvas').toEqual([]);
    expect(await shownInWindow(page, b), 'and in the window').toEqual([]);
    await expectLevel(page, 200);
    await scanView('last card revealed at 200%');
  });
});

test('crew-canvas › Visible card does not move the canvas', { tag: ['@FR-39', '@FR-84'] }, async ({ page, step, fanout }) => {
  await openCanvas(page, fanout, 7);
  const keys = await cardKeys(page);
  let next = '';
  let before: Vp | undefined;

  await step('WHEN the viewer presses ArrowDown and the next card is already fully visible', async () => {
    const first = await tabIntoTree(page);
    next = keys[keys.indexOf(first) + 1]!;
    before = await restingVp(page);
    const b = await boxOf(page, next);
    expect(inside(b, before.view), `${next} is fully visible in the canvas`).toBe(true);
    expect(await shownInWindow(page, b), `${next} is fully visible in the window`).toEqual([]);
    await page.keyboard.press('ArrowDown');
  });

  await step('THEN the scroll position does not change', async () => {
    await expect(card(page, next)).toBeFocused();
    const after = await restingVp(page);
    expect({ sl: after.sl, st: after.st, winX: after.winX, winY: after.winY }).toEqual({ sl: before!.sl, st: before!.st, winX: before!.winX, winY: before!.winY });
  });
});

test('crew-canvas › Detail panel at any zoom', { tag: ['@FR-39', '@FR-35', '@FR-84'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);
  let key = '';

  await step('WHEN the canvas is at 50%, a card has focus, and the viewer presses Enter, then Escape', async () => {
    await setLevel(page, 50);
    await showCanvas(page);
    await tabIntoTree(page);
    await page.keyboard.press('ArrowDown');
    key = (await focusedKey(page))!;
    await page.keyboard.press('Enter');
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', key);
    await expect(panel(page), 'focus is inside the panel').toBeFocused();
    await expectLevel(page, 50);
    await scanView('detail panel open at 50%');
    await page.keyboard.press('Escape');
  });

  await step('THEN the detail panel opens with focus inside it, and Escape closes it and returns focus to the card, which is in view', async () => {
    await expect(panel(page)).toHaveCount(0);
    await expect(card(page, key)).toBeFocused();
    const b = await boxOf(page, key);
    expect(shownInCanvas(b, (await vpState(page)).view), 'the card is in the canvas').toEqual([]);
    expect(await shownInWindow(page, b), 'and in the window').toEqual([]);
    await expectLevel(page, 50);
  });
});

test('crew-canvas › Keyboard-only traversal while zoomed', { tag: ['@FR-39', '@FR-84', '@NFR-09'] }, async ({ page, step, scanView, full }, info) => {
  await openCanvas(page, full, AUTH_CARDS, CHANGE);
  // Every item of the tree: the cards, and under the run group's head one sub-card per run (crew-card-liveliness, ADR-077).
  const all = await page
    .locator('[data-testid="agent-card"], [data-testid="run-card"]')
    .evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.key ?? ''));
  expect(all.filter((k) => k.startsWith('run:')), 'the run group of three has three run sub-cards').toEqual([FULL.qa1, FULL.qa2, FULL.qa3].map((a) => `run:${a.id}`));
  const at100 = await axTreeItems(page);
  const visited: string[] = [];
  let focusVisible = 0;

  await step('WHEN the canvas is at 25% and the user navigates with arrow keys, Home, and End only', async () => {
    await setLevel(page, 25);
    await showCanvas(page);
    const first = await tabIntoTree(page);
    expect(first, 'the tree is one tab stop, on the first card').toBe('main');
    visited.push(first);
    for (let i = 0; i < all.length + 2; i++) {
      await page.keyboard.press('ArrowDown');
      const k = await focusedKey(page);
      if (k === null || k === visited[visited.length - 1]) break;
      visited.push(k);
      if (await page.evaluate(() => document.activeElement?.matches(':focus-visible') === true && getComputedStyle(document.activeElement).outlineStyle !== 'none')) focusVisible += 1;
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
  });

  await step('THEN every card is reachable and its level and parent are announced as at 100%', async () => {
    expect([...visited].sort(), 'every card is reached by ArrowDown').toEqual([...all].sort());
    expect(focusVisible, 'focus is visible on every card reached').toBe(visited.length - 1);
    const at25 = await axTreeItems(page);
    await attach(info, 'accessibility tree at 100% and 25%', { at100, at25 });
    expect(at25.map((x) => x.key), 'every card is in the accessibility tree').toEqual([...all].sort());
    expect(at25, 'names, levels, and parents (descriptions) as at 100%').toEqual(at100);
    await expectLevel(page, 25);
    // Recorded for the report: the focus outline is drawn inside the scaled stage, so its width on screen scales too.
    const ring = await page.evaluate(() => {
      const a = document.activeElement as HTMLElement;
      const st = document.querySelector<HTMLElement>('[data-testid="crew-canvas"]')!;
      const cs = getComputedStyle(a);
      const scale = st.getBoundingClientRect().width / st.offsetWidth;
      return { style: cs.outlineStyle, width: cs.outlineWidth, color: cs.outlineColor, scale, onScreen: Number.parseFloat(cs.outlineWidth) * scale };
    });
    await attach(info, 'focus outline at 25%', ring);
    info.annotations.push({ type: 'focus outline', description: `${ring.style} ${ring.width} at ${Math.round(ring.scale * 100)}%: ${ring.onScreen.toFixed(2)} px on screen` });
    await scanView('keyboard traversal at 25%');
  });
});

// Viewport stays stable while the crew changes

test('crew-canvas › Agent arrives while zoomed', { tag: ['@FR-39', '@FR-30'] }, async ({ page, step, scanView, freshFanout }) => {
  await openCanvas(page, freshFanout, 7);
  let before: Vp | undefined;

  await step('WHEN the canvas is at 150%, scrolled to the right, and a new sub-agent starts', async () => {
    await setLevel(page, 150);
    await showCanvas(page);
    const v = (await vpState(page)).view;
    await page.mouse.move((v.left + v.right) / 2, (v.top + v.bottom) / 2);
    await page.mouse.wheel(120, 0); // a plain sideways wheel scrolls the canvas to the right
    await expect.poll(async () => (await vpState(page)).sl, { message: 'scrolled to the right' }).toBeGreaterThan(0);
    before = await restingVp(page);
    await postHook(freshFanout, 'subagent-start', { agent_id: 'ag-late', agent_type: 'late-joiner' });
    await untilState(freshFanout, 'the projection holds the new agent', (st) => st.agents['ag-late'] !== undefined);
  });

  await step('THEN the new card appears, and the zoom level and scroll position stay as they were', async () => {
    await expect(cards(page)).toHaveCount(8);
    await expect(card(page, 'ag-late')).toBeAttached();
    await settle(page);
    const after = await restingVp(page);
    expect({ sl: after.sl, st: after.st }, 'the scroll position stays').toEqual({ sl: before!.sl, st: before!.st });
    await expectLevel(page, 150);
    await scanView('a new agent arrived at 150%');
  });
});

test('crew-canvas › Language switch', { tag: ['@FR-39', '@FR-82'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);

  await step('WHEN the canvas is at 75% and the viewer switches the language', async () => {
    await setLevel(page, 75);
    await page.getByRole('button', { name: `${msg('lang.code.id')}: ${msg('lang.name.id')}` }).click();
    await expect(page.locator('html')).toHaveAttribute('lang', 'id');
  });

  await step('THEN the canvas is still at 75%', async () => {
    const l = await expectLevel(page, 75);
    expect(l.zoomVar).toBe('0.75');
    await expect(btn(page, 'level')).toHaveAccessibleName(fillIn(ID, 'crew.zoom.reset', { level: 75 }));
    await scanView('75% after the switch to Bahasa Indonesia');
  });
});

test('crew-canvas › Back from the board view', { tag: ['@FR-39', '@FR-76'] }, async ({ page, step, scanView, fanout }) => {
  await openCanvas(page, fanout, 7);

  await step('WHEN the canvas is at 50%, the viewer opens the board view, then returns to the crew view', async () => {
    await setLevel(page, 50);
    const toggle = page.getByTestId('view-toggle');
    await toggle.click();
    await expect(toggle).toHaveAttribute('data-view', 'board');
    await expect(cards(page), 'the crew canvas is gone in the board view').toHaveCount(0);
    await toggle.click();
    await expect(toggle).toHaveAttribute('data-view', 'crew');
    await expect(cards(page)).toHaveCount(7);
  });

  await step('THEN the canvas is at 50%', async () => {
    const l = await expectLevel(page, 50);
    expect(l.zoomVar).toBe('0.5');
    await showCanvas(page);
    await scanView('back in the crew view at 50%');
  });
});

// Wires and hand-offs follow the zoom

test('crew-canvas › Wires at 50%', { tag: ['@FR-39', '@FR-31'] }, async ({ page, step, scanView, full }, info) => {
  await openCanvas(page, full, AUTH_CARDS, CHANGE);
  const at100 = await expectWiresConnect(page);

  await step('WHEN the canvas is at 50%', async () => {
    await setLevel(page, 50);
    await showCanvas(page);
  });

  await step("THEN every wire's ends touch its two cards' edges on screen, and inferred links are still dashed", async () => {
    const ws = await expectWiresConnect(page);
    await attach(info, 'wires at 50%', ws);
    expect(ws.map((w) => `${w.from}>${w.to}`).sort(), 'the same wires as at 100%').toEqual(at100.map((w) => `${w.from}>${w.to}`).sort());
    expect(ws.some((w) => w.link === 'inferred'), 'the session has inferred links').toBe(true);
    for (const w of ws) {
      if (w.link === 'explicit') expect({ attr: w.dashAttr, dash: w.dash }, `explicit ${w.from}>${w.to} is solid`).toEqual({ attr: null, dash: 'none' });
      else {
        expect(w.dashAttr, `${w.link} ${w.from}>${w.to} is dashed`).not.toBeNull();
        expect(w.dash, `${w.link} ${w.from}>${w.to} computed dash`).not.toBe('none');
      }
      expect(w.screenStroke, `${w.from}>${w.to} is drawn at least one screen pixel wide`).toBeGreaterThanOrEqual(0.999);
    }
    await scanView('wires at 50%');
  });

  await step('AND at 25% every wire still meets its cards and is drawn at least one screen pixel wide', async () => {
    await setLevel(page, 25);
    const ws = await expectWiresConnect(page);
    for (const w of ws) expect(w.screenStroke, `${w.from}>${w.to} at 25%`).toBeGreaterThanOrEqual(0.999);
  });
});

test('crew-canvas › Zoom without a re-measure', { tag: ['@FR-39', '@FR-31'] }, async ({ page, step, full }, info) => {
  await openCanvas(page, full, AUTH_CARDS, CHANGE);
  const paths = async () => Object.fromEntries((await readWires(page)).map((w) => [w.to, w.d]));
  const sizes = () => cards(page).evaluateAll((els) => els.map((e) => `${(e as HTMLElement).dataset.key}:${(e as HTMLElement).offsetWidth}x${(e as HTMLElement).offsetHeight}`));
  let d100: Record<string, string> = {};
  let s100: string[] = [];

  await step('WHEN the viewer changes the zoom level and no card is added, removed, or resized', async () => {
    await expectWiresConnect(page);
    d100 = await paths();
    s100 = await sizes();
    await page.evaluate(() => {
      const w = window as unknown as { __swWireMutations: number };
      w.__swWireMutations = 0;
      new MutationObserver((m) => {
        w.__swWireMutations += m.length;
      }).observe(document.querySelector('[data-testid="crew-wires"]')!, { subtree: true, childList: true, attributes: true, attributeFilter: ['d'] });
    });
    await btn(page, 'in').click();
    await expectLevel(page, 110);
    await setLevel(page, 50);
    const v = (await vpState(page)).view;
    await page.mouse.move((v.left + v.right) / 2, (v.top + v.bottom) / 2);
    await page.keyboard.down('Control');
    await page.mouse.wheel(0, -100);
    await page.keyboard.up('Control');
    await settledLevel(page);
    expect(await sizes(), 'no card added, removed, or resized').toEqual(s100);
  });

  await step('THEN the wire paths in the page are unchanged and still meet the cards on screen', async () => {
    await settle(page);
    expect(await paths(), 'every path is as it was at 100%').toEqual(d100);
    expect(await page.evaluate(() => (window as unknown as { __swWireMutations: number }).__swWireMutations), 'no path was rewritten').toBe(0);
    const ws = await expectWiresConnect(page);
    await attach(info, 'wires after zooming', { level: await readLevel(page), ws });
  });
});

test('crew-canvas › Spark while zoomed', { tag: ['@FR-39', '@FR-43'] }, async ({ page, step, scanView, freshSolo }, info) => {
  await recordSparks(page);
  await openCanvas(page, freshSolo, 1);
  expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches), 'motion is allowed in this project').toBe(false);

  await step('WHEN the canvas is at 150% and a message from the orchestrator to a visible sub-agent arrives', async () => {
    await setLevel(page, 150);
    await showCanvas(page);
    await viewport(page).evaluate((el) => {
      el.scrollLeft = 0;
      el.scrollTop = 0;
    });
    // The orchestrator's Agent call, then the sub-agent's start: the correlator sends the call's brief from
    // main to the new agent, whose card appears in view under the orchestrator.
    await postHook(freshSolo, 'pre-tool-use-agent', {
      tool_use_id: 'toolu_zoom_spark',
      tool_input: { description: 'zoomer run', prompt: 'Check the zoomed canvas.', subagent_type: 'zoomer', run_in_background: false },
    });
    // The first live hook starts the session's OpenSpec poller; in this scratch project (no openspec folder) the
    // stage pipeline above the canvas then turns into its notice and changes height (5 px at 1280, 369 px at
    // 400). That is the pipeline's own behaviour, so it is let to happen before the hand-off, and the canvas is
    // brought back into view.
    await expect(page.getByTestId('openspec-notices'), 'the pipeline shows the OpenSpec notice').toBeVisible({ timeout: 15_000 });
    await settle(page);
    await showCanvas(page);
    await viewport(page).evaluate((el) => {
      el.scrollLeft = 0;
      el.scrollTop = 0;
    });
    await postHook(freshSolo, 'subagent-start', { agent_id: 'ag-zoomer', agent_type: 'zoomer' });
    await untilState(freshSolo, 'a brief from main to ag-zoomer', (st) => st.messages.some((m) => m.kind === 'msg.brief' && m.from === 'main' && m.to === 'ag-zoomer'));
    await expect(card(page, 'ag-zoomer')).toBeVisible();
  });

  await step("THEN the hand-off spark starts at the orchestrator's card and ends at the sub-agent's card", async () => {
    const [play] = await waitPlays(page, 1);
    const centres = await restingCentres(page, ['main', 'ag-zoomer']);
    const vs = await vpState(page);
    const v = vs.view;
    expect(play!.kind).toBe('brief');
    expect(inside({ left: centres['ag-zoomer']!.x, top: centres['ag-zoomer']!.y, right: centres['ag-zoomer']!.x, bottom: centres['ag-zoomer']!.y, width: 0, height: 0 }, v), 'the sub-agent is visible in the canvas').toBe(true);
    // crew-command-wires (FR-43, design D2 and D3): the light is drawn in the crew stage and walks the drawn wire,
    // so its keyframes are stage coordinates on the main-to-ag-zoomer wire, which the zoom scales and the viewport
    // clips like the wire itself. The wire leaves the orchestrator's card and enters the sub-agent's card at 150%
    // (every wire meets its cards on screen, checked first).
    expect(play!.inStage, 'the spark is drawn inside the crew stage').toBe(true);
    await expectWiresConnect(page);
    const wire = await page.evaluate((frames) => {
      const path = [...document.querySelectorAll<SVGPathElement>('path[data-testid="wire"]')].find((p) => p.dataset.from === 'main' && p.dataset.to === 'ag-zoomer');
      if (path === undefined) return null;
      const len = path.getTotalLength();
      const pts: { x: number; y: number }[] = [];
      for (let i = 0; i <= 400; i++) {
        const q = path.getPointAtLength((len * i) / 400);
        pts.push({ x: q.x, y: q.y });
      }
      const at = (t: string): { x: number; y: number } | null => {
        const m = /translate\(([-\d.e]+)px, ([-\d.e]+)px\)/.exec(t);
        return m === null ? null : { x: Number(m[1]), y: Number(m[2]) };
      };
      const off = frames.map((t) => {
        const k = at(t);
        return k === null ? Infinity : Math.min(...pts.map((q) => Math.hypot(q.x - k.x, q.y - k.y)));
      });
      return { start: pts[0]!, end: pts[pts.length - 1]!, frames: frames.length, maxOff: Math.max(...off) };
    }, play!.frames);
    await attach(info, 'spark', { play, wire, centres, scrollAfter: { winX: vs.winX, winY: vs.winY, sl: vs.sl, st: vs.st }, view: v, level: await readLevel(page) });
    expect(wire, 'the main-to-ag-zoomer wire is drawn').not.toBeNull();
    const from = translate(play!.from);
    const to = translate(play!.to);
    expect(dist(from, wire!.start), "starts where the wire leaves the orchestrator's card").toBeLessThan(1);
    expect(dist(to, wire!.end), "ends where the wire enters the sub-agent's card").toBeLessThan(1);
    expect(wire!.frames, 'the light has keyframes along the wire').toBeGreaterThan(2);
    expect(wire!.maxOff, 'every keyframe lies on the wire').toBeLessThan(1);
    expect({ sl: vs.sl, st: vs.st }, 'the canvas did not scroll').toEqual({ sl: play!.scroll.sl, st: play!.scroll.st });
    expect(vs.winY, 'the window did not scroll').toBe(play!.scroll.winY);
    await expectLevel(page, 150);
    await expect(page.getByTestId('handoff-spark')).toBeHidden();
    await scanView('after a spark at 150%');
  });
});

// Cards keep their content at every zoom level

test('crew-canvas › Status at 25%', { tag: ['@FR-39', '@FR-85'] }, async ({ page, step, scanView, full }, info) => {
  await openCanvas(page, full, AUTH_CARDS, CHANGE);
  const at100 = await cardContent(page);

  await step("WHEN the canvas is at 25% and an agent's status is `blocked`", async () => {
    expect(at100[FULL.backend.id]?.status, 'the backend agent is blocked').toBe('blocked');
    await setLevel(page, 25);
    await showCanvas(page);
  });

  await step('THEN its card still holds the word "Blocked" and the blocked icon', async () => {
    const at25 = await cardContent(page);
    await attach(info, 'cards at 100% and 25%', { at100, at25 });
    const b = at25[FULL.backend.id]!;
    expect(b.word).toBe('Blocked');
    expect(b.word).toBe(msg('status.blocked'));
    expect(b.icon, 'the blocked icon, as at 100%').toBe(at100[FULL.backend.id]!.icon);
    expect(b.icon).not.toBe('');
    expect(b.iconShown, 'the icon is drawn').toBe(true);
    // Every card shows the same content as at 100%: no simplified view.
    expect(at25, 'every card as at 100%').toEqual(at100);
    await scanView('cards at 25%');
  });
});

test('crew-canvas › Markup in activity while zoomed', { tag: ['@FR-39', '@SEC-09'] }, async ({ page, step, scanView, freshFull, requests }) => {
  const markup = '<img src=x onerror=alert(1)>';
  const dialogs: string[] = [];
  page.on('dialog', (d) => {
    dialogs.push(`${d.type()}: ${d.message()}`);
    void d.dismiss();
  });
  await openCanvas(page, freshFull, AUTH_CARDS, CHANGE);
  const before = await page.evaluate(() => ({ img: document.images.length, script: document.scripts.length }));

  await step(`WHEN the canvas is at 200% and an agent's activity contains ${markup}`, async () => {
    await setLevel(page, 200);
    await showCanvas(page);
    await postHook(freshFull, 'pre-tool-use-bash-subagent', {
      agent_id: FULL.tester.id,
      agent_type: 'tester',
      tool_use_id: 'toolu_markup_zoom',
      tool_input: { command: markup, description: 'Echo markup' },
    });
    await untilState(freshFull, 'the projection holds the markup as the activity', (st) => st.agents[FULL.tester.id]?.activity === markup);
  });

  await step('THEN the characters are displayed literally and no element is created', async () => {
    const act = card(page, FULL.tester.id).getByTestId('agent-activity');
    await expect(act).toHaveText(markup);
    expect(await act.evaluate((el) => el.childElementCount)).toBe(0);
    expect(await act.evaluate((el) => el.innerHTML)).toBe('&lt;img src=x onerror=alert(1)&gt;');
    await settle(page);
    const after = await page.evaluate(() => ({
      img: document.images.length,
      script: document.scripts.length,
      handlers: document.querySelectorAll('[onerror], [onload], [onclick]').length,
      pwned: (window as unknown as { __pwned?: number }).__pwned ?? null,
    }));
    expect(after).toEqual({ ...before, handlers: 0, pwned: null });
    // Recorded markup in a message is text in the detail panel too, opened by a click at 200%.
    await card(page, FULL.tester.id).click();
    await expect(panel(page).getByTestId('detail-messages').locator('.sw-detail__txt').last()).toHaveText(MARKUP_MESSAGE);
    await settle(page);
    const opened = await page.evaluate(() => ({
      img: document.images.length,
      script: document.scripts.length,
      handlers: document.querySelectorAll('[onerror], [onload], [onclick]').length,
      pwned: (window as unknown as { __pwned?: number }).__pwned ?? null,
    }));
    expect(opened, 'with the panel open').toEqual({ ...before, handlers: 0, pwned: null });
    expect(dialogs, 'no script ran (an alert opens a dialog)').toEqual([]);
    expect(requests.filter((u) => /\/x(\?|$)/.test(new URL(u).pathname + new URL(u).search)), 'no image was fetched').toEqual([]);
    await expectLevel(page, 200);
    await scanView('markup shown as text at 200%');
  });
});

// Zoom and pan without motion

test('crew-canvas › Fit with reduced motion', { tag: ['@FR-39', '@NFR-09', '@motion'] }, async ({ page, step, scanView, crew20 }, info) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await openCanvas(page, crew20, 21);
  let r: Awaited<ReturnType<typeof activateAndRead>> | undefined;

  await step('WHEN `prefers-reduced-motion: reduce` is set and the viewer activates Fit', async () => {
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(true);
    await setLevel(page, 200);
    await viewport(page).evaluate((el) => {
      el.scrollLeft = 200;
      el.scrollTop = 300;
    });
    r = await activateAndRead(page, 'zoom-fit');
  });

  await step('THEN the new zoom level and position appear at once, with no transition or animation on the canvas', async () => {
    await attach(info, 'fit, read in the click task and 300 ms later', r);
    expect(r!.now.zoomVar, 'the level changed').not.toBe(r!.before.zoomVar);
    expect(r!.now, 'level, size, transform, and scroll are final in the same task as the click').toEqual(r!.later);
    expect(r!.now.scrollTop, 'the top of the crew').toBe(0);
    expect(r!.now.running, 'nothing on the page animates').toBe(0);
    const m = await canvasMotion(page);
    await attach(info, 'canvas motion', m);
    for (const x of m) {
      expect(allZero(x.transitionDuration) && allZero(x.animationDuration), `${x.el} has no timed transition or animation`).toBe(true);
      expect(x.animations, `${x.el} runs no animation`).toBe(0);
    }
    expect(m[0]!.scrollBehavior, 'the canvas scrolls without smoothing').toBe('auto');
    await scanView('Fit with reduced motion');
  });
});

test('crew-canvas › Zoom with motion allowed', { tag: ['@FR-39', '@NFR-09', '@motion'] }, async ({ page, step, fanout }, info) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await openCanvas(page, fanout, 7);
  let r: Awaited<ReturnType<typeof activateAndRead>> | undefined;

  await step('WHEN motion is allowed and the viewer activates zoom in', async () => {
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(false);
    r = await activateAndRead(page, 'zoom-in');
  });

  await step('THEN the new level also applies at once, with no transition', async () => {
    await attach(info, 'zoom in, read in the click task and 300 ms later', r);
    expect(r!.before.zoomVar).toBe('1');
    expect(r!.now.zoomVar).toBe('1.1');
    expect(r!.now, 'the level, size, transform, and scroll are final in the same task as the click').toEqual(r!.later);
    expect(r!.now.running, 'nothing on the page animates').toBe(0);
    const m = await canvasMotion(page);
    await attach(info, 'canvas motion', m);
    for (const x of m) {
      expect(allZero(x.transitionDuration), `${x.el} transition-duration ${x.transitionDuration}`).toBe(true);
      expect(allZero(x.animationDuration), `${x.el} animation-duration ${x.animationDuration}`).toBe(true);
    }
    await expectLevel(page, 110);
  });
});

// Zoom level kept in memory only

test('crew-canvas › Reload resets', { tag: ['@FR-39', '@SEC-02'] }, async ({ page, step, fanout }) => {
  await openCanvas(page, fanout, 7);

  await step('WHEN the viewer sets 50% and reloads the page', async () => {
    await setLevel(page, 50);
    const res = await page.reload();
    expect(res?.status()).toBe(200);
    // A reload also drops the token (SEC-02, ADR-052), so the dashboard is opened from its link again, in a new document.
    await page.goto('about:blank');
    await openCanvas(page, fanout, 7);
  });

  await step('THEN the canvas starts at 100%', async () => {
    const l = await expectLevel(page, 100);
    expect(l.zoomVar).toBe('1');
    await expect(live(page), 'nothing announced').toHaveText('');
  });
});

test('crew-canvas › Nothing stored', { tag: ['@FR-39', '@SEC-02', '@NFR-10'] }, async ({ page, step, fanout }) => {
  await openCanvas(page, fanout, 7);
  const snapshot = async () => ({
    local: await page.evaluate(() => Object.fromEntries(Object.keys(localStorage).sort().map((k) => [k, localStorage.getItem(k)]))),
    session: await page.evaluate(() => Object.fromEntries(Object.keys(sessionStorage).sort().map((k) => [k, sessionStorage.getItem(k)]))),
    cookie: await page.evaluate(() => document.cookie),
    cookies: await page.context().cookies(),
    hash: await page.evaluate(() => location.hash),
    url: page.url(),
  });
  let before: Awaited<ReturnType<typeof snapshot>> | undefined;
  const sent: string[] = [];

  await step('WHEN the viewer zooms, pans, and fits', async () => {
    before = await snapshot();
    page.on('request', (r) => sent.push(`${r.method()} ${r.url()}`));
    // zoom: Ctrl-wheel, a button, a key
    const at = centreOf(await boxOf(page, 'ag-planner'));
    await page.mouse.move(at.x, at.y);
    await page.keyboard.down('Control');
    await page.mouse.wheel(0, -100);
    await page.keyboard.up('Control');
    await settledLevel(page);
    await setLevel(page, 200);
    await tabIntoTree(page);
    await page.keyboard.press('-');
    await expectLevel(page, 175);
    // pan: a drag on the background
    await showCanvas(page);
    const start = await backgroundPoint(page, 150);
    await page.mouse.move(start.x, start.y);
    await page.mouse.down();
    await page.mouse.move(start.x - 150, start.y, { steps: 10 });
    await page.mouse.up();
    // fit
    await btn(page, 'fit').click();
    await settledLevel(page);
  });

  await step('THEN local storage, session storage, cookies, and the URL fragment are unchanged, and no request is sent to the server', async () => {
    await page.waitForTimeout(300);
    expect(await snapshot(), 'storage, cookies, and URL').toEqual(before);
    expect(before!.hash, 'the token was taken out of the fragment').toBe('');
    expect(sent, 'no request while zooming, panning, and fitting').toEqual([]);
  });
});
