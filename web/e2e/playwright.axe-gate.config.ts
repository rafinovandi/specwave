// Self-test of the accessibility gate (OpenSpec change add-release-pipeline,
// capability release-artifacts, "UI checks gate the release").
//
// Run from web/:
//   SW_E2E_OUT=<dir> pnpm exec playwright test -c e2e/playwright.axe-gate.config.ts
//
// CI runs every web/e2e/playwright.*.config.ts, so this config runs on every
// pull request: the gate that fails the release on a serious axe finding is
// itself proved to fail on a page with a contrast violation.
import { defineConfig, devices } from '@playwright/test';
import { join } from 'node:path';
import { outRoot } from './support/server';

const out = outRoot('axe-gate');

export default defineConfig({
  testDir: './specs',
  testMatch: 'axe-gate.spec.ts',
  globalSetup: './axe-gate.setup.ts',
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
  projects: [{ name: '1280-light', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, colorScheme: 'light' } }],
});
