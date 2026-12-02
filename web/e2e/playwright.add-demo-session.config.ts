// Stage 4 browser check for OpenSpec change add-demo-session (demo-session).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.add-demo-session.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it), then
// `dist/<name> demo --open=false` (port 0) from a scratch project dir under
// SW_E2E_OUT on a clean machine (support/demo.ts), and stops it afterwards;
// "Demo on a clean machine" starts its own. The HTML report goes to
// <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: "Scrub in the demo" plays the demo at 1x (about two minutes of
// recorded time), and a second test competing for the CPU would only stretch
// it. 1280 only: the demo adds no layout of its own (400 skipped: no layout
// change). No reduced-motion project: the change adds no motion. Both
// languages run inside the tests that show demo text (the language switch).
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-demo-session');
const desktop = { width: 1280, height: 800 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-demo-session.spec.ts',
  globalSetup: './add-demo-session.setup.ts',
  outputDir: join(out, 'test-results'),
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  workers: 1,
  timeout: 180_000,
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
