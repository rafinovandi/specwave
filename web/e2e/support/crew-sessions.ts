// Recorded sessions for the crew-canvas browser check (OpenSpec change
// add-crew-canvas), and a helper that serves one with the real binary.
// runGroupSession (crew-card-liveliness) is written to a file and served with
// `specwave replay` by that change's global setup.
//
// `specwave demo` (add-demo-session) and `specwave replay` (add-session-replay)
// do not exist yet, so a recorded session is served the way a restarted
// server serves the newest session in its store: the log is written to a
// scratch store and `serve` folds it with the Go projector for GET /v1/state
// and streams later events over /v1/stream. Logs are deterministic: fixed
// ULIDs and timestamps (2026-11-30, in the past, so the id generator floors
// at the last logged id and live events sort after it), no wall clock.
// SPECWAVE_STORE_KEEP=true stops the 30-day retention from deleting them.
import { spawn, type ChildProcess } from 'node:child_process';
import { chmodSync, createWriteStream, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { join, resolve } from 'node:path';
import { NAME } from '../../src/brand';
import { repoRoot } from './server';

// ------------------------------------------------------------------ events

const CROCKFORD = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';

/** A canonical ULID: 10 characters of time (ms), 16 of a fixed sequence instead of randomness. */
export function ulid(ms: number, seq: number): string {
  let time = '';
  for (let n = ms, i = 0; i < 10; i++, n = Math.floor(n / 32)) time = CROCKFORD[n % 32] + time;
  let rest = '';
  for (let n = seq, i = 0; i < 16; i++, n = Math.floor(n / 32)) rest = CROCKFORD[n % 32] + rest;
  return time + rest;
}

export interface AgentRef {
  id: string;
  type?: string;
  parent_id?: string;
  parent_source?: 'explicit' | 'inferred' | 'unknown';
  model?: string;
}

type Payload = Record<string, unknown>;

interface Opts {
  change?: string;
  stage?: { id: string; status: string };
  /** The payload, or a function of the event's own id (approval.request uses it as request_id, as the adapter does). */
  payload?: Payload | ((id: string) => Payload);
}

const T0 = Date.parse('2026-11-30T10:00:00.000Z');

/** A session log built event by event: each event 100 ms after the previous one unless `pause` moves the clock. */
export class SessionLog {
  readonly events: Record<string, unknown>[] = [];
  private ms = T0;
  private seq = 0;

  constructor(readonly id: string) {}

  /** Moves the clock forward (a run that takes a while). */
  pause(ms: number): this {
    this.ms += ms;
    return this;
  }

  add(kind: string, agent: AgentRef | null, opts: Opts = {}): this {
    this.ms += 100;
    this.seq += 1;
    const id = ulid(this.ms, this.seq);
    const ev: Record<string, unknown> = {
      v: 0,
      id,
      ts: new Date(this.ms).toISOString(),
      harness: 'claude-code',
      harness_version: '2.1.332',
      session_id: this.id,
    };
    if (opts.change !== undefined) ev.change_id = opts.change;
    if (agent !== null) ev.agent = agent;
    ev.kind = kind;
    if (opts.stage !== undefined) ev.stage = opts.stage;
    const p = typeof opts.payload === 'function' ? opts.payload(id) : opts.payload;
    if (p !== undefined) ev.payload = p;
    this.events.push(ev);
    return this;
  }

  jsonl(): string {
    return this.events.map((e) => JSON.stringify(e) + '\n').join('');
  }

  /** The id of the last event so far. */
  lastId(): string {
    return String(this.events[this.events.length - 1]?.id ?? '');
  }
}

// ---------------------------------------------------------------- sessions

const CWD = '/workspace/project';
const transcript = (session: string, agent?: string): string =>
  agent === undefined
    ? `/workspace/.claude/projects/-workspace-project/${session}.jsonl`
    : `/workspace/.claude/projects/-workspace-project/${session}/subagents/agent-${agent}.jsonl`;

const MAIN: AgentRef = { id: 'main', model: 'claude-opus-4-5' };

function start(log: SessionLog): SessionLog {
  return log.add('session.start', MAIN, {
    payload: { cwd: CWD, permission_mode: 'default', source: 'startup', transcript_path: transcript(log.id), model: MAIN.model },
  });
}

/** The orchestrator launches one sub-agent: its Agent call, the spawn, the brief, and the call's async result. */
function launch(log: SessionLog, child: AgentRef, change: string, call: string, description: string, brief: string): SessionLog {
  return log
    .add('tool.pre', { id: 'main' }, {
      payload: { tool: 'Agent', call_id: call, child_type: child.type, background: true, summary: description, prompt: brief },
    })
    .add('agent.spawn', child, { change, payload: { transcript_path: transcript(log.id, child.id) } })
    .add('msg.brief', child, { change, payload: { call_id: call, from: 'main', to: child.id, text: brief } })
    .add('tool.post', { id: 'main' }, { payload: { tool: 'Agent', call_id: call, child_id: child.id, status: 'async_launched' } });
}

const work = (log: SessionLog, agent: AgentRef, call: string, tool: string, summary: string): SessionLog =>
  log.add('tool.pre', { id: agent.id }, { payload: { tool, call_id: call, summary } });

const tokens = (log: SessionLog, agent: AgentRef, peak: number, window?: number): SessionLog =>
  log.add('usage.tokens', { id: agent.id }, {
    payload: window === undefined ? { context_tokens: peak, peak_context_tokens: peak } : { context_tokens: peak, peak_context_tokens: peak, window },
  });

export const CHANGE = 'add-auth';
export const OTHER_CHANGE = 'fix-login';

/** The six roles of the fan-out, in launch order. */
export const FANOUT_ROLES = ['planner', 'backend', 'frontend', 'tester', 'reviewer', 'docs-writer'] as const;

/**
 * Six-way fan-out: the orchestrator and six running sub-agents of six roles,
 * all for change add-auth, each with its own activity (spec: Six-way fan-out).
 * Links are inferred, as the correlator writes them for a parallel fan-out.
 */
export function fanoutSession(): SessionLog {
  const log = new SessionLog('00000000-0000-4000-8000-00000000c501');
  start(log)
    .add('stage.enter', { id: 'main' }, { change: CHANGE, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } })
    .add('change.sync', { id: 'main' }, { change: CHANGE, payload: { completedTasks: 1, totalTasks: 6 } });
  FANOUT_ROLES.forEach((role, i) => {
    const child: AgentRef = { id: `ag-${role}`, type: role, parent_id: 'main', parent_source: 'inferred', model: 'claude-sonnet-4-5' };
    launch(log, child, CHANGE, `toolu_fan_${i + 1}`, `Run the ${role} task for ${CHANGE}`, `You are the ${role} for ${CHANGE}. Work through your tasks and report.`);
  });
  const acts: Record<(typeof FANOUT_ROLES)[number], [string, string]> = {
    planner: ['Read', 'openspec/changes/add-auth/design.md'],
    backend: ['Edit', 'internal/auth/session.go'],
    frontend: ['Edit', 'web/src/components/Login.tsx'],
    tester: ['Bash', 'go test ./internal/auth/...'],
    reviewer: ['Grep', 'TODO(auth)'],
    'docs-writer': ['Write', 'docs/AUTH.md'],
  };
  FANOUT_ROLES.forEach((role, i) => work(log, { id: `ag-${role}` }, `toolu_work_${i + 1}`, acts[role][0], acts[role][1]));
  work(log, MAIN, 'toolu_wait', 'TaskOutput', 'Waiting for 6 agents');
  return log;
}

/** Agents of the full fixture session, by role (card names are the types). */
export const FULL = {
  planner: { id: 'ag-planner', type: 'planner', parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet-4-5' },
  tester: { id: 'ag-tester', type: 'tester', parent_id: 'ag-planner', parent_source: 'inferred', model: 'claude-haiku-4-5' },
  backend: { id: 'ag-backend', type: 'backend', parent_id: 'main', parent_source: 'inferred', model: 'claude-sonnet-4-5' },
  reviewer: { id: 'ag-reviewer', type: 'reviewer', parent_id: 'main', parent_source: 'inferred', model: 'claude-sonnet-4-5' },
  docs: { id: 'ag-docs', type: 'docs-writer', parent_id: 'main', parent_source: 'inferred', model: 'custom-model-x' },
  migrator: { id: 'ag-migrator', type: 'migrator', parent_id: 'main', parent_source: 'inferred', model: 'claude-sonnet-4-5' },
  linter: { id: 'ag-linter', type: 'linter', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
  auditor: { id: 'ag-auditor', type: 'security-auditor', parent_id: 'main', parent_source: 'inferred' },
  qa1: { id: 'ag-qa-1', type: 'qa-runner', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
  qa2: { id: 'ag-qa-2', type: 'qa-runner', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
  qa3: { id: 'ag-qa-3', type: 'qa-runner', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
  scout: { id: 'ag-scout', type: 'scout', parent_id: 'main', parent_source: 'unknown', model: 'claude-haiku-4-5' },
  frontend: { id: 'ag-frontend', type: 'frontend', parent_id: 'main', parent_source: 'inferred', model: 'claude-sonnet-4-5' },
  helper: { id: 'ag-helper', type: 'helper', parent_id: 'main', parent_source: 'inferred', model: 'claude-haiku-4-5' },
} satisfies Record<string, AgentRef>;

/** Text a hostile or careless agent might send: markup that must stay text (SEC-09). */
export const MARKUP_MESSAGE = 'Done. <script>window.__pwned = 1</script><img src=x onerror="window.__pwned = 2"> <b>bold?</b>';

/**
 * The full fixture session: every link kind (explicit planner, inferred
 * tester nested under planner, unknown scout), a role that ran three times
 * (reviewer, one agent id) and a run group of three ids (qa-runner), an
 * agent with no change (helper, Unassigned) and one in a second change
 * (frontend), all five projected statuses (auditor queued, planner running,
 * backend blocked on a pending approval, migrator done, linter failed),
 * every meter state (planner ok, tester 82% warning, backend 96% critical,
 * docs-writer with no window, migrator unavailable after a reading, auditor
 * no data), task counts, and messages including markup.
 */
export function fullSession(): SessionLog {
  const log = new SessionLog('00000000-0000-4000-8000-00000000c502');
  const F = FULL;
  start(log)
    .add('stage.enter', { id: 'main' }, { change: CHANGE, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } })
    .add('change.sync', { id: 'main' }, { change: CHANGE, payload: { completedTasks: 2, totalTasks: 6 } });

  // planner (explicit link), then tester under it (inferred, nested).
  launch(log, F.planner, CHANGE, 'toolu_planner', 'Plan add-auth', 'Plan the add-auth tasks and hand the tests to a tester.');
  work(log, F.planner, 'toolu_p1', 'Read', 'openspec/changes/add-auth/design.md');
  tokens(log, F.planner, 61_003, 200_000);
  log
    .add('tool.pre', { id: F.planner.id }, { payload: { tool: 'Agent', call_id: 'toolu_tester', child_type: 'tester', background: true, summary: 'Test add-auth' } })
    .add('agent.spawn', F.tester, { change: CHANGE, payload: { transcript_path: transcript(log.id, F.tester.id) } })
    .add('msg.brief', F.tester, { change: CHANGE, payload: { call_id: 'toolu_tester', from: F.planner.id, to: F.tester.id, text: 'Write the session tests for add-auth.' } });
  work(log, F.tester, 'toolu_t1', 'Bash', 'go test ./internal/auth/...');
  tokens(log, F.tester, 164_000, 200_000); // 82%: warning
  log.add('msg.report', F.tester, { change: CHANGE, payload: { call_id: 'toolu_tester', from: F.tester.id, to: F.planner.id, text: MARKUP_MESSAGE } });

  // backend: blocked on a pending approval, critical meter.
  launch(log, F.backend, CHANGE, 'toolu_backend', 'Build the auth backend', 'Implement the session store for add-auth.');
  work(log, F.backend, 'toolu_b1', 'Bash', 'pnpm install');
  tokens(log, F.backend, 192_000, 200_000); // 96%: critical
  log.add('approval.request', { id: F.backend.id }, {
    change: CHANGE,
    payload: (id) => ({ request_id: id, tool: 'Bash', command: 'pnpm install', summary: 'pnpm install' }),
  });

  // reviewer: one agent id that ran three times (resumed twice).
  launch(log, F.reviewer, CHANGE, 'toolu_review_1', 'Review add-auth', 'Review the add-auth diff.');
  log.add('agent.stop', { id: F.reviewer.id }, { payload: { exit: 'done' } });
  log.add('agent.spawn', F.reviewer, { change: CHANGE, payload: { transcript_path: transcript(log.id, F.reviewer.id) } });
  log.add('agent.stop', { id: F.reviewer.id }, { payload: { exit: 'done' } });
  log.add('agent.spawn', F.reviewer, { change: CHANGE, payload: { transcript_path: transcript(log.id, F.reviewer.id) } });
  work(log, F.reviewer, 'toolu_r3', 'Grep', 'TODO(auth)');

  // docs-writer: a model whose window is unknown.
  launch(log, F.docs, CHANGE, 'toolu_docs', 'Document add-auth', 'Document the login flow.');
  work(log, F.docs, 'toolu_d1', 'Write', 'docs/AUTH.md');
  tokens(log, F.docs, 48_211); // no window

  // migrator: ran for 2m 05s and finished; its transcript then could not be read.
  launch(log, F.migrator, CHANGE, 'toolu_migrate', 'Migrate the users table', 'Write the users migration.');
  tokens(log, F.migrator, 1_500, 200_000);
  log.pause(125_000);
  log.add('usage.tokens', { id: F.migrator.id }, { payload: { unavailable: true, reason: 'missing' } });
  log.add('msg.report', F.migrator, { change: CHANGE, payload: { call_id: 'toolu_migrate', from: F.migrator.id, to: 'main', text: 'Migration 0007_users written.' } });
  log.add('agent.stop', { id: F.migrator.id }, { payload: { exit: 'done' } });

  // linter: failed.
  launch(log, F.linter, CHANGE, 'toolu_lint', 'Lint add-auth', 'Run the linters.');
  log.add('agent.stop', { id: F.linter.id }, { payload: { exit: 'error' } });

  // security-auditor: briefed, not started yet (queued), no context data.
  log.add('msg.brief', F.auditor, { change: CHANGE, payload: { call_id: 'toolu_audit', from: 'main', to: F.auditor.id, text: 'Audit the token handling.' } });

  // qa-runner: three runs of one role under three ids (a run group): done, failed, running.
  launch(log, F.qa1, CHANGE, 'toolu_qa_1', 'QA pass 1', 'Run the QA suite.');
  log.add('agent.stop', { id: F.qa1.id }, { payload: { exit: 'done' } });
  launch(log, F.qa2, CHANGE, 'toolu_qa_2', 'QA pass 2', 'Run the QA suite again.');
  log.add('agent.stop', { id: F.qa2.id }, { payload: { exit: 'failed' } });
  launch(log, F.qa3, CHANGE, 'toolu_qa_3', 'QA pass 3', 'Run the QA suite a third time.');
  work(log, F.qa3, 'toolu_q3', 'Bash', 'pnpm test');

  // scout: no spawn call matched, so its parent is unknown.
  log.add('agent.spawn', F.scout, { change: CHANGE, payload: { transcript_path: transcript(log.id, F.scout.id) } });
  work(log, F.scout, 'toolu_s1', 'Glob', '**/*.go');

  // frontend: another change.
  log.add('stage.enter', { id: 'main' }, { change: OTHER_CHANGE, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } });
  launch(log, F.frontend, OTHER_CHANGE, 'toolu_front', 'Fix the login form', 'Fix the login form validation.');
  work(log, F.frontend, 'toolu_f1', 'Edit', 'web/src/components/Login.tsx');

  // helper: no change could be determined (Unassigned).
  launch(log, F.helper, '', 'toolu_help', 'Look something up', 'Find the retry policy.');
  work(log, F.helper, 'toolu_h1', 'WebFetch', 'docs.example.test/retry');

  // The orchestrator's own last activity.
  work(log, MAIN, 'toolu_wait', 'TaskOutput', 'Waiting for 9 agents');
  return log;
}

/** The role of runGroupSession (crew-card-liveliness, FR-32, ADR-077). */
export const RUN_ROLE = 'qa-runner';

/** The agent id of run `i` (1-based) of runGroupSession. */
export const runAgentId = (i: number): string => `ag-qa-run-${String(i).padStart(2, '0')}`;

/**
 * One role run `n` times in a row under n agent ids, so the projection holds
 * one run group of n members (FR-32): the orchestrator briefs each run, runs 1
 * to n-1 report and finish, and run n is still running its own shard. For
 * crew-card-liveliness "More than six runs" (n = 8: sub-cards for runs 3 to 8
 * and one line "2 earlier runs", ADR-077).
 */
export function runGroupSession(n: number): SessionLog {
  const log = new SessionLog(`00000000-0000-4000-8000-0000000c7${String(n).padStart(3, '0')}`);
  start(log).add('stage.enter', { id: 'main' }, { change: CHANGE, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } });
  for (let i = 1; i <= n; i++) {
    const nn = String(i).padStart(2, '0');
    const run: AgentRef = { id: runAgentId(i), type: RUN_ROLE, parent_id: 'main', parent_source: 'explicit', model: 'claude-haiku-4-5' };
    launch(log, run, CHANGE, `toolu_qa_run_${nn}`, `QA pass ${i}`, `Run the QA suite, shard ${i} of ${n}.`);
    work(log, run, `toolu_qa_work_${nn}`, 'Bash', `pnpm test --shard=${i}/${n}`);
    if (i === n) break;
    log
      .add('tool.post', { id: run.id }, { payload: { tool: 'Bash', call_id: `toolu_qa_work_${nn}` } })
      .add('msg.report', run, { change: CHANGE, payload: { call_id: `toolu_qa_run_${nn}`, from: run.id, to: 'main', text: `Shard ${i} of ${n} passed.` } })
      .add('agent.stop', { id: run.id }, { payload: { exit: 'done' } });
  }
  return log;
}

// ------------------------------------------------------------------ server

const exe = process.platform === 'win32' ? '.exe' : '';
export const BIN = resolve(process.env.SW_E2E_BIN ?? join(repoRoot, 'dist', NAME + exe));
const RESERVED_PORT = 4777;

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

function waitExit(child: ChildProcess, ms: number): Promise<boolean> {
  if (child.exitCode !== null || child.signalCode !== null) return Promise.resolve(true);
  return new Promise((ok) => {
    const timer = setTimeout(() => ok(false), ms);
    child.once('exit', () => {
      clearTimeout(timer);
      ok(true);
    });
  });
}

export interface Served {
  /** http://127.0.0.1:<port> */
  origin: string;
  token: string;
  session: string;
  project: string;
  pid: number;
  /** The dashboard URL with the token in the fragment, as `serve --open` prints it. */
  url: string;
  stop(): Promise<void>;
}

/**
 * Writes `log` as the only session of a fresh scratch store under `dir` (dirs
 * 0700, log 0600, as the store requires) and starts `serve --port <free>`
 * there. The server seeds its current session with the newest recorded one,
 * so GET /v1/state serves this log folded by the Go projector.
 */
export async function serveRecorded(dir: string, log: SessionLog): Promise<Served> {
  rmSync(dir, { recursive: true, force: true });
  const store = join(dir, `.${NAME}`);
  const sessions = join(store, 'sessions');
  const sdir = join(sessions, log.id);
  mkdirSync(sdir, { recursive: true });
  for (const d of [store, sessions, sdir]) chmodSync(d, 0o700);
  const file = join(sdir, 'events.jsonl');
  writeFileSync(file, log.jsonl(), { mode: 0o600 });
  chmodSync(file, 0o600);

  let port = await freePort();
  while (port === RESERVED_PORT) port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const out = createWriteStream(join(dir, 'serve.log'));
  // --open=false: never print the token or open the user's browser.
  const child = spawn(BIN, ['serve', '--port', String(port), '--open=false'], {
    cwd: dir,
    env: { ...process.env, SPECWAVE_STORE_DIR: store, SPECWAVE_STORE_KEEP: 'true' },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  child.stdout?.pipe(out);
  child.stderr?.pipe(out);

  const deadline = Date.now() + 15_000;
  let last = '';
  for (;;) {
    if (child.exitCode !== null) throw new Error(`serve exited early with code ${child.exitCode} (see ${join(dir, 'serve.log')})`);
    try {
      const res = await fetch(`${origin}/healthz`);
      if (res.ok) break;
      last = `status ${res.status}`;
    } catch (err) {
      last = String(err);
    }
    if (Date.now() > deadline) throw new Error(`serve at ${origin} not healthy (${last})`);
    await new Promise((r) => setTimeout(r, 50));
  }
  const run = join(store, 'run');
  const info = JSON.parse(readFileSync(join(run, 'server.json'), 'utf8')) as { port: number; pid: number };
  if (info.port !== port || info.pid !== child.pid) throw new Error(`server.json ${JSON.stringify(info)} is not port ${port} pid ${child.pid}`);
  const token = readFileSync(join(run, 'token'), 'utf8').trim();

  return {
    origin,
    token,
    session: log.id,
    project: dir,
    pid: child.pid!,
    url: `${origin}/#token=${token}`,
    async stop() {
      child.kill('SIGTERM');
      if (!(await waitExit(child, 6_000))) {
        child.kill('SIGKILL');
        await waitExit(child, 2_000);
      }
      out.end();
      if (existsSync(join(run, 'server.json'))) throw new Error(`${join(run, 'server.json')} left behind by pid ${child.pid}`);
    },
  };
}
