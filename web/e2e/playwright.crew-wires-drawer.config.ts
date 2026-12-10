// Browser smoke check for OpenSpec changes crew-command-wires (command-panel,
// message-stream; FR-43, FR-45) and agent-detail-drawer (crew-canvas,
// dashboard-shell; FR-35, FR-80, FR-84; ADR-080), the combined final gate of
// 2026-12-10 (user decision: e2e run once, at the end), and the stage 4 check
// of agent-detail-dismiss (crew-canvas; FR-35, FR-84, FR-85, NFR-09; ADR-080
// amended): the outside click, the open-card toggle, the icon close button, and
// the page that no longer jumps when the drawer opens.
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.crew-wires-drawer.config.ts
//
// Global setup runs `make build` (SW_E2E_SKIP_BUILD=1 skips it), then
// `dist/<name> serve --port 0` from a scratch project under SW_E2E_OUT with a
// clean environment and steering on, and stops it afterwards
// (crew-wires-drawer.setup.ts). The HTML report goes to <SW_E2E_OUT>/report
// (never opened automatically).
//
// One worker: the tests share that server, and the page follows the server's
// current session, which each test switches to its own. Three projects, all
// 1280 by 800 and light (user decision 2026-12-11, replacing the 1280-dark,
// 400-light, and 400-dark projects):
//   1280-light                 every test (the row 58 and 59 smoke tests run
//                              here only)
//   1280-light-reduced-motion  the @motion tests, the context preferring reduced
//                              motion from the first paint
//   1280-light-scrollbars      the @scrollbar test, with Chromium's default
//                              --hide-scrollbars dropped, so the canvas has a
//                              real scrollbar to press and drag (its scrollbar
//                              steps run in this project only)
// The dark theme and the 400 px window are set inside the tests that need them,
// then set back (crew-wires-drawer.spec.ts, "Theme and width inside the
// tests"): page.emulateMedia({ colorScheme: 'dark' }) and the header toggle for
// the axe scan with the icon button, the icon's contrast, and the drawer's
// visual states; page.setViewportSize to 400 by 800 for the modal sheet (560 px
// or less), which has no outside to click.
// Times are shown in the viewer's time zone, so the zone is fixed to UTC.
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
  projects: [
    { name: '1280-light', use: { ...chromium, viewport: desktop, colorScheme: 'light' } },
    {
      name: '1280-light-reduced-motion',
      grep: /@motion/,
      use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' },
    },
    {
      name: '1280-light-scrollbars',
      grep: /@scrollbar/,
      use: { ...chromium, viewport: desktop, colorScheme: 'light', launchOptions: { ignoreDefaultArgs: ['--hide-scrollbars'] } },
    },
  ],
});
