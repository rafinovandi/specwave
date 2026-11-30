// Browser check for the release-artifacts capability (OpenSpec change
// add-release-pipeline), requirement "UI checks gate the release".
//
// The scenario "Accessibility regression" says: when axe reports a serious
// issue, CI fails. This spec proves the gate used by every other e2e spec
// (scanView in support/fixtures.ts) does fail: it loads a fixture page with a
// colour-contrast violation and expects scanView to reject, and loads a clean
// fixture and expects it to pass. The fixtures are served from the loopback
// test server by page.route, never from the network.
//
// Not in e2e: "Gate fails on a tag" and the release itself (a workflow
// property, checked by scripts/releasecheck TestWorkflowTriggers and the
// release run).
import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { expect, test } from '../support/fixtures';

// 1.4:1 grey on white: fails WCAG 1.4.3 (axe rule color-contrast, serious).
const LOW_CONTRAST = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Fixture: low contrast</title></head>
<body style="background:#ffffff"><main><h1 style="color:#111111">Contrast fixture</h1>
<p id="low" style="color:#eeeeee">This text is nearly invisible on white.</p></main></body></html>`;

const CLEAN = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Fixture: clean</title></head>
<body style="background:#ffffff"><main><h1 style="color:#111111">Contrast fixture</h1>
<p id="ok" style="color:#111111">This text is clearly readable on white.</p></main></body></html>`;

async function serve(page: Page, path: string, html: string): Promise<void> {
  await page.route(`**${path}`, (route) => route.fulfill({ status: 200, contentType: 'text/html; charset=utf-8', body: html }));
  await page.goto(path);
}

test('release-artifacts › Accessibility regression', async ({ page, step, scanView }) => {
  await step('WHEN axe reports a serious colour-contrast issue on the fixture page', async () => {
    await serve(page, '/__axe-gate/low-contrast', LOW_CONTRAST);
    await expect(page.locator('#low')).toBeVisible();
  });

  await step('THEN axe reports color-contrast as serious on the fixture element', async () => {
    // The structured result, not a word in an error message: the gate keys on
    // the rule's impact, so assert the rule id, the impact and the node.
    const results = await new AxeBuilder({ page }).analyze();
    const hit = results.violations.find((v) => v.id === 'color-contrast');
    expect(hit, 'axe must report the color-contrast rule').toBeDefined();
    expect(hit?.impact).toBe('serious');
    expect(hit?.nodes.map((n) => n.target.join(' '))).toContain('#low');
  });

  await step('THEN the accessibility gate fails', async () => {
    let failure: unknown;
    try {
      await scanView('contrast fixture');
    } catch (err) {
      failure = err;
    }
    expect(failure, 'scanView must reject a page with a serious axe finding (FR-84)').toBeInstanceOf(Error);
  });
});

test('release-artifacts › Accessibility gate passes a clean page', async ({ page, step, scanView }) => {
  await step('WHEN axe scans a fixture page with readable text', async () => {
    await serve(page, '/__axe-gate/clean', CLEAN);
  });

  await step('THEN the accessibility gate passes', async () => {
    const found = await scanView('clean fixture');
    expect(found.filter((v) => v.impact === 'serious' || v.impact === 'critical')).toEqual([]);
  });
});
