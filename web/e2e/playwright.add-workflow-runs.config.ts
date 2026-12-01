// Stage 4 browser check for OpenSpec change add-workflow-runs (workflow-runs).
//
// Run from web/:
//   SW_E2E_OUT=<dir> PLAYWRIGHT_BROWSERS_PATH=<cache> \
//     pnpm exec playwright test -c e2e/playwright.add-workflow-runs.config.ts
//
// Global setup runs `make build` (unless SW_E2E_SKIP_BUILD=1) and starts the
// shared `serve` that the fixtures expect; the spec itself serves the
// workflow golden sessions (testdata/sessions/workflow-*.events.jsonl) and
// recorded Claude Code hooks (testdata/hooks/claude-code/2.1.332/workflow-*)
// with the real binary, each from its own scratch project under SW_E2E_OUT
// on a free port, never 4777. The HTML report goes to <SW_E2E_OUT>/report
// (never opened automatically).
//
// 400 skipped: no layout change. The run card reuses the agent card's frame
// (.sw-agent) and sits in the canvas tree like any card; no row, wrap or
// breakpoint rule moved (crew.css adds only the card's mark, background and
// error text). The 1280-light-reduced-motion project runs the @motion tests
// with the context preferring reduced motion from the first paint; the
// Reduced motion test also switches the preference itself, with a
// motion-allowed control. Times are in the viewer's zone, fixed to UTC.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-workflow-runs');
const desktop = { width: 1280, height: 800 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-workflow-runs.spec.ts',
  globalSetup: './add-workflow-runs.setup.ts',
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
    {
      name: '1280-light-reduced-motion',
      grep: /@motion/,
      use: { ...chromium, viewport: desktop, colorScheme: 'light', reducedMotion: 'reduce' },
    },
  ],
});
