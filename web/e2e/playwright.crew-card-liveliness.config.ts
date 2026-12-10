// Stage 4 browser check for OpenSpec change crew-card-liveliness (crew-canvas;
// FR-30, FR-32, FR-34, FR-35, FR-82, FR-84, FR-85, NFR-09, SEC-09; ADR-077).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.crew-card-liveliness.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it), then starts
// `specwave demo` and twelve `specwave replay` servers on a clean machine from
// a scratch project under SW_E2E_OUT, on free loopback ports, never 4777
// (crew-card-liveliness.setup.ts). The "Redacted export" test runs the real
// `export` command in a scratch project and opens the page from file://. The
// HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
//
// Projects as tasks.md 7.1 names them: 1280 light and dark, and 400 (light):
// a run group becomes a stack of the head card and its run sub-cards, which
// the narrow canvas lays out at full width. Running cards
// animate, so the 1280-light-reduced-motion project runs the @motion tests with
// the context preferring reduced motion from the first paint; both @motion
// tests also set the preference themselves. Times are shown in the viewer's
// time zone, so the zone is fixed to UTC.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';
import { recording } from './support/recording';

const out = outRoot('crew-card-liveliness');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // below the 860 px and 560 px breakpoints, as in the shell config
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'crew-card-liveliness.spec.ts',
  globalSetup: './crew-card-liveliness.setup.ts',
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
    { name: '400', use: { ...chromium, viewport: narrow, colorScheme: 'light' } },
    {
      name: '1280-light-reduced-motion',
      grep: /@motion/,
      use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' },
    },
  ],
});
