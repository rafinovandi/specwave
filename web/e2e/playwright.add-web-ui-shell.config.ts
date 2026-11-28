// Stage 4 browser check for OpenSpec change add-web-ui-shell (dashboard-shell).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.add-web-ui-shell.config.ts
//
// Global setup runs `make build`, then `dist/<name> serve --port <free port>`
// from a scratch project dir under SW_E2E_OUT, and stops it afterwards.
// The HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-web-ui-shell');
const desktop = { width: 1280, height: 800 };
// 400 px wide: below the 860 px and 560 px breakpoints, single-column layout.
const narrow = { width: 400, height: 860 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-web-ui-shell.spec.ts',
  globalSetup: './add-web-ui-shell.setup.ts',
  outputDir: join(out, 'test-results'),
  fullyParallel: true,
  forbidOnly: true,
  retries: 0,
  workers: 4,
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
    { name: '1280-light-reduced-motion', use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' } },
  ],
});
