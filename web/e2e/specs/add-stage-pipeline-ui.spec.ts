// Browser check for the stage-pipeline-view capability (OpenSpec change
// add-stage-pipeline-ui; FR-23, FR-25, FR-26, FR-80, FR-84, FR-85, NFR-09,
// SEC-09). One test per scenario of
// openspec/changes/add-stage-pipeline-ui/specs/stage-pipeline-view/spec.md,
// titled "stage-pipeline-view › <scenario>", plus server-shaped variants of
// Default selection and Switch change (only the orchestrator carries a change,
// as the server writes it; agents and messages with no change stay visible
// under every change, user decision 2026-12-02); each WHEN/THEN is a step with
// a full-page screenshot, and every view gets an axe scan (FR-84).
//
// Data: `specwave demo` (add-demo-session) is not built yet, so each test
// opens a recorded session (fixed ULIDs and timestamps, no wall clock) that
// the real binary folds with the Go projector and serves: `serve` over a
// scratch store (support/crew-sessions.ts serveRecorded) for the views, and
// `specwave replay` (support/replay.ts) for the stage that advances while the
// page watches. The change.sync events have the shape the OpenSpec poller
// writes (internal/enrich/openspec: `stages`, `completedTasks`, `totalTasks`,
// `archived`, and the session status `openspec` {state, reason, version,
// notice}). Nothing is mocked between the binary and the page; each WHEN step
// reads its condition from the server's own GET /v1/state, or from the
// recording for the replay. No hook is posted, so no OpenSpec poller runs and
// the recorded status is the one shown.
//
// Languages: the -id projects prefer id-ID, so the dashboard starts in Bahasa
// Indonesia; every expected string comes from the catalog of the project's
// language (web/src/i18n/{en,id}.json).
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page, TestInfo, WorkerInfo } from '@playwright/test';
import { SessionLog, serveRecorded, type AgentRef, type Served } from '../support/crew-sessions';
import { expect, settle, test as base } from '../support/fixtures';
import { startReplay } from '../support/replay';
import { outRoot, repoRoot } from '../support/server';

// ---------------------------------------------------------------- strings

type Catalog = Record<string, string>;
const catalog = (lang: string): Catalog => JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', `${lang}.json`), 'utf8')) as Catalog;
const CATALOGS: Record<'en' | 'id', Catalog> = { en: catalog('en'), id: catalog('id') };

/** The strings of the project's language (FR-82): the -id projects prefer id-ID. */
function strings(info: TestInfo) {
  const lang: 'en' | 'id' = info.project.use.locale === 'id-ID' ? 'id' : 'en';
  const c = CATALOGS[lang];
  const msg = (k: string): string => {
    const v = c[k];
    if (v === undefined) throw new Error(`missing i18n key ${k} in ${lang}.json`);
    return v;
  };
  /** msg(k) with each {name} filled, as the components' t() does. */
  const fill = (k: string, vars: Record<string, string | number>): string =>
    msg(k).replace(/\{(\w+)\}/g, (m, n: string) => (Object.hasOwn(vars, n) ? String(vars[n]) : m));
  return { lang, msg, fill };
}
type Strings = ReturnType<typeof strings>;

// ------------------------------------------------------------- recordings

const OUT = outRoot('add-stage-pipeline-ui');
const CWD = '/workspace/project';
const MAIN: AgentRef = { id: 'main', model: 'claude-opus-4-5' };
const STAGES = ['explore', 'propose', 'specs', 'design', 'tasks', 'apply', 'verify', 'archive'] as const;
type Stage = (typeof STAGES)[number];

const BILLING = 'add-billing';
const AUTH = 'add-auth';
const TYPO = 'fix-typo';
const EXPORT = 'add-html-export';
const UI = 'add-stage-pipeline-ui';
const BOARD = 'add-change-board';

const A = {
  billingBackend: { id: 'ag-billing-backend', type: 'backend', parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet-4-5' },
  billingTester: { id: 'ag-billing-tester', type: 'tester', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
  authPlanner: { id: 'ag-auth-planner', type: 'planner', parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet-4-5' },
  authBackend: { id: 'ag-auth-backend', type: 'backend', parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet-4-5' },
  exportWriter: { id: 'ag-export-writer', type: 'writer', parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet-4-5' },
  exportReviewer: { id: 'ag-export-reviewer', type: 'reviewer', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
} satisfies Record<string, AgentRef>;

/** Planning stages done and apply running, as the CLI reports a change in apply (testdata/sessions/reconcile-basic). */
const IN_APPLY = { propose: 'done', specs: 'done', design: 'done', tasks: 'done', apply: 'running' };
/** tasks blocked on its missing specs and design (the CLI's `blocked` artifact). */
const TASKS_BLOCKED = { propose: 'done', specs: 'queued', design: 'queued', tasks: 'blocked', apply: 'queued' };
const ALL_DONE = { propose: 'done', specs: 'done', design: 'done', tasks: 'done', apply: 'done' };

/** Markup in an unavailable reason, as careless CLI error output could carry it (SEC-09). */
const MARKUP_REASON = 'exit 2: <img src=x onerror="window.__pwned=1"><script>window.__pwned=2</script> <b>bold?</b> & "quoted"';

type OpenSpecStatus = { state: string; reason?: string; version?: string; notice?: string };

const transcript = (session: string, agent: string): string => `/workspace/.claude/projects/-workspace-project/${session}/subagents/agent-${agent}.jsonl`;

/** session.start, then the session's OpenSpec status: a change.sync with no change id (internal/enrich/openspec Status). */
function begin(session: string, status: OpenSpecStatus): SessionLog {
  return new SessionLog(session)
    .add('session.start', MAIN, { payload: { cwd: CWD, permission_mode: 'default', source: 'startup', model: MAIN.model } })
    .add('change.sync', { id: 'main' }, { payload: { source: 'cli', openspec: status } });
}

/** One change as the poller writes it from `openspec status --all --json`. */
function sync(log: SessionLog, change: string, stages: Record<string, string>, done: number, total: number, archived = false): SessionLog {
  return log.add('change.sync', { id: 'main' }, { change, payload: { source: 'cli', schema: 'spec-driven', completedTasks: done, totalTasks: total, stages, archived } });
}

/**
 * The orchestrator launches a sub-agent: Agent call, spawn, brief, async result, then the agent's first tool call.
 * `change` null leaves the change off the spawn and the brief, as the adapter and the correlator write them: the
 * server gives a change only to an event that is a stage signal, so in a real run a sub-agent and its messages
 * are Unassigned and only the orchestrator, which ran the skill, has the change (docs/ARCHITECTURE.md §6, §7.2).
 * A string tags the agent and the brief, which only a sub-agent that itself set off a stage signal gets.
 */
function launch(log: SessionLog, child: AgentRef, change: string | null, call: string, brief: string, tool: string, summary: string): SessionLog {
  const tag = change === null ? {} : { change };
  return log
    .add('tool.pre', { id: 'main' }, { payload: { tool: 'Agent', call_id: call, child_type: child.type, background: true, summary: brief, prompt: brief } })
    .add('agent.spawn', child, { ...tag, payload: { transcript_path: transcript(log.id, child.id) } })
    .add('msg.brief', child, { ...tag, payload: { call_id: call, from: 'main', to: child.id, text: brief } })
    .add('tool.post', { id: 'main' }, { payload: { tool: 'Agent', call_id: call, child_id: child.id, status: 'async_launched' } })
    .add('tool.pre', { id: child.id }, { payload: { tool, call_id: `${call}_work`, summary } });
}

/**
 * Three changes: add-billing in apply with 3 of 8 tasks (two agents, three
 * messages), add-auth with tasks blocked (one agent, one message), fix-typo
 * archived. add-billing comes first in board order, but add-auth's planner
 * started a minute after the billing crew, so add-auth has the most recent
 * activity.
 */
function changesSession(): SessionLog {
  const log = begin('00000000-0000-4000-8000-0000000057a1', { state: 'available', version: '2.2.0' });
  sync(log, BILLING, IN_APPLY, 3, 8);
  sync(log, AUTH, TASKS_BLOCKED, 0, 0);
  sync(log, TYPO, ALL_DONE, 2, 2, true);
  launch(log, A.billingBackend, BILLING, 'toolu_bill_1', 'Implement the invoice store for add-billing.', 'Edit', 'internal/billing/invoice.go');
  launch(log, A.billingTester, BILLING, 'toolu_bill_2', 'Write the invoice tests for add-billing.', 'Bash', 'go test ./internal/billing/...');
  log.add('msg.report', { id: A.billingTester.id }, { change: BILLING, payload: { call_id: 'toolu_bill_2', from: A.billingTester.id, to: 'main', text: 'Invoice tests pass: 12 of 12.' } });
  log.pause(60_000);
  launch(log, A.authPlanner, AUTH, 'toolu_auth_1', 'Write the specs and design for add-auth.', 'Read', 'openspec/changes/add-auth/proposal.md');
  return log;
}

/**
 * OpenSpec unavailable with `reason`; the change is known from the skill the orchestrator ran (an inferred stage),
 * and only the orchestrator has it: its crew and their messages are Unassigned, as the server writes them (FR-25).
 */
function unavailableSession(session: string, reason: string): SessionLog {
  const log = begin(session, { state: 'unavailable', reason });
  log.add('stage.enter', { id: 'main' }, { change: AUTH, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } });
  launch(log, A.authBackend, null, 'toolu_auth_b', 'Implement the session store for add-auth.', 'Edit', 'internal/auth/session.go');
  log.add('msg.report', { id: A.authBackend.id }, { payload: { call_id: 'toolu_auth_b', from: A.authBackend.id, to: 'main', text: 'Session store written.' } });
  return log;
}

/**
 * A real apply run, as the server writes it (QA stage 5, round 2): three changes known from the CLI, add-html-export
 * first in board order and add-change-board the newest. The orchestrator ran `/openspec-apply-change add-html-export`
 * (a stage.enter with the change), so it alone has a change; two sub-agents and their four messages have none.
 */
function serverShapedSession(): SessionLog {
  const log = begin('00000000-0000-4000-8000-0000000057a6', { state: 'available', version: '2.2.0' });
  sync(log, EXPORT, IN_APPLY, 1, 5);
  sync(log, UI, { propose: 'done', specs: 'queued', design: 'queued', tasks: 'queued', apply: 'queued' }, 0, 0);
  sync(log, BOARD, {}, 0, 0);
  log.add('stage.enter', { id: 'main' }, { change: EXPORT, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } });
  launch(log, A.exportWriter, null, 'toolu_exp_1', 'Write the HTML export builder for add-html-export.', 'Edit', 'internal/export/html.go');
  launch(log, A.exportReviewer, null, 'toolu_exp_2', 'Review the export builder for add-html-export.', 'Read', 'internal/export/html.go');
  log.add('msg.report', { id: A.exportWriter.id }, { payload: { call_id: 'toolu_exp_1', from: A.exportWriter.id, to: 'main', text: 'Export builder written.' } });
  log.add('msg.report', { id: A.exportReviewer.id }, { payload: { call_id: 'toolu_exp_2', from: A.exportReviewer.id, to: 'main', text: 'Export builder reviewed.' } });
  return log;
}

/** An OpenSpec version above the tested range (FR-26): the poller still reports every change. */
function versionSession(): SessionLog {
  const log = begin('00000000-0000-4000-8000-0000000057a4', { state: 'available', version: '2.9.0', notice: 'version_above_tested' });
  sync(log, BILLING, IN_APPLY, 3, 8);
  sync(log, AUTH, TASKS_BLOCKED, 0, 0);
  launch(log, A.billingBackend, BILLING, 'toolu_bill_1', 'Implement the invoice store for add-billing.', 'Edit', 'internal/billing/invoice.go');
  log.pause(60_000);
  launch(log, A.authPlanner, AUTH, 'toolu_auth_1', 'Write the specs and design for add-auth.', 'Read', 'openspec/changes/add-auth/proposal.md');
  return log;
}

/** apply running with 7 of 8 tasks, then (2 s later) the CLI reports apply done with 8 of 8: the last event. */
function advanceSession(): SessionLog {
  const log = begin('00000000-0000-4000-8000-0000000057a5', { state: 'available', version: '2.2.0' });
  sync(log, BILLING, IN_APPLY, 7, 8);
  launch(log, A.billingBackend, BILLING, 'toolu_bill_1', 'Finish the last invoice task for add-billing.', 'Edit', 'internal/billing/invoice.go');
  log.pause(2_000);
  sync(log, BILLING, { ...IN_APPLY, apply: 'done' }, 8, 8);
  return log;
}

// ---------------------------------------------------------------- fixtures

type WorkerFixtures = { changes: Served; shaped: Served; cliMissing: Served; markup: Served; version: Served };

/** A worker-scoped server for one recording; selection lives in the page, so the read-only tests share it. */
function serving(name: string, make: () => SessionLog) {
  return async ({}, use: (s: Served) => Promise<void>, w: WorkerInfo): Promise<void> => {
    const s = await serveRecorded(join(OUT, 'servers', `w${w.workerIndex}-${w.project.name}-${name}`), make());
    await use(s);
    await s.stop();
  };
}

const test = base.extend<object, WorkerFixtures>({
  changes: [serving('changes', changesSession), { scope: 'worker' }],
  shaped: [serving('shaped', serverShapedSession), { scope: 'worker' }],
  cliMissing: [serving('cli-missing', () => unavailableSession('00000000-0000-4000-8000-0000000057a2', 'cli_missing')), { scope: 'worker' }],
  markup: [serving('markup', () => unavailableSession('00000000-0000-4000-8000-0000000057a3', MARKUP_REASON)), { scope: 'worker' }],
  version: [serving('version', versionSession), { scope: 'worker' }],
});

// ------------------------------------------------------------------ server

interface ServerChange {
  id: string;
  order: number;
  archived: boolean;
  completed_tasks: number;
  total_tasks: number;
  stages: Record<string, string>;
}
interface ServerState {
  session: { id: string };
  changes: Record<string, ServerChange>;
  agents: Record<string, { id: string; change_id: string; started_at: string | null; ended_at: string | null }>;
  messages: { id: string; change_id: string; ts: string; text: string }[];
  requests: Record<string, { change_id: string; requested_at: string | null; decided_at: string | null }>;
  openspec: { state: string; reason: string; version: string; notice: string };
}

/** GET /v1/state as the dashboard reads it: the server's projection of its current session. */
async function serverState(s: Served): Promise<ServerState> {
  const res = await fetch(`${s.origin}/v1/state`, { headers: { authorization: `Bearer ${s.token}` } });
  expect(res.status, 'GET /v1/state').toBe(200);
  const st = (await res.json()) as ServerState;
  expect(st.session.id, 'the recorded session is current').toBe(s.session);
  return st;
}

/**
 * The latest activity of each change in the server's projection, computed
 * here from the definition in the design (an agent of the change, the
 * orchestrator included, starting or ending, a message, a request), not from
 * the UI code.
 */
function latestActivity(st: ServerState): Map<string, string> {
  const out = new Map<string, string>();
  const touch = (change: string, t: string | null): void => {
    if (t === null) return;
    if (t > (out.get(change) ?? '')) out.set(change, t);
  };
  for (const a of Object.values(st.agents)) {
    // The orchestrator counts once it has a change: the server tags only it (see serverShapedSession).
    if (a.id === 'main' && a.change_id === '') continue;
    touch(a.change_id, a.started_at);
    touch(a.change_id, a.ended_at);
  }
  for (const m of st.messages) touch(m.change_id, m.ts);
  for (const r of Object.values(st.requests)) {
    touch(r.change_id, r.requested_at);
    touch(r.change_id, r.decided_at);
  }
  return out;
}

// -------------------------------------------------------------------- page

const pipelineRegion = (page: Page) => page.locator('[data-region="pipeline"]');
const pipeline = (page: Page) => page.getByTestId('stage-pipeline');
const steps = (page: Page) => page.getByTestId('stage-step');
const stepOf = (page: Page, s: Stage) => page.locator(`[data-testid="stage-step"][data-stage="${s}"]`);
const listbox = (page: Page) => page.getByRole('listbox');
const options = (page: Page) => page.getByTestId('change-option');
const option = (page: Page, id: string) => page.locator(`[data-testid="change-option"][data-change="${id}"]`);
const cards = (page: Page) => page.getByTestId('agent-card');
const bodies = (page: Page) => page.getByTestId('message-body');
const notices = (page: Page) => page.getByTestId('openspec-notices');

/** The icon shapes of StatusBadge (FR-85), for "the blocked icon". */
const BLOCKED_ICON_PATH = 'M9.5 9.5v5M14.5 9.5v5';

/** Opens the dashboard with the server's token (SEC-02: in the fragment) and waits for the stream to be applied. */
async function openDashboard(page: Page, url: string, t: Strings): Promise<void> {
  const res = await page.goto(url);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: t.msg('app.title') })).toBeVisible();
  await expect(page.locator('html'), 'the dashboard runs in the project language').toHaveAttribute('lang', t.lang);
  await expect(options(page).first()).toBeVisible({ timeout: 15_000 });
  await settle(page);
}

/** The status word and the icon of a step's badge. */
async function badgeOf(step: Locator): Promise<{ word: string; status: string; icon: string; iconHidden: string | null }> {
  const b = step.getByTestId('status-badge');
  await expect(b.locator('svg.sw-icon')).toBeVisible();
  await expect(b.locator('.sw-status__word')).toBeVisible();
  return b.evaluate((el) => ({
    word: el.querySelector('.sw-status__word')?.textContent ?? '',
    status: (el as HTMLElement).dataset.status ?? '',
    icon: el.querySelector('svg')?.innerHTML ?? '',
    iconHidden: el.querySelector('svg')?.getAttribute('aria-hidden') ?? null,
  }));
}

/** The pipeline as the page shows it: per stage its status attribute, word, current mark, and progress text. */
async function readSteps(page: Page): Promise<{ stage: string; status: string; word: string; current: string | null; tag: string; progress: string }[]> {
  return steps(page).evaluateAll((els) =>
    els.map((el) => ({
      stage: el.getAttribute('data-stage') ?? '',
      status: el.getAttribute('data-status') ?? '',
      word: el.querySelector('.sw-status__word')?.textContent ?? '',
      current: el.getAttribute('aria-current'),
      tag: el.querySelector('.sw-step__current')?.textContent ?? '',
      progress: (el.querySelector('[data-testid="stage-progress"]')?.textContent ?? '').replace(/\s+/g, ' ').trim(),
    })),
  );
}

/** Cards on the crew canvas, by agent key. */
const cardKeys = (page: Page) => cards(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.key ?? ''));
const bodyTexts = (page: Page) => bodies(page).allTextContents();

/** The page is no wider than the viewport (the 400 px projects). */
async function expectNoHorizontalScroll(page: Page): Promise<void> {
  const m = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, inner: window.innerWidth }));
  expect(m.scroll, `page width ${m.scroll} within the ${m.inner} px viewport`).toBeLessThanOrEqual(m.inner);
}

/** Pointer events the page received (a keyboard-only test must have none). */
async function trackPointer(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const w = window as unknown as { __pointer: string[] };
    w.__pointer = [];
    for (const type of ['pointerdown', 'mousedown', 'click']) {
      window.addEventListener(type, (e) => {
        if ((e as MouseEvent).detail > 0 || type !== 'click') w.__pointer.push(type);
      }, true);
    }
  });
}

// ------------------------------------------------------------------- tests

test('stage-pipeline-view › Change in apply', { tag: ['@FR-23', '@FR-85'] }, async ({ page, step, scanView, changes }, info) => {
  const t = strings(info);

  await step('WHEN the selected change has planning stages done and apply running', async () => {
    const st = await serverState(changes);
    expect(st.changes[BILLING]?.stages, 'add-billing in the projection').toEqual(IN_APPLY);
    await openDashboard(page, changes.url, t);
    await option(page, BILLING).click();
    await expect(option(page, BILLING)).toHaveAttribute('aria-selected', 'true');
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
  });

  await step('THEN the pipeline shows four done stages, apply running and marked current, and the rest queued', async () => {
    await expect(steps(page)).toHaveCount(8);
    const shown = await readSteps(page);
    expect(shown.map((s) => s.stage), 'the eight stages in order').toEqual([...STAGES]);
    const want: Record<Stage, string> = { explore: 'queued', propose: 'done', specs: 'done', design: 'done', tasks: 'done', apply: 'running', verify: 'queued', archive: 'queued' };
    for (const s of shown) {
      expect(s.status, s.stage).toBe(want[s.stage as Stage]);
      expect(s.word, `${s.stage} word`).toBe(t.msg(`status.${want[s.stage as Stage]}`));
    }
    expect(shown.filter((s) => s.status === 'done').map((s) => s.stage)).toEqual(['propose', 'specs', 'design', 'tasks']);
    expect(shown.filter((s) => s.current !== null), 'exactly one current stage').toEqual([expect.objectContaining({ stage: 'apply', current: 'step', tag: t.msg('pipeline.current') })]);
    // Each stage name is shown, and the list is a native ordered list named for the change.
    for (const s of STAGES) await expect(stepOf(page, s).locator('.sw-step__name')).toHaveText(t.msg(`stage.${s}`));
    const list = pipeline(page).getByRole('list', { name: t.fill('pipeline.for', { name: BILLING }) });
    await expect(list).toBeVisible();
    expect(await list.evaluate((el) => el.tagName)).toBe('OL');
    await expect(list.getByRole('listitem')).toHaveCount(8);
    await expectNoHorizontalScroll(page);
    await scanView('pipeline: change in apply');
  });
});

test('stage-pipeline-view › Blocked stage', { tag: ['@FR-23', '@FR-85'] }, async ({ page, step, scanView, changes }, info) => {
  const t = strings(info);

  await step('WHEN the tasks stage is blocked', async () => {
    const st = await serverState(changes);
    expect(st.changes[AUTH]?.stages.tasks, 'add-auth tasks in the projection').toBe('blocked');
    await openDashboard(page, changes.url, t);
    // add-auth is selected by default (most recent activity, see Default selection).
    await expect(pipeline(page)).toHaveAttribute('data-change', AUTH);
  });

  await step('THEN it shows the word "Blocked" and the blocked icon', async () => {
    const tasks = stepOf(page, 'tasks');
    await expect(tasks).toHaveAttribute('data-status', 'blocked');
    const blocked = await badgeOf(tasks);
    expect(blocked.word).toBe(t.msg('status.blocked'));
    if (t.lang === 'en') expect(blocked.word).toBe('Blocked');
    expect(blocked.status).toBe('blocked');
    expect(blocked.icon, 'the blocked icon (two bars in a circle)').toContain(BLOCKED_ICON_PATH);
    expect(blocked.iconHidden, 'the icon is decorative; the word is the name').toBe('true');
    // Never colour alone (FR-85): the other statuses on screen have their own word and their own icon.
    const done = await badgeOf(stepOf(page, 'propose'));
    const queued = await badgeOf(stepOf(page, 'specs'));
    expect([done.word, queued.word]).toEqual([t.msg('status.done'), t.msg('status.queued')]);
    expect(new Set([blocked.icon, done.icon, queued.icon]).size, 'three distinct icon shapes').toBe(3);
    // The blocked stage is the current one: nothing runs, so the last blocked stage is where the change is.
    await expect(tasks).toHaveAttribute('aria-current', 'step');
    // The switcher repeats the change's current stage with the same word and icon.
    const entry = option(page, AUTH);
    await expect(entry.locator('.sw-change__stage')).toHaveText(t.msg('stage.tasks'));
    expect((await badgeOf(entry)).icon).toContain(BLOCKED_ICON_PATH);
    await scanView('pipeline: blocked stage');
  });
});

test('stage-pipeline-view › Progress shown', { tag: ['@FR-23'] }, async ({ page, step, scanView, changes }, info) => {
  const t = strings(info);

  await step('WHEN the projection reports 3 completed of 8 tasks', async () => {
    const st = await serverState(changes);
    expect(st.changes[BILLING]).toMatchObject({ completed_tasks: 3, total_tasks: 8 });
    await openDashboard(page, changes.url, t);
    await option(page, BILLING).click();
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
  });

  await step('THEN the apply stage shows "3 / 8"', async () => {
    const progress = stepOf(page, 'apply').getByTestId('stage-progress');
    await expect(progress).toBeVisible();
    await expect(progress).toHaveText(`3 / 8 ${t.msg('pipeline.tasks')}`, { useInnerText: true });
    await expect(progress.locator('span').first()).toHaveText('3 / 8');
    await expect(pipeline(page).getByTestId('stage-progress'), 'progress on apply only').toHaveCount(1);
    // The switcher shows the same count beside the change.
    await expect(option(page, BILLING)).toContainText(t.fill('switcher.tasks', { done: 3, total: 8 }));
    await scanView('pipeline: task progress');
  });
});

test('stage-pipeline-view › Switch change', { tag: ['@FR-80', '@FR-42', '@FR-30'] }, async ({ page, step, scanView, changes }, info) => {
  const t = strings(info);
  let st: ServerState | undefined;

  await step(`WHEN the user selects ${BILLING} in the switcher`, async () => {
    st = await serverState(changes);
    await openDashboard(page, changes.url, t);
    // Before: the default selection, add-auth, scopes all three views.
    await expect(pipeline(page)).toHaveAttribute('data-change', AUTH);
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.authPlanner.id]);
    await option(page, BILLING).click();
    await expect(option(page, BILLING)).toHaveAttribute('aria-selected', 'true');
    await expect(option(page, AUTH)).toHaveAttribute('aria-selected', 'false');
  });

  await step(`THEN the pipeline, crew canvas, and message stream show ${BILLING}`, async () => {
    // Pipeline.
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
    await expect(pipeline(page).locator('.sw-pipeline__for')).toHaveText(t.fill('pipeline.for', { name: BILLING }));
    // Crew canvas: the orchestrator and add-billing's agents, in one section for the change.
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.billingBackend.id, A.billingTester.id]);
    const sections = page.getByTestId('crew-section');
    await expect(sections).toHaveCount(1);
    await expect(sections).toHaveAttribute('data-change', BILLING);
    await expect(sections.locator('.sw-crew__section-name')).toHaveText(t.fill('crew.section', { name: BILLING }));
    // Message stream: add-billing's messages from the server's projection, newest first.
    const want = st!.messages.filter((m) => m.change_id === BILLING).map((m) => m.text).reverse();
    expect(want).toHaveLength(3);
    await expect.poll(() => bodyTexts(page)).toEqual(want);
    await expect(page.getByText('Write the specs and design for add-auth.', { exact: true })).toHaveCount(0);
    await scanView(`switched to ${BILLING}`);
  });
});

test('stage-pipeline-view › Default selection', { tag: ['@FR-80'] }, async ({ page, step, scanView, changes }, info) => {
  const t = strings(info);
  let latest = '';

  await step('WHEN the dashboard loads with several changes', async () => {
    const st = await serverState(changes);
    expect(Object.keys(st.changes).sort()).toEqual([AUTH, BILLING, TYPO]);
    const activity = latestActivity(st);
    const live = Object.values(st.changes).filter((c) => !c.archived).map((c) => c.id);
    latest = live.sort((a, b) => ((activity.get(b) ?? '') > (activity.get(a) ?? '') ? 1 : -1))[0]!;
    expect(latest, 'the change with the most recent activity, from the server projection').toBe(AUTH);
    // Not simply the first change in board order.
    expect(st.changes[BILLING]!.order).toBeLessThan(st.changes[AUTH]!.order);
    await openDashboard(page, changes.url, t);
  });

  await step('THEN the change with the most recent activity is selected', async () => {
    await expect(page.locator('[data-testid="change-option"][aria-selected="true"]')).toHaveCount(1);
    await expect(option(page, latest)).toHaveAttribute('aria-selected', 'true');
    await expect(listbox(page)).toHaveAttribute('aria-activedescendant', (await option(page, latest).getAttribute('id'))!);
    await expect(pipeline(page)).toHaveAttribute('data-change', latest);
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.authPlanner.id]);
    await expect.poll(() => bodyTexts(page)).toEqual(['Write the specs and design for add-auth.']);
    // The list: newest activity first, archived last, with the counts of active and archived changes.
    await expect(options(page)).toHaveCount(3);
    expect(await options(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-change')))).toEqual([AUTH, BILLING, TYPO]);
    await expect(option(page, TYPO)).toHaveClass(/sw-change--archived/);
    await expect(page.getByTestId('change-counts')).toHaveText(t.fill('switcher.counts', { active: 2, archived: 1 }));
    await expect(listbox(page)).toHaveAccessibleName(t.msg('switcher.list'));
    await scanView('default selection');
  });
});

// The session the server really writes: only the orchestrator carries a change. Run on its own page, after the
// scenario tests above, so a regression in either the activity rule or the scope fails here and not only there.
test('stage-pipeline-view › Default selection, server-shaped session', { tag: ['@FR-80', '@FR-25', '@FR-33'] }, async ({ page, step, scanView, shaped }, info) => {
  const t = strings(info);
  let st: ServerState | undefined;

  await step('WHEN only the orchestrator has a change and its change is not the newest in board order', async () => {
    st = await serverState(shaped);
    expect(st.agents.main?.change_id, 'the orchestrator ran the skill for the change').toBe(EXPORT);
    const subs = Object.values(st.agents).filter((a) => a.id !== 'main');
    expect(subs.map((a) => a.change_id), 'the sub-agents have no change').toEqual(['', '']);
    expect(st.messages.map((m) => m.change_id), 'the messages have no change').toEqual(['', '', '', '']);
    expect(Object.keys(st.changes).sort()).toEqual([BOARD, EXPORT, UI]);
    expect(st.changes[EXPORT]!.order).toBeLessThan(st.changes[BOARD]!.order);
    await openDashboard(page, shaped.url, t);
  });

  await step('THEN the orchestrator\'s change is selected, and the crew and the messages show under it', async () => {
    await expect(option(page, EXPORT)).toHaveAttribute('aria-selected', 'true');
    await expect(pipeline(page)).toHaveAttribute('data-change', EXPORT);
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.exportWriter.id, A.exportReviewer.id]);
    const want = st!.messages.map((m) => m.text).reverse();
    expect(want).toHaveLength(4);
    await expect.poll(() => bodyTexts(page)).toEqual(want);
    await expect(page.getByText(t.msg('stream.empty'), { exact: true })).toHaveCount(0);
    await scanView('server-shaped session: default selection');
  });
});

test('stage-pipeline-view › Switch change, server-shaped session', { tag: ['@FR-80', '@FR-25', '@FR-33'] }, async ({ page, step, scanView, shaped }, info) => {
  const t = strings(info);

  await step(`WHEN the user selects ${BOARD} in the switcher`, async () => {
    await openDashboard(page, shaped.url, t);
    await expect(pipeline(page)).toHaveAttribute('data-change', EXPORT);
    await option(page, BOARD).click();
    await expect(option(page, BOARD)).toHaveAttribute('aria-selected', 'true');
  });

  await step('THEN the pipeline follows, and the Unassigned crew and messages stay on the canvas and in the stream', async () => {
    await expect(pipeline(page)).toHaveAttribute('data-change', BOARD);
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.exportWriter.id, A.exportReviewer.id]);
    await expect(bodies(page)).toHaveCount(4);
    // They sit in the trailing Unassigned group, never under the change they do not belong to.
    const sections = page.getByTestId('crew-section');
    await expect(sections).toHaveCount(1);
    await expect(sections).toHaveAttribute('data-change', '');
    await scanView(`server-shaped session: switched to ${BOARD}`);
  });

  await step('AND picking Unassigned shows them alone', async () => {
    await option(page, '').click();
    await expect(option(page, '')).toHaveAttribute('aria-selected', 'true');
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.exportWriter.id, A.exportReviewer.id]);
    await expect(bodies(page)).toHaveCount(4);
  });
});

test('stage-pipeline-view › CLI missing', { tag: ['@FR-25'] }, async ({ page, step, scanView, cliMissing }, info) => {
  const t = strings(info);

  await step('WHEN the session state says the OpenSpec CLI was not found', async () => {
    const st = await serverState(cliMissing);
    expect(st.openspec).toEqual({ state: 'unavailable', reason: 'cli_missing', version: '', notice: '' });
    await openDashboard(page, cliMissing.url, t);
  });

  await step('THEN the pipeline region shows a notice explaining that and the crew canvas still renders', async () => {
    const region = pipelineRegion(page);
    const notice = region.locator('[data-notice="unavailable"]');
    await expect(notice).toBeVisible();
    await expect(notice.getByText(t.msg('openspec.unavailable'), { exact: true })).toBeVisible();
    await expect(notice.getByText(t.msg('openspec.reason.cli_missing'), { exact: true })).toBeVisible();
    await expect(notice.getByTestId('openspec-reason')).toHaveText(t.fill('openspec.reason', { reason: 'cli_missing' }));
    await expect(notice.getByText(t.msg('openspec.unavailable.hint'), { exact: true })).toBeVisible();
    await expect(page.getByRole('group', { name: t.msg('openspec.unavailable') })).toBeVisible();
    // The pipeline is hidden.
    await expect(pipeline(page)).toHaveCount(0);
    await expect(steps(page)).toHaveCount(0);
    // The crew canvas and the message stream still work.
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.authBackend.id]);
    await expect(page.getByRole('tree', { name: t.msg('crew.tree') })).toBeVisible();
    await expect.poll(() => bodyTexts(page)).toEqual(['Session store written.', 'Implement the session store for add-auth.']);
    // The switcher still lists the change the skills named.
    await expect(option(page, AUTH)).toHaveAttribute('aria-selected', 'true');
    await expectNoHorizontalScroll(page);
    await scanView('openspec unavailable: cli_missing');
  });
});

test('stage-pipeline-view › Reason rendered as text', { tag: ['@SEC-09', '@FR-25'] }, async ({ page, step, scanView, markup, requests }, info) => {
  const t = strings(info);
  const dialogs: string[] = [];
  page.on('dialog', (d) => {
    dialogs.push(`${d.type()}: ${d.message()}`);
    void d.dismiss();
  });

  await step('WHEN the unavailable reason contains markup characters from CLI error output', async () => {
    const st = await serverState(markup);
    expect(st.openspec).toMatchObject({ state: 'unavailable', reason: MARKUP_REASON });
    await openDashboard(page, markup.url, t);
  });

  await step('THEN the notice shows them literally and creates no element', async () => {
    const reason = page.getByTestId('openspec-reason');
    await expect(reason).toHaveText(t.fill('openspec.reason', { reason: MARKUP_REASON }));
    expect(await reason.evaluate((el) => el.childElementCount), 'the reason is one text node').toBe(0);
    expect(await reason.evaluate((el) => el.textContent)).toContain('<script>window.__pwned=2</script>');
    const notice = page.locator('[data-notice="unavailable"]');
    expect(await notice.locator('img, script, b').count(), 'no element from the reason').toBe(0);
    // An unknown reason gets no explaining sentence, only its literal text.
    for (const code of ['cli_missing', 'no_openspec_root', 'timeout', 'exit_error']) {
      await expect(notice.getByText(t.msg(`openspec.reason.${code}`), { exact: true })).toHaveCount(0);
    }
    await settle(page);
    const after = await page.evaluate(() => ({
      scripts: [...document.scripts].filter((s) => s.textContent?.includes('__pwned')).length,
      // The header logo is the page's own image; none may come from the reason.
      injectedImages: [...document.images].filter((i) => i.getAttribute('src') === 'x' || i.closest('[data-region="pipeline"]') !== null).length,
      handlers: document.querySelectorAll('[onerror], [onload], [onclick]').length,
      pwned: (window as unknown as { __pwned?: number }).__pwned ?? null,
    }));
    expect(after).toEqual({ scripts: 0, injectedImages: 0, handlers: 0, pwned: null });
    expect(dialogs, 'no script ran').toEqual([]);
    expect(requests.filter((u) => /\/x(\?|$)/.test(new URL(u).pathname)), 'no image was fetched').toEqual([]);
    await scanView('openspec unavailable: markup reason');
  });
});

test('stage-pipeline-view › Untested version', { tag: ['@FR-26', '@FR-84'] }, async ({ page, step, scanView, version }, info) => {
  const t = strings(info);
  const text = t.fill('openspec.notice.version_above_tested', { version: '2.9.0' });

  await step('WHEN the session state reports an untested OpenSpec version', async () => {
    const st = await serverState(version);
    expect(st.openspec).toEqual({ state: 'available', reason: '', version: '2.9.0', notice: 'version_above_tested' });
    await openDashboard(page, version.url, t);
  });

  await step('THEN a dismissible notice names the version and all panels remain usable', async () => {
    const notice = page.locator('[data-notice="version"]');
    await expect(notice).toBeVisible();
    await expect(notice.getByTestId('openspec-version-notice')).toHaveText(text);
    expect(text).toContain('2.9.0');
    await expect(page.getByRole('group', { name: t.msg('openspec.notice.label') })).toBeVisible();
    await scanView('version notice shown');
    // Panels stay usable while it shows: the pipeline, the switcher by keyboard, the canvas, the stream.
    await expect(pipeline(page)).toHaveAttribute('data-change', AUTH);
    await expect(steps(page)).toHaveCount(8);
    await listbox(page).focus();
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('Enter');
    await expect(option(page, BILLING)).toHaveAttribute('aria-selected', 'true');
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.billingBackend.id]);
    await page.locator(`[data-testid="agent-card"][data-key="${A.billingBackend.id}"]`).click();
    await expect(page.getByTestId('agent-detail')).toHaveAttribute('data-agent', A.billingBackend.id);
    await expect.poll(() => bodyTexts(page)).toEqual(['Implement the invoice store for add-billing.']);
    // At 560 px or less the drawer is a modal sheet (agent-detail-drawer, ADR-080): the notice behind it is inert,
    // so the viewer closes the sheet with Escape first. Wide, the non-modal drawer stays open beside the notice.
    const sheet = (await page.getByTestId('agent-detail').getAttribute('data-mode')) === 'sheet';
    if (sheet) {
      await page.keyboard.press('Escape');
      await expect(page.getByTestId('agent-detail')).toHaveCount(0);
    }
    // Dismiss with the keyboard.
    const dismiss = notice.getByRole('button', { name: t.msg('openspec.dismiss') });
    await dismiss.focus();
    await page.keyboard.press('Enter');
    await expect(notice).toHaveCount(0);
    await expect(notices(page)).toHaveCount(0);
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
    if (!sheet) await expect(page.getByTestId('agent-detail')).toBeVisible();
    await scanView('version notice dismissed');
  });
});

test('stage-pipeline-view › Keyboard switch', { tag: ['@FR-84', '@NFR-09', '@FR-80'] }, async ({ page, step, scanView, changes }, info) => {
  const t = strings(info);
  await trackPointer(page);
  await openDashboard(page, changes.url, t);

  await step('WHEN the switcher has focus and the user uses arrow keys and Enter', async () => {
    await page.locator('body').focus();
    let reached = false;
    for (let i = 0; i < 40 && !reached; i++) {
      await page.keyboard.press('Tab');
      reached = await listbox(page).evaluate((el) => el === document.activeElement);
    }
    expect(reached, 'Tab reaches the switcher').toBe(true);
    await expect(listbox(page)).toHaveAttribute('aria-activedescendant', (await option(page, AUTH).getAttribute('id'))!);
    // The active option shows a visible focus ring.
    const ring = await option(page, AUTH).evaluate((el) => getComputedStyle(el).outlineStyle);
    expect(ring, 'focus ring on the active option').not.toBe('none');
    await page.keyboard.press('ArrowDown');
    await expect(listbox(page)).toHaveAttribute('aria-activedescendant', (await option(page, BILLING).getAttribute('id'))!);
    await expect(option(page, AUTH), 'moving is not choosing').toHaveAttribute('aria-selected', 'true');
    await page.keyboard.press('Enter');
  });

  await step('THEN the selected change changes without a pointer', async () => {
    await expect(option(page, BILLING)).toHaveAttribute('aria-selected', 'true');
    await expect(option(page, AUTH)).toHaveAttribute('aria-selected', 'false');
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
    await expect.poll(() => cardKeys(page)).toEqual(['main', A.billingBackend.id, A.billingTester.id]);
    // End and Space select the last (archived) change; Home and Enter the first.
    await page.keyboard.press('End');
    await page.keyboard.press(' ');
    await expect(option(page, TYPO)).toHaveAttribute('aria-selected', 'true');
    await expect(pipeline(page)).toHaveAttribute('data-change', TYPO);
    await expect(stepOf(page, 'archive')).toHaveAttribute('aria-current', 'step');
    await page.keyboard.press('Home');
    await page.keyboard.press('Enter');
    await expect(option(page, AUTH)).toHaveAttribute('aria-selected', 'true');
    // Type-ahead: typing a name moves to it, Enter selects it.
    await page.keyboard.type('add-b');
    await expect(listbox(page)).toHaveAttribute('aria-activedescendant', (await option(page, BILLING).getAttribute('id'))!);
    await page.keyboard.press('Enter');
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
    await expect(listbox(page), 'focus stayed in the switcher').toBeFocused();
    expect(await page.evaluate(() => (window as unknown as { __pointer: string[] }).__pointer), 'no pointer event').toEqual([]);
    await scanView('switched by keyboard');
  });
});

test('stage-pipeline-view › Stage advances with reduced motion', { tag: ['@NFR-09', '@FR-23', '@motion'] }, async ({ page, step, scanView }, info) => {
  const t = strings(info);
  const dir = join(OUT, 'recordings');
  mkdirSync(dir, { recursive: true });
  const file = join(dir, 'stage-advance.events.jsonl');
  writeFileSync(file, advanceSession().jsonl(), { mode: 0o600 });
  const project = join(OUT, 'replay-project', info.project.name);
  mkdirSync(project, { recursive: true });
  const srv = await startReplay(file, ['--speed', '8'], project);
  const reducedFromStart = info.project.use.reducedMotion === 'reduce';
  // Transitions and animations that start inside the pipeline region, recorded from the first paint.
  await page.addInitScript(() => {
    const w = window as unknown as { __pipelineMotion: string[] };
    w.__pipelineMotion = [];
    for (const type of ['transitionrun', 'transitionstart', 'animationstart']) {
      document.addEventListener(type, (e) => {
        const el = e.target as Element;
        if (el.closest?.('[data-region="pipeline"]')) w.__pipelineMotion.push(`${type} ${el.className} ${(e as TransitionEvent).propertyName ?? (e as AnimationEvent).animationName}`);
      }, true);
    }
  });
  const announce = page.getByTestId('pipeline-announce');
  const motion = () => page.evaluate(() => (window as unknown as { __pipelineMotion: string[] }).__pipelineMotion);

  try {
    await page.goto(srv.link);
    await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended', { timeout: 20_000 });
    await expect(stepOf(page, 'apply')).toHaveAttribute('data-status', 'done');

    if (reducedFromStart) {
      expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches), 'reduced motion from the first paint').toBe(true);
    } else {
      await step('control: with motion allowed, a step has a timed transition', async () => {
        await page.emulateMedia({ reducedMotion: 'no-preference' });
        const d = await stepOf(page, 'apply').evaluate((el) => getComputedStyle(el).transitionDuration);
        expect(parseFloat(d), `transition-duration ${d}`).toBeGreaterThan(0);
      });
    }

    await step('WHEN apply changes from running to done with reduced motion preferred', async () => {
      await page.emulateMedia({ reducedMotion: 'reduce' });
      expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(true);
      // Back one event (the scrubber, by keyboard): apply running, 7 of 8; then step to the recorded change.sync.
      await page.getByTestId('replay-scrubber').focus();
      await page.keyboard.press('ArrowLeft');
      await expect(stepOf(page, 'apply')).toHaveAttribute('data-status', 'running');
      await expect(stepOf(page, 'apply').getByTestId('stage-progress').locator('span').first()).toHaveText('7 / 8');
      await page.evaluate(() => {
        (window as unknown as { __pipelineMotion: string[] }).__pipelineMotion = [];
      });
      await page.getByTestId('replay-step').click();
      await expect(stepOf(page, 'apply')).toHaveAttribute('data-status', 'done');
    });

    await step('THEN the step updates without a transition and screen readers hear the new status', async () => {
      const apply = await badgeOf(stepOf(page, 'apply'));
      expect(apply).toMatchObject({ word: t.msg('status.done'), status: 'done' });
      await expect(stepOf(page, 'apply').getByTestId('stage-progress').locator('span').first()).toHaveText('8 / 8');
      // No transition or animation ran, and every step computes zero durations.
      expect(await motion(), 'transitions or animations started in the pipeline').toEqual([]);
      const timing = await steps(page).evaluateAll((els) => els.map((el) => {
        const cs = getComputedStyle(el);
        return { stage: el.getAttribute('data-stage'), transition: cs.transitionDuration, animation: cs.animationDuration };
      }));
      for (const s of timing) {
        expect(s.transition.split(',').every((d) => parseFloat(d) === 0), `${s.stage} transition ${s.transition}`).toBe(true);
        expect(s.animation.split(',').every((d) => parseFloat(d) === 0), `${s.stage} animation ${s.animation}`).toBe(true);
      }
      const running = await page.evaluate(() =>
        document.getAnimations().filter((a) => a.playState === 'running' && (a.effect as KeyframeEffect | null)?.target?.closest?.('[data-region="pipeline"]')).length,
      );
      expect(running, 'nothing in the pipeline is animating').toBe(0);
      // The polite live region says it.
      await expect(announce).toHaveAttribute('role', 'status');
      await expect(announce).toHaveText(t.fill('pipeline.announce', { name: BILLING, stage: t.msg('stage.apply'), status: t.msg('status.done') }));
      await expect(page.getByRole('status').filter({ hasText: t.fill('pipeline.announce', { name: BILLING, stage: t.msg('stage.apply'), status: t.msg('status.done') }) })).toHaveCount(1);
      await scanView('stage advanced, reduced motion');
    });
  } finally {
    const code = await srv.stop();
    expect(code, 'replay exits 0 after an interrupt').toBe(0);
  }
});
