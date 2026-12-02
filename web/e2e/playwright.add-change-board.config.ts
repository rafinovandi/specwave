// Stage 4 browser check for OpenSpec change add-change-board (change-board).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.add-change-board.config.ts
//
// Global setup runs `make build` (unless SW_E2E_SKIP_BUILD=1) and starts the
// shared `serve` that the fixtures expect; the spec serves its own sessions
// with the real binary (`serve` over a scratch store, `serve` with the
// OpenSpec poller running a fake `openspec`, or `replay`), each from its own
// scratch project under SW_E2E_OUT on a free port, never 4777. The HTML
// report goes to <SW_E2E_OUT>/report (never opened automatically).
//
// 400 runs too: the board is a new grid (four lanes, two below 1100 px, one
// below 560 px) and the header gains the view toggle. The -id projects prefer
// id-ID, so the dashboard starts in Bahasa Indonesia and every expected string
// comes from id.json. The reduced-motion project runs the @motion test with
// the preference set from the first paint (the other projects set it during
// the test).
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-change-board');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // below the 1100 px and 560 px board breakpoints
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-change-board.spec.ts',
  globalSetup: './add-change-board.setup.ts',
  outputDir: join(out, 'test-results'),
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  workers: 1,
  timeout: 90_000,
  reporter: [
    ['list'],
    ['html', { outputFolder: join(out, 'report'), open: 'never' }],
    ['json', { outputFile: join(out, 'results.json') }],
  ],
  use: {
    screenshot: { mode: 'on', fullPage: true },
    video: 'retain-on-failure',
    trace: 'retain-on-failure',
    locale: 'en-US',
    timezoneId: 'UTC',
  },
  projects: [
    { name: '1280-light', use: { ...chromium, viewport: desktop, colorScheme: 'light' } },
    { name: '1280-dark', use: { ...chromium, viewport: desktop, colorScheme: 'dark' } },
    { name: '400-light', use: { ...chromium, viewport: narrow, colorScheme: 'light' } },
    { name: '400-dark', use: { ...chromium, viewport: narrow, colorScheme: 'dark' } },
    { name: '1280-light-id', use: { ...chromium, viewport: desktop, colorScheme: 'light', locale: 'id-ID' } },
    { name: '400-dark-id', use: { ...chromium, viewport: narrow, colorScheme: 'dark', locale: 'id-ID' } },
    {
      name: '1280-light-reduced-motion',
      grep: /@motion/,
      use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' },
    },
  ],
});
