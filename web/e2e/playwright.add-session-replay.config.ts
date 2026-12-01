// Stage 4 browser check for OpenSpec change add-session-replay (session-replay).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.add-session-replay.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it), then
// `dist/<name> replay <golden session> --port 0 --open=false` from a scratch
// project dir under SW_E2E_OUT, and stops it afterwards; tests start their own
// replay servers for other recordings and speeds. The HTML report goes to
// <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: the playback timing checks measure wall-clock gaps, so tests do
// not compete for the CPU. 400 runs too: the controls add a layout region with
// rules at 960 px and 560 px. The reduced-motion project runs every test with
// prefers-reduced-motion: reduce (FR-43).
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-session-replay');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-session-replay.spec.ts',
  globalSetup: './add-session-replay.setup.ts',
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
    { name: '1280-light-reduced-motion', use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' } },
  ],
});
