// Browser check for the change-board capability (OpenSpec change
// add-change-board; FR-74, FR-76, FR-80, FR-84, FR-85, NFR-09, NFR-10,
// SEC-09). One test per scenario of
// openspec/changes/add-change-board/specs/change-board/spec.md, titled
// "change-board › <scenario>"; each WHEN/THEN is a step with a full-page
// screenshot, and every view gets an axe scan (FR-84).
//
// Data: `specwave demo` (add-demo-session) is not in this binary, so each
// test opens a session that the real binary folds with the Go projector and
// serves:
// - A recorded four-lane session (fixed ULIDs and timestamps, no wall clock)
//   served by `serve` over a scratch store (support/crew-sessions.ts
//   serveRecorded), written the way the server writes it: change.sync events
//   as the OpenSpec poller emits them (internal/enrich/openspec: one per change
//   with the list entry's counts and `status` word; a change that moved to the
//   archive repeats its last view with `archived: true`, resolveGoneLocked),
//   and a change on an agent only from a stage signal that agent set off
//   (stage.enter from internal/enrich/stage), so a sub-agent without one stays
//   Unassigned (FR-33). No hook is posted, so no poller runs for it.
// - "Counts after reconciliation" runs a live `serve` whose OpenSpec poller
//   runs a fake `openspec` answering with the recorded 2.2.0 CLI output
//   (testdata/openspec/2.2.0/cli), as cmd/specwave
//   TestBinaryReconcilerEndToEnd_FR22 does: a recorded SessionStart hook
//   starts the session and its poller, and the test edits the CLI's list
//   between cycles, as a user ticking the last task would.
// - "Change completes with reduced motion" replays a recording with
//   `specwave replay` and steps its last event, the change.sync that
//   completes add-auth, from the replay controls.
// - "Title rendered as text": no event sets a change title (no OpenSpec JSON
//   output from 1.11 to 2.3 carries one, so `title` is "" in every projection
//   the server builds), so this test rewrites one field of the server's own
//   GET /v1/state answer: the title of add-auth becomes markup. It is the only
//   place where anything between the binary and the page is changed.
//
// Languages: the -id projects prefer id-ID, so the dashboard starts in Bahasa
// Indonesia; every expected string comes from the catalog of the project's
// language (web/src/i18n/{en,id}.json).
import { spawn } from 'node:child_process';
import { copyFileSync, createWriteStream, existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { join } from 'node:path';
import type { Locator, Page, TestInfo, WorkerInfo } from '@playwright/test';
import { NAME } from '../../src/brand';
import { SessionLog, serveRecorded, type AgentRef, type Served } from '../support/crew-sessions';
import { expect, settle, test as base } from '../support/fixtures';
import { BIN, startReplay } from '../support/replay';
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
  /** The plural form the components' tn() picks: `${base}.<category>`, else `${base}.other`. */
  const plural = (base: string, n: number): string => {
    const key = [`${base}.${new Intl.PluralRules(lang).select(n)}`, `${base}.other`].find((k) => c[k] !== undefined) ?? `${base}.other`;
    return fill(key, { n });
  };
  /** A lane's name. */
  const lane = (id: LaneId): string => msg(`board.lane.${id}`);
  return { lang, msg, fill, plural, lane };
}
type Strings = ReturnType<typeof strings>;

/** What CSS `text-transform: capitalize` shows for a one-word stage name. */
const capitalize = (s: string): string => s.charAt(0).toUpperCase() + s.slice(1);

// ------------------------------------------------------------- recordings

const OUT = outRoot('add-change-board');
const CWD = '/workspace/project';
const MAIN: AgentRef = { id: 'main', model: 'claude-opus-4-5' };

const LANES = ['no-tasks', 'in-progress', 'complete', 'archived'] as const;
type LaneId = (typeof LANES)[number];

const SEARCH = 'add-search'; // no tasks yet
const AUTH = 'add-auth'; // 3 of 8, apply running, two running agents
const BILLING = 'add-billing'; // 8 of 8
const TYPO = 'fix-typo'; // archived with every task done

const SESSION = {
  board: '00000000-0000-4000-8000-00000000cb01',
  archive: '00000000-0000-4000-8000-00000000cb02',
  move: '00000000-0000-4000-8000-00000000cb03',
  live: '00000000-0000-4000-8000-00000000cb04',
};

const A = {
  authBackend: { id: 'ag-auth-backend', type: 'backend', parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet-4-5' },
  authReviewer: { id: 'ag-auth-reviewer', type: 'reviewer', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
  docsWriter: { id: 'ag-docs-writer', type: 'docs-writer', parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet-4-5' },
} satisfies Record<string, AgentRef>;

/** Planning done and apply running, as the CLI reports a change in apply (testdata/sessions/reconcile-basic). */
const IN_APPLY = { propose: 'done', specs: 'done', design: 'done', tasks: 'done', apply: 'running' };
const ALL_DONE = { propose: 'done', specs: 'done', design: 'done', tasks: 'done', apply: 'done' };
/** Only the proposal written: no tasks.md yet, so no tasks to count. */
const PROPOSED = { propose: 'done', specs: 'queued', design: 'queued', tasks: 'queued', apply: 'queued' };

type OpenSpecStatus = { state: string; reason?: string; version?: string; notice?: string };

const transcript = (session: string, agent: string): string => `/workspace/.claude/projects/-workspace-project/${session}/subagents/agent-${agent}.jsonl`;

/** session.start, then the session's OpenSpec status: a change.sync with no change id (internal/enrich/openspec Status). */
function begin(session: string, status: OpenSpecStatus): SessionLog {
  return new SessionLog(session)
    .add('session.start', MAIN, { payload: { cwd: CWD, permission_mode: 'default', source: 'startup', model: MAIN.model } })
    .add('change.sync', { id: 'main' }, { payload: { source: 'cli', openspec: status } });
}

/** One change as the poller writes it: the status run's stages, and the list entry's counts and `status` word. */
function sync(log: SessionLog, change: string, stages: Record<string, string>, done: number, total: number, word: string, archived = false): SessionLog {
  return log.add('change.sync', { id: 'main' }, {
    change,
    payload: { source: 'cli', schema: 'spec-driven', completedTasks: done, totalTasks: total, status: word, stages, archived },
  });
}

/** The poller's event for a change whose folder moved under changes/archive/: its last view, archived (resolveGoneLocked). */
function archive(log: SessionLog, change: string, stages: Record<string, string>, done: number, total: number, word: string): SessionLog {
  return sync(log, change, { ...stages, archive: 'done' }, done, total, word, true);
}

/**
 * A stage signal set off by `agent` (internal/enrich/stage): its tool call,
 * then the stage.enter the detector derives from it, which carries the change
 * and so gives that agent the change (the only way an agent gets one, FR-33).
 */
function signal(log: SessionLog, agent: string, change: string, stage: string, source: 'skill' | 'bash', name: string, tool: string, summary: string): SessionLog {
  log.add('tool.pre', { id: agent }, { payload: { tool, call_id: `toolu_${agent}_${stage}`, summary } });
  const trigger = log.lastId();
  return log.add('stage.enter', { id: agent }, { change, stage: { id: stage, status: 'running' }, payload: { source, signal: name, trigger_id: trigger } });
}

/** The orchestrator launches a sub-agent: Agent call, spawn, brief, async result, the agent's first tool call; no change on any of them. */
function launch(log: SessionLog, child: AgentRef, call: string, brief: string, tool: string, summary: string): SessionLog {
  return log
    .add('tool.pre', { id: 'main' }, { payload: { tool: 'Agent', call_id: call, child_type: child.type, background: true, summary: brief, prompt: brief } })
    .add('agent.spawn', child, { payload: { transcript_path: transcript(log.id, child.id) } })
    .add('msg.brief', child, { payload: { call_id: call, from: 'main', to: child.id, text: brief } })
    .add('tool.post', { id: 'main' }, { payload: { tool: 'Agent', call_id: call, child_id: child.id, status: 'async_launched' } })
    .add('tool.pre', { id: child.id }, { payload: { tool, call_id: `${call}_work`, summary } });
}

/**
 * The four-lane session: add-search with no tasks, add-auth with 3 of 8,
 * add-billing with 8 of 8, and fix-typo archived after every task was done
 * (the CLI still reported `complete` for it). The orchestrator runs the apply
 * skill for add-auth, and its backend sub-agent reads the task list through
 * the CLI (a stage signal of its own, for a stage that is already done, so no
 * stage moves): both have add-auth and run. The reviewer also set off a stage
 * signal for add-auth but has finished, and the docs writer set off none (it
 * stays Unassigned), so add-auth has two running agents.
 */
function boardSession(): SessionLog {
  const log = begin(SESSION.board, { state: 'available', version: '2.2.0' });
  // The poller's first cycle: one change.sync per change, in name order.
  sync(log, AUTH, IN_APPLY, 3, 8, 'in-progress');
  sync(log, BILLING, ALL_DONE, 8, 8, 'complete');
  sync(log, SEARCH, PROPOSED, 0, 0, 'no-tasks');
  sync(log, TYPO, ALL_DONE, 2, 2, 'complete');
  archive(log, TYPO, ALL_DONE, 2, 2, 'complete');
  signal(log, 'main', AUTH, 'apply', 'skill', 'openspec-apply-change', 'Skill', 'openspec-apply-change');
  launch(log, A.authBackend, 'toolu_auth_1', 'Implement the session store for add-auth.', 'Edit', 'internal/auth/session.go');
  launch(log, A.authReviewer, 'toolu_auth_2', 'Review the session store for add-auth.', 'Read', 'internal/auth/session.go');
  launch(log, A.docsWriter, 'toolu_docs_1', 'Describe the new login in the README.', 'Edit', 'README.md');
  signal(log, A.authBackend.id, AUTH, 'tasks', 'bash', 'openspec instructions', 'Bash', 'openspec instructions tasks --change add-auth --json');
  signal(log, A.authReviewer.id, AUTH, 'apply', 'bash', 'openspec instructions', 'Bash', 'openspec instructions apply --change add-auth --json');
  log.add('msg.report', { id: A.authReviewer.id }, { payload: { call_id: 'toolu_auth_2', from: A.authReviewer.id, to: 'main', text: 'Session store reviewed: no findings.' } });
  log.add('agent.stop', { id: A.authReviewer.id }, { payload: { exit: 'done' } });
  return log;
}

/** Eleven archived changes (one more than the lane shows open) and one in progress. */
const ARCHIVED_MANY = Array.from({ length: 11 }, (_, i) => `old-change-${String(i + 1).padStart(2, '0')}`);
function archiveSession(): SessionLog {
  const log = begin(SESSION.archive, { state: 'available', version: '2.2.0' });
  sync(log, AUTH, IN_APPLY, 3, 8, 'in-progress');
  for (const id of ARCHIVED_MANY) {
    sync(log, id, ALL_DONE, 1, 1, 'complete');
    archive(log, id, ALL_DONE, 1, 1, 'complete');
  }
  signal(log, 'main', AUTH, 'apply', 'skill', 'openspec-apply-change', 'Skill', 'openspec-apply-change');
  return log;
}

/** add-auth at 7 of 8 and add-billing complete; 2 s later the next cycle reports add-auth at 8 of 8, `complete`: the last event. */
function moveRecording(): SessionLog {
  const log = begin(SESSION.move, { state: 'available', version: '2.2.0' });
  sync(log, AUTH, IN_APPLY, 7, 8, 'in-progress');
  sync(log, BILLING, ALL_DONE, 8, 8, 'complete');
  signal(log, 'main', AUTH, 'apply', 'skill', 'openspec-apply-change', 'Skill', 'openspec-apply-change');
  log.pause(2_000);
  sync(log, AUTH, { ...IN_APPLY, apply: 'done' }, 8, 8, 'complete');
  return log;
}

// ---------------------------------------------------------------- fixtures

type WorkerFixtures = { board: Served; archived: Served };

/** A worker-scoped server for one recording; selection and view live in the page, so the read-only tests share it. */
function serving(name: string, make: () => SessionLog) {
  return async ({}, use: (s: Served) => Promise<void>, w: WorkerInfo): Promise<void> => {
    const s = await serveRecorded(join(OUT, 'servers', `w${w.workerIndex}-${w.project.name}-${name}`), make());
    await use(s);
    await s.stop();
  };
}

const test = base.extend<object, WorkerFixtures>({
  board: [serving('board', boardSession), { scope: 'worker' }],
  archived: [serving('archived', archiveSession), { scope: 'worker' }],
});

// ------------------------------------------------------------------ server

interface ServerChange {
  id: string;
  title: string;
  order: number;
  archived: boolean;
  completed_tasks: number;
  total_tasks: number;
  status: string;
  stages: Record<string, string>;
}
interface ServerState {
  session: { id: string };
  changes: Record<string, ServerChange>;
  agents: Record<string, { id: string; change_id: string; status: string }>;
}

/** GET /v1/state as the dashboard reads it: the server's projection of its current session. */
async function stateOf(origin: string, token: string): Promise<ServerState> {
  const res = await fetch(`${origin}/v1/state`, { headers: { authorization: `Bearer ${token}` } });
  expect(res.status, 'GET /v1/state').toBe(200);
  return (await res.json()) as ServerState;
}

async function serverState(s: Served): Promise<ServerState> {
  const st = await stateOf(s.origin, s.token);
  expect(st.session.id, 'the recorded session is current').toBe(s.session);
  return st;
}

/** The counts, archive flag, and CLI word of a change in the projection. */
const facts = (c: ServerChange | undefined) =>
  c === undefined ? undefined : { completed_tasks: c.completed_tasks, total_tasks: c.total_tasks, archived: c.archived, status: c.status };

/** The agents the projection ties to a change and marks running (the card's count, computed here from the design, not the UI code). */
const runningOf = (st: ServerState, change: string): string[] =>
  Object.values(st.agents)
    .filter((a) => a.change_id === change && a.status === 'running')
    .map((a) => a.id)
    .sort();

function freePort(): Promise<number> {
  return new Promise((ok, fail) => {
    const srv = createServer();
    srv.once('error', fail);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      srv.close(() => (typeof addr === 'object' && addr ? ok(addr.port) : fail(new Error('no port'))));
    });
  });
}

interface Live {
  origin: string;
  token: string;
  /** The CLI's list output the fake `openspec list --json` prints; edit it between cycles. */
  list: string;
  /** One line per fake CLI call (its argv). */
  calls: string;
  url: string;
  stop(): Promise<void>;
}

/**
 * A live `serve` in a scratch project whose OpenSpec poller (1 s cycle) runs a
 * fake `openspec`, alone on PATH, that answers like the recorded 2.2.0 CLI
 * (version, `status --all --json`, and a copy of `list --json` the test may
 * edit). A recorded SessionStart hook starts the session and its poller; the
 * helper returns once the first reconciliation is in GET /v1/state.
 */
async function serveLive(dir: string): Promise<Live> {
  rmSync(dir, { recursive: true, force: true });
  const project = join(dir, 'project');
  const bin = join(dir, 'bin');
  const cli = join(dir, 'cli');
  const home = join(dir, 'home');
  for (const d of [project, bin, cli, home]) mkdirSync(d, { recursive: true, mode: 0o700 });
  const fx = join(repoRoot, 'testdata', 'openspec', '2.2.0', 'cli');
  const list = join(cli, 'list.json');
  const calls = join(cli, 'calls.log');
  copyFileSync(join(fx, 'list.json'), list);
  for (const p of [fx, cli]) if (/['\n]/.test(p)) throw new Error(`path ${p} cannot be quoted in the fake openspec script`);
  writeFileSync(
    join(bin, 'openspec'),
    [
      '#!/bin/sh',
      `printf '%s\\n' "$*" >> '${calls}'`,
      'case "$1" in',
      `--version) /bin/cat '${fx}/version.txt' ;;`,
      `status) /bin/cat '${fx}/status-all.json' ;;`,
      `list) /bin/cat '${list}' ;;`,
      '*) exit 2 ;;',
      'esac',
      '',
    ].join('\n'),
    { mode: 0o700 },
  );

  const port = await freePort();
  if (port === 4777) throw new Error('free port was 4777');
  const origin = `http://127.0.0.1:${port}`;
  const log = createWriteStream(join(dir, 'serve.log'));
  const env: Record<string, string> = { PATH: bin, HOME: home, USERPROFILE: home, [`${NAME.toUpperCase()}_OPENSPEC_POLL_SECONDS`]: '1' };
  if (process.env.TMPDIR) env.TMPDIR = process.env.TMPDIR;
  // --open=false: never print the token or open the user's browser.
  const child = spawn(BIN, ['serve', '--port', String(port), '--open=false'], { cwd: project, env, stdio: ['ignore', 'pipe', 'pipe'] });
  child.stdout?.pipe(log);
  child.stderr?.pipe(log);
  const exited = (): boolean => child.exitCode !== null || child.signalCode !== null;
  const stop = async (): Promise<void> => {
    if (!exited()) child.kill('SIGTERM');
    const deadline = Date.now() + 8_000;
    while (!exited() && Date.now() < deadline) await new Promise((r) => setTimeout(r, 50));
    if (!exited()) child.kill('SIGKILL');
    log.end();
    const serverJson = join(project, `.${NAME}`, 'run', 'server.json');
    if (existsSync(serverJson)) throw new Error(`${serverJson} left behind by pid ${child.pid}`);
  };
  try {
    const deadline = Date.now() + 15_000;
    for (;;) {
      if (exited()) throw new Error(`serve exited early with code ${child.exitCode} (see ${join(dir, 'serve.log')})`);
      try {
        if ((await fetch(`${origin}/healthz`)).ok) break;
      } catch {
        // not listening yet
      }
      if (Date.now() > deadline) throw new Error(`serve at ${origin} not healthy`);
      await new Promise((r) => setTimeout(r, 50));
    }
    const run = join(project, `.${NAME}`, 'run');
    const info = JSON.parse(readFileSync(join(run, 'server.json'), 'utf8')) as { port: number; pid: number };
    if (info.port !== port || info.pid !== child.pid) throw new Error(`server.json ${JSON.stringify(info)} is not port ${port} pid ${child.pid}`);
    const token = readFileSync(join(run, 'token'), 'utf8').trim();

    // The recorded SessionStart hook, for this session and project: it starts the session and its poller.
    const hook = JSON.parse(readFileSync(join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332', 'session-start.json'), 'utf8')) as Record<string, unknown>;
    hook.session_id = SESSION.live;
    hook.cwd = project;
    const res = await fetch(`${origin}/v1/hooks/claude-code`, { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify(hook) });
    const answer = await res.text();
    expect(res.status, 'the SessionStart hook is answered 200 (fail open)').toBe(200);
    expect(['', '{}'], 'an empty body or {}').toContain(answer);

    // The first exec of a new script can be held for seconds on a loaded macOS host (TestBinaryReconcilerEndToEnd_FR22).
    await expect
      .poll(async () => {
        const st = await stateOf(origin, token);
        const c = st.changes[AUTH];
        return st.session.id === SESSION.live && c !== undefined ? `${c.completed_tasks}/${c.total_tasks} ${c.status}` : 'not yet';
      }, { message: 'the first reconciliation is in the projection', timeout: 30_000 })
      .toBe('3/8 in-progress');
    return { origin, token, list, calls, url: `${origin}/#token=${token}`, stop };
  } catch (err) {
    await stop().catch(() => undefined);
    throw err;
  }
}

// -------------------------------------------------------------------- page

const viewToggle = (page: Page) => page.getByTestId('view-toggle');
const boardLanes = (page: Page) => page.getByTestId('change-board');
const laneOf = (page: Page, lane: LaneId) => page.locator(`[data-testid="board-lane"][data-lane="${lane}"]`);
const laneTitle = (page: Page, lane: LaneId) => laneOf(page, lane).locator('h3');
const cards = (page: Page) => page.getByTestId('change-card');
const card = (page: Page, id: string) => page.locator(`[data-testid="change-card"][data-change="${id}"]`);
const pipeline = (page: Page) => page.getByTestId('stage-pipeline');
const option = (page: Page, id: string) => page.locator(`[data-testid="change-option"][data-change="${id}"]`);
const announce = (page: Page) => page.getByTestId('board-announce');
const summary = (page: Page) => page.getByTestId('lane-summary');

/** The cards of each lane as the page shows them, in lane order. */
async function laneCards(page: Page): Promise<Record<string, string[]>> {
  return page.evaluate(() => {
    const out: Record<string, string[]> = {};
    for (const lane of document.querySelectorAll('[data-testid="board-lane"]')) {
      out[lane.getAttribute('data-lane') ?? ''] = [...lane.querySelectorAll('[data-testid="change-card"]')].map((c) => c.getAttribute('data-change') ?? '');
    }
    return out;
  });
}

/** The lane counts of the crew view's one-line summary. */
async function summaryCounts(page: Page): Promise<Record<string, string>> {
  return summary(page).evaluate((ul) => {
    const out: Record<string, string> = {};
    for (const li of ul.querySelectorAll('li')) out[li.getAttribute('data-lane') ?? ''] = li.querySelector('[data-testid="lane-count"]')?.textContent ?? '';
    return out;
  });
}

const regions = (page: Page) => page.locator('[data-region]').evaluateAll((els) => els.map((e) => e.getAttribute('data-region') ?? ''));
const agentIds = (page: Page) => page.getByTestId('agent-card').evaluateAll((els) => els.map((e) => e.getAttribute('data-agent') ?? '').sort());

/** Each lane heading shows the lane's name and its count, and names its region. */
async function expectLaneCounts(page: Page, t: Strings, counts: Record<LaneId, number>): Promise<void> {
  for (const lane of LANES) {
    const name = `${t.lane(lane)} (${counts[lane]})`;
    await expect(laneTitle(page, lane), `${lane} heading`).toHaveText(name);
    await expect(page.getByRole('region', { name, exact: true }), `${lane} region named by its heading`).toHaveAttribute('data-lane', lane);
  }
}

/** Opens the dashboard with the server's token (SEC-02: in the fragment) and waits for the projection to be applied. */
async function openDashboard(page: Page, url: string, t: Strings): Promise<void> {
  const res = await page.goto(url);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: t.msg('app.title') })).toBeVisible();
  await expect(page.locator('html'), 'the dashboard runs in the project language').toHaveAttribute('lang', t.lang);
  await expect(page.getByTestId('change-option').first()).toBeVisible({ timeout: 15_000 });
  await expect(viewToggle(page), 'the dashboard starts in the crew view').toHaveAttribute('data-view', 'crew');
  await settle(page);
}

/** Shows the board view with the header toggle (a click). */
async function showBoard(page: Page, t: Strings): Promise<void> {
  await viewToggle(page).click();
  await expect(viewToggle(page)).toHaveAttribute('data-view', 'board');
  await expect(viewToggle(page)).toHaveAccessibleName(`${t.msg('view.label')}: ${t.msg('view.board')}`);
  await expect(boardLanes(page)).toBeVisible();
  await settle(page);
}

/** Tab from the top of the page until `target` has focus. */
async function tabTo(page: Page, target: Locator, max = 40): Promise<void> {
  for (let i = 0; i < max; i++) {
    if (await target.evaluate((el) => el === document.activeElement)) return;
    await page.keyboard.press('Tab');
  }
  await expect(target, 'Tab reaches it').toBeFocused();
}

/** Shows the board view by keyboard only: Tab to the header toggle, Enter. Focus stays on the toggle. */
async function showBoardByKeyboard(page: Page, t: Strings): Promise<void> {
  await page.locator('body').focus();
  await tabTo(page, viewToggle(page));
  await expect(viewToggle(page)).toHaveAccessibleName(`${t.msg('view.label')}: ${t.msg('view.crew')}`);
  await page.keyboard.press('Enter');
  await expect(viewToggle(page)).toHaveAttribute('data-view', 'board');
  await expect(viewToggle(page), 'focus stays on the toggle').toBeFocused();
  await expect(boardLanes(page)).toBeVisible();
}

/**
 * The shell keeps its own spacing whichever view is shown: the space between
 * the approval inbox and the row below it is the shell grid's row gap, so a
 * view shorter than the window leaves no blank band under the inbox (FR-80).
 *
 * The change switcher is `position: sticky`, so on a scrolled page it rides
 * down the screen and its distance from the inbox grows by the scroll offset
 * (a crew view taller than the window, scrolled to the bottom, reads 476 px
 * with no blank band at all). The check therefore measures from the top of the
 * page, where the switcher sits in its grid row (the row under the inbox at
 * every width), and puts the scroll back. A band that really appears under the
 * inbox still fails, wherever the page is scrolled.
 */
async function expectShellRowGap(page: Page): Promise<void> {
  const m = await page.evaluate(() => {
    const shell = document.querySelector('.sw-shell');
    const inbox = document.querySelector('[data-region="inbox"]');
    const switcher = document.querySelector('[data-region="switcher"]');
    if (shell === null || inbox === null || switcher === null) return null;
    const y = window.scrollY;
    const x = window.scrollX;
    window.scrollTo({ left: 0, top: 0, behavior: 'instant' });
    const out = {
      gap: Math.round(switcher.getBoundingClientRect().top - inbox.getBoundingClientRect().bottom),
      rowGap: Math.round(parseFloat(getComputedStyle(shell).rowGap)),
    };
    window.scrollTo({ left: x, top: y, behavior: 'instant' });
    return out;
  });
  expect(m, 'shell, inbox, and switcher on the page').not.toBeNull();
  // Soft: a failure still fails the test, and the scenario's own checks after it still run and are reported.
  expect.soft(m!.gap, `space under the inbox (${m!.gap} px) is the shell row gap (${m!.rowGap} px)`).toBeLessThanOrEqual(m!.rowGap + 1);
}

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
const pointerEvents = (page: Page) => page.evaluate(() => (window as unknown as { __pointer: string[] }).__pointer);

/** The focused element, as the keyboard user meets it. */
async function focusStop(page: Page): Promise<{ none: boolean; card: string | null; lane: string | null; outline: string; label: string }> {
  return page.evaluate(() => {
    const el = document.activeElement as HTMLElement | null;
    if (el === null || el === document.body) return { none: true, card: null, lane: null, outline: 'none', label: '' };
    const c = el.closest('[data-testid="change-card"]');
    return {
      none: false,
      card: c === el ? el.getAttribute('data-change') : null,
      lane: el.closest('[data-lane]')?.getAttribute('data-lane') ?? null,
      outline: getComputedStyle(el).outlineStyle,
      label: el.getAttribute('aria-label') ?? (el.textContent ?? '').trim().slice(0, 60),
    };
  });
}

// ------------------------------------------------------------------- tests

test('change-board › Mixed changes', { tag: ['@FR-74', '@FR-80'] }, async ({ page, step, scanView, board }, info) => {
  const t = strings(info);

  await step('WHEN the projection holds one change with 0 tasks, one with 3 of 8 done, one with 8 of 8 done, and one archived', async () => {
    const st = await serverState(board);
    expect(Object.keys(st.changes).sort(), 'four changes in the projection').toEqual([AUTH, BILLING, SEARCH, TYPO]);
    expect(facts(st.changes[SEARCH])).toEqual({ completed_tasks: 0, total_tasks: 0, archived: false, status: 'no-tasks' });
    expect(facts(st.changes[AUTH])).toEqual({ completed_tasks: 3, total_tasks: 8, archived: false, status: 'in-progress' });
    expect(facts(st.changes[BILLING])).toEqual({ completed_tasks: 8, total_tasks: 8, archived: false, status: 'complete' });
    expect(st.changes[TYPO]?.archived, 'fix-typo archived').toBe(true);
    await openDashboard(page, board.url, t);
    await showBoard(page, t);
  });

  await step('THEN each lane contains exactly one of them', async () => {
    expect(await laneCards(page)).toEqual({ 'no-tasks': [SEARCH], 'in-progress': [AUTH], complete: [BILLING], archived: [TYPO] });
    await expect(cards(page)).toHaveCount(4);
    await expectLaneCounts(page, t, { 'no-tasks': 1, 'in-progress': 1, complete: 1, archived: 1 });
    // The board view swaps the pipeline, crew canvas, and stream for the lanes (one page, FR-76, FR-80).
    expect(await regions(page)).toEqual(['inbox', 'switcher', 'board']);
    // The view lives in memory only: not in the URL fragment (which carried the token) and not in storage (design.md).
    const kept = await page.evaluate(() => {
      const stores = [localStorage, sessionStorage];
      const values = stores.flatMap((s) => Object.keys(s).map((k) => `${k}=${s.getItem(k) ?? ''}`));
      return { hash: location.hash, view: values.filter((v) => /view|board|crew/i.test(v)) };
    });
    expect(kept, 'the view is not in the URL or in storage').toEqual({ hash: '', view: [] });
    // Four lanes side by side at 1280, stacked in one column at 400 (board.css).
    const boxes = await page.locator('[data-testid="board-lane"]').evaluateAll((els) => els.map((e) => e.getBoundingClientRect()).map((r) => ({ x: Math.round(r.x), y: Math.round(r.y) })));
    const wide = (page.viewportSize()?.width ?? 1280) > 1100;
    if (wide) {
      expect(new Set(boxes.map((b) => b.y)).size, 'one row of four lanes').toBe(1);
      expect(boxes.map((b) => b.x), 'left to right in lane order').toEqual([...boxes.map((b) => b.x)].sort((a, b) => a - b));
    } else {
      expect(new Set(boxes.map((b) => b.x)).size, 'one column of lanes').toBe(1);
      expect(boxes.map((b) => b.y), 'top to bottom in lane order').toEqual([...boxes.map((b) => b.y)].sort((a, b) => a - b));
    }
    await expectShellRowGap(page);
    await expectNoHorizontalScroll(page);
    await scanView('board: mixed changes');
  });
});

test('change-board › Archived wins', { tag: ['@FR-74'] }, async ({ page, step, scanView, board }, info) => {
  const t = strings(info);

  await step('WHEN an archived change also reports all tasks complete', async () => {
    const st = await serverState(board);
    expect(facts(st.changes[TYPO]), 'fix-typo: archived, 2 of 2, the CLI word complete').toEqual({ completed_tasks: 2, total_tasks: 2, archived: true, status: 'complete' });
    expect(st.changes[TYPO]?.stages.archive).toBe('done');
    await openDashboard(page, board.url, t);
    await showBoard(page, t);
  });

  await step('THEN it appears only in "Archived"', async () => {
    await expect(card(page, TYPO), 'one card for fix-typo').toHaveCount(1);
    await expect(laneOf(page, 'archived').locator(`[data-change="${TYPO}"]`)).toHaveCount(1);
    for (const lane of ['no-tasks', 'in-progress', 'complete'] as const) await expect(laneOf(page, lane).locator(`[data-change="${TYPO}"]`), lane).toHaveCount(0);
    expect((await laneCards(page)).complete, 'Complete holds only the unarchived complete change').toEqual([BILLING]);
    await expect(laneTitle(page, 'archived')).toHaveText(`${t.lane('archived')} (1)`);
    await expect(laneTitle(page, 'complete')).toHaveText(`${t.lane('complete')} (1)`);
    // The card still says where the change ended: the archive stage, done, as a word and an icon (FR-85).
    const c = card(page, TYPO);
    await expect(c.locator('.sw-card__stage-name')).toHaveText(capitalize(t.msg('stage.archive')), { useInnerText: true });
    await expect(c.getByTestId('status-badge')).toHaveAttribute('data-status', 'done');
    await expect(c.getByTestId('status-badge').locator('.sw-status__word')).toHaveText(t.msg('status.done'));
    await expect(c.getByTestId('status-badge').locator('svg.sw-icon')).toBeVisible();
    // In the crew view the region keeps the same counts, one per lane.
    await viewToggle(page).click();
    await expect(summary(page)).toBeVisible();
    expect(await summaryCounts(page)).toEqual({ 'no-tasks': '1', 'in-progress': '1', complete: '1', archived: '1' });
    await viewToggle(page).click();
    await expect(boardLanes(page)).toBeVisible();
    await scanView('board: archived wins');
  });
});

test('change-board › Counts after reconciliation', { tag: ['@FR-74', '@FR-22'] }, async ({ page, step, scanView }, info) => {
  test.setTimeout(180_000);
  const t = strings(info);
  const live = await serveLive(join(OUT, 'live', info.project.name));
  try {
    await openDashboard(page, live.url, t);
    await showBoard(page, t);
    // Before: add-auth in progress (3 / 8), add-search and add-billing with no tasks, as the recorded CLI lists them.
    const before = await laneCards(page);
    expect([...(before['no-tasks'] ?? [])].sort()).toEqual([BILLING, SEARCH]);
    expect(before['in-progress']).toEqual([AUTH]);
    expect(before.complete).toEqual([]);
    await expectLaneCounts(page, t, { 'no-tasks': 2, 'in-progress': 1, complete: 0, archived: 0 });
    await expect(card(page, AUTH).getByTestId('card-progress')).toHaveText(`3 / 8 ${t.msg('board.card.tasks')}`, { useInnerText: true });
    await page.evaluate(() => {
      (window as unknown as { __sameDocument: boolean }).__sameDocument = true;
    });

    await step('WHEN a reconciliation moves a change from in progress to complete', async () => {
      // The user ticks the last task: the CLI's list now reports add-auth at 8 of 8, `complete`.
      const list = JSON.parse(readFileSync(live.list, 'utf8')) as { changes: { name: string; completedTasks: number; totalTasks: number; status: string }[] };
      const entry = list.changes.find((c) => c.name === AUTH);
      expect(entry, 'add-auth in the recorded list').toBeDefined();
      entry!.completedTasks = entry!.totalTasks;
      entry!.status = 'complete';
      writeFileSync(`${live.list}.tmp`, JSON.stringify(list, null, 2));
      renameSync(`${live.list}.tmp`, live.list);
      // The next poller cycle writes a change.sync, the projector folds it, and the stream carries it.
      await expect
        .poll(async () => facts((await stateOf(live.origin, live.token)).changes[AUTH]), { message: 'the reconciled change in GET /v1/state', timeout: 30_000 })
        .toEqual({ completed_tasks: 8, total_tasks: 8, archived: false, status: 'complete' });
    });

    await step('THEN both lane counts update without a page reload', async () => {
      await expect(laneTitle(page, 'in-progress')).toHaveText(`${t.lane('in-progress')} (0)`, { timeout: 15_000 });
      await expect(laneTitle(page, 'complete')).toHaveText(`${t.lane('complete')} (1)`);
      await expectLaneCounts(page, t, { 'no-tasks': 2, 'in-progress': 0, complete: 1, archived: 0 });
      expect((await laneCards(page)).complete).toEqual([AUTH]);
      await expect(card(page, AUTH).getByTestId('card-progress')).toHaveText(`8 / 8 ${t.msg('board.card.tasks')}`, { useInnerText: true });
      // Same document: no navigation, and the marker set before the change is still there.
      const doc = await page.evaluate(() => ({
        marker: (window as unknown as { __sameDocument?: boolean }).__sameDocument === true,
        navigations: performance.getEntriesByType('navigation').length,
      }));
      expect(doc, 'no page reload').toEqual({ marker: true, navigations: 1 });
      // Screen readers hear the move (polite live region).
      await expect(announce(page)).toHaveText(t.fill('board.announce', { name: AUTH, lane: t.lane('complete') }));
      // The crew view's one-line summary has the same counts.
      await viewToggle(page).click();
      expect(await summaryCounts(page)).toEqual({ 'no-tasks': '2', 'in-progress': '0', complete: '1', archived: '0' });
      await viewToggle(page).click();
      await expect(boardLanes(page)).toBeVisible();
      // The fake CLI ran only with the poller's fixed argv.
      const argv = new Set(readFileSync(live.calls, 'utf8').trim().split('\n'));
      expect([...argv].sort(), 'openspec argv').toEqual(['--version', 'list --json', 'status --all --json']);
      await scanView('board: after reconciliation');
    });
  } finally {
    await live.stop();
  }
});

test('change-board › Card content', { tag: ['@FR-74', '@FR-85'] }, async ({ page, step, scanView, board }, info) => {
  const t = strings(info);

  await step('WHEN change add-auth has 3 of 8 tasks done, stage apply, and two running agents', async () => {
    const st = await serverState(board);
    expect(facts(st.changes[AUTH])).toMatchObject({ completed_tasks: 3, total_tasks: 8 });
    expect(st.changes[AUTH]?.stages, 'apply running, planning done').toEqual(IN_APPLY);
    expect(runningOf(st, AUTH), 'running agents tied to add-auth').toEqual([A.authBackend.id, 'main']);
    // Not counted: the reviewer has add-auth but is done; the docs writer runs with no change.
    expect(st.agents[A.authReviewer.id]).toMatchObject({ change_id: AUTH, status: 'done' });
    expect(st.agents[A.docsWriter.id]).toMatchObject({ change_id: '', status: 'running' });
    await openDashboard(page, board.url, t);
    await showBoard(page, t);
  });

  await step('THEN its card shows "add-auth", "Apply", "3 / 8", and "2 agents"', async () => {
    const c = card(page, AUTH);
    await expect(c.getByTestId('card-id')).toHaveText(AUTH);
    // The stage as a word (shown capitalised) and an icon, never colour alone (FR-85).
    await expect(c.locator('.sw-card__stage-name')).toHaveText(capitalize(t.msg('stage.apply')), { useInnerText: true });
    if (t.lang === 'en') await expect(c.locator('.sw-card__stage-name')).toHaveText('Apply', { useInnerText: true });
    const badge = c.getByTestId('status-badge');
    await expect(badge).toHaveAttribute('data-status', 'running');
    await expect(badge.locator('.sw-status__word')).toHaveText(t.msg('status.running'));
    await expect(badge.locator('svg.sw-icon')).toBeVisible();
    await expect(badge.locator('svg.sw-icon')).toHaveAttribute('aria-hidden', 'true');
    // Progress as text, with the bar beside it (decorative).
    const progress = c.getByTestId('card-progress');
    await expect(progress.locator('.sw-card__tasks')).toHaveText(`3 / 8 ${t.msg('board.card.tasks')}`, { useInnerText: true });
    await expect(progress).toContainText('3 / 8');
    await expect(progress.locator('.sw-card__bar')).toHaveAttribute('aria-hidden', 'true');
    expect(await progress.locator('.sw-card__fill').evaluate((el) => (el as HTMLElement).style.width), '3 of 8 is 38 %').toBe('38%');
    // Two running agents: the orchestrator and the backend.
    await expect(c.getByTestId('card-agents')).toHaveText(t.plural('board.card.agents', 2));
    if (t.lang === 'en') await expect(c.getByTestId('card-agents')).toHaveText('2 agents');
    // The others count only their own running agents (none).
    for (const id of [SEARCH, BILLING, TYPO]) await expect(card(page, id).getByTestId('card-agents'), id).toHaveText(t.plural('board.card.agents', 0));
    // A change with no tasks says so instead of a bar.
    await expect(card(page, SEARCH).getByTestId('card-progress')).toHaveText(t.msg('board.card.noTasks'));
    await expect(card(page, SEARCH).locator('.sw-card__bar')).toHaveCount(0);
    // The card is a native button named by its content.
    expect(await c.evaluate((el) => [el.tagName, el.getAttribute('type')])).toEqual(['BUTTON', 'button']);
    await expect(page.getByRole('button', { name: new RegExp(`^${AUTH}`) })).toHaveCount(1);
    await scanView('board: card content');
  });
});

/** Markup a careless CLI title could carry (SEC-09); nothing secret-shaped. */
const MARKUP_TITLE = 'Auth <img src=x onerror="window.__pwned=1"><script>window.__pwned=2</script> <b>bold?</b> & "quoted"';

test('change-board › Title rendered as text', { tag: ['@SEC-09', '@FR-74'] }, async ({ page, step, scanView, board, requests }, info) => {
  const t = strings(info);
  let rewritten = 0;

  await step('WHEN a change title reported by the CLI contains markup characters', async () => {
    // No event carries a title today, so the title is put into the server's own answer, nothing else changed.
    await page.route(/\/v1\/state(\?|$)/, async (route) => {
      const res = await route.fetch();
      const body = (await res.json()) as ServerState;
      const auth = body.changes[AUTH];
      if (auth !== undefined) {
        auth.title = MARKUP_TITLE;
        rewritten += 1;
      }
      await route.fulfill({ response: res, json: body });
    });
    await openDashboard(page, board.url, t);
    expect(rewritten, 'the dashboard read the rewritten state').toBeGreaterThan(0);
    await showBoard(page, t);
  });

  await step('THEN the card shows them literally and creates no element (SEC-09)', async () => {
    const title = card(page, AUTH).getByTestId('card-title');
    await expect(title).toBeVisible();
    expect(await title.evaluate((el) => el.textContent), 'the title, character for character').toBe(MARKUP_TITLE);
    expect(await title.evaluate((el) => el.childElementCount), 'no element inside the title').toBe(0);
    await expect(card(page, AUTH).getByTestId('card-id')).toHaveText(AUTH);
    // Nowhere on the page did the markup become an element, run, or load.
    const found = await page.evaluate(() => ({
      img: document.querySelectorAll('img[src="x"]').length,
      script: [...document.scripts].filter((s) => (s.textContent ?? '').includes('__pwned')).length,
      bold: [...document.querySelectorAll('b')].filter((b) => (b.textContent ?? '').includes('bold?')).length,
      pwned: (window as unknown as { __pwned?: unknown }).__pwned ?? null,
    }));
    expect(found).toEqual({ img: 0, script: 0, bold: 0, pwned: null });
    expect(requests.filter((u) => new URL(u).pathname === '/x'), 'no image was fetched').toEqual([]);
    // The switcher names the change "Title (id)" with the same text (add-stage-pipeline-ui).
    expect(await option(page, AUTH).locator('.sw-change__name').evaluate((el) => [el.textContent, el.childElementCount])).toEqual([`${MARKUP_TITLE} (${AUTH})`, 0]);
    await scanView('board: markup title as text');
  });
});

test('change-board › Keyboard selection', { tag: ['@FR-76', '@FR-84', '@FR-80'] }, async ({ page, step, scanView, board }, info) => {
  const t = strings(info);
  await trackPointer(page);
  await openDashboard(page, board.url, t);
  // The crew view starts on add-auth, the change with the most recent activity (add-stage-pipeline-ui).
  await expect(pipeline(page)).toHaveAttribute('data-change', AUTH);
  await showBoardByKeyboard(page, t);

  await step('WHEN a change card has focus and the user presses Enter', async () => {
    await tabTo(page, card(page, BILLING));
    await expect(card(page, BILLING)).toBeFocused();
    expect(await card(page, BILLING).evaluate((el) => getComputedStyle(el).outlineStyle), 'a visible focus ring').not.toBe('none');
    await page.keyboard.press('Enter');
  });

  await step('THEN the dashboard shows the crew view for that change', async () => {
    await expect(viewToggle(page)).toHaveAttribute('data-view', 'crew');
    await expect(boardLanes(page)).toHaveCount(0);
    // Its pipeline, crew canvas, and message stream, in reading order after the board's lane counts. The agent detail
    // is a drawer the canvas opens on demand, not a region (agent-detail-drawer, FR-80, ADR-080).
    expect(await regions(page)).toEqual(['inbox', 'switcher', 'board', 'pipeline', 'crew', 'stream']);
    await expect(summary(page)).toBeVisible();
    await expect(pipeline(page)).toHaveAttribute('data-change', BILLING);
    await expect(option(page, BILLING)).toHaveAttribute('aria-selected', 'true');
    await expect(option(page, AUTH)).toHaveAttribute('aria-selected', 'false');
    // The canvas is scoped to add-billing: the orchestrator and the Unassigned docs writer stay (user decision
    // 2026-12-02), add-auth's backend and reviewer do not.
    await expect.poll(() => agentIds(page)).toEqual([A.docsWriter.id, 'main']);
    await expect(page.locator('[data-region="stream"]')).toBeVisible();
    // The card that had focus is gone, so focus starts the view: its first heading.
    await expect(page.locator('#pipeline-title')).toBeFocused();
    expect(await pointerEvents(page), 'no pointer event').toEqual([]);
    await expectShellRowGap(page);
    await expectNoHorizontalScroll(page);
    await scanView('crew view opened from the add-billing card');
  });
});

test('change-board › Axe scan', { tag: ['@FR-84', '@NFR-09'] }, async ({ page, step, scanView, board, archived }, info) => {
  const t = strings(info);

  await step('WHEN an axe scan runs on the board with a four-lane fixture', async () => {
    await openDashboard(page, board.url, t);
    await showBoardByKeyboard(page, t);
    await expectLaneCounts(page, t, { 'no-tasks': 1, 'in-progress': 1, complete: 1, archived: 1 });
  });

  await step('THEN it reports no serious or critical issues', async () => {
    const theme = await page.evaluate(() => matchMedia('(prefers-color-scheme: dark)').matches);
    expect(theme, 'the project theme is the one scanned').toBe(info.project.use.colorScheme === 'dark');
    await scanView('board: four lanes');
    // With a card's focus ring on screen.
    await tabTo(page, card(page, AUTH));
    await scanView('board: card focused');
    // The crew view keeps the region as one count per lane.
    await page.keyboard.press('Shift+Tab');
    await tabTo(page, viewToggle(page));
    await page.keyboard.press('Enter');
    await expect(summary(page)).toBeVisible();
    await scanView('crew view: lane counts');
    // More than ten archived changes: the lane starts collapsed behind a disclosure, then opens.
    await openDashboard(page, archived.url, t);
    await showBoard(page, t);
    const toggle = laneOf(page, 'archived').getByTestId('lane-toggle');
    await expect(laneTitle(page, 'archived')).toHaveText(`${t.lane('archived')} (${ARCHIVED_MANY.length})`);
    await expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect(toggle).toHaveText(t.fill('board.archived.show', { count: ARCHIVED_MANY.length }));
    await expect(laneOf(page, 'archived').getByTestId('change-card')).toHaveCount(0);
    await scanView('board: archived lane collapsed');
    await toggle.focus();
    await page.keyboard.press('Enter');
    await expect(toggle).toHaveAttribute('aria-expanded', 'true');
    await expect(laneOf(page, 'archived').getByTestId('change-card')).toHaveCount(ARCHIVED_MANY.length);
    await scanView('board: archived lane open');
    await expectNoHorizontalScroll(page);
  });
});

test('change-board › Keyboard-only traversal', { tag: ['@FR-84', '@NFR-09'] }, async ({ page, step, scanView, board }, info) => {
  const t = strings(info);
  await trackPointer(page);
  await openDashboard(page, board.url, t);
  await showBoardByKeyboard(page, t);
  const stops: Awaited<ReturnType<typeof focusStop>>[] = [];

  await step('WHEN the user tabs through the board', async () => {
    // From the header toggle to the end of the page.
    for (let i = 0; i < 30; i++) {
      await page.keyboard.press('Tab');
      const s = await focusStop(page);
      stops.push(s);
      if (s.none || s.card === TYPO) break;
    }
  });

  await step('THEN each lane heading with its count and each card is reachable in lane order without a pointer', async () => {
    const cardStops = stops.filter((s) => s.card !== null);
    expect(cardStops.map((s) => s.card), 'every card, in lane order').toEqual([SEARCH, AUTH, BILLING, TYPO]);
    expect(cardStops.map((s) => s.lane)).toEqual([...LANES]);
    const first = stops.findIndex((s) => s.card !== null);
    expect(stops.slice(first).map((s) => s.card), 'one Tab from each card to the next, nothing between').toEqual([SEARCH, AUTH, BILLING, TYPO]);
    for (const s of cardStops) expect(s.outline, `${s.card} focus ring`).not.toBe('none');
    // Assistive technology meets each lane as a region named by its heading, the heading carries the count,
    // and each heading comes before its own cards, in lane order.
    const tree = await boardLanes(page).ariaSnapshot();
    const seq = [...tree.matchAll(/- (heading|button) "([^"]*)"/g)].map((m) => `${m[1]}:${m[2]}`);
    const want = [
      [SEARCH, 'no-tasks'],
      [AUTH, 'in-progress'],
      [BILLING, 'complete'],
      [TYPO, 'archived'],
    ] as const;
    expect(seq.length, `headings and cards in ${tree}`).toBe(8);
    want.forEach(([id, lane], i) => {
      expect(seq[2 * i], `heading ${i + 1}`).toBe(`heading:${t.lane(lane)} (1)`);
      expect(seq[2 * i + 1]?.startsWith(`button:${id}`), `card after heading ${i + 1}: ${seq[2 * i + 1]}`).toBe(true);
    });
    for (const [, lane] of want) {
      const region = page.getByRole('region', { name: `${t.lane(lane)} (1)`, exact: true });
      await expect(region).toHaveAttribute('data-lane', lane);
      await expect(region.getByRole('heading', { level: 3 })).toHaveText(`${t.lane(lane)} (1)`);
    }
    await expect(page.getByRole('group', { name: t.msg('board.lanes') })).toBeVisible();
    expect(await pointerEvents(page), 'no pointer event').toEqual([]);
    await scanView('board: keyboard traversal');
  });
});

test('change-board › Change completes with reduced motion', { tag: ['@NFR-09', '@FR-74', '@motion'] }, async ({ page, step, scanView }, info) => {
  const t = strings(info);
  const dir = join(OUT, 'recordings');
  mkdirSync(dir, { recursive: true });
  const file = join(dir, 'board-move.events.jsonl');
  writeFileSync(file, moveRecording().jsonl(), { mode: 0o600 });
  const project = join(OUT, 'replay-project', info.project.name);
  mkdirSync(project, { recursive: true });
  const srv = await startReplay(file, ['--speed', '8'], project);
  const reducedFromStart = info.project.use.reducedMotion === 'reduce';
  // From the first paint: transitions and animations that start inside the board region, and the computed
  // look of a moved card the moment it is marked (a 600 ms fade starts at opacity 0.2; none starts at 1).
  await page.addInitScript(() => {
    type Motion = { type: string; change: string; name: string; duration: string };
    type Frame = { change: string; opacity: string; transform: string; animation: string };
    const w = window as unknown as { __boardMotion: Motion[]; __movedFrames: Frame[] };
    w.__boardMotion = [];
    w.__movedFrames = [];
    const inBoard = (el: Element | null): boolean => el?.closest?.('[data-region="board"]') != null;
    for (const type of ['transitionrun', 'transitionstart', 'animationstart']) {
      document.addEventListener(type, (e) => {
        const el = e.target as Element;
        if (!inBoard(el)) return;
        const cs = getComputedStyle(el);
        w.__boardMotion.push({
          type,
          change: el.getAttribute('data-change') ?? el.className.toString(),
          name: (e as AnimationEvent).animationName ?? (e as TransitionEvent).propertyName ?? '',
          duration: type === 'animationstart' ? cs.animationDuration : cs.transitionDuration,
        });
      }, true);
    }
    const mark = (el: Element): void => {
      if (el.getAttribute('data-moved') !== 'true' || !inBoard(el)) return;
      const cs = getComputedStyle(el);
      w.__movedFrames.push({ change: el.getAttribute('data-change') ?? '', opacity: cs.opacity, transform: cs.transform, animation: cs.animationDuration });
    };
    new MutationObserver((records) => {
      for (const r of records) {
        if (r.type === 'attributes') mark(r.target as Element);
        else for (const n of r.addedNodes) if (n instanceof Element) [n, ...n.querySelectorAll('[data-moved="true"]')].forEach(mark);
      }
    }).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-moved'] });
  });
  const motion = () => page.evaluate(() => {
    const w = window as unknown as { __boardMotion: { type: string; change: string; name: string; duration: string }[]; __movedFrames: { change: string; opacity: string; transform: string; animation: string }[] };
    return { events: w.__boardMotion, frames: w.__movedFrames };
  });
  const clearMotion = () => page.evaluate(() => {
    const w = window as unknown as { __boardMotion: unknown[]; __movedFrames: unknown[] };
    w.__boardMotion = [];
    w.__movedFrames = [];
  });

  try {
    await page.goto(srv.link);
    await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended', { timeout: 20_000 });
    await showBoard(page, t);
    // At the end of the recording add-auth is complete.
    expect((await laneCards(page)).complete?.sort()).toEqual([AUTH, BILLING]);
    // Back one event (the scrubber, by keyboard): add-auth in progress again, 7 of 8.
    if (reducedFromStart) {
      expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches), 'reduced motion from the first paint').toBe(true);
    } else {
      await page.emulateMedia({ reducedMotion: 'no-preference' });
    }
    await clearMotion();
    await page.getByTestId('replay-scrubber').focus();
    await page.keyboard.press('ArrowLeft');
    await expect(laneOf(page, 'in-progress').locator(`[data-change="${AUTH}"]`)).toHaveCount(1);
    await expect(card(page, AUTH).getByTestId('card-progress')).toHaveText(`7 / 8 ${t.msg('board.card.tasks')}`, { useInnerText: true });
    if (!reducedFromStart) {
      await step('control: with motion allowed, a moved card fades in over 600 ms', async () => {
        const { frames } = await motion();
        const auth = frames.filter((f) => f.change === AUTH);
        expect(auth.length, 'the moved card was marked').toBeGreaterThan(0);
        expect(auth[0]!.animation, 'the fade runs').toBe('0.6s');
        expect(parseFloat(auth[0]!.opacity), 'the first frame is faded').toBeLessThan(1);
      });
    }
    await settle(page);

    await step('WHEN a change moves from "In progress" to "Complete" with reduced motion preferred', async () => {
      await page.emulateMedia({ reducedMotion: 'reduce' });
      expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(true);
      await clearMotion();
      // Step to the recorded change.sync that reports the last task done.
      await page.getByTestId('replay-step').click();
      await expect(laneOf(page, 'complete').locator(`[data-change="${AUTH}"]`)).toHaveCount(1);
    });

    await step('THEN the card appears in the new lane without a transition and screen readers hear the move', async () => {
      await expectLaneCounts(page, t, { 'no-tasks': 0, 'in-progress': 0, complete: 2, archived: 0 });
      await expect(card(page, AUTH)).toHaveAttribute('data-moved', 'true');
      await expect(card(page, AUTH).getByTestId('card-progress')).toHaveText(`8 / 8 ${t.msg('board.card.tasks')}`, { useInnerText: true });
      const { events, frames } = await motion();
      const auth = frames.filter((f) => f.change === AUTH);
      expect(auth.length, 'the moved card was marked').toBeGreaterThan(0);
      for (const f of auth) {
        expect(f.opacity, 'shown at full opacity from its first frame').toBe('1');
        expect(f.transform, 'not shifted').toBe('none');
        expect(f.animation).toBe('0s');
      }
      expect(events.filter((e) => e.duration.split(',').some((d) => parseFloat(d) > 0)), 'a transition or animation with a duration').toEqual([]);
      const timing = await cards(page).evaluateAll((els) => els.map((el) => ({ id: el.getAttribute('data-change'), a: getComputedStyle(el).animationDuration, t: getComputedStyle(el).transitionDuration })));
      for (const c of timing) {
        expect(c.a.split(',').every((d) => parseFloat(d) === 0), `${c.id} animation ${c.a}`).toBe(true);
        expect(c.t.split(',').every((d) => parseFloat(d) === 0), `${c.id} transition ${c.t}`).toBe(true);
      }
      const running = await page.evaluate(() =>
        document.getAnimations().filter((a) => a.playState === 'running' && ((a.effect as KeyframeEffect | null)?.target as Element | null)?.closest?.('[data-region="board"]')).length,
      );
      expect(running, 'nothing in the board is animating').toBe(0);
      // The polite live region says it, once.
      const said = t.fill('board.announce', { name: AUTH, lane: t.lane('complete') });
      await expect(announce(page)).toHaveAttribute('role', 'status');
      await expect(announce(page)).toHaveText(said);
      await expect(page.getByRole('status').filter({ hasText: said })).toHaveCount(1);
      await scanView('board: change completed, reduced motion');
    });
  } finally {
    const code = await srv.stop();
    expect(code, 'replay exits 0 after an interrupt').toBe(0);
  }
});
