// Browser check for OpenSpec change crew-card-liveliness (crew-canvas delta;
// FR-30, FR-32, FR-34, FR-35, FR-82, FR-84, FR-85, NFR-09, SEC-09; ADR-077)
// against the real binary: `specwave demo` and twelve `specwave replay` servers
// on a clean machine (global setup crew-card-liveliness.setup.ts: `--port 0`,
// never 4777, a scratch project directory that must stay empty). One test per
// scenario of openspec/changes/crew-card-liveliness/specs/crew-canvas/spec.md,
// titled "crew-canvas › <scenario>"; each WHEN/THEN is a step with a full-page
// screenshot, and every view has an axe scan with no serious or critical
// finding (FR-84). Every non-loopback request is blocked and fails the run
// (NFR-10). The "Redacted export" test runs the real `export` command and opens
// the page from file:// with networking off.
//
// Data: generated recordings (support/liveliness-recordings.ts and
// runGroupSession in support/crew-sessions.ts: fixed ULIDs and timestamps, no
// wall clock), the golden sessions run-groups, files-touched, and fanout-20,
// and the bundled demo, whose log the real adapter wrote from raw hook payloads
// (TestDemoSession). A WHEN step reads its condition from the recording and
// from the serving binary's GET /v1/state, the Go fold of the same bytes.
// Expected card text is a literal from the delta spec ("3/10 change tasks",
// "5 running · 1 blocked · 7 agents", ...) wherever the spec gives one.
//
// Not in e2e:
// - state-projection "Distinct files in order", "Failed and pending writes add
//   nothing", "Capture off", "List is bounded", "Older log", "Golden parity":
//   no view of their own. Go: internal/project TestAgentFiles,
//   TestAgentFilesCap, TestOlderLogFilesEmpty, TestFilesTouchedGolden_FR30,
//   TestGoldenSessions/files-touched; TypeScript: web/src/state/store.test.ts
//   ("files touched (ADR-077)"), parity.test.ts, replay.test.ts,
//   exported.test.ts. What reaches a card is checked here: "Three files
//   written" and "Full list" replay files-touched with the real binary and
//   compare every card with files-touched.state.json.
// - claude-code-adapter "Edit names its file", "Notebook edit", "Capture off",
//   "Other tools", "Hook response unchanged": hook payloads and a hook response,
//   no view. Go: internal/adapter/claudecode TestFileKeyOnWrites,
//   TestFileKeyCaptureOff, TestNoFileKeyOnOtherTools; internal/api
//   TestHookFileToolResponseUnchanged, TestFileToolHooksFailOpen_NFR05. The
//   demo's cards (adapter-written `file` keys) are checked in "Three files
//   written".
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Browser, Locator, Page, TestInfo } from '@playwright/test';
import { apply, emptyState } from '../../src/state/store';
import type { CrewEvent } from '../../src/state/types';
import { CHANGE, RUN_ROLE, runAgentId } from '../support/crew-sessions';
import { dataBlock, fileUrl, makeProject, runExport, test as exportTest } from '../support/export';
import { expect, settle, test } from '../support/fixtures';
import { CHILD, EIGHT_RUNS, FANOUT, FILES, LONG_BRIEF, manyFile, MESSAGES, MOTION, RECORDINGS, TASKS, THREE, WORKFLOW, type RecordingName } from '../support/liveliness-recordings';
import { readEvents, SESSIONS } from '../support/replay';
import { repoRoot } from '../support/server';

// ------------------------------------------------------------------ catalogs

type Lang = 'en' | 'id';
type Catalog = Record<string, string>;
const load = (lang: Lang): Catalog => JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', `${lang}.json`), 'utf8')) as Catalog;
const catalogs: Record<Lang, Catalog> = { en: load('en'), id: load('id') };
const word = (lang: Lang, k: string): string => {
  const v = catalogs[lang][k];
  if (v === undefined) throw new Error(`missing i18n key ${k} in ${lang}`);
  return v;
};
const msg = (k: string): string => word('en', k);
/** word(lang, k) with each {name} filled, as the components' fmt() does. */
const fill = (lang: Lang, k: string, vars: Record<string, string | number>): string =>
  word(lang, k).replace(/\{(\w+)\}/g, (m, n: string) => (Object.hasOwn(vars, n) ? String(vars[n]) : m));

const ORCHESTRATOR = 'Orchestrator';
/** The shapes inside each status icon (web/src/components/StatusBadge.tsx), as literals: a status is read without colour (FR-85). */
const ICON: Record<'running' | 'paused' | 'blocked' | 'done', string> = {
  running: 'M8 5.5v13l10-6.5z',
  paused: 'M9 6v12M15 6v12',
  blocked: 'M9.5 9.5v5M14.5 9.5v5',
  done: 'M8.5 12.5l2.5 2.5 4.5-5',
};

// ------------------------------------------------------------------- servers

type Golden = 'DEMO' | 'RUNGROUPS' | 'FILESGOLD' | 'FANOUT20';
type Name = Golden | RecordingName;
const GOLDEN: Record<Golden, string> = { DEMO: 'demo', RUNGROUPS: 'run-groups', FILESGOLD: 'files-touched', FANOUT20: 'fanout-20' };

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; run through e2e/playwright.crew-card-liveliness.config.ts`);
  return v;
}
const server = (n: Name) => ({ base: env(`SW_E2E_CCL_${n}_BASE`), token: env(`SW_E2E_CCL_${n}_TOKEN`) });
const isGolden = (n: Name): n is Golden => Object.hasOwn(GOLDEN, n);
/** The file a server plays: the demo binary embeds testdata/sessions/demo.events.jsonl (TestEmbeddedLogEqualsGoldenLog). */
const fileOf = (n: Name): string => (isGolden(n) ? join(SESSIONS, `${GOLDEN[n]}.events.jsonl`) : join(env('SW_E2E_CCL_RECORDINGS'), RECORDINGS[n].file));

type Ev = ReturnType<typeof readEvents>[number] & { change_id?: string; agent?: { id: string; type?: string; parent_id?: string } };
const recording = (n: Name): Ev[] => readEvents(fileOf(n)) as Ev[];

interface AgentState {
  id: string;
  type: string;
  status: string;
  paused: boolean;
  activity: string;
  runs: number;
  group: string;
  change_id: string;
  parent_id: string;
  workflow_run: string;
  files: string[];
}
interface ServerState {
  agents: Record<string, AgentState>;
  groups: Record<string, { id: string; agents: string[]; runs: number; latest: string }>;
  changes: Record<string, { id: string; completed_tasks: number; total_tasks: number }>;
  messages: { kind: string; from: string; to: string; text: string }[];
  workflows: Record<string, { run_id: string; members: string[]; status: string }>;
}

/** GET /v1/state of a server: the Go fold of its whole recording. */
async function serverState(n: Name): Promise<ServerState> {
  const s = server(n);
  const res = await fetch(`${s.base}/v1/state`, { headers: { authorization: `Bearer ${s.token}` } });
  expect(res.status, `GET /v1/state (${n})`).toBe(200);
  return (await res.json()) as ServerState;
}

/** The newest message whose receiver is `to`, as the projection holds them (oldest first). */
const newestTo = (st: ServerState, to: string) => [...st.messages].reverse().find((m) => m.to === to);

const attach = (info: TestInfo, name: string, body: unknown) => info.attach(name, { body: JSON.stringify(body, null, 2), contentType: 'application/json' });

// ---------------------------------------------------------------------- page

const controls = (page: Page) => page.getByTestId('replay-controls');
const positionText = (page: Page) => page.getByTestId('replay-position');
const scrubber = (page: Page) => page.getByTestId('replay-scrubber');
const pos = (k: number, n: number, lang: Lang = 'en'): string => `${word(lang, 'replay.event')} ${k} ${word(lang, 'replay.of')} ${n}`;
const cards = (page: Page) => page.getByTestId('agent-card');
/** A card by its key (a run group's head goes by its group id). */
const card = (page: Page, key: string) => page.locator(`[data-testid="agent-card"][data-key="${key}"]`);
/** A card by the agent it shows (a head shows its latest run). */
const cardOf = (page: Page, agent: string) => page.locator(`[data-testid="agent-card"][data-agent="${agent}"]`);
const runCard = (page: Page, agent: string) => page.locator(`[data-testid="run-card"][data-run-agent="${agent}"]`);
const stackOf = (page: Page, head: string) => page.locator(`[data-testid="agent-stack"][data-stack="${head}"]`);
const counts = (page: Page) => page.getByTestId('crew-counts');
const panel = (page: Page) => page.getByTestId('agent-detail');
/** The card's own status badge (not the steer badges). */
const badge = (c: Locator) => c.locator(':scope > .sw-agent__state [data-testid="status-badge"], :scope > .sw-run__top [data-testid="status-badge"]');

/** Opens a server's dashboard link at `speed` and waits for its replay controls; returns the recording's length. */
async function open(page: Page, n: Name, speed = 8): Promise<number> {
  const s = server(n);
  const total = recording(n).length;
  const res = await page.goto(`${s.base}/#token=${s.token}&replay=${speed}`);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await expect(controls(page), 'replay controls (the recording loaded)').toBeVisible({ timeout: 20_000 });
  await expect(scrubber(page)).not.toHaveAttribute('max', '0');
  return total;
}

/** Moves to the end with the scrubber's End key (FR-84): every event applied at once. */
async function jumpToEnd(page: Page, total: number): Promise<void> {
  await scrubber(page).focus();
  await page.keyboard.press('End');
  await expect(positionText(page)).toHaveText(pos(total, total), { timeout: 10_000 });
  await expect(controls(page)).toHaveAttribute('data-state', 'ended');
}

/**
 * Shows the state after the first `k` events, paused there: End, then Home when `k` is nearer the start,
 * then the scrubber's arrow keys one event at a time, each press confirmed by the position text.
 */
async function seekTo(page: Page, k: number, total: number): Promise<void> {
  await jumpToEnd(page, total);
  await scrubber(page).focus();
  let at = total;
  if (k < total / 2) {
    await page.keyboard.press('Home');
    at = 0;
    await expect(positionText(page)).toHaveText(pos(0, total));
  }
  while (at !== k) {
    const next = at < k ? at + 1 : at - 1;
    await page.keyboard.press(at < k ? 'ArrowRight' : 'ArrowLeft');
    await expect(positionText(page)).toHaveText(pos(next, total));
    at = next;
  }
  await expect(controls(page)).toHaveAttribute('data-state', k === total ? 'ended' : 'paused');
  await settle(page);
}

/** Opens a recording and shows its end. */
async function openEnded(page: Page, n: Name): Promise<number> {
  const total = await open(page, n);
  await jumpToEnd(page, total);
  await settle(page);
  return total;
}

async function selectChange(page: Page, id: string): Promise<void> {
  const option = page.locator(`[data-testid="change-option"][data-change="${id}"]`);
  await option.click();
  await expect(option).toHaveAttribute('aria-selected', 'true');
}

async function chooseLanguage(page: Page, lang: Lang): Promise<void> {
  const button = page.getByRole('button', { name: `${word(lang, `lang.code.${lang}`)}: ${word(lang, `lang.name.${lang}`)}` });
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('html')).toHaveAttribute('lang', lang);
}

/** Tab from the top of the page until a card of the crew tree has focus (the tree is one tab stop). */
async function tabIntoTree(page: Page): Promise<void> {
  await page.locator('body').focus();
  for (let i = 0; i < 80; i++) {
    await page.keyboard.press('Tab');
    if (await page.evaluate(() => document.activeElement?.getAttribute('role') === 'treeitem')) return;
  }
  throw new Error('Tab never reached the crew tree');
}
const focusedKey = (page: Page) => page.evaluate(() => (document.activeElement as HTMLElement | null)?.dataset.key ?? null);
async function arrowTo(page: Page, target: string, max = 40): Promise<void> {
  for (let i = 0; i < max && (await focusedKey(page)) !== target; i++) await page.keyboard.press('ArrowDown');
  expect(await focusedKey(page), `focus reached ${target} with ArrowDown`).toBe(target);
}

/** A status badge as the viewer reads it: the word, the status, the icon's shapes, and whether the decorative ring is there. */
async function badgeOf(c: Locator): Promise<{ word: string; status: string; paths: string; rings: number }> {
  const b = badge(c);
  await expect(b).toHaveCount(1);
  await expect(b.locator('svg.sw-icon')).toBeVisible();
  return b.evaluate((el) => ({
    word: el.querySelector('.sw-status__word')?.textContent ?? '',
    status: (el as HTMLElement).dataset.status ?? '',
    paths: [...el.querySelectorAll('svg path')].map((p) => p.getAttribute('d') ?? '').join(' '),
    rings: el.querySelectorAll('.sw-status__ring').length,
  }));
}

async function expectStatus(c: Locator, status: keyof typeof ICON): Promise<void> {
  const b = await badgeOf(c);
  expect(b.word, 'the status word').toBe(msg(`status.${status}`));
  expect(b.status).toBe(status);
  expect(b.paths, `the ${status} icon`).toContain(ICON[status]);
}

type Anim = { name: string; state: string; part: string; pseudo: string | null; infinite: boolean; delay: number };

/** Every animation on a card and inside it, with the part it moves: mark, ring, icon, activity (band), or the card. */
function animationsOf(c: Locator): Promise<Anim[]> {
  return c.evaluate((el) =>
    el.getAnimations({ subtree: true }).map((a) => {
      const eff = a.effect as KeyframeEffect | null;
      const t = (eff?.target ?? null) as Element | null;
      const part =
        t === null ? '' :
        t.classList.contains('sw-status__ring') ? 'ring' :
        t.closest('svg') !== null ? 'icon' :
        t.parentElement?.classList.contains('sw-agent__mark') ? 'mark' :
        t.matches('.sw-agent__act, .sw-run__act') ? 'activity' :
        t === el ? 'card' : t.className.toString();
      return {
        name: (a as CSSAnimation).animationName ?? '',
        state: a.playState,
        part,
        pseudo: eff?.pseudoElement ?? null,
        infinite: eff?.getComputedTiming().endTime === Infinity,
        delay: Number(eff?.getTiming().delay ?? 0),
      };
    }),
  );
}

/** What is on screen for the three running parts, sampled now: square opacities, ring and band transforms. */
function motionSample(c: Locator): Promise<{ squares: string[]; ring: string; band: string }> {
  return c.evaluate((el) => {
    const act = el.querySelector('.sw-agent__act, .sw-run__act');
    const ring = el.querySelector('.sw-status__ring');
    return {
      squares: [...el.querySelectorAll('.sw-agent__mark i')].map((i) => getComputedStyle(i).opacity),
      ring: ring === null ? '' : getComputedStyle(ring).transform,
      band: act === null ? '' : getComputedStyle(act, '::after').transform,
    };
  });
}

/** The running animations of a card: six staggered twinkles on the mark, the turning ring, the band behind the activity; all infinite, all running. */
async function expectAnimating(c: Locator, label: string, info: TestInfo): Promise<void> {
  const anims = await animationsOf(c);
  await attach(info, `animations: ${label}`, anims);
  const running = anims.filter((a) => a.state === 'running');
  const twinkles = running.filter((a) => a.part === 'mark');
  expect(twinkles.map((a) => a.name), `${label}: the six squares of the mark twinkle`).toEqual(Array(6).fill('sw-twinkle'));
  expect(twinkles.map((a) => a.delay), `${label}: staggered 120 ms apart`).toEqual([0, 120, 240, 360, 480, 600]);
  expect(running.filter((a) => a.part === 'ring').map((a) => a.name), `${label}: the ring turns`).toEqual(['sw-spin']);
  expect(running.filter((a) => a.part === 'activity').map((a) => [a.name, a.pseudo]), `${label}: a band sweeps behind the activity`).toEqual([['sw-band', '::after']]);
  expect(running.every((a) => a.infinite), `${label}: they run for as long as the agent runs`).toBe(true);
  expect(anims.filter((a) => a.part === 'icon'), `${label}: the running icon itself never turns (FR-85)`).toEqual([]);
  // And it moves on screen: the samples change.
  const first = await motionSample(c);
  await expect
    .poll(async () => {
      const now = await motionSample(c);
      return { squares: now.squares.some((o, i) => o !== first.squares[i]), ring: now.ring !== first.ring, band: now.band !== first.band };
    }, { message: `${label}: squares, ring, and band move`, timeout: 5_000 })
    .toEqual({ squares: true, ring: true, band: true });
}

/** Nothing on the card runs an animation, the mark and band have no animation, and there is no ring (or it is not displayed). */
async function expectStill(c: Locator, label: string, info: TestInfo): Promise<void> {
  const anims = await animationsOf(c);
  await attach(info, `animations: ${label}`, anims);
  expect(anims.filter((a) => a.state === 'running'), `${label}: nothing on the card animates`).toEqual([]);
  const computed = await c.evaluate((el) => {
    const act = el.querySelector('.sw-agent__act, .sw-run__act');
    const ring = el.querySelector('.sw-status__ring');
    const after = act === null ? null : getComputedStyle(act, '::after');
    return {
      squares: [...el.querySelectorAll('.sw-agent__mark i')].map((i) => getComputedStyle(i).animationName),
      band: after === null ? 'none' : after.animationName,
      // A pseudo-element is drawn only with content other than none or normal, and not display: none.
      bandShown: after !== null && after.display !== 'none' && after.content !== 'none' && after.content !== 'normal',
      ring: ring === null ? 'absent' : getComputedStyle(ring).display,
    };
  });
  expect(computed.squares, `${label}: the mark squares have no animation`).toEqual(Array(6).fill('none'));
  expect(computed.band, `${label}: no band animation`).toBe('none');
  expect(computed.bandShown, `${label}: no band drawn`).toBe(false);
  expect(['absent', 'none'], `${label}: no ring shown`).toContain(computed.ring);
}

/** The text and markup of an element: agent text must be one text node (SEC-09). */
const textAndMarkup = (l: Locator) => l.evaluate((el) => ({ text: el.textContent ?? '', html: el.innerHTML, children: el.childElementCount }));

// --------------------------------------------------- Grouped runs show a run count

test('crew-canvas › Role ran three times', { tag: ['@FR-32', '@FR-30'] }, async ({ page, step, scanView }) => {
  const R = CHILD.resumed;

  await step('WHEN an agent entry has runs: 3', async () => {
    const spawns = recording('CHILD').filter((e) => e.kind === 'agent.spawn' && e.agent?.id === R.id);
    expect(spawns, `${R.id} is spawned three times under one id (resumed twice)`).toHaveLength(3);
    const st = await serverState('CHILD');
    expect(st.agents[R.id]).toMatchObject({ runs: 3, type: R.type, status: 'running' });
    expect(st.groups[st.agents[R.id]!.group]?.agents, 'one member: no run sub-cards').toEqual([R.id]);
    await openEnded(page, 'CHILD');
  });

  await step('THEN its card shows "3 runs"', async () => {
    const c = card(page, R.id);
    await expect(c.getByTestId('agent-runs')).toHaveText(fill('en', 'card.nameRuns', { runs: '3 runs' }));
    await expect(c.getByTestId('agent-runs')).toContainText('3 runs');
    await expect(c.locator('.sw-agent__name')).toHaveText(`${R.type} · 3 runs`);
    // One agent that ran three times is one run, not three: no sub-card and no "Run i of n".
    await expect(runCard(page, R.id)).toHaveCount(0);
    await expect(c.getByTestId('agent-run-of')).toHaveCount(0);
    await expect(c.getByTestId('agent-activity')).toHaveText(R.activity);
  });
  await scanView('a role that ran three times under one id');
});

test('crew-canvas › Three runs of one role', { tag: ['@FR-32', '@FR-85'] }, async ({ page, step, scanView }) => {
  const [r1, r2, r3] = THREE.runs;

  await step('WHEN the run group of backend-engineer has three members, the first two done and the third running with activity `go test ./...`', async () => {
    const st = await serverState('THREE');
    expect(st.groups[r1]).toMatchObject({ agents: [r1, r2, r3], latest: r3 });
    expect([r1, r2, r3].map((id) => st.agents[id]?.status)).toEqual(['done', 'done', 'running']);
    expect([r1, r2, r3].map((id) => st.agents[id]?.type)).toEqual([THREE.role, THREE.role, THREE.role]);
    expect(st.agents[r3]?.activity).toBe('go test ./...');
    await openEnded(page, 'THREE');
  });

  await step('THEN the head card reads "backend-engineer · 3 runs", shows the word "Running" with the running icon and the activity "Run 3 of 3: go test ./..."', async () => {
    const head = card(page, r1);
    await expect(head.locator('.sw-agent__name')).toHaveText('backend-engineer · 3 runs');
    await expectStatus(head, 'running');
    await expect(head.getByTestId('agent-activity')).toHaveText('Run 3 of 3: go test ./...');
    // The member status-count badges are replaced by the runs.
    await expect(head.locator('.sw-agent__members')).toHaveCount(0);
  });

  await step('AND beneath it three sub-cards read "Run 1 · backend-engineer" and "Run 2 · backend-engineer" with the word "Done" and the done icon, and "Run 3 · backend-engineer" with the word "Running" and the running icon', async () => {
    const stack = stackOf(page, r1);
    const subs = stack.getByTestId('run-card');
    await expect(subs.getByTestId('run-name')).toHaveText(['Run 1 · backend-engineer', 'Run 2 · backend-engineer', 'Run 3 · backend-engineer']);
    await expectStatus(runCard(page, r1), 'done');
    await expectStatus(runCard(page, r2), 'done');
    await expectStatus(runCard(page, r3), 'running');
    await expect(runCard(page, r3).getByTestId('run-activity')).toHaveText('go test ./...');
    // Beneath: the head first in the stack, each sub-card below the one before, each with its elbow.
    const geo = await stack.evaluate((el) => ({
      first: (el.firstElementChild as HTMLElement | null)?.dataset.key ?? '',
      tops: [...el.querySelectorAll('[data-testid="agent-card"], [data-testid="run-card"]')].map((c) => {
        const r = c.getBoundingClientRect();
        return { top: r.top, bottom: r.bottom };
      }),
      elbows: [...el.querySelectorAll('[data-testid="run-card"]')].map((c) => getComputedStyle(c, '::before').borderLeftStyle),
    }));
    expect(geo.first, 'the head card leads the stack').toBe(r1);
    for (let i = 1; i < geo.tops.length; i++) expect(geo.tops[i]!.top, `card ${i} below card ${i - 1}`).toBeGreaterThanOrEqual(geo.tops[i - 1]!.bottom - 0.5);
    expect(geo.elbows, 'a CSS elbow joins each run to the head').toEqual(['solid', 'solid', 'solid']);
  });
  await scanView('three runs of one role');

  await step('AND the golden session run-groups shows its three reviewer runs the same way: a head "reviewer · 3 runs" and Run 1 to 3 with the word "Done"', async () => {
    const st = await serverState('RUNGROUPS');
    expect(st.groups.r1).toMatchObject({ agents: ['r1', 'r2', 'r3'], latest: 'r3' });
    await openEnded(page, 'RUNGROUPS');
    await selectChange(page, st.agents.r1!.change_id);
    await expect(card(page, 'r1').locator('.sw-agent__name')).toHaveText('reviewer · 3 runs');
    await expect(stackOf(page, 'r1').getByTestId('run-name')).toHaveText(['Run 1 · reviewer', 'Run 2 · reviewer', 'Run 3 · reviewer']);
    for (const id of ['r1', 'r2', 'r3']) await expectStatus(runCard(page, id), 'done');
  });
  await scanView('run-groups golden: reviewer runs');
});

test('crew-canvas › One run has no sub-card', { tag: ['@FR-32'] }, async ({ page, step, scanView }) => {
  const S = CHILD.single;

  await step('WHEN a run group has a single member', async () => {
    const st = await serverState('CHILD');
    expect(st.groups[st.agents[S.id]!.group]?.agents).toEqual([S.id]);
    expect(st.agents[S.id]).toMatchObject({ runs: 1, status: 'running', activity: S.activity });
    await openEnded(page, 'CHILD');
  });

  await step('THEN its card shows no sub-card and no "Run i of n" prefix', async () => {
    const c = card(page, S.id);
    await expect(c.locator('.sw-agent__name')).toHaveText(S.type);
    await expect(runCard(page, S.id)).toHaveCount(0);
    await expect(stackOf(page, S.id)).toHaveCount(0);
    await expect(c.getByTestId('agent-run-of')).toHaveCount(0);
    await expect(c.getByTestId('agent-runs')).toHaveCount(0);
    await expect(c.getByTestId('agent-activity')).toHaveText(S.activity);
  });
  await scanView('a role that ran once');
});

test('crew-canvas › More than six runs', { tag: ['@FR-32', '@FR-35'] }, async ({ page, step, scanView }) => {
  const ids = Array.from({ length: EIGHT_RUNS }, (_, i) => runAgentId(i + 1));
  const head = ids[0]!;

  await step('WHEN a run group has eight members', async () => {
    const st = await serverState('EIGHT');
    expect(st.groups[head]).toMatchObject({ agents: ids, latest: ids[7] });
    expect(ids.map((id) => st.agents[id]?.status)).toEqual([...Array(7).fill('done'), 'running']);
    await openEnded(page, 'EIGHT');
  });

  await step('THEN the sub-cards for runs 3 to 8 are shown, one line beneath them reads "2 earlier runs"', async () => {
    const stack = stackOf(page, head);
    await expect(stack.getByTestId('run-name')).toHaveText([3, 4, 5, 6, 7, 8].map((i) => `Run ${i} · ${RUN_ROLE}`));
    await expect(stack.getByTestId('run-card')).toHaveCount(6);
    await expect(runCard(page, ids[0]!)).toHaveCount(0);
    await expect(runCard(page, ids[1]!)).toHaveCount(0);
    const earlier = stack.getByTestId('earlier-runs');
    await expect(earlier).toHaveText('2 earlier runs');
    const below = await stack.evaluate((el) => {
      const subs = [...el.querySelectorAll('[data-testid="run-card"]')];
      const line = el.querySelector('[data-testid="earlier-runs"]')!;
      return line.getBoundingClientRect().top >= subs[subs.length - 1]!.getBoundingClientRect().bottom - 0.5;
    });
    expect(below, 'the line sits beneath the sub-cards').toBe(true);
    await expect(card(page, head).locator('.sw-agent__name')).toHaveText(`${RUN_ROLE} · 8 runs`);
    await expect(card(page, head).getByTestId('agent-activity')).toHaveText(`Run 8 of 8: pnpm test --shard=8/8`);
  });
  await scanView('eight runs: six sub-cards and the earlier line');

  await step("AND the head's detail panel lists all eight runs", async () => {
    await card(page, head).click();
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', ids[7]!);
    const members = panel(page).getByTestId('detail-members').locator('li');
    await expect(members).toHaveCount(8);
    await expect(members.locator('.sw-detail__mid')).toHaveText(ids);
  });
  await scanView('eight runs: the head detail panel');
});

test('crew-canvas › Keyboard reaches each run', { tag: ['@FR-32', '@FR-84', '@FR-35'] }, async ({ page, step, scanView }) => {
  const [r1, r2] = THREE.runs;
  let headLevel = 0;

  await step('WHEN the head card has focus and the user presses ArrowRight, then ArrowDown, then ArrowLeft', async () => {
    await openEnded(page, 'THREE');
    await tabIntoTree(page);
    await page.keyboard.press('Home');
    await arrowTo(page, r1);
    await expect(card(page, r1)).toBeFocused();
    headLevel = Number(await card(page, r1).getAttribute('aria-level'));
    expect(headLevel).toBe(2);
    await page.keyboard.press('ArrowRight');
  });

  await step('THEN focus moves to the "Run 1" sub-card, announced one level below the head, then to "Run 2", then back to the head', async () => {
    const run1 = runCard(page, r1);
    await expect(run1).toBeFocused();
    await expect(run1).toHaveAttribute('aria-level', String(headLevel + 1));
    await expect(run1).toHaveAccessibleName(new RegExp(`^Run 1 · ${THREE.role}`));
    await expect(run1).toHaveAccessibleDescription(fill('en', 'crew.desc.run', { level: headLevel + 1, parent: THREE.role }));
    await page.keyboard.press('ArrowDown');
    await expect(runCard(page, r2)).toBeFocused();
    await expect(runCard(page, r2)).toHaveAccessibleName(new RegExp(`^Run 2 · ${THREE.role}`));
    await page.keyboard.press('ArrowLeft');
    await expect(card(page, r1)).toBeFocused();
    // The tree is still one tab stop: only the focused item is tabbable.
    expect(await page.locator('[role="treeitem"][tabindex="0"]').count()).toBe(1);
  });
  await scanView('keyboard: focus back on the head');

  await step("AND pressing Enter on a sub-card opens the detail panel for that run's agent, and Escape returns focus to the sub-card", async () => {
    await page.keyboard.press('ArrowRight');
    await page.keyboard.press('ArrowDown');
    await expect(runCard(page, r2)).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', r2);
    await expect(panel(page)).toBeFocused();
    // The run's parent is the agent that spawned it, not the head.
    await expect(panel(page)).toContainText(fill('en', 'detail.parentLink', { parent: ORCHESTRATOR, link: msg('crew.link.explicit') }));
    await scanView('keyboard: the detail panel of run 2');
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
    await expect(runCard(page, r2)).toBeFocused();
  });
});

test('crew-canvas › Child wires leave below the runs', { tag: ['@FR-32', '@FR-31'] }, async ({ page, step, scanView }, info) => {
  const head = CHILD.runs[0];
  const child = CHILD.child.id;

  await step('WHEN a run of the group spawned a child agent', async () => {
    const st = await serverState('CHILD');
    expect(st.agents[child]?.parent_id, 'the tester was spawned by run 3').toBe(CHILD.runs[2]);
    expect(st.groups[head]?.agents).toEqual([...CHILD.runs]);
    await openEnded(page, 'CHILD');
    await expect(stackOf(page, head).getByTestId('run-card')).toHaveCount(3);
    await expect(card(page, child)).toBeVisible();
  });

  await step('THEN the child\'s wire starts below the last sub-card of the head and crosses no sub-card', async () => {
    const wire = page.locator(`path[data-testid="wire"][data-to="${child}"]`);
    await expect(wire).toHaveAttribute('data-from', head);
    const measure = () =>
      page.evaluate(({ head, child }) => {
        const p = document.querySelector<SVGPathElement>(`path[data-testid="wire"][data-to="${child}"]`)!;
        const len = p.getTotalLength();
        const ctm = p.getScreenCTM();
        const at = (f: number) => {
          const q = p.getPointAtLength(len * f);
          const m = ctm === null ? q : new DOMPoint(q.x, q.y).matrixTransform(ctm);
          return { x: m.x, y: m.y };
        };
        const rect = (el: Element) => {
          const r = el.getBoundingClientRect();
          return { left: r.left, top: r.top, right: r.right, bottom: r.bottom };
        };
        const stack = document.querySelector(`[data-testid="agent-stack"][data-stack="${head}"]`)!;
        const subs = [...stack.querySelectorAll('[data-testid="run-card"]')].map(rect);
        const headCard = rect(stack.querySelector('[data-testid="agent-card"]')!);
        const kid = rect(document.querySelector(`[data-testid="agent-card"][data-key="${child}"]`)!);
        const points = Array.from({ length: 21 }, (_, i) => at(i / 20));
        const inside = (s: { x: number; y: number }, r: { left: number; top: number; right: number; bottom: number }) =>
          s.x > r.left + 1 && s.x < r.right - 1 && s.y > r.top + 1 && s.y < r.bottom - 1;
        return {
          len,
          start: points[0]!,
          end: points[20]!,
          stack: rect(stack),
          lastSub: subs[subs.length - 1]!,
          kid,
          crossing: points.filter((s) => subs.some((r) => inside(s, r)) || inside(s, headCard)).length,
        };
      }, { head, child });
    // The wire is measured a frame after layout; wait until it starts at the stack.
    await expect.poll(async () => {
      const m = await measure();
      return m.len > 0 && Math.abs(m.start.y - m.stack.bottom) <= 1.5;
    }, { message: 'the wire starts at the bottom of the stack', timeout: 5_000 }).toBe(true);
    const m = await measure();
    await attach(info, 'child wire geometry', m);
    expect(m.start.y, 'the wire starts below the last sub-card').toBeGreaterThanOrEqual(m.lastSub.bottom - 0.5);
    expect(Math.abs(m.start.x - (m.stack.left + m.stack.right) / 2), 'from the middle of the stack').toBeLessThanOrEqual(1.5);
    expect(Math.hypot(m.end.x - (m.kid.left + m.kid.right) / 2, m.end.y - m.kid.top), "to the middle of the child's top").toBeLessThanOrEqual(1.5);
    expect(m.crossing, 'points of the wire inside a sub-card or the head').toBe(0);
  });
  await scanView('the child of a run under the stack');
});

test('crew-canvas › Workflow members stay under their run', { tag: ['@FR-32', '@FR-36', '@FR-37'] }, async ({ page, step, scanView }) => {
  const [b1, b2] = WORKFLOW.runs;
  const wfKey = `wf:${WORKFLOW.runId}`;

  await step('WHEN a member of a run group belongs to a workflow run', async () => {
    const st = await serverState('WORKFLOW');
    expect(st.groups[b1]?.agents, 'the builder that ran in the workflow joined the run group').toEqual([b1, b2, WORKFLOW.member]);
    expect(st.agents[WORKFLOW.member]?.workflow_run).toBe(WORKFLOW.runId);
    expect(st.workflows[WORKFLOW.runId]?.members).toEqual([WORKFLOW.member]);
    await openEnded(page, 'WORKFLOW');
  });

  await step("THEN it is drawn under the workflow run card and has no sub-card under the run group's head", async () => {
    const wf = page.locator(`[data-testid="workflow-card"][data-run="${WORKFLOW.runId}"]`);
    await expect(wf).toBeVisible();
    const member = card(page, WORKFLOW.member);
    await expect(member).toBeVisible();
    await expect(member).toHaveAttribute('aria-level', String(Number(await wf.getAttribute('aria-level')) + 1));
    await expect(page.locator(`path[data-testid="wire"][data-to="${WORKFLOW.member}"]`)).toHaveAttribute('data-from', wfKey);
    await expect(runCard(page, WORKFLOW.member)).toHaveCount(0);
    await expect(stackOf(page, b1).locator(`[data-agent="${WORKFLOW.member}"], [data-run-agent="${WORKFLOW.member}"]`)).toHaveCount(0);
    await expect(stackOf(page, b1).getByTestId('run-name')).toHaveText([`Run 1 · ${WORKFLOW.role}`, `Run 2 · ${WORKFLOW.role}`]);
    await expect(card(page, b1).locator('.sw-agent__name')).toHaveText(`${WORKFLOW.role} · 2 runs`);
  });
  await scanView('a run group beside a workflow run');

  await step('AND the head shows the latest of its own runs: "Run 2 of 2:" with run 2\'s activity and the word "Running" (requirement: the head shows the latest run\'s status and activity)', async () => {
    const h = card(page, b1);
    await expect(h.getByTestId('agent-activity')).toHaveText(`Run 2 of 2: ${WORKFLOW.activity}`);
    await expectStatus(h, 'running');
  });
});

test('crew-canvas › Run text rendered as text', { tag: ['@SEC-09', '@FR-32'] }, async ({ page, step, scanView, requests }) => {
  const run = CHILD.runs[2];
  const dialogs: string[] = [];
  page.on('dialog', (d) => {
    dialogs.push(`${d.type()} ${d.message()}`);
    void d.dismiss();
  });

  await step('WHEN a run\'s activity is `<b>x</b>`', async () => {
    const st = await serverState('CHILD');
    expect(st.agents[run]?.activity).toBe(CHILD.markup);
    await openEnded(page, 'CHILD');
  });

  await step('THEN its sub-card shows the characters `<b>x</b>` literally and no element is created', async () => {
    const act = runCard(page, run).getByTestId('run-activity');
    await expect(act).toHaveText('<b>x</b>');
    expect(await textAndMarkup(act)).toEqual({ text: '<b>x</b>', html: '&lt;b&gt;x&lt;/b&gt;', children: 0 });
    await expect(runCard(page, run).locator('b')).toHaveCount(0);
    // The head shows its latest run, the same characters after the prefix, and no element either.
    await expect(card(page, CHILD.runs[0]).getByTestId('agent-activity')).toHaveText('Run 3 of 3: <b>x</b>');
    await expect(stackOf(page, CHILD.runs[0]).locator('b')).toHaveCount(0);
    await expect(page.locator('[data-region="crew"] b, .sw-crew b').filter({ hasText: /^x$/ })).toHaveCount(0);
    expect(dialogs).toEqual([]);
    expect(requests.filter((u) => !u.startsWith(server('CHILD').base)), 'no request made from the markup').toEqual([]);
  });
  await scanView('markup in a run activity');
});

// ------------------------------------------------------------ Running cards animate

test('crew-canvas › Running card animates', { tag: ['@FR-30', '@FR-85', '@NFR-09', '@motion'] }, async ({ page, step, scanView }, info) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  const W = MOTION.work;

  await step("WHEN an agent's status is `running` and motion is allowed", async () => {
    const events = recording('MOTION');
    expect(events.at(-1), 'the recording ends by pausing the agent; the step before it shows the agent running').toMatchObject({ kind: 'agent.pause', agent: { id: W.id } });
    const total = await open(page, 'MOTION');
    await seekTo(page, total - 1, total);
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(false);
    await expect(card(page, W.id)).toHaveAttribute('data-status', 'running');
  });

  await step('THEN its card\'s mark, status ring, and activity band animate, and the card still shows the word "Running" with the running icon', async () => {
    const c = card(page, W.id);
    await expectAnimating(c, W.id, info);
    await expectStatus(c, 'running');
    expect((await badgeOf(c)).rings, 'one ring beside the icon').toBe(1);
    await expect(c.locator('.sw-status__ring')).toHaveAttribute('aria-hidden', 'true');
    await expect(c.getByTestId('agent-activity')).toHaveText(W.activity);
    // The orchestrator is running too, and animates the same way.
    await expectAnimating(card(page, 'main'), 'main', info);
  });
  await scanView('running cards animate');

  await step('AND a running run sub-card animates the same way while the done runs stay still', async () => {
    await openEnded(page, 'THREE');
    const [r1, , r3] = THREE.runs;
    await expectAnimating(runCard(page, r3), `run 3 (${r3})`, info);
    await expectStatus(runCard(page, r3), 'running');
    await expectStill(runCard(page, r1), `run 1 (${r1})`, info);
    // The head shows run 3's status, so it animates too.
    await expectAnimating(card(page, r1), 'the head', info);
  });
  await scanView('a running sub-card animates');
});

test('crew-canvas › Paused card is still', { tag: ['@FR-30', '@FR-6C', '@FR-85'] }, async ({ page, step, scanView }, info) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  const W = MOTION.work;

  await step('WHEN a running agent is paused', async () => {
    const events = recording('MOTION');
    expect(events.at(-1)).toMatchObject({ kind: 'agent.pause', agent: { id: W.id } });
    const st = await serverState('MOTION');
    expect(st.agents[W.id]).toMatchObject({ status: 'running', paused: true });
    await openEnded(page, 'MOTION');
  });

  await step('THEN its card shows the word "Paused" with the paused icon and nothing on the card animates', async () => {
    const c = card(page, W.id);
    await expect(c).toHaveAttribute('data-status', 'paused');
    await expectStatus(c, 'paused');
    expect((await badgeOf(c)).rings, 'no ring').toBe(0);
    await expectStill(c, W.id, info);
    // Motion is allowed: the running orchestrator beside it still animates.
    await expectAnimating(card(page, 'main'), 'main', info);
  });
  await scanView('a paused card is still');
});

test('crew-canvas › Held card is still', { tag: ['@FR-30', '@FR-34', '@FR-85'] }, async ({ page, step, scanView }, info) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  const H = MOTION.held;

  await step("WHEN an agent's status is `blocked`", async () => {
    const st = await serverState('MOTION');
    expect(st.agents[H.id]?.status).toBe('blocked');
    await openEnded(page, 'MOTION');
  });

  await step('THEN its card shows the word "Blocked" with the blocked icon and nothing on the card animates', async () => {
    const c = card(page, H.id);
    await expect(c).toHaveAttribute('data-status', 'blocked');
    await expectStatus(c, 'blocked');
    expect((await badgeOf(c)).rings, 'no ring').toBe(0);
    await expectStill(c, H.id, info);
  });
  await scanView('a held card is still');
});

test('crew-canvas › Reduced motion', { tag: ['@NFR-09', '@FR-30', '@FR-85', '@motion'] }, async ({ page, step, scanView }, info) => {
  await page.emulateMedia({ reducedMotion: 'reduce' });
  const W = MOTION.work;

  await step('WHEN `prefers-reduced-motion: reduce` is set and an agent is `running`', async () => {
    const total = await open(page, 'MOTION');
    await seekTo(page, total - 1, total);
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(true);
    await expect(card(page, W.id)).toHaveAttribute('data-status', 'running');
  });

  await step('THEN the card\'s mark, status ring, and activity band have no running animation, and the card shows the word "Running" with the running icon', async () => {
    const c = card(page, W.id);
    await expectStill(c, W.id, info);
    await expect(c.locator('.sw-status__ring'), 'the ring is not shown').toBeHidden();
    await expectStatus(c, 'running');
    await expectStill(card(page, 'main'), 'main', info);
    const running = await page.evaluate(() => document.getAnimations().filter((a) => a.playState === 'running').length);
    expect(running, 'no animation runs anywhere on the page').toBe(0);
  });
  await scanView('reduced motion: running cards are still');

  await step('AND once motion is allowed again the same card animates (the preference is what stops it)', async () => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await expectAnimating(card(page, W.id), `${W.id} with motion allowed`, info);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await expectStill(card(page, W.id), `${W.id} with reduced motion again`, info);
  });
});

// ------------------------------------------------------ Crew counts in the canvas heading

test('crew-canvas › Fan-out counts', { tag: ['@FR-30', '@FR-34'] }, async ({ page, step, scanView }) => {
  await step('WHEN the canvas shows the orchestrator, five running sub-agents, and one blocked sub-agent', async () => {
    const st = await serverState('FANOUT');
    const subs = Object.values(st.agents).filter((a) => a.id !== 'main');
    expect(subs.filter((a) => a.status === 'running' && !a.paused).map((a) => a.id).sort()).toEqual(FANOUT.running.map((r) => r.id).sort());
    expect(subs.filter((a) => a.status === 'blocked').map((a) => a.id)).toEqual([FANOUT.held.id]);
    expect(st.agents.main?.status, 'the orchestrator, seen only through its stage signal, is queued').toBe('queued');
    await openEnded(page, 'FANOUT');
    await expect(cards(page)).toHaveCount(7);
  });

  await step('THEN the heading reads "5 running · 1 blocked · 7 agents"', async () => {
    const c = counts(page);
    await expect(c).toHaveText('5 running · 1 blocked · 7 agents');
    // Beside the crew canvas heading, inside its head; the heading's own name is unchanged.
    await expect(page.locator('.sw-region__head').filter({ has: c }).getByRole('heading', { level: 2 })).toHaveText(msg('crew.title'));
    await expect(page.getByRole('region', { name: msg('crew.title') })).toBeVisible();
  });
  await scanView('fan-out counts');
});

test('crew-canvas › Run group members count one by one', { tag: ['@FR-30', '@FR-32'] }, async ({ page, step, scanView }) => {
  await step('WHEN a run group of three members, one of them running, is the only sub-agent card beside the orchestrator', async () => {
    const st = await serverState('THREE');
    expect(Object.keys(st.agents).sort()).toEqual(['main', ...THREE.runs].sort());
    expect(st.agents.main?.status).toBe('queued');
    expect(THREE.runs.filter((id) => st.agents[id]?.status === 'running')).toEqual([THREE.runs[2]]);
    await openEnded(page, 'THREE');
    await expect(cards(page), 'the orchestrator and the head card').toHaveCount(2);
    await expect(page.getByTestId('run-card')).toHaveCount(3);
  });

  await step('THEN the heading counts 4 agents and 1 running', async () => {
    await expect(page.getByTestId('count-agents')).toHaveText('4 agents');
    await expect(page.getByTestId('count-running')).toHaveText('1 running');
    await expect(counts(page)).toHaveText('1 running · 0 blocked · 4 agents');
  });
  await scanView('a run group counted one by one');
});

test('crew-canvas › Paused agent is not counted as running', { tag: ['@FR-30', '@FR-34', '@FR-6C'] }, async ({ page, step, scanView }) => {
  let total = 0;

  await step('WHEN one of two running agents is paused', async () => {
    const events = recording('MOTION');
    expect(events.at(-1)).toMatchObject({ kind: 'agent.pause', agent: { id: MOTION.work.id } });
    total = await open(page, 'MOTION');
    await seekTo(page, total - 1, total);
    // Before the pause: the orchestrator and the worker run, the release engineer is held.
    await expect(counts(page)).toHaveText('2 running · 1 blocked · 3 agents');
    await page.getByTestId('replay-step').click();
    await expect(positionText(page)).toHaveText(pos(total, total));
    await expect(card(page, MOTION.work.id)).toHaveAttribute('data-status', 'paused');
  });

  await step('THEN the running count is 1', async () => {
    await expect(page.getByTestId('count-running')).toHaveText('1 running');
    await expect(counts(page)).toHaveText('1 running · 1 blocked · 3 agents');
  });
  await scanView('a paused agent is not counted');
});

test('crew-canvas › Counts in Bahasa Indonesia', { tag: ['@FR-82', '@FR-30'] }, async ({ page, step, scanView }) => {
  await step('WHEN the user switches the language to Bahasa Indonesia', async () => {
    await openEnded(page, 'FANOUT');
    await expect(counts(page)).toHaveText('5 running · 1 blocked · 7 agents');
    await page.evaluate(() => ((window as unknown as { __swNoReload?: number }).__swNoReload = 1));
    await chooseLanguage(page, 'id');
  });

  await step('THEN the counts use the Indonesian status words without a reload', async () => {
    const want = [fill('id', 'crew.count.running', { n: 5 }), fill('id', 'crew.count.blocked', { n: 1 }), fill('id', 'crew.count.agents.other', { n: 7 })].join(' · ');
    expect(want).toBe('5 berjalan · 1 terblokir · 7 agen');
    await expect(counts(page)).toHaveText(want);
    // The status words of the language, in lower case.
    await expect(page.getByTestId('count-running')).toContainText(word('id', 'status.running').toLowerCase());
    await expect(page.getByTestId('count-blocked')).toContainText(word('id', 'status.blocked').toLowerCase());
    expect(await page.evaluate(() => (window as unknown as { __swNoReload?: number }).__swNoReload), 'the page was not reloaded').toBe(1);
    expect(await page.evaluate(() => performance.getEntriesByType('navigation').length)).toBe(1);
  });
  await scanView('counts in Bahasa Indonesia');
});

test('crew-canvas › Keyboard order unchanged', { tag: ['@FR-84', '@NFR-09', '@FR-30'] }, async ({ page, step, scanView }, info) => {
  type Stop = { what: string; inCounts: boolean; treeitem: boolean; inCrew: boolean; again: boolean };
  const stops: Stop[] = [];

  await step('WHEN the user tabs through the crew region', async () => {
    await openEnded(page, 'FANOUT');
    await expect(counts(page)).toBeVisible();
    await page.locator('body').focus();
    for (let i = 0; i < 120; i++) {
      await page.keyboard.press('Tab');
      const s = await page.evaluate(() => {
        const el = document.activeElement as (HTMLElement & { __swTabbed?: boolean }) | null;
        if (el === null || el === document.body) return null;
        // An element reached a second time means the order wrapped around.
        const again = el.__swTabbed === true;
        el.__swTabbed = true;
        return {
          what: `${el.tagName.toLowerCase()}${el.dataset.testid ? `[${el.dataset.testid}]` : ''}${el.dataset.key ? `{${el.dataset.key}}` : ''}`,
          inCounts: el.closest('[data-testid="crew-counts"]') !== null,
          treeitem: el.getAttribute('role') === 'treeitem',
          inCrew: el.closest('#crew, [aria-labelledby="crew-title"]') !== null,
          again,
        };
      });
      if (s === null || s.again) break;
      stops.push(s);
    }
    await attach(info, 'tab stops', stops);
    expect(stops.some((s) => s.inCrew), 'Tab reached the crew region').toBe(true);
  });

  await step('THEN the counts take no tab stop and the crew tree keeps its single tab stop', async () => {
    expect(stops.filter((s) => s.inCounts), 'tab stops inside the counts').toEqual([]);
    expect(stops.filter((s) => s.treeitem), 'one tab stop for the whole crew tree').toHaveLength(1);
    const own = await counts(page).evaluate((el) => ({ tabindex: el.getAttribute('tabindex'), focusables: el.querySelectorAll('a, button, input, [tabindex]').length, live: el.closest('[aria-live]') !== null }));
    expect(own).toEqual({ tabindex: null, focusables: 0, live: false });
  });
  await scanView('tab order with the counts');
});

// --------------------------------------------------------- Last message to the agent

test('crew-canvas › Brief from the orchestrator', { tag: ['@FR-30', '@FR-35', '@FR-44'] }, async ({ page, step, scanView }) => {
  const F = MESSAGES.front;

  await step(`WHEN the newest message to agent \`${F.id}\` is a \`msg.brief\` from \`main\` with text \`${F.text}\``, async () => {
    const st = await serverState('MESSAGES');
    expect(newestTo(st, F.id)).toMatchObject({ kind: 'msg.brief', from: 'main', text: F.text });
    await openEnded(page, 'MESSAGES');
  });

  await step(`THEN \`${F.id}\`'s card footer reads "↳ Orchestrator: ${F.text}"`, async () => {
    const foot = card(page, F.id).getByTestId('agent-last-message');
    await expect(foot).toHaveText(`↳ Orchestrator: ${F.text}`);
    await expect(foot.locator('.sw-agent__arrow')).toHaveAttribute('aria-hidden', 'true');
  });
  await scanView('last message: a brief');
});

test('crew-canvas › Report to the orchestrator', { tag: ['@FR-30', '@FR-35', '@FR-44', '@FR-73'] }, async ({ page, step, scanView }) => {
  const B = MESSAGES.back;

  await step('WHEN the newest message to `main` is a `msg.report` from a `backend-engineer` agent', async () => {
    const st = await serverState('MESSAGES');
    expect(newestTo(st, 'main')).toMatchObject({ kind: 'msg.report', from: B.id, text: B.report });
    expect(st.agents[B.id]?.type).toBe('backend-engineer');
    await openEnded(page, 'MESSAGES');
  });

  await step('THEN the orchestrator card\'s footer names "backend-engineer" and shows the report text', async () => {
    const foot = card(page, 'main').getByTestId('agent-last-message');
    await expect(foot).toContainText('backend-engineer');
    await expect(foot).toContainText(B.report);
    await expect(foot).toHaveText(`↳ backend-engineer: ${B.report}`);
  });
  await scanView('last message: a report to the orchestrator');

  await step("AND in the bundled demo the orchestrator's footer names the sender of its newest report by type", async () => {
    const st = await serverState('DEMO');
    const m = newestTo(st, 'main')!;
    const sender = st.agents[m.from]!;
    expect(m.kind).toBe('msg.report');
    const total = await open(page, 'DEMO');
    await jumpToEnd(page, total);
    const shown = Array.from(m.text).length > 140 ? Array.from(m.text).slice(0, 140).join('') + '…' : m.text;
    await expect(card(page, 'main').getByTestId('agent-last-message')).toHaveText(`↳ ${sender.type}: ${shown}`);
  });
  await scanView('demo: the orchestrator footer');
});

test('crew-canvas › Long body cut on the card', { tag: ['@FR-30', '@FR-35', '@FR-44'] }, async ({ page, step, scanView }) => {
  const L = MESSAGES.long;

  await step('WHEN the newest message to an agent is 600 code points long', async () => {
    const st = await serverState('MESSAGES');
    const m = newestTo(st, L.id)!;
    expect(Array.from(m.text)).toHaveLength(600);
    expect(m.text.length, 'astral characters make code points and UTF-16 units differ').toBeGreaterThan(600);
    expect(m.text).toBe(LONG_BRIEF);
    await openEnded(page, 'MESSAGES');
  });

  await step('THEN the footer shows its first 140 code points followed by "…", and the detail panel shows the projected body', async () => {
    const want = Array.from(LONG_BRIEF).slice(0, 140).join('') + '…';
    const body = card(page, L.id).locator('.sw-agent__lasttext');
    await expect(body).toHaveText(want);
    expect(Array.from((await body.textContent()) ?? '')).toHaveLength(141);
    await expect(card(page, L.id).getByTestId('agent-last-message')).toHaveText(`↳ Orchestrator: ${want}`);
    await card(page, L.id).click();
    await expect(panel(page)).toHaveAttribute('data-agent', L.id);
    await expect(panel(page).getByTestId('detail-messages').locator('.sw-detail__txt')).toHaveText([LONG_BRIEF]);
  });
  await scanView('last message: a long body');
});

test('crew-canvas › Markup in a brief', { tag: ['@SEC-09', '@FR-30', '@FR-44'] }, async ({ page, step, scanView, requests }) => {
  const K = MESSAGES.markup;
  const dialogs: string[] = [];
  page.on('dialog', (d) => {
    dialogs.push(`${d.type()} ${d.message()}`);
    void d.dismiss();
  });

  await step('WHEN the newest brief to an agent is `<img src=x onerror=alert(1)>`', async () => {
    const st = await serverState('MESSAGES');
    expect(newestTo(st, K.id)).toMatchObject({ kind: 'msg.brief', text: K.text });
    await openEnded(page, 'MESSAGES');
  });

  await step('THEN the footer shows those characters literally and no element is created', async () => {
    const body = card(page, K.id).locator('.sw-agent__lasttext');
    await expect(body).toHaveText(K.text);
    expect(await textAndMarkup(body)).toEqual({ text: K.text, html: '&lt;img src=x onerror=alert(1)&gt;', children: 0 });
    await expect(card(page, K.id).locator('img')).toHaveCount(0);
    await expect(page.locator('img[src="x"]')).toHaveCount(0);
    expect(dialogs, 'no script ran').toEqual([]);
    expect(requests.filter((u) => /\/x$/.test(u)), 'no image was requested').toEqual([]);
  });
  await scanView('last message: markup in a brief');
});

test('crew-canvas › Body not captured', { tag: ['@FR-30', '@FR-44'] }, async ({ page, step, scanView }) => {
  const H = MESSAGES.hidden;

  await step('WHEN the newest message to an agent has an empty body because content capture is off', async () => {
    const ev = recording('MESSAGES').filter((e) => e.kind === 'msg.brief' && e.agent?.id === H.id).at(-1)!;
    expect(Object.keys(ev.payload ?? {}).sort(), 'capture off: hash and length only').toEqual(['from', 'text_hash', 'text_len', 'to']);
    const st = await serverState('MESSAGES');
    expect(newestTo(st, H.id)).toMatchObject({ kind: 'msg.brief', from: 'main', text: '' });
    await openEnded(page, 'MESSAGES');
  });

  await step('THEN the footer shows the sender and the word "Brief", and no body', async () => {
    const foot = card(page, H.id).getByTestId('agent-last-message');
    await expect(foot).toHaveText('↳ Orchestrator · Brief');
    await expect(foot.locator('.sw-agent__lasttext')).toHaveCount(0);
  });
  await scanView('last message: no body captured');
});

test('crew-canvas › No message yet', { tag: ['@FR-30'] }, async ({ page, step, scanView }) => {
  const N = MESSAGES.none;

  await step('WHEN no message in the projection names the agent as receiver', async () => {
    const st = await serverState('MESSAGES');
    expect(st.messages.filter((m) => m.to === N.id)).toEqual([]);
    expect(st.agents[N.id]?.status).toBe('running');
    await openEnded(page, 'MESSAGES');
  });

  await step('THEN its card has no last-message footer', async () => {
    await expect(card(page, N.id)).toBeVisible();
    await expect(card(page, N.id).getByTestId('agent-last-message')).toHaveCount(0);
    // The cards beside it that did receive a message keep theirs.
    await expect(card(page, MESSAGES.front.id).getByTestId('agent-last-message')).toHaveCount(1);
  });
  await scanView('last message: none yet');
});

// ------------------------------------------------------------ Files touched on the card

/** The files label a card must show for a list of `n` files: none at 0, "64+ files" at the cap of 64 (ADR-077). */
const filesLabel = (n: number): string | null => (n === 0 ? null : n >= 64 ? '64+ files' : n === 1 ? '1 file' : `${n} files`);

/** Every agent card of the canvas shows the files count of its agent's projected list. */
async function expectFilesMatch(page: Page, st: ServerState, label: string): Promise<Record<string, string | null>> {
  const seen: Record<string, string | null> = {};
  for (const a of Object.values(st.agents)) {
    const c = card(page, a.id);
    await expect(c, `${label}: card of ${a.id}`).toHaveCount(1);
    const want = filesLabel(a.files.length);
    seen[a.id] = want;
    if (want === null) await expect(c.getByTestId('agent-files'), `${label}: ${a.id} wrote nothing`).toHaveCount(0);
    else await expect(c.getByTestId('agent-files'), `${label}: ${a.id} wrote ${a.files.length}`).toHaveText(want);
  }
  return seen;
}

test('crew-canvas › Three files written', { tag: ['@FR-30', '@FR-73'] }, async ({ page, step, scanView }, info) => {
  const T = FILES.three;

  await step('WHEN an agent\'s completed writes named `a.go`, `b.go`, `a.go`, and `c.go`', async () => {
    const posts = recording('FILES').filter((e) => e.kind === 'tool.post' && e.agent?.id === T.id).map((e) => String(e.payload?.file ?? ''));
    expect(posts.map((f) => f.split('/').pop())).toEqual(['a.go', 'b.go', 'a.go', 'c.go']);
    const st = await serverState('FILES');
    expect(st.agents[T.id]?.files).toEqual([...new Set(T.writes)]);
    await openEnded(page, 'FILES');
  });

  await step('THEN its card shows "3 files"', async () => {
    await expect(card(page, T.id).getByTestId('agent-files')).toHaveText('3 files');
  });
  await scanView('three files written');

  await step('AND the golden session files-touched, replayed by the binary, shows on every card the count of its expected state', async () => {
    const st = JSON.parse(readFileSync(join(SESSIONS, 'files-touched.state.json'), 'utf8')) as ServerState;
    expect(await serverState('FILESGOLD'), 'the binary folds the golden log to its expected state').toMatchObject({ agents: st.agents });
    await openEnded(page, 'FILESGOLD');
    await attach(info, 'files-touched cards', await expectFilesMatch(page, st, 'files-touched'));
  });
  await scanView('files-touched golden');

  await step('AND the bundled demo, whose file keys the adapter wrote from the raw hooks, shows each agent\'s count', async () => {
    const st = await serverState('DEMO');
    expect(Object.values(st.agents).some((a) => a.files.length >= 2), 'the demo has agents that wrote files').toBe(true);
    await openEnded(page, 'DEMO');
    await attach(info, 'demo cards', await expectFilesMatch(page, st, 'demo'));
  });
  await scanView('demo: files counts');
});

test('crew-canvas › Nothing written', { tag: ['@FR-30'] }, async ({ page, step, scanView }) => {
  const R = FILES.reader;

  await step('WHEN an agent only read files', async () => {
    const own = recording('FILES').filter((e) => e.agent?.id === R.id && e.kind.startsWith('tool.'));
    expect([...new Set(own.map((e) => String(e.payload?.tool)))].sort()).toEqual(['Grep', 'Read']);
    expect(own.some((e) => e.payload !== undefined && Object.hasOwn(e.payload, 'file')), 'no file key on its calls').toBe(false);
    const st = await serverState('FILES');
    expect(st.agents[R.id]?.files).toEqual([]);
    await openEnded(page, 'FILES');
  });

  await step('THEN its card shows no files count', async () => {
    await expect(card(page, R.id)).toBeVisible();
    await expect(card(page, R.id).getByTestId('agent-files')).toHaveCount(0);
    await expect(card(page, R.id).getByTestId('agent-facts'), 'no facts line at all (its change has no task count)').toHaveCount(0);
  });
  await scanView('nothing written');
});

test('crew-canvas › Full list', { tag: ['@FR-30'] }, async ({ page, step, scanView }) => {
  const M = FILES.many;

  await step('WHEN an agent has written 70 distinct files', async () => {
    const posts = recording('FILES').filter((e) => e.kind === 'tool.post' && e.agent?.id === M.id).map((e) => String(e.payload?.file ?? ''));
    expect(new Set(posts).size).toBe(70);
    const st = await serverState('FILES');
    expect(st.agents[M.id]?.files, 'the projection holds the first 64').toEqual(Array.from({ length: 64 }, (_, i) => manyFile(i + 1)));
    await openEnded(page, 'FILES');
  });

  await step('THEN its card shows "64+ files"', async () => {
    await expect(card(page, M.id).getByTestId('agent-files')).toHaveText('64+ files');
  });
  await scanView('a full list of files');
});

exportTest('crew-canvas › Redacted export', { tag: ['@FR-71', '@FR-70', '@FR-30', '@SEC-06'] }, async ({ page, step, scanView, problems, cspViolations }, info) => {
  const log = join(env('SW_E2E_CCL_RECORDINGS'), RECORDINGS.FILES.file);
  const st = { three: FILES.three.id, many: FILES.many.id };

  await step('WHEN a session is exported redacted and the export page is opened', async () => {
    const dir = makeProject(info.outputPath('project'), [{ id: FILES.session, log }]);
    const run = runExport(dir, ['-o', 'files.html']);
    await info.attach(`$ ${run.cmd}`, { body: `exit ${run.code}\n--- stdout\n${run.stdout}--- stderr\n${run.stderr}`, contentType: 'text/plain' });
    expect(run.code, run.stderr).toBe(0);
    const html = join(dir, 'files.html');
    const data = dataBlock(readFileSync(html, 'utf8'));
    expect(data.content, 'a redacted export').toBe(false);
    const keys = data.events.flatMap((e) => Object.keys((e.payload as Record<string, unknown> | undefined) ?? {}));
    expect(keys.filter((k) => k.startsWith('file')), 'no file key in the exported events').toEqual([]);
    const res = await page.goto(fileUrl(html));
    expect(res?.status() ?? 200, 'file:// load').toBe(200);
    await expect(page.getByTestId('export-notice')).toBeVisible();
    await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended');
    await expect(page.getByTestId('agent-card')).toHaveCount(4);
  });

  await step('THEN no card shows a files count, because the redacted export carries no file names', async () => {
    await expect(page.getByTestId('agent-files')).toHaveCount(0);
    await expect(page.getByTestId('run-files')).toHaveCount(0);
    expect(await cspViolations(), 'Content-Security-Policy violations').toEqual([]);
    expect(problems, 'console errors, page errors, dialogs').toEqual([]);
  });
  await scanView('redacted export: no files counts');

  await step('AND the same session exported with --include-content shows the counts (the check above can fail)', async () => {
    const dir = makeProject(info.outputPath('project-content'), [{ id: FILES.session, log }]);
    const run = runExport(dir, ['--include-content', '-o', 'files-content.html']);
    expect(run.code, run.stderr).toBe(0);
    await page.goto(fileUrl(join(dir, 'files-content.html')));
    await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended');
    await expect(page.locator(`[data-testid="agent-card"][data-key="${st.three}"] [data-testid="agent-files"]`)).toHaveText('3 files');
    await expect(page.locator(`[data-testid="agent-card"][data-key="${st.many}"] [data-testid="agent-files"]`)).toHaveText('64+ files');
    // The exportTest guard fails the test on any request that is not file: (NFR-10).
  });
  await scanView('export with content: files counts');
});

// --------------------------------------------------------- Change task progress on the card

test('crew-canvas › Change with tasks', { tag: ['@FR-30', '@FR-22', '@FR-23'] }, async ({ page, step, scanView }) => {
  const A = TASKS.auth;

  await step(`WHEN an agent of change \`${CHANGE}\` is shown and the CLI reported 3 of 10 tasks done for \`${CHANGE}\``, async () => {
    const events = recording('TASKS');
    const syncs = events.filter((e) => e.kind === 'change.sync' && e.change_id === CHANGE).map((e) => [e.payload?.completedTasks, e.payload?.totalTasks]);
    expect(syncs, 'the first sync reports 3/10, the last event 4/10').toEqual([[3, 10], [4, 10]]);
    expect(events.at(-1)).toMatchObject({ kind: 'change.sync', change_id: CHANGE });
    const total = await open(page, 'TASKS');
    await seekTo(page, total - 1, total);
    await selectChange(page, CHANGE);
    await expect(card(page, A.id)).toBeVisible();
  });

  await step('THEN its card shows "3/10 change tasks"', async () => {
    await expect(card(page, A.id).getByTestId('agent-change-tasks')).toHaveText('3/10 change tasks');
    // The label names the change's progress, never a task of the agent's own.
    await expect(card(page, A.id).getByTestId('agent-facts')).not.toContainText(/task \d/i);
  });
  await scanView('change task progress');
});

test('crew-canvas › Progress follows the CLI', { tag: ['@FR-30', '@FR-22', '@FR-23'] }, async ({ page, step, scanView }) => {
  const A = TASKS.auth;
  let total = 0;

  await step(`WHEN a later \`change.sync\` reports 4 of 10 tasks done for \`${CHANGE}\``, async () => {
    const st = await serverState('TASKS');
    expect(st.changes[CHANGE]).toMatchObject({ completed_tasks: 4, total_tasks: 10 });
    total = await open(page, 'TASKS');
    await seekTo(page, total - 1, total);
    await selectChange(page, CHANGE);
    await expect(card(page, A.id).getByTestId('agent-change-tasks')).toHaveText('3/10 change tasks');
    await page.evaluate(() => ((window as unknown as { __swNoReload?: number }).__swNoReload = 1));
    await page.getByTestId('replay-step').click();
    await expect(positionText(page)).toHaveText(pos(total, total));
  });

  await step('THEN the card shows "4/10 change tasks" without a reload', async () => {
    await expect(card(page, A.id).getByTestId('agent-change-tasks')).toHaveText('4/10 change tasks');
    expect(await page.evaluate(() => (window as unknown as { __swNoReload?: number }).__swNoReload), 'the page was not reloaded').toBe(1);
    expect(await page.evaluate(() => performance.getEntriesByType('navigation').length)).toBe(1);
  });
  await scanView('change task progress after a later sync');
});

test('crew-canvas › Unassigned agent', { tag: ['@FR-30', '@FR-33'] }, async ({ page, step, scanView }) => {
  const F = TASKS.free;

  await step('WHEN an agent has no change', async () => {
    const st = await serverState('TASKS');
    expect(st.agents[F.id]?.change_id).toBe('');
    await openEnded(page, 'TASKS');
    await selectChange(page, CHANGE);
    await expect(card(page, F.id)).toBeVisible();
  });

  await step('THEN its card shows no task progress', async () => {
    await expect(card(page, F.id).getByTestId('agent-change-tasks')).toHaveCount(0);
    // Beside it, the agent of the change shows the change's progress, and the orchestrator, which spans changes, shows none.
    await expect(card(page, TASKS.auth.id).getByTestId('agent-change-tasks')).toHaveText('4/10 change tasks');
    await expect(card(page, 'main').getByTestId('agent-change-tasks')).toHaveCount(0);
  });
  await scanView('an unassigned agent');
});

test('crew-canvas › No task count', { tag: ['@FR-30', '@FR-22'] }, async ({ page, step, scanView }) => {
  const T = TASKS.typo;

  await step("WHEN the agent's change has a total of 0 tasks", async () => {
    const st = await serverState('TASKS');
    expect(st.agents[T.id]?.change_id).toBe(TASKS.noTasks);
    expect(st.changes[TASKS.noTasks]).toMatchObject({ completed_tasks: 0, total_tasks: 0 });
    await openEnded(page, 'TASKS');
    await selectChange(page, TASKS.noTasks);
    await expect(card(page, T.id)).toBeVisible();
  });

  await step('THEN its card shows no task progress', async () => {
    await expect(card(page, T.id).getByTestId('agent-change-tasks')).toHaveCount(0);
    await expect(card(page, T.id).getByTestId('agent-facts')).toHaveCount(0);
  });
  await scanView('a change with no task count');
});

// ------------------------------------------------------------------ performance

test('crew-canvas › Twenty running agents idle without a long task', { tag: ['@FR-30', '@NFR-09'] }, async ({ page, browser, step, scanView }, info) => {
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  let peak = 0;
  let running = 0;

  await step('WHEN the golden session fanout-20 is shown at its widest point, twenty sub-agents and the orchestrator running', async () => {
    const events = recording('FANOUT20') as unknown as CrewEvent[];
    // Fold with the dashboard's reducer to find the first event after which the most agents run.
    let s = emptyState();
    events.forEach((e, i) => {
      s = apply(s, e);
      const n = Object.values(s.agents).filter((a) => a.status === 'running' && !a.paused).length;
      if (n > running) {
        running = n;
        peak = i + 1;
      }
    });
    expect(running).toBe(21);
    const total = await open(page, 'FANOUT20');
    await seekTo(page, peak, total);
    await expect(counts(page)).toHaveText('21 running · 0 blocked · 21 agents');
    await expect(page.getByTestId('run-card')).toHaveCount(20);
  });

  await step('THEN no long task over 50 ms occurs while the page idles for 3 s with every running card animating', async () => {
    // Twenty-six running cards (the orchestrator, five heads, twenty runs), each with six twinkles, a ring, and a band.
    const byName = await page.locator('[data-region="crew"]').evaluate((el) => {
      const out: Record<string, number> = {};
      for (const a of el.getAnimations({ subtree: true })) {
        if (a.playState !== 'running' || a.effect?.getComputedTiming().endTime !== Infinity) continue;
        const n = (a as CSSAnimation).animationName ?? '';
        out[n] = (out[n] ?? 0) + 1;
      }
      return out;
    });
    expect(byName, 'infinite animations running on the canvas').toEqual({ 'sw-twinkle': 26 * 6, 'sw-spin': 26, 'sw-band': 26 });
    const result = await idleTrace(page, browser, 3_000, info.outputPath('idle-trace.json'));
    await attach(info, 'idle check', result);
    expect(result.longTasks, 'long tasks (Long Tasks API) while idle').toEqual([]);
    expect(result.rendererTasks, 'renderer main-thread tasks seen in the trace').toBeGreaterThan(0);
    expect(result.longRunTasks, 'renderer main-thread tasks over 50 ms in the trace').toEqual([]);
    expect(result.frames, 'frames drawn while idle (the animations run)').toBeGreaterThan(30);
  });
  await scanView('fanout-20 at its widest');
});

/**
 * Idles for `ms` under a Chromium trace and the Long Tasks API, writes the trace to `file`, and returns
 * every task over 50 ms both saw, the longest renderer main-thread task, and the frames drawn.
 */
async function idleTrace(page: Page, browser: Browser, ms: number, file: string) {
  await page.evaluate(() => {
    const w = window as unknown as { __swLong: number[]; __swFrames: number };
    w.__swLong = [];
    w.__swFrames = 0;
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) w.__swLong.push(Math.round(e.duration));
    }).observe({ type: 'longtask' });
    const tick = () => {
      w.__swFrames += 1;
      requestAnimationFrame(tick);
    };
    requestAnimationFrame(tick);
  });
  await browser.startTracing(page, { categories: ['toplevel', 'devtools.timeline', 'disabled-by-default-devtools.timeline'] });
  await page.waitForTimeout(ms);
  const buf = await browser.stopTracing();
  const got = await page.evaluate(() => {
    const w = window as unknown as { __swLong: number[]; __swFrames: number };
    return { longTasks: w.__swLong, frames: w.__swFrames };
  });
  writeFileSync(file, buf);
  type TraceEvent = { name: string; ph: string; pid: number; tid: number; dur?: number; args?: { name?: string } };
  const evs = (JSON.parse(buf.toString('utf8')) as { traceEvents: TraceEvent[] }).traceEvents;
  const mains = new Set(evs.filter((e) => e.ph === 'M' && e.name === 'thread_name' && e.args?.name === 'CrRendererMain').map((e) => `${e.pid}:${e.tid}`));
  const tasks = evs.filter((e) => e.ph === 'X' && e.name === 'RunTask' && mains.has(`${e.pid}:${e.tid}`));
  return {
    trace: file,
    idleMs: ms,
    longTasks: got.longTasks,
    frames: got.frames,
    rendererTasks: tasks.length,
    longestTaskMs: Math.round(Math.max(0, ...tasks.map((e) => e.dur ?? 0)) / 100) / 10,
    longRunTasks: tasks.filter((e) => (e.dur ?? 0) > 50_000).map((e) => Math.round((e.dur ?? 0) / 1000)),
  };
}
