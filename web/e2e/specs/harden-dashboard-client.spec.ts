// Browser check for OpenSpec change harden-dashboard-client. One test per
// scenario the browser can show, titled "<capability> › <scenario>" as in
// openspec/changes/harden-dashboard-client/specs/*/spec.md; each WHEN/THEN is
// a step with a full-page screenshot, and the loaded view has an axe scan.
//
// - "dashboard-shell › Dashboard cannot be framed": a page on a second
//   loopback origin frames the dashboard; Chromium refuses the frame. The
//   server side (the header on every path) is asserted by the Go tests
//   TestCSPForbidsFraming (internal/web) and TestDashboardRoute (internal/api);
//   here `/` and an unknown path are read once more over HTTP.
//   The embedding page is the test's own, not a Specwave view, so it has no
//   axe scan; the dashboard views of the other two tests do.
// - "dashboard-live-state › Replay fetch sends no credentials": `specwave
//   replay` on a free port, a cookie set for its origin, the recording
//   request seen with Authorization and no Cookie; a same-origin fetch with
//   the default credentials is the control that the cookie would be sent.
//   The axe scan waits for the recording to end under reduced motion: the
//   approval card fades in while the replay runs, and a scan that lands in
//   that fade measures a partly transparent card (colour-contrast, flaky).
// - "dashboard-live-state › Rejected token dropped": the snapshot (a golden
//   session with a pending approval) is served through page.route and the
//   stream answers 401; once the indicator shows Offline, Approve makes no
//   request to the decision route. The in-memory token itself is not
//   observable from the page; web/src/state/live.test.ts asserts it.
//
// 400 px skipped: no layout change. Never port 4777.
import { mkdirSync, mkdtempSync, readFileSync } from 'node:fs';
import { createServer, type Server } from 'node:http';
import { join } from 'node:path';
import { expect, settle, test } from '../support/fixtures';
import { SESSIONS, startReplay } from '../support/replay';
import { outRoot, repoRoot } from '../support/server';

const CSP = "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'";
const OUT = outRoot('harden-dashboard-client');

const en = JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Record<string, string>;
const msg = (k: string): string => {
  const v = en[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};

/** A token made at run time; no secret-shaped literal in the source. */
const runtimeToken = (): string => `t${Math.random().toString(36).slice(2)}${Date.now().toString(36)}`;

function listen(server: Server): Promise<number> {
  return new Promise((ok, fail) => {
    server.once('error', fail);
    server.listen(0, '127.0.0.1', () => {
      const a = server.address();
      if (typeof a === 'object' && a !== null) ok(a.port);
      else fail(new Error('no port'));
    });
  });
}

test.describe('harden-dashboard-client', () => {
  test('dashboard-shell › Dashboard cannot be framed', async ({ page, request, baseURL, step }) => {
    const refusals: string[] = [];
    page.on('console', (m) => {
      if (/frame-ancestors|Refused to frame/i.test(m.text())) refusals.push(m.text());
    });
    // A page on another origin (a second loopback port) that embeds the dashboard.
    const other = createServer((_req, res) => {
      res.setHeader('Content-Type', 'text/html; charset=utf-8');
      res.end(`<!doctype html><title>other origin</title><p>embedding page</p><iframe id="f" title="dashboard" width="900" height="500" src="${baseURL}/"></iframe>`);
    });
    const port = await listen(other);
    try {
      await step('WHEN a page on another origin embeds the dashboard address in a frame', async () => {
        await page.goto(`http://127.0.0.1:${port}/`);
        await expect(page.locator('#f')).toBeVisible();
        await expect.poll(() => refusals.length, { message: 'the browser reports the refused frame' }).toBeGreaterThan(0);
      });
      await step('THEN the browser refuses to show the dashboard inside the frame', async () => {
        expect(refusals.join('\n')).toContain("frame-ancestors 'none'");
        const child = page.frames().find((f) => f !== page.mainFrame());
        expect(child, 'the frame exists').toBeDefined();
        expect(child!.url(), 'the frame did not load the dashboard').not.toBe(`${baseURL}/`);
        await expect(page.frameLocator('#f').locator('[data-testid="connection-indicator"]')).toHaveCount(0);
      });
    } finally {
      await new Promise<void>((r) => other.close(() => r()));
    }
    await step('AND the answer for a path the server does not know carries the same CSP header', async () => {
      for (const path of ['/', '/no-such-path']) {
        const res = await request.get(`${baseURL}${path}`);
        expect(res.headers()['content-security-policy'], `CSP on ${path}`).toBe(CSP);
        expect(res.headers()['x-frame-options'], `no second framing header on ${path}`).toBeUndefined();
      }
    });
  });

  test('dashboard-live-state › Replay fetch sends no credentials', async ({ page, context, step, scanView }, info) => {
    mkdirSync(OUT, { recursive: true });
    const project = mkdtempSync(join(OUT, `replay-${info.project.name}-`));
    const srv = await startReplay(join(SESSIONS, 'two-subagents-approval.events.jsonl'), ['--speed', '8'], project);
    try {
      await context.addCookies([{ name: 'probe', value: 'cookie-must-not-travel', url: srv.base }]);
      await page.emulateMedia({ reducedMotion: 'reduce' });
      const recording = page.waitForRequest((r) => new URL(r.url()).pathname === '/v1/stream');
      await step('WHEN the dashboard opens with #replay=<speed> and the browser holds a cookie for the server origin', async () => {
        await page.goto(`${srv.base}/#token=${srv.token}&replay=8`);
        await expect(page.getByTestId('connection-indicator')).toHaveAttribute('data-state', 'connected');
        // The view changes until the recording ends; scan the final, still view.
        await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended', { timeout: 30_000 });
        await expect(page.getByTestId('approval-card')).toHaveCount(1);
        await settle(page);
        await scanView('replay dashboard');
      });
      await step('THEN the recording request carries Authorization: Bearer and no Cookie header', async () => {
        const req = await recording;
        const h = await req.allHeaders();
        expect(h['authorization']).toBe(`Bearer ${srv.token}`);
        expect(h['cookie'], 'no Cookie header on the recording request').toBeUndefined();
        expect(req.url()).not.toContain('token=');
        // Control: the cookie is there, and a default fetch from this page would send it.
        const control = page.waitForRequest((r) => new URL(r.url()).pathname === '/healthz');
        await page.evaluate(() => fetch('/healthz').then((r) => r.status));
        expect((await (await control).allHeaders())['cookie']).toContain('probe=');
      });
    } finally {
      await srv.stop();
    }
  });

  test('dashboard-live-state › Rejected token dropped', async ({ page, baseURL, step, scanView }) => {
    const golden = JSON.parse(readFileSync(join(SESSIONS, 'two-subagents-approval.state.json'), 'utf8')) as unknown;
    const decisions: string[] = [];
    await page.route(/\/v1\/state(\?|$)/, (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(golden) }));
    await page.route(/\/v1\/stream(\?|$)/, (route) => route.fulfill({ status: 401, contentType: 'application/json', body: '{"error":"unauthorized"}' }));
    await page.route(/\/v1\/approvals\//, (route) => {
      decisions.push(route.request().url());
      return route.fulfill({ status: 401, contentType: 'application/json', body: '{"error":"unauthorized"}' });
    });
    const seen: string[] = [];
    page.on('request', (r) => seen.push(`${r.method()} ${new URL(r.url()).pathname}`));

    await step('WHEN the server answers 401 to the live stream and the indicator shows Offline', async () => {
      await page.goto(`${baseURL}/#token=${runtimeToken()}`);
      await expect(page.getByTestId('connection-indicator')).toHaveAttribute('data-state', 'offline');
      await expect(page.getByText(msg('conn.hint.unauthorized'))).toBeVisible();
      await expect(page.getByTestId('approval-card')).toHaveCount(1);
      await scanView('offline after a rejected token');
    });
    await step('THEN Approve makes no request to the decision route and reports the session is not accepted', async () => {
      await page.waitForTimeout(700); // a click right after a card appears is ignored (settle window)
      await page.getByRole('button', { name: new RegExp(`^${msg('inbox.approve')}:`) }).click();
      await expect(page.getByText(msg('inbox.error.unauthorized')).first()).toBeVisible();
      expect(decisions, 'no request to /v1/approvals').toEqual([]);
      expect(seen.filter((s) => s.includes('/v1/approvals/'))).toEqual([]);
    });
  });
});
