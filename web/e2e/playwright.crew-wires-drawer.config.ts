// Browser smoke check for OpenSpec changes crew-command-wires (command-panel,
// message-stream; FR-43, FR-45) and agent-detail-drawer (crew-canvas,
// dashboard-shell; FR-35, FR-80, FR-84; ADR-080), the combined final gate of
// 2026-12-10 (user decision: e2e run once, at the end).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.crew-wires-drawer.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it), then
// `dist/<name> serve --port 0` from a scratch project under SW_E2E_OUT with a
// clean environment, and stops it afterwards (crew-wires-drawer.setup.ts). The
// HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: the tests share that server, and the page follows the server's
// current session, which each test switches to its own. A smoke check, so one
// project: 1280 light. Times are shown in the viewer's time zone, so the zone
// is fixed to UTC.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';
import { recording } from './support/recording';

const out = outRoot('crew-wires-drawer');
const desktop = { width: 1280, height: 800 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'crew-wires-drawer.spec.ts',
  globalSetup: './crew-wires-drawer.setup.ts',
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
    ...recording(),
    locale: 'en-US',
    timezoneId: 'UTC',
  },
  projects: [{ name: '1280-light', use: { ...chromium, viewport: desktop, colorScheme: 'light' } }],
});
