// Stage 4 browser check for OpenSpec change add-ui-i18n (dashboard-i18n).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.add-ui-i18n.config.ts
//
// Global setup runs `make build`, then `dist/<name> serve --port <free port>`
// from a scratch project dir under SW_E2E_OUT, and stops it afterwards.
// The HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: the tests share that server, the live-session test posts
// events, and the page follows the server's current session. 400 runs too:
// the switcher adds to the header and i18n.css wraps it at narrow widths. No
// reduced-motion project: the change adds no animation.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-ui-i18n');
const desktop = { width: 1280, height: 800 };
// 400 px wide: below the 860 px and 560 px breakpoints, single-column layout.
const narrow = { width: 400, height: 860 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-ui-i18n.spec.ts',
  globalSetup: './add-ui-i18n.setup.ts',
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
