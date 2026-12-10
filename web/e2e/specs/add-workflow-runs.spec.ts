// Browser check for the workflow-runs capability (OpenSpec change
// add-workflow-runs, FR-36, FR-37, ADR-059). One test per browser-visible
// scenario of openspec/changes/add-workflow-runs/specs/workflow-runs/spec.md,
// titled "workflow-runs › <scenario>"; each WHEN/THEN is a step with a
// full-page screenshot, and every view gets an axe scan (FR-84). Projects:
// 1280 light and dark, plus a reduced-motion project for the @motion tests
// (400 skipped: no layout change, see the config).
//
// Data: `specwave replay` and `specwave demo` are not built yet, so a golden
// session is served the way a restarted server serves the newest session in
// its store: the exact bytes of testdata/sessions/<name>.events.jsonl (or its
// first lines, for a moment before the run ends) are written to a scratch
// store and the real `serve` folds them with the Go projector for
// GET /v1/state and streams later events. Tests that need a run to start or
// change while the page is open post the recorded Claude Code 2.1.332 hooks
// (testdata/hooks/claude-code/2.1.332/workflow-*.json, fields replaced where a
// scenario names them) to a server of their own, through the real adapter,
// correlator, store and projector. Nothing is mocked between the binary and
// the page. The WHEN step of each scenario reads its condition from the
// server's own GET /v1/state (and, for Run launched, the event log on disk).
//
// Not in e2e:
// - "Golden session folds identically" (FR-37, FR-72, NFR-07): fold parity,
//   not a view. Go: TestGoldenSessions, TestGoldenLogsAreCanonical
//   (internal/project) and TestWorkflowGoldens (internal/api); TypeScript:
//   web/src/state/parity.test.ts and web/src/state/workflow.test.ts.
// - "Workflow PreToolUse" (FR-12, NFR-05): a hook response, not a view.
//   TestWorkflowHookIngest (internal/api) posts every Workflow fixture and a
//   Bash hook through the real handler and asserts 200 with body {}. Run
//   launched below also posts the Workflow PreToolUse and checks its {}.
import AxeBuilder from '@axe-core/playwright';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page, TestInfo } from '@playwright/test';
import { NAME } from '../../src/brand';
import { SessionLog, serveRecorded, type AgentRef, type Served } from '../support/crew-sessions';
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
const agentsText = (n: number): string => fill(n === 1 ? 'workflow.members.one' : 'workflow.members.other', { n });

const OUT = outRoot('add-workflow-runs');
const HOOKS = join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332');
const SESSIONS = join(repoRoot, 'testdata', 'sessions');
const slug = (s: string): string => s.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 40);

// The recorded Workflow hooks all carry this session id, and their workflow
// transcript paths name it, so a live server is seeded with it.
const HOOK_SESSION = '00000000-0000-4000-8000-000000000008';
// The recorded run: its PostToolUse, Stop and task notification agree on these.
const REC_RUN = 'wf_db8d1c8f-5be';
const REC_NAME = 'wf-two-phase';

// ----------------------------------------------------------------- sessions

/** A golden log served byte for byte (or its first `lines` lines). */
class GoldenLog extends SessionLog {
  private readonly raw: string;

  constructor(id: string, raw: string) {
    super(id);
    this.raw = raw;
  }

  override jsonl(): string {
    return this.raw;
  }
}

function golden(name: string, lines?: number): GoldenLog {
  const all = readFileSync(join(SESSIONS, `${name}.events.jsonl`), 'utf8').split('\n').filter((l) => l !== '');
  const kept = lines === undefined ? all : all.slice(0, lines);
  if (kept.length === 0 || (lines !== undefined && kept.length !== lines)) throw new Error(`${name}: want ${lines} lines, have ${all.length}`);
  const first = JSON.parse(kept[0]!) as { session_id: string };
  const log = new GoldenLog(first.session_id, kept.map((l) => l + '\n').join(''));
  for (const l of kept) log.events.push(JSON.parse(l) as Record<string, unknown>);
  return log;
}

const MAIN: AgentRef = { id: 'main', model: 'claude-opus-4-5' };

/** A session that has only started, under the recorded hooks' session id: live tests post the rest. */
function liveSession(): SessionLog {
  return new SessionLog(HOOK_SESSION).add('session.start', MAIN, {
    payload: {
      cwd: '/workspace/project',
      permission_mode: 'default',
      source: 'startup',
      transcript_path: `/workspace/.claude/projects/-workspace-project/${HOOK_SESSION}.jsonl`,
      model: MAIN.model,
    },
  });
}

// ------------------------------------------------------------------ fixtures

type TestFixtures = { serve: (log: SessionLog) => Promise<Served> };

const test = base.extend<TestFixtures>({
  // Each test serves its own session(s); every server it started is stopped after it.
  serve: async ({}, use, info) => {
    const started: Served[] = [];
    await use(async (log) => {
      const s = await serveRecorded(join(OUT, 'servers', `${info.project.name}-${slug(info.title)}-${started.length + 1}`), log);
      started.push(s);
      return s;
    });
    for (const s of started) await s.stop();
  },
});

// -------------------------------------------------------------------- server

interface AgentState {
  id: string;
  type: string;
  parent_id: string;
  parent_source: string;
  status: string;
  group: string;
  workflow_run: string;
  workflow_link: string;
}
interface RunState {
  run_id: string;
  task_id: string;
  name: string;
  summary: string;
  status: string;
  error: string;
  agent_id: string;
  members: string[];
  started_at: string | null;
  ended_at: string | null;
}
interface ServerState {
  session: { id: string; ended_at: string | null };
  agents: Record<string, AgentState>;
  groups: Record<string, { id: string; agents: string[] }>;
  workflows: Record<string, RunState>;
  dropped: { workflows: number };
  cursor: string;
}

/** GET /v1/state as the dashboard reads it: the server's projection of its current session. */
async function serverState(s: Served): Promise<ServerState> {
  const res = await fetch(`${s.origin}/v1/state`, { headers: { authorization: `Bearer ${s.token}` } });
  expect(res.status, 'GET /v1/state').toBe(200);
  const st = (await res.json()) as ServerState;
  expect(st.session.id, 'the served session is current').toBe(s.session);
  return st;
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

type LogEvent = { id: string; kind: string; agent?: { id: string }; payload?: Record<string, unknown> };

/** The session's event log as the store wrote it (one canonical event per line). */
function readLog(s: Served): LogEvent[] {
  const file = join(s.project, `.${NAME}`, 'sessions', s.session, 'events.jsonl');
  return readFileSync(file, 'utf8')
    .split('\n')
    .filter((l) => l !== '')
    .map((l) => JSON.parse(l) as LogEvent);
}

type Body = Record<string, unknown>;

/**
 * Posts a recorded hook payload as Claude Code's HTTP hook would (FR-10),
 * after `edit` changed the fields a scenario names. Returns the raw answer,
 * which must be 200 and an empty body or a JSON object (NFR-05).
 */
async function postHook(s: Served, fixture: string, edit?: (b: Body) => void): Promise<string> {
  const body = JSON.parse(readFileSync(join(HOOKS, `${fixture}.json`), 'utf8')) as Body;
  body.session_id = s.session;
  edit?.(body);
  const res = await fetch(`${s.origin}/v1/hooks/claude-code`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(body) });
  expect(res.status, `POST ${fixture}`).toBe(200);
  const text = await res.text();
  if (text !== '') expect(JSON.parse(text), `${fixture} answer is a JSON object`).toEqual(expect.any(Object));
  return text;
}

/** The recorded Workflow PostToolUse with its tool_response fields replaced. */
function workflowResult(out: Body, top: Body = {}): (b: Body) => void {
  return (b) => {
    const resp = b.tool_response as Body;
    Object.assign(resp, out);
    if (typeof out.workflowName === 'string') b.tool_input = { name: out.workflowName };
    Object.assign(b, top);
  };
}

// ---------------------------------------------------------------------- page

const runKey = (runId: string): string => `wf:${runId}`;
const items = (page: Page) => page.locator('[role="treeitem"]');
const runCards = (page: Page) => page.getByTestId('workflow-card');
const runCard = (page: Page, runId: string) => page.locator(`[data-testid="workflow-card"][data-run="${runId}"]`);
const agentCard = (page: Page, key: string) => page.locator(`[data-testid="agent-card"][data-key="${key}"]`);
const item = (page: Page, key: string) => page.locator(`[role="treeitem"][data-key="${key}"]`);

/** Opens the dashboard with the server's token and waits for exactly the cards `keys`, every wire drawn. */
async function openCanvas(page: Page, s: Served, keys: readonly string[]): Promise<void> {
  const res = await page.goto(s.url);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await expectCards(page, keys);
}

/** Exactly the cards `keys` are in the tree, and every wire has a path. */
async function expectCards(page: Page, keys: readonly string[]): Promise<void> {
  for (const k of keys) await expect(item(page, k), `card ${k}`).toBeVisible({ timeout: 15_000 });
  await expect(items(page)).toHaveCount(keys.length);
  await expect
    .poll(async () => (await readWires(page)).every((w) => w.len > 0), { message: 'every wire has a path', timeout: 10_000 })
    .toBe(true);
  await settle(page);
}

/** Whether the running band (crew-card-liveliness, the `::after` behind an activity line) is drawn. */
function bandShown(line: Locator): Promise<boolean> {
  return line.evaluate((p) => {
    const a = getComputedStyle(p, '::after');
    return a.display !== 'none' && a.content !== 'none' && a.backgroundImage.startsWith('linear-gradient(');
  });
}

/**
 * The contrast of an activity line's text on its card, and on the running band at its
 * strongest: the gradient's middle stop over the card background (FR-84). The canvas
 * paints and reads one pixel, so any colour syntax the browser computes is resolved.
 */
function bandContrast(line: Locator): Promise<{ text: string; card: string; peak: string; bare: number; banded: number }> {
  return line.evaluate((p) => {
    const card = p.closest('.sw-agent');
    if (card === null) throw new Error('the activity line is not on a card');
    const image = getComputedStyle(p, '::after').backgroundImage;
    // linear-gradient(<angle>, <edge>, <peak>, <edge>): split at the commas outside parentheses.
    const inner = image.slice(image.indexOf('(') + 1, image.lastIndexOf(')'));
    const parts: string[] = [];
    let depth = 0;
    let from = 0;
    for (let i = 0; i < inner.length; i++) {
      if (inner[i] === '(') depth++;
      else if (inner[i] === ')') depth--;
      else if (inner[i] === ',' && depth === 0) {
        parts.push(inner.slice(from, i).trim());
        from = i + 1;
      }
    }
    parts.push(inner.slice(from).trim());
    if (!image.startsWith('linear-gradient(') || parts.length !== 4) throw new Error(`unexpected band: ${image}`);
    const peak = parts[2]!;
    const ctx = Object.assign(document.createElement('canvas'), { width: 1, height: 1 }).getContext('2d', { willReadFrequently: true })!;
    const paint = (...layers: string[]): number[] => {
      ctx.clearRect(0, 0, 1, 1);
      for (const c of layers) {
        ctx.fillStyle = '#010203';
        ctx.fillStyle = c;
        if (ctx.fillStyle === '#010203') throw new Error(`the canvas cannot parse ${c}`);
        ctx.fillRect(0, 0, 1, 1);
      }
      const d = ctx.getImageData(0, 0, 1, 1).data;
      if (d[3] !== 255) throw new Error(`not opaque: ${layers.join(' over ')}`);
      return [d[0]!, d[1]!, d[2]!];
    };
    const lum = (rgb: number[]) =>
      rgb
        .map((v) => {
          const s = v / 255;
          return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
        })
        .reduce((sum, v, i) => sum + v * [0.2126, 0.7152, 0.0722][i]!, 0);
    const ratio = (a: number[], b: number[]) => {
      const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
      return (hi! + 0.05) / (lo! + 0.05);
    };
    const text = getComputedStyle(p).color;
    const bg = getComputedStyle(card).backgroundColor;
    const ink = paint(text);
    return { text, card: bg, peak, bare: ratio(ink, paint(bg)), banded: ratio(ink, paint(bg, peak)) };
  });
}

interface WireInfo {
  from: string;
  to: string;
  link: string;
  dashAttr: string | null;
  dash: string;
  len: number;
  /** Distance from the path's ends to the parent's bottom centre and the child's top centre, in CSS px. */
  startOff: number;
  endOff: number;
  stroke: string;
}

/** Every wire, its ends compared to the measured card boxes (agent and run cards alike). */
function readWires(page: Page): Promise<WireInfo[]> {
  return page.evaluate(() => {
    const cardEls = [...document.querySelectorAll<HTMLElement>('[role="treeitem"][data-key]')];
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
      const cs = getComputedStyle(p);
      return {
        from: p.dataset.from ?? '',
        to: p.dataset.to ?? '',
        link: p.dataset.link ?? '',
        dashAttr: p.getAttribute('stroke-dasharray'),
        dash: cs.strokeDasharray,
        len,
        startOff: len === 0 ? Infinity : dist(at(0), a === undefined ? null : { x: a.left + a.width / 2, y: a.bottom }),
        endOff: len === 0 ? Infinity : dist(at(1), b === undefined ? null : { x: b.left + b.width / 2, y: b.top }),
        stroke: cs.stroke,
      };
    });
  });
}

const joins = (w: WireInfo): boolean => w.len > 0 && w.startOff <= 1.5 && w.endOff <= 1.5;

/** The wires to `keys`, once settled, each from its parent card's bottom centre to the child's top centre. */
async function wiresTo(page: Page, keys: readonly string[]): Promise<WireInfo[]> {
  await settle(page);
  let last = (await readWires(page)).filter((w) => keys.includes(w.to));
  for (const deadline = Date.now() + 3_000; Date.now() < deadline && !(last.length === keys.length && last.every(joins)); ) {
    await page.waitForTimeout(100);
    last = (await readWires(page)).filter((w) => keys.includes(w.to));
  }
  expect(last.map((w) => w.to).sort(), 'one wire to each card').toEqual([...keys].sort());
  for (const w of last) {
    expect(w.stroke, `wire to ${w.to} has a stroke`).not.toBe('none');
    expect.soft(joins(w), `wire ${w.from} -> ${w.to} starts on the parent and ends on the child (${w.startOff.toFixed(1)}, ${w.endOff.toFixed(1)} px)`).toBe(true);
  }
  return last;
}

/** A dashed wire: the attribute and the computed dash pattern (FR-31, FR-37). */
function expectDashed(w: WireInfo): void {
  expect(w.dashAttr, `wire to ${w.to} has stroke-dasharray`).not.toBeNull();
  expect(w.dash, `computed stroke-dasharray of the wire to ${w.to}`).not.toBe('none');
}

function expectSolid(w: WireInfo): void {
  expect(w.dashAttr, `wire to ${w.to} has no stroke-dasharray`).toBeNull();
  expect(w.dash, `computed stroke-dasharray of the wire to ${w.to}`).toBe('none');
}

/** The status badge of a card: its word, its icon's markup, and whether both are shown. */
async function badgeOf(c: Locator): Promise<{ word: string; icon: string; status: string; wordShown: boolean }> {
  const b = c.locator('.sw-agent__state [data-testid="status-badge"]');
  await expect(b.locator('svg.sw-icon')).toBeVisible();
  return b.evaluate((el) => {
    const w = el.querySelector<HTMLElement>('.sw-status__word');
    const r = w?.getBoundingClientRect();
    const cs = w === null ? null : getComputedStyle(w);
    return {
      word: w?.textContent ?? '',
      icon: el.querySelector('svg')?.innerHTML ?? '',
      status: (el as HTMLElement).dataset.status ?? '',
      // The word is on screen, not only for assistive technology (never colour alone, FR-85).
      wordShown: r !== undefined && r.width > 1 && r.height > 1 && cs !== null && cs.visibility !== 'hidden' && cs.opacity !== '0',
    };
  });
}

/** Box of a card in viewport coordinates. */
const boxOf = async (l: Locator) => (await l.boundingBox())!;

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

async function arrowTo(page: Page, target: string, key = 'ArrowDown', max = 40): Promise<void> {
  for (let i = 0; i < max && (await focusedKey(page)) !== target; i++) await page.keyboard.press(key);
  expect(await focusedKey(page), `focus reached ${target} with ${key}`).toBe(target);
}

/**
 * Records, for every card and wire the moment it is inserted, its computed
 * animation and transition and the animations it runs, plus whether reduced
 * motion was preferred then (Reduced motion scenario).
 */
async function probeMotion(page: Page): Promise<void> {
  await page.addInitScript(() => {
    type Rec = { what: string; key: string; reduce: boolean; animationName: string; animationDuration: string; transitionDuration: string; anims: { name: string; duration: number }[] };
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
          name: (a as CSSAnimation).animationName ?? (a as CSSTransition).transitionProperty ?? '',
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
            else if (el.matches('[data-testid="workflow-card"]')) record(el, 'run');
            else if (el.matches('path[data-testid="wire"]')) record(el, 'wire');
          }
        }
      }
    }).observe(document, { subtree: true, childList: true });
  });
}

type MotionRec = { what: string; key: string; reduce: boolean; animationName: string; animationDuration: string; transitionDuration: string; anims: { name: string; duration: number }[] };
const motionOf = (page: Page, key: string) =>
  page.evaluate((k) => (window as unknown as { __motion: MotionRec[] }).__motion.filter((r) => r.key === k), key);

/** Durations in a computed list such as "0.18s, 0s" are all zero. */
const allZero = (list: string) => list.split(',').every((d) => parseFloat(d) === 0);

function expectStill(r: MotionRec): void {
  expect(r.reduce, `${r.what} ${r.key}: reduced motion preferred when inserted`).toBe(true);
  expect(allZero(r.animationDuration), `${r.what} ${r.key} animation-duration ${r.animationDuration}`).toBe(true);
  expect(allZero(r.transitionDuration), `${r.what} ${r.key} transition-duration ${r.transitionDuration}`).toBe(true);
  expect(r.anims.filter((a) => a.duration > 0), `${r.what} ${r.key} runs no timed animation`).toEqual([]);
}

const attach = (info: TestInfo, name: string, body: unknown) => info.attach(name, { body: JSON.stringify(body, null, 2), contentType: 'application/json' });

// The first lines of workflow-one-run: run review-changes running, three
// members linked by inference, none stopped yet (line 12 is the first stop).
const ONE_RUN_RUNNING = 11;
const ONE_RUN = 'wf_f0000001-aaa';
const ONE_MEMBERS = ['af0000000000000a1', 'af0000000000000a2', 'af0000000000000a3'];

// ------------------------------------------------------------------- tests

test('workflow-runs › Run launched', { tag: ['@FR-36'] }, async ({ page, step, scanView, serve }) => {
  const s = await serve(liveSession());
  await openCanvas(page, s, ['main']);

  await step('WHEN Claude Code reports a Workflow tool call whose result has status async_launched, run id wf_abc123 and workflow name review-changes', async () => {
    // As Claude Code sends it: the PreToolUse, then the PostToolUse with the run.
    const pre = await postHook(s, 'workflow-pre-tool-use', (b) => {
      b.tool_input = { name: 'review-changes' };
      b.tool_use_id = 'toolu_wf_abc123';
    });
    expect(pre, 'the Workflow PreToolUse is answered like any tool hook').toBe('{}');
    const post = await postHook(s, 'workflow-post-tool-use', workflowResult({ status: 'async_launched', runId: 'wf_abc123', workflowName: 'review-changes' }, { tool_use_id: 'toolu_wf_abc123' }));
    expect(post, 'the Workflow PostToolUse answer').toBe('{}');
  });

  await step('THEN the event log holds a workflow run event with run id wf_abc123, name review-changes and status launched', async () => {
    await untilState(s, 'the run is projected', (st) => Object.hasOwn(st.workflows, 'wf_abc123'));
    const runs = readLog(s).filter((e) => e.kind === 'workflow.run');
    expect(runs, 'one workflow.run event').toHaveLength(1);
    expect(runs[0]!.agent?.id).toBe('main');
    expect(runs[0]!.payload).toMatchObject({ run_id: 'wf_abc123', name: 'review-changes', status: 'launched', call_id: 'toolu_wf_abc123' });
    // Harness field names stay in the adapter: the log holds neutral keys only.
    expect(Object.keys(runs[0]!.payload ?? {}).filter((k) => /^(runId|taskId|workflowName|scriptPath|tool_response)$/.test(k))).toEqual([]);
  });

  await step('THEN GET /v1/state lists one workflow run with that name and status running', async () => {
    const st = await serverState(s);
    expect(Object.keys(st.workflows)).toEqual(['wf_abc123']);
    expect(st.workflows.wf_abc123).toMatchObject({ run_id: 'wf_abc123', name: 'review-changes', status: 'running', agent_id: 'main', members: [], ended_at: null });
  });

  await step('THEN the canvas shows the run card under the orchestrator, reading review-changes and Running with its icon', async () => {
    await expectCards(page, ['main', runKey('wf_abc123')]);
    const c = runCard(page, 'wf_abc123');
    await expect(c.getByTestId('workflow-name')).toHaveText('review-changes');
    await expect(c.locator('.sw-agent__meta')).toHaveText(msg('workflow.label'));
    expect(await badgeOf(c)).toMatchObject({ word: msg('status.running'), status: 'running', wordShown: true });
    await expect(c.getByTestId('workflow-members')).toHaveText(agentsText(0));
    await expect(c).toHaveAttribute('aria-level', '2');
    const [w] = await wiresTo(page, [runKey('wf_abc123')]);
    expect(w).toMatchObject({ from: 'main', link: 'explicit' });
    expectSolid(w!);
    await scanView('run launched');
  });
});

test('workflow-runs › Script fails its check', { tag: ['@FR-36'] }, async ({ page, step, scanView, serve }) => {
  const s = await serve(liveSession());
  await openCanvas(page, s, ['main']);
  const error = 'SyntaxError: Unexpected token (3:14)';

  await step('WHEN the Workflow tool result has status async_launched and a non-empty error', async () => {
    await postHook(s, 'workflow-post-tool-use', workflowResult({ status: 'async_launched', runId: 'wf_check01', workflowName: 'broken-check', error }, { tool_use_id: 'toolu_wf_check01' }));
    // A sub-agent that starts afterwards: a run that failed at launch is not in flight, so it gets no member.
    await postHook(s, 'workflow-subagent-start', (b) => {
      b.agent_id = 'aafterfail01';
    });
    await untilState(s, 'the run and the later agent are projected', (st) => Object.hasOwn(st.workflows, 'wf_check01') && Object.hasOwn(st.agents, 'aafterfail01'));
  });

  await step('THEN the projection shows that run with status failed and no member agents', async () => {
    const st = await serverState(s);
    expect(st.workflows.wf_check01).toMatchObject({ name: 'broken-check', status: 'failed', error, members: [] });
    expect(st.workflows.wf_check01!.ended_at, 'a failed run has its end time').not.toBeNull();
    expect(st.agents.aafterfail01).toMatchObject({ workflow_run: '', workflow_link: '' });

    await expectCards(page, ['main', runKey('wf_check01'), 'aafterfail01']);
    const c = runCard(page, 'wf_check01');
    expect(await badgeOf(c)).toMatchObject({ word: msg('status.failed'), status: 'failed', wordShown: true });
    await expect(c.getByTestId('workflow-members')).toHaveText(agentsText(0));
    await expect(c.getByTestId('workflow-error')).toHaveText(error);
    // No card hangs under the run; the later agent hangs under the orchestrator.
    const ws = await readWires(page);
    expect(ws.filter((w) => w.from === runKey('wf_check01')), 'no member wire').toEqual([]);
    expect(ws.find((w) => w.to === 'aafterfail01')).toMatchObject({ from: 'main' });
    await scanView('script failed its check');
  });
});

test('workflow-runs › Unknown harness fields', { tag: ['@FR-36', '@NFR-07'] }, async ({ page, step, scanView, serve }) => {
  const s = await serve(liveSession());
  await openCanvas(page, s, ['main']);
  const answers: Record<string, string> = {};

  await step('WHEN the Workflow tool result carries fields the adapter does not know', async () => {
    // The control: the same result without unknown fields.
    answers.plain = await postHook(s, 'workflow-post-tool-use', workflowResult({ runId: 'wf_plain01', workflowName: 'plain-fields' }, { tool_use_id: 'toolu_wf_plain01' }));
    answers.unknown = await postHook(
      s,
      'workflow-post-tool-use',
      workflowResult(
        { runId: 'wf_future01', workflowName: 'future-fields', phaseCount: 3, retryPolicy: { attempts: 2, backoff: [1, 2] }, launchedFrom: 'cli', taskType: 'remote_workflow_v2' },
        { tool_use_id: 'toolu_wf_future01', workflow_phase: 'scout', hook_schema: 2 },
      ),
    );
  });

  await step('THEN the run is still recorded from the known fields and the hook response is unchanged', async () => {
    expect(answers.unknown, 'answer with unknown fields').toBe(answers.plain);
    expect(answers.unknown).toBe('{}');
    const st = await untilState(s, 'both runs are projected', (x) => Object.hasOwn(x.workflows, 'wf_future01') && Object.hasOwn(x.workflows, 'wf_plain01'));
    expect(st.workflows.wf_future01).toMatchObject({ name: 'future-fields', status: 'running', task_id: 'w3291yoy5', agent_id: 'main' });
    const ev = readLog(s).find((e) => e.kind === 'workflow.run' && e.payload?.run_id === 'wf_future01');
    expect(Object.keys(ev?.payload ?? {}).sort(), 'only known fields are mapped').toEqual(['call_id', 'name', 'run_id', 'script_path', 'status', 'summary', 'task_id']);

    await expectCards(page, ['main', runKey('wf_plain01'), runKey('wf_future01')]);
    const c = runCard(page, 'wf_future01');
    await expect(c.getByTestId('workflow-name')).toHaveText('future-fields');
    expect(await badgeOf(c)).toMatchObject({ word: msg('status.running'), status: 'running' });
    await scanView('run with unknown harness fields');
  });
});

test('workflow-runs › Run reported finished', { tag: ['@FR-36', '@FR-34'] }, async ({ page, step, scanView, serve }) => {
  const s = await serve(liveSession());
  // The recorded run as Claude Code reported it: launched, then still listed by Stop.
  await postHook(s, 'workflow-post-tool-use');
  await postHook(s, 'workflow-stop-background-tasks');
  const before = await untilState(s, 'the recorded run is running', (st) => st.workflows[REC_RUN]?.status === 'running');
  expect(before.workflows[REC_RUN]).toMatchObject({ name: REC_NAME, ended_at: null });
  await openCanvas(page, s, ['main', runKey(REC_RUN)]);
  expect(await badgeOf(runCard(page, REC_RUN))).toMatchObject({ word: msg('status.running') });

  await step("WHEN a later hook reports the run's background task as completed", async () => {
    // The task notification Claude Code delivers when the run ends (<status>completed</status>).
    await postHook(s, 'workflow-user-prompt-submit-task-notification');
  });

  await step("THEN the run's status becomes done and its end time is set", async () => {
    const st = await untilState(s, 'the run is done', (x) => x.workflows[REC_RUN]?.status === 'done');
    const run = st.workflows[REC_RUN]!;
    expect(run.ended_at, 'end time').not.toBeNull();
    expect(Date.parse(run.ended_at!)).toBeGreaterThanOrEqual(Date.parse(run.started_at!));
    const done = readLog(s).filter((e) => e.kind === 'workflow.run' && e.payload?.status === 'done');
    expect(done, 'one derived done event').toHaveLength(1);
    // The open page follows the stream: the card now reads Done.
    const c = runCard(page, REC_RUN);
    await expect(c).toHaveAttribute('data-status', 'done');
    expect(await badgeOf(c)).toMatchObject({ word: msg('status.done'), status: 'done', wordShown: true });
    await expect(page.getByTestId('crew-announce')).toContainText(fill('crew.announce', { name: REC_NAME, status: msg('status.done') }));
    await scanView('run reported finished');
  });
});

test('workflow-runs › No end signal', { tag: ['@FR-36', '@FR-34'] }, async ({ page, step, scanView, serve }) => {
  const log = golden('workflow-no-end-signal');
  const s = await serve(log);
  const RUN = 'wf_f4000001-end';

  await step('WHEN the session ends while the run is still running and no end signal arrived', async () => {
    const kinds = log.events.map((e) => String(e.kind));
    expect(kinds[kinds.length - 1]).toBe('session.end');
    const statuses = log.events.filter((e) => e.kind === 'workflow.run').map((e) => (e.payload as Body).status);
    expect(statuses, 'the run was launched and nothing reported its end').toEqual(['launched']);
    const st = await serverState(s);
    expect(st.session.ended_at).not.toBeNull();
    await openCanvas(page, s, ['main', runKey(RUN), 'af4000000000000e1']);
  });

  await step("THEN the run's status becomes unknown, not done", async () => {
    const st = await serverState(s);
    expect(st.workflows[RUN]).toMatchObject({ name: 'long-run', status: 'unknown', ended_at: null });
    const c = runCard(page, RUN);
    const b = await badgeOf(c);
    expect(b).toMatchObject({ word: msg('status.unknown'), status: 'unknown', wordShown: true });
    expect(b.word).not.toBe(msg('status.done'));
    await expect(c).toHaveAttribute('data-status', 'unknown');
    // Its own icon: not the done or running one (a question mark in a circle).
    expect(b.icon).toContain('<circle');
    await scanView('run with no end signal');
  });
});

test('workflow-runs › One run in flight', { tag: ['@FR-37', '@FR-31'] }, async ({ page, step, scanView, serve }) => {
  // Up to the first member's first tool call: one run running, no Agent call pending.
  const s = await serve(golden('workflow-one-run', 7));
  const A1 = ONE_MEMBERS[0]!;

  await step('WHEN one workflow run is running in the session, no Agent call is pending, and a sub-agent starts', async () => {
    const st = await serverState(s);
    expect(Object.values(st.workflows).map((w) => `${w.run_id}:${w.status}`)).toEqual([`${ONE_RUN}:running`]);
    expect(Object.keys(st.agents).sort()).toEqual([A1, 'main']);
    expect(st.agents[A1]).toMatchObject({ type: 'workflow-subagent', parent_source: 'unknown' });
    await openCanvas(page, s, ['main', runKey(ONE_RUN), A1]);
  });

  await step('THEN the projection lists that agent as a member of the run with link source inferred', async () => {
    const st = await serverState(s);
    expect(st.workflows[ONE_RUN]!.members).toEqual([A1]);
    expect(st.agents[A1]).toMatchObject({ workflow_run: ONE_RUN, workflow_link: 'inferred' });
    // On the canvas: the agent hangs under the run card by a dashed wire.
    const [w] = await wiresTo(page, [A1]);
    expect(w).toMatchObject({ from: runKey(ONE_RUN), link: 'inferred' });
    expectDashed(w!);
    await expect(runCard(page, ONE_RUN).getByTestId('workflow-members')).toHaveText(agentsText(1));
    await expect(agentCard(page, A1)).toHaveAttribute('aria-level', '3');
    await scanView('one run in flight, inferred member');
  });
});

test('workflow-runs › Two runs in flight', { tag: ['@FR-37', '@FR-31'] }, async ({ page, step, scanView, serve }) => {
  // Up to the two spawns, before either agent stops (its stop would name its run).
  const s = await serve(golden('workflow-two-runs', 10));
  const C1 = 'af2000000000000c1';
  const C2 = 'af2000000000000c2';
  let keys: string[] = [];

  await step('WHEN two workflow runs are running in the same session and a sub-agent starts with no field naming either run', async () => {
    const st = await serverState(s);
    expect(Object.values(st.workflows).map((w) => `${w.name}:${w.status}`).sort()).toEqual(['report:running', 'scout:running']);
    expect(Object.keys(st.agents).sort()).toEqual([C1, C2, 'main']);
    // The two agents are one role (FR-32), shown as one run group card when grouped.
    const cardOf = (id: string) => {
      const g = st.agents[id]!.group;
      return g !== '' && st.groups[g]?.agents.includes(id) ? g : id;
    };
    keys = [...new Set([cardOf(C1), cardOf(C2)])];
    // A run group of two draws one sub-card per run under its head, each a tree item (crew-card-liveliness, ADR-077).
    const runs = keys.length === 1 ? [C1, C2].map((id) => `run:${id}`) : [];
    await openCanvas(page, s, ['main', runKey('wf_f2000001-one'), runKey('wf_f2000002-two'), ...keys, ...runs]);
  });

  await step('THEN the agent is not linked to either run and appears as an ordinary sub-agent', async () => {
    const st = await serverState(s);
    for (const id of [C1, C2]) expect(st.agents[id], id).toMatchObject({ workflow_run: '', workflow_link: '' });
    for (const w of Object.values(st.workflows)) expect(w.members, w.name).toEqual([]);
    for (const r of ['wf_f2000001-one', 'wf_f2000002-two']) await expect(runCard(page, r).getByTestId('workflow-members')).toHaveText(agentsText(0));
    const ws = await readWires(page);
    expect(ws.filter((w) => w.from.startsWith('wf:')), 'no wire hangs from a run card').toEqual([]);
    for (const k of keys) {
      await expect(agentCard(page, k), `${k} is an agent card`).toBeVisible();
      expect(ws.find((w) => w.to === k), `${k} hangs from the orchestrator`).toMatchObject({ from: 'main' });
    }
    await scanView('two runs in flight, agents not linked');
  });
});

test('workflow-runs › Agent spawned by an Agent call during a run', { tag: ['@FR-37', '@FR-31'] }, async ({ page, step, scanView, serve }) => {
  // Up to both agents' first tool calls, while the run is still running.
  const log = golden('workflow-beside-agent', 10);
  const s = await serve(log);
  const RUN = 'wf_f3000001-mix';
  const D1 = 'af3000000000000d1';
  const D2 = 'af3000000000000d2';

  await step("WHEN a workflow run is running and the orchestrator's pending Agent call explains the next sub-agent", async () => {
    const calls = log.events.filter((e) => e.kind === 'tool.pre' && (e.payload as Body).tool === 'Agent');
    expect(calls, 'one Agent call').toHaveLength(1);
    expect(log.events.findIndex((e) => e.kind === 'agent.spawn')).toBeGreaterThan(log.events.indexOf(calls[0]!));
    const st = await serverState(s);
    expect(st.workflows[RUN]).toMatchObject({ status: 'running' });
    await openCanvas(page, s, ['main', runKey(RUN), D1, D2]);
  });

  await step("THEN that agent is linked to its Agent call's parent, not to the run", async () => {
    const st = await serverState(s);
    expect(st.agents[D1]).toMatchObject({ type: 'general-purpose', parent_id: 'main', parent_source: 'inferred', workflow_run: '', workflow_link: '' });
    expect(st.workflows[RUN]!.members, 'the run has only the workflow agent').toEqual([D2]);
    const ws = await wiresTo(page, [D1, D2]);
    expect(ws.find((w) => w.to === D1)).toMatchObject({ from: 'main', link: 'inferred' });
    // The control: the workflow agent hangs under the run.
    expect(ws.find((w) => w.to === D2)).toMatchObject({ from: runKey(RUN), link: 'inferred' });
    await expect(runCard(page, RUN).getByTestId('workflow-members')).toHaveText(agentsText(1));
    await scanView('agent call beside a run');
  });
});

test('workflow-runs › Running run with three members', { tag: ['@FR-36', '@FR-37', '@FR-30', '@FR-85', '@motion'] }, async ({ page, step, scanView, serve }, info) => {
  await probeMotion(page);
  const s = await serve(golden('workflow-one-run', ONE_RUN_RUNNING));

  await step('WHEN the projection holds a running workflow run review-changes with three member agents', async () => {
    const st = await serverState(s);
    expect(st.workflows[ONE_RUN]).toMatchObject({ name: 'review-changes', status: 'running', members: ONE_MEMBERS });
    await openCanvas(page, s, ['main', runKey(ONE_RUN), ...ONE_MEMBERS]);
  });

  await step('THEN the canvas shows a group card reading review-changes, the word Running with its icon, 3 agents, and three agent cards under it', async () => {
    const c = runCard(page, ONE_RUN);
    await expect(runCards(page)).toHaveCount(1);
    await expect(c.getByTestId('workflow-name')).toHaveText('review-changes');
    expect(await badgeOf(c)).toMatchObject({ word: msg('status.running'), status: 'running', wordShown: true });
    await expect(c.getByTestId('workflow-members')).toHaveText('3 agents');
    await expect(c).toHaveAttribute('aria-level', '2');
    await expect(c).toHaveAttribute('aria-expanded', 'true');
    const rb = await boxOf(c);
    for (const id of ONE_MEMBERS) {
      const m = agentCard(page, id);
      await expect(m).toBeVisible();
      await expect(m).toHaveAttribute('aria-level', '3');
      expect((await boxOf(m)).y, `${id} is below the run card`).toBeGreaterThan(rb.y + rb.height);
    }
    const ws = await wiresTo(page, ONE_MEMBERS);
    for (const w of ws) {
      expect(w).toMatchObject({ from: runKey(ONE_RUN), link: 'inferred' });
      expectDashed(w);
    }
    // Cards appear with motion unless the context prefers reduced motion (the @motion project).
    const reduce = await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches);
    const first = [...(await motionOf(page, runKey(ONE_RUN))), ...(await motionOf(page, ONE_MEMBERS[0]!))];
    await attach(info, 'motion at first paint', { reduce, first });
    expect(first.filter((r) => r.what === 'run').length, 'the probe saw the run card inserted').toBeGreaterThan(0);
    for (const r of first) {
      if (reduce) expectStill(r);
      else if (r.what === 'run' || r.what === 'card') {
        expect(r.animationName, `${r.what} ${r.key}`).toBe('sw-agent-in');
        expect(parseFloat(r.animationDuration)).toBeGreaterThan(0);
      }
    }
    await scanView('running run with three members');
    // The run card's own text sits on its opaque background, so axe decides its
    // contrast (not "incomplete" as on the canvas gradient), and it passes (FR-84).
    // crew-card-liveliness (design §2, "Band"): while the run is running and motion is
    // allowed, a light band (a ::after pseudo-element) sweeps behind its activity line,
    // so axe cannot decide that one line. Its contrast is measured below on the card and
    // on the band at its strongest; web/scripts/tokens.test.mjs ("running band contrast")
    // covers every accent in both themes. Under reduced motion the band is not drawn.
    const own = await new AxeBuilder({ page }).include('[data-testid="workflow-card"]').withRules(['color-contrast']).analyze();
    await attach(info, 'run card contrast', { passes: own.passes.map((r) => r.nodes.length), incomplete: own.incomplete, violations: own.violations });
    expect(own.violations, 'run card contrast violations').toEqual([]);
    const act = c.locator(':scope > .sw-agent__act');
    await expect(act).toHaveCount(1);
    expect(await bandShown(act), 'the running band behind the activity line').toBe(!reduce);
    const undecided = own.incomplete.flatMap((r) => r.nodes.map((n) => ({ rule: r.id, html: n.html, why: n.any.map((x) => x.message).join(' | ') })));
    expect(undecided, 'run card contrast undecided').toEqual(
      reduce ? [] : [{ rule: 'color-contrast', html: expect.stringMatching(/^<p class="sw-agent__act">/), why: expect.stringContaining('pseudo element') }],
    );
    if (!reduce) {
      const band = await bandContrast(act);
      await attach(info, 'activity line contrast under the band', band);
      expect(band.bare, 'activity text on the card').toBeGreaterThanOrEqual(4.5);
      expect(band.banded, 'activity text on the band at its strongest').toBeGreaterThanOrEqual(4.5);
    }
    expect(own.passes.map((r) => r.id)).toContain('color-contrast');
  });
});

test('workflow-runs › Failed run', { tag: ['@FR-36', '@FR-85'] }, async ({ page, step, scanView, serve }, info) => {
  const s = await serve(golden('workflow-failed-run'));
  const BAD = 'wf_f1000001-bad'; // failed its check at launch
  const THROW = 'wf_f1000002-thr'; // ran one agent, then failed

  await step("WHEN a workflow run's status is failed", async () => {
    const st = await serverState(s);
    expect(st.workflows[BAD]).toMatchObject({ name: 'broken-check', status: 'failed', members: [] });
    expect(st.workflows[THROW]).toMatchObject({ name: 'runtime-throw', status: 'failed', members: ['af1000000000000b1'] });
    await openCanvas(page, s, ['main', runKey(BAD), runKey(THROW), 'af1000000000000b1']);
  });

  await step('THEN its group card shows the word Failed with its icon, never colour alone', async () => {
    const icons: string[] = [];
    for (const [r, n] of [[BAD, 0], [THROW, 1]] as const) {
      const c = runCard(page, r);
      const b = await badgeOf(c);
      expect(b, r).toMatchObject({ word: msg('status.failed'), status: 'failed', wordShown: true });
      icons.push(b.icon);
      await expect(c.getByTestId('workflow-members')).toHaveText(agentsText(n));
    }
    expect(icons[0], 'one failed icon').toBe(icons[1]);
    // The failed icon is its own shape: not the done icon of the member card beside it.
    const member = await badgeOf(agentCard(page, 'af1000000000000b1'));
    expect(member.status).toBe('done');
    expect(icons[0]).not.toBe(member.icon);
    // The member hangs under its run by a solid wire: the harness named the run (explicit).
    const [w] = await wiresTo(page, ['af1000000000000b1']);
    expect(w).toMatchObject({ from: runKey(THROW), link: 'explicit' });
    expectSolid(w!);
    await attach(info, 'failed icons', { run: icons[0], member: member.icon });
    await scanView('failed runs');
  });
});

test('workflow-runs › Keyboard expand', { tag: ['@FR-84', '@NFR-09', '@FR-36'] }, async ({ page, step, scanView, serve }) => {
  const s = await serve(golden('workflow-one-run', ONE_RUN_RUNNING));
  const KEY = runKey(ONE_RUN);
  await openCanvas(page, s, ['main', KEY, ...ONE_MEMBERS]);
  const c = runCard(page, ONE_RUN);

  await step('WHEN a viewer tabs to a workflow group card and presses Enter', async () => {
    await tabIntoTree(page);
    await arrowTo(page, KEY);
    await expect(c).toBeFocused();
    await expect(c).toHaveAttribute('aria-expanded', 'true');
    await page.keyboard.press('Enter');
  });

  await step('THEN the card toggles between showing and hiding its member cards, and focus stays on the card', async () => {
    // Hidden: no member card and no wire to one; the count still says how many there are.
    for (const id of ONE_MEMBERS) await expect(agentCard(page, id)).toHaveCount(0);
    await expect(c).toHaveAttribute('aria-expanded', 'false');
    await expect(c).toBeFocused();
    await expect(c.getByTestId('workflow-members')).toHaveText('3 agents');
    expect((await readWires(page)).filter((w) => w.from === KEY)).toEqual([]);
    await scanView('run collapsed by keyboard');

    // Enter again: shown, focus still on the card.
    await page.keyboard.press('Enter');
    await expectCards(page, ['main', KEY, ...ONE_MEMBERS]);
    await expect(c).toHaveAttribute('aria-expanded', 'true');
    await expect(c).toBeFocused();
    await wiresTo(page, ONE_MEMBERS);

    // Space does the same, and the tree's arrow keys still move from the card.
    await page.keyboard.press('Space');
    await expect(c).toHaveAttribute('aria-expanded', 'false');
    await expect(c).toBeFocused();
    await page.keyboard.press('Space');
    await expect(c).toHaveAttribute('aria-expanded', 'true');
    await page.keyboard.press('ArrowRight');
    expect(await focusedKey(page), 'ArrowRight moves to the first member').toBe(ONE_MEMBERS[0]);
    await page.keyboard.press('ArrowLeft');
    expect(await focusedKey(page), 'ArrowLeft returns to the run card').toBe(KEY);
    await scanView('run expanded by keyboard');
  });
});

test('workflow-runs › Reduced motion', { tag: ['@NFR-09', '@FR-84', '@motion'] }, async ({ page, step, scanView, serve }, info) => {
  await probeMotion(page);
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  const s = await serve(liveSession());
  await openCanvas(page, s, ['main']);

  await step('control: with motion allowed, a run card and a member card that join animate', async () => {
    await postHook(s, 'workflow-post-tool-use');
    await expect(runCard(page, REC_RUN)).toBeVisible();
    await postHook(s, 'workflow-subagent-start', (b) => {
      b.agent_id = 'amotionctl01';
    });
    await expect(agentCard(page, 'amotionctl01')).toBeVisible();
    const st = await untilState(s, 'the control agent is a member', (x) => x.agents.amotionctl01?.workflow_run === REC_RUN);
    expect(st.agents.amotionctl01!.workflow_link).toBe('inferred');
    const recs = [...(await motionOf(page, runKey(REC_RUN))), ...(await motionOf(page, 'amotionctl01'))];
    await attach(info, 'motion allowed', recs);
    const run = recs.find((r) => r.what === 'run')!;
    const card = recs.find((r) => r.what === 'card')!;
    expect(run).toMatchObject({ reduce: false, animationName: 'sw-agent-in' });
    expect(card).toMatchObject({ reduce: false, animationName: 'sw-agent-in' });
    expect(card.anims.some((a) => a.name === 'sw-agent-in' && a.duration > 0), 'the member card animates').toBe(true);
  });

  await step('WHEN prefers-reduced-motion: reduce is set and a new member agent joins a run', async () => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(true);
    await postHook(s, 'workflow-subagent-start', (b) => {
      b.agent_id = 'amotionred01';
    });
    await expect(agentCard(page, 'amotionred01')).toBeVisible();
    await untilState(s, 'the new agent is a member', (x) => x.agents.amotionred01?.workflow_run === REC_RUN);
    await expect
      .poll(async () => {
        const w = (await readWires(page)).find((x) => x.to === 'amotionred01');
        return w !== undefined && joins(w);
      }, { message: 'the new wire joins the run card to the new member', timeout: 10_000 })
      .toBe(true);
  });

  await step('THEN the member card appears without animation', async () => {
    const recs = await motionOf(page, 'amotionred01');
    await attach(info, 'reduced motion', recs);
    expect(recs.map((r) => r.what).sort()).toEqual(['card', 'wire']);
    for (const r of recs) expectStill(r);
    const running = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === 'running').length);
    expect(running, 'nothing on the page is animating').toBe(0);
    const w = (await readWires(page)).find((x) => x.to === 'amotionred01')!;
    expect(w).toMatchObject({ from: runKey(REC_RUN), link: 'inferred' });
    await expect(runCard(page, REC_RUN).getByTestId('workflow-members')).toHaveText(agentsText(2));
    await scanView('reduced motion, new member');
  });
});

test('workflow-runs › Markup in a workflow name', { tag: ['@SEC-09'] }, async ({ page, step, scanView, serve, requests }) => {
  const markup = '<img src=x onerror=alert(1)>';
  const dialogs: string[] = [];
  page.on('dialog', (d) => {
    dialogs.push(`${d.type()}: ${d.message()}`);
    void d.dismiss();
  });
  const s = await serve(liveSession());
  await openCanvas(page, s, ['main']);
  const before = await page.evaluate(() => ({ img: document.images.length, script: document.scripts.length }));

  await step(`WHEN a workflow run's name is ${markup}`, async () => {
    await postHook(s, 'workflow-post-tool-use', workflowResult({ runId: 'wf_markup01', workflowName: markup }, { tool_use_id: 'toolu_wf_markup01' }));
    await untilState(s, 'the projection holds the markup as the name', (st) => st.workflows.wf_markup01?.name === markup);
  });

  await step('THEN the group card shows those characters literally and no element is created', async () => {
    const name = runCard(page, 'wf_markup01').getByTestId('workflow-name');
    await expect(name).toHaveText(markup);
    expect(await name.evaluate((el) => el.childElementCount)).toBe(0);
    expect(await name.evaluate((el) => el.innerHTML)).toBe('&lt;img src=x onerror=alert(1)&gt;');
    await settle(page);
    const after = await page.evaluate(() => ({
      img: document.images.length,
      script: document.scripts.length,
      handlers: document.querySelectorAll('[onerror], [onload], [onclick]').length,
    }));
    expect(after).toEqual({ ...before, handlers: 0 });
    expect(dialogs, 'no script ran (an alert opens a dialog)').toEqual([]);
    expect(requests.filter((u) => /\/x(\?|$)/.test(new URL(u).pathname + new URL(u).search)), 'no image was fetched').toEqual([]);
    await scanView('markup name shown as text');
  });

  await step("THEN a run's summary and error message with markup are text too (requirement: names, summaries and errors)", async () => {
    const summary = '<b>bold?</b> <script>window.__pwned = 1</script>';
    const error = '<img src=y onerror="window.__pwned = 2">';
    await postHook(s, 'workflow-post-tool-use', workflowResult({ runId: 'wf_markup02', workflowName: 'markup-text', summary, error }, { tool_use_id: 'toolu_wf_markup02' }));
    await untilState(s, 'the failed run is projected', (st) => st.workflows.wf_markup02?.status === 'failed');
    const c = runCard(page, 'wf_markup02');
    await expect(c.locator('p.sw-agent__act').first()).toHaveText(summary);
    await expect(c.getByTestId('workflow-error')).toHaveText(error);
    for (const el of [c.locator('p.sw-agent__act').first(), c.getByTestId('workflow-error')]) expect(await el.evaluate((e) => e.childElementCount)).toBe(0);
    await settle(page);
    const after = await page.evaluate(() => ({
      img: document.images.length,
      script: document.scripts.length,
      bold: document.querySelectorAll('.sw-wfrun b:not([data-testid])').length,
      pwned: (window as unknown as { __pwned?: number }).__pwned ?? null,
    }));
    expect(after).toEqual({ ...before, bold: 0, pwned: null });
    expect(dialogs).toEqual([]);
    expect(requests.filter((u) => /\/y(\?|$)/.test(new URL(u).pathname + new URL(u).search)), 'no image was fetched').toEqual([]);
    await scanView('markup summary and error shown as text');
  });
});
