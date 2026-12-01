// Stage 4 browser check for OpenSpec change add-ui-live-state (dashboard-live-state).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.add-ui-live-state.config.ts
//
// Global setup runs `make build`, then `dist/<name> serve --port <free port>`
// from a scratch project dir under SW_E2E_OUT, and stops it afterwards.
// The HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: the tests share that server, and the page follows the server's
// current session, which each test switches to its own. 400 runs too: the
// indicator adds to the header and connection.css has a narrow-screen rule.
// No reduced-motion project: the indicator does not animate.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-ui-live-state');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // as in the shell config: below the 860 px and 560 px breakpoints
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-ui-live-state.spec.ts',
  globalSetup: './add-ui-live-state.setup.ts',
  outputDir: join(out, 'test-results'),
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  workers: 1,
  timeout: 60_000,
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
  },
  projects: [
    { name: '1280-light', use: { ...chromium, viewport: desktop, colorScheme: 'light' } },
    { name: '1280-dark', use: { ...chromium, viewport: desktop, colorScheme: 'dark' } },
    { name: '400-light', use: { ...chromium, viewport: narrow, colorScheme: 'light' } },
    { name: '400-dark', use: { ...chromium, viewport: narrow, colorScheme: 'dark' } },
  ],
});
