// Shared e2e fixtures.
//
// - Every request that would leave the machine is blocked with
//   context.route, logged to SW_E2E_BLOCKED_LOG, and fails the test (NFR-10).
// - step(): a test.step that attaches a full-page screenshot when it ends;
//   with recording mode "failure" (CI, ./recording.ts) only when it threw.
//   A full-page capture makes Chromium report a 1 px viewport for a moment, so
//   a view that follows the window width (the agent detail sheet, ADR-080)
//   flips mode under it; a spec of such a view sets `stepFullPage: false`.
// - scanView(): an axe scan of the current view; serious or critical
//   findings fail the test (FR-84, NFR-09). Every finding is logged.
import AxeBuilder from '@axe-core/playwright';
import { test as base, expect, type Page } from '@playwright/test';
import { appendFileSync } from 'node:fs';
import { recordingMode } from './recording';

const LOOPBACK_HOSTS = new Set(['127.0.0.1', 'localhost', '[::1]']);

/** True when the URL cannot leave the machine. */
export function isLoopback(url: string): boolean {
  let u: URL;
  try {
    u = new URL(url);
  } catch {
    return false;
  }
  if (u.protocol === 'data:' || u.protocol === 'blob:' || u.protocol === 'about:') return true;
  return LOOPBACK_HOSTS.has(u.hostname);
}

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; run through the e2e config so global setup starts the server`);
  return v;
}

export type AxeSummary = { id: string; impact: string | null | undefined; help: string; nodes: string[] };
export type Step = <T>(title: string, body: () => Promise<T>) => Promise<T>;

type Fixtures = {
  blocked: string[];
  requests: string[];
  step: Step;
  scanView: (label: string) => Promise<AxeSummary[]>;
  requestGuard: void;
};

type Options = {
  /** Whether the step screenshots are full-page (default) or the viewport only. */
  stepFullPage: boolean;
};

/**
 * Waits for fonts and for every running transition or animation that ends to
 * finish. An animation with infinite iterations never ends, so it is not
 * waited for: a running card's twinkle, ring, and band (crew-card-liveliness,
 * FR-30) run for as long as the agent runs.
 */
export async function settle(page: Page): Promise<void> {
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  // Wait for a quiet spell, not one quiet frame: a part that mounts a frame later (an approval card
  // fading in after a replay jump) starts its animation after a single check has already passed.
  await page.evaluate(() => {
    (window as unknown as { __swQuietSince?: number }).__swQuietSince = undefined;
  });
  await page.waitForFunction(
    () => {
      const w = window as unknown as { __swQuietSince?: number };
      const now = performance.now();
      const ends = (a: Animation): boolean => {
        const end = a.effect?.getComputedTiming().endTime;
        return typeof end === 'number' && Number.isFinite(end);
      };
      if (document.getAnimations().some((a) => a.playState === 'running' && ends(a))) {
        w.__swQuietSince = undefined;
        return false;
      }
      w.__swQuietSince ??= now;
      return now - w.__swQuietSince >= 250;
    },
    undefined,
    { polling: 'raf' },
  );
}

export const test = base.extend<Fixtures & Options>({
  stepFullPage: [true, { option: true }],

  baseURL: async ({}, use) => {
    await use(env('SW_E2E_BASE_URL'));
  },

  blocked: async ({}, use) => {
    await use([]);
  },

  requests: async ({}, use) => {
    await use([]);
  },

  context: async ({ context, blocked }, use, testInfo) => {
    const log = env('SW_E2E_BLOCKED_LOG');
    await context.route('**/*', async (route) => {
      const req = route.request();
      if (isLoopback(req.url())) return route.continue();
      blocked.push(req.url());
      appendFileSync(
        log,
        JSON.stringify({ project: testInfo.project.name, test: testInfo.title, method: req.method(), url: req.url() }) + '\n',
      );
      return route.abort('blockedbyclient');
    });
    await use(context);
  },

  requestGuard: [
    async ({ page, blocked, requests }, use, testInfo) => {
      page.on('request', (r) => requests.push(r.url()));
      await use();
      await testInfo.attach('requests.txt', { body: requests.join('\n') || '(none)', contentType: 'text/plain' });
      if (blocked.length) await testInfo.attach('blocked-requests.txt', { body: blocked.join('\n'), contentType: 'text/plain' });
      expect(blocked, 'requests to a non-loopback origin (NFR-10)').toEqual([]);
    },
    { auto: true },
  ],

  step: async ({ page, stepFullPage }, use, testInfo) => {
    // full: a screenshot after every step (local runs); failure: only after a
    // step whose body threw (CI). Steps are numbered either way.
    const everyStep = recordingMode() === 'full';
    const shoot = async (index: number, title: string): Promise<void> => {
      const slug = title.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 60);
      const file = testInfo.outputPath(`step-${String(index).padStart(2, '0')}-${slug}.png`);
      try {
        await page.screenshot({ path: file, fullPage: stepFullPage });
        await testInfo.attach(`step ${index}: ${title}`, { path: file, contentType: 'image/png' });
      } catch {
        // page closed after a failure; the end-of-test screenshot still exists
      }
    };
    let n = 0;
    const step: Step = (title, body) =>
      base.step(title, async () => {
        let threw = false;
        try {
          return await body();
        } catch (err) {
          threw = true;
          throw err;
        } finally {
          n += 1;
          if (everyStep || threw) await shoot(n, title);
        }
      });
    await use(step);
  },

  scanView: async ({ page }, use, testInfo) => {
    const log = env('SW_E2E_AXE_LOG');
    await use(async (label) => {
      await settle(page);
      const results = await new AxeBuilder({ page }).analyze();
      const all: AxeSummary[] = results.violations.map((v) => ({
        id: v.id,
        impact: v.impact,
        help: v.help,
        nodes: v.nodes.map((n) => n.target.join(' ')),
      }));
      const theme = await page.evaluate(() => ({
        dataTheme: document.documentElement.getAttribute('data-theme'),
        prefersDark: matchMedia('(prefers-color-scheme: dark)').matches,
      }));
      appendFileSync(
        log,
        JSON.stringify({
          project: testInfo.project.name,
          test: testInfo.title,
          view: label,
          theme,
          passes: results.passes.length,
          incomplete: results.incomplete.map((v) => v.id),
          violations: all,
        }) + '\n',
      );
      await testInfo.attach(`axe: ${label}`, { body: JSON.stringify({ theme, violations: all, incomplete: results.incomplete }, null, 2), contentType: 'application/json' });
      const bad = all.filter((v) => v.impact === 'serious' || v.impact === 'critical');
      expect(bad, `axe serious/critical findings in view "${label}" (FR-84, NFR-09)`).toEqual([]);
      return all;
    });
  },
});

export { expect };
