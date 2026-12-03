// Stage 4 browser check for OpenSpec change add-worktree-labels (worktree-labels, FR-75).
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.add-worktree-labels.config.ts
//
// Global setup runs `make build` (unless SW_E2E_SKIP_BUILD=1) and starts one
// `specwave replay` per recording (the worktree-six and worktree-rules golden
// sessions and two generated recordings) from a scratch project under
// SW_E2E_OUT on free ports, never 4777. The HTML report goes to
// <SW_E2E_OUT>/report (never opened automatically).
//
// 1280 and 400: the card gains a worktree row (path, branch, "removed") that
// wraps at narrow widths, so both widths run in light and dark. The tests
// tagged @i18n also run in Indonesian ("removed" is "dihapus"; the accessible
// name and the detail row come from the catalogue). No reduced-motion project:
// the change adds no transition or animation (worktree.css has none).
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('add-worktree-labels');
const desktop = { width: 1280, height: 800 };
const narrow = { width: 400, height: 900 };
const chromium = devices['Desktop Chrome'];

export default defineConfig({
  testDir: './specs',
  testMatch: 'add-worktree-labels.spec.ts',
  globalSetup: './add-worktree-labels.setup.ts',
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
    { name: '1280-light-id', grep: /@i18n/, use: { ...chromium, viewport: desktop, colorScheme: 'light', locale: 'id-ID' } },
    { name: '1280-dark-id', grep: /@i18n/, use: { ...chromium, viewport: desktop, colorScheme: 'dark', locale: 'id-ID' } },
  ],
});
