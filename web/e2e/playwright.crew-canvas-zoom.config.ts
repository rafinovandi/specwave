// Stage 4 browser check for OpenSpec change crew-canvas-zoom (crew-canvas,
// FR-39, ADR-078).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.crew-canvas-zoom.config.ts
//
// Global setup runs `make build` (unless SW_E2E_SKIP_BUILD=1) and starts the
// shared `serve` that the fixtures expect; the spec itself serves recorded
// sessions (support/crew-sessions.ts) with the real binary, each from its own
// scratch project under SW_E2E_OUT on a free port, never 4777, and runs the
// real `export` command for the exported-page scenario. The HTML report goes to
// <SW_E2E_OUT>/report (never opened automatically).
//
// 400 runs too: the change adds a toolbar above the canvas and caps the canvas
// height at 75vh, and the narrow canvas holds one card per row. The
// 1280-light-reduced-motion project runs the @motion tests with the context
// preferring reduced motion from the first paint; both @motion tests also set
// the preference themselves. Times are shown in the viewer's time zone, so the
// zone is fixed to UTC.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';
import { recording } from './support/recording';

const out = outRoot('crew-canvas-zoom');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // below the 860 px and 560 px breakpoints, as in the shell config
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'crew-canvas-zoom.spec.ts',
  globalSetup: './crew-canvas-zoom.setup.ts',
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
    { name: '400-light', use: { ...chromium, viewport: narrow, colorScheme: 'light' } },
    { name: '400-dark', use: { ...chromium, viewport: narrow, colorScheme: 'dark' } },
    {
      name: '1280-light-reduced-motion',
      grep: /@motion/,
      use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' },
    },
  ],
});
