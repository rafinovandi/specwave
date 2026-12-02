// Stage 4 browser check for OpenSpec change add-steer-composer-ui (steer-composer).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.add-steer-composer-ui.config.ts
//
// Global setup runs `make build` (unless SW_E2E_SKIP_BUILD=1), then
// `dist/<name> serve --port <free port>` with interaction.steer on, from a
// scratch project dir under SW_E2E_OUT, and stops it afterwards. Tests that
// need steering off or a short pause limit start a server of their own; the
// replay steps run `specwave replay` of a fixed recording. Never port 4777.
// The HTML report goes to <SW_E2E_OUT>/report (never opened automatically).
//
// One worker: the tests share the global server, and the page follows the
// server's current session (each test switches to its own). 400 runs too: the
// composer adds a form, a note list, and a pause row to the detail panel, and
// badges to the card, and the panel layout changes below 860 px. The
// reduced-motion project reruns the @motion tests with reduced motion from the
// first paint; "Delivered with reduced motion" also sets it itself in every
// project. The Indonesian project reruns the @i18n tests with the browser
// language id-ID (ui.language is auto), so every string comes from id.json.
// Times are shown in the viewer's time zone, so the zone is fixed to UTC.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-steer-composer-ui');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 860 }; // below the 860 px and 560 px breakpoints, as in the shell config
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-steer-composer-ui.spec.ts',
  globalSetup: './add-steer-composer-ui.setup.ts',
  outputDir: join(out, 'test-results'),
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  workers: 1,
  timeout: 120_000,
  expect: { timeout: 10_000 },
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
    {
      name: '1280-dark-id',
      grep: /@i18n/,
      use: { ...chromium, viewport: desktop, colorScheme: 'dark', locale: 'id-ID' },
    },
  ],
});
