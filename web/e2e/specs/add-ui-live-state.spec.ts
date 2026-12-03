// Browser check for the dashboard-live-state capability (OpenSpec change
// add-ui-live-state) against the real `specwave serve` that global setup
// starts (scratch project under SW_E2E_OUT, a free port, never 4777).
// /v1/state and /v1/stream are the server's own routes (add-state-stream-api),
// fed by recorded Claude Code hook payloads (testdata/hooks/claude-code/
// 2.1.332) posted to POST /v1/hooks/claude-code. One test per scenario the
// browser can show, titled "dashboard-live-state › <scenario>" as in
// openspec/changes/add-ui-live-state/specs/dashboard-live-state/spec.md; each
// WHEN/THEN is a step with a full-page screenshot, and every view has an axe
// scan. Tests run one at a time (workers: 1): they share one server, and the
// page follows the server's current session.
//
// How a failure is made while the server keeps its token: a loopback proxy
// (support/proxy.ts) cuts the open stream mid-flight, holds the reconnect, or
// refuses it. page.route answers a stream only where the real server never
// sends what the scenario needs (an event at or before the cursor). The store's
// cursor is read where the client sends it, the Last-Event-ID of its next
// reconnect: no panel shows a cursor.
//
// `specwave demo` (add-demo-session) is a second server the two token tests
// also run against: the demo link carries `#token=<token>&replay=<speed>`, and
// the replay driver must keep the token exactly as the live one does (SEC-02:
// in memory only, never in a URL, storage, or the page). Each starts its own
// demo from a scratch project directory on a clean machine (support/demo.ts:
// a PATH with only fake openspec and claude, an empty HOME, no egress on
// macOS), --port 0, never 4777, and leaves the directory empty.
//
// Not in e2e (covered elsewhere):
// - "Golden session folds identically": web/src/state/parity.test.ts folds
//   every testdata/sessions log in TypeScript; go test ./internal/project
//   (TestGoldenSessions) holds the Go side. The demo session is one of those
//   goldens (demo.expected.json) and is rendered in a browser by
//   demo-session › Demo content is complete (add-demo-session spec).
// - "Unknown event kind": web/src/state/store.test.ts › unknown kinds (NFR-07)
//   and the goldens in both languages; a live server never sends one (hook
//   ingest turns an unknown event into a `note`) and a replayed one only moves
//   the cursor, which no panel shows.
// - "Strings the browser reads differently from the server": parity.test.ts ›
//   utf8-replacement and parity-hazards; Go TestGoldenSessions/utf8-replacement.
// - "OpenSpec status and the CLI over inference": store.test.ts › change.sync
//   and stage events (FR-22 to FR-26) and parity.test.ts › reconcile-basic,
//   reconcile-hazards, reconcile-precedence; Go TestGoldenSessions/reconcile-*
//   and internal/project sync_test.go. The stage pipeline region is empty on
//   this base (add-stage-pipeline-ui), so no view shows the statuses.
// - "Burst of events": web/src/state/stream.test.ts › batching and latency
//   (200 events/s, each shown within 1 s of its publish time); a burst against
//   the real server is a load run, outside this spec.
import { spawnSync, type SpawnSyncReturns } from 'node:child_process';
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import type { Page, Route, TestInfo } from '@playwright/test';
import { NAME } from '../../src/brand';
import { expect, settle, test } from '../support/fixtures';
import { cleanMachine, startDemo, toolsRun, type CleanMachine, type DemoServer } from '../support/demo';
import { startProxy } from '../support/proxy';
import { outRoot, repoRoot } from '../support/server';

const en = JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Record<string, string>;
const msg = (k: string): string => {
  const v = en[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};

const OUT = outRoot('add-ui-live-state');
const RUN = join(OUT, 'project', `.${NAME}`, 'run'); // the global server's run dir
const SERVER_LOG = join(OUT, 'server.log');
const FIXTURES = join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332');
const BIN = resolve(process.env.SW_E2E_BIN ?? join(repoRoot, 'dist', NAME + (process.platform === 'win32' ? '.exe' : '')));
const SSE = { 'content-type': 'text/event-stream', 'cache-control': 'no-store' };

/** The token of the server whose run dir this is (SEC-02: written by serve, 0600). */
const serverToken = (run = RUN): string => readFileSync(join(run, 'token'), 'utf8').trim();
const serverInfo = (run: string): { port: number; pid: number } => JSON.parse(readFileSync(join(run, 'server.json'), 'utf8'));

// ---------------------------------------------------------------- indicator

type Shown = 'connected' | 'reconnecting' | 'offline';
const WORD: Record<Shown, string> = {
  connected: msg('conn.connected'),
  reconnecting: msg('conn.reconnecting'),
  offline: msg('conn.offline'),
};
const indicator = (page: Page) => page.getByTestId('connection-indicator');
const hint = (page: Page) => indicator(page).locator('.sw-conn__hint');
const nameOf = (word: string) => `${msg('conn.label')}: ${word}`;

/** The indicator shows the state as its word, in its accessible name, with an icon, and fits the header. */
async function expectShown(page: Page, state: Shown, timeout = 10_000): Promise<void> {
  await expect(indicator(page)).toHaveAttribute('data-state', state, { timeout });
  await expect(indicator(page)).toHaveAccessibleName(nameOf(WORD[state]));
  await expect(page.getByTestId('connection-word')).toHaveText(WORD[state]);
  await expect(indicator(page).locator('svg.sw-icon')).toBeVisible();
  await expectHeaderFits(page, state);
}

/**
 * The indicator, its hint included, overlaps neither the title, the logo,
 * the tagline nor the theme toggle, and stays inside the viewport (NFR-09:
 * WCAG 2.2 AA, SC 1.4.10 Reflow; axe does not report overlapping text). Text
 * is measured with a Range, so a title that overflows its box counts. Soft,
 * so every view that breaks is reported.
 */
async function expectHeaderFits(page: Page, state: Shown): Promise<void> {
  const hits = await page.evaluate(() => {
    type Box = { name: string; left: number; top: number; right: number; bottom: number };
    const box = (name: string, r: DOMRect | undefined): Box | null =>
      r !== undefined && r.width > 0 && r.height > 0 ? { name, left: r.left, top: r.top, right: r.right, bottom: r.bottom } : null;
    const text = (el: Element | null | undefined): DOMRect | undefined => {
      if (!el) return undefined;
      const range = document.createRange();
      range.selectNodeContents(el);
      return range.getBoundingClientRect();
    };
    const conn = document.querySelector('[data-testid="connection-indicator"]');
    const mine = [box('indicator word', conn?.querySelector('.sw-conn__pill')?.getBoundingClientRect()), box('indicator hint', text(conn?.querySelector('.sw-conn__hint')))];
    const others = [
      box('title', text(document.querySelector('.sw-brand__name'))),
      ...[...document.querySelectorAll('.sw-brand__mark')].map((m) => box('logo', m.getBoundingClientRect())),
      box('tagline', text(document.querySelector('.sw-brand__tag'))),
      box('theme toggle', document.querySelector('.sw-top__actions button')?.getBoundingClientRect()),
    ];
    const found: string[] = [];
    for (const a of mine) {
      if (a === null) continue;
      for (const b of others) {
        if (b !== null && a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom) found.push(`${a.name} overlaps ${b.name}`);
      }
      if (a.left < 0 || a.right > innerWidth) found.push(`${a.name} is outside the viewport`);
    }
    return found;
  });
  expect.soft(hits, `header layout while ${state} (NFR-09, WCAG 2.2 SC 1.4.10)`).toEqual([]);
}

/** Records every data-state the indicator shows, with the time, so a brief state is not missed by polling. */
async function recordStates(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const seen: { s: string; at: number }[] = [];
    (window as unknown as { __states: typeof seen }).__states = seen;
    const note = (): void => {
      const s = document.querySelector('[data-testid="connection-indicator"]')?.getAttribute('data-state');
      if (s && seen[seen.length - 1]?.s !== s) seen.push({ s, at: Date.now() });
    };
    new MutationObserver(note).observe(document, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-state'] });
  });
}
const statesSeen = (page: Page) => page.evaluate(() => (window as unknown as { __states: { s: string; at: number }[] }).__states);
const stateNames = async (page: Page) => (await statesSeen(page)).map((x) => x.s);

// ------------------------------------------------------------------ server

/** A session id of its own per test and project, so each test's session becomes the server's current one. */
const sessionFor = (info: TestInfo, tag: string): string => `e2e-${info.project.name}-${tag}-${Date.now().toString(36)}`;

/** Posts recorded hook payloads (by fixture name) for one session, as Claude Code's HTTP hooks would. */
async function postHooks(server: string, session: string, ...names: string[]): Promise<void> {
  for (const name of names) {
    const body = JSON.parse(readFileSync(join(FIXTURES, `${name}.json`), 'utf8')) as Record<string, unknown>;
    body.session_id = session;
    const res = await fetch(`${server}/v1/hooks/claude-code`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body),
    });
    expect(res.status, `POST ${name}`).toBe(200);
    await res.arrayBuffer();
  }
}

/** GET /v1/state as the dashboard would (the server's current session). */
async function serverState(server: string, token: string): Promise<{ cursor: string; session: { id: string } }> {
  const res = await fetch(`${server}/v1/state`, { headers: { authorization: `Bearer ${token}` } });
  expect(res.status, 'GET /v1/state').toBe(200);
  return (await res.json()) as { cursor: string; session: { id: string } };
}

/** The cursor must stay put this long: the context meter reads a transcript after the hook answers (it was seen 235 ms later). */
const QUIET_MS = 1500;

/**
 * Waits until `session` is the server's current session and its cursor has
 * not moved for QUIET_MS (ingest answers the hook before the event is
 * projected, and enrichers publish events of their own a little later), and
 * returns that cursor.
 */
async function quietCursor(server: string, token: string, session: string): Promise<string> {
  let last = '';
  let since = 0;
  const deadline = Date.now() + 15_000;
  while (Date.now() < deadline) {
    const st = await serverState(server, token);
    const now = Date.now();
    if (st.session.id === session && st.cursor !== '' && st.cursor === last) {
      if (now - since >= QUIET_MS) return last;
    } else {
      last = st.session.id === session ? st.cursor : '';
      since = now;
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`session ${session} did not become current with a settled cursor (last ${last})`);
}

interface Frame {
  id: string;
  text: string;
}

/** Reads n `crew` frames from the server's real stream (after `after`, or from the session's first event), then hangs up. */
async function readFrames(server: string, token: string, after: string, n: number): Promise<Frame[]> {
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), 10_000);
  const headers: Record<string, string> = { authorization: `Bearer ${token}`, accept: 'text/event-stream' };
  if (after !== '') headers['last-event-id'] = after;
  const got: Frame[] = [];
  try {
    const res = await fetch(`${server}/v1/stream`, { headers, signal: ctl.signal });
    expect(res.status, 'GET /v1/stream (test reader)').toBe(200);
    const reader = res.body!.getReader();
    const dec = new TextDecoder();
    let buf = '';
    while (got.length < n) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      for (let i = buf.indexOf('\n\n'); i >= 0; i = buf.indexOf('\n\n')) {
        const block = buf.slice(0, i + 2);
        buf = buf.slice(i + 2);
        const id = /^id: (.+)$/m.exec(block)?.[1];
        if (id !== undefined && /^event: crew$/m.test(block)) got.push({ id, text: block });
      }
    }
  } finally {
    clearTimeout(timer);
    ctl.abort();
  }
  expect(got.length, `crew frames read after "${after}"`).toBeGreaterThanOrEqual(n);
  return got.slice(0, n);
}

function cli(args: string[], cwd: string): SpawnSyncReturns<string> {
  return spawnSync(BIN, args, { cwd, encoding: 'utf8', timeout: 30_000 });
}

// ------------------------------------------------------------------- page

interface Call {
  path: string;
  at: number;
  url: string;
  authorization: string | undefined;
  lastEventId: string | undefined;
}
interface Watch {
  /** Every /v1/ request the page made, in order. */
  calls: Call[];
  /** The cursor of every 200 /v1/state the page received, in order. */
  cursors: string[];
  /** path and status of every /v1/ response. */
  answers: { path: string; status: number }[];
}
const streams = (w: Watch) => w.calls.filter((c) => c.path === '/v1/stream');
const snapshots = (w: Watch) => w.calls.filter((c) => c.path === '/v1/state');

/**
 * Records the page's /v1/ requests (headers as sent) and responses. A
 * /v1/stream request goes to `onStream` with its 1-based number, which may
 * answer it, hold it, or pass it on; by default every request reaches the server.
 */
async function watch(page: Page, onStream?: (route: Route, n: number) => Promise<void> | void): Promise<Watch> {
  const w: Watch = { calls: [], cursors: [], answers: [] };
  await page.route(/\/v1\//, async (route) => {
    const at = Date.now();
    const req = route.request();
    const h = await req.allHeaders();
    const path = new URL(req.url()).pathname;
    w.calls.push({ path, at, url: req.url(), authorization: h['authorization'], lastEventId: h['last-event-id'] });
    if (path === '/v1/stream' && onStream) return onStream(route, streams(w).length);
    return route.fallback();
  });
  page.on('response', (res) => {
    const path = new URL(res.url()).pathname;
    if (!path.startsWith('/v1/')) return;
    w.answers.push({ path, status: res.status() });
    if (path === '/v1/state' && res.status() === 200) {
      res.json().then(
        (j: { cursor: string }) => w.cursors.push(j.cursor),
        () => undefined,
      );
    }
  });
  return w;
}

async function open(page: Page, url: string): Promise<void> {
  const res = await page.goto(url);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await settle(page);
}

// -------------------------------------------------------------------- demo

let machine: CleanMachine | undefined;

/**
 * Runs `specwave demo --open=false` (the bundled session, a read-only replay)
 * from an empty scratch project directory on the clean machine, calls `run`
 * with it, then interrupts it and checks it exited 0, ran no tool, and wrote
 * no file (FR-73). --open=false: open_browser defaults to true, and the
 * browser under test is Playwright's, never the user's.
 */
async function withDemo<T>(info: TestInfo, tag: string, run: (srv: DemoServer) => Promise<T>): Promise<T> {
  machine ??= cleanMachine(join(OUT, 'demo', 'clean-machine'));
  const project = join(OUT, 'demo', `${info.project.name}-${tag}`);
  rmSync(project, { recursive: true, force: true });
  mkdirSync(project, { recursive: true });
  const srv = await startDemo(['demo', '--open=false'], project, machine);
  expect(srv.port, 'a free port, never the live server port').not.toBe(4777);
  let result: T;
  try {
    result = await run(srv);
  } catch (err) {
    await srv.stop();
    throw err;
  }
  expect(await srv.stop(), 'demo exit code after an interrupt').toBe(0);
  expect(toolsRun(machine), 'tools the demo ran').toEqual([]);
  expect(readdirSync(project), 'files the demo wrote').toEqual([]);
  return result;
}

/** Opens a demo link: the replay controls show once the recording is loaded. */
async function openDemoLink(page: Page, link: string): Promise<void> {
  const res = await page.goto(link);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await expect(page.getByTestId('replay-controls'), 'replay controls (the demo loaded)').toBeVisible({ timeout: 20_000 });
}

// ------------------------------------------------------------------ tests

test('dashboard-live-state › Events already in the snapshot are not applied twice', { tag: ['@FR-83', '@G3'] }, async ({ page, step, scanView, baseURL }, info) => {
  const server = baseURL!;
  const token = serverToken();
  const session = sessionFor(info, 'snapshot');
  await postHooks(server, session, 'session-start', 'user-prompt-submit', 'pre-tool-use-agent');
  const cursor = await quietCursor(server, token, session);
  let first: Route | undefined;
  const w = await watch(page, (route, n) => {
    if (n === 1) {
      first = route; // held, answered below with frames the test picks
      return;
    }
    return route.fallback();
  });
  let fresh: Frame | undefined;

  await step('WHEN the dashboard loads the snapshot and opens the stream with Last-Event-ID set to its cursor', async () => {
    await open(page, `/#token=${token}`);
    await expect.poll(() => first !== undefined, { timeout: 10_000 }).toBe(true);
    await expect.poll(() => w.cursors).toEqual([cursor]);
    expect(snapshots(w)).toHaveLength(1);
    expect(streams(w)[0]?.lastEventId, 'Last-Event-ID is the snapshot cursor').toBe(cursor);
    expect(snapshots(w)[0]?.authorization).toBe(`Bearer ${token}`);
    expect(streams(w)[0]?.authorization).toBe(`Bearer ${token}`);
  });

  await step('WHEN the stream delivers events whose ids are less than or equal to the snapshot cursor', async () => {
    await postHooks(server, session, 'subagent-start'); // one new event after the snapshot
    await quietCursor(server, token, session);
    [fresh] = await readFrames(server, token, cursor, 1);
    const replayed = await readFrames(server, token, '', 3); // the session's first events: all in the snapshot
    for (const f of replayed) expect(f.id <= cursor, `${f.id} is at or before the cursor`).toBe(true);
    expect(fresh!.id > cursor).toBe(true);
    // Real frames from this server: the replayed ones, the new one, one replayed again; then the connection ends.
    await first!.fulfill({ status: 200, headers: SSE, body: [...replayed, fresh!, replayed[0]!].map((f) => f.text).join('') });
  });

  await step('THEN the store ignores them: the cursor it resumes from is the new event, not a replayed one', async () => {
    await expect.poll(() => streams(w).length, { timeout: 10_000 }).toBeGreaterThanOrEqual(2);
    // Applying a replayed frame would have moved the cursor back to that frame's id.
    expect(streams(w)[1]?.lastEventId).toBe(fresh!.id);
    expect(snapshots(w), 'no second snapshot').toHaveLength(1);
    await expectShown(page, 'connected');
    await scanView('connected after the replayed events');
  });
});

test('dashboard-live-state › Connection dropped', { tag: ['@FR-83'] }, async ({ page, step, scanView, baseURL }, info) => {
  const server = baseURL!;
  const token = serverToken();
  const session = sessionFor(info, 'dropped');
  await postHooks(server, session, 'session-start', 'user-prompt-submit');
  await quietCursor(server, token, session);
  const proxy = await startProxy(server);
  try {
    await recordStates(page);
    const w = await watch(page);
    let beforeDrop = '';
    let missedUpTo = '';

    await step('WHEN the dashboard is connected and following live events', async () => {
      await open(page, `${proxy.origin}/#token=${token}`);
      await expectShown(page, 'connected');
      await postHooks(server, session, 'pre-tool-use-agent', 'subagent-start'); // arrive over the open stream
      beforeDrop = await quietCursor(server, token, session);
      await page.waitForTimeout(1000); // NFR-01: an event reaches the page within 1 s
    });

    await step('WHEN the stream connection drops, and events happen while the dashboard is away', async () => {
      proxy.mode = 'hold'; // the reconnect waits until the server is reachable again
      expect(proxy.cutStreams(), 'open streams cut').toBe(1);
      await expect.poll(() => streams(w).length, { timeout: 10_000 }).toBe(2);
      await expectShown(page, 'reconnecting');
      await postHooks(server, session, 'pre-tool-use-bash-subagent', 'post-tool-use-bash-subagent', 'subagent-stop');
      missedUpTo = await quietCursor(server, token, session);
      expect(missedUpTo > beforeDrop).toBe(true);
    });

    await step('THEN the server is reachable again with the same token, and the dashboard reconnects with Last-Event-ID set to its cursor', async () => {
      expect(streams(w)[1]?.lastEventId).toBe(beforeDrop);
      expect(streams(w)[1]?.authorization).toBe(`Bearer ${token}`);
      proxy.mode = 'pass';
      proxy.release();
      await expectShown(page, 'connected');
      expect(snapshots(w), 'resumed without a new snapshot').toHaveLength(1);
      await scanView('connected again after the drop');
    });

    await step('THEN it has applied the events it missed and its state matches /v1/state: its cursor is the server cursor', async () => {
      await page.waitForTimeout(1000);
      proxy.mode = 'hold';
      expect(proxy.cutStreams()).toBe(1);
      await expect.poll(() => streams(w).length, { timeout: 10_000 }).toBe(3);
      expect(streams(w)[2]?.lastEventId, 'cursor after the replay').toBe(missedUpTo);
      expect((await serverState(server, token)).cursor).toBe(missedUpTo);
      proxy.mode = 'pass';
      proxy.release();
      await expectShown(page, 'connected');
      expect(snapshots(w)).toHaveLength(1);
      expect(await stateNames(page)).not.toContain('offline');
    });
  } finally {
    await proxy.close();
  }
});

test('dashboard-live-state › Gap cannot be replayed', { tag: ['@FR-83'] }, async ({ page, step, scanView, baseURL }, info) => {
  const server = baseURL!;
  const token = serverToken();
  const first = sessionFor(info, 'gap-a');
  await postHooks(server, first, 'session-start', 'user-prompt-submit');
  const c1 = await quietCursor(server, token, first);
  const proxy = await startProxy(server);
  let fromStart: Frame[] | null = null;
  try {
    await recordStates(page);
    const w = await watch(page, (route) => {
      if (fromStart === null) return route.fallback();
      const body = fromStart.map((f) => f.text).join('');
      fromStart = null;
      return route.fulfill({ status: 200, headers: SSE, body });
    });
    let c2 = '';

    await step('WHEN the dashboard is connected', async () => {
      await open(page, `${proxy.origin}/#token=${token}`);
      await expectShown(page, 'connected');
      await expect.poll(() => w.cursors).toEqual([c1]);
    });

    await step('WHEN the stream cannot continue from the cursor and the server sends a resync event (another session became current)', async () => {
      const second = sessionFor(info, 'gap-b');
      await postHooks(server, second, 'session-start');
      c2 = await quietCursor(server, token, second);
    });

    await step('THEN the dashboard replaces its state with a fresh /v1/state snapshot', async () => {
      await expect.poll(() => snapshots(w).length, { timeout: 10_000 }).toBe(2);
      await expect.poll(() => w.cursors.length).toBe(2);
      // The new session's snapshot: later than the old cursor, and at most the server's cursor now
      // (an event the server derives after the start, such as a usage.tokens reading, may follow it).
      const fresh = w.cursors[1]!;
      expect(fresh > c1 && fresh <= c2, `snapshot cursor ${fresh} in (${c1}, ${c2}]`).toBe(true);
      await expect.poll(() => streams(w).at(-1)?.lastEventId, { timeout: 10_000 }).toBe(fresh);
      await expectShown(page, 'connected');
      await scanView('connected after a resync event');
    });

    await step('WHEN a reconnected stream starts at or before the cursor (the server replayed from the start)', async () => {
      fromStart = await readFrames(server, token, '', 1); // the current session's first event, already in the snapshot
      expect(fromStart[0]!.id <= c2).toBe(true);
      proxy.mode = 'pass';
      expect(proxy.cutStreams()).toBe(1);
    });

    await step('THEN the dashboard fetches a fresh /v1/state snapshot instead of applying it', async () => {
      await expect.poll(() => snapshots(w).length, { timeout: 10_000 }).toBe(3);
      await expect.poll(() => w.cursors.length).toBe(3);
      expect(w.cursors[2]).toBe(c2);
      await expectShown(page, 'connected');
      expect(await stateNames(page)).not.toContain('offline');
      await scanView('connected after a stream that started before the cursor');
    });
  } finally {
    await proxy.close();
  }
});

test('dashboard-live-state › Cursor the server holds only in memory', { tag: ['@FR-83'] }, async ({ page, step, scanView }, info) => {
  // A server of its own whose store refuses this session: a regular file sits where the
  // session's directory belongs, so the server logs none of its events and holds the session
  // only in memory (a degraded store; Go: TestMemoryOnlySessionResumeEndToEnd_FR83). Its own
  // server, so the shared one's store is never marked degraded.
  const dir = join(OUT, `memory-${info.project.name}`);
  rmSync(dir, { recursive: true, force: true });
  const run = join(dir, `.${NAME}`, 'run');
  const session = sessionFor(info, 'memory');
  const entry = join(dir, `.${NAME}`, 'sessions', session);
  mkdirSync(join(dir, `.${NAME}`, 'sessions'), { recursive: true, mode: 0o700 });
  writeFileSync(entry, '', { mode: 0o600 });
  /** Nothing of the session is on disk: the entry is still the empty file, so no event id is in a log. */
  const unlogged = (): boolean => statSync(entry).isFile() && statSync(entry).size === 0;
  let proxy: Awaited<ReturnType<typeof startProxy>> | undefined;
  try {
    const up = cli(['serve', '--port', '0', '--detach', '--quiet'], dir);
    expect(up.status, up.stdout + up.stderr).toBe(0);
    const { port } = serverInfo(run);
    expect(port).not.toBe(4777);
    const server = `http://127.0.0.1:${port}`;
    const token = serverToken(run);
    await postHooks(server, session, 'session-start', 'user-prompt-submit');
    const c1 = await quietCursor(server, token, session);
    expect(unlogged(), 'the session is held only in memory').toBe(true);
    proxy = await startProxy(server);
    const p = proxy;
    await recordStates(page);
    const w = await watch(page);
    let c2 = '';

    await step('WHEN the dashboard follows a session the server holds only in memory', async () => {
      await open(page, `${p.origin}/#token=${token}`);
      await expectShown(page, 'connected');
      await expect.poll(() => w.cursors).toEqual([c1]);
    });

    await step('WHEN the connection drops and the dashboard reconnects with Last-Event-ID set to its cursor, which no log holds', async () => {
      p.mode = 'hold';
      expect(p.cutStreams(), 'open streams cut').toBe(1);
      await expect.poll(() => streams(w).length, { timeout: 10_000 }).toBe(2);
      expect(streams(w)[1]?.lastEventId).toBe(c1);
      expect(unlogged(), 'the cursor is in no log').toBe(true);
      // Nothing happened meanwhile: the cursor is still the server's own, so the server goes live.
      expect((await serverState(server, token)).cursor).toBe(c1);
      p.mode = 'pass';
      p.release();
    });

    await step('THEN the reconnected stream goes live without replay, and the dashboard applies the events that follow', async () => {
      await expectShown(page, 'connected');
      await postHooks(server, session, 'pre-tool-use-bash-subagent', 'post-tool-use-bash-subagent');
      c2 = await quietCursor(server, token, session);
      expect(c2 > c1, `server cursor ${c2} after ${c1}`).toBe(true);
      await page.waitForTimeout(1000); // NFR-01: an event reaches the page within 1 s
      // The page's cursor is what its next reconnect resumes from.
      p.mode = 'hold';
      expect(p.cutStreams()).toBe(1);
      await expect.poll(() => streams(w).length, { timeout: 10_000 }).toBe(3);
      expect(streams(w)[2]?.lastEventId, 'cursor after the live events').toBe(c2);
      p.mode = 'pass';
      p.release();
      await expectShown(page, 'connected');
      await scanView('connected to a session held only in memory');
    });

    await step('THEN the dashboard fetches no new snapshot and shows no resync', async () => {
      await page.waitForTimeout(1000);
      // A resync always refetches /v1/state; there was one snapshot, the first.
      expect(snapshots(w), 'no second /v1/state').toHaveLength(1);
      expect(w.cursors).toEqual([c1]);
      expect(w.answers.filter((a) => a.status !== 200), 'every /v1/ answer was 200').toEqual([]);
      expect(await stateNames(page)).not.toContain('offline');
      await expectShown(page, 'connected');
      expect(unlogged(), 'still held only in memory').toBe(true);
    });
  } finally {
    await proxy?.close();
    const stop = cli(['stop'], dir);
    if (existsSync(join(run, 'server.json'))) throw new Error(`server in ${dir} still running after stop: ${stop.stdout}${stop.stderr}`);
  }
});

test('dashboard-live-state › Retries back off and go offline', { tag: ['@FR-83', '@FR-85'] }, async ({ page, step, scanView, baseURL }, info) => {
  const server = baseURL!;
  const token = serverToken();
  const session = sessionFor(info, 'backoff');
  await postHooks(server, session, 'session-start');
  await quietCursor(server, token, session);
  const proxy = await startProxy(server);
  try {
    await recordStates(page);
    const w = await watch(page);
    let cut = 0;

    await step('WHEN the dashboard is connected and then every reconnect attempt fails (the server cannot be reached)', async () => {
      await open(page, `${proxy.origin}/#token=${token}`);
      await expectShown(page, 'connected');
      proxy.mode = 'refuse';
      cut = Date.now();
      expect(proxy.cutStreams()).toBe(1); // failure 1: the stream drops
    });

    await step('THEN the indicator shows Offline after 3 failures in a row, and stays Offline while the retries continue', async () => {
      // stream 1 dropped; attempts 2 and 3 are refused (failures 2 and 3), attempt 4 too (failure 4)
      await expect.poll(() => streams(w).length, { timeout: 20_000 }).toBe(4);
      await page.waitForTimeout(1000); // attempt 4 reaches the proxy and is refused; attempt 5 is 4 s away
      expect(proxy.refused(), 'attempts refused by the proxy').toBeGreaterThanOrEqual(3);
      proxy.mode = 'pass'; // attempt 5 will reach the server
      await expectShown(page, 'offline');
      await expect(hint(page)).toHaveText(msg('conn.hint.failures'));
      const seen = await statesSeen(page);
      expect(seen.map((x) => x.s).slice(-3)).toEqual(['connected', 'reconnecting', 'offline']);
      const s = streams(w);
      const offlineAt = seen[seen.length - 1]!.at;
      expect(offlineAt, 'offline only once the third failure happened').toBeGreaterThanOrEqual(s[2]!.at);
      expect(offlineAt, 'offline before the fourth attempt').toBeLessThan(s[3]!.at);
      await scanView('offline, still retrying');
    });

    await step('THEN once an attempt succeeds the indicator shows Connected again', async () => {
      await expect.poll(() => streams(w).length, { timeout: 20_000 }).toBe(5);
      await expectShown(page, 'connected');
      await expect(hint(page)).toHaveCount(0);
      const names = await stateNames(page);
      expect(names.slice(names.indexOf('offline')), 'no "reconnecting" between offline and connected').toEqual(['offline', 'connected']);
      expect(snapshots(w), 'resumed from the cursor, no new snapshot').toHaveLength(1);
      await scanView('connected after the retries');
    });

    await step('THEN the attempts were spaced 500 ms, 1 s, 2 s and 4 s apart (doubling; the 10 s cap is in stream.test.ts)', async () => {
      const s = streams(w);
      const gaps = [s[1]!.at - cut, s[2]!.at - s[1]!.at, s[3]!.at - s[2]!.at, s[4]!.at - s[3]!.at];
      await info.attach('retry-gaps.json', { body: JSON.stringify({ gaps, expected: [500, 1000, 2000, 4000] }), contentType: 'application/json' });
      [500, 1000, 2000, 4000].forEach((want, i) => {
        expect(gaps[i], `gap ${i + 1} (want ${want} ms)`).toBeGreaterThanOrEqual(want - 50);
        expect(gaps[i], `gap ${i + 1} (want ${want} ms)`).toBeLessThan(want * 1.5);
      });
    });
  } finally {
    await proxy.close();
  }
});

test('dashboard-live-state › Server restarted with a new token', { tag: ['@FR-83', '@SEC-02'] }, async ({ page, step, scanView }, info) => {
  // A server of its own, so restarting it does not touch the shared one.
  const dir = join(OUT, `restart-${info.project.name}`);
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir, { recursive: true });
  const run = join(dir, `.${NAME}`, 'run');
  const serve = (port: number) => cli(['serve', '--port', String(port), '--detach', '--quiet'], dir);
  try {
    const up = serve(0);
    expect(up.status, up.stdout + up.stderr).toBe(0);
    const before = serverInfo(run);
    expect(before.port).not.toBe(4777);
    const base = `http://127.0.0.1:${before.port}`;
    const oldToken = serverToken(run);
    await postHooks(base, sessionFor(info, 'restart'), 'session-start');
    await recordStates(page);
    const w = await watch(page);

    await step('WHEN the dashboard is connected to the server', async () => {
      await open(page, `${base}/#token=${oldToken}`);
      await expectShown(page, 'connected');
    });

    await step('WHEN the server restarts, and its per-start token changes', async () => {
      const stop = cli(['stop'], dir);
      expect(stop.status, stop.stdout + stop.stderr).toBe(0);
      const again = serve(before.port);
      expect(again.status, again.stdout + again.stderr).toBe(0);
      const after = serverInfo(run);
      expect(after.port).toBe(before.port);
      expect(after.pid).not.toBe(before.pid);
      expect(serverToken(run) === oldToken, 'a new token per start').toBe(false);
    });

    await step('THEN the server answers 401, and the indicator shows Offline with an instruction to open the dashboard link from the terminal again', async () => {
      await expect(hint(page)).toHaveText(msg('conn.hint.unauthorized'), { timeout: 30_000 });
      await expectShown(page, 'offline');
      expect(w.answers.at(-1)).toEqual({ path: '/v1/stream', status: 401 });
      for (const c of w.calls) expect(c.authorization, `${c.path} carries the page's token`).toBe(`Bearer ${oldToken}`);
      await scanView('offline, token rejected after a restart');
    });

    await step('THEN the dashboard stops retrying', async () => {
      const n = w.calls.length;
      await page.waitForTimeout(10_500); // longer than the longest retry delay (10 s)
      expect(w.calls.length, 'no request after the 401').toBe(n);
      await expectShown(page, 'offline');
    });
  } finally {
    const stop = cli(['stop'], dir);
    if (existsSync(join(run, 'server.json'))) throw new Error(`server in ${dir} still running after stop: ${stop.stdout}${stop.stderr}`);
  }
});

test('dashboard-live-state › Connection lost', { tag: ['@FR-83', '@FR-85', '@NFR-09'] }, async ({ page, step, scanView, baseURL }, info) => {
  const server = baseURL!;
  const token = serverToken();
  const session = sessionFor(info, 'lost');
  await postHooks(server, session, 'session-start');
  const cursor = await quietCursor(server, token, session);
  const proxy = await startProxy(server);
  try {
    await recordStates(page);
    const w = await watch(page);
    let connectedIcon = '';

    await step('WHEN the stream errors and a reconnect attempt starts', async () => {
      await open(page, `${proxy.origin}/#token=${token}`);
      await expectShown(page, 'connected');
      connectedIcon = await indicator(page).locator('svg.sw-icon').innerHTML();
      await scanView('connected');
      proxy.mode = 'hold'; // the attempt gets no answer yet
      expect(proxy.cutStreams()).toBe(1);
      await expect.poll(() => streams(w).length, { timeout: 10_000 }).toBe(2);
    });

    await step('THEN the indicator shows the word "Reconnecting" with its icon', async () => {
      await expectShown(page, 'reconnecting');
      const icon = await indicator(page).locator('svg.sw-icon').innerHTML();
      expect(icon, 'a different icon from Connected (FR-85)').not.toBe(connectedIcon);
    });

    await step('THEN screen readers are notified: the indicator is a polite live status region whose text changed', async () => {
      await expect(indicator(page)).toHaveAttribute('role', 'status');
      await expect(indicator(page)).toHaveAttribute('aria-live', 'polite');
      await expect(indicator(page)).toHaveAttribute('aria-atomic', 'true');
      await expect(indicator(page)).toContainText(WORD.reconnecting);
      expect((await stateNames(page)).slice(-2)).toEqual(['connected', 'reconnecting']);
      await scanView('reconnecting');
    });

    await step('THEN the attempt is answered and the indicator returns to Connected, resuming from its cursor', async () => {
      expect(streams(w)[1]?.lastEventId).toBe(cursor);
      proxy.mode = 'pass';
      proxy.release();
      await expectShown(page, 'connected');
      await page.waitForTimeout(500);
      await expectShown(page, 'connected'); // and stays connected on the real stream
    });
  } finally {
    await proxy.close();
  }
});

test('dashboard-live-state › Indicator reachable by keyboard', { tag: ['@NFR-09', '@FR-85'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const session = sessionFor(info, 'keyboard');
  await postHooks(baseURL!, session, 'session-start');
  await quietCursor(baseURL!, token, session);

  await step('WHEN the user tabs through the header', async () => {
    await open(page, `/#token=${token}`);
    await expectShown(page, 'connected');
    expect(await page.evaluate(() => document.activeElement === document.body)).toBe(true);
    await page.keyboard.press('Tab');
  });

  await step("THEN the indicator's state word is exposed in its accessible name without a pointer hover", async () => {
    await expect(indicator(page)).toBeFocused();
    await expect(indicator(page)).toHaveAccessibleName(nameOf(WORD.connected));
    const ring = await indicator(page).evaluate((el) => {
      const cs = getComputedStyle(el);
      return { visible: el.matches(':focus-visible'), style: cs.outlineStyle, width: parseFloat(cs.outlineWidth) };
    });
    expect(ring.visible).toBe(true);
    expect(ring.style).not.toBe('none');
    expect(ring.width).toBeGreaterThanOrEqual(2);
    await scanView('indicator focused');
  });

  await step('THEN Tab moves on through the language switcher (add-ui-i18n) to the theme toggle', async () => {
    for (const code of [msg('lang.code.en'), msg('lang.code.id')]) {
      await page.keyboard.press('Tab');
      await expect(page.getByRole('button', { name: new RegExp(`^${code}:`) })).toBeFocused();
    }
    await page.keyboard.press('Tab');
    await expect(page.getByRole('button', { name: new RegExp(`^${msg('theme.label')}:`) })).toBeFocused();
  });
});

test('dashboard-live-state › Token not persisted', { tag: ['@SEC-02'] }, async ({ page, step, scanView, baseURL, requests }, info) => {
  const token = serverToken();
  const session = sessionFor(info, 'token');
  await postHooks(baseURL!, session, 'session-start');
  await quietCursor(baseURL!, token, session);
  const w = await watch(page);

  await step('WHEN the dashboard has loaded with a token in the URL fragment', async () => {
    await open(page, `/#token=${token}`);
    await expectShown(page, 'connected');
  });

  await step('THEN the address bar no longer shows the token', async () => {
    expect(page.url()).toBe(`${baseURL}/`);
    expect(await page.evaluate(() => location.hash)).toBe('');
    expect(await page.evaluate(() => document.documentElement.outerHTML), 'not in the page').not.toContain(token);
    await scanView('token removed from the address bar');
  });

  await step('THEN neither localStorage, sessionStorage, nor cookies contain it', async () => {
    const stores = await page.evaluate(() => ({
      local: JSON.stringify({ ...localStorage }),
      session: JSON.stringify({ ...sessionStorage }),
      cookie: document.cookie,
    }));
    for (const [where, value] of Object.entries(stores)) expect(value, where).not.toContain(token);
    expect(await page.context().cookies()).toEqual([]);
    expect(JSON.stringify(await page.context().storageState()), 'storage state').not.toContain(token);
  });

  await step('THEN the server receives it only as an Authorization: Bearer header, never in a URL', async () => {
    expect(snapshots(w).length).toBeGreaterThanOrEqual(1);
    expect(streams(w).length).toBeGreaterThanOrEqual(1);
    for (const c of w.calls) expect(c.authorization, c.path).toBe(`Bearer ${token}`);
    for (const r of requests) {
      const u = new URL(r);
      expect(u.pathname + u.search, 'what the server sees of the URL').not.toContain(token);
    }
    for (const c of w.calls) expect(c.url, c.path).not.toContain(token);
    expect(readFileSync(SERVER_LOG, 'utf8'), 'server log').not.toContain(token);
  });

  await withDemo(info, 'token', async (srv) => {
    const dw = await watch(page);
    const seen = requests.length;

    await step('WHEN the dashboard is opened from the link `specwave demo` printed, which carries the token and the replay speed in the fragment', async () => {
      await page.goto('about:blank'); // a new document
      await openDemoLink(page, srv.link);
      await expectShown(page, 'connected');
    });

    await step('THEN the address bar keeps only the replay speed, the page does not hold the token, and neither storage nor cookies do', async () => {
      expect(page.url()).toBe(`${srv.base}/#replay=${srv.speed}`);
      expect(await page.evaluate(() => document.documentElement.outerHTML), 'not in the page').not.toContain(srv.token);
      const stores = await page.evaluate(() => ({
        local: JSON.stringify({ ...localStorage }),
        session: JSON.stringify({ ...sessionStorage }),
        cookie: document.cookie,
      }));
      for (const [where, value] of Object.entries(stores)) expect(value, where).not.toContain(srv.token);
      expect(await page.context().cookies()).toEqual([]);
      expect(JSON.stringify(await page.context().storageState()), 'storage state').not.toContain(srv.token);
      await scanView('demo, token removed from the address bar');
    });

    await step('THEN the demo server receives the token only as an Authorization: Bearer header, never in a URL', async () => {
      expect(streams(dw).length, 'the recording is read from /v1/stream').toBeGreaterThanOrEqual(1);
      for (const c of dw.calls) {
        expect(c.authorization, c.path).toBe(`Bearer ${srv.token}`);
        expect(c.url, c.path).not.toContain(srv.token);
      }
      for (const r of requests.slice(seen)) expect(r, 'what the demo server sees of the URL').not.toContain(srv.token);
    });
  });
});

test('dashboard-live-state › Page opened without a token', { tag: ['@SEC-02', '@FR-83'] }, async ({ page, step, scanView, baseURL }, info) => {
  const token = serverToken();
  const session = sessionFor(info, 'notoken');
  await postHooks(baseURL!, session, 'session-start');
  await quietCursor(baseURL!, token, session);
  const w = await watch(page);
  let before = 0;

  await step('WHEN the dashboard is opened with no token in the fragment', async () => {
    await open(page, '/');
  });

  await step('THEN it makes no request for session data, and the indicator shows Offline with an instruction to open the dashboard link from the terminal again', async () => {
    await expectShown(page, 'offline');
    await expect(hint(page)).toHaveText(msg('conn.hint.no-token'));
    await page.waitForTimeout(1000);
    expect(w.calls, 'no /v1/ request').toEqual([]);
    await scanView('offline, no token');
  });

  await step('WHEN the dashboard is reloaded after it read the token and removed it from the address bar', async () => {
    await page.goto('about:blank'); // a new document, not a fragment change on the open one
    await open(page, `/#token=${token}`);
    await expectShown(page, 'connected');
    before = w.calls.length;
    const res = await page.reload();
    expect(res?.status()).toBe(200);
    await settle(page);
  });

  await step('THEN it again makes no request for session data and shows Offline with the instruction', async () => {
    expect(page.url()).toBe(`${baseURL}/`);
    await expectShown(page, 'offline');
    await expect(hint(page)).toHaveText(msg('conn.hint.no-token'));
    await page.waitForTimeout(1000);
    expect(w.calls.length, 'no /v1/ request after the reload').toBe(before);
    await scanView('offline after a reload');
  });

  await withDemo(info, 'notoken', async (srv) => {
    const dw = await watch(page);

    await step('WHEN a demo link is opened with the replay speed but no token', async () => {
      await page.goto('about:blank');
      const res = await page.goto(`${srv.base}/#replay=${srv.speed}`);
      expect(res?.status(), 'GET / status').toBe(200);
      await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
      await settle(page);
    });

    await step('THEN it makes no request for session data, and the indicator shows Offline with the instruction to open the dashboard link again', async () => {
      await expectShown(page, 'offline');
      await expect(hint(page)).toHaveText(msg('conn.hint.no-token'));
      await page.waitForTimeout(1000);
      expect(dw.calls, 'no /v1/ request').toEqual([]);
      await scanView('demo, offline, no token');
    });
  });
});
