// Stage 4 browser check for OpenSpec change add-html-export (session-export).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.add-html-export.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it) and writes
// the secret fixture session; each test runs the real `<name> export` in its
// own scratch project and opens the written page from file:// with the
// browser offline and every non-file: request aborted (NFR-10). No server,
// no port. The HTML report goes to <SW_E2E_OUT>/report (never opened).
//
// Light and dark, English and Bahasa Indonesia (the export banner is new
// text). 400 runs too: the export banner is a new region above the
// dashboard. No reduced-motion project: the change adds no animation.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-html-export');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-html-export.spec.ts',
  globalSetup: './add-html-export.setup.ts',
  outputDir: join(out, 'test-results'),
  fullyParallel: true,
  forbidOnly: true,
  retries: 0,
  workers: 2,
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
    { name: '1280-light-id', use: { ...chromium, viewport: desktop, colorScheme: 'light', locale: 'id-ID' } },
    { name: '1280-dark-id', use: { ...chromium, viewport: desktop, colorScheme: 'dark', locale: 'id-ID' } },
    { name: '400-light', use: { ...chromium, viewport: narrow, colorScheme: 'light' } },
    { name: '400-dark-id', use: { ...chromium, viewport: narrow, colorScheme: 'dark', locale: 'id-ID' } },
  ],
});
