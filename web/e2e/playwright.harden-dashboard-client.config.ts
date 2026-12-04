// Stage 4 browser check for OpenSpec change harden-dashboard-client (dashboard-shell, dashboard-live-state).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.harden-dashboard-client.config.ts
//
// Global setup runs `make build`, then `dist/<name> serve --port <free port>`
// from a scratch project dir under SW_E2E_OUT, and stops it afterwards.
// The HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('harden-dashboard-client');
const desktop = { width: 1280, height: 800 };
// 400 px is skipped: this change moves no layout (tasks 5.1).
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'harden-dashboard-client.spec.ts',
  globalSetup: './harden-dashboard-client.setup.ts',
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
  ],
});
