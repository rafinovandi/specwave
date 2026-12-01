// Stage 4 browser check for OpenSpec change add-approval-inbox-ui (approval-inbox).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.add-approval-inbox-ui.config.ts
//
// Global setup runs `make build`, then `dist/<name> serve --port <free port>`
// from a scratch project dir under SW_E2E_OUT, and stops it afterwards.
// The HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: the tests share that server, the page follows the server's
// current session (each test switches to its own), and the approval broker
// holds a request only while a dashboard is connected. 400 runs too: the
// inbox adds cards, a deny form and a decided list to the first region. The
// reduced-motion project reruns every scenario with prefers-reduced-motion,
// because a new card animates in.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-approval-inbox-ui');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // as in the shell config: below the 860 px and 560 px breakpoints
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-approval-inbox-ui.spec.ts',
  globalSetup: './add-approval-inbox-ui.setup.ts',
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
    { name: '1280-light-reduced-motion', use: { ...chromium, viewport: desktop, colorScheme: 'light', contextOptions: { reducedMotion: 'reduce' } } },
  ],
});
