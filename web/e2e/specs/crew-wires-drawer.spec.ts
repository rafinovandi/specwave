// Browser smoke check for OpenSpec changes crew-command-wires (row 58) and
// agent-detail-drawer (row 59), the combined final gate of 2026-12-10 (user
// decision: e2e run once, at the end). A short check of the key browser
// scenarios of both deltas, against the real `specwave serve` that global setup
// starts (scratch project under SW_E2E_OUT, --port 0, a clean environment):
//
//   command-panel   Prompt sent, Newer prompt, Markup in a prompt, Live prompt,
//                   Agents started by the prompt (FR-45, SEC-09)
//   message-stream  Start with no paired brief, Start with a brief, Light
//                   follows the wire (FR-43)
//   crew-canvas     Nothing chosen, Open by pointer, Drawer overlays the canvas,
//                   Opening does not reflow, Close button, Small crew, Open by
//                   keyboard, Escape from a card, Card under the drawer edge,
//                   Canvas usable behind the drawer, Name and role, Status as
//                   word and icon (FR-35, FR-80, FR-84, FR-85)
//   dashboard-shell Regions numbered without a gap (FR-80)
//
// Each test is titled "<capability> › <scenario>" after its main scenario, and
// its WHEN and THEN are steps; the other scenarios it covers are steps of their
// own. Every view gets an axe scan (FR-84, NFR-09), and the key views a
// screenshot whatever the recording mode. The screenshots are of the viewport,
// not the full page: Chromium reports a 1 px viewport while it captures a full
// page, which is under the 560 px breakpoint, so an open drawer would flip to
// the modal sheet and back under the test (focus moves into it, the canvas
// reflows). One project: 1280 light.
//
// Data: each test starts a session of its own with a SessionStart and posts
// recorded Claude Code hook payloads (testdata/hooks/claude-code/2.1.332) with
// their ids replaced, through the real adapter, correlator, and projector. The
// page follows the server's current session. The command panel reads prompts
// as they arrive, so a prompt is posted while the page is open.
//
// Instrumentation (init script, test-only): Element.animate is wrapped to keep
// each hand-off light's keyframes, and a MutationObserver keeps every card
// lighting (data-lit) in order.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page, TestInfo } from '@playwright/test';
import { expect, settle, test } from '../support/fixtures';
import { repoRoot } from '../support/server';

test.use({ stepFullPage: false });

const en = JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Record<string, string>;
const msg = (k: string): string => {
  const v = en[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};
const FIXTURES = join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332');
const fixture = (name: string): Record<string, unknown> => JSON.parse(readFileSync(join(FIXTURES, `${name}.json`), 'utf8')) as Record<string, unknown>;

/** The token of the server global setup started (SEC-02: written by serve, 0600; never logged). */
const serverToken = (): string => {
  const run = process.env.SW_E2E_CWD_RUN;
  if (!run) throw new Error('SW_E2E_CWD_RUN is not set; run through playwright.crew-wires-drawer.config.ts');
  return readFileSync(join(run, 'token'), 'utf8').trim();
};

/** A session id of its own per test, so each test's session becomes the server's current one. */
const sessionFor = (info: TestInfo, tag: string): string => `e2e-cwd-${tag}-${info.retry}-${Date.now().toString(36)}`;

/** The time of day as the dashboard shows it (en, 24 h, the context's zone: UTC). */
const clockOf = (iso: string): string =>
  new Intl.DateTimeFormat('en', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false, timeZone: 'UTC' }).format(new Date(iso));

// ------------------------------------------------------------------ server

/** Posts hook payloads for one session as Claude Code's HTTP hooks would; every answer is 200 with '' or '{}' (NFR-05). */
class Flow {
  private calls = 0;
  constructor(
    readonly server: string,
    readonly token: string,
    readonly session: string,
  ) {}

  async post(body: Record<string, unknown>): Promise<void> {
    body.session_id = this.session;
    const res = await fetch(`${this.server}/v1/hooks/claude-code`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) });
    const text = await res.text();
    expect(res.status, `POST ${String(body.hook_event_name)}`).toBe(200);
    expect(['', '{}'], `answer to ${String(body.hook_event_name)}`).toContain(text);
  }

  async state(): Promise<{ session: { id: string }; agents: Record<string, { parent_id: string; status: string }> }> {
    const res = await fetch(`${this.server}/v1/state`, { headers: { authorization: `Bearer ${this.token}` } });
    expect(res.status, 'GET /v1/state').toBe(200);
    return (await res.json()) as { session: { id: string }; agents: Record<string, { parent_id: string; status: string }> };
  }

  /** SessionStart, then waits until the session is the server's current one. */
  async sessionStart(): Promise<void> {
    await this.post(fixture('session-start'));
    await expect.poll(async () => (await this.state()).session.id, { timeout: 15_000, message: `session ${this.session} is current` }).toBe(this.session);
  }

  /** UserPromptSubmit from the user to the orchestrator: a `note` of type user_prompt. */
  prompt(text: string): Promise<void> {
    const b = fixture('user-prompt-submit');
    b.prompt = text;
    return this.post(b);
  }

  /** PreToolUse of the Agent tool: the orchestrator asks for a sub-agent of `type`, so its start pairs with a brief. */
  spawn(type: string, prompt: string): Promise<void> {
    const b = fixture('pre-tool-use-agent');
    b.tool_use_id = `toolu_cwd${String(++this.calls).padStart(4, '0')}`;
    b.tool_input = { description: `${type} run`, prompt, subagent_type: type, run_in_background: false };
    return this.post(b);
  }

  /** SubagentStart: an agent.spawn; with no Agent call waiting the correlator derives no brief (parent main, unknown). */
  start(agent: string, type: string): Promise<void> {
    const b = fixture('subagent-start');
    b.agent_id = agent;
    b.agent_type = type;
    return this.post(b);
  }

  /** Waits until the projection holds every one of these agents. */
  async untilAgents(ids: string[]): Promise<void> {
    await expect
      .poll(async () => {
        const st = await this.state();
        return st.session.id === this.session && ids.every((id) => st.agents[id] !== undefined);
      }, { timeout: 15_000, message: `agents ${ids.join(', ')} in the projection` })
      .toBe(true);
  }
}

// ------------------------------------------------------------------- page

interface Play {
  kind: string | null;
  frames: string[];
  duration: number | null;
  inStage: boolean;
  start: number;
  end: number | null;
}
interface Lit {
  key: string;
  kind: string;
  t: number;
}
type Win = { __plays: Play[]; __lit: Lit[] };

/** Test-only instrumentation, run in the page before its own scripts (see the file header). */
function instrument(): void {
  const w = window as unknown as Win;
  const plays: Play[] = [];
  w.__plays = plays;
  const animate = Element.prototype.animate;
  Element.prototype.animate = function (this: Element, keyframes: Keyframe[] | PropertyIndexedKeyframes | null, options?: number | KeyframeAnimationOptions) {
    const anim = animate.call(this, keyframes, options);
    if (this.classList.contains('sw-spark')) {
      const list = Array.isArray(keyframes) ? keyframes : [];
      const p: Play = {
        kind: this.getAttribute('data-kind'),
        frames: list.map((k) => String(k.transform ?? '')),
        duration: typeof options === 'number' ? options : typeof options?.duration === 'number' ? options.duration : null,
        inStage: this.closest('[data-testid="crew-canvas"]') !== null,
        start: performance.now(),
        end: null,
      };
      plays.push(p);
      anim.finished.then(
        () => {
          p.end = performance.now();
        },
        () => {
          p.end = -1;
        },
      );
    }
    return anim;
  };
  const lit: Lit[] = [];
  w.__lit = lit;
  new MutationObserver((records) => {
    for (const r of records) {
      const el = r.target as HTMLElement;
      const v = el.getAttribute('data-lit');
      if (v !== null) lit.push({ key: el.dataset.key ?? '', kind: v, t: performance.now() });
    }
  }).observe(document, { subtree: true, attributes: true, attributeFilter: ['data-lit'] });
}

const plays = (page: Page): Promise<Play[]> => page.evaluate(() => (window as unknown as Win).__plays);
const lights = (page: Page): Promise<Lit[]> => page.evaluate(() => (window as unknown as Win).__lit);

/** Waits until `n` lights have played since `from` and every one has ended; returns those. */
async function waitPlays(page: Page, from: number, n: number): Promise<Play[]> {
  await expect
    .poll(async () => {
      const p = (await plays(page)).slice(from);
      return p.length >= n && p.every((x) => x.end !== null) ? p.length : -p.length;
    }, { timeout: 20_000, message: `${n} hand-off light(s) played and ended` })
    .toBe(n);
  return (await plays(page)).slice(from);
}

/** A full-page screenshot kept in the report whatever the recording mode (the gate's table lists it). */
async function shot(page: Page, info: TestInfo, name: string): Promise<void> {
  const file = info.outputPath(`${name}.png`);
  await page.screenshot({ path: file });
  await info.attach(name, { path: file, contentType: 'image/png' });
}

async function open(page: Page, token: string): Promise<void> {
  const res = await page.goto(`/#token=${token}`);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await expect(page.getByTestId('connection-indicator')).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
}

const cards = (page: Page): Locator => page.getByTestId('agent-card');
const card = (page: Page, key: string): Locator => page.locator(`[data-testid="agent-card"][data-key="${key}"]`);
const drawer = (page: Page): Locator => page.getByTestId('agent-detail');
const command = (page: Page): Locator => page.getByTestId('command-panel');

/** Scrolls the page so the crew region's head, command band, toolbar, and canvas start just below the sticky header. */
async function showCrew(page: Page): Promise<void> {
  await page.evaluate(() => {
    const el = document.querySelector('[data-region="crew"]');
    const header = document.querySelector('.sw-top')?.getBoundingClientRect().bottom ?? 0;
    if (el !== null) window.scrollBy({ left: 0, top: el.getBoundingClientRect().top - header - 8, behavior: 'instant' });
  });
}

interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
  width: number;
  height: number;
}
const boxOf = (l: Locator): Promise<Box> =>
  l.evaluate((el) => {
    const r = el.getBoundingClientRect();
    return { left: r.left, top: r.top, right: r.right, bottom: r.bottom, width: r.width, height: r.height };
  });

interface Layout {
  /** Each card's box relative to the stage, as text, so a comparison shows what moved. */
  cards: Record<string, string>;
  zoom: string;
  scrollLeft: number;
  scrollTop: number;
  viewportWidth: number;
  viewportHeight: number;
}
/** What opening and closing the drawer must not change (FR-84, FR-35). */
const layout = (page: Page): Promise<Layout> =>
  page.evaluate(() => {
    const stage = document.querySelector('[data-testid="crew-canvas"]')!.getBoundingClientRect();
    const vp = document.querySelector<HTMLElement>('[data-testid="crew-viewport"]')!;
    const out: Record<string, string> = {};
    for (const el of document.querySelectorAll<HTMLElement>('[data-testid="agent-card"]')) {
      const r = el.getBoundingClientRect();
      out[el.dataset.key ?? ''] = `${(r.left - stage.left).toFixed(1)},${(r.top - stage.top).toFixed(1)} ${r.width.toFixed(1)}x${r.height.toFixed(1)}`;
    }
    return {
      cards: out,
      zoom: document.querySelector('[data-testid="zoom-level"]')?.textContent ?? '',
      scrollLeft: vp.scrollLeft,
      scrollTop: vp.scrollTop,
      viewportWidth: vp.getBoundingClientRect().width,
      viewportHeight: vp.getBoundingClientRect().height,
    };
  });

/** True when the element at the centre of `l`'s box is `l` or inside it: nothing covers it there. */
const uncovered = (l: Locator): Promise<boolean> =>
  l.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    return top !== null && (top === el || el.contains(top));
  });

/** The key of the focused tree item, or null when focus is elsewhere. */
const focusedKey = (page: Page): Promise<string | null> =>
  page.evaluate(() => {
    const a = document.activeElement as HTMLElement | null;
    return a?.getAttribute('role') === 'treeitem' ? (a.dataset.key ?? '') : null;
  });

/** Tabs from the top of the page into the crew tree (its one tab stop) and returns the focused card's key. */
async function tabIntoTree(page: Page): Promise<string> {
  await page.locator('body').focus();
  for (let i = 0; i < 80; i++) {
    await page.keyboard.press('Tab');
    const k = await focusedKey(page);
    if (k !== null) return k;
  }
  throw new Error('Tab never reached the crew tree');
}

/** Moves the tree focus with ArrowDown until `key` is focused. */
async function arrowTo(page: Page, key: string): Promise<void> {
  for (let i = 0; i < 20 && (await focusedKey(page)) !== key; i++) await page.keyboard.press('ArrowDown');
  await expect(card(page, key)).toBeFocused();
}

/** The status badge in `scope` shows `word` and its icon (FR-85: never colour alone). */
async function expectBadge(scope: Locator, status: string, word: string): Promise<void> {
  const badge = scope.getByTestId('status-badge').first();
  await expect(badge).toHaveAttribute('data-status', status);
  await expect(badge.locator('.sw-status__word')).toHaveText(word);
  await expect(badge.locator('svg.sw-icon')).toBeVisible();
}

/**
 * The light against the drawn wire it walked, in stage coordinates: its first and last keyframes, how far the
 * farthest keyframe is from the wire, and where the wire's ends sit on the two cards' boxes.
 */
function onWire(page: Page, parent: string, child: string, frames: string[]) {
  return page.evaluate(
    ({ parent, child, frames }) => {
      const path = [...document.querySelectorAll<SVGPathElement>('path[data-testid="wire"]')].find((p) => p.dataset.from === parent && p.dataset.to === child);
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
      const kf = frames.map(at);
      const off = kf.map((k) => (k === null ? Infinity : Math.min(...pts.map((q) => Math.hypot(q.x - k.x, q.y - k.y)))));
      const stage = document.querySelector<HTMLElement>('[data-testid="crew-canvas"]')!;
      const sb = stage.getBoundingClientRect();
      const s = stage.offsetWidth > 0 ? sb.width / stage.offsetWidth : 1;
      const box = (key: string) => {
        const el = [...document.querySelectorAll<HTMLElement>('[data-testid="agent-card"]')].find((e) => e.dataset.key === key)!;
        const r = el.getBoundingClientRect();
        return { left: (r.left - sb.left) / s, top: (r.top - sb.top) / s, right: (r.right - sb.left) / s, bottom: (r.bottom - sb.top) / s };
      };
      return { first: kf[0] ?? null, last: kf[kf.length - 1] ?? null, start: pts[0]!, end: pts[pts.length - 1]!, maxOff: Math.max(...off), n: kf.length, parent: box(parent), child: box(child) };
    },
    { parent, child, frames },
  );
}

const dist = (a: { x: number; y: number } | null, b: { x: number; y: number }): number => (a === null ? Infinity : Math.hypot(a.x - b.x, a.y - b.y));

/** One light walked the wire from `parent`'s card to `child`'s card (Light follows the wire, FR-43). */
async function expectWalk(page: Page, info: TestInfo, p: Play, parent: string, child: string, label: string): Promise<void> {
  const g = await onWire(page, parent, child, p.frames);
  await info.attach(`walk: ${label}`, { body: JSON.stringify({ play: p, geometry: g }, null, 2), contentType: 'application/json' });
  expect(g, `${label}: the ${parent} to ${child} wire is drawn`).not.toBeNull();
  expect(p.inStage, `${label}: the light is drawn in the crew stage`).toBe(true);
  expect(g!.n, `${label}: the light has keyframes along the wire`).toBeGreaterThan(2);
  expect(dist(g!.first, g!.start), `${label}: it starts where the wire leaves ${parent}'s card`).toBeLessThan(1);
  expect(dist(g!.last, g!.end), `${label}: it ends where the wire enters ${child}'s card`).toBeLessThan(1);
  expect(g!.maxOff, `${label}: every keyframe lies on the wire`).toBeLessThan(1);
  // The wire leaves the parent's bottom edge and enters the child's top edge.
  expect(Math.abs(g!.start.y - g!.parent.bottom), `${label}: the wire starts on ${parent}'s bottom edge`).toBeLessThanOrEqual(1.5);
  expect(g!.start.x >= g!.parent.left && g!.start.x <= g!.parent.right, `${label}: within ${parent}'s width`).toBe(true);
  expect(Math.abs(g!.end.y - g!.child.top), `${label}: the wire ends on ${child}'s top edge`).toBeLessThanOrEqual(1.5);
  expect(g!.end.x >= g!.child.left && g!.end.x <= g!.child.right, `${label}: within ${child}'s width`).toBe(true);
}

/** Page errors and dialogs (an alert from parsed markup would be one). */
function watch(page: Page): { errors: string[]; dialogs: string[] } {
  const w = { errors: [] as string[], dialogs: [] as string[] };
  page.on('pageerror', (e) => w.errors.push(String(e)));
  page.on('dialog', (d) => {
    w.dialogs.push(`${d.type()}: ${d.message()}`);
    void d.dismiss();
  });
  return w;
}

/** A crew of six sub-agents under the orchestrator, posted before the page opens (so nothing plays). */
const SIX = [
  ['be-1', 'backend-engineer'],
  ['fe-1', 'frontend-engineer'],
  ['qa-1', 'qa-engineer'],
  ['docs-1', 'docs-writer'],
  ['sec-1', 'security-reviewer'],
  ['rel-1', 'release-engineer'],
] as const;

async function sixCrew(flow: Flow): Promise<void> {
  await flow.sessionStart();
  for (const [id, type] of SIX) await flow.start(id, type);
  await flow.untilAgents(SIX.map(([id]) => id));
}

/** Opens the page on the six-agent crew with every wire drawn, and brings the crew region into the window. */
async function openSix(page: Page, flow: Flow): Promise<void> {
  await open(page, flow.token);
  await expect(cards(page)).toHaveCount(SIX.length + 1, { timeout: 15_000 });
  await expect
    .poll(() => page.locator('path[data-testid="wire"]').evaluateAll((ps) => ps.length > 0 && ps.every((p) => (p.getAttribute('d') ?? '') !== '')), {
      message: 'every wire has a path',
      timeout: 10_000,
    })
    .toBe(true);
  await settle(page);
  await showCrew(page);
}

// ------------------------------------------------------------------ tests

test('command-panel › Prompt sent', { tag: ['@FR-45', '@SEC-09', '@FR-84'] }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await page.addInitScript(instrument);
  const flow = new Flow(baseURL!, serverToken(), sessionFor(info, 'prompt'));
  await flow.sessionStart();
  await open(page, flow.token);
  await showCrew(page);
  await expect(command(page).getByTestId('command-empty'), 'Fresh page: the empty-state line').toHaveText(msg('command.empty'));
  await expect(command(page).getByTestId('command-pill')).toHaveCount(0);
  let sentAt = 0;
  let arrived = 0;

  await step('WHEN a note event of type user_prompt with prompt "Fix the login bug" arrives for the session shown', async () => {
    sentAt = Date.now();
    await flow.prompt('Fix the login bug');
    await expect(command(page).getByTestId('command-pill')).toBeVisible();
    arrived = await page.evaluate(() => performance.now());
  });

  await step("THEN the command panel shows the text \"Fix the login bug\" in its prompt pill and the event's time of day", async () => {
    const pill = command(page).getByTestId('command-pill');
    await expect(pill.getByTestId('command-text')).toHaveText('Fix the login bug');
    await expect(pill.getByTestId('command-token')).toHaveCount(0);
    const time = pill.getByTestId('command-time');
    const iso = (await time.getAttribute('datetime')) ?? '';
    const at = Date.parse(iso);
    expect(at, 'the time is the event time, set when it was posted').toBeGreaterThanOrEqual(sentAt - 2_000);
    expect(at).toBeLessThanOrEqual(Date.now() + 2_000);
    await expect(time).toHaveText(`${msg('command.sent')} ${clockOf(iso)}`);
    await expect(command(page).getByTestId('command-none'), 'Nothing started yet').toHaveText(msg('command.none'));
    // A group named by its visible heading, with no tab stop of its own (Accessible command panel).
    await expect(page.getByRole('group', { name: msg('command.title'), exact: true })).toBeVisible();
    expect(await command(page).locator('button, a, input, textarea, select, [tabindex]').count(), 'no control in the panel').toBe(0);
  });

  await step('THEN (Live prompt) the orchestrator card lights once and within 3 s no animation of the panel is still running', async () => {
    await expect
      .poll(async () => (await lights(page)).filter((l) => l.kind === 'prompt').map((l) => l.key), { timeout: 5_000, message: 'the orchestrator card lit for the prompt' })
      .toEqual(['main']);
    const left = 3_000 - ((await page.evaluate(() => performance.now())) - arrived);
    if (left > 0) await page.waitForTimeout(left);
    const running = await page.evaluate(() =>
      document
        .getAnimations()
        .filter((a) => a.playState === 'running')
        .map((a) => (a.effect as KeyframeEffect | null)?.target)
        .filter((t): t is Element => t instanceof Element && t.closest('[data-testid="command-panel"]') !== null)
        .map((t) => t.className),
    );
    expect(running, 'no animation of the command panel runs 3 s after the prompt').toEqual([]);
    expect((await lights(page)).filter((l) => l.kind === 'prompt').length, 'the orchestrator lit once').toBe(1);
    await shot(page, info, 'command-panel-prompt-sent');
    await scanView('command panel: prompt shown');
  });

  const markup = '<img src=x onerror=alert(1)> **bold**';
  let images = 0;

  await step(`WHEN (Newer prompt, Markup in a prompt) a second prompt ${markup} arrives`, async () => {
    images = await page.evaluate(() => document.images.length);
    await flow.prompt(markup);
  });

  await step('THEN the pill shows the second prompt only, those characters literally, no element is created from them, and no script runs', async () => {
    const text = command(page).getByTestId('command-text');
    await expect(text).toHaveText(markup);
    await expect(command(page).getByText('Fix the login bug')).toHaveCount(0);
    expect(await text.evaluate((el) => el.childElementCount), 'the prompt is one text node').toBe(0);
    expect(await command(page).locator('img, b, strong, a, script').count(), 'no element from the prompt').toBe(0);
    expect(await page.evaluate(() => document.images.length), 'no image added to the page').toBe(images);
    await settle(page);
    expect(w.dialogs, 'no script ran (an alert opens a dialog)').toEqual([]);
    await shot(page, info, 'command-panel-markup-prompt');
    await scanView('command panel: markup prompt shown as text');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Start with no paired brief', { tag: ['@FR-43', '@FR-45', '@FR-80'] }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await page.addInitScript(instrument);
  const flow = new Flow(baseURL!, serverToken(), sessionFor(info, 'start'));
  await flow.sessionStart();
  await open(page, flow.token);
  await showCrew(page);
  await flow.prompt('Ship the billing API');
  // The prompt's own light on the orchestrator comes first; the hand-offs below are counted after it.
  await expect.poll(async () => (await lights(page)).some((l) => l.kind === 'prompt'), { timeout: 5_000 }).toBe(true);
  await settle(page);
  let mark = 0;
  let litMark = 0;

  await step('WHEN an agent.spawn arrives for backend-engineer with parent main and the correlator derived no brief for it', async () => {
    mark = (await plays(page)).length;
    litMark = (await lights(page)).length;
    await flow.start('be-1', 'backend-engineer');
    await expect(card(page, 'be-1')).toBeVisible();
    const st = await flow.state();
    expect(st.agents['be-1']?.parent_id, 'the agent hangs under the orchestrator').toBe('main');
  });

  await step("THEN a hand-off plays from the orchestrator's card to backend-engineer's card along the wire, lighting both cards", async () => {
    const [p] = await waitPlays(page, mark, 1);
    expect(p!.kind, 'a start hand-off').toBe('start');
    await expectWalk(page, info, p!, 'main', 'be-1', 'start');
    // Each card it reaches lights, the orchestrator's first (data-lit, design D4).
    await expect.poll(async () => (await lights(page)).slice(litMark).filter((l) => l.kind === 'start').map((l) => l.key), { timeout: 5_000 }).toEqual(['main', 'be-1']);
    // Exactly one: nothing else plays for this start.
    await page.waitForTimeout(900);
    expect((await plays(page)).length - mark, 'one hand-off for the start').toBe(1);
    // Agents started by the prompt: listed with the status word and its icon.
    const entry = command(page).getByTestId('command-entry');
    await expect(entry).toHaveCount(1);
    await expect(entry.locator('.sw-command__name')).toHaveText('backend-engineer');
    await expectBadge(entry, 'running', msg('status.running'));
    // Small crew: two agents at 1280 by 800 get a canvas at least 24 rem tall, and at most 85% of the window.
    const vp = await boxOf(page.getByTestId('crew-viewport'));
    expect(vp.height, 'the canvas is at least 384 px tall').toBeGreaterThanOrEqual(384);
    expect(vp.height, 'the canvas is at most 680 px tall').toBeLessThanOrEqual(680);
    await shot(page, info, 'start-hand-off');
    await scanView('crew after a start hand-off');
  });

  await step('WHEN (Start with a brief) an agent.spawn for qa-engineer and the msg.brief from main to qa-engineer arrive together', async () => {
    await settle(page);
    mark = (await plays(page)).length;
    litMark = (await lights(page)).length;
    await flow.spawn('qa-engineer', 'Test the billing API end to end.');
    await flow.start('qa-1', 'qa-engineer');
    await expect(card(page, 'qa-1')).toBeVisible();
  });

  await step("THEN exactly one hand-off plays from the orchestrator's card to qa-engineer's card, in the brief's kind colour", async () => {
    const [p] = await waitPlays(page, mark, 1);
    expect(p!.kind, 'the brief kind').toBe('brief');
    await expectWalk(page, info, p!, 'main', 'qa-1', 'brief');
    await expect.poll(async () => (await lights(page)).slice(litMark).filter((l) => l.kind === 'brief').map((l) => l.key), { timeout: 5_000 }).toEqual(['main', 'qa-1']);
    await page.waitForTimeout(900);
    expect((await plays(page)).length - mark, 'one hand-off for the start and its brief').toBe(1);
    await expect(command(page).getByTestId('command-entry')).toHaveCount(2);
    await scanView('crew after a start with a brief');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Open by pointer', { tag: ['@FR-35', '@FR-80', '@FR-84', '@FR-85'] }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  const flow = new Flow(baseURL!, serverToken(), sessionFor(info, 'pointer'));
  await sixCrew(flow);
  await openSix(page, flow);
  let before: Layout | undefined;
  let chosen = '';

  await step('WHEN (Nothing chosen) the dashboard shows a crew and no card is chosen', async () => {
    await expect(drawer(page)).toHaveCount(0);
  });

  await step('THEN the canvas fills the crew region\'s width, and no "No agent selected" text or detail region is on the page', async () => {
    const body = await page.locator('[data-region="crew"] .sw-region__body').evaluate((el) => {
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      return { left: r.left + parseFloat(cs.paddingLeft) + parseFloat(cs.borderLeftWidth), right: r.right - parseFloat(cs.paddingRight) - parseFloat(cs.borderRightWidth) };
    });
    const frame = await boxOf(page.locator('.sw-crew__frame'));
    const vp = await boxOf(page.getByTestId('crew-viewport'));
    expect(Math.abs(frame.left - body.left), 'the canvas starts at the region content edge').toBeLessThanOrEqual(1);
    expect(Math.abs(frame.right - body.right), 'the canvas ends at the region content edge: no detail column').toBeLessThanOrEqual(1);
    expect(Math.abs(vp.width - frame.width), 'the viewport is as wide as the frame').toBeLessThanOrEqual(1);
    await expect(page.locator('[data-region="detail"]')).toHaveCount(0);
    await expect(page.getByRole('complementary')).toHaveCount(0);
    await expect(page.getByText('No agent selected', { exact: true })).toHaveCount(0);
    // Regions numbered without a gap: 01 to 06 in reading order, the message stream 06.
    const numbers = await page.locator('[data-region]').evaluateAll((els) => els.map((e) => `${e.getAttribute('data-region')}:${e.querySelector('.sw-region__index')?.textContent ?? ''}`));
    expect(numbers).toEqual(['inbox:01', 'switcher:02', 'board:03', 'pipeline:04', 'crew:05', 'stream:06']);
    await shot(page, info, 'nothing-chosen');
    await scanView('crew, nothing chosen');
  });

  await step('WHEN (Open by pointer) the user clicks a card', async () => {
    // The leftmost sub-agent card: in view, and clear of where the drawer opens.
    const boxes = await page.locator('[data-testid="agent-card"]:not([data-key="main"])').evaluateAll((els) => els.map((e) => ({ key: (e as HTMLElement).dataset.key ?? '', left: e.getBoundingClientRect().left })));
    chosen = boxes.sort((a, b) => a.left - b.left)[0]!.key;
    await card(page, chosen).scrollIntoViewIfNeeded();
    before = await layout(page);
    await card(page, chosen).click();
  });

  const name = SIX.find(([id]) => id === chosen)?.[1] ?? '';

  await step('THEN the drawer opens showing that agent, and keyboard focus stays on the card', async () => {
    await expect(drawer(page)).toHaveAttribute('data-agent', chosen);
    await expect(drawer(page)).toHaveAttribute('data-mode', 'drawer');
    // Name and role: a dialog named by the agent, its heading the agent's name.
    const dialog = page.getByRole('dialog', { name, exact: true });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('heading', { level: 3, name, exact: true })).toBeVisible();
    // Status as word and icon.
    await expectBadge(dialog, 'running', msg('status.running'));
    await expect(card(page, chosen)).toBeFocused();
    await expect(card(page, chosen)).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByRole('dialog')).toHaveCount(1);
  });

  await step('THEN (Drawer overlays the canvas) it covers the canvas\'s right edge, the canvas keeps its width, and the region heading, the zoom controls, and the command band remain visible and reachable', async () => {
    await settle(page);
    const frame = await boxOf(page.locator('.sw-crew__frame'));
    const d = await boxOf(drawer(page));
    expect(Math.abs(d.right - frame.right), 'the drawer sits on the canvas frame\'s right edge').toBeLessThanOrEqual(1);
    expect(d.top, 'it starts at the canvas frame, below the toolbar').toBeGreaterThanOrEqual(frame.top - 1);
    expect(d.bottom, 'it ends at the canvas frame').toBeLessThanOrEqual(frame.bottom + 1);
    expect(d.width, 'at most 420 px wide').toBeLessThanOrEqual(421);
    expect(d.width, 'narrower than the canvas').toBeLessThan(frame.width);
    const now = await layout(page);
    expect(now.viewportWidth, 'the canvas keeps its width').toBe(before!.viewportWidth);
    for (const [what, l] of [
      ['region heading', page.locator('#crew-title')],
      ['zoom controls', page.getByTestId('zoom-in')],
      ['command band', page.locator('#command-title')],
    ] as const) {
      await expect(l, `${what} visible`).toBeVisible();
      expect(await uncovered(l), `${what} is not covered by the drawer`).toBe(true);
    }
    // Opening does not reflow: same card positions and rows, zoom level, and scroll position.
    expect(now.cards, 'the cards keep their positions').toEqual(before!.cards);
    expect([now.zoom, now.scrollLeft, now.scrollTop], 'zoom and scroll unchanged').toEqual([before!.zoom, before!.scrollLeft, before!.scrollTop]);
    await shot(page, info, 'drawer-open-pointer');
    await scanView('drawer open by pointer');
  });

  await step('WHEN (Close button) the user activates the close button', async () => {
    await drawer(page).getByRole('button', { name: msg('detail.close'), exact: true }).click();
  });

  await step('THEN the drawer is removed and focus is on the card that opened it; the cards, zoom, and scroll are as before it opened', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(card(page, chosen)).toBeFocused();
    await expect(card(page, chosen)).toHaveAttribute('aria-selected', 'false');
    await settle(page);
    const after = await layout(page);
    expect(after.cards, 'the cards keep their positions').toEqual(before!.cards);
    expect([after.zoom, after.scrollLeft, after.scrollTop], 'zoom and scroll unchanged').toEqual([before!.zoom, before!.scrollLeft, before!.scrollTop]);
    await scanView('drawer closed by its button');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Open by keyboard', { tag: ['@FR-35', '@FR-84', '@NFR-09'] }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  const flow = new Flow(baseURL!, serverToken(), sessionFor(info, 'keyboard'));
  await sixCrew(flow);
  await openSix(page, flow);

  await step('WHEN a card has focus and the user presses Enter', async () => {
    expect(await tabIntoTree(page), 'the tree is one tab stop, on the orchestrator').toBe('main');
    await arrowTo(page, 'fe-1');
    await page.keyboard.press('Enter');
  });

  await step('THEN the detail drawer opens and focus moves into it', async () => {
    await expect(drawer(page)).toHaveAttribute('data-agent', 'fe-1');
    await expect(page.getByRole('dialog', { name: 'frontend-engineer', exact: true })).toBeVisible();
    expect(await drawer(page).evaluate((d) => d.contains(document.activeElement)), 'focus is inside the drawer').toBe(true);
    await settle(page);
    await shot(page, info, 'drawer-open-keyboard');
    await scanView('drawer open by keyboard');
  });

  await step('THEN Escape closes it and returns focus to the card', async () => {
    await page.keyboard.press('Escape');
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, 'fe-1')).toBeFocused();
  });

  let target = '';
  let opener = '';

  await step('WHEN (Card under the drawer edge) the drawer is open and the user moves focus with the keyboard to a card that lies under it', async () => {
    const keys = await page.locator('[data-testid="agent-card"]:not([data-key="main"])').evaluateAll((els) => els.map((e) => ({ key: (e as HTMLElement).dataset.key ?? '', left: e.getBoundingClientRect().left })));
    opener = keys.sort((a, b) => a.left - b.left)[0]!.key;
    await card(page, opener).click();
    await expect(drawer(page)).toHaveAttribute('data-agent', opener);
    await expect(card(page, opener)).toBeFocused();
    await settle(page);
    // The card most covered by the drawer.
    const d = await boxOf(drawer(page));
    const covered = await page.locator('[data-testid="agent-card"]').evaluateAll(
      (els, d) =>
        els
          .map((e) => {
            const r = e.getBoundingClientRect();
            const w = Math.max(0, Math.min(r.right, d.right) - Math.max(r.left, d.left));
            const h = Math.max(0, Math.min(r.bottom, d.bottom) - Math.max(r.top, d.top));
            return { key: (e as HTMLElement).dataset.key ?? '', area: w * h };
          })
          .sort((a, b) => b.area - a.area),
      d,
    );
    target = covered[0]!.key;
    expect(covered[0]!.area, `${target} lies under the drawer before focus moves to it`).toBeGreaterThan(0);
    await arrowTo(page, target);
  });

  await step('THEN the canvas scrolls until that card is visible beside the drawer, and the drawer keeps showing the chosen agent', async () => {
    await expect
      .poll(async () => {
        const c = await boxOf(card(page, target));
        const d = await boxOf(drawer(page));
        const v = await page.getByTestId('crew-viewport').evaluate((el) => {
          const r = el.getBoundingClientRect();
          return { left: r.left + el.clientLeft, top: r.top + el.clientTop, bottom: r.top + el.clientTop + el.clientHeight };
        });
        return c.right <= d.left + 1 && c.left >= v.left - 1 && c.top >= v.top - 1 && c.bottom <= v.bottom + 1;
      }, { timeout: 5_000, message: `${target} is whole and clear of the drawer` })
      .toBe(true);
    // Canvas usable behind the drawer: focus moved card to card, the drawer still shows the agent first chosen.
    await expect(card(page, target)).toBeFocused();
    await expect(drawer(page)).toHaveAttribute('data-agent', opener);
    await shot(page, info, 'card-under-drawer-revealed');
    await scanView('drawer open, focused card scrolled clear of it');
  });

  await step('WHEN (Escape from a card) the drawer is open and focus is on a card, and the user presses Escape', async () => {
    await page.keyboard.press('Escape');
  });

  await step('THEN the drawer closes and focus stays on that card', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, target)).toBeFocused();
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});
