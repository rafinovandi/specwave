// Browser check for the message-stream capability (OpenSpec change
// add-message-stream) against the real `specwave serve` that global setup
// starts (scratch project under SW_E2E_OUT, a free port, never 4777).
// `specwave demo` and `specwave replay` are not built yet (add-demo-session,
// add-session-replay), so each test posts Claude Code hook payloads, made from
// the recorded fixtures in testdata/hooks/claude-code/2.1.332, to
// POST /v1/hooks/claude-code. The server's own parent correlator classifies
// them into msg.* events (add-parent-correlation), the projection truncates
// bodies (FR-44), and the dashboard reads them over /v1/state and /v1/stream.
// One test per scenario, titled "message-stream › <scenario>" as in
// openspec/changes/add-message-stream/specs/message-stream/spec.md; each
// WHEN/THEN is a step with a full-page screenshot, and every view with
// messages gets an axe scan (FR-84). Tests run one at a time (workers: 1):
// they share one server, and the page follows the server's current session,
// which each test switches to its own with a SessionStart.
//
// Crew cards: the spark runs over the real crew canvas. Since crew-command-wires
// (FR-43, design D2 and D3) it is drawn inside the crew stage and walks the
// drawn wires, finding a card by its data-agent-id attribute
// (web/src/state/wireWalk.ts), so its keyframes are stage coordinates on the
// wire between the two cards. The hand-off tests wait for the cards the canvas
// draws for the session's agents to be at rest, then expect each spark to start
// where that wire leaves the sender's card and end where it enters the
// receiver's (a report walks the wire backwards). An agent's start and finish
// are hand-offs too, played once with the brief or report that pairs with them.
// A hand-off whose card is not on screen is skipped silently, as the design says.
//
// Instrumentation (init script, test-only): Element.animate is wrapped to
// record each spark play (kind, start, end, first and last keyframe, other
// sparks running at its start); a MutationObserver records how many message
// items each DOM update adds; TextDecoder.decode is wrapped to list the crew
// frame ids the stream client has read; requestAnimationFrame can be held so
// that events read meanwhile reach the list in one frame ("Two messages at
// once"); CSP violations and dialogs are recorded.
//
// Reduced motion: the *-reduce projects run every test with
// prefers-reduced-motion: reduce; there a hand-off is announced in the
// polite live region and never animated, so the hand-off scenarios assert
// that outcome instead of a spark (FR-43, NFR-09).
//
// "Change selected": the user picks add-auth in the dashboard's switcher
// (add-stage-pipeline-ui). The stream lists that change's messages and, beside them, the messages with no change, which
// is most of a real session (user decision 2026-12-02, FR-25). An explicit pick
// is covered by web/src/components/ChangeSwitcher.test.tsx and the
// add-stage-pipeline-ui e2e; MessageStream.test.tsx › "Change selected" covers
// the `changeId` prop, which lists only that change.
import AxeBuilder from '@axe-core/playwright';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page, TestInfo } from '@playwright/test';
import { NAME } from '../../src/brand';
import { expect, settle, test } from '../support/fixtures';
import { outRoot, repoRoot } from '../support/server';

const en = JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Record<string, string>;
const msg = (k: string): string => {
  const v = en[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};
const KINDS = ['brief', 'report', 'relay', 'followup', 'resume', 'error'] as const;
const word = (kind: string): string => msg(`stream.kind.${kind.replace(/^msg\./, '')}`);
const announced = (from: string, to: string, kind: string): string =>
  msg('stream.announce').replace('{from}', from).replace('{to}', to).replace('{kind}', word(kind));

const OUT = outRoot('add-message-stream');
const RUN = join(OUT, 'project', `.${NAME}`, 'run'); // the global server's run dir
const FIXTURES = join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332');
const SPARK_MS = 700; // HandoffSpark.tsx

/** The token of the global server (SEC-02: written by serve, 0600). */
const serverToken = (): string => readFileSync(join(RUN, 'token'), 'utf8').trim();

// ------------------------------------------------------------------ server

const fixture = (name: string): Record<string, unknown> => JSON.parse(readFileSync(join(FIXTURES, `${name}.json`), 'utf8')) as Record<string, unknown>;

/** A session id of its own per test and project, so each test's session becomes the server's current one. */
const sessionFor = (info: TestInfo, tag: string): string => `e2e-${info.project.name}-${tag}-${Date.now().toString(36)}`;

/**
 * Posts Claude Code hook payloads for one session, as Claude Code's HTTP
 * hooks would, each built from a recorded fixture with its ids replaced.
 * Every answer must be 200 with an empty body or `{}` (fail-open, NFR-05).
 */
class Flow {
  private calls = 0;
  constructor(
    private readonly server: string,
    private readonly token: string,
    readonly session: string,
  ) {}

  async post(body: Record<string, unknown>): Promise<void> {
    body.session_id = this.session;
    const res = await fetch(`${this.server}/v1/hooks/claude-code`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body),
    });
    const text = await res.text();
    expect(res.status, `POST ${String(body.hook_event_name)}`).toBe(200);
    expect(['', '{}'], `answer to ${String(body.hook_event_name)}`).toContain(text);
  }

  /**
   * SessionStart, then waits until the session is the server's current one:
   * the hook is answered before the event is projected, and a page opened
   * earlier would load the previous test's session (and announce its fresh
   * messages).
   */
  async sessionStart(): Promise<void> {
    await this.post(fixture('session-start'));
    const deadline = Date.now() + 15_000;
    for (;;) {
      const res = await fetch(`${this.server}/v1/state`, { headers: { authorization: `Bearer ${this.token}` } });
      expect(res.status, 'GET /v1/state').toBe(200);
      const st = (await res.json()) as { session: { id: string } };
      if (st.session.id === this.session) return;
      if (Date.now() > deadline) throw new Error(`session ${this.session} did not become current (current ${st.session.id})`);
      await new Promise((r) => setTimeout(r, 50));
    }
  }

  /** PreToolUse of the Agent tool: the orchestrator asks for a sub-agent of `type`. Returns the call id. */
  async spawn(type: string, prompt: string): Promise<string> {
    const call = `toolu_e2e${String(++this.calls).padStart(4, '0')}`;
    const b = fixture('pre-tool-use-agent');
    b.tool_use_id = call;
    b.tool_input = { description: `${type} run`, prompt, subagent_type: type, run_in_background: false };
    await this.post(b);
    return call;
  }

  /** SubagentStart: a brief, relay, or follow-up when a spawn call is waiting; a resume for a stopped agent. */
  start(agent: string, type: string): Promise<void> {
    const b = fixture('subagent-start');
    b.agent_id = agent;
    b.agent_type = type;
    return this.post(b);
  }

  /** PreToolUse of Bash inside a sub-agent; an `openspec … --change <id>` command gives the agent that change. */
  bash(agent: string, type: string, command: string): Promise<void> {
    const b = fixture('pre-tool-use-bash-subagent');
    b.agent_id = agent;
    b.agent_type = type;
    b.tool_use_id = `toolu_e2e${String(++this.calls).padStart(4, '0')}`;
    b.tool_input = { command, description: 'OpenSpec' };
    return this.post(b);
  }

  /** SubagentStop: the agent's last message becomes its report when the spawn call returns. */
  stop(agent: string, type: string, text: string): Promise<void> {
    const b = fixture('subagent-stop');
    b.agent_id = agent;
    b.agent_type = type;
    b.last_assistant_message = text;
    b.agent_transcript_path = String(b.agent_transcript_path).replace(/agent-[^/]+\.jsonl$/, `agent-${agent}.jsonl`);
    return this.post(b);
  }

  /** PostToolUse of the Agent tool: the call returned (a report from the agent). */
  done(call: string, agent: string, type: string, prompt: string, text: string): Promise<void> {
    const b = fixture('post-tool-use-agent');
    b.tool_use_id = call;
    b.tool_input = { description: `${type} run`, prompt, subagent_type: type, run_in_background: false };
    b.tool_response = { ...(b.tool_response as Record<string, unknown>), status: 'completed', prompt, agentId: agent, content: [{ type: 'text', text }] };
    return this.post(b);
  }

  /** PostToolUseFailure of the Agent tool: the call failed (an error from the agent). */
  fail(call: string, type: string, prompt: string, error: string): Promise<void> {
    const b = fixture('post-tool-use-failure');
    b.tool_name = 'Agent';
    b.tool_use_id = call;
    b.tool_input = { description: `${type} run`, prompt, subagent_type: type };
    b.error = error;
    return this.post(b);
  }

  /**
   * One sub-agent run: spawn call, start (brief), optional OpenSpec command,
   * stop, call returns (report). The command gives the agent `change`; the
   * stage detector sends one stage.enter per change and artifact, so a second
   * agent on the same change needs another artifact to be attributed to it.
   */
  async run(agent: string, type: string, brief: string, report: string, change = '', artifact = 'apply'): Promise<void> {
    const call = await this.spawn(type, brief);
    await this.start(agent, type);
    if (change !== '') await this.bash(agent, type, `openspec instructions ${artifact} --change ${change} --json`);
    await this.stop(agent, type, report);
    await this.done(call, agent, type, brief, report);
  }
}

interface ServerMessage {
  id: string;
  kind: string;
  from: string;
  to: string;
  via: string;
  change_id: string;
  text: string;
  truncated: boolean;
  ts: string | null;
}

/** Waits until `session` is the server's current session with at least n messages, and returns them (oldest first). */
async function serverMessages(server: string, token: string, session: string, n: number): Promise<ServerMessage[]> {
  const deadline = Date.now() + 20_000;
  let last = -1;
  while (Date.now() < deadline) {
    const res = await fetch(`${server}/v1/state`, { headers: { authorization: `Bearer ${token}` } });
    expect(res.status, 'GET /v1/state').toBe(200);
    const st = (await res.json()) as { session: { id: string }; messages: ServerMessage[] };
    if (st.session.id === session) {
      last = st.messages.length;
      if (last >= n) return st.messages;
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`session ${session} did not reach ${n} messages (last ${last})`);
}

// ------------------------------------------------------------------- page

interface Play {
  kind: string | null;
  start: number;
  end: number | null;
  from: string;
  to: string;
  /** The spark is drawn inside the crew stage (crew-command-wires, design D3). */
  inStage: boolean;
  duration: number | null;
  overlapping: number;
}

/** Test-only instrumentation, run in the page before its own scripts (see the file header). */
function instrument(): void {
  const w = window as unknown as Record<string, unknown>;

  const plays: Play[] = [];
  w.__plays = plays;
  const animate = Element.prototype.animate;
  Element.prototype.animate = function (this: Element, keyframes: Keyframe[] | PropertyIndexedKeyframes | null, options?: number | KeyframeAnimationOptions) {
    const anim = animate.call(this, keyframes, options);
    if (this.classList.contains('sw-spark')) {
      const list = Array.isArray(keyframes) ? keyframes : [];
      const others = document.getAnimations().filter((a) => {
        const target = (a.effect as KeyframeEffect | null)?.target;
        return a !== anim && a.playState === 'running' && target instanceof Element && target.classList.contains('sw-spark');
      });
      const p: Play = {
        kind: this.getAttribute('data-kind'),
        start: performance.now(),
        end: null,
        from: String(list[0]?.transform ?? ''),
        to: String(list[list.length - 1]?.transform ?? ''),
        inStage: this.closest('[data-testid="crew-canvas"]') !== null,
        duration: typeof options === 'number' ? options : typeof options?.duration === 'number' ? options.duration : null,
        overlapping: others.length,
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

  const batches: number[] = [];
  w.__batches = batches;
  const SEL = '[data-testid="message"]';
  new MutationObserver((records) => {
    let n = 0;
    for (const r of records) {
      for (const node of r.addedNodes) {
        if (node instanceof Element) n += (node.matches(SEL) ? 1 : 0) + node.querySelectorAll(SEL).length;
      }
    }
    if (n > 0) batches.push(n);
  }).observe(document, { childList: true, subtree: true });

  const crew: string[] = [];
  w.__crew = crew;
  const decode = TextDecoder.prototype.decode;
  let buf = '';
  TextDecoder.prototype.decode = function (this: TextDecoder, input?: AllowSharedBufferSource, options?: TextDecodeOptions): string {
    const s = decode.call(this, input, options);
    if (options?.stream === true) {
      buf += s;
      for (let i = buf.indexOf('\n\n'); i >= 0; i = buf.indexOf('\n\n')) {
        const block = buf.slice(0, i);
        buf = buf.slice(i + 2);
        const id = /^id: (.+)$/m.exec(block)?.[1];
        if (id !== undefined && /^event: crew$/m.test(block)) crew.push(id);
      }
    }
    return s;
  };

  const raf = window.requestAnimationFrame.bind(window);
  const held: FrameRequestCallback[] = [];
  let hold = false;
  window.requestAnimationFrame = (cb: FrameRequestCallback): number => {
    if (hold) {
      held.push(cb);
      return 0;
    }
    return raf(cb);
  };
  w.__holdFrames = (): void => {
    hold = true;
  };
  w.__releaseFrames = (): number => {
    hold = false;
    const q = held.splice(0);
    raf((t) => {
      for (const cb of q) cb(t);
    });
    return q.length;
  };

  const csp: string[] = [];
  w.__csp = csp;
  document.addEventListener('securitypolicyviolation', (e) => csp.push(`${e.violatedDirective} ${e.blockedURI}`));
}

type Win = { __plays: Play[]; __batches: number[]; __crew: string[]; __csp: string[]; __xss?: unknown; __holdFrames(): void; __releaseFrames(): number };

const plays = (page: Page): Promise<Play[]> => page.evaluate(() => (window as unknown as Win).__plays);
const batches = (page: Page): Promise<number[]> => page.evaluate(() => (window as unknown as Win).__batches);

interface Watched {
  errors: string[];
  dialogs: string[];
}

/** Instruments the page and records uncaught errors and dialogs. */
async function prepare(page: Page): Promise<Watched> {
  const w: Watched = { errors: [], dialogs: [] };
  page.on('pageerror', (e) => w.errors.push(String(e)));
  page.on('dialog', (d) => {
    w.dialogs.push(`${d.type()}: ${d.message()}`);
    void d.dismiss();
  });
  await page.addInitScript(instrument);
  return w;
}

async function open(page: Page, token: string): Promise<void> {
  const res = await page.goto(`/#token=${token}`);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await settle(page);
}

const items = (page: Page): Locator => page.getByTestId('message');
const live = (page: Page): Locator => page.getByTestId('stream-live');
const reduced = (page: Page): Promise<boolean> => page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches);
const liveLines = (page: Page): Promise<string[]> => live(page).locator('p').allTextContents();

interface Shown {
  kind: string;
  word: string;
  wordVisible: boolean;
  icon: string | null;
  from: string;
  to: string;
  via: string | null;
  body: string | null;
  truncated: string | null;
  time: string | null;
}

/** What each listed message shows, top to bottom. */
function shownItems(page: Page): Promise<Shown[]> {
  return items(page).evaluateAll((els) =>
    els.map((el) => {
      const text = (sel: string): string | null => el.querySelector(sel)?.textContent ?? null;
      const w = el.querySelector('.sw-msg__word');
      const r = w?.getBoundingClientRect();
      const svg = el.querySelector('.sw-msg__kind svg');
      const sr = svg?.getBoundingClientRect();
      return {
        kind: el.getAttribute('data-kind') ?? '',
        word: w?.textContent ?? '',
        wordVisible: r !== undefined && r.width > 0 && r.height > 0 && getComputedStyle(w!).visibility === 'visible',
        icon: svg !== null && sr !== undefined && sr.width > 0 && sr.height > 0 ? svg.innerHTML : null,
        from: text('[data-testid="message-from"]') ?? '',
        to: text('[data-testid="message-to"]') ?? '',
        via: text('[data-testid="message-via"]'),
        body: text('[data-testid="message-body"]'),
        truncated: text('[data-testid="message-truncated"]'),
        time: el.querySelector('time')?.getAttribute('datetime') ?? null,
      };
    }),
  );
}

/** Each item fits the viewport and the list does not scroll sideways (NFR-09, WCAG 2.2 SC 1.4.10). Soft. */
async function expectNoSidewaysOverflow(page: Page): Promise<void> {
  const found = await page.evaluate(() => {
    const out: string[] = [];
    const list = document.querySelector('[data-testid="message-list"]');
    if (list && list.scrollWidth > list.clientWidth + 1) out.push(`list scrollWidth ${list.scrollWidth} > clientWidth ${list.clientWidth}`);
    document.querySelectorAll('[data-testid="message"]').forEach((el, i) => {
      const r = el.getBoundingClientRect();
      if (r.left < 0 || r.right > innerWidth + 0.5) out.push(`item ${i} spans ${r.left}..${r.right} of ${innerWidth}`);
    });
    return out;
  });
  expect.soft(found, 'message list reflow (NFR-09, WCAG 2.2 SC 1.4.10)').toEqual([]);
}

// ------------------------------------------------------------ crew cards

interface Point {
  x: number;
  y: number;
}

/**
 * The centres of the real crew cards for these agents, in viewport coordinates, once every card is on the
 * canvas and none is still moving (the entry animation of a card ends within 180 ms).
 */
async function cardCentres(page: Page, ids: string[]): Promise<Record<string, Point>> {
  const read = (): Promise<Record<string, Point> | null> =>
    page.evaluate((ids) => {
      const out: Record<string, { x: number; y: number }> = {};
      for (const id of ids) {
        const el = [...document.querySelectorAll('[data-testid="agent-card"]')].find((e) => e.getAttribute('data-agent-id') === id);
        if (el === undefined) return null;
        if (el.getAnimations().length > 0) return null;
        const r = el.getBoundingClientRect();
        out[id] = { x: r.left + r.width / 2, y: r.top + r.height / 2 };
      }
      return out;
    }, ids);
  await expect.poll(async () => (await read()) !== null, { timeout: 15_000, message: `crew cards for ${ids.join(', ')} drawn and at rest` }).toBe(true);
  return (await read())!;
}

const translate = (t: string): Point => {
  const m = /translate\(([-\d.e]+)px, ([-\d.e]+)px\)/.exec(t);
  if (m === null) throw new Error(`not a translate: ${t}`);
  return { x: Number(m[1]), y: Number(m[2]) };
};

/**
 * The ends of the drawn wire between two agents' cards, in stage coordinates (the SVG's user units), ordered from
 * `from`'s card to `to`'s card: a wire is drawn parent to child, so a report walks it backwards.
 */
async function wireEnds(page: Page, from: string, to: string): Promise<{ start: Point; end: Point }> {
  const read = (): Promise<{ start: Point; end: Point } | null> =>
    page.evaluate(([a, b]) => {
      const keyOf = (id: string): string | null =>
        [...document.querySelectorAll<HTMLElement>('[data-testid="agent-card"]')].find((e) => e.dataset.agentId === id)?.dataset.key ?? null;
      const ka = keyOf(a!);
      const kb = keyOf(b!);
      if (ka === null || kb === null) return null;
      const wires = [...document.querySelectorAll<SVGPathElement>('path[data-testid="wire"]')];
      const down = wires.find((w) => w.dataset.from === ka && w.dataset.to === kb);
      const path = down ?? wires.find((w) => w.dataset.from === kb && w.dataset.to === ka);
      if (path === undefined || (path.getAttribute('d') ?? '') === '') return null;
      const len = path.getTotalLength();
      const p0 = path.getPointAtLength(0);
      const p1 = path.getPointAtLength(len);
      const first = { x: p0.x, y: p0.y };
      const last = { x: p1.x, y: p1.y };
      return down !== undefined ? { start: first, end: last } : { start: last, end: first };
    }, [from, to]);
  await expect.poll(async () => (await read()) !== null, { timeout: 15_000, message: `the wire between ${from} and ${to} is drawn` }).toBe(true);
  return (await read())!;
}

/** The play went along the wire from `from`'s card to `to`'s card, drawn in the crew stage (crew-command-wires, FR-43). */
function expectPath(p: Play, wire: { start: Point; end: Point }, label: string): void {
  const a = translate(p.from);
  const b = translate(p.to);
  expect(p.inStage, `${label}: the spark is drawn in the crew stage`).toBe(true);
  expect(Math.abs(a.x - wire.start.x) + Math.abs(a.y - wire.start.y), `${label}: starts where the wire leaves the sender's card`).toBeLessThan(1);
  expect(Math.abs(b.x - wire.end.x) + Math.abs(b.y - wire.end.y), `${label}: ends where the wire enters the receiver's card`).toBeLessThan(1);
}

/** Waits until n spark plays have started and every one has ended. */
async function waitPlays(page: Page, n: number): Promise<Play[]> {
  await expect
    .poll(async () => {
      const p = await plays(page);
      return p.length >= n && p.every((x) => x.end !== null) ? p.length : -p.length;
    }, { timeout: 20_000, message: `${n} spark plays started and ended` })
    .toBe(n);
  return plays(page);
}

/** Waits until the live region holds n lines. */
async function waitLines(page: Page, n: number): Promise<string[]> {
  await expect.poll(() => liveLines(page).then((l) => l.length), { timeout: 20_000, message: `${n} live-region lines` }).toBe(n);
  return liveLines(page);
}

/** Axe scan of the whole view, crew canvas included. */
async function scan(page: Page, scanView: (label: string) => Promise<unknown>, label: string): Promise<void> {
  await settle(page);
  await scanView(label);
}

/**
 * Axe colour contrast on the list alone, in the project's theme: every kind
 * word (coloured with a --kind-* token) must be checked and pass, not be
 * left "incomplete", so the theme gate covers it (FR-85, NFR-09; design.md
 * risk: kind colours in the dark theme).
 */
async function expectKindContrast(page: Page): Promise<void> {
  await settle(page);
  const r = await new AxeBuilder({ page }).include('[data-testid="message-list"]').withRules(['color-contrast']).analyze();
  const targets = (list: typeof r.passes): string[] => list.flatMap((x) => x.nodes.map((n) => n.target.join(' ')));
  expect(targets(r.violations), 'contrast violations in the list').toEqual([]);
  expect(targets(r.incomplete), 'contrast left undetermined in the list').toEqual([]);
  const words = await page.locator('[data-testid="message-list"] .sw-msg__word').count();
  expect(targets(r.passes).filter((t) => t.endsWith('.sw-msg__word')).length, 'every kind word passes contrast').toBe(words);
}

const textOf = (m: ServerMessage | undefined): string => {
  if (m === undefined) throw new Error('no such message');
  return m.text;
};

// ------------------------------------------------------------------ tests

test('message-stream › Change selected', { tag: ['@FR-42'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'change'));
  const watched = await prepare(page);
  let messages: ServerMessage[] = [];

  await step('WHEN the user selects change add-auth in the switcher', async () => {
    await flow.sessionStart();
    // auth-1 and auth-2 work on add-auth, search-1 on add-search in between;
    // each brief is sent before its agent names a change, so it is Unassigned.
    await flow.run('auth-1', 'auth-worker', 'Auth brief one', 'Auth report one: login form done.', 'add-auth');
    await flow.run('search-1', 'search-worker', 'Search brief', 'Search report: index built.', 'add-search');
    await flow.run('auth-2', 'auth-checker', 'Auth brief two', 'Auth report two: tests pass.', 'add-auth', 'tasks');
    messages = await serverMessages(baseURL!, token, flow.session, 6);
    expect(messages.map((m) => `${m.kind} ${m.change_id}`)).toEqual([
      'msg.brief ',
      'msg.report add-auth',
      'msg.brief ',
      'msg.report add-search',
      'msg.brief ',
      'msg.report add-auth',
    ]);
    await open(page, token);
    // Pick add-auth in the switcher, as a viewer would, rather than rely on the default.
    await page.locator('[data-testid="change-option"][data-change="add-auth"]').click();
    await expect(page.locator('[data-testid="change-option"][data-change="add-auth"]')).toHaveAttribute('aria-selected', 'true');
    await expect(items(page)).toHaveCount(5);
  });

  await step('THEN the add-auth messages and the unassigned ones are listed, newest at the top, and add-search\'s is not', async () => {
    const want = messages.filter((m) => m.change_id === 'add-auth' || m.change_id === '').reverse();
    const shown = await shownItems(page);
    expect(shown.map((s) => s.body)).toEqual(want.map((m) => m.text));
    expect(shown.map((s) => s.time)).toEqual(want.map((m) => m.ts));
    expect(shown.map((s) => `${s.from}>${s.to}`)).toEqual(['auth-2>main', 'main>auth-2', 'main>search-1', 'auth-1>main', 'main>auth-1']);
    await expect(page.getByTestId('message-list')).toHaveAccessibleName(msg('stream.list'));
    // Scoped to the stream: since crew-card-liveliness an agent card's footer
    // also shows the last message sent to it (FR-30).
    const list = page.getByTestId('message-list');
    await expect(list.getByText('Search report: index built.')).toHaveCount(0);
    await expect(list.getByText('Auth brief one')).toHaveCount(1);
    await scan(page, scanView, 'stream: add-auth messages');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › 200 messages', { tag: ['@FR-42'] }, async ({ page, step, scanView, baseURL }, info) => {
  test.setTimeout(180_000);
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'many'));
  const watched = await prepare(page);
  let messages: ServerMessage[] = [];

  await step('WHEN a change has 200 messages in the projection', async () => {
    await flow.sessionStart();
    for (let i = 1; i <= 100; i++) await flow.run(`worker-${i}`, 'worker', `Brief ${i}`, `Report ${i}`);
    messages = await serverMessages(baseURL!, token, flow.session, 200);
    expect(messages).toHaveLength(200);
    expect(new Set(messages.map((m) => m.change_id))).toEqual(new Set(['']));
    await open(page, token);
    await expect(items(page).first()).toBeVisible();
  });

  await step('THEN the list contains exactly the 150 newest message elements', async () => {
    await expect(items(page)).toHaveCount(150);
    const shown = await shownItems(page);
    const want = messages.slice(-150).reverse();
    expect(shown.map((s) => s.body)).toEqual(want.map((m) => m.text));
    expect(shown[0]!.body).toBe('Report 100');
    expect(shown[149]!.body).toBe(textOf(messages[50]));
    // The 50 oldest are not in the DOM at all.
    for (const m of messages.slice(0, 50)) expect(shown.some((s) => s.body === m.text && s.time === m.ts)).toBe(false);
    await expectNoSidewaysOverflow(page);
    await scan(page, scanView, 'stream: 150 of 200 messages');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Relay message', { tag: ['@FR-41', '@FR-85'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'relay'));
  const watched = await prepare(page);
  const report = 'Findings from alpha: the session store keeps one JSONL log per session, and recovery truncates a torn tail.';

  await step('WHEN a msg.relay message is listed (with one message of every other kind)', async () => {
    await flow.sessionStart();
    await flow.run('alpha-1', 'explorer', 'Read the store and report how recovery works.', report);
    // The orchestrator passes alpha's report on to beta: a relay via alpha.
    await flow.spawn('reviewer', `Check this finding: ${report}`);
    await flow.start('beta-1', 'reviewer');
    // A second explorer run after the group reported: a follow-up.
    await flow.spawn('explorer', 'Now look at retention.');
    await flow.start('alpha-2', 'explorer');
    // alpha-1 starts again after its stop: a resume.
    await flow.start('alpha-1', 'explorer');
    // gamma fails: a brief, then an error.
    const failCall = await flow.spawn('fixer', 'Fix the flaky test.');
    await flow.start('gamma-1', 'fixer');
    await flow.fail(failCall, 'fixer', 'Fix the flaky test.', 'Agent stopped: turn limit reached');
    const messages = await serverMessages(baseURL!, token, flow.session, 7);
    expect(messages.map((m) => m.kind)).toEqual(['msg.brief', 'msg.report', 'msg.relay', 'msg.followup', 'msg.resume', 'msg.brief', 'msg.error']);
    await open(page, token);
    await expect(items(page)).toHaveCount(7);
  });

  await step('THEN it shows the word "Relay", its icon, and the agent it was relayed via', async () => {
    const relay = page.locator('[data-testid="message"][data-kind="relay"]');
    await expect(relay).toHaveCount(1);
    expect(msg('stream.kind.relay')).toBe('Relay');
    await expect(relay.locator('.sw-msg__word')).toHaveText('Relay');
    await expect(relay.locator('.sw-msg__word')).toBeVisible();
    await expect(relay.locator('.sw-msg__kind svg')).toBeVisible();
    await expect(relay.getByTestId('message-via')).toHaveText(`${msg('stream.via')} alpha-1`);
    await expect(relay.getByTestId('message-from')).toHaveText('main');
    await expect(relay.getByTestId('message-to')).toHaveText('beta-1');
    await expect(relay.getByTestId('message-body')).toHaveText(`Check this finding: ${report}`);
    await expect(page.getByTestId('message-via')).toHaveCount(1); // only the relay names a via
  });

  await step('THEN every kind shows its word and an icon of its own, never colour alone (FR-85)', async () => {
    const shown = await shownItems(page);
    expect(shown.map((s) => s.kind)).toEqual(['error', 'brief', 'resume', 'followup', 'relay', 'report', 'brief']);
    for (const s of shown) {
      expect(s.word, `${s.kind} word`).toBe(word(s.kind));
      expect(s.wordVisible, `${s.kind} word is visible`).toBe(true);
      expect(s.icon, `${s.kind} icon`).not.toBeNull();
    }
    const icons = new Map(shown.map((s) => [s.kind, s.icon]));
    expect(icons.size).toBe(KINDS.length);
    expect(new Set(icons.values()).size, 'one icon shape per kind').toBe(KINDS.length);
    const error = shown[0]!;
    expect(`${error.from}>${error.to}`).toBe('gamma-1>main');
    expect(error.body).toBe('Agent stopped: turn limit reached');
    await expectNoSidewaysOverflow(page);
    await expectKindContrast(page);
    await scan(page, scanView, 'stream: every kind');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Truncated body', { tag: ['@FR-44'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'trunc'));
  const watched = await prepare(page);
  // 2,500 code points with astral characters, so code points and UTF-16 units differ.
  const unit = 'Langkah 🚀 periksa café 日本 log. ';
  let long = '';
  while (Array.from(long).length < 2500) long += unit;
  long = Array.from(long).slice(0, 2500).join('');
  const cut = Array.from(long).slice(0, 2000).join('');
  let briefText = '';

  await step('WHEN a message body in the projection was truncated at 2,000 characters', async () => {
    await flow.sessionStart();
    await flow.spawn('writer', 'Short brief, not cut.');
    await flow.start('short-1', 'writer');
    await flow.spawn('scribe', long);
    await flow.start('long-1', 'scribe');
    const messages = await serverMessages(baseURL!, token, flow.session, 2);
    const m = messages[1]!;
    expect(m.truncated).toBe(true);
    expect(Array.from(m.text)).toHaveLength(2000);
    expect(m.text).toBe(cut);
    briefText = m.text;
    expect(messages[0]!.truncated).toBe(false);
    await open(page, token);
    await expect(items(page)).toHaveCount(2);
  });

  await step('THEN the item shows the truncated text and a "truncated" marker', async () => {
    const [longItem, shortItem] = await shownItems(page);
    expect(longItem!.body).toBe(briefText);
    expect(Array.from(longItem!.body ?? '')).toHaveLength(2000);
    expect(longItem!.truncated).toBe(msg('stream.truncated'));
    await expect(items(page).first().getByTestId('message-truncated')).toBeVisible();
    expect(shortItem!.body).toBe('Short brief, not cut.');
    expect(shortItem!.truncated).toBeNull();
    await expectNoSidewaysOverflow(page);
    await scan(page, scanView, 'stream: truncated body');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Markup in body', { tag: ['@FR-44', '@SEC-09'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'markup'));
  const watched = await prepare(page);
  const markup =
    '<img src=x onerror="window.__xss=1"><b>bold</b> <script>window.__xss=2</script> **not bold** [link](javascript:window.__xss=3) &amp; <i>it</i>\n<a href="https://example.invalid/">out</a> <img src="https://example.invalid/pixel.png">';

  await step('WHEN a body contains HTML markup', async () => {
    await flow.sessionStart();
    await flow.spawn('markup', markup);
    await flow.start('markup-1', 'markup');
    const messages = await serverMessages(baseURL!, token, flow.session, 1);
    expect(messages[0]!.text).toBe(markup);
    await open(page, token);
    await expect(items(page)).toHaveCount(1);
  });

  await step('THEN the markup is displayed literally', async () => {
    const body = page.getByTestId('message-body');
    expect(await body.textContent()).toBe(markup);
    const nodes = await body.evaluate((el) => [...el.childNodes].map((n) => (n.nodeType === Node.TEXT_NODE ? '#text' : n.nodeName)));
    expect(nodes, 'the body is one text node').toEqual(['#text']);
    await expect(page.getByTestId('message-list').locator('img, b, script, a, i')).toHaveCount(0);
    // Interpreted, the second img would fetch from a non-loopback host: the request guard would log and fail it (NFR-10).
    const w = await page.evaluate(() => ({ xss: (window as unknown as Win).__xss, csp: (window as unknown as Win).__csp }));
    expect(w.xss, 'no markup ran').toBeUndefined();
    expect(w.csp, 'no CSP violation (nothing tried to run)').toEqual([]);
    expect(watched.dialogs).toEqual([]);
    await scan(page, scanView, 'stream: markup body');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Two messages at once', { tag: ['@FR-43'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'twice'));
  const watched = await prepare(page);
  let ids: string[] = [];

  await step('WHEN two messages arrive in the same frame', async () => {
    await flow.sessionStart();
    await open(page, token);
    await expect(page.locator('[data-empty="stream"]')).toBeVisible();
    await page.evaluate(() => (window as unknown as Win).__holdFrames());
    // SubagentStart comes before the spawn call is seen, so the brief waits
    // for the call's result, which then sends the brief and the report together.
    await flow.start('gamma-1', 'scout');
    const call = await flow.spawn('scout', 'Scout the docs.');
    await flow.stop('gamma-1', 'scout', 'Scouting done.');
    await flow.done(call, 'gamma-1', 'scout', 'Scout the docs.', 'Scouting done.');
    const messages = await serverMessages(baseURL!, token, flow.session, 2);
    expect(messages.map((m) => m.kind)).toEqual(['msg.brief', 'msg.report']);
    ids = messages.map((m) => m.id);
    // Both frames are read by the stream client while frames are held ...
    await expect.poll(() => page.evaluate((ids) => ids.every((id) => (window as unknown as Win).__crew.includes(id)), ids), { timeout: 15_000 }).toBe(true);
    // ... so they reach the list in one frame.
    expect(await page.evaluate(() => (window as unknown as Win).__releaseFrames())).toBeGreaterThan(0);
    await expect(items(page)).toHaveCount(2);
    expect(await batches(page), 'both items added in one DOM update').toEqual([2]);
  });

  await step('THEN their hand-offs play in arrival order, not overlapping', async () => {
    if (await reduced(page)) {
      expect(await waitLines(page, 2)).toEqual([announced('main', 'gamma-1', 'brief'), announced('gamma-1', 'main', 'report')]);
      expect(await plays(page), 'no spark under reduced motion').toEqual([]);
    } else {
      // A view of the first spark in flight, for the reviewer.
      await expect.poll(async () => (await plays(page)).length, { timeout: 10_000 }).toBeGreaterThan(0);
      await test.info().attach('spark in flight', { body: await page.screenshot(), contentType: 'image/png' });
      const [brief, report] = await waitPlays(page, 2);
      expect([brief!.kind, report!.kind]).toEqual(['brief', 'report']);
      expect(report!.start, 'the report starts after the brief ends').toBeGreaterThanOrEqual(brief!.end!);
      expect([brief!.overlapping, report!.overlapping], 'no other spark running at each start').toEqual([0, 0]);
      expect(brief!.end! - brief!.start, 'the brief played its full time').toBeGreaterThanOrEqual(SPARK_MS - 50);
      expect([brief!.duration, report!.duration]).toEqual([SPARK_MS, SPARK_MS]);
      await cardCentres(page, ['main', 'gamma-1']);
      expectPath(brief!, await wireEnds(page, 'main', 'gamma-1'), 'brief');
      expectPath(report!, await wireEnds(page, 'gamma-1', 'main'), 'report');
      await expect(page.getByTestId('handoff-spark')).toBeHidden();
    }
    await scan(page, scanView, 'stream: after two hand-offs');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Replay by click', { tag: ['@FR-43'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'replay'));
  const watched = await prepare(page);
  const report = 'Alpha report: the hook endpoint answers in under twenty milliseconds at two hundred events a second.';
  let motion = true;

  await flow.sessionStart();
  await open(page, token);
  motion = !(await reduced(page));
  await flow.run('alpha-1', 'explorer', 'Measure the hook endpoint.', report);
  await flow.spawn('reviewer', `Confirm: ${report}`);
  await flow.start('beta-1', 'reviewer');
  const messages = await serverMessages(baseURL!, token, flow.session, 3);
  expect(messages.map((m) => m.kind)).toEqual(['msg.brief', 'msg.report', 'msg.relay']);
  await expect(items(page)).toHaveCount(3);
  // The arrivals play (or are announced) first.
  if (motion) await waitPlays(page, 3);
  else await waitLines(page, 3);

  await step('WHEN the user activates a message in the list by click (the relay)', async () => {
    await page.locator('[data-testid="message"][data-kind="relay"]').click();
  });

  await step('THEN its hand-off animation plays again', async () => {
    if (motion) {
      const p = await waitPlays(page, 4);
      expect(p[3]!.kind).toBe('relay');
      await cardCentres(page, ['main', 'alpha-1', 'beta-1']);
      expectPath(p[3]!, await wireEnds(page, 'main', 'beta-1'), 'relay replay');
    } else {
      const lines = await waitLines(page, 4);
      expect(lines[3]).toBe(announced('main', 'beta-1', 'relay'));
      expect(await plays(page)).toEqual([]);
    }
  });

  await step('WHEN the user activates a message in the list by Enter (the report)', async () => {
    const reportItem = page.locator('[data-testid="message"][data-kind="report"]');
    await reportItem.focus();
    await page.keyboard.press('Enter');
  });

  await step('THEN its hand-off animation plays again', async () => {
    if (motion) {
      const p = await waitPlays(page, 5);
      expect(p[4]!.kind).toBe('report');
      await cardCentres(page, ['main', 'alpha-1', 'beta-1']);
      expectPath(p[4]!, await wireEnds(page, 'alpha-1', 'main'), 'report replay');
    } else {
      const lines = await waitLines(page, 5);
      expect(lines[4]).toBe(announced('alpha-1', 'main', 'report'));
      expect(await plays(page)).toEqual([]);
    }
    await expect(items(page), 'a replay adds no message').toHaveCount(3);
    await scan(page, scanView, 'stream: after replays');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Keyboard only', { tag: ['@FR-84'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'keys'));
  const watched = await prepare(page);
  let motion = true;
  const focusedIndex = (): Promise<number> =>
    page.evaluate(() => [...document.querySelectorAll('[data-testid="message"]')].indexOf(document.activeElement as Element));

  await flow.sessionStart();
  await open(page, token);
  motion = !(await reduced(page));
  await flow.run('alpha-1', 'explorer', 'Survey the API.', 'Survey report.');
  await flow.run('beta-1', 'tester', 'Run the tests.', 'Test report.');
  await serverMessages(baseURL!, token, flow.session, 4);
  await expect(items(page)).toHaveCount(4);
  const before = motion ? (await waitPlays(page, 4)).length : (await waitLines(page, 4)).length;

  await step('WHEN the user tabs into the list and moves with arrow keys', async () => {
    let presses = 0;
    while ((await focusedIndex()) < 0) {
      expect(presses, 'Tab reaches the message list').toBeLessThan(80);
      await page.keyboard.press('Tab');
      presses++;
    }
    expect(await focusedIndex(), 'Tab lands on the newest message').toBe(0);
    expect(await items(page).evaluateAll((els) => els.filter((e) => (e as HTMLElement).tabIndex === 0).length), 'one tab stop in the list').toBe(1);
    const outline = await page.evaluate(() => {
      const s = getComputedStyle(document.activeElement as Element);
      return { style: s.outlineStyle, width: parseFloat(s.outlineWidth) };
    });
    expect(outline.style, 'visible focus indicator').not.toBe('none');
    expect(outline.width).toBeGreaterThan(0);
    const seen = [await focusedIndex()];
    for (let i = 0; i < 3; i++) {
      await page.keyboard.press('ArrowDown');
      seen.push(await focusedIndex());
    }
    expect(seen, 'ArrowDown moves message by message').toEqual([0, 1, 2, 3]);
    await page.keyboard.press('ArrowDown');
    expect(await focusedIndex(), 'the end holds').toBe(3);
    await page.keyboard.press('Home');
    expect(await focusedIndex()).toBe(0);
    await page.keyboard.press('End');
    expect(await focusedIndex()).toBe(3);
    await page.keyboard.press('ArrowUp');
    await page.keyboard.press('ArrowUp');
    expect(await focusedIndex(), 'ArrowUp moves back').toBe(1);
  });

  await step('THEN focus moves message by message and Enter replays the focused message\'s hand-off', async () => {
    const shown = await shownItems(page);
    const target = shown[1]!; // the brief to beta-1
    expect(`${target.kind} ${target.from}>${target.to}`).toBe('brief main>beta-1');
    await page.keyboard.press('Enter');
    if (motion) {
      const p = await waitPlays(page, before + 1);
      expect(p[before]!.kind).toBe('brief');
      await cardCentres(page, ['main', 'alpha-1', 'beta-1']);
      expectPath(p[before]!, await wireEnds(page, 'main', 'beta-1'), 'Enter replay');
    } else {
      const lines = await waitLines(page, before + 1);
      expect(lines[before]).toBe(announced('main', 'beta-1', 'brief'));
    }
    expect(await focusedIndex(), 'focus stays on the message').toBe(1);
    // The list is one tab stop: Tab leaves it.
    await page.keyboard.press('Tab');
    expect(await focusedIndex(), 'Tab moves on past the list').toBe(-1);
    await scan(page, scanView, 'stream: keyboard');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});

test('message-stream › Reduced motion enabled', { tag: ['@FR-43', '@NFR-09'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const flow = new Flow(baseURL!, token, sessionFor(info, 'reduce'));
  const watched = await prepare(page);
  await page.emulateMedia({ reducedMotion: 'reduce' });

  await step('WHEN a message arrives with reduced motion preferred', async () => {
    await flow.sessionStart();
    await open(page, token);
    expect(await reduced(page)).toBe(true);
    await flow.run('alpha-1', 'explorer', 'Read the README.', 'README read.');
    await serverMessages(baseURL!, token, flow.session, 2);
    await expect(items(page)).toHaveCount(2);
  });

  await step('THEN no spark is animated and screen readers hear the sender, receiver, and kind', async () => {
    expect(await waitLines(page, 2)).toEqual([announced('main', 'alpha-1', 'brief'), announced('alpha-1', 'main', 'report')]);
    await expect(live(page)).toHaveAttribute('role', 'status');
    await expect(live(page)).toHaveAttribute('aria-live', 'polite');
    expect(await plays(page), 'no spark played').toEqual([]);
    await expect(page.getByTestId('handoff-spark')).toBeHidden();
    const motion = await page.evaluate(() => ({
      layer: getComputedStyle(document.querySelector('.sw-spark-layer')!).display,
      running: document.getAnimations().filter((a) => a.playState === 'running').length,
      transitions: [...document.querySelectorAll('.sw-msg')].map((el) => getComputedStyle(el).transitionDuration),
    }));
    expect(motion.layer).toBe('none');
    expect(motion.running).toBe(0);
    expect(new Set(motion.transitions)).toEqual(new Set(['0s']));
    await scan(page, scanView, 'stream: reduced motion');
  });
  expect(watched.errors, 'uncaught page errors').toEqual([]);
});
