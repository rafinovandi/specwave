// Stage 4 browser check for OpenSpec change add-message-stream (message-stream).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.add-message-stream.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it), then
// `dist/<name> serve --port <free port>` from a scratch project dir under
// SW_E2E_OUT, and stops it afterwards. The HTML report goes to
// <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: the tests share that server, and the page follows the server's
// current session, which each test switches to its own. 400 runs too: the
// list has a narrow-screen rule (stream.css, 560 px). The two *-reduce
// projects run every test with prefers-reduced-motion: reduce, because the
// change animates (FR-43, NFR-09).
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-message-stream');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // as in the shell config: below the 860 px and 560 px breakpoints
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-message-stream.spec.ts',
  globalSetup: './add-message-stream.setup.ts',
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
  },
  projects: [
    { name: '1280-light', use: { ...chromium, viewport: desktop, colorScheme: 'light' } },
    { name: '1280-dark', use: { ...chromium, viewport: desktop, colorScheme: 'dark' } },
    { name: '400-light', use: { ...chromium, viewport: narrow, colorScheme: 'light' } },
    { name: '400-dark', use: { ...chromium, viewport: narrow, colorScheme: 'dark' } },
    { name: '1280-light-reduce', use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' } },
    { name: '1280-dark-reduce', use: { ...chromium, viewport: desktop, colorScheme: 'dark', reducedMotion: 'reduce' } },
  ],
});
