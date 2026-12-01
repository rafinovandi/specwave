// Stage 4 browser check for OpenSpec change add-crew-canvas (crew-canvas).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.add-crew-canvas.config.ts
//
// Global setup runs `make build` (unless SW_E2E_SKIP_BUILD=1) and starts the
// shared `serve` that the fixtures expect; the spec itself serves recorded
// sessions (support/crew-sessions.ts) with the real binary, each from its own
// scratch project under SW_E2E_OUT on a free port, never 4777. The HTML report
// goes to <SW_E2E_OUT>/report (never opened automatically).
//
// 400 runs too: the canvas is a new layout (rows that wrap, a 560 px rule).
// The 1280-light-reduced-motion project runs the @motion tests with the
// context preferring reduced motion from the first paint; the Reduced motion
// test also switches the preference itself, with a motion-allowed control.
// Times are shown in the viewer's time zone, so the zone is fixed to UTC.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-crew-canvas');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // below the 860 px and 560 px breakpoints, as in the shell config
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-crew-canvas.spec.ts',
  globalSetup: './add-crew-canvas.setup.ts',
  outputDir: join(out, 'test-results'),
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  workers: 1,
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
