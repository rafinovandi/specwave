// Browser check for the session-replay capability (OpenSpec change
// add-session-replay) against the real `specwave replay` (FR-72, ADR-058):
// the shared server global setup starts for the golden session
// two-subagents-approval, and per-test servers for other recordings and
// speeds (support/replay.ts; `--port 0`, never 4777; a scratch project dir
// that must stay empty). One test per scenario the browser can show, titled
// "session-replay › <scenario>" as in
// openspec/changes/add-session-replay/specs/session-replay/spec.md; each
// WHEN/THEN is a step with a full-page screenshot, and every view has an axe
// scan. Every non-loopback request is blocked and fails the run (NFR-10).
//
// No panel renders the store on this base (add-crew-canvas,
// add-message-stream, add-approval-inbox-ui render it later), so what the
// browser shows of the replayed state is the controls: the playback word and
// icon, "Event k of n", and the recorded time. "Golden parity" therefore also
// folds the stream the page reads with the same driver and reducer in Node and
// compares it with the golden projection and with the server's GET /v1/state.
//
// Not in e2e (covered elsewhere):
// - "Invalid file": a CLI exit code, no browser surface. Go
//   cmd/specwave TestReplayInvalidFile and TestReplayUsage; the real binary
//   was also run on a missing, empty, junk, and directory path (stage 3).
// - The approval card itself in "Approval card in a replay", and the brief's
//   text in the message stream in "Markup in a recorded brief": those regions
//   are empty on this base (task 3.2 stays open until a change renders them
//   and reads `replayActive`). Component tests: ReplayControls.test.tsx ›
//   read-only mode flag, and › shows markup in a recorded brief as literal text.
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Page } from '@playwright/test';
import { createReplay, loadRecording } from '../../src/state/replay';
import { createStore } from '../../src/state/store';
import { expect, test } from '../support/fixtures';
import { offsetsOf, readEvents, redact, SESSIONS, startReplay, type ReplayServer } from '../support/replay';
import { outRoot, repoRoot } from '../support/server';

const en = JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Record<string, string>;
const msg = (k: string): string => {
  const v = en[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};

const OUT = outRoot('add-session-replay');
const PROJECT = join(OUT, 'project'); // replay servers run here; it must stay empty
const RECORDINGS = join(OUT, 'recordings'); // written by global setup
const MAIN = join(SESSIONS, 'two-subagents-approval.events.jsonl'); // the shared server's recording
const UNEVEN = join(SESSIONS, 'approval-broker.events.jsonl'); // gaps from 100 ms to 120 s

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; run through the e2e config so global setup starts the replay server`);
  return v;
}
const shared = (): { base: string; token: string } => ({ base: env('SW_E2E_BASE_URL'), token: env('SW_E2E_REPLAY_TOKEN') });

/** The link `specwave replay` prints for a server and a speed (TRD §7.1). */
const linkFor = (base: string, token: string, speed: number): string => `${base}/#token=${token}&replay=${speed}`;

// ------------------------------------------------------------------ controls

const controls = (page: Page) => page.getByTestId('replay-controls');
const stateBox = (page: Page) => page.getByTestId('replay-state');
const stateWord = (page: Page) => page.getByTestId('replay-word');
const positionText = (page: Page) => page.getByTestId('replay-position');
const timeText = (page: Page) => page.getByTestId('replay-time');
const scrubber = (page: Page) => page.getByTestId('replay-scrubber');
const toggle = (page: Page) => page.getByTestId('replay-toggle');
const stepButton = (page: Page) => page.getByTestId('replay-step');
const speedButton = (page: Page, s: number) => page.getByTestId(`replay-speed-${s}`);
const announce = (page: Page) => page.getByTestId('replay-announce');

const pos = (k: number, n: number): string => `${msg('replay.event')} ${k} ${msg('replay.of')} ${n}`;
/** `m:ss`, as the controls show recorded time. */
const clock = (ms: number): string => {
  const s = Math.floor(Math.max(0, ms) / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
};
const median = (xs: number[]): number => {
  const s = [...xs].sort((a, b) => a - b);
  return s.length === 0 ? NaN : s[Math.floor((s.length - 1) / 2)]!;
};

/** Opens a replay link and waits for the controls; the recording has n events. */
async function openReplay(page: Page, link: string, n: number): Promise<void> {
  const res = await page.goto(link);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await expect(controls(page), 'replay controls (the recording loaded)').toBeVisible({ timeout: 20_000 });
  await expect(scrubber(page)).not.toHaveAttribute('max', '0'); // the track is the recorded time
  expect(n).toBeGreaterThan(0);
}

/** Pauses (if playing) and scrubs to the start with the keyboard. */
async function pauseAtStart(page: Page, n: number): Promise<void> {
  if ((await controls(page).getAttribute('data-state')) === 'playing') await toggle(page).click();
  await scrubber(page).focus();
  await page.keyboard.press('Home');
  await expect(positionText(page)).toHaveText(pos(0, n));
  await expect(controls(page)).toHaveAttribute('data-state', 'paused');
}

interface Mark {
  index: number;
  state: string;
  at: number;
}

/**
 * Records, from page load, every position and playback state the controls
 * show, with performance.now(), so gaps are measured where they happen and a
 * short state is not missed by polling. Call before the page loads.
 */
async function recordPlayback(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const log: { index: number; state: string; at: number }[] = [];
    (window as unknown as { __replayMarks: typeof log }).__replayMarks = log;
    const note = (): void => {
      const root = document.querySelector('[data-testid="replay-controls"]');
      if (!root) return;
      const m = /(\d+)\D+(\d+)/.exec(root.querySelector('[data-testid="replay-position"]')?.textContent ?? '');
      if (!m) return;
      const mark = { index: Number(m[1]), state: root.getAttribute('data-state') ?? '', at: performance.now() };
      const last = log[log.length - 1];
      if (!last || last.index !== mark.index || last.state !== mark.state) log.push(mark);
    };
    new MutationObserver(note).observe(document, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['data-state'] });
  });
}
const playbackMarks = (page: Page): Promise<Mark[]> => page.evaluate(() => (window as unknown as { __replayMarks: Mark[] }).__replayMarks);

/** When each position was first shown. */
function firstShown(marks: Mark[]): Map<number, number> {
  const at = new Map<number, number>();
  for (const m of marks) if (!at.has(m.index)) at.set(m.index, m.at);
  return at;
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

// --------------------------------------------------------------------- tests

test('session-replay › Replay a file', { tag: ['@FR-72', '@SEC-02'] }, async ({ page, step, scanView }, info) => {
  const n = readEvents(MAIN).length;
  const offs = offsetsOf(MAIN);
  let srv: ReplayServer | undefined;
  try {
    await step('WHEN the user runs `specwave replay two-subagents-approval.events.jsonl --speed 4`', async () => {
      srv = await startReplay(MAIN, ['--speed', '4'], PROJECT);
      const out = srv.stdout();
      await info.attach('replay stdout (token redacted)', { body: redact(out), contentType: 'text/plain' });
      expect(out, 'stdout names the file, the event count, and read-only').toContain(`${MAIN}, ${n} events, read-only at ${srv.base}/`);
      expect(srv.speed, 'the printed link carries replay=4').toBe(4);
      await recordPlayback(page);
    });

    await step('THEN the dashboard opens from the printed link in replay mode, and the token leaves the address bar', async () => {
      await openReplay(page, srv!.link, n);
      expect(new URL(page.url()).hash, 'fragment after load (SEC-02: the token is kept in memory only)').toBe('#replay=4');
      await expect(speedButton(page, 4)).toHaveAttribute('aria-pressed', 'true');
      for (const s of [1, 2, 8]) await expect(speedButton(page, s)).toHaveAttribute('aria-pressed', 'false');
    });

    await step('THEN it plays the session at 4x: Playing, every event a quarter of its recorded gap later, then Ended', async () => {
      await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout: 30_000 });
      await expect(stateWord(page)).toHaveText(msg('replay.ended'));
      await expect(positionText(page)).toHaveText(pos(n, n));
      await expect(timeText(page)).toHaveText(`${clock(offs[n - 1]!)} / ${clock(offs[n - 1]!)}`);
      const marks = await playbackMarks(page);
      expect(marks.some((m) => m.state === 'playing'), 'the controls showed Playing').toBe(true);
      const at = firstShown(marks);
      const gaps: number[] = [];
      for (let k = 2; k <= n; k++) gaps.push(at.get(k)! - at.get(k - 1)!);
      const recorded = offs.slice(1).map((o, i) => o - offs[i]!);
      await info.attach('gaps at 4x (ms)', { body: JSON.stringify({ recorded, shown: gaps.map((g) => Math.round(g)) }), contentType: 'application/json' });
      expect(gaps.every(Number.isFinite), 'every position from 1 to n was shown').toBe(true);
      // Recorded gaps are 250 ms, so 62.5 ms at 4x; 2x would be 125 ms. Timers never fire early; a loaded host only delays them.
      expect(median(gaps), 'median gap at 4x (ms)').toBeGreaterThanOrEqual(55);
      expect(median(gaps), 'median gap at 4x (ms)').toBeLessThan(125);
    });
    await scanView('replay ended at 4x');
  } finally {
    if (srv) expect(await srv.stop(), 'replay exits 0 on interrupt').toBe(0);
  }
});

test('session-replay › Change speed during playback', { tag: ['@FR-72'] }, async ({ page, step, scanView }, info) => {
  const file = join(RECORDINGS, 'speed-gaps.events.jsonl');
  const n = readEvents(file).length;
  let srv: ReplayServer | undefined;
  try {
    await step('GIVEN a recording with a 60 s idle gap and then 2 s gaps, replaying at 1x', async () => {
      srv = await startReplay(file, ['--speed', '1'], PROJECT);
      await recordPlayback(page);
      await openReplay(page, srv.link, n);
      await expect(speedButton(page, 1)).toHaveAttribute('aria-pressed', 'true');
    });

    await step('WHEN the user switches from 1x to 8x mid-replay (after the third event)', async () => {
      await expect(positionText(page)).toHaveText(pos(3, n), { timeout: 30_000 });
      await speedButton(page, 8).click();
      await expect(speedButton(page, 8)).toHaveAttribute('aria-pressed', 'true');
      await expect(speedButton(page, 1)).toHaveAttribute('aria-pressed', 'false');
    });

    await step('THEN subsequent events are applied with gaps one eighth of the original', async () => {
      await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout: 30_000 });
      const at = firstShown(await playbackMarks(page));
      const gap = (k: number): number => at.get(k)! - at.get(k - 1)!;
      const after = Array.from({ length: n - 4 }, (_, i) => gap(i + 5)); // events 5..n: whole gaps at 8x
      await info.attach('gaps (ms)', {
        body: JSON.stringify({ cap: Math.round(gap(2)), at1x: Math.round(gap(3)), at8x: after.map((g) => Math.round(g)) }),
        contentType: 'application/json',
      });
      // Before the switch: the 60 s gap waits the 5 s cap, the 2 s gap its full length.
      expect(gap(2), '60 s recorded gap at 1x, capped at 5 s of wall time (ms)').toBeGreaterThanOrEqual(4_950);
      expect(gap(2)).toBeLessThan(7_500);
      expect(gap(3), '2 s recorded gap at 1x (ms)').toBeGreaterThanOrEqual(1_950);
      expect(gap(3)).toBeLessThan(3_500);
      // After it: 2,000 / 8 = 250 ms; 4x would be 500 ms and 2x 1,000 ms.
      for (const g of after) expect(g, 'gap at 8x (ms)').toBeGreaterThanOrEqual(230);
      for (const g of after) expect(g, 'gap at 8x (ms)').toBeLessThan(1_000);
      expect(median(after), 'median gap at 8x (ms)').toBeLessThan(400);
    });
    await scanView('ended after a speed change');
  } finally {
    if (srv) expect(await srv.stop(), 'replay exits 0 on interrupt').toBe(0);
  }
});

test('session-replay › Scrub backwards', { tag: ['@FR-72'] }, async ({ page, step, scanView }, info) => {
  // approval-broker: gaps from 100 ms to 120 s, so a point on the session
  // timeline and the same share of its events are far apart.
  const n = readEvents(UNEVEN).length;
  const offs = offsetsOf(UNEVEN);
  const duration = offs[n - 1]!;
  /** Events at or before the recorded time ms (the state the scenario expects there). */
  const atOrBefore = (ms: number): number => offs.filter((o) => o <= ms).length;
  /** The chosen point as the scrubber reports it: a share of its range. */
  const chosen = async (): Promise<number> => scrubber(page).evaluate((el) => Number((el as HTMLInputElement).value) / Number((el as HTMLInputElement).max));
  /** x of a share of the track (the native thumb is about 16 px wide). */
  const track = async (): Promise<(f: number) => { x: number; y: number }> => {
    const b = (await scrubber(page).boundingBox())!;
    return (f) => ({ x: b.x + 8 + f * (b.width - 16), y: b.y + b.height / 2 });
  };
  const expectStateAt = async (label: string, want: number): Promise<void> => {
    // Two frames: the input event's seek has rendered.
    await page.evaluate(() => new Promise<void>((r) => requestAnimationFrame(() => requestAnimationFrame(() => r()))));
    const f = await chosen();
    const ms = f * duration;
    const k = atOrBefore(ms);
    const shown = (await positionText(page).textContent()) ?? '';
    await info.attach(`${label}: chosen point`, {
      body: JSON.stringify({ share: f, recordedMs: Math.round(ms), expected: pos(k, n), shown }),
      contentType: 'application/json',
    });
    expect(Math.abs(f - want), `${label}: the scrubber is near ${want * 100}% of the timeline`).toBeLessThan(0.06);
    // Soft, so the flow continues to the end and every view is captured.
    expect
      .soft(shown, `${label}: at ${(f * 100).toFixed(1)}% of the timeline (${(ms / 1000).toFixed(1)} s of ${(duration / 1000).toFixed(1)} s) the dashboard shows the state after the last event at or before that time`)
      .toBe(pos(k, n));
  };
  let srv: ReplayServer | undefined;
  try {
    await step('GIVEN the golden session approval-broker replaying at 8x', async () => {
      srv = await startReplay(UNEVEN, ['--speed', '8'], PROJECT);
      await openReplay(page, srv.link, n);
      await expect(speedButton(page, 8)).toHaveAttribute('aria-pressed', 'true');
    });

    await step('WHEN it reaches the 2-minute idle gap (event 8) the user pauses, and nothing advances while paused', async () => {
      await expect(positionText(page)).toHaveText(pos(8, n), { timeout: 30_000 });
      await toggle(page).click(); // the next event waits min(120 s / 8, 5 s)
      await expect(stateWord(page)).toHaveText(msg('replay.paused'));
      await page.waitForTimeout(5_500); // longer than the 5 s cap: a running timer would have fired
      await expect(positionText(page)).toHaveText(pos(8, n));
      await expect(controls(page)).toHaveAttribute('data-state', 'paused');
    });

    const to = await track();
    await step('WHEN the user drags the scrubber to 80% of the timeline', async () => {
      const p = to(0.8);
      await page.mouse.move(p.x, p.y);
      await page.mouse.down();
    });
    await step('THEN the dashboard shows the state after the last event at or before the 80% timestamp', async () => {
      await expectStateAt('80%', 0.8);
    });

    await step('WHEN the user scrubs back to 20% of the timeline', async () => {
      const p = to(0.2);
      await page.mouse.move(p.x, p.y, { steps: 10 });
      await page.mouse.up();
    });
    await step('THEN the dashboard shows exactly the state after the last event at or before the 20% timestamp', async () => {
      await expectStateAt('20%', 0.2);
      await expect(controls(page), 'scrubbing keeps the replay paused').toHaveAttribute('data-state', 'paused');
    });
    await scanView('paused after a scrub back');

    await step('WHEN the user plays to the end, THEN the replay ends at the last event', async () => {
      await toggle(page).click();
      await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout: 30_000 });
      await expect(positionText(page)).toHaveText(pos(n, n));
      await expect(stateWord(page)).toHaveText(msg('replay.ended'));
    });
    await scanView('ended after a scrub back');
  } finally {
    if (srv) expect(await srv.stop(), 'replay exits 0 on interrupt').toBe(0);
  }
});

test('session-replay › Golden parity', { tag: ['@FR-72', '@G5'] }, async ({ page, step }, info) => {
  test.skip(info.project.name !== '1280-light', 'the fold does not depend on theme or viewport; runs once, in 1280-light');
  test.setTimeout(20 * 60_000);
  const names = readdirSync(SESSIONS)
    .filter((f) => f.endsWith('.events.jsonl') && existsSync(join(SESSIONS, f.replace('.events.jsonl', '.state.json'))))
    .map((f) => f.replace('.events.jsonl', ''))
    .sort();
  expect(names.length, 'golden sessions in testdata/sessions').toBeGreaterThanOrEqual(17);
  const table: string[] = [];
  for (const name of names) {
    await step(`WHEN ${name} is replayed to the end, THEN the replayed state equals ${name}.state.json`, async () => {
      const file = join(SESSIONS, `${name}.events.jsonl`);
      const lines = readEvents(file);
      const want = JSON.parse(new TextDecoder('utf-8').decode(readFileSync(join(SESSIONS, `${name}.state.json`)))) as unknown;
      const srv = await startReplay(file, ['--speed', '8'], PROJECT);
      try {
        // The browser plays the recording at 8x to its last event.
        await openReplay(page, srv.link, lines.length);
        await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout: 60_000 });
        await expect(positionText(page)).toHaveText(pos(lines.length, lines.length));
        // The same stream, driver, and reducer in Node: the store the page holds is not exposed.
        const events = await loadRecording({ token: srv.token, baseUrl: srv.base });
        expect(events.map((e) => e.id), 'the stream sends every event of the file, in file order').toEqual(lines.map((l) => l.id));
        const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
        const replay = createReplay({ store, events, speed: 8 });
        for (let i = 0; i < events.length; i++) replay.step();
        expect(wire(store.getState()), `${name}: replayed state`).toEqual(want);
        // The server's own projection of the same log (what a live server folds).
        const served = await serverState(srv.base, srv.token);
        delete served.settings;
        expect(served, `${name}: GET /v1/state`).toEqual(want);
        table.push(`${name}: ${lines.length} events, ended, state equal`);
      } finally {
        expect(await srv.stop(), 'replay exits 0 on interrupt').toBe(0);
      }
    });
  }
  await info.attach('golden parity', { body: table.join('\n'), contentType: 'text/plain' });
});

test('session-replay › Approval card in a replay', { tag: ['@FR-72', '@SEC-07'] }, async ({ page, step, scanView }, info) => {
  info.annotations.push({
    type: 'not in e2e',
    description: 'the approval card itself: the inbox is an empty region on this base (add-approval-inbox-ui; task 3.2)',
  });
  const { base, token } = shared();
  const events = readEvents(MAIN);
  const n = events.length;
  const requests = events.filter((e) => e.kind === 'approval.request').map((e) => String(e.payload?.request_id));
  expect(requests.length, 'approval requests in the recording').toBeGreaterThan(0);

  await step('WHEN a replay reaches an approval.request (here: plays past all three)', async () => {
    await openReplay(page, linkFor(base, token, 8), n);
    await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout: 30_000 });
  });

  await step('THEN no Approve or Deny action is offered, and the controls say the replay is read-only', async () => {
    await expect(page.getByRole('button', { name: /approve|deny|allow/i })).toHaveCount(0);
    await expect(page.getByRole('link', { name: /approve|deny|allow/i })).toHaveCount(0);
    await expect(controls(page).getByText(msg('replay.readonly'))).toBeVisible();
  });

  await step('THEN a POST to the decision endpoint returns 409 with a read-only message, and nothing changes', async () => {
    const before = await serverState(base, token);
    for (const id of requests) {
      for (const outcome of ['allow', 'deny']) {
        const r = await fromPage(page, 'POST', `/v1/approvals/${encodeURIComponent(id)}/decision`, token, { outcome });
        expect(r, `POST decision ${outcome} for ${id}`).toEqual({ status: 409, body: { error: 'read-only replay' } });
      }
      const anon = await fromPage(page, 'POST', `/v1/approvals/${encodeURIComponent(id)}/decision`, null, { outcome: 'allow' });
      expect(anon.status, `POST decision for ${id} without the token`).toBe(401);
    }
    // The note and pause routes are read-only too (ADR-058).
    for (const [method, path] of [
      ['POST', '/v1/agents/a1cf72e0/notes'],
      ['DELETE', '/v1/agents/a1cf72e0/notes/n1'],
      ['PUT', '/v1/agents/a1cf72e0/pause'],
      ['DELETE', '/v1/agents/a1cf72e0/pause'],
    ] as const) {
      const r = await fromPage(page, method, path, token, method === 'POST' ? { text: 'hello' } : undefined);
      expect(r, `${method} ${path}`).toEqual({ status: 409, body: { error: 'read-only replay' } });
    }
    expect(await serverState(base, token), 'GET /v1/state after the rejected requests').toEqual(before);
    await expect(controls(page)).toHaveAttribute('data-state', 'ended');
  });
  await scanView('replay ended past the approval requests');
});

test('session-replay › Reduced motion', { tag: ['@FR-43', '@NFR-09'] }, async ({ page, step, scanView }) => {
  const { base, token } = shared();
  const events = readEvents(MAIN);
  const n = events.length;
  const briefAt = events.findIndex((e) => e.kind === 'msg.brief');
  const brief = events[briefAt]!;

  await step('GIVEN reduced motion is preferred, and the replay is paused at the start', async () => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await openReplay(page, linkFor(base, token, 1), n);
    await pauseAtStart(page, n);
  });

  await step('WHEN a brief is replayed', async () => {
    for (let i = 0; i <= briefAt; i++) await stepButton(page).click();
    await expect(positionText(page)).toHaveText(pos(briefAt + 1, n));
  });

  await step('THEN no spark animates and the hand-off is announced as text', async () => {
    const text = `${msg('replay.handoff.brief')}: ${String(brief.payload?.from)} ${msg('replay.to')} ${String(brief.payload?.to)}`;
    await expect(announce(page)).toHaveText(text);
    await expect(announce(page)).toHaveAttribute('aria-live', 'polite');
    await expect(announce(page)).toHaveAttribute('role', 'status');
    const motion = await page.evaluate(() => ({
      running: document.getAnimations().filter((a) => a.playState === 'running').length,
      moving: [...document.querySelectorAll('[data-testid="replay-controls"], [data-testid="replay-controls"] *')]
        .map((el) => getComputedStyle(el))
        .filter((s) => [s.transitionDuration, s.animationDuration].some((d) => d.split(',').some((x) => parseFloat(x) > 0))).length,
    }));
    expect(motion, 'running animations, and replay controls with a non-zero transition or animation').toEqual({ running: 0, moving: 0 });
  });
  await scanView('reduced motion, paused on a brief');
});

test('session-replay › Keyboard scrub', { tag: ['@FR-84', '@NFR-09'] }, async ({ page, step, scanView }) => {
  const { base, token } = shared();
  const n = readEvents(MAIN).length;
  const offs = offsetsOf(MAIN);
  const expectAt = async (k: number): Promise<void> => {
    await expect(positionText(page)).toHaveText(pos(k, n));
    await expect(scrubber(page)).toHaveValue(String(k === 0 ? 0 : offs[k - 1]!)); // the track is recorded time
    await expect(scrubber(page)).toHaveAttribute('aria-valuetext', pos(k, n));
    await expect(timeText(page)).toHaveText(`${clock(k === 0 ? 0 : offs[k - 1]!)} / ${clock(offs[n - 1]!)}`);
  };

  await step('GIVEN a replay at 8x that has played to its end', async () => {
    await openReplay(page, linkFor(base, token, 8), n);
    await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout: 30_000 });
    await expectAt(n);
  });

  await step('WHEN a keyboard user focuses the scrubber (Tab from the top of the page), with a visible focus ring', async () => {
    for (let i = 0; i < 40 && !(await scrubber(page).evaluate((el) => el === document.activeElement)); i++) await page.keyboard.press('Tab');
    await expect(scrubber(page)).toBeFocused();
    const ring = await scrubber(page).evaluate((el) => {
      const s = getComputedStyle(el);
      return { focusVisible: el.matches(':focus-visible'), style: s.outlineStyle, width: parseFloat(s.outlineWidth) };
    });
    expect(ring.focusVisible, ':focus-visible after Tab').toBe(true);
    expect(ring.style, 'focus outline style').not.toBe('none');
    expect(ring.width, 'focus outline width (px)').toBeGreaterThan(0);
  });

  await step('THEN each arrow key moves the timeline by one event, and the position and time shown match it', async () => {
    const keys: Array<[string, number]> = [
      ['ArrowLeft', n - 1],
      ['ArrowLeft', n - 2],
      ['ArrowDown', n - 3],
      ['ArrowRight', n - 2],
      ['ArrowUp', n - 1],
      ['Home', 0],
      ['ArrowRight', 1],
      ['ArrowRight', 2],
      ['End', n],
    ];
    for (const [key, k] of keys) {
      await page.keyboard.press(key);
      await expectAt(k);
    }
    await expect(stateWord(page)).toHaveText(msg('replay.ended'));
  });
  await scanView('keyboard scrub');
});

test('session-replay › Playback state is not colour only', { tag: ['@FR-85'] }, async ({ page, step, scanView }) => {
  const { base, token } = shared();
  const n = readEvents(MAIN).length;
  const icon = (): Promise<string> => stateBox(page).locator('svg.sw-icon').evaluate((el) => el.innerHTML);
  const expectWordAndIcon = async (word: string): Promise<void> => {
    await expect(stateWord(page)).toHaveText(word);
    await expect(stateWord(page)).toBeVisible();
    await expect(stateBox(page).locator('svg.sw-icon')).toBeVisible();
    await expect(stateBox(page)).toHaveAttribute('role', 'status');
  };
  let playing = '';
  let paused = '';

  await step('GIVEN a replay playing at 1x, shown as the word Playing with an icon', async () => {
    await openReplay(page, linkFor(base, token, 1), n);
    await expectWordAndIcon(msg('replay.playing'));
    playing = await icon();
  });

  await step('WHEN replay is paused', async () => {
    await toggle(page).click();
    await expect(controls(page)).toHaveAttribute('data-state', 'paused');
  });

  await step('THEN the controls show the word Paused with an icon', async () => {
    await expectWordAndIcon(msg('replay.paused'));
    paused = await icon();
    expect(paused, 'the Paused icon differs from the Playing icon').not.toBe(playing);
  });
  await scanView('paused');

  await step('AND at the end the word Ended with a third icon', async () => {
    await scrubber(page).focus();
    await page.keyboard.press('End');
    await expectWordAndIcon(msg('replay.ended'));
    const ended = await icon();
    expect(new Set([playing, paused, ended]).size, 'three different icons').toBe(3);
  });
  await scanView('ended');
});

test('session-replay › Markup in a recorded brief', { tag: ['@SEC-09'] }, async ({ page, step, scanView }, info) => {
  info.annotations.push({
    type: 'not in e2e',
    description: "the brief's text in the message stream: an empty region on this base (add-message-stream); shown here: the agent-originated names the hand-off announcement renders",
  });
  const file = join(RECORDINGS, 'markup-brief.events.jsonl');
  const events = readEvents(file);
  const n = events.length;
  const dialogs: string[] = [];
  const words: Record<string, string> = { 'msg.brief': 'replay.handoff.brief', 'msg.report': 'replay.handoff.report' };
  let scripts = 0;
  let srv: ReplayServer | undefined;
  const nothingRan = async (): Promise<void> => {
    const seen = await page.evaluate(() => ({
      alerts: (window as unknown as { __alerts: string[] }).__alerts,
      scripts: document.scripts.length,
      planted: document.querySelectorAll('img[src="x"], [onerror], [onload], #app script, #app b').length,
    }));
    expect(seen, 'no alert, no new script, no element parsed from recorded markup').toEqual({ alerts: [], scripts, planted: 0 });
    expect(dialogs, 'dialogs opened').toEqual([]);
  };
  try {
    await step('GIVEN a recording whose briefs and report carry markup, replayed with reduced motion so hand-offs are announced', async () => {
      page.on('dialog', (d) => {
        dialogs.push(d.message());
        void d.dismiss();
      });
      await page.addInitScript(() => {
        const w = window as unknown as { __alerts: string[] };
        w.__alerts = [];
        window.alert = (m?: unknown) => void w.__alerts.push(String(m));
      });
      await page.emulateMedia({ reducedMotion: 'reduce' });
      srv = await startReplay(file, ['--speed', '1'], PROJECT);
      await openReplay(page, srv.link, n);
      await pauseAtStart(page, n);
      scripts = await page.evaluate(() => document.scripts.length);
    });

    for (let i = 0; i < n; i++) {
      const e = events[i]!;
      const key = words[e.kind];
      if (key === undefined) continue;
      await step(`WHEN the recorded ${e.kind} (event ${i + 1}) is replayed`, async () => {
        while ((await positionText(page).textContent()) !== pos(i + 1, n)) await stepButton(page).click();
        await expect(positionText(page)).toHaveText(pos(i + 1, n));
      });
      await step('THEN the replayed text is literal, no element is made from it, and no script runs', async () => {
        const literal = `${msg(key)}: ${String(e.payload?.from)} ${msg('replay.to')} ${String(e.payload?.to)}`;
        await expect(announce(page)).toHaveText(literal);
        expect(await announce(page).evaluate((el) => el.children.length), 'elements inside the announcement').toBe(0);
        await nothingRan();
      });
    }

    await step('WHEN the replay plays to the end, THEN still no script has run', async () => {
      await toggle(page).click();
      await expect(controls(page)).toHaveAttribute('data-state', 'ended', { timeout: 30_000 });
      await nothingRan();
    });
    await scanView('markup replayed');
  } finally {
    if (srv) expect(await srv.stop(), 'replay exits 0 on interrupt').toBe(0);
  }
});
