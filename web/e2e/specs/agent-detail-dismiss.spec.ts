// Stage 4 browser check for OpenSpec change agent-detail-dismiss (crew-canvas;
// FR-35, FR-84, FR-85, NFR-09; ADR-080 amended), against the real `specwave
// serve` that global setup starts (agent-detail-dismiss.setup.ts: scratch
// project under SW_E2E_OUT, --port 0, a clean environment, steering on). One
// test per browser-visible scenario of the delta, titled "crew-canvas ›
// <scenario>", each tagged @agent-detail-dismiss; its WHEN and THEN are steps,
// and the other scenarios it covers are steps of their own. Every view gets an
// axe scan (FR-84, NFR-09), and the key views a screenshot whatever the
// recording mode. The screenshots are of the viewport, not the full page:
// Chromium reports a 1 px viewport while it captures a full page, which is
// under the 560 px breakpoint, so an open drawer would flip to the modal sheet
// and back under the test (focus moves into it, the canvas reflows).
//
// These tests first lived in crew-wires-drawer.spec.ts; they moved here with
// a config and a setup of their own (tasks.md 3.6, design D8, user decision
// 2026-12-19), and the helpers they share with that file are copied, not
// moved to support/, so the files owned by crew-wires-drawer stay as on main.
// All of them run in the 1280-light project; the @motion ones also in
// 1280-light-reduced-motion, and the @scrollbar one also in
// 1280-light-scrollbars (playwright.agent-detail-dismiss.config.ts):
//
//   Detail drawer closes on a click outside (only an empty area closes it; an
//     action keeps it open and only runs: design D1, user decisions 2026-12-11
//     and 2026-12-14): Click on empty canvas, Click elsewhere on the page (also
//     a focusable heading and a region's background), Click on a control
//     outside the drawer (a button, and a message row: an action by its
//     data-sw-action marker), Focus targets are not actions (the connection
//     indicator, and the body of an approval card that a held PermissionRequest
//     shows; a tabindex alone makes no action), Click on a change in the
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
//   Agent detail panel (the open card keeps the drawer open: design D9, user
//     decision 2026-12-14): The open card chosen again (a click keeps it open,
//     the same dialog element), The open card chosen again by keyboard, Double
//     click on the open card (a real dblclick: the dialog is never removed, as
//     a MutationObserver and a per-frame check record, and no slide-in
//     starts), Unsent note kept on a click of the open card, Double click on a
//     card (a closed one)
//   Detail drawer never hides the focused card: Opening does not scroll the
//     page (@motion; scrollX, scrollY, and the first card's x on every frame,
//     by pointer and by Enter, with the canvas fully in view and with it only
//     partly in view, its frame's bottom 100 px below the window: design D11)
//
// Data: each test starts a session of its own with a SessionStart and posts
// recorded Claude Code hook payloads (testdata/hooks/claude-code/2.1.332) with
// their ids replaced, through the real adapter, correlator, and projector. The
// page follows the server's current session. "Focus targets are not actions"
// also sends a PermissionRequest without waiting, so the broker holds it while
// the page is a viewer; the page then leaves, and the held hook gets 200 and
// an empty body (SEC-07, NFR-05).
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
// Instrumentation (init scripts, test-only): every click that reaches the
// document in the bubbling phase is logged with its `detail`, so a test that
// expects the drawer to stay open shows which guard kept it: a click that
// arrived (an action, a card, a selection, a draft, a keyboard click with
// detail 0) or a click that never arrived (the pan's click, swallowed at the
// canvas). A step that relies on an empty area first checks that no action
// holds the clicked element (actionAbove, the design D1 list). For the
// message-row hand-off, Element.animate is wrapped to keep each light's
// keyframes.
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
  const run = process.env.SW_E2E_DISMISS_RUN;
  if (!run) throw new Error('SW_E2E_DISMISS_RUN is not set; run through playwright.agent-detail-dismiss.config.ts');
  return readFileSync(join(run, 'token'), 'utf8').trim();
};

/** A session id of its own per test, so each test's session becomes the server's current one. */
const sessionFor = (info: TestInfo, tag: string): string => `e2e-dismiss-${tag}-${info.retry}-${Date.now().toString(36)}`;

// ------------------------------------------------------------------ server

/** The parts of GET /v1/state the tests read. */
interface ServerState {
  session: { id: string };
  agents: Record<string, { parent_id: string; status: string; change_id: string }>;
  changes: Record<string, unknown>;
  requests: Record<string, { id: string; status: string; outcome: string; by: string }>;
}

/** What Claude Code receives for a hook it waits on: the status and the body. */
interface Answer {
  status: number;
  body: string;
}

/** A PermissionRequest hook in flight: Claude Code waits for its answer while the broker holds it (ARCHITECTURE §7.4). */
interface Held {
  settled: boolean;
  answer: Promise<Answer>;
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

  /**
   * PermissionRequest from the orchestrator, sent without waiting: while a viewer is connected the broker holds it, so
   * the inbox shows its approval card, until a person decides, the hold window ends, or the last viewer leaves. Every
   * answer but a person's decision is 200 with an empty body (SEC-07, NFR-05).
   */
  permission(command: string): Held {
    const b = fixture('permission-request');
    b.session_id = this.session;
    b.tool_input = { command, description: 'e2e permission request' };
    const h = { settled: false } as Held;
    h.answer = fetch(`${this.server}/v1/hooks/claude-code`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(b) })
      .then(
        async (res) => ({ status: res.status, body: await res.text() }),
        (err: unknown) => ({ status: 0, body: String(err) }),
      )
      .finally(() => {
        h.settled = true;
      });
    return h;
  }

  /** Denies every request of this session that is still pending, through the token-gated API, so no hold outlives its test. */
  async denyPending(): Promise<void> {
    const st = await this.state();
    if (st.session.id !== this.session) return;
    for (const r of Object.values(st.requests)) {
      if (r.status !== 'pending') continue;
      const res = await fetch(`${this.server}/v1/approvals/${encodeURIComponent(r.id)}/decision`, {
        method: 'POST',
        headers: { authorization: `Bearer ${this.token}`, 'content-type': 'application/json' },
        body: JSON.stringify({ outcome: 'deny', message: 'e2e cleanup' }),
      });
      await res.arrayBuffer();
    }
  }

  /** PreToolUse of the Agent tool: the orchestrator asks for a sub-agent of `type`, so its start pairs with a brief. */
  spawn(type: string, prompt: string): Promise<void> {
    const b = fixture('pre-tool-use-agent');
    b.tool_use_id = `toolu_dis${String(++this.calls).padStart(4, '0')}`;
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
    b.tool_use_id = `toolu_dis${String(++this.calls).padStart(4, '0')}`;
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
type Win = { __plays: Play[] };

/** Test-only instrumentation, run in the page before its own scripts: each hand-off light's keyframes (see the file header). */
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
}

const plays = (page: Page): Promise<Play[]> => page.evaluate(() => (window as unknown as Win).__plays);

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

// ---------------------------------------------------------- dismiss helpers

const ID_STRINGS =JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'id.json'), 'utf8')) as Record<string, string>;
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
 * The actions of design D1 (user decisions 2026-12-11 and 2026-12-14), and the cards: a click whose path holds one of
 * these never closes the drawer by itself. An action is a native control, a widget role, or an element marked
 * `data-sw-action` (a message row). A `tabindex` alone makes a focus target, not an action (a region heading, the
 * connection indicator, an approval card's body), so a click on one is an empty area. The tests use the list only to
 * check a precondition: an empty-area step clicks where none of these is, and an action step where one is.
 */
const D1_ACTION =
  'a[href], button, input, select, textarea, summary, label, [role="button"], [role="link"], [role="tab"], [role="option"], [role="menuitem"], [role="checkbox"], [role="radio"], [role="switch"], [data-sw-action], [role="treeitem"]';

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
    if (e.matches(sel) || e.matches('dialog')) return name(e);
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

/** The window of every project (playwright.agent-detail-dismiss.config.ts). */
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

/** `p`, or a failure naming `what` when it has not settled within `ms`. */
function within<T>(p: Promise<T>, ms: number, what: string): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  return Promise.race([
    p.finally(() => clearTimeout(timer)),
    new Promise<T>((_, fail) => {
      timer = setTimeout(() => fail(new Error(`${what}: not settled within ${ms} ms`)), ms);
    }),
  ]);
}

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
    // An action by its data-sw-action marker alone (design D1, user decision 2026-12-14): it has no widget role, and its
    // roving tabindex would not make it one.
    const marks = await row.evaluate((el) => ({ tag: el.tagName.toLowerCase(), marker: el.hasAttribute('data-sw-action'), role: el.getAttribute('role') }));
    expect(marks, 'a message row is an li marked data-sw-action, with no widget role').toEqual({ tag: 'li', marker: true, role: null });
    expect(await actionAbove(row), 'the row itself is the action that holds the click (the design D1 list)').toMatch(/^li\.sw-msg(\.|$)/);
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

test('crew-canvas › Focus targets are not actions', { tag: dismissTags('@FR-61', '@SEC-07') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  const flow = await dismissPage(page, info, baseURL!, 'focus');
  const indicator = page.getByTestId('connection-indicator');
  const heading = page.locator('#pipeline-title');
  const approval = page.getByTestId('approval-card');
  const COMMAND = 'pnpm --dir web test';
  // The PermissionRequest sent below; a list, so the cleanup in `finally` sees it.
  const held: Held[] = [];

  try {
    await step('WHEN the drawer is open and the user clicks the plain text of the connection status indicator, an element that takes focus but is not a control', async () => {
      await openByPointer(page, PLANNER);
      const marks = await indicator.evaluate((el) => ({ role: el.getAttribute('role'), tabindex: el.getAttribute('tabindex') }));
      expect(marks, 'the indicator takes focus (tabindex 0) and is a status, not a control').toEqual({ role: 'status', tabindex: '0' });
      expect(await actionAbove(indicator), 'no action holds it: a focus target is an empty area (design D1)').toBeNull();
      await takeClicks(page);
      await indicator.getByTestId('connection-word').click();
    });

    await step('THEN the drawer is removed, as for any other empty area', async () => {
      await expect(drawer(page)).toHaveCount(0);
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await expect(card(page, PLANNER)).toHaveAttribute('aria-selected', 'false');
      expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
      // D5: the click put focus on the indicator, outside the drawer, so it stays there.
      await expect(indicator, 'focus stays on the indicator, where the click put it').toBeFocused();
      await shot(page, info, 'dismiss-closed-by-connection-indicator');
      await scanView('drawer closed by a click on the connection indicator');
    });

    await step('WHEN (a region heading) the drawer is open and the user clicks the stage pipeline title, which the dashboard gives tabindex -1 when a change card opens the crew view', async () => {
      await showCrew(page);
      await openByPointer(page, PLANNER);
      await heading.evaluate((el) => el.setAttribute('tabindex', '-1'));
      expect(await actionAbove(heading), 'no action holds the heading: an empty area (design D1)').toBeNull();
      await takeClicks(page);
      await heading.click();
    });

    await step('THEN the drawer is removed, and focus stays on the heading, where the click put it', async () => {
      await expect(drawer(page)).toHaveCount(0);
      expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
      await expect(heading).toBeFocused();
      await scanView('drawer closed by a click on a focusable region heading');
    });

    await step("WHEN (an approval card) a PermissionRequest is held, so the inbox shows its approval card, the drawer is open, and the user clicks the plain text of the card's body: its command", async () => {
      held.push(flow.permission(COMMAND));
      await expect(approval, 'the held request shows as one pending approval card').toHaveCount(1, { timeout: 15_000 });
      await expect(approval).toHaveAttribute('data-status', 'pending');
      await showCrew(page);
      await openByPointer(page, PLANNER);
      const body = approval.getByTestId('approval-command');
      await expect(body).toHaveText(COMMAND);
      // The card's article takes focus from code (ApprovalInbox: the next card after one resolves): a focus target.
      await expect(approval.locator('article'), 'the card body takes focus by tabindex -1 only').toHaveAttribute('tabindex', '-1');
      expect(await actionAbove(body), 'no action holds the command text: an empty area (design D1)').toBeNull();
      await takeClicks(page);
      await body.click();
    });

    await step('THEN the drawer is removed, as for any other empty area, and the request is still pending: the click decided nothing', async () => {
      await expect(drawer(page)).toHaveCount(0);
      await expect(page.getByRole('dialog')).toHaveCount(0);
      expect((await takeClicks(page)).map((c) => c.detail), 'one pointer click reached the document').toEqual([1]);
      await expect(approval.locator('article'), 'focus is on the card, where the click put it').toBeFocused();
      await expect(approval).toHaveAttribute('data-status', 'pending');
      await expect(approval.getByRole('button', { name: new RegExp(`^${msg('inbox.approve')}:`) }), 'its own buttons are still there').toBeVisible();
      expect(held[0]!.settled, 'the held hook has no answer yet').toBe(false);
      expect(Object.values((await flow.state()).requests).map((r) => r.status), 'the server still holds the request').toEqual(['pending']);
      await shot(page, info, 'dismiss-closed-by-approval-card-body');
      await scanView('drawer closed by a click on the body of an approval card');
    });

    await step('WHEN (cleanup, fail open) the page leaves while the request is held, so its last viewer is gone', async () => {
      await page.goto('about:blank');
    });

    await step('THEN the held hook is answered 200 with an empty body, so the terminal prompt appears (SEC-07, NFR-05)', async () => {
      const a = await within(held[0]!.answer, 15_000, 'the held PermissionRequest');
      expect(a, 'the answer Claude Code gets: 200 and an empty body').toEqual({ status: 200, body: '' });
      await expect
        .poll(async () => Object.values((await flow.state()).requests).map((r) => `${r.status}/${r.outcome}/${r.by}`), { message: 'the request is released because its viewer left' })
        .toEqual(['resolved/released/viewer_left']);
    });
  } finally {
    // A failed step leaves the hook held: deny it through the API, so no hold outlives its test.
    if (held.some((h) => !h.settled)) {
      await flow.denyPending().catch(() => undefined);
      await within(Promise.all(held.map((h) => h.answer)), 20_000, 'held hooks at cleanup').catch(() => undefined);
    }
  }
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

  // The message row is an action too (its data-sw-action marker, design D1), so the click that ended the drag above would keep the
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
    await expect(noteBox(page), 'steering is on (agent-detail-dismiss.setup.ts), so the note box takes text').toBeEnabled();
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
        // The last zoom button, above the drawer: the close button lines up with it (design D6).
        zoomRight: document.querySelector('[data-testid="zoom-fit"]')!.getBoundingClientRect().right,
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
    expect(Math.abs(g.btn.right - g.zoomRight), "at the drawer's right edge, in line with the last zoom button").toBeLessThanOrEqual(1);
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

/** What the drawer watch saw from its start until it was stopped. */
interface DrawerWatch {
  /** Removals and additions of the drawer element, or of a subtree that held it, as a MutationObserver saw them. */
  removed: number;
  added: number;
  /** Animation frames checked, those with no drawer in the page, and those whose drawer was not the marked element. */
  frames: number;
  framesWithout: number;
  framesOther: number;
  /** sw-drawer-in slide-ins that started (animationstart) while watching. */
  slideIns: number;
  /** The `detail` of each click the document saw while watching (capture phase). */
  clicks: number[];
  /** At the stop: the marked drawer is still in the page and is the drawer the page shows, and the same for the note box. */
  sameDrawer: boolean;
  sameNoteBox: boolean;
}
/** An animation on the dialog element itself (`dialog.getAnimations()`), and whether it was there when the drawer was marked. */
interface AnimInfo {
  name: string;
  playState: string;
  startTime: number | null;
  marked: boolean;
}
type DrawerWin = { __drawerMark: Element | null; __noteMark: Element | null; __drawerAnims: Animation[]; __drawerStop: (() => DrawerWatch) | undefined };

/** Marks the open drawer, its note box, and the animations on the dialog, so a later check tells the same elements from new ones. */
const markDrawer = (page: Page): Promise<void> =>
  page.evaluate(() => {
    const w = window as unknown as DrawerWin;
    const d = document.querySelector('[data-testid="agent-detail"]');
    w.__drawerMark = d;
    w.__noteMark = d?.querySelector('[data-testid="steer-form"] [data-testid="steer-text"]') ?? null;
    w.__drawerAnims = d === null ? [] : d.getAnimations();
  });

/** `dialog.getAnimations()` of the drawer the page shows now, each against the animations marked with the drawer. */
const drawerAnimations = (page: Page): Promise<AnimInfo[]> =>
  drawer(page).evaluate((d) => {
    const marked = (window as unknown as DrawerWin).__drawerAnims ?? [];
    return d.getAnimations().map((a) => ({
      name: a instanceof CSSAnimation ? a.animationName : a.id,
      playState: a.playState,
      startTime: a.startTime === null ? null : Number(a.startTime),
      marked: marked.includes(a),
    }));
  });

/**
 * Starts watching the marked drawer (markDrawer first) and resolves once one frame is in, so the watch starts before
 * the action. A MutationObserver counts every removal or addition of the drawer, even one undone within the same frame;
 * an animationstart listener counts each sw-drawer-in that starts; and every animation frame checks that the marked
 * drawer is the one in the page. stopDrawerWatch ends it.
 */
async function startDrawerWatch(page: Page): Promise<void> {
  await page.evaluate(
    () =>
      new Promise<void>((ok) => {
        const w = window as unknown as DrawerWin;
        const sel = '[data-testid="agent-detail"]';
        const mark = w.__drawerMark;
        const j: DrawerWatch = { removed: 0, added: 0, frames: 0, framesWithout: 0, framesOther: 0, slideIns: 0, clicks: [], sameDrawer: false, sameNoteBox: false };
        const holds = (n: Node): boolean => n instanceof Element && (n.matches(sel) || n.querySelector(sel) !== null);
        const count = (records: MutationRecord[]): void => {
          for (const r of records) {
            for (const n of r.removedNodes) if (holds(n)) j.removed += 1;
            for (const n of r.addedNodes) if (holds(n)) j.added += 1;
          }
        };
        const mo = new MutationObserver(count);
        mo.observe(document.body, { childList: true, subtree: true });
        const onAnim = (e: AnimationEvent): void => {
          if (e.animationName === 'sw-drawer-in') j.slideIns += 1;
        };
        const onClick = (e: MouseEvent): void => {
          j.clicks.push(e.detail);
        };
        addEventListener('animationstart', onAnim, true);
        addEventListener('click', onClick, true);
        let stopped = false;
        const tick = (): void => {
          if (stopped) return;
          const d = document.querySelector(sel);
          j.frames += 1;
          if (d === null) j.framesWithout += 1;
          else if (d !== mark) j.framesOther += 1;
          if (j.frames === 1) ok();
          requestAnimationFrame(tick);
        };
        w.__drawerStop = () => {
          stopped = true;
          count(mo.takeRecords());
          mo.disconnect();
          removeEventListener('animationstart', onAnim, true);
          removeEventListener('click', onClick, true);
          const d = document.querySelector(sel);
          j.sameDrawer = mark !== null && mark.isConnected && d === mark;
          const note = w.__noteMark;
          j.sameNoteBox = note !== null && note.isConnected && d !== null && d.querySelector('[data-testid="steer-form"] [data-testid="steer-text"]') === note;
          return j;
        };
        requestAnimationFrame(tick);
      }),
  );
}

const stopDrawerWatch = (page: Page): Promise<DrawerWatch> =>
  page.evaluate(() => {
    const stop = (window as unknown as DrawerWin).__drawerStop;
    if (stop === undefined) throw new Error('the drawer watch was not started');
    return stop();
  });

/** The drawer watch saw the marked drawer stay in the page throughout: never removed or added, on every frame, no slide-in started. */
function expectDrawerKept(j: DrawerWatch, label: string): void {
  expect({ removed: j.removed, added: j.added }, `${label}: the MutationObserver saw the drawer neither removed nor added`).toEqual({ removed: 0, added: 0 });
  expect(j.frames, `${label}: frames checked`).toBeGreaterThan(5);
  expect({ without: j.framesWithout, other: j.framesOther }, `${label}: on every frame the marked drawer was the one in the page`).toEqual({ without: 0, other: 0 });
  expect(j.sameDrawer, `${label}: the same dialog element is in the page at the end`).toBe(true);
  expect(j.slideIns, `${label}: no sw-drawer-in slide-in started`).toBe(0);
}

test('crew-canvas › The open card chosen again', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'again');
  let before: Still | undefined;
  let seen: DrawerWatch | undefined;

  await step('WHEN the wide drawer is open for a card and the user clicks that card once more', async () => {
    await takeClicks(page);
    await openByPointer(page, PLANNER);
    // The click that opened it reached the document before the listener existed, and did not close it.
    await page.waitForTimeout(300);
    await expect(drawer(page), 'the opening click did not close it').toHaveAttribute('data-agent', PLANNER);
    expect((await takeClicks(page)).map((c) => c.detail), 'the opening click reached the document').toEqual([1]);
    before = await still(page);
    await markDrawer(page);
    await startDrawerWatch(page);
    await card(page, PLANNER).click();
    await page.waitForTimeout(400);
    seen = await stopDrawerWatch(page);
  });

  await step('THEN the drawer stays open for the same agent, focus is on that card, and the zoom level and scroll position are unchanged', async () => {
    await info.attach('drawer watch', { body: JSON.stringify(seen, null, 2), contentType: 'application/json' });
    await expectOpenFor(page, PLANNER, 'planner');
    await expect(card(page, PLANNER)).toBeFocused();
    expect((await takeClicks(page)).map((c) => c.detail), 'a single click (detail 1) reached the document').toEqual([1]);
    expect(seen!.clicks, 'the watch covered that click').toEqual([1]);
    expectDrawerKept(seen!, 'a click on the open card');
    await settle(page);
    expect(await still(page), 'cards, zoom, canvas scroll, and page scroll as before').toEqual(before);
    await shot(page, info, 'dismiss-open-card-clicked-again');
    await scanView('drawer still open after its card was clicked again');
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

test('crew-canvas › Double click on the open card', { tag: dismissTags() }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'dblopen');
  let seen: DrawerWatch | undefined;
  let animsBefore: AnimInfo[] = [];

  await step('WHEN the drawer is open for a card and the user double-clicks that card', async () => {
    await openByPointer(page, PLANNER);
    await expectOpenFor(page, PLANNER, 'planner');
    // openByPointer waited for the page to be still, so the slide-in that opened the drawer has ended.
    await markDrawer(page);
    animsBefore = await drawerAnimations(page);
    expect(animsBefore.filter((a) => a.playState === 'running' || a.playState === 'pending'), 'no animation of the dialog runs before the double click').toEqual([]);
    await takeClicks(page);
    await startDrawerWatch(page);
    await card(page, PLANNER).dblclick();
    await page.waitForTimeout(400);
    seen = await stopDrawerWatch(page);
  });

  await step('THEN the drawer stays open for the same agent throughout, without being removed and shown again, and the slide-in does not play', async () => {
    const animsAfter = await drawerAnimations(page);
    await info.attach('drawer watch', { body: JSON.stringify({ seen, animsBefore, animsAfter }, null, 2), contentType: 'application/json' });
    await expectOpenFor(page, PLANNER, 'planner');
    await expect(card(page, PLANNER)).toBeFocused();
    expect((await takeClicks(page)).map((c) => c.detail), 'a real double click: detail 1, then 2').toEqual([1, 2]);
    expect(seen!.clicks, 'the watch covered both clicks').toEqual([1, 2]);
    expectDrawerKept(seen!, 'a double click on the open card');
    // The slide-in does not play: after the second click, dialog.getAnimations() holds exactly what it held before the
    // double click, the slide-in that opened the drawer, the same Animation object, finished at its own start time. It
    // is never empty while the drawer is open: .sw-detail sets animation-fill-mode: both, so a finished slide-in stays
    // in effect, and listed, for as long as the dialog lives. A slide-in played again would be a new animation (on a
    // new dialog, the only one), running; the animationstart count above is 0 as well.
    expect(animsAfter, 'dialog.getAnimations() after the second click: the same animations as before it, none new').toEqual(animsBefore);
    expect(animsAfter.map((a) => `${a.name}/${a.playState}/${a.marked ? 'same' : 'new'}`), 'only the finished slide-in that opened the drawer').toEqual(['sw-drawer-in/finished/same']);
    await shot(page, info, 'dismiss-open-after-double-click-on-open-card');
    await scanView('drawer still open after a double click on its card');
  });
  expect(w.errors, 'uncaught page errors').toEqual([]);
});

test('crew-canvas › Unsent note kept on a click of the open card', { tag: dismissTags('@FR-67', '@FR-6A') }, async ({ page, step, scanView, baseURL }, info) => {
  const w = watch(page);
  await dismissPage(page, info, baseURL!, 'draftcard');
  let seen: DrawerWatch | undefined;

  await step('WHEN the drawer\'s note box holds "check the tests" and the user clicks the open card, then double-clicks it', async () => {
    await openByPointer(page, PLANNER);
    await expect(noteBox(page), 'steering is on (agent-detail-dismiss.setup.ts), so the note box takes text').toBeEnabled();
    await noteBox(page).click();
    await page.keyboard.type(NOTE);
    await expect(noteBox(page)).toHaveValue(NOTE);
    await markDrawer(page);
    await takeClicks(page);
    await startDrawerWatch(page);
    await card(page, PLANNER).click();
    await page.waitForTimeout(400);
    // After the click alone: still open, the text still there.
    await expect(drawer(page), 'open after the click').toHaveAttribute('data-agent', PLANNER);
    await expect(noteBox(page), 'the text kept after the click').toHaveValue(NOTE);
    await card(page, PLANNER).dblclick();
    await page.waitForTimeout(400);
    seen = await stopDrawerWatch(page);
  });

  await step('THEN the drawer stays open and the note box still holds "check the tests"', async () => {
    await info.attach('drawer watch', { body: JSON.stringify(seen, null, 2), contentType: 'application/json' });
    await expectOpenFor(page, PLANNER, 'planner');
    await expect(noteBox(page)).toHaveValue(NOTE);
    expect((await takeClicks(page)).map((c) => c.detail), 'a click, then a double click: detail 1, 1, 2').toEqual([1, 1, 2]);
    expect(seen!.clicks, 'the watch covered all three clicks').toEqual([1, 1, 2]);
    expectDrawerKept(seen!, 'a click and a double click on the open card with a draft');
    expect(seen!.sameNoteBox, 'the same note box element holds the text: the composer was not mounted again').toBe(true);
    await expect(card(page, PLANNER), 'the clicks put focus on the card').toBeFocused();
    await shot(page, info, 'dismiss-open-card-clicks-keep-draft');
    await scanView('drawer open with its draft after a click and a double click on its card');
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
    await expect(page.getByRole('dialog')).toHaveCount(1);
    expect((await takeClicks(page)).map((c) => c.detail), 'two clicks, detail 1 then 2').toEqual([1, 2]);
    await expect(card(page, PLANNER)).toBeFocused();
    await shot(page, info, 'dismiss-open-after-double-click');
    await scanView('drawer open after a double click');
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
