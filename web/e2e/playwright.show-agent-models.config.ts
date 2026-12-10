// Stage 4 browser check for OpenSpec change show-agent-models (crew-canvas,
// demo-session; FR-30, FR-35, FR-73, FR-82, SEC-09).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.show-agent-models.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it), then starts
// `specwave demo` and three `specwave replay` servers on a clean machine from a
// scratch project under SW_E2E_OUT, on free loopback ports, never 4777
// (show-agent-models.setup.ts). The HTML report goes to <SW_E2E_OUT>/report
// (never opened automatically).
//
// 1280 only, light and dark: the card's model line already existed and only
// its words change (400 skipped: no layout change). No reduced-motion project:
// the change adds no transition or animation (reduced motion: no animation
// added). Both languages run inside "Label in both languages", which switches
// the dashboard's language with the header switcher.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';
import { recording } from './support/recording';

const out = outRoot('show-agent-models');
const desktop = { width: 1280, height: 800 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'show-agent-models.spec.ts',
  globalSetup: './show-agent-models.setup.ts',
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
  projects: [
    { name: '1280-light', use: { ...chromium, viewport: desktop, colorScheme: 'light' } },
    { name: '1280-dark', use: { ...chromium, viewport: desktop, colorScheme: 'dark' } },
  ],
});
