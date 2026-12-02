// Browser check for the demo-session capability (OpenSpec change
// add-demo-session) against the real `specwave demo` (FR-73, FR-72, ADR-058):
// the shared demo server global setup starts on a clean machine (only a fake
// openspec and claude on PATH, an empty HOME, and on macOS a sandbox that
// denies every outbound connection but loopback; support/demo.ts), and the
// test's own server in "Demo on a clean machine". `--port 0`, never 4777; the
// project directories must stay empty. One test per scenario the browser can
// show, titled "demo-session › <scenario>" as in
// openspec/changes/add-demo-session/specs/demo-session/spec.md; each WHEN/THEN
// is a step with a full-page screenshot, and every view has an axe scan, in
// English and, where the demo shows its words, in Bahasa Indonesia. Every
// non-loopback request is blocked and fails the run (NFR-10).
//
// Not in e2e (covered elsewhere):
// - "Cross-platform golden check": a CI fold on darwin, linux, and windows
//   (job demo-fold in .github/workflows/ci.yml, task 4.2): Go
//   internal/project TestGoldenSessions/demo (byte for byte),
//   TestGoldenDeterminism/demo, internal/demo TestEmbeddedLogEqualsGoldenLog,
//   and web/src/state/parity.test.ts › demo.
// - The archive stage in the stage pipeline: that region is empty on this base
//   (add-stage-pipeline-ui). "Demo content is complete" checks it on the
//   projection behind the view: the stream the page reads, folded by the same
//   driver and reducer in Node, and the server's GET /v1/state. Go: internal/
//   project TestDemoSessionContent.
// - The harness side of "Approval card in demo" (a PermissionRequest hook gets
//   the empty body): shown here once from Node; Go cmd/specwave
//   TestDemoNeverSendsAnApprovalToAHarness covers every route.
import { mkdirSync, readFileSync, readdirSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import type { Page } from '@playwright/test';
import { createReplay, loadRecording } from '../../src/state/replay';
import { createStore } from '../../src/state/store';
import { expect, settle, test } from '../support/fixtures';
import { machineAt, startDemo, toolsRun, type DemoServer } from '../support/demo';
import { readEvents, redact, SESSIONS } from '../support/replay';
import { outRoot, repoRoot } from '../support/server';

type Messages = Record<string, string>;
const load = (lang: string): Messages => JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', `${lang}.json`), 'utf8')) as Messages;
const catalogs: Record<'en' | 'id', Messages> = { en: load('en'), id: load('id') };
const word = (lang: 'en' | 'id', k: string): string => {
  const v = catalogs[lang][k];
  if (v === undefined) throw new Error(`missing i18n key ${k} in ${lang}`);
  return v;
};
const msg = (k: string): string => word('en', k);

const OUT = outRoot('add-demo-session');
const DEMO_LOG = join(SESSIONS, 'demo.events.jsonl');
const EXPECTED = JSON.parse(new TextDecoder('utf-8').decode(readFileSync(join(SESSIONS, 'demo.expected.json')))) as Record<string, unknown>;
const EVENTS = readEvents(DEMO_LOG);
const N = EVENTS.length;
/** 1-based position after the first event of a kind. */
const positionOf = (kind: string): number => EVENTS.findIndex((e) => e.kind === kind) + 1;
const REQUEST = EVENTS.find((e) => e.kind === 'approval.request')!;
const REQUEST_ID = String(REQUEST.payload?.request_id);
const REQUEST_AGENT = (REQUEST as unknown as { agent: { id: string } }).agent.id;
const REQUEST_COMMAND = String(REQUEST.payload?.command);
/** Sub-agent ids in spawn order, and the position after the third spawn (three running at once). */
const SPAWNS = EVENTS.map((e, i) => ({ e, i })).filter(({ e }) => e.kind === 'agent.spawn');
const THIRD_PARALLEL_SPAWN = SPAWNS[3]!.i + 1; // spawns 2-4 are the apply agents, started together

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; run through the e2e config so global setup starts the demo server`);
  return v;
}
const shared = (): { base: string; token: string } => ({ base: env('SW_E2E_BASE_URL'), token: env('SW_E2E_DEMO_TOKEN') });
const machine = () => machineAt(env('SW_E2E_DEMO_MACHINE'), process.env.SW_E2E_DEMO_SANDBOX === '1', process.env.SW_E2E_DEMO_PROBE ?? '');

/** The link `specwave demo` prints for a server and a speed (TRD §7.1). */
const linkFor = (base: string, token: string, speed: number): string => `${base}/#token=${token}&replay=${speed}`;

// ------------------------------------------------------------------ the page

const controls = (page: Page) => page.getByTestId('replay-controls');
const stateWord = (page: Page) => page.getByTestId('replay-word');
const positionText = (page: Page) => page.getByTestId('replay-position');
const scrubber = (page: Page) => page.getByTestId('replay-scrubber');
const toggle = (page: Page) => page.getByTestId('replay-toggle');
const stepButton = (page: Page) => page.getByTestId('replay-step');
const speedButton = (page: Page, s: number) => page.getByTestId(`replay-speed-${s}`);
const cards = (page: Page) => page.getByTestId('agent-card');
const card = (page: Page, agent: string) => page.locator(`[data-testid="agent-card"][data-agent="${agent}"]`);
const pos = (k: number, lang: 'en' | 'id' = 'en'): string => `${word(lang, 'replay.event')} ${k} ${word(lang, 'replay.of')} ${N}`;

/** Opens a demo link and waits for the dashboard and its replay controls. */
async function openDemo(page: Page, link: string): Promise<void> {
  const res = await page.goto(link);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await expect(controls(page), 'replay controls (the demo loaded)').toBeVisible({ timeout: 20_000 });
  await expect(scrubber(page)).not.toHaveAttribute('max', '0');
}

async function waitEnded(page: Page, timeout: number, lang: 'en' | 'id' = 'en'): Promise<void> {
  await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout });
  await expect(positionText(page)).toHaveText(pos(N, lang));
  await expect(stateWord(page)).toHaveText(word(lang, 'replay.ended'));
}

/** Pauses (if playing) and moves to event k with the keyboard on the scrubber (one event per arrow key). */
async function goToEvent(page: Page, k: number, lang: 'en' | 'id' = 'en'): Promise<void> {
  if ((await controls(page).getAttribute('data-state')) === 'playing') await toggle(page).click();
  await scrubber(page).focus();
  await page.keyboard.press('Home');
  for (let i = 0; i < k; i++) await page.keyboard.press('ArrowRight');
  await expect(positionText(page)).toHaveText(pos(k, lang));
}

async function chooseLanguage(page: Page, lang: 'en' | 'id'): Promise<void> {
  const button = page.getByRole('button', { name: `${word(lang, `lang.code.${lang}`)}: ${word(lang, `lang.name.${lang}`)}` });
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('html')).toHaveAttribute('lang', lang);
}

/** A request from the page itself (same origin, so the Host/Origin guard passes), with or without the token. */
async function fromPage(page: Page, method: string, path: string, token: string | null, body?: unknown): Promise<{ status: number; body: unknown }> {
  return page.evaluate(
    async ({ method, path, token, body }) => {
      const headers: Record<string, string> = { 'content-type': 'application/json' };
      if (token !== null) headers.authorization = `Bearer ${token}`;
      const res = await fetch(path, { method, headers, ...(body === undefined ? {} : { body: JSON.stringify(body) }) });
      const text = await res.text();
      let parsed: unknown = text;
      try {
        parsed = JSON.parse(text);
      } catch {
        // not JSON; kept as text
      }
      return { status: res.status, body: parsed };
    },
    { method, path, token, body },
  );
}

async function serverState(base: string, token: string): Promise<Record<string, unknown>> {
  const res = await fetch(`${base}/v1/state`, { headers: { authorization: `Bearer ${token}` } });
  expect(res.status, 'GET /v1/state').toBe(200);
  return (await res.json()) as Record<string, unknown>;
}

const wire = (s: unknown): unknown => JSON.parse(JSON.stringify(s));

/** Everything the dashboard shows of the session, as text, without the live regions (they hold transient announcements). */
interface Shown {
  replay: string;
  regions: Record<string, string>;
  cards: string[];
  wires: string[];
  messages: string[];
  approvals: string[];
}

async function shown(page: Page): Promise<Shown> {
  return page.evaluate(() => {
    const squash = (s: string | null | undefined): string => (s ?? '').replace(/\s+/g, ' ').trim();
    const text = (root: Element, sel: string): string => squash(root.querySelector(sel)?.textContent);
    const regions: Record<string, string> = {};
    for (const r of document.querySelectorAll('[data-region]')) {
      const copy = r.cloneNode(true) as Element;
      copy.querySelectorAll('[role="status"], [aria-live]').forEach((n) => n.remove());
      regions[r.getAttribute('data-region') ?? '?'] = squash(copy.textContent);
    }
    const all = (sel: string, f: (el: Element) => string): string[] => [...document.querySelectorAll(sel)].map(f);
    return {
      replay: `${text(document.body, '[data-testid="replay-word"]')} | ${text(document.body, '[data-testid="replay-position"]')} | ${text(document.body, '[data-testid="replay-time"]')}`,
      regions,
      cards: all('[data-testid="agent-card"]', (el) =>
        [el.getAttribute('data-agent'), el.getAttribute('data-status'), el.getAttribute('aria-level'), text(el, '[data-testid="agent-activity"]'), el.querySelector('[data-testid="context-meter"]')?.getAttribute('data-level'), text(el, '[data-testid="context-meter"]')].join(' | '),
      ),
      wires: all('[data-testid="wire"]', (el) => `${el.getAttribute('data-from')} > ${el.getAttribute('data-to')} (${el.getAttribute('data-link')})`),
      messages: all('[data-testid="message"]', (el) =>
        [el.getAttribute('data-kind'), text(el, '[data-testid="message-from"]'), text(el, '[data-testid="message-to"]'), text(el, '[data-testid="message-via"]'), text(el, '[data-testid="message-body"]')].join(' | '),
      ),
      approvals: all('[data-testid="approval-card"], [data-testid="decided-item"]', (el) => `${el.getAttribute('data-testid')} ${el.getAttribute('data-status')}: ${squash(el.textContent)}`),
    };
  });
}

// --------------------------------------------------------------------- tests

test('demo-session › Demo content is complete', { tag: ['@FR-73', '@FR-33', '@FR-85'] }, async ({ page, step, scanView }, info) => {
  info.annotations.push({
    type: 'not in e2e',
    description: 'the archive stage in the stage pipeline: an empty region on this base (add-stage-pipeline-ui); checked on the projection behind the view, and in Go TestDemoSessionContent',
  });
  const { base, token } = shared();

  await step('WHEN the bundled demo log is folded into a projection: `specwave demo` replays it in the dashboard to its end (8x)', async () => {
    await openDemo(page, linkFor(base, token, 8));
    await waitEnded(page, 60_000);
  });

  await step('THEN the crew canvas shows at least three sub-agents with a parent: level-2 cards under the orchestrator, joined to it by wires', async () => {
    const root = card(page, 'main');
    await expect(root).toHaveAttribute('aria-level', '1');
    const rootKey = (await root.getAttribute('data-key'))!;
    const subs = page.locator('[data-testid="agent-card"][aria-level="2"]');
    expect(await subs.count(), 'sub-agent cards with a parent').toBeGreaterThanOrEqual(3);
    for (const sub of await subs.all()) {
      const desc = await sub.evaluate((el) => document.getElementById(el.getAttribute('aria-describedby') ?? '')?.textContent ?? '');
      expect(desc, 'card description names the parent').toBe(`Level 2, child of ${msg('crew.orchestrator')}, ${msg('crew.link.explicit')}`);
      const key = (await sub.getAttribute('data-key'))!;
      await expect(page.locator(`[data-testid="wire"][data-from="${rootKey}"][data-to="${key}"]`), `wire from the orchestrator to ${key}`).toHaveCount(1);
      // FR-85: the status is a word and an icon.
      await expect(sub.getByTestId('status-badge')).toHaveAttribute('data-status', 'done');
      await expect(sub.getByTestId('status-badge')).toContainText(msg('status.done'));
      await expect(sub.getByTestId('status-badge').locator('svg.sw-icon')).toBeVisible();
    }
    // FR-33: the hook events of a sub-agent carry no change id, so the sub-agents show under Unassigned.
    await expect(page.locator('[data-testid="crew-section"][data-change=""]')).toContainText(msg('crew.unassigned'));
  });

  await step('AND each agent shows its context usage (a meter with a level, a percentage, and its token figures)', async () => {
    const n = await cards(page).count();
    expect(n, 'agent cards: the orchestrator and five sub-agents').toBe(6);
    for (const c of await cards(page).all()) {
      const meter = c.getByTestId('context-meter');
      await expect(meter).not.toHaveAttribute('data-level', 'unknown');
      await expect(meter).toContainText(/\d+%/); // the figure on screen
      // The figures assistive technology reads: "<peak> of <window> tokens (<pct>%)".
      await expect(meter.getByRole('meter')).toHaveAttribute('aria-valuetext', / tokens \(\d+%\)/);
    }
  });

  await step('THEN the message stream shows briefs, reports, and at least one relay, each as a word and an icon', async () => {
    const kinds = await page.getByTestId('message').evaluateAll((els) => els.map((el) => el.getAttribute('data-kind')));
    await info.attach('message kinds, newest first', { body: kinds.join('\n'), contentType: 'text/plain' });
    expect(kinds.filter((k) => k === 'brief').length, 'briefs').toBeGreaterThanOrEqual(1);
    expect(kinds.filter((k) => k === 'report').length, 'reports').toBeGreaterThanOrEqual(1);
    const relay = page.locator('[data-testid="message"][data-kind="relay"]');
    expect(await relay.count(), 'relay messages').toBeGreaterThanOrEqual(1);
    await expect(relay.first().locator('.sw-msg__word')).toHaveText(msg('stream.kind.relay'));
    await expect(relay.first().locator('.sw-msg__kind svg')).toBeVisible();
    await expect(relay.first().getByTestId('message-via')).toContainText(msg('stream.via'));
  });

  await step('THEN the approval inbox holds one decided request, allowed by the user, and none waiting', async () => {
    await expect(page.getByTestId('approval-card')).toHaveCount(0);
    await expect(page.getByTestId('approval-inbox')).toContainText(msg('inbox.empty'));
    const toggleDecided = page.getByTestId('decided-toggle');
    await expect(toggleDecided).toHaveText(`${msg('inbox.decided')} (1)`);
    await toggleDecided.click();
    const item = page.getByTestId('decided-item');
    await expect(item).toHaveCount(1);
    await expect(item).toHaveAttribute('data-request-id', REQUEST_ID);
    await expect(item).toHaveAttribute('data-status', 'approved');
    await expect(item.getByTestId('status-badge')).toContainText(msg('status.approved'));
    await expect(item).toContainText(`${msg('inbox.by')} ${msg('inbox.by.user')}`);
    await expect(item).toContainText(REQUEST_COMMAND);
  });

  await step('THEN the change behind the view has its archive stage done: the stream the page reads, folded by the same driver and reducer, is demo.expected.json, as is GET /v1/state', async () => {
    const events = await loadRecording({ token, baseUrl: base });
    expect(events.map((e) => e.id), 'the stream sends every event of the bundled log, in order').toEqual(EVENTS.map((e) => e.id));
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const replay = createReplay({ store, events, speed: 8 });
    replay.seek(events.length);
    const state = wire(store.getState()) as { changes: Record<string, { stages: Record<string, string>; archived: boolean }> };
    const change = state.changes['add-dark-mode']!;
    await info.attach('add-dark-mode stages', { body: JSON.stringify(change, null, 2), contentType: 'application/json' });
    expect(change.stages.archive, 'archive stage').toBe('done');
    expect(change.archived, 'archived').toBe(true);
    expect(state, 'replayed state').toEqual(EXPECTED);
    const served = await serverState(base, token);
    delete served.settings;
    expect(served, 'GET /v1/state').toEqual(EXPECTED);
  });

  await step('AND three sub-agents ran at once: scrubbed back to the third parallel spawn, three cards are Running', async () => {
    await goToEvent(page, THIRD_PARALLEL_SPAWN);
    const running = page.locator('[data-testid="agent-card"][aria-level="2"][data-status="running"]');
    await expect(running).toHaveCount(3);
    await scrubber(page).press('End');
    await waitEnded(page, 5_000);
  });
  await scanView('demo ended (en)');

  await step('AND in Bahasa Indonesia the same view shows the Indonesian words', async () => {
    await chooseLanguage(page, 'id');
    await expect(page.locator('#crew-title')).toHaveText(word('id', 'crew.title'));
    await expect(page.locator('[data-testid="crew-section"][data-change=""]')).toContainText(word('id', 'crew.unassigned'));
    await expect(page.locator('[data-testid="message"][data-kind="relay"]').first().locator('.sw-msg__word')).toHaveText(word('id', 'stream.kind.relay'));
    await expect(page.getByTestId('decided-toggle')).toHaveText(`${word('id', 'inbox.decided')} (1)`);
    await expect(page.getByTestId('decided-item').getByTestId('status-badge')).toContainText(word('id', 'status.approved'));
    await expect(stateWord(page)).toHaveText(word('id', 'replay.ended'));
    await expect(positionText(page)).toHaveText(pos(N, 'id'));
  });
  await scanView('demo ended (id)');
});

test('demo-session › Demo on a clean machine', { tag: ['@FR-73', '@NFR-10'] }, async ({ page, step, scanView }, info) => {
  const m = machine();
  const project = join(OUT, 'projects', `clean-${info.project.name}`);
  let srv: DemoServer | undefined;
  try {
    await step('WHEN a user runs `specwave demo` on a machine with no agent harness and no OpenSpec CLI installed', async () => {
      rmSync(project, { recursive: true, force: true });
      mkdirSync(project, { recursive: true });
      // PATH is a directory with only a fake openspec and claude, which leave a marker if run.
      expect(m.env.PATH, 'PATH on the clean machine').toBe(m.bin);
      expect(readdirSync(m.bin).sort(), 'the only tools on PATH').toEqual(['claude', 'claude.cmd', 'openspec', 'openspec.cmd']);
      srv = await startDemo(['demo', '--open=false'], project, m);
      const out = srv.stdout();
      await info.attach('demo stdout (token redacted)', { body: redact(out), contentType: 'text/plain' });
      await info.attach('clean machine', { body: `PATH=${m.bin}\nHOME=${m.home}\n${m.probe}`, contentType: 'text/plain' });
      expect(out, 'stdout names the bundled session, its event count, and read-only').toContain(`demo: bundled demo session, ${N} events, read-only at ${srv.base}/ (Ctrl-C to stop)`);
      expect(srv.port, 'a free port, never the live server port').not.toBe(4777);
      expect(srv.speed, 'the printed link plays at 1x').toBe(1);
    });

    await step('THEN the dashboard opens on 127.0.0.1 from the printed link, in replay mode, and the token leaves the address bar', async () => {
      await openDemo(page, srv!.link);
      const url = new URL(page.url());
      expect(url.hostname, 'dashboard host').toBe('127.0.0.1');
      expect(url.hash, 'fragment after load (SEC-02: the token is kept in memory only)').toBe('#replay=1');
      await expect(speedButton(page, 1)).toHaveAttribute('aria-pressed', 'true');
    });

    await step('THEN it plays the demo session: Playing at 1x, the first sub-agent appears', async () => {
      await expect(controls(page)).toHaveAttribute('data-state', 'playing');
      await expect(stateWord(page)).toHaveText(msg('replay.playing'));
      await expect(card(page, String((SPAWNS[0]!.e as unknown as { agent: { id: string } }).agent.id))).toBeVisible({ timeout: 30_000 });
    });

    await step('AND the presenter switches to 8x, and it plays to completion', async () => {
      await speedButton(page, 8).click();
      await expect(speedButton(page, 8)).toHaveAttribute('aria-pressed', 'true');
      await waitEnded(page, 90_000);
      await expect(cards(page)).toHaveCount(6);
      await expect(page.getByTestId('message')).toHaveCount(10);
      await expect(page.getByTestId('decided-toggle')).toHaveText(`${msg('inbox.decided')} (1)`);
    });
    await scanView('clean machine, demo ended');

    await step('AND on Ctrl-C the demo exits 0, has run no openspec or claude, and has written no file', async () => {
      const code = await srv!.stop();
      srv = undefined;
      expect(code, 'exit code after an interrupt').toBe(0);
      expect(toolsRun(m), 'tools the demo ran').toEqual([]);
      expect(readdirSync(project), 'files in the project directory').toEqual([]);
    });
  } finally {
    if (srv) await srv.stop();
  }
});

test('demo-session › No egress', { tag: ['@NFR-10', '@FR-73'] }, async ({ page, step, scanView, requests }, info) => {
  const { base, token } = shared();
  const sandboxed = process.env.SW_E2E_DEMO_SANDBOX === '1';
  const probe = process.env.SW_E2E_DEMO_PROBE ?? '';
  if (!sandboxed) info.annotations.push({ type: 'egress', description: `server-side block not available: ${probe}` });
  const failed: string[] = [];
  const statuses: string[] = [];

  await step('GIVEN outbound network is blocked: the browser may reach only 127.0.0.1, and the demo server runs with every outbound connection but loopback denied', async () => {
    await info.attach('egress block', {
      body: [
        'browser: every request to a non-loopback origin is aborted and fails the run (support/fixtures.ts)',
        sandboxed ? `server: under sandbox-exec, ${probe}` : `server: ${probe}`,
      ].join('\n'),
      contentType: 'text/plain',
    });
    page.on('requestfailed', (r) => failed.push(`${r.method()} ${redact(r.url())}: ${r.failure()?.errorText ?? '?'}`));
    page.on('response', (r) => statuses.push(`${r.status()} ${r.request().method()} ${redact(r.url())}`));
  });

  await step('WHEN the demo runs (8x)', async () => {
    await openDemo(page, linkFor(base, token, 8));
  });

  await step('THEN the demo plays to completion', async () => {
    await waitEnded(page, 60_000);
    await expect(cards(page)).toHaveCount(6);
  });

  await step('AND no request failed: every request went to the demo server on 127.0.0.1 and got a 2xx answer', async () => {
    await settle(page);
    await info.attach('responses', { body: statuses.join('\n'), contentType: 'text/plain' });
    expect(failed, 'failed requests').toEqual([]);
    const network = requests.filter((u) => !/^(data|blob):/.test(u)); // in-page resources never reach a network
    expect(network.length, 'requests made').toBeGreaterThan(0);
    for (const url of network) expect(new URL(url).origin, `origin of ${redact(url)}`).toBe(base);
    expect(statuses.filter((s) => !/^2\d\d /.test(s)), 'responses that are not 2xx').toEqual([]);
  });
  await scanView('demo ended with egress blocked');
});

test('demo-session › Scrub in the demo', { tag: ['@FR-72', '@FR-73'] }, async ({ page, context, step, scanView }, info) => {
  test.setTimeout(8 * 60_000);
  const { base, token } = shared();
  const played = await context.newPage(); // the second tab: plays at 1x to its end
  let started = 0;

  await step('GIVEN the demo playing at 1x (the speed `specwave demo` prints) in a second tab', async () => {
    await openDemo(played, linkFor(base, token, 1));
    await expect(controls(played)).toHaveAttribute('data-state', 'playing');
    started = Date.now();
    await expect(speedButton(played, 1)).toHaveAttribute('aria-pressed', 'true');
  });

  await step('WHEN, in this tab, the user pauses the demo and drags the scrubber to the end of its timeline', async () => {
    await openDemo(page, linkFor(base, token, 1));
    await toggle(page).click();
    await expect(controls(page)).toHaveAttribute('data-state', 'paused');
    const box = (await scrubber(page).boundingBox())!;
    const y = box.y + box.height / 2;
    await page.mouse.move(box.x + 4, y);
    await page.mouse.down();
    await page.mouse.move(box.x + box.width + 20, y, { steps: 12 }); // past the end of the track
    await page.mouse.up();
  });

  await step('THEN this tab shows the final state at once: Ended at the last event', async () => {
    await waitEnded(page, 5_000);
    expect(await controls(played).getAttribute('data-state'), 'the 1x tab is still playing').toBe('playing');
  });

  await step('WHEN the second tab has played the demo at 1x to its end', async () => {
    await waitEnded(played, 6 * 60_000);
    const wallMs = Date.now() - started;
    const visibility = await Promise.all([page, played].map((p) => p.evaluate(() => `${document.visibilityState}, focus ${document.hasFocus()}`)));
    await info.attach('1x playback', { body: `wall time ${wallMs} ms for ${(Date.parse(String(EVENTS[N - 1]!.ts)) - Date.parse(String(EVENTS[0]!.ts)))} ms of recorded time; tabs: ${visibility.join(' / ')}`, contentType: 'text/plain' });
    // 1x waits each recorded gap in full (none reaches the 5 s cap): about 114 s; 2x would take about 57 s.
    expect(wallMs, 'wall time of the 1x playback (ms)').toBeGreaterThanOrEqual(100_000);
    await settle(played);
    await played.screenshot({ path: info.outputPath('played-at-1x-end.png'), fullPage: true });
    await info.attach('the tab played at 1x, at its end', { path: info.outputPath('played-at-1x-end.png'), contentType: 'image/png' });
  });

  await step('THEN the dashboard shows the same final state as playing the demo at 1x to its end', async () => {
    await settle(page);
    const scrubbed = await shown(page);
    const atOneX = await shown(played);
    await info.attach('shown after the scrub', { body: JSON.stringify(scrubbed, null, 2), contentType: 'application/json' });
    await info.attach('shown after 1x playback', { body: JSON.stringify(atOneX, null, 2), contentType: 'application/json' });
    expect(scrubbed.cards.length, 'agent cards').toBe(6);
    expect(scrubbed.messages.length, 'messages').toBe(10);
    expect(scrubbed, 'scrubbed to the end vs played at 1x to the end').toEqual(atOneX);
  });
  await scanView('scrubbed to the end');
  await played.close();
});

test('demo-session › Approval card in demo', { tag: ['@FR-73', '@SEC-07', '@FR-85'] }, async ({ page, step, scanView }, info) => {
  const { base, token } = shared();
  const requestAt = positionOf('approval.request');
  const decisionAt = positionOf('approval.decision');
  expect(decisionAt, 'the recorded decision follows the request').toBeGreaterThan(requestAt);
  const sent: string[] = [];
  page.on('request', (r) => sent.push(`${r.method()} ${new URL(r.url()).pathname}`));
  const agent = `${String((EXPECTED.agents as Record<string, { type: string }>)[REQUEST_AGENT]!.type)} (${REQUEST_AGENT})`;
  const noActions = async (): Promise<void> => {
    await expect(page.getByRole('button', { name: /approve|deny|allow|setujui|tolak/i })).toHaveCount(0);
    await expect(page.getByTestId('approval-send-deny')).toHaveCount(0);
  };

  await step('GIVEN the demo paused at its start', async () => {
    await openDemo(page, linkFor(base, token, 1));
    await goToEvent(page, 0);
  });

  await step('WHEN the demo reaches its approval request (Step onto the recorded approval.request)', async () => {
    await goToEvent(page, requestAt - 1);
    await stepButton(page).click();
    await expect(positionText(page)).toHaveText(pos(requestAt));
  });

  await step('THEN the card shows the request, read-only: the command, the agent, the replay note, and no Approve or Deny', async () => {
    await expect(page.getByTestId('approval-pending-title')).toHaveText(`${msg('inbox.pending')} (1)`);
    const cardEl = page.getByTestId('approval-card');
    await expect(cardEl).toHaveCount(1);
    await expect(cardEl).toHaveAttribute('data-request-id', REQUEST_ID);
    await expect(cardEl.getByTestId('approval-command')).toContainText(REQUEST_COMMAND);
    await expect(cardEl.getByTestId('approval-agent')).toHaveText(agent);
    await expect(cardEl.getByTestId('approval-readonly')).toHaveText(msg('replay.readonly'));
    await noActions();
    // FR-34, FR-85: the waiting agent is Blocked, as a word and an icon.
    await expect(card(page, REQUEST_AGENT)).toHaveAttribute('data-status', 'blocked');
    await expect(card(page, REQUEST_AGENT).getByTestId('status-badge')).toContainText(msg('status.blocked'));
  });
  await scanView('approval request (en)');

  await step('AND in Bahasa Indonesia the card reads the same, still with no action', async () => {
    await chooseLanguage(page, 'id');
    await expect(page.getByTestId('approval-pending-title')).toHaveText(`${word('id', 'inbox.pending')} (1)`);
    await expect(page.getByTestId('approval-readonly')).toHaveText(word('id', 'replay.readonly'));
    await expect(card(page, REQUEST_AGENT).getByTestId('status-badge')).toContainText(word('id', 'status.blocked'));
    await noActions();
  });
  await scanView('approval request (id)');

  await step('WHEN the demo plays on to the recorded decision (Step onto approval.decision)', async () => {
    for (let k = requestAt; k < decisionAt; k++) await stepButton(page).click();
    await expect(positionText(page)).toHaveText(pos(decisionAt, 'id'));
  });

  await step('THEN the card shows the recorded decision being made: it moves to Decided as Approved by the user, and the agent runs again', async () => {
    await expect(page.getByTestId('approval-card')).toHaveCount(0);
    const toggleDecided = page.getByTestId('decided-toggle');
    await expect(toggleDecided).toHaveText(`${word('id', 'inbox.decided')} (1)`);
    await toggleDecided.click();
    const item = page.getByTestId('decided-item');
    await expect(item).toHaveAttribute('data-request-id', REQUEST_ID);
    await expect(item).toHaveAttribute('data-status', 'approved');
    await expect(item.getByTestId('status-badge')).toContainText(word('id', 'status.approved'));
    await expect(item).toContainText(`${word('id', 'inbox.by')} ${word('id', 'inbox.by.user')}`);
    await expect(card(page, REQUEST_AGENT)).toHaveAttribute('data-status', 'running');
    await expect(card(page, REQUEST_AGENT).getByTestId('status-badge')).toContainText(word('id', 'status.running'));
  });
  await scanView('recorded decision (id)');

  await step('AND in English the decision reads Approved, decided by you', async () => {
    await chooseLanguage(page, 'en');
    const item = page.getByTestId('decided-item');
    await expect(item.getByTestId('status-badge')).toContainText(msg('status.approved'));
    await expect(item.getByTestId('status-badge').locator('svg.sw-icon')).toBeVisible();
    await expect(item).toContainText(`${msg('inbox.by')} ${msg('inbox.by.user')}`);
    await expect(card(page, REQUEST_AGENT).getByTestId('status-badge')).toContainText(msg('status.running'));
  });
  await scanView('recorded decision (en)');

  await step('THEN no decision endpoint call was sent: the page posted nothing, a forced decision gets 409, and a harness asking gets the empty body', async () => {
    await info.attach('requests from the page', { body: sent.map(redact).join('\n'), contentType: 'text/plain' });
    expect(sent.filter((s) => s.includes('/v1/approvals/') || !s.startsWith('GET ')), 'decision calls, or any request other than a GET, made by the dashboard').toEqual([]);
    const before = await serverState(base, token);
    for (const outcome of ['allow', 'deny']) {
      const r = await fromPage(page, 'POST', `/v1/approvals/${encodeURIComponent(REQUEST_ID)}/decision`, token, { outcome });
      expect(r, `POST decision ${outcome}`).toEqual({ status: 409, body: { error: 'read-only replay' } });
    }
    const anon = await fromPage(page, 'POST', `/v1/approvals/${encodeURIComponent(REQUEST_ID)}/decision`, null, { outcome: 'allow' });
    expect(anon.status, 'POST decision without the token').toBe(401);
    // A harness pointed at the demo is never answered with a decision (SEC-07): an empty body leaves it to the terminal prompt.
    const hook = await fetch(`${base}/v1/hooks/claude-code`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ hook_event_name: 'PermissionRequest', session_id: 'e2e-demo', tool_name: 'Bash', tool_input: { command: 'ls' } }),
    });
    expect({ status: hook.status, body: await hook.text() }, 'PermissionRequest hook on the demo server').toEqual({ status: 200, body: '' });
    expect(await serverState(base, token), 'GET /v1/state after the refused calls').toEqual(before);
  });
});
