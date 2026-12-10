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
// reflows). These run in the 1280-light project only.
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
//
// agent-detail-dismiss (stage 4; crew-canvas; FR-35, FR-84, FR-85, NFR-09;
// ADR-080 amended) adds one test per browser-visible scenario of its delta,
// each tagged @agent-detail-dismiss. All of them run in the 1280-light project;
// the @motion ones also in 1280-light-reduced-motion, and the @scrollbar one
// also in 1280-light-scrollbars:
//
//   Detail drawer closes on a click outside (only an empty area closes it; an
//     action keeps it open and only runs: design D1, user decision
//     2026-12-11): Click on empty canvas, Click elsewhere on the page (also a
//     focusable heading and a region's background), Click on a control outside
//     the drawer (a button and a message row), Click on a change in the
//     switcher (its own session: the planner and the reviewer each ran an
//     `openspec` command naming a change), Click on another card, Pan does not
//     close (@scrollbar: also pressed and dragged on a real scrollbar), Zoom
//     and language controls keep it open, Selecting text does not close (also
//     text on no control, so the selection alone keeps it), Unsent note kept
//     (and the Resend box, whose Cancel removes itself during the click),
//     Keyboard activation outside, Narrow sheet unchanged (400 px from the
//     first paint; the open sheet also in dark), Closing is instant (@motion),
//     Replay, demo, and export (`specwave demo` and `specwave replay` of the
//     demo session, each started by the test on --port 0 and stopped by it)
//   Detail drawer close button is an icon: Name in both languages, Icon only,
//     Top-right placement, Target size (1280, then 400, then 1280 again),
//     Keyboard (the focus indicator in light and in dark), Axe scan with the
//     icon button (the four ways a theme applies: light and dark from the
//     system preference, a saved light over a dark system, and a saved dark
//     over a light system; the icon's 3:1 contrast in each)
//   Agent detail panel: The open card chosen again, The open card chosen again
//     by keyboard, Double click on a card
//   Detail drawer never hides the focused card: Opening does not scroll the
//     page (@motion; scrollX, scrollY, and the first card's x on every frame,
//     by pointer and by Enter, with the canvas fully in view and with it only
//     partly in view, its frame's bottom 100 px below the window: design D11)
//
// Theme and width inside the tests (user decision 2026-12-11, which replaced
// the 1280-dark, 400-light, and 400-dark projects): the dark theme is set only
// where it changes what is checked, then set back to light. That is the axe
// scan with the icon button and the icon's contrast (page.emulateMedia for the
// system preference, the media block of tokens.css, and the header toggle for
// a saved theme, data-theme), and the drawer's visual states with
// page.emulateMedia: the close button's focus indicator (Keyboard), the sheet
// (Narrow sheet unchanged), and the steering states with an expired note
// (Unsent note kept). Narrow sheet unchanged sets the window to 400 by 800 px
// with page.setViewportSize before the page loads, so it is narrow from the
// first paint, and Target size narrows it while the drawer is open; both set
// it back to 1280 by 800. The rest check behaviour the theme does not change,
// in light (the Zoom and language test clicks the theme toggle as an action).
//
// Not in e2e: the exported page of "Replay, demo, and export". It is opened
// from file:// with add-html-export's own fixtures, and renders the same
// CrewCanvasView (one code path, ADR-034), whose outside-click listener the
// unit tests of CrewCanvas.drawer.test.tsx cover. Nor the link of "Click on a
// control outside the drawer": the dashboard has no link to click (no
// `a[href]` or `role="link"` in web/src), so the test records the links it
// finds on the page and the unit tests cover that kind.
//
// Their instrumentation (init script, test-only) logs every click that reaches
// the document in the bubbling phase, with its `detail`, so a test that expects
// the drawer to stay open shows which guard kept it: a click that arrived (an
// action, a selection, a draft, a keyboard click with detail 0) or a click that
// never arrived (the pan's click, swallowed at the canvas). A step that relies
// on an empty area first checks that no action holds the clicked element
// (actionAbove, the design D1 list).
import { mkdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page, TestInfo } from '@playwright/test';
import { machineAt, startDemo, type DemoServer } from '../support/demo';
import { expect, settle, test, type AxeSummary } from '../support/fixtures';
import { SESSIONS } from '../support/replay';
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

/** The parts of GET /v1/state the tests read. */
interface ServerState {
  session: { id: string };
  agents: Record<string, { parent_id: string; status: string; change_id: string }>;
  changes: Record<string, unknown>;
}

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

  async state(): Promise<ServerState> {
    const res = await fetch(`${this.server}/v1/state`, { headers: { authorization: `Bearer ${this.token}` } });
    expect(res.status, 'GET /v1/state').toBe(200);
    return (await res.json()) as ServerState;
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

  /**
   * PreToolUse of Bash inside a sub-agent. An `openspec … --change <id>` command makes the stage detector send a
   * stage.enter for that agent, which gives the agent the change and adds the change to the projection.
   */
  bash(agent: string, type: string, command: string): Promise<void> {
    const b = fixture('pre-tool-use-bash-subagent');
    b.agent_id = agent;
    b.agent_type = type;
    b.tool_use_id = `toolu_cwd${String(++this.calls).padStart(4, '0')}`;
    b.tool_input = { command, description: 'OpenSpec' };
    return this.post(b);
  }

  /** Waits until the projection holds every change named here and each agent has its change. */
  async untilChanges(byAgent: Record<string, string>): Promise<void> {
    await expect
      .poll(async () => {
        const st = await this.state();
        return st.session.id === this.session && Object.entries(byAgent).every(([agent, change]) => st.agents[agent]?.change_id === change && st.changes[change] !== undefined);
      }, { timeout: 15_000, message: `changes ${JSON.stringify(byAgent)} in the projection` })
      .toBe(true);
  }

  /** SubagentStop: an agent.stop. A paused agent's stop is never blocked, so a note still queued for it expires (ARCHITECTURE §7.5). */
  stop(agent: string, type: string, text: string): Promise<void> {
    const b = fixture('subagent-stop');
    b.agent_id = agent;
    b.agent_type = type;
    b.agent_transcript_path = `/workspace/.claude/projects/-workspace-project/${this.session}/subagents/agent-${agent}.jsonl`;
    b.last_assistant_message = text;
    b.background_tasks = [];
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

// ------------------------------------------------------ agent-detail-dismiss

const ID_STRINGS = JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'id.json'), 'utf8')) as Record<string, string>;
const idMsg = (k: string): string => {
  const v = ID_STRINGS[k];
  if (v === undefined) throw new Error(`missing id i18n key ${k}`);
  return v;
};

/** The crew of the agent-detail-dismiss tests: the planner and the reviewer start with a brief each, so the message stream holds two messages. */
const DISMISS = [
  ['pl-1', 'planner', 'Plan the billing API rollout in three steps.'],
  ['rv-1', 'reviewer', 'Review the billing API plan before it ships.'],
  ['be-1', 'backend-engineer', ''],
  ['qa-1', 'qa-engineer', ''],
  ['dw-1', 'docs-writer', ''],
  ['se-1', 'security-reviewer', ''],
] as const;
const PLANNER = 'pl-1';
const REVIEWER = 'rv-1';
const NOTE = 'check the tests';

interface DocClick {
  detail: number;
  target: string;
}
type ClickWin = { __docClicks: DocClick[] };

/** Test-only (init script): every click that reaches the document in the bubbling phase, as the drawer's own listener would see it. */
function logClicks(): void {
  const w = window as unknown as ClickWin;
  w.__docClicks = [];
  document.addEventListener('click', (e) => {
    const t = e.target;
    let name = String(t);
    if (t instanceof Element) {
      const cls = typeof t.className === 'string' && t.className.trim() !== '' ? `.${t.className.trim().split(/\s+/).join('.')}` : '';
      name = `${t.tagName.toLowerCase()}${t.id === '' ? '' : `#${t.id}`}${cls}`;
    }
    w.__docClicks.push({ detail: e.detail, target: name });
  });
}

/** The clicks that reached the document since the last call. */
const takeClicks = (page: Page): Promise<DocClick[]> => page.evaluate(() => (window as unknown as ClickWin).__docClicks.splice(0));

/** SessionStart, then the crew of the dismiss tests, until the projection holds every one of them. */
async function postCrew(flow: Flow): Promise<void> {
  await flow.sessionStart();
  for (const [id, type, brief] of DISMISS) {
    if (brief !== '') await flow.spawn(type, brief);
    await flow.start(id, type);
  }
  await flow.untilAgents(DISMISS.map(([id]) => id));
}

/** Waits until every wire is drawn and the page is still, then brings the crew region into the window. */
async function crewReady(page: Page): Promise<void> {
  await expect
    .poll(() => page.locator('path[data-testid="wire"]').evaluateAll((ps) => ps.length > 0 && ps.every((p) => (p.getAttribute('d') ?? '') !== '')), {
      message: 'every wire has a path',
      timeout: 10_000,
    })
    .toBe(true);
  await settle(page);
  await showCrew(page);
}

/** Posts the crew, opens the dashboard on it with every wire drawn and the stream filled, and brings the crew region into the window. */
async function dismissPage(page: Page, info: TestInfo, server: string, tag: string, withPlays = false): Promise<Flow> {
  await page.addInitScript(logClicks);
  if (withPlays) await page.addInitScript(instrument);
  const flow = new Flow(server, serverToken(), sessionFor(info, tag));
  await postCrew(flow);
  await open(page, flow.token);
  await expect(cards(page)).toHaveCount(DISMISS.length + 1, { timeout: 15_000 });
  await expect(page.getByTestId('message'), 'one brief each for the planner and the reviewer').toHaveCount(2, { timeout: 15_000 });
  await crewReady(page);
  return flow;
}

/**
 * The actions of design D1 (user decision 2026-12-11), and the cards: a click whose path holds one of these, or an
 * element with a tabindex that is not a heading, never closes the drawer by itself. The tests use it only to check a
 * precondition: an empty-area step clicks where none of these is.
 */
const D1_ACTION =
  'a[href], button, input, select, textarea, summary, label, [role="button"], [role="link"], [role="tab"], [role="option"], [role="menuitem"], [role="checkbox"], [role="radio"], [role="switch"], [role="treeitem"]';

/**
 * In the page: the first element from `el` up that is an action by design D1 (or a card, or the drawer), described;
 * null for an empty area. Self-contained, because Playwright sends its source text to the page.
 */
const firstAction = (el: Element, sel: string): string | null => {
  const name = (e: Element): string => {
    const cls = typeof e.className === 'string' && e.className.trim() !== '' ? `.${e.className.trim().split(/\s+/).join('.')}` : '';
    return `${e.tagName.toLowerCase()}${e.id === '' ? '' : `#${e.id}`}${cls}`;
  };
  for (let e: Element | null = el; e !== null; e = e.parentElement) {
    if (e.matches(sel) || e.matches('dialog') || (e.hasAttribute('tabindex') && !/^H[1-6]$/.test(e.tagName))) return name(e);
  }
  return null;
};

/** The action that holds the element `l`, or null when it is an empty area. */
const actionAbove = (l: Locator): Promise<string | null> => l.evaluate(firstAction, D1_ACTION);

/** The action that holds the element at the point `p` of the window, or null when it is an empty area. */
async function actionAt(page: Page, p: { x: number; y: number }): Promise<string | null> {
  const handle = await page.evaluateHandle(({ x, y }) => document.elementFromPoint(x, y), p);
  try {
    const el = handle.asElement();
    return el === null ? 'no element at the point' : await el.evaluate(firstAction, D1_ACTION);
  } finally {
    await handle.dispose();
  }
}

/** The drawer is open for `key`, named `name`, and is the only dialog; the card shows it is chosen. */
async function expectOpenFor(page: Page, key: string, name: string): Promise<void> {
  await expect(drawer(page)).toHaveAttribute('data-agent', key);
  await expect(drawer(page)).toHaveAttribute('data-mode', 'drawer');
  await expect(page.getByRole('dialog', { name, exact: true })).toBeVisible();
  await expect(page.getByRole('dialog')).toHaveCount(1);
  await expect(card(page, key)).toHaveAttribute('aria-selected', 'true');
}

/** Opens the drawer with a real pointer click on the card `key` (Open by pointer: focus stays on the card). */
async function openByPointer(page: Page, key: string, mode: 'drawer' | 'sheet' = 'drawer'): Promise<void> {
  await card(page, key).click();
  await expect(drawer(page)).toHaveAttribute('data-agent', key);
  await expect(drawer(page)).toHaveAttribute('data-mode', mode);
  if (mode === 'drawer') await expect(card(page, key)).toBeFocused();
  await settle(page);
}

const closeButton = (page: Page, name = msg('detail.close')): Locator => drawer(page).getByRole('button', { name, exact: true });
/** "What appears here: Changes": the empty state's disclosure in the change switcher, a plain button outside the drawer, beside the canvas at 1280. */
const changesMore = (page: Page): Locator => page.getByRole('button', { name: `${msg('empty.more')}: ${msg('switcher.title')}`, exact: true });
const noteBox = (page: Page): Locator => drawer(page).getByTestId('steer-form').getByTestId('steer-text');

interface Still extends Layout {
  pageX: number;
  pageY: number;
}
/** What closing must not move: the cards, the zoom, the canvas scroll, and the page scroll. */
async function still(page: Page): Promise<Still> {
  const l = await layout(page);
  const p = await page.evaluate(() => ({ pageX: window.scrollX, pageY: window.scrollY }));
  return { ...l, ...p };
}

/** A point on the canvas background, in the viewport's own padding: no card, section, wire, or drawer under it, and in the window. */
async function backgroundPoint(page: Page): Promise<{ x: number; y: number }> {
  const p = await page.evaluate(() => {
    const vp = document.querySelector<HTMLElement>('[data-testid="crew-viewport"]')!;
    const r = vp.getBoundingClientRect();
    const top = Math.max(r.top, document.querySelector('.sw-top')?.getBoundingClientRect().bottom ?? 0);
    const bottom = Math.min(r.bottom, window.innerHeight);
    for (let y = top + 16; y < bottom - 16; y += 8) {
      for (const x of [r.left + 12, r.left + 20]) {
        const hit = document.elementFromPoint(x, y);
        if (hit !== null && vp.contains(hit) && hit.closest('[role="treeitem"], dialog, .sw-crew__section, svg') === null) return { x, y };
      }
    }
    return null;
  });
  expect(p, 'a point on the canvas background, clear of every card and of the drawer').not.toBeNull();
  return p!;
}

const themeOf = (page: Page): Promise<string> =>
  page.evaluate(() => document.documentElement.getAttribute('data-theme') ?? (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'));

/** The theme on screen, the system preference the page sees, and the theme saved with the header toggle (data-theme). */
interface Scheme {
  theme: string;
  prefersDark: boolean;
  saved: string | null;
}
const schemeOf = (page: Page): Promise<Scheme> =>
  page.evaluate(() => {
    const saved = document.documentElement.getAttribute('data-theme');
    const prefersDark = matchMedia('(prefers-color-scheme: dark)').matches;
    return { theme: saved ?? (prefersDark ? 'dark' : 'light'), prefersDark, saved };
  });

/**
 * Sets the system preference of the page (page.emulateMedia) with no theme saved, and waits until the page shows it.
 * Dark is the theme the removed 1280-dark and 400-dark projects gave from the first paint (the media block of
 * tokens.css); a test that sets dark sets light again when its dark checks are done.
 */
async function preferScheme(page: Page, scheme: 'light' | 'dark'): Promise<void> {
  await page.emulateMedia({ colorScheme: scheme });
  await expect
    .poll(() => schemeOf(page), { message: `the system prefers ${scheme}, no theme saved` })
    .toEqual({ theme: scheme, prefersDark: scheme === 'dark', saved: null });
  await settle(page);
}

/** The window of every project (playwright.crew-wires-drawer.config.ts). */
const WIDE = { width: 1280, height: 800 };
/** Below the sheet's 560 px breakpoint: the drawer is the modal sheet. */
const NARROW = { width: 400, height: 800 };

/** The X's stroke against the first opaque background behind it (WCAG 1.4.11 non-text contrast; axe checks text only). */
function iconContrast(page: Page): Promise<{ stroke: string; background: string; from: string; ratio: number }> {
  return closeButton(page).evaluate((btn) => {
    const parse = (c: string): number[] | null => {
      const m = c.match(/rgba?\(([^)]+)\)/);
      if (!m) return null;
      const p = m[1]!.split(/[ ,/]+/).filter(Boolean).map(Number);
      return [p[0]!, p[1]!, p[2]!, p[3] ?? 1];
    };
    const lum = (c: number[]): number => {
      const f = (v: number): number => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * f(c[0]!) + 0.7152 * f(c[1]!) + 0.0722 * f(c[2]!);
    };
    const path = btn.querySelector('svg path');
    const stroke = path === null ? '' : getComputedStyle(path).stroke;
    let bg: number[] | null = null;
    let from = '';
    for (let el: Element | null = btn; el !== null; el = el.parentElement) {
      const c = parse(getComputedStyle(el).backgroundColor);
      if (c !== null && c[3]! >= 1) {
        bg = c;
        from = `${el.tagName.toLowerCase()}.${[...el.classList].join('.')}`;
        break;
      }
    }
    const fg = parse(stroke);
    if (fg === null || bg === null) return { stroke, background: '', from, ratio: 0 };
    const [hi, lo] = [lum(fg), lum(bg)].sort((a, b) => b - a) as [number, number];
    return { stroke, background: `rgb(${bg.slice(0, 3).join(', ')})`, from, ratio: Math.round(((hi + 0.05) / (lo + 0.05)) * 100) / 100 };
  });
}

interface Frame {
  t: number;
  sx: number;
  sy: number;
  cx: number;
  dl: number | null;
}
interface Jump {
  base: Frame;
  frames: Frame[];
  pageScrolls: number;
  /** The time of each counted scroll event on the document. */
  scrollTimes: number[];
  at: number | null;
}
type JumpWin = { __jump: Jump; __jumpDone: boolean };

/**
 * Starts recording, on every animation frame, the page's scrollX and scrollY, the first card's x, and the drawer's
 * left edge, and resolves once one frame is in, so the recording starts before the action. It stops 400 ms after the
 * first pointerdown, Enter, or Space; every scroll event on the document is counted.
 *
 * It first waits two frames. A scroll event fires in the frame after its scroll, before that frame's animation frame
 * callbacks, so the event of the test's own scroll just before (showCrew, the partly-in-view scroll) has fired by then
 * and is not counted as one the action caused.
 */
async function startFrames(page: Page): Promise<void> {
  await page.evaluate(
    () =>
      new Promise<void>((ok) => {
        const w = window as unknown as JumpWin;
        const first = document.querySelector('[data-testid="agent-card"]')!;
        const sample = (): Frame => {
          const d = document.querySelector('[data-testid="agent-detail"]');
          return { t: performance.now(), sx: window.scrollX, sy: window.scrollY, cx: first.getBoundingClientRect().x, dl: d === null ? null : d.getBoundingClientRect().left };
        };
        const record = (): void => {
          const j: Jump = { base: sample(), frames: [], pageScrolls: 0, scrollTimes: [], at: null };
          w.__jump = j;
          w.__jumpDone = false;
          const onScroll = (e: Event): void => {
            if (e.target !== document) return;
            j.pageScrolls += 1;
            j.scrollTimes.push(performance.now());
          };
          const onDown = (): void => {
            j.at ??= performance.now();
          };
          const onKey = (e: KeyboardEvent): void => {
            if (e.key === 'Enter' || e.key === ' ') j.at ??= performance.now();
          };
          addEventListener('scroll', onScroll, { capture: true, passive: true });
          addEventListener('pointerdown', onDown, true);
          addEventListener('keydown', onKey, true);
          const tick = (): void => {
            const f = sample();
            j.frames.push(f);
            if (j.frames.length === 1) ok();
            // The frame's own time decides, so the last frame recorded is at least 400 ms after the action.
            if (j.at === null || f.t - j.at < 400) {
              requestAnimationFrame(tick);
              return;
            }
            removeEventListener('scroll', onScroll, { capture: true });
            removeEventListener('pointerdown', onDown, true);
            removeEventListener('keydown', onKey, true);
            w.__jumpDone = true;
          };
          requestAnimationFrame(tick);
        };
        // Two frames before the base sample and the listeners (see above).
        requestAnimationFrame(() => requestAnimationFrame(record));
      }),
  );
}

async function stopFrames(page: Page): Promise<Jump> {
  await page.waitForFunction(() => (window as unknown as JumpWin).__jumpDone === true, undefined, { timeout: 10_000 });
  return page.evaluate(() => (window as unknown as JumpWin).__jump);
}

/** Every recorded frame has the page scroll and the first card's x of the frame before the action (FR-84, D10, D11). */
function expectNothingMoved(j: Jump, label: string): void {
  const uniq = (k: 'sx' | 'sy' | 'cx'): number[] => [...new Set(j.frames.map((f) => f[k]))];
  expect(j.at, `${label}: the action was seen`).not.toBeNull();
  expect(j.frames[0]!.t, `${label}: the first frame is from before the action`).toBeLessThan(j.at!);
  expect(j.frames[j.frames.length - 1]!.t - j.at!, `${label}: frames run to 400 ms after the action`).toBeGreaterThanOrEqual(400);
  expect(j.base.sy, `${label}: the page is scrolled down to the canvas`).toBeGreaterThan(0);
  expect(uniq('sx'), `${label}: window.scrollX on every frame (before: ${j.base.sx})`).toEqual([j.base.sx]);
  expect(uniq('sy'), `${label}: window.scrollY on every frame (before: ${j.base.sy})`).toEqual([j.base.sy]);
  expect(uniq('cx'), `${label}: the first card's x on every frame (before: ${j.base.cx})`).toEqual([j.base.cx]);
  const when = j.scrollTimes.map((t) => `${(t - j.at!).toFixed(1)} ms`).join(', ');
  expect(j.pageScrolls, `${label}: scroll events on the document (${when === '' ? 'none' : `at ${when} after the action`})`).toBe(0);
}

/** Absolute card boxes, so a page scroll shows too (layout() is relative to the stage). */
const cardBoxes = (page: Page): Promise<Record<string, string>> =>
  page.evaluate(() => {
    const out: Record<string, string> = {};
    for (const el of document.querySelectorAll<HTMLElement>('[data-testid="agent-card"]')) {
      const r = el.getBoundingClientRect();
      out[el.dataset.key ?? ''] = `${r.left.toFixed(1)},${r.top.toFixed(1)} ${r.width.toFixed(1)}x${r.height.toFixed(1)}`;
    }
    return out;
  });

/** Focus moves into the drawer in an effect that runs after the render, so this waits for it. */
const expectFocusInDrawer = (page: Page, message: string): Promise<void> =>
  expect.poll(() => drawer(page).evaluate((d) => d.contains(document.activeElement)), { message, timeout: 5_000 }).toBe(true);

const dismissTags = (...more: string[]): string[] => ['@FR-35', '@FR-84', '@agent-detail-dismiss', ...more];

// ------------------------------------------- Detail drawer closes on a click outside

test('crew-canvas › Click on empty canvas', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'bg');
  let before: Still | undefined;

  await step('WHEN the drawer is open at a 1280 px wide window and the user clicks the canvas background away from any card', async () => {
    expect(page.viewportSize()?.width).toBe(1280);
    await openByPointer(page, PLANNER);
    await shot(page, info, 'dismiss-drawer-open');
    await scanView('drawer open for the planner');
    before = await still(page);
    await takeClicks(page);
    const p = await backgroundPoint(page);
    await page.mouse.click(p.x, p.y);
  });

  await step('THEN the drawer is removed, focus is on the card that opened it, and the zoom level and scroll position are unchanged', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await expect(card(page, PLANNER)).toHaveAttribute('aria-selected', 'false');
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
    await settle(page);
    expect(await still(page), 'cards, zoom, canvas scroll, and page scroll as before').toEqual(before);
    await shot(page, info, 'dismiss-closed-by-background');
    await scanView('drawer closed by a click on the canvas background');
  });

  await step('WHEN (D5) the drawer was opened with Enter, so focus is inside it, and the user clicks the canvas background', async () => {
    await page.keyboard.press('Enter');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expectFocusInDrawer(page, 'focus is inside the drawer');
    await settle(page);
    before = await still(page);
    const p = await backgroundPoint(page);
    await page.mouse.click(p.x, p.y);
  });

  await step('THEN the drawer is removed and focus, which would be lost, returns to the card without a scroll', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await settle(page);
    expect(await still(page)).toEqual(before);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Click elsewhere on the page', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'elsewhere');

  await step("WHEN the drawer is open and the user clicks the message stream's heading", async () => {
    await openByPointer(page, PLANNER);
    expect(await actionAbove(page.locator('#stream-title')), 'no action holds the heading: an empty area (design D1)').toBeNull();
    await takeClicks(page);
    await page.locator('#stream-title').click();
  });

  await step('THEN the drawer is removed', async () => {
    await expect(drawer(page)).toHaveCount(0);
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
    // D5: a heading takes no focus, so the click left focus on the page body; it goes back to the opening card.
    await expect(card(page, PLANNER)).toBeFocused();
    await scanView('drawer closed by a click on the stream heading');
  });

  await step('WHEN (D5) the drawer is open and the user clicks a heading that takes focus: the stage pipeline title with tabindex -1, as the dashboard sets it when a change card opens the crew view', async () => {
    await showCrew(page);
    await openByPointer(page, PLANNER);
    await page.locator('#pipeline-title').evaluate((el) => el.setAttribute('tabindex', '-1'));
    await page.locator('#pipeline-title').click();
  });

  await step('THEN the drawer is removed and focus stays on that heading, where the click put it', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(page.locator('#pipeline-title')).toBeFocused();
    await scanView('drawer closed by a click on a focusable heading');
  });

  let at = { x: 0, y: 0 };
  let before: Still | undefined;

  await step("WHEN (a region's background, design D1) the drawer is open and the user clicks the message stream region's head beside its heading, where no control is", async () => {
    await showCrew(page);
    await openByPointer(page, PLANNER);
    const head = page.locator('[data-region="stream"] .sw-region__head');
    await head.scrollIntoViewIfNeeded();
    // 40 px right of the heading, on the head row's own background.
    at = await head.evaluate((el) => {
      const h = el.querySelector('h2')!.getBoundingClientRect();
      const r = el.getBoundingClientRect();
      return { x: Math.min(h.right + 40, r.right - 8), y: h.top + h.height / 2 };
    });
    const hit = await page.evaluate(({ x, y }) => {
      const el = document.elementFromPoint(x, y);
      return el === null ? '' : `${el.tagName.toLowerCase()}.${[...el.classList].join('.')}`;
    }, at);
    expect(hit, "the point is on the region head's own background").toBe('div.sw-region__head');
    expect(await actionAt(page, at), 'no action holds the point: an empty area (design D1)').toBeNull();
    await settle(page);
    before = await still(page);
    await takeClicks(page);
    await page.mouse.click(at.x, at.y);
  });

  await step('THEN the drawer is removed, and focus, which the click left on no element, returns to the card without a scroll', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
    await expect(card(page, PLANNER)).toBeFocused();
    await expect(card(page, PLANNER)).toHaveAttribute('aria-selected', 'false');
    await settle(page);
    expect(await still(page), 'cards, zoom, canvas scroll, and page scroll as before the click (D5: no reveal)').toEqual(before);
    await shot(page, info, 'dismiss-closed-by-region-background');
    await scanView("drawer closed by a click on a region's background");
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Click on a control outside the drawer', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'control', true);
  const more = changesMore(page);
  const row = page.getByTestId('message').first();
  let mark = 0;

  // A link: the dashboard has none (no a[href] or role="link" in web/src), so there is none to click. The links this
  // page holds are recorded, so the report shows it; CrewCanvas.drawer.test.tsx covers a link.
  const links = await page.locator('a[href], [role="link"]').count();
  info.annotations.push({ type: 'link not in e2e', description: `links on the dashboard page: ${links}; the link kind is covered by CrewCanvas.drawer.test.tsx` });

  await step('WHEN the drawer is open and the user clicks a button outside it: "What appears here" in the change switcher', async () => {
    await openByPointer(page, PLANNER);
    await expect(more).toBeInViewport();
    await expect(more).toHaveAttribute('aria-expanded', 'false');
    await takeClicks(page);
    await more.click();
  });

  await step("THEN the drawer stays open for the same agent and the button's own action runs", async () => {
    await expect(more, 'its own action: the hint opens').toHaveAttribute('aria-expanded', 'true');
    await expect(page.locator('#switcher-hint')).toBeVisible();
    await page.waitForTimeout(300);
    await expectOpenFor(page, PLANNER, 'planner');
    // The click arrived: it was the action, not a click that never reached the document, that kept the drawer.
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
    await expect(more, 'focus is where the click put it: Specwave moved none').toBeFocused();
    await shot(page, info, 'dismiss-open-after-outside-button');
    await scanView('drawer open after an outside button, its hint open');
  });

  await step('WHEN the user clicks a message row in the stream, a control whose own action plays its hand-off again', async () => {
    await expect(row, 'a message row takes focus by its roving tabindex (design D1)').toHaveAttribute('tabindex', /^-?\d+$/);
    await settle(page);
    mark = (await plays(page)).length;
    await takeClicks(page);
    await row.click();
  });

  await step('THEN the drawer stays open for the same agent and the hand-off plays', async () => {
    const [p] = await waitPlays(page, mark, 1);
    expect(p!.inStage, 'the hand-off is drawn in the crew stage').toBe(true);
    await page.waitForTimeout(300);
    await expectOpenFor(page, PLANNER, 'planner');
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
    await expect(row, 'focus is on the message, where the click put it').toBeFocused();
    await shot(page, info, 'dismiss-open-after-message-row');
    await scanView('drawer open after a click on a message row');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

const BILLING = 'add-billing';
const SEARCH = 'add-search';
const changeOption = (page: Page, id: string): Locator => page.locator(`[data-testid="change-option"][data-change="${id}"]`);
const changeList = (page: Page): Locator => page.getByRole('listbox', { name: msg('switcher.list'), exact: true });

/**
 * The first of `keys` whose card is in the window with nothing over its centre (the drawer covers the canvas's right
 * edge). When none is, the first takes focus, so the canvas scrolls it clear of the drawer (Card under the drawer edge).
 */
async function clearCard(page: Page, keys: readonly string[]): Promise<string> {
  for (const key of keys) {
    const c = card(page, key);
    if ((await c.count()) === 1 && (await c.isVisible()) && (await uncovered(c))) return key;
  }
  const key = keys[0]!;
  await card(page, key).evaluate((el) => (el as HTMLElement).focus({ preventScroll: true }));
  await expect.poll(() => uncovered(card(page, key)), { message: `${key}'s card scrolled clear of the drawer`, timeout: 5_000 }).toBe(true);
  return key;
}

test('crew-canvas › Click on a change in the switcher', { tag: dismissTags('@FR-80', '@FR-33') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await page.addInitScript(logClicks);
  const flow = new Flow(baseURL!, serverToken(), sessionFor(info, 'switch'));
  await postCrew(flow);
  // The planner works on add-billing and the reviewer on add-search: each ran an `openspec` command that names its
  // change, so the stage detector put the change on that agent. The orchestrator and the other four have none, so
  // every change shows them (FR-33).
  await flow.bash(PLANNER, 'planner', `openspec instructions apply --change ${BILLING} --json`);
  await flow.bash(REVIEWER, 'reviewer', `openspec instructions apply --change ${SEARCH} --json`);
  await flow.untilChanges({ [PLANNER]: BILLING, [REVIEWER]: SEARCH });
  await open(page, flow.token);
  await expect(changeOption(page, BILLING)).toBeVisible({ timeout: 15_000 });
  await expect(changeOption(page, SEARCH)).toBeVisible();
  // Until the first pick the selection follows activity; picked with no drawer open, the start is fixed.
  await changeOption(page, BILLING).click();
  await expect(changeOption(page, BILLING)).toHaveAttribute('aria-selected', 'true');
  const unassigned = DISMISS.map(([id]) => id).filter((id) => id !== PLANNER && id !== REVIEWER);
  await expect(cards(page), 'the orchestrator, the planner, and the four agents with no change').toHaveCount(2 + unassigned.length, { timeout: 15_000 });
  await expect(card(page, PLANNER)).toBeVisible();
  await expect(card(page, REVIEWER)).toHaveCount(0);
  await crewReady(page);
  let free = '';

  await step(`WHEN the drawer is open for an agent, the orchestrator, and the user clicks another change in the change switcher, ${SEARCH}`, async () => {
    await openByPointer(page, 'main');
    await expectOpenFor(page, 'main', msg('crew.orchestrator'));
    await takeClicks(page);
    await changeOption(page, SEARCH).click();
  });

  await step('THEN the change selection moves and the drawer stays open for the orchestrator, which every change shows', async () => {
    await expect(changeOption(page, SEARCH)).toHaveAttribute('aria-selected', 'true');
    await expect(changeOption(page, BILLING)).toHaveAttribute('aria-selected', 'false');
    await expect(card(page, REVIEWER), "the canvas shows add-search's agent").toBeVisible();
    await expect(card(page, PLANNER), "and no longer add-billing's").toHaveCount(0);
    await page.waitForTimeout(300);
    await expectOpenFor(page, 'main', msg('crew.orchestrator'));
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document: the option, an action, kept the drawer').toEqual([1]);
    await expect(changeList(page), 'focus is on the list, where the click put it').toBeFocused();
    await shot(page, info, 'dismiss-switcher-open-orchestrator');
    await scanView('drawer open for the orchestrator after another change was chosen');
  });

  await step(`WHEN (an agent with no change) the drawer is open for one of the four agents with no change, and the user clicks ${BILLING}`, async () => {
    await crewReady(page);
    free = await clearCard(page, unassigned);
    await card(page, free).click();
    await expect(drawer(page)).toHaveAttribute('data-agent', free);
    await takeClicks(page);
    await changeOption(page, BILLING).click();
  });

  await step('THEN the change selection moves back and the drawer stays open for that agent, which every change shows', async () => {
    await expect(changeOption(page, BILLING)).toHaveAttribute('aria-selected', 'true');
    await expect(card(page, PLANNER)).toBeVisible();
    await expect(card(page, REVIEWER)).toHaveCount(0);
    await page.waitForTimeout(300);
    await expectOpenFor(page, free, DISMISS.find(([id]) => id === free)![1]);
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
    await scanView('drawer open for an agent with no change after another change was chosen');
  });

  await step(`WHEN the drawer is open for the planner, an agent of ${BILLING}, and the user clicks another change, ${SEARCH}, so the chosen agent leaves the canvas`, async () => {
    await crewReady(page);
    await clearCard(page, [PLANNER]);
    await card(page, PLANNER).click();
    await expectOpenFor(page, PLANNER, 'planner');
    await takeClicks(page);
    await changeOption(page, SEARCH).click();
  });

  await step('THEN the change selection moves and the drawer closes as when the chosen agent disappears: focus stays on the switcher, where the click put it', async () => {
    await expect(changeOption(page, SEARCH)).toHaveAttribute('aria-selected', 'true');
    await expect(card(page, PLANNER), 'the planner left the canvas').toHaveCount(0);
    await expect(drawer(page)).toHaveCount(0);
    await expect(page.getByRole('dialog')).toHaveCount(0);
    expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
    await expect(changeList(page)).toBeFocused();
    await shot(page, info, 'dismiss-switcher-agent-left');
    await scanView('drawer closed: its agent left the canvas with its change');
  });

  await step(`WHEN (control) the user clicks ${BILLING} again, so the planner is back on the canvas`, async () => {
    await changeOption(page, BILLING).click();
    await expect(card(page, PLANNER)).toBeVisible();
  });

  await step('THEN the drawer stays closed: the choice went with the agent, as when the chosen agent disappears', async () => {
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toHaveAttribute('aria-selected', 'false');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Click on another card', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'another');

  await step('WHEN the drawer is open for "planner" and the user clicks the card "reviewer"', async () => {
    await openByPointer(page, PLANNER);
    await expect(page.getByRole('dialog', { name: 'planner', exact: true })).toBeVisible();
    await card(page, REVIEWER).click();
  });

  await step('THEN the drawer stays open and shows "reviewer"', async () => {
    await expect(drawer(page)).toHaveAttribute('data-agent', REVIEWER);
    await expect(page.getByRole('dialog', { name: 'reviewer', exact: true })).toBeVisible();
    // Another card chosen while open: the same drawer, no second one.
    await expect(page.getByRole('dialog')).toHaveCount(1);
    await expect(card(page, REVIEWER)).toBeFocused();
    await expect(card(page, REVIEWER)).toHaveAttribute('aria-selected', 'true');
    await expect(card(page, PLANNER)).toHaveAttribute('aria-selected', 'false');
    await page.waitForTimeout(300);
    await expect(drawer(page), 'still open a moment later').toHaveAttribute('data-agent', REVIEWER);
    await shot(page, info, 'dismiss-moved-to-reviewer');
    await scanView('drawer moved to the reviewer');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Pan does not close', { tag: dismissTags('@FR-39', '@scrollbar') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'pan');
  let before: Still | undefined;

  await step('WHEN the drawer is open and the user presses on the canvas background, drags 40 px, and releases', async () => {
    await openByPointer(page, PLANNER);
    before = await still(page);
    const range = await page.getByTestId('crew-viewport').evaluate((el) => el.scrollWidth - el.clientWidth - el.scrollLeft);
    expect(range, 'the open drawer widens the scroll range, so there is room to pan by 40 px').toBeGreaterThan(40);
    const p = await backgroundPoint(page);
    await takeClicks(page);
    await page.mouse.move(p.x, p.y);
    await page.mouse.down();
    await page.mouse.move(p.x - 40, p.y, { steps: 8 });
    await page.mouse.up();
  });

  await step('THEN the canvas pans and the drawer stays open for the same agent', async () => {
    const now = await still(page);
    expect(now.scrollLeft - before!.scrollLeft, 'the canvas scrolled by 40 px').toBeCloseTo(40, 0);
    expect([now.pageX, now.pageY, now.zoom], 'the page did not scroll and the zoom is the same').toEqual([before!.pageX, before!.pageY, before!.zoom]);
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    expect(await takeClicks(page), 'the click that ended the pan never reached the document (swallowed at the canvas)').toEqual([]);
    await shot(page, info, 'dismiss-open-after-pan');
    await scanView('drawer open after a pan');
  });

  if (!info.project.name.endsWith('-scrollbars')) {
    info.annotations.push({ type: 'scrollbar steps', description: 'run in the 1280-light-scrollbars project only (Chromium hides scrollbars by default)' });
  } else {
    const presses: { what: string; x: number; y: number; scrollLeft: number }[] = [];
    await step('WHEN (scrollbar) the canvas has a real 14 px scrollbar and the user presses on its thumb, drags the thumb 100 px, and presses on the track beside it', async () => {
      // A classic scrollbar like Windows' and Linux's: the macOS default is an overlay scrollbar, which is not in e2e. Through the CSSOM (CSP, SEC-08).
      await page.evaluate(() => {
        const sheet = [...document.styleSheets].find((s) => s.href !== null && new URL(s.href).origin === location.origin)!;
        sheet.insertRule('.sw-crew__scroll::-webkit-scrollbar { width: 14px; height: 14px; background: #e2e2e2; }', sheet.cssRules.length);
        sheet.insertRule('.sw-crew__scroll::-webkit-scrollbar-thumb { background: #8a8a8a; }', sheet.cssRules.length);
      });
      await settle(page);
      const geo = (): Promise<{ left: number; top: number; cw: number; ch: number; oh: number; sw: number; sl: number; drawerLeft: number }> =>
        page.getByTestId('crew-viewport').evaluate((el) => {
          const v = el as HTMLElement;
          const r = v.getBoundingClientRect();
          const d = document.querySelector('[data-testid="agent-detail"]')!.getBoundingClientRect();
          return { left: r.left + v.clientLeft, top: r.top + v.clientTop, cw: v.clientWidth, ch: v.clientHeight, oh: v.offsetHeight, sw: v.scrollWidth, sl: v.scrollLeft, drawerLeft: d.left };
        });
      // The drawer lies over the canvas's right edge, so over the right end of its scrollbar too: every press is left of it, on the scroller.
      const press = async (what: string, x: number, y: number, drag = 0): Promise<void> => {
        const g = await geo();
        expect(x, `${what}: left of the drawer`).toBeLessThan(g.drawerLeft - 4);
        const hit = await page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.getAttribute('data-testid') ?? '', { x, y });
        expect(hit, `${what}: the point is on the canvas's own scrollbar`).toBe('crew-viewport');
        await page.mouse.move(x, y);
        await page.mouse.down();
        if (drag !== 0) await page.mouse.move(x + drag, y, { steps: 10 });
        await page.mouse.up();
        await page.waitForTimeout(200);
        presses.push({ what, x, y, scrollLeft: (await geo()).sl });
        await expect(drawer(page), `${what} keeps the drawer`).toHaveAttribute('data-agent', PLANNER);
      };
      let g = await geo();
      expect(g.oh - g.ch, 'the canvas has a horizontal scrollbar at least 10 px tall').toBeGreaterThanOrEqual(10);
      const y = g.top + g.ch + (g.oh - g.ch) / 2;
      const thumb = (v: typeof g): { start: number; width: number } => ({ start: v.left + (v.sl / v.sw) * v.cw, width: (v.cw / v.sw) * v.cw });
      await takeClicks(page);
      const before = g.sl;
      await press('a press on the thumb', thumb(g).start + 20, y);
      expect(presses[0]!.scrollLeft, 'a press on the thumb does not scroll').toBe(before);
      await press('a 100 px drag of the thumb', thumb(g).start + 20, y, 100);
      expect(presses[1]!.scrollLeft - before, 'dragging the thumb scrolled the canvas').toBeGreaterThan(20);
      g = await geo();
      const t = thumb(g);
      expect(t.start - g.left, 'track left of the thumb').toBeGreaterThan(30);
      await press('a press on the track left of the thumb', g.left + (t.start - g.left) / 2, y);
      expect(presses[2]!.scrollLeft, 'a press on the track scrolls the canvas back').toBeLessThan(presses[1]!.scrollLeft);
    });

    await step('THEN the canvas scrolls and the drawer stays open for the same agent: no click from the scrollbar reaches the document', async () => {
      await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
      const clicks = await takeClicks(page);
      await info.attach('scrollbar presses and the clicks that reached the document', { body: JSON.stringify({ presses, clicks }, null, 2), contentType: 'application/json' });
      expect(clicks, 'Chromium sends no click for a press or drag on a scrollbar').toEqual([]);
      await shot(page, info, 'dismiss-open-after-scrollbar');
      await scanView('drawer open after scrollbar presses and a drag');
    });
  }
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Zoom and language controls keep it open', { tag: dismissTags('@FR-39', '@FR-82') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'zoomlang');
  let level = '';

  await step('WHEN the drawer is open and the user clicks Zoom in, then clicks "ID" in the language switcher', async () => {
    await openByPointer(page, PLANNER);
    level = (await page.getByTestId('zoom-level').textContent()) ?? '';
    await takeClicks(page);
    await page.getByTestId('zoom-in').click();
    await expect(page.getByTestId('zoom-level')).not.toHaveText(level);
    await expect(drawer(page), 'open after Zoom in').toHaveAttribute('data-agent', PLANNER);
    await page.locator('.sw-lang__opt[lang="id"]').click();
  });

  await step('THEN the drawer stays open for the same agent, with its labels in Bahasa Indonesia', async () => {
    await expect(page.locator('html')).toHaveAttribute('lang', 'id');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expect(drawer(page).locator('.sw-detail__eyebrow')).toHaveText(idMsg('detail.title'));
    await expect(closeButton(page, idMsg('detail.close'))).toBeVisible();
    await expect(drawer(page).getByText(idMsg('detail.role'), { exact: true })).toBeVisible();
    expect((await takeClicks(page)).map((c) => c.detail), 'both pointer clicks reached the document').toEqual([1, 1]);
    await shot(page, info, 'dismiss-open-after-zoom-and-language');
    await scanView('drawer open after Zoom in and the switch to Bahasa Indonesia');
  });

  await step('WHEN (D1) the user switches the theme with the header toggle', async () => {
    const before = await themeOf(page);
    await page.locator('.sw-theme').click();
    await expect.poll(() => themeOf(page)).not.toBe(before);
  });

  await step('THEN the drawer stays open for the same agent', async () => {
    await page.waitForTimeout(200);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail), 'the pointer click reached the document').toEqual([1]);
    await scanView('drawer open after the theme switch');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Selecting text does not close', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'select');
  let text = '';

  await step('WHEN the drawer is open and the user drags across a message in the message stream to select its text', async () => {
    await openByPointer(page, PLANNER);
    const body = page.getByTestId('message-body').first();
    await body.scrollIntoViewIfNeeded();
    await expect(drawer(page)).toHaveCount(1);
    text = (await body.textContent()) ?? '';
    // From the first character to the last, inside the one element, so the press and the release make a click.
    const r = await body.evaluate((el) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      const b = range.getBoundingClientRect();
      return { left: b.left, right: b.right, mid: b.top + b.height / 2 };
    });
    await takeClicks(page);
    await page.mouse.move(r.left + 1, r.mid);
    await page.mouse.down();
    await page.mouse.move(r.right - 1, r.mid, { steps: 12 });
    await page.mouse.up();
  });

  await step('THEN the text is selected and the drawer stays open', async () => {
    const selected = await page.evaluate(() => window.getSelection()?.toString() ?? '');
    expect(selected.length, `selected: "${selected}"`).toBeGreaterThan(10);
    expect(text, 'the selection is the message text').toContain(selected.trim());
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    const clicks = await takeClicks(page);
    expect(clicks.map((c) => c.detail), 'the drag ended in a pointer click that reached the document').toEqual([1]);
    await shot(page, info, 'dismiss-open-after-selection');
    await scanView('drawer open after a text selection');
  });

  // The message row is an action too (its tabindex, design D1), so the click that ended the drag above would keep the
  // drawer even without the selection. Text that no action holds shows the selection alone keeping it.
  const line = command(page).getByTestId('command-empty');

  await step("WHEN (design D2, text on no control) the user drags across the command panel's empty-state line to select its text", async () => {
    await line.scrollIntoViewIfNeeded();
    expect(await actionAbove(line), 'no action holds the line: an empty area (design D1)').toBeNull();
    text = (await line.textContent()) ?? '';
    // From the first character to the last, inside the one element, so the press and the release make a click on it.
    const r = await line.evaluate((el) => {
      const range = document.createRange();
      range.selectNodeContents(el);
      const rects = [...range.getClientRects()].filter((b) => b.width > 0);
      const a = rects[0]!;
      const b = rects[rects.length - 1]!;
      return { x1: a.left + 1, y1: a.top + a.height / 2, x2: b.right - 1, y2: b.top + b.height / 2 };
    });
    await takeClicks(page);
    await page.mouse.move(r.x1, r.y1);
    await page.mouse.down();
    await page.mouse.move(r.x2, r.y2, { steps: 12 });
    await page.mouse.up();
  });

  await step('THEN the text is selected and the drawer stays open: only the selection kept it', async () => {
    const selected = await page.evaluate(() => window.getSelection()?.toString() ?? '');
    expect(selected.length, `selected: "${selected}"`).toBeGreaterThan(10);
    expect(text, 'the selection is the line').toContain(selected.trim());
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    const clicks = await takeClicks(page);
    expect(clicks.map((c) => c.target), 'the drag ended in a pointer click on the line that reached the document').toEqual(['p.sw-command__empty']);
    expect(clicks.map((c) => c.detail)).toEqual([1]);
    await shot(page, info, 'dismiss-open-after-selection-on-no-control');
    await scanView('drawer open after a text selection on no control');
  });

  await step('WHEN (control) the user then clicks the message stream heading, which collapses the selection when pressed', async () => {
    await page.locator('#stream-title').click();
  });

  await step('THEN the drawer closes: it was the selection that kept it open', async () => {
    await expect(drawer(page)).toHaveCount(0);
    expect(await page.evaluate(() => window.getSelection()?.isCollapsed ?? true)).toBe(true);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Unsent note kept', { tag: dismissTags('@FR-67', '@FR-6A') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  const flow = await dismissPage(page, info, baseURL!, 'draft');

  await step('WHEN the drawer\'s note box holds "check the tests" and the user clicks the canvas background', async () => {
    await openByPointer(page, PLANNER);
    await expect(noteBox(page), 'steering is on (crew-wires-drawer.setup.ts), so the note box takes text').toBeEnabled();
    await noteBox(page).fill(NOTE);
    await takeClicks(page);
    const p = await backgroundPoint(page);
    await page.mouse.click(p.x, p.y);
  });

  await step('THEN the drawer stays open and the note box still holds "check the tests"', async () => {
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expect(noteBox(page)).toHaveValue(NOTE);
    expect((await takeClicks(page)).map((c) => c.detail), 'the pointer click reached the document').toEqual([1]);
    await shot(page, info, 'dismiss-open-with-draft');
    await scanView('drawer kept open by an unsent note');
  });

  await step('WHEN (control) the user empties the note box and clicks the canvas background again', async () => {
    await noteBox(page).fill('');
    const p = await backgroundPoint(page);
    await page.mouse.click(p.x, p.y);
  });

  await step('THEN the drawer closes: the unsent text was what kept it open', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
  });

  await step('WHEN (the Resend box) the planner is paused, a note to it expires when it stops, and the user chooses "Resend to orchestrator", clicks the canvas background, then Cancel', async () => {
    await openByPointer(page, PLANNER);
    const pause = drawer(page).getByTestId('steer-pause');
    await pause.click();
    await expect(pause).toHaveText(msg('steer.resume'));
    await noteBox(page).fill(NOTE);
    await drawer(page).getByTestId('steer-form').getByTestId('steer-send').click();
    const row = drawer(page).getByTestId('steer-note').first();
    await expect(row).toHaveAttribute('data-status', 'queued');
    await flow.stop(PLANNER, 'planner', 'Stopped while paused.');
    await expect(row).toHaveAttribute('data-status', 'expired', { timeout: 15_000 });
    await row.getByTestId('steer-resend').click();
    const form = drawer(page).getByTestId('steer-resend-form');
    await expect(form.getByTestId('steer-text')).toHaveValue(NOTE);
    await takeClicks(page);
    const p = await backgroundPoint(page);
    await page.mouse.click(p.x, p.y);
    await page.waitForTimeout(300);
    await expect(drawer(page), 'the Resend box holds the text: a click outside keeps the drawer').toHaveAttribute('data-agent', PLANNER);
    await expect(form.getByTestId('steer-text')).toHaveValue(NOTE);
    // Cancel closes the Resend box during its own click (Preact re-renders between listeners), so the button is gone
    // from the page when the click reaches the document.
    await form.getByTestId('steer-cancel').click();
  });

  await step('THEN the drawer stays open through both clicks; Cancel, which removed itself, counted as a click inside it', async () => {
    await expect(drawer(page).getByTestId('steer-resend-form')).toHaveCount(0);
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    const clicks = await takeClicks(page);
    expect(clicks.map((c) => c.detail), 'both pointer clicks reached the document').toEqual([1, 1]);
    await expect(drawer(page).getByTestId('steer-note').first().getByTestId('steer-resend'), 'Cancel hands focus back to Resend').toBeFocused();
    await shot(page, info, 'dismiss-open-after-resend-cancel');
    await scanView('drawer open after the Resend box was cancelled');
  });

  await step("WHEN (dark theme, the drawer's steering states) the system prefers dark while the drawer shows the planner's expired note", async () => {
    await preferScheme(page, 'dark');
  });

  await step('THEN the drawer passes the axe scan in the dark theme too; then the system prefers light again', async () => {
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expect(drawer(page).getByTestId('steer-note').first()).toHaveAttribute('data-status', 'expired');
    await shot(page, info, 'dismiss-open-after-resend-cancel-dark');
    await scanView('drawer open after the Resend box was cancelled, dark theme');
    await preferScheme(page, 'light');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Keyboard activation outside', { tag: dismissTags('@NFR-09') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'keyout');
  const more = changesMore(page);

  await step('WHEN the drawer is open, focus is on a button outside it, and the user presses Enter', async () => {
    await openByPointer(page, PLANNER);
    await more.focus();
    await expect(more).toBeFocused();
    await expect(more).toHaveAttribute('aria-expanded', 'false');
    await takeClicks(page);
    await page.keyboard.press('Enter');
  });

  await step('THEN the drawer stays open', async () => {
    await expect(more, "the button's own action ran").toHaveAttribute('aria-expanded', 'true');
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail), 'a keyboard click (detail 0) reached the document').toEqual([0]);
    await expect(more).toBeFocused();
    await shot(page, info, 'dismiss-open-after-keyboard-outside');
    await scanView('drawer open after Enter on an outside button');
  });

  await step('WHEN the user presses Space on the same button', async () => {
    await page.keyboard.press('Space');
  });

  await step('THEN the drawer stays open', async () => {
    await expect(more).toHaveAttribute('aria-expanded', 'false');
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail), 'a keyboard click (detail 0) reached the document').toEqual([0]);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Narrow sheet unchanged', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  // 400 by 800 px before the page loads, so the window is narrow from the first paint as in the removed 400-light
  // and 400-dark projects; set back to the project's 1280 by 800 in the last step.
  expect(page.viewportSize(), "the project's window").toEqual(WIDE);
  await page.setViewportSize(NARROW);
  await dismissPage(page, info, baseURL!, 'sheet');

  await step('WHEN the window is 400 px wide and the sheet is open', async () => {
    expect(page.viewportSize()?.width).toBe(400);
    await openByPointer(page, PLANNER, 'sheet');
    const d = await boxOf(drawer(page));
    expect([d.left, d.top, d.width, d.height], 'the sheet fills the window').toEqual([0, 0, 400, 800]);
    await shot(page, info, 'dismiss-sheet-open');
    await scanView('sheet open at 400 px');
  });

  await step('THEN a click on the page behind it does not close the sheet, which is still closed by its close button and Escape', async () => {
    // A real click: the sheet covers the window, so a point where the page lies hits the sheet (its role and model rows).
    const at = await drawer(page).locator('.sw-detail__list').evaluate((el) => {
      const r = el.getBoundingClientRect();
      return { x: r.left + 4, y: r.top + 4 };
    });
    const hit = await page.evaluate(({ x, y }) => document.elementFromPoint(x, y)?.closest('[data-testid="agent-detail"]') !== null, at);
    expect(hit, 'the point is on the sheet').toBe(true);
    await takeClicks(page);
    await page.mouse.click(at.x, at.y);
    // The page behind is inert, so only a script reaches it: a pointer-like click (detail 1) on the crew heading.
    await page.locator('#crew-title').dispatchEvent('click', { detail: 1 });
    await page.waitForTimeout(300);
    await expect(drawer(page)).toHaveAttribute('data-mode', 'sheet');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail), 'both clicks reached the document').toEqual([1, 1]);
    // Its close button, then Escape.
    const box = await boxOf(closeButton(page));
    expect([box.width, box.height].every((v) => v >= 44), `close button ${box.width}x${box.height} at 400 px`).toBe(true);
    await closeButton(page).click();
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await openByPointer(page, PLANNER, 'sheet');
    await page.keyboard.press('Escape');
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await scanView('sheet closed by Escape');
  });

  await step('WHEN (dark theme, the sheet as the removed 400-dark project showed it) the sheet is open again and the system prefers dark', async () => {
    await openByPointer(page, PLANNER, 'sheet');
    await preferScheme(page, 'dark');
  });

  await step("THEN the sheet passes the axe scan in the dark theme; then the system prefers light again, Escape closes the sheet, and the window is back to the project's 1280 px", async () => {
    await expect(drawer(page)).toHaveAttribute('data-mode', 'sheet');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    const d = await boxOf(drawer(page));
    expect([d.left, d.top, d.width, d.height], 'the sheet fills the window').toEqual([0, 0, 400, 800]);
    await shot(page, info, 'dismiss-sheet-open-dark');
    await scanView('sheet open at 400 px, dark theme');
    await preferScheme(page, 'light');
    await page.keyboard.press('Escape');
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await page.setViewportSize(WIDE);
    expect(page.viewportSize()).toEqual(WIDE);
    expect(await page.evaluate(() => matchMedia('(max-width: 560px)').matches), 'above the sheet breakpoint again').toBe(false);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Closing is instant', { tag: dismissTags('@NFR-09', '@motion') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'instant');
  const reduced = info.project.name.includes('reduced-motion');

  await step(`WHEN reduced motion is ${reduced ? '' : 'not '}preferred and the user clicks outside the drawer`, async () => {
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches), 'the motion preference of this project').toBe(reduced);
    await openByPointer(page, PLANNER);
    // On the first frame after the click: is the drawer still in the page, and is anything of it animating?
    await page.evaluate(() => {
      const w = window as unknown as { __closed: { present: boolean; animations: number } | null };
      w.__closed = null;
      addEventListener(
        'click',
        () =>
          requestAnimationFrame(() => {
            w.__closed = {
              present: document.querySelector('[data-testid="agent-detail"]') !== null,
              animations: document.getAnimations().filter((a) => {
                const t = (a.effect as KeyframeEffect | null)?.target;
                return t instanceof Element && t.closest('.sw-detail') !== null;
              }).length,
            };
          }),
        { once: true },
      );
    });
    const p = await backgroundPoint(page);
    await page.mouse.click(p.x, p.y);
  });

  await step('THEN the drawer is removed at once, with no closing transition', async () => {
    await page.waitForFunction(() => (window as unknown as { __closed: unknown }).__closed !== null);
    expect(await page.evaluate(() => (window as unknown as { __closed: unknown }).__closed), 'the first frame after the click').toEqual({ present: false, animations: 0 });
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await scanView('drawer closed at once');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Replay, demo, and export', { tag: dismissTags('@FR-72', '@FR-73') }, async ({ page, step, scanView }, info) => {
  const w = watch(page);
  await page.addInitScript(logClicks);
  info.annotations.push({
    type: 'not in e2e',
    description: 'the exported page: opened from file:// with add-html-export fixtures; it renders the same CrewCanvasView, covered by CrewCanvas.drawer.test.tsx',
  });
  // Read-only servers of the bundled demo session, each on a free port (never 4777), with an empty PATH and HOME,
  // from a scratch project directory; both are stopped below.
  const dir = info.outputPath('read-only-servers');
  const machine = machineAt(dir, false, 'not sandboxed: started only to open the drawer');
  for (const d of [machine.bin, machine.home, join(dir, 'project')]) mkdirSync(d, { recursive: true });
  const servers: DemoServer[] = [];
  try {
    servers.push(await startDemo(['demo', '--port', '0', '--open=false'], join(dir, 'project'), machine));
    servers.push(await startDemo(['replay', join(SESSIONS, 'demo.events.jsonl'), '--port', '0', '--open=false'], join(dir, 'project'), machine));
    for (const s of servers) {
      expect(s.port, `${s.command} is on a free port`).not.toBe(4777);
      let key = '';

      await step(`WHEN the drawer is open on \`${s.command.replace(/ --port 0 --open=false$/, '')}\` and the user clicks the canvas background`, async () => {
        const res = await page.goto(`${s.base}/#token=${s.token}&replay=${s.speed}`);
        expect(res?.status(), 'GET / status').toBe(200);
        await expect(page.getByTestId('replay-controls'), 'the recording loaded').toBeVisible({ timeout: 20_000 });
        // Every event at once: the scrubber's End key.
        await page.getByTestId('replay-scrubber').focus();
        await page.keyboard.press('End');
        await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended', { timeout: 10_000 });
        await settle(page);
        await showCrew(page);
        const boxes = await page.locator('[data-testid="agent-card"]:not([data-key="main"])').evaluateAll((els) => els.map((e) => ({ key: (e as HTMLElement).dataset.key ?? '', left: e.getBoundingClientRect().left })));
        expect(boxes.length, 'the demo has a crew of sub-agents').toBeGreaterThan(1);
        key = boxes.sort((a, b) => a.left - b.left)[0]!.key;
        await card(page, key).scrollIntoViewIfNeeded();
        await openByPointer(page, key);
        await scanView(`${s.command.split(' ')[1]}: drawer open`);
        await takeClicks(page);
        const p = await backgroundPoint(page);
        await page.mouse.click(p.x, p.y);
      });

      await step('THEN the drawer closes in the same way', async () => {
        await expect(drawer(page)).toHaveCount(0);
        await expect(card(page, key)).toBeFocused();
        expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
        await shot(page, info, `dismiss-${s.command.split(' ')[1]}-closed`);
        await scanView(`${s.command.split(' ')[1]}: drawer closed by a click on the canvas background`);
      });
    }
  } finally {
    for (const s of servers) {
      const code = await s.stop();
      info.annotations.push({ type: 'read-only server stopped', description: `${s.command.split(' ').slice(0, 2).join(' ')} (pid ${s.child.pid}): exit ${code}` });
    }
  }
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

// ------------------------------------------- Detail drawer close button is an icon

test('crew-canvas › Name in both languages', { tag: dismissTags('@FR-82', '@FR-85') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'names');

  await step('WHEN the drawer is open in English, then the language is switched to Bahasa Indonesia', async () => {
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await openByPointer(page, PLANNER);
    await expect(closeButton(page, msg('detail.close'))).toBeVisible();
    await expect(closeButton(page, msg('detail.close'))).toHaveAccessibleName(msg('detail.close'));
    await scanView('drawer in English');
    await page.locator('.sw-lang__opt[lang="id"]').click();
  });

  await step('THEN a button named "Close agent details" is exposed, then a button named "Tutup detail agen"', async () => {
    await expect(page.locator('html')).toHaveAttribute('lang', 'id');
    await expect(closeButton(page, idMsg('detail.close'))).toBeVisible();
    await expect(closeButton(page, idMsg('detail.close'))).toHaveAccessibleName(idMsg('detail.close'));
    await expect(closeButton(page, msg('detail.close'))).toHaveCount(0);
    await shot(page, info, 'dismiss-close-button-id');
    await scanView('drawer in Bahasa Indonesia');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Icon only', { tag: dismissTags('@FR-85') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'icon');

  await step('WHEN the drawer is open', async () => {
    await openByPointer(page, PLANNER);
  });

  await step('THEN the close button shows an "X" icon and no visible text, and the icon is hidden from assistive technology', async () => {
    const close = closeButton(page);
    await expect(close).toBeVisible();
    const facts = await close.evaluate((b) => ({
      text: (b.textContent ?? '').trim(),
      shown: (b as HTMLElement).innerText.trim(),
      title: b.getAttribute('title'),
      children: [...b.children].map((c) => c.tagName.toLowerCase()),
      svgs: [...b.querySelectorAll('svg')].map((s) => {
        const r = s.getBoundingClientRect();
        return { hidden: s.getAttribute('aria-hidden'), focusable: s.getAttribute('focusable'), d: [...s.querySelectorAll('path')].map((p) => p.getAttribute('d')), w: r.width, h: r.height };
      }),
    }));
    await info.attach('close button', { body: JSON.stringify(facts, null, 2), contentType: 'application/json' });
    expect(facts.text, 'no text in the button').toBe('');
    expect(facts.shown, 'no visible text').toBe('');
    expect(facts.title, 'no tooltip').toBeNull();
    expect(facts.children, 'the icon is its only child').toEqual(['svg']);
    expect(facts.svgs, 'one 16 px X, hidden from assistive technology').toEqual([{ hidden: 'true', focusable: 'false', d: ['M6 6l12 12M18 6L6 18'], w: 16, h: 16 }]);
    // The accessibility tree holds the button and its name only: no image or text inside it.
    expect(await close.ariaSnapshot()).toBe(`- button "${msg('detail.close')}"`);
    await shot(page, info, 'dismiss-icon-only');
    await scanView('drawer with the icon close button');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Top-right placement', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'corner');

  await step('WHEN the drawer is open at a 1280 px wide window and its content is scrolled to the top', async () => {
    expect(page.viewportSize()?.width).toBe(1280);
    await openByPointer(page, PLANNER);
    expect(await drawer(page).evaluate((d) => d.scrollTop), 'the drawer content is at its top').toBe(0);
  });

  await step('THEN the close button is on the same row as "Agent details", at the drawer\'s right edge, above the agent\'s name', async () => {
    const g = await drawer(page).evaluate((d) => {
      const box = (el: Element) => {
        const r = el.getBoundingClientRect();
        return { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
      };
      const cs = getComputedStyle(d);
      const dr = d.getBoundingClientRect();
      const btn = d.querySelector('.sw-detail__close')!;
      const eyebrow = d.querySelector('.sw-detail__eyebrow')!;
      return {
        contentRight: dr.left + d.clientLeft + d.clientWidth - parseFloat(cs.paddingRight),
        contentTop: dr.top + d.clientTop + parseFloat(cs.paddingTop),
        sameRow: btn.parentElement === eyebrow.parentElement && btn.parentElement?.classList.contains('sw-detail__top') === true,
        btn: box(btn),
        eyebrow: box(eyebrow),
        eyebrowText: eyebrow.textContent,
        name: box(d.querySelector('h3')!),
      };
    });
    await info.attach('placement', { body: JSON.stringify(g, null, 2), contentType: 'application/json' });
    expect(g.eyebrowText).toBe(msg('detail.title'));
    expect(g.sameRow, 'the button and the label share the top row').toBe(true);
    const mid = (b: { top: number; bottom: number }): number => (b.top + b.bottom) / 2;
    expect(Math.abs(mid(g.btn) - mid(g.eyebrow)), 'on one line with "Agent details"').toBeLessThanOrEqual(1.5);
    expect(g.btn.left, 'to the right of the label').toBeGreaterThan(g.eyebrow.right);
    expect(Math.abs(g.btn.right - g.contentRight), "at the drawer's right edge (inside its padding)").toBeLessThanOrEqual(1);
    expect(Math.abs(g.btn.top - g.contentTop), 'in the top row of the drawer').toBeLessThanOrEqual(1);
    expect(g.btn.bottom, "above the agent's name").toBeLessThanOrEqual(g.name.top);
    await shot(page, info, 'dismiss-top-right');
    await scanView('drawer: close button in the top-right corner');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Target size', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'target');

  await step('WHEN the drawer is open at 1280 px', async () => {
    expect(page.viewportSize()?.width).toBe(1280);
    await openByPointer(page, PLANNER);
  });

  await step('THEN the close button is at least 32 by 32 px', async () => {
    const b = await boxOf(closeButton(page));
    await info.attach('close button at 1280', { body: JSON.stringify(b, null, 2), contentType: 'application/json' });
    expect(b.width, 'width at 1280').toBeGreaterThanOrEqual(32);
    expect(b.height, 'height at 1280').toBeGreaterThanOrEqual(32);
    await scanView('drawer at 1280: 32 px close target');
  });

  await step('WHEN the window narrows to 400 px, so the drawer is the sheet', async () => {
    await page.setViewportSize(NARROW);
    await expect(drawer(page)).toHaveAttribute('data-mode', 'sheet');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await settle(page);
  });

  await step('THEN the close button is at least 44 by 44 px', async () => {
    const b = await boxOf(closeButton(page));
    await info.attach('close button at 400', { body: JSON.stringify(b, null, 2), contentType: 'application/json' });
    expect(b.width, 'width at 400').toBeGreaterThanOrEqual(44);
    expect(b.height, 'height at 400').toBeGreaterThanOrEqual(44);
    await shot(page, info, 'dismiss-sheet-target');
    await scanView('sheet at 400: 44 px close target');
  });

  await step("WHEN (restore) the window widens back to the project's 1280 px", async () => {
    await page.setViewportSize(WIDE);
  });

  await step('THEN the sheet is the wide drawer again, for the same agent', async () => {
    expect(page.viewportSize()).toEqual(WIDE);
    await expect(drawer(page)).toHaveAttribute('data-mode', 'drawer');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expect(page.getByRole('dialog')).toHaveCount(1);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Keyboard', { tag: dismissTags('@NFR-09') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'kbd');
  /** The close button's focus indicator in each theme: a visual state of the drawer that the theme can change. */
  const rings: Record<string, { visible: boolean; outline: string; width: string; color: string }> = {};
  const ringOf = () =>
    closeButton(page).evaluate((b) => {
      const cs = getComputedStyle(b);
      return { visible: b.matches(':focus-visible'), outline: cs.outlineStyle, width: cs.outlineWidth, color: cs.outlineColor };
    });

  await step('WHEN focus is inside the drawer and the user tabs to the close button and presses Enter', async () => {
    expect(await tabIntoTree(page)).toBe('main');
    await arrowTo(page, PLANNER);
    await page.keyboard.press('Enter');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expectFocusInDrawer(page, 'focus is inside the drawer');
    await settle(page);
    await page.keyboard.press('Tab');
    await expect(closeButton(page)).toBeFocused();
    rings['light'] = await ringOf();
    await shot(page, info, 'dismiss-close-button-focused');
    await scanView('close button focused from the keyboard');
    // The same focus indicator in the dark theme (the removed 1280-dark project): the system prefers dark, then light.
    await preferScheme(page, 'dark');
    await expect(closeButton(page), 'the theme change leaves focus on the button').toBeFocused();
    rings['dark'] = await ringOf();
    await shot(page, info, 'dismiss-close-button-focused-dark');
    await scanView('close button focused from the keyboard, dark theme');
    await preferScheme(page, 'light');
    await expect(closeButton(page)).toBeFocused();
    await page.keyboard.press('Enter');
  });

  await step('THEN the button shows a visible focus indicator, the drawer is removed, and focus is on the card that opened it', async () => {
    await info.attach('focus indicator', { body: JSON.stringify(rings, null, 2), contentType: 'application/json' });
    expect(Object.keys(rings), 'the indicator was read in light and in dark').toEqual(['light', 'dark']);
    for (const [theme, ring] of Object.entries(rings)) {
      expect(ring.visible, `${theme}: the button matched :focus-visible`).toBe(true);
      expect(ring.outline, `${theme}: a focus outline is drawn`).not.toBe('none');
      expect(parseFloat(ring.width), `${theme}: the outline is at least 2 px`).toBeGreaterThanOrEqual(2);
    }
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Axe scan with the icon button', { tag: dismissTags('@NFR-09', '@FR-81') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'axe');
  /**
   * The four ways tokens.css applies a theme: from the system preference with no theme saved (its media block; set
   * with page.emulateMedia), and saved with the header toggle (data-theme), each over the other system preference.
   * The removed 1280-dark project scanned the two over a dark system; the 1280-light project the two over a light one.
   */
  const PATHS = [
    { key: 'light from the system', theme: 'light', prefersDark: false, saved: null },
    { key: 'dark from the system', theme: 'dark', prefersDark: true, saved: null },
    { key: 'light saved over a dark system', theme: 'light', prefersDark: true, saved: 'light' },
    { key: 'dark saved over a light system', theme: 'dark', prefersDark: false, saved: 'dark' },
  ] as const;
  type Path = (typeof PATHS)[number];
  const found: Record<string, AxeSummary[]> = {};
  const contrast: Record<string, Awaited<ReturnType<typeof iconContrast>>> = {};
  const toggle = page.locator('.sw-theme');

  /** The page shows path `p` with the drawer still open; then an axe scan, the X's contrast, and a screenshot. */
  const scanPath = async (p: Path): Promise<void> => {
    await expect
      .poll(() => schemeOf(page), { message: `${p.key}: the theme on screen, the system preference, and the saved theme` })
      .toEqual({ theme: p.theme, prefersDark: p.prefersDark, saved: p.saved });
    await expect(toggle, `${p.key}: the header toggle shows the theme`).toHaveAttribute('data-theme-state', p.theme);
    await expect(drawer(page), `${p.key}: the drawer is still open`).toHaveAttribute('data-agent', PLANNER);
    await settle(page);
    found[p.key] = await scanView(`drawer open, ${p.key}`);
    contrast[p.key] = await iconContrast(page);
    await shot(page, info, `dismiss-axe-${p.key.replace(/[^a-z]+/g, '-')}`);
  };
  /** A click on the header toggle, which shows `from` before it (an action: the drawer stays open, design D1). */
  const flip = async (from: 'light' | 'dark'): Promise<void> => {
    await expect(toggle, `the toggle shows ${from} before the click`).toHaveAttribute('data-theme-state', from);
    await toggle.click();
  };

  await step('WHEN an axe scan runs with the drawer open, in light and dark themes', async () => {
    await openByPointer(page, PLANNER);
    // The project prefers light from the first paint, and no theme is saved.
    await scanPath(PATHS[0]);
    // The system preference turns dark; the toggle follows it while no theme is saved.
    await page.emulateMedia({ colorScheme: 'dark' });
    await scanPath(PATHS[1]);
    // The toggle saves light over the dark system preference.
    await flip('dark');
    await scanPath(PATHS[2]);
    // The system preference turns light again, and the toggle saves dark over it.
    await page.emulateMedia({ colorScheme: 'light' });
    await flip('light');
    await scanPath(PATHS[3]);
    // Back to light: the toggle saves light.
    await flip('dark');
    await expect.poll(() => schemeOf(page), { message: 'light again' }).toEqual({ theme: 'light', prefersDark: false, saved: 'light' });
    await expect(drawer(page), 'four toggle clicks and two system changes kept the drawer open').toHaveAttribute('data-agent', PLANNER);
  });

  await step("THEN it reports no serious or critical issues, and the close button's icon meets 3:1 non-text contrast", async () => {
    expect(Object.keys(found), 'every theme path scanned').toEqual(PATHS.map((p) => p.key));
    for (const [key, all] of Object.entries(found)) {
      expect(all.filter((v) => v.impact === 'serious' || v.impact === 'critical'), `${key}: serious or critical`).toEqual([]);
    }
    await info.attach('icon contrast', { body: JSON.stringify(contrast, null, 2), contentType: 'application/json' });
    expect(Object.keys(contrast), 'the X measured on every theme path').toEqual(PATHS.map((p) => p.key));
    for (const [key, c] of Object.entries(contrast)) expect(c.ratio, `${key}: the X (${c.stroke}) on ${c.background} (${c.from})`).toBeGreaterThanOrEqual(3);
    // The theme reached the drawer: the X sits on a different background in every dark path than in every light one.
    for (const d of PATHS.filter((p) => p.theme === 'dark')) {
      for (const l of PATHS.filter((p) => p.theme === 'light')) {
        expect(contrast[d.key]!.background, `the X's background, ${d.key} against ${l.key}`).not.toBe(contrast[l.key]!.background);
      }
    }
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

// ------------------------------------------------------------ Agent detail panel

test('crew-canvas › The open card chosen again', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'again');
  let before: Still | undefined;

  await step('WHEN the wide drawer is open for a card and the user clicks that card once more', async () => {
    await takeClicks(page);
    await openByPointer(page, PLANNER);
    // The click that opened it reached the document before the listener existed, and did not close it.
    await page.waitForTimeout(300);
    await expect(drawer(page), 'the opening click did not close it').toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail), 'the opening click reached the document').toEqual([1]);
    before = await still(page);
    await card(page, PLANNER).click();
  });

  await step('THEN the drawer is removed, focus is on that card, and the zoom level and scroll position are unchanged', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await expect(card(page, PLANNER)).toHaveAttribute('aria-selected', 'false');
    expect((await takeClicks(page)).map((c) => c.detail), 'a single click (detail 1)').toEqual([1]);
    await settle(page);
    expect(await still(page), 'cards, zoom, canvas scroll, and page scroll as before').toEqual(before);
    await shot(page, info, 'dismiss-closed-by-open-card');
    await scanView('drawer closed by clicking its card again');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › The open card chosen again by keyboard', { tag: dismissTags('@NFR-09') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'againkbd');

  await step('WHEN the drawer is open for a card, focus is on that card, and the user presses Enter or Space', async () => {
    await openByPointer(page, PLANNER);
    await expect(card(page, PLANNER)).toBeFocused();
    await page.keyboard.press('Enter');
  });

  await step('THEN the drawer stays open for it and focus moves into the drawer', async () => {
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expectFocusInDrawer(page, 'focus is inside the drawer after Enter');
    await shot(page, info, 'dismiss-open-card-enter');
    await scanView('open card chosen again with Enter');
    // Back to the card without closing (the tree is the tab stop before the drawer), then Space.
    await page.keyboard.press('Shift+Tab');
    await expect(card(page, PLANNER)).toBeFocused();
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await page.keyboard.press('Space');
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expectFocusInDrawer(page, 'focus is inside the drawer after Space');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Double click on a card', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'dbl');

  await step('WHEN the drawer is closed and the user double-clicks a card', async () => {
    await expect(drawer(page)).toHaveCount(0);
    await takeClicks(page);
    await card(page, PLANNER).dblclick();
  });

  await step('THEN the drawer opens for that card and stays open', async () => {
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await page.waitForTimeout(400);
    await expect(drawer(page), 'still open after the second click').toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail), 'two clicks, detail 1 then 2').toEqual([1, 2]);
    await expect(card(page, PLANNER)).toBeFocused();
    await shot(page, info, 'dismiss-open-after-double-click');
    await scanView('drawer open after a double click');
  });

  await step('WHEN (D9) the user double-clicks the card whose drawer is open', async () => {
    await settle(page);
    await card(page, PLANNER).dblclick();
  });

  await step('THEN it ends open: the first click closes it and the second opens it again', async () => {
    await page.waitForTimeout(400);
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail)).toEqual([1, 2]);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

// ------------------------------------------- Detail drawer never hides the focused card

test('crew-canvas › Opening does not scroll the page', { tag: dismissTags('@NFR-09', '@motion') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'jump');
  const reduced = info.project.name.includes('reduced-motion');
  const motion = reduced ? 'reduced' : 'allowed';
  const runs: Record<string, Jump> = {};
  /** How far the frame's bottom sits below the window when the canvas is only partly in view (design D11). */
  const CUT = 100;

  /** The frame is whole in the window below the sticky header: the canvas is fully in view. */
  const expectCanvasInView = async (): Promise<void> => {
    const g = await page.evaluate(() => {
      const f = document.querySelector('.sw-crew__frame')!.getBoundingClientRect();
      return { top: f.top, bottom: f.bottom, header: document.querySelector('.sw-top')!.getBoundingClientRect().bottom, height: window.innerHeight, sy: window.scrollY };
    });
    expect(g.top, 'the canvas starts below the header').toBeGreaterThanOrEqual(g.header);
    expect(g.bottom, 'the canvas ends in the window').toBeLessThanOrEqual(g.height);
    expect(g.sy, 'the page is scrolled').toBeGreaterThan(0);
  };

  /**
   * Scrolls the page so the canvas is only partly in view, the frame's bottom CUT px below the window. The card
   * already has focus, and nothing focuses after the scroll: a focus() without preventScroll scrolls by itself.
   */
  const showCanvasPartly = (): Promise<void> =>
    page.evaluate((cut) => {
      const f = document.querySelector('.sw-crew__frame')!.getBoundingClientRect();
      window.scrollBy({ left: 0, top: Math.round(f.bottom - (window.innerHeight + cut)), behavior: 'instant' });
    }, CUT);

  /**
   * The frame's top and the card `key` are in the window below the sticky header, the frame's bottom is CUT px below
   * the window, and the page can still scroll down that far, so a scroll to show the drawer would be seen.
   */
  const expectCanvasPartlyInView = async (key: string): Promise<void> => {
    const g = await page.evaluate((key) => {
      const f = document.querySelector('.sw-crew__frame')!.getBoundingClientRect();
      const c = document.querySelector(`[data-testid="agent-card"][data-key="${key}"]`)!.getBoundingClientRect();
      const root = document.scrollingElement ?? document.documentElement;
      return {
        top: f.top,
        bottom: f.bottom,
        cardTop: c.top,
        cardBottom: c.bottom,
        header: document.querySelector('.sw-top')!.getBoundingClientRect().bottom,
        height: window.innerHeight,
        sy: window.scrollY,
        room: root.scrollHeight - window.innerHeight - window.scrollY,
      };
    }, key);
    expect(g.top, 'the canvas starts below the header').toBeGreaterThanOrEqual(g.header);
    expect(Math.abs(g.bottom - g.height - CUT), `the canvas ends ${CUT} px below the window (frame bottom ${g.bottom}, window ${g.height})`).toBeLessThanOrEqual(1);
    expect(g.cardTop, `${key}'s card starts in the window, below the header`).toBeGreaterThanOrEqual(g.header);
    expect(g.cardBottom, `${key}'s card ends in the window`).toBeLessThanOrEqual(g.height);
    expect(g.sy, 'the page is scrolled').toBeGreaterThan(0);
    // One pixel below CUT for a fractional frame bottom (the scroll is rounded to whole pixels).
    expect(g.room, `the page can still scroll down about ${CUT} px`).toBeGreaterThanOrEqual(CUT - 1);
  };

  /** The slide-in ran during the recording (motion allowed), or the drawer was in place at once (reduced). */
  const expectMotion = async (j: Jump, label: string): Promise<void> => {
    const anim = await drawer(page).evaluate((d) => ({ name: getComputedStyle(d).animationName, duration: getComputedStyle(d).animationDuration }));
    const lefts = j.frames.map((f) => f.dl).filter((v): v is number => v !== null);
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches), `${label}: the motion preference of this project`).toBe(reduced);
    expect(anim.name).toBe('sw-drawer-in');
    if (reduced) {
      expect(anim.duration, `${label}: no slide-in`).toBe('0s');
      expect(new Set(lefts).size, `${label}: the drawer is in place on its first frame`).toBe(1);
    } else {
      expect(anim.duration, `${label}: the 160 ms slide-in`).toBe('0.16s');
      expect(new Set(lefts).size, `${label}: the recording covers the slide-in (the drawer's left edge moved over several frames)`).toBeGreaterThanOrEqual(3);
    }
  };

  let boxes: Record<string, string> = {};

  await step(`WHEN the page is scrolled so the crew canvas is fully in view at a 1280 px wide window, and the user clicks a card, with motion ${motion}`, async () => {
    expect(page.viewportSize()?.width).toBe(1280);
    await expectCanvasInView();
    boxes = await cardBoxes(page);
    const b = await boxOf(card(page, PLANNER));
    await startFrames(page);
    await page.mouse.click(b.left + b.width / 2, b.top + b.height / 2);
    runs['pointer'] = await stopFrames(page);
  });

  await step('THEN during and after the slide-in the page\'s horizontal and vertical scroll positions stay unchanged and no card moves', async () => {
    const j = runs['pointer']!;
    await info.attach(`frames: pointer, motion ${motion}`, { body: JSON.stringify(j, null, 2), contentType: 'application/json' });
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    expectNothingMoved(j, 'pointer');
    await expectMotion(j, 'pointer');
    expect(await cardBoxes(page), 'every card in its place').toEqual(boxes);
    await shot(page, info, `dismiss-no-jump-pointer-${motion}`);
    await scanView(`drawer opened by pointer, motion ${motion}`);
  });

  await step(`WHEN the page is scrolled so the crew canvas is fully in view and the user presses Enter on a card, with motion ${motion}`, async () => {
    // Escape on the card closes the drawer and leaves focus there (Escape from a card).
    await page.keyboard.press('Escape');
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await settle(page);
    await showCrew(page);
    await expectCanvasInView();
    boxes = await cardBoxes(page);
    await startFrames(page);
    await page.keyboard.press('Enter');
    runs['enter'] = await stopFrames(page);
  });

  await step('THEN during and after the slide-in the page\'s horizontal and vertical scroll positions stay unchanged and no card moves', async () => {
    const j = runs['enter']!;
    await info.attach(`frames: Enter, motion ${motion}`, { body: JSON.stringify(j, null, 2), contentType: 'application/json' });
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expectFocusInDrawer(page, 'Enter moved focus into the drawer');
    expectNothingMoved(j, 'Enter');
    await expectMotion(j, 'Enter');
    expect(await cardBoxes(page), 'every card in its place').toEqual(boxes);
    await shot(page, info, `dismiss-no-jump-enter-${motion}`);
    await scanView(`drawer opened by Enter, motion ${motion}`);
  });

  // Design D11: the canvas only partly in view, its bottom below the window. Enter moves focus into the drawer, which
  // is as tall as the frame. The pointer half runs first, so it is reported even when the Enter half fails.
  await step(`WHEN the page is scrolled so the crew canvas is only partly in view, its bottom ${CUT} px below the window, at a 1280 px wide window, and the user clicks a card, with motion ${motion}`, async () => {
    expect(page.viewportSize()?.width).toBe(1280);
    // Escape inside the drawer closes it and returns focus to the card (Open by keyboard).
    await page.keyboard.press('Escape');
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await settle(page);
    await showCanvasPartly();
    await expectCanvasPartlyInView(PLANNER);
    boxes = await cardBoxes(page);
    const b = await boxOf(card(page, PLANNER));
    await startFrames(page);
    await page.mouse.click(b.left + b.width / 2, b.top + b.height / 2);
    runs['pointer, canvas partly in view'] = await stopFrames(page);
  });

  await step('THEN during and after the slide-in the page\'s horizontal and vertical scroll positions stay unchanged and no card moves', async () => {
    const label = 'pointer, canvas partly in view';
    const j = runs[label]!;
    await info.attach(`frames: ${label}, motion ${motion}`, { body: JSON.stringify(j, null, 2), contentType: 'application/json' });
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    // Open by pointer: focus stays on the card.
    await expect(card(page, PLANNER)).toBeFocused();
    expectNothingMoved(j, label);
    await expectMotion(j, label);
    expect(await cardBoxes(page), 'every card in its place').toEqual(boxes);
    await shot(page, info, `dismiss-no-jump-partly-pointer-${motion}`);
    await scanView(`drawer opened by pointer, canvas partly in view, motion ${motion}`);
  });

  await step(`WHEN the page is scrolled so the crew canvas is only partly in view, its bottom ${CUT} px below the window, and the user presses Enter on a card, with motion ${motion}`, async () => {
    // Escape on the card closes the drawer and leaves focus there (Escape from a card).
    await page.keyboard.press('Escape');
    await expect(drawer(page)).toHaveCount(0);
    await expect(card(page, PLANNER)).toBeFocused();
    await settle(page);
    await showCanvasPartly();
    await expectCanvasPartlyInView(PLANNER);
    // Focus was placed before the scroll; the scroll did not move it.
    await expect(card(page, PLANNER)).toBeFocused();
    boxes = await cardBoxes(page);
    await startFrames(page);
    await page.keyboard.press('Enter');
    runs['Enter, canvas partly in view'] = await stopFrames(page);
  });

  await step('THEN during and after the slide-in the page\'s horizontal and vertical scroll positions stay unchanged and no card moves', async () => {
    const label = 'Enter, canvas partly in view';
    const j = runs[label]!;
    await info.attach(`frames: ${label}, motion ${motion}`, { body: JSON.stringify(j, null, 2), contentType: 'application/json' });
    await expect(drawer(page)).toHaveAttribute('data-agent', PLANNER);
    await expectFocusInDrawer(page, 'Enter moved focus into the drawer');
    expectNothingMoved(j, label);
    await expectMotion(j, label);
    expect(await cardBoxes(page), 'every card in its place').toEqual(boxes);
    await shot(page, info, `dismiss-no-jump-partly-enter-${motion}`);
    await scanView(`drawer opened by Enter, canvas partly in view, motion ${motion}`);
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});
