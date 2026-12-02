// Browser check for the session-export capability (OpenSpec change
// add-html-export; FR-70, FR-71, SEC-06, SEC-08, SEC-09, NFR-10) against the
// real `specwave export`: each test writes a scratch project with its own
// store, runs the binary there, and opens the written page from file://
// with the browser offline and every request that is not file: aborted and
// logged (support/export.ts; any logged request fails the run). One test
// per scenario the browser can show, titled "session-export › <scenario>"
// as in openspec/changes/add-html-export/specs/session-export/spec.md; each
// WHEN/THEN is a step with a full-page screenshot, and every view gets an
// axe scan. The secret fixture session is written with fixed ULIDs and
// timestamps, its secrets built at run time.
//
// Not in e2e (no page to show):
// - "Unknown session": a CLI exit code and message. Go cmd/specwave
//   TestExportCommand/Unknown_session and TestExportUsageAndEmptyStore.
// - "Without token": an HTTP 401 from GET /v1/export. Go internal/api
//   TestExportRoute/Without_token:_401 (no token, a wrong token, ?token=).
import { createHash } from 'node:crypto';
import { existsSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import type { Page, TestInfo } from '@playwright/test';
import { defaultChange, listMessages } from '../../src/state/messages';
import { createReplay } from '../../src/state/replay';
import { resolveSelection, scopeToChange } from '../../src/state/scope';
import { createStore } from '../../src/state/store';
import type { CrewEvent, State } from '../../src/state/types';
import {
  dataBlock,
  encodings,
  expect,
  fileUrl,
  fixtureSecrets,
  forbiddenStrings,
  GOLDEN_LOG,
  GOLDEN_SESSION,
  GOLDEN_STATE,
  makeProject,
  MARKUP,
  PROMPTS,
  readLines,
  runExport,
  SECRET_LOG,
  SECRET_SESSION,
  test,
  type ExportRun,
} from '../support/export';
import { repoRoot } from '../support/server';

type Lang = 'en' | 'id';
type Msg = (key: string) => string;

const catalogs: Record<Lang, Record<string, string>> = {
  en: JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Record<string, string>,
  id: JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'id.json'), 'utf8')) as Record<string, string>,
};

/** The project's language (FR-82: an export follows the viewer) and its catalog. */
function langOf(testInfo: TestInfo): { lang: Lang; m: Msg } {
  const lang: Lang = String(testInfo.project.use.locale ?? 'en').startsWith('id') ? 'id' : 'en';
  return {
    lang,
    m: (key) => {
      const v = catalogs[lang][key];
      if (v === undefined) throw new Error(`missing i18n key ${key} in ${lang}`);
      return v;
    },
  };
}

// ------------------------------------------------------------------ helpers

/** A scratch project for this test with the given sessions, and its export run. */
function exportIn(testInfo: TestInfo, name: string, sessions: Array<{ id: string; log: string }>, args: string[], config?: string) {
  const dir = makeProject(testInfo.outputPath(name), sessions, config);
  const run = runExport(dir, args);
  return { dir, run };
}

async function attachRun(testInfo: TestInfo, run: ExportRun): Promise<void> {
  await testInfo.attach(`$ ${run.cmd}`, { body: `exit ${run.code}\n--- stdout\n${run.stdout}--- stderr\n${run.stderr}`, contentType: 'text/plain' });
}

/** Folds the page's data block with the page's own driver and reducer, in Node. */
function foldPage(htmlFile: string): { state: State; n: number; content: boolean } {
  const data = dataBlock(readFileSync(htmlFile, 'utf8'));
  const events = data.events as unknown as CrewEvent[];
  const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
  const replay = createReplay({ store, events });
  replay.seek(events.length);
  const state = JSON.parse(JSON.stringify(store.getState())) as State;
  replay.dispose();
  return { state, n: events.length, content: data.content };
}

/** Opens an export from file:// and waits until it shows the session, paused at the end. */
async function openExport(page: Page, html: string, lang: Lang, m: Msg): Promise<void> {
  const res = await page.goto(fileUrl(html));
  expect(res?.status() ?? 200, 'file:// load').toBe(200);
  await expect(page.locator('html')).toHaveAttribute('lang', lang);
  await expect(page.getByTestId('export-notice')).toBeVisible();
  await expect(page.getByRole('heading', { level: 1, name: m('app.title') })).toBeVisible();
  await expect(page.getByTestId('replay-controls')).toHaveAttribute('data-state', 'ended');
}

/** The banner says which kind of export this is, as a word and an icon (FR-71, FR-85). */
async function expectLabel(page: Page, content: boolean, m: Msg): Promise<void> {
  const notice = page.getByTestId('export-notice');
  await expect(notice).toHaveAttribute('data-content', String(content));
  await expect(notice.getByRole('heading', { name: m('export.title') })).toBeVisible();
  const label = page.getByTestId('export-label');
  await expect(label).toBeVisible();
  await expect(label).toHaveText(m(content ? 'export.label.content' : 'export.label.redacted'));
  await expect(label.locator('svg.sw-icon')).toHaveCount(1);
  await expect(notice).toContainText(m(content ? 'export.content' : 'export.redacted'));
  // The banner fits the viewport (a new region; 400 px runs too).
  const width = page.viewportSize()!.width;
  const box = (await notice.boundingBox())!;
  expect(box.x, 'banner left edge').toBeGreaterThanOrEqual(0);
  expect(box.x + box.width, 'banner right edge').toBeLessThanOrEqual(width + 0.5);
  expect(await notice.evaluate((el) => el.scrollWidth - el.clientWidth), 'banner overflow').toBeLessThanOrEqual(0);
}

/**
 * What the dashboard shows equals `state`, the fold of the page's own events,
 * as the selected change scopes it (add-stage-pipeline-ui, user decision
 * 2026-12-02): the export page opens on the change with the most recent
 * activity, so the canvas shows the orchestrator, that change's agents, and the
 * agents with no change, and the stream shows that change's messages and the
 * unassigned ones. With no change in the session nothing is scoped.
 */
async function expectFinalState(page: Page, state: State, n: number, m: Msg): Promise<void> {
  await expect(page.getByTestId('replay-position')).toHaveText(`${m('replay.event')} ${n} ${m('replay.of')} ${n}`);
  await expect(page.getByTestId('replay-word')).toHaveText(m('replay.ended'));
  const cards = await page
    .getByTestId('agent-card')
    .evaluateAll((els) => els.map((e) => ({ id: e.getAttribute('data-agent-id') ?? '', status: e.getAttribute('data-status') ?? '', members: e.getAttribute('data-agent-members') })));
  const selected = resolveSelection(state, null);
  const scoped = selected === null ? state : scopeToChange(state, selected);
  const shown = cards.flatMap((c) => (c.members ? (JSON.parse(c.members) as string[]) : [c.id])).sort();
  expect(shown, 'every agent of the selected change is on the crew canvas').toEqual(Object.keys(scoped.agents).sort());
  for (const c of cards) {
    const a = state.agents[c.id];
    expect(a, `card ${c.id} is an agent of the state`).toBeDefined();
    const want = a!.paused && (a!.status === 'queued' || a!.status === 'running') ? 'paused' : a!.status;
    expect(c.status, `status of ${c.id}`).toBe(want);
    await expect(page.locator(`[data-testid="agent-card"][data-agent-id="${c.id}"] [data-testid="status-badge"]`).first()).toContainText(m(`status.${want}`));
  }
  const requests = Object.values(state.requests);
  await expect(page.getByTestId('approval-card')).toHaveCount(requests.filter((r) => r.status === 'pending').length);
  await expect(page.getByTestId('decided-item')).toHaveCount(requests.filter((r) => r.status !== 'pending').length);
  const messages = selected === null ? listMessages(state, defaultChange(state)) : listMessages(state, selected, undefined, true);
  await expect(page.getByTestId('message')).toHaveCount(messages.length);
  const bodies = messages.filter((x) => x.text !== '').map((x) => x.text);
  if (bodies.length === 0) await expect(page.getByTestId('message-body')).toHaveCount(0);
  else await expect(page.getByTestId('message-body')).toHaveText(bodies);
}

/** Only the page itself was requested, nothing failed, nothing was refused. */
async function expectNoNetwork(page: Page, html: string, requests: string[], problems: string[], csp: () => Promise<unknown[]>): Promise<void> {
  expect(requests, 'the only request is the export file itself (NFR-10)').toEqual([fileUrl(html)]);
  expect(problems, 'console errors, page errors, dialogs').toEqual([]);
  expect(await csp(), 'Content-Security-Policy violations').toEqual([]);
  expect(await page.evaluate(() => navigator.onLine), 'the browser is offline').toBe(false);
}

const head = (p: string): string => p.split(' ').slice(0, 3).join(' ');
const labelOf = (s: string): string => (PROMPTS.includes(s) ? `prompt "${head(s)}…"` : `secret ${s.slice(0, 4)}… (${s.length} chars)`);

/**
 * The strings of `strings` that `text` holds, in any encoding (as is,
 * JSON-escaped, script-escaped); a prompt also counts when its first three
 * words appear, so a prompt cut short is still found.
 */
function leaks(text: string, strings: string[]): string[] {
  return strings.filter((s) => [...encodings(s), ...(PROMPTS.includes(s) ? [head(s)] : [])].some((f) => text.includes(f))).map(labelOf);
}

const readText = (file: string): string => readFileSync(file, 'utf8');

// -------------------------------------------------------------------- tests

test('session-export › Export latest', { tag: ['@FR-70'] }, async ({ page, step, scanView, requests, problems, cspViolations }, testInfo) => {
  const { lang, m } = langOf(testInfo);
  let dir = '';
  let run: ExportRun | undefined;
  await step('WHEN the user runs `specwave export --session latest -o run.html`', async () => {
    ({ dir, run } = exportIn(testInfo, 'project', [{ id: SECRET_SESSION, log: SECRET_LOG }], ['--session', 'latest', '-o', 'run.html']));
    await attachRun(testInfo, run);
  });
  const html = join(dir, 'run.html');
  const events = join(dir, 'run.events.jsonl');
  await step('THEN run.html and run.events.jsonl are written and the command exits 0', async () => {
    expect(run!.code, run!.stderr).toBe(0);
    expect(existsSync(html), 'run.html').toBe(true);
    expect(existsSync(events), 'run.events.jsonl').toBe(true);
    expect(run!.stdout).toContain(`session ${SECRET_SESSION}`);
    expect(run!.stdout).toContain(html);
    expect(run!.stdout).toContain(events);
    if (process.platform !== 'win32') {
      expect(statSync(html).mode & 0o777, 'run.html mode').toBe(0o600);
      expect(statSync(events).mode & 0o777, 'run.events.jsonl mode').toBe(0o600);
    }
    // Both files hold the whole session, the same events, in log order.
    const lines = readLines(events);
    expect(lines.map((e) => e.id)).toEqual(readLines(SECRET_LOG).map((e) => e.id));
    expect(dataBlock(readText(html)).events).toEqual(lines);
    // The written page is a working export of that session.
    await openExport(page, html, lang, m);
    await expectLabel(page, false, m);
    await expectNoNetwork(page, html, requests, problems, cspViolations);
  });
  await scanView('export latest, redacted');
});

test('session-export › Open from file', { tag: ['@FR-70', '@NFR-10', '@FR-82', '@FR-84'] }, async ({ page, step, scanView, requests, problems, cspViolations }, testInfo) => {
  const { lang, m } = langOf(testInfo);
  // A golden session exported with content: its fold must equal the Go projector's golden state.
  const { dir, run } = exportIn(testInfo, 'project', [{ id: GOLDEN_SESSION, log: GOLDEN_LOG }], ['--include-content', '-o', 'golden.html']);
  await attachRun(testInfo, run);
  expect(run.code, run.stderr).toBe(0);
  const html = join(dir, 'golden.html');
  const golden = JSON.parse(readText(GOLDEN_STATE)) as State;
  const { state, n } = foldPage(html);
  expect(state, 'the page data folds to the golden state').toEqual(golden);

  await step('WHEN the export is opened from file:// with networking disabled', async () => {
    await openExport(page, html, lang, m);
  });
  await step("THEN the dashboard renders the session's final state", async () => {
    await expectFinalState(page, state, n, m);
    // Replayed, so read-only: a pending request offers no decision (as in a replay).
    const pending = page.getByTestId('approval-card');
    if ((await pending.count()) > 0) await expect(pending.first().getByTestId('approval-readonly')).toBeVisible();
  });
  await step('AND the browser logs no network request', async () => {
    await expectNoNetwork(page, html, requests, problems, cspViolations);
  });
  await scanView('golden session, final state');
});

test('session-export › Default export has no content', { tag: ['@FR-71', '@SEC-06'] }, async ({ page, step, scanView, requests, problems, cspViolations }, testInfo) => {
  const { lang, m } = langOf(testInfo);
  const forbidden = forbiddenStrings();
  await step('GIVEN a fixture session containing known secrets and prompt text', async () => {
    expect(leaks(readText(SECRET_LOG), forbidden), 'the fixture holds every secret and prompt').toHaveLength(forbidden.length);
  });
  let dir = '';
  let run: ExportRun | undefined;
  await step('WHEN it is exported without --include-content', async () => {
    ({ dir, run } = exportIn(testInfo, 'project', [{ id: SECRET_SESSION, log: SECRET_LOG }], ['--session', SECRET_SESSION, '-o', 'default.html']));
    await attachRun(testInfo, run);
    expect(run.code, run.stderr).toBe(0);
    expect(run.stdout).toContain('(redacted)');
  });
  const html = join(dir, 'default.html');
  const events = join(dir, 'default.events.jsonl');
  await step('THEN a search of both output files finds none of the fixture secrets or prompt text', async () => {
    expect(leaks(readText(html), forbidden), 'default.html').toEqual([]);
    expect(leaks(readText(events), forbidden), 'default.events.jsonl').toEqual([]);
    expect(dataBlock(readText(html)).content, 'data block content flag').toBe(false);
  });
  await step('AND the page shows the run without content, labelled redacted', async () => {
    await openExport(page, html, lang, m);
    await expectLabel(page, false, m);
    const { state, n } = foldPage(html);
    await expectFinalState(page, state, n, m);
    await expect(page.getByTestId('message')).not.toHaveCount(0);
    await expect(page.getByTestId('message-body')).toHaveCount(0);
    expect(leaks(await page.locator('body').innerText(), forbidden), 'page text').toEqual([]);
    await expectNoNetwork(page, html, requests, problems, cspViolations);
  });
  await scanView('redacted export');
});

test('session-export › Include content', { tag: ['@FR-71', '@SEC-06', '@FR-85'] }, async ({ page, step, scanView, requests, problems, cspViolations }, testInfo) => {
  const { lang, m } = langOf(testInfo);
  const secrets = Object.values(fixtureSecrets());
  let dir = '';
  let run: ExportRun | undefined;
  await step('WHEN the user exports with --include-content', async () => {
    ({ dir, run } = exportIn(testInfo, 'project', [{ id: SECRET_SESSION, log: SECRET_LOG }], ['--session', SECRET_SESSION, '--include-content', '-o', 'content.html']));
    await attachRun(testInfo, run);
    expect(run.code, run.stderr).toBe(0);
    expect(run.stdout).toContain('with content, secrets masked');
  });
  const html = join(dir, 'content.html');
  const events = join(dir, 'content.events.jsonl');
  await step('THEN message bodies appear in the export', async () => {
    for (const file of [html, events]) for (const p of [PROMPTS[1]!, PROMPTS[2]!, PROMPTS[3]!]) expect(readText(file), file).toContain(p);
    expect(dataBlock(readText(html)).content, 'data block content flag').toBe(true);
    await openExport(page, html, lang, m);
    const { state, n } = foldPage(html);
    await expectFinalState(page, state, n, m);
    const bodies = await page.getByTestId('message-body').allInnerTexts();
    expect(bodies.some((b) => b.includes(PROMPTS[1]!)), 'the brief to the planner').toBe(true);
    expect(bodies.some((b) => b.includes(PROMPTS[3]!)), "the planner's report").toBe(true);
  });
  await step('AND secrets remain masked', async () => {
    expect(leaks(readText(html), secrets), 'content.html').toEqual([]);
    expect(leaks(readText(events), secrets), 'content.events.jsonl').toEqual([]);
    const text = await page.locator('body').innerText();
    expect(leaks(text, secrets), 'page text').toEqual([]);
    const bodies = await page.getByTestId('message-body').allInnerTexts();
    expect(bodies.some((b) => b.includes('[redacted]')), 'a masked span shows as [redacted]').toBe(true);
  });
  await step('AND a visible label says the export includes content', async () => {
    await expectLabel(page, true, m);
    await expectNoNetwork(page, html, requests, problems, cspViolations);
  });
  await scanView('export with content');
});

test('session-export › Config does not silently include content', { tag: ['@FR-71'] }, async ({ page, step, scanView, requests, problems, cspViolations }, testInfo) => {
  const { lang, m } = langOf(testInfo);
  let dir = '';
  let run: ExportRun | undefined;
  await step('WHEN export.redact is false and the user runs `specwave export` without --include-content', async () => {
    ({ dir, run } = exportIn(testInfo, 'project', [{ id: SECRET_SESSION, log: SECRET_LOG }], ['-o', 'config.html'], 'export:\n  redact: false\n'));
    await attachRun(testInfo, run);
    expect(run.code, run.stderr).toBe(0);
    // The project file was read: the command says why this export is still redacted.
    expect(run.stderr).toContain('export.redact is false, but content needs --include-content');
  });
  const html = join(dir, 'config.html');
  await step('THEN the export is redacted', async () => {
    const forbidden = forbiddenStrings();
    expect(leaks(readText(html), forbidden), 'config.html').toEqual([]);
    expect(leaks(readText(join(dir, 'config.events.jsonl')), forbidden), 'config.events.jsonl').toEqual([]);
    expect(dataBlock(readText(html)).content, 'data block content flag').toBe(false);
    await openExport(page, html, lang, m);
    await expectLabel(page, false, m);
    await expect(page.getByTestId('message-body')).toHaveCount(0);
    await expectNoNetwork(page, html, requests, problems, cspViolations);
  });
  await scanView('export with export.redact false');
});

test('session-export › Injected markup in exported message', { tag: ['@SEC-08', '@SEC-09', '@NFR-10'] }, async ({ page, step, scanView, requests, problems, cspViolations, blocked }, testInfo) => {
  const { lang, m } = langOf(testInfo);
  const { dir, run } = exportIn(testInfo, 'project', [{ id: SECRET_SESSION, log: SECRET_LOG }], ['--include-content', '-o', 'markup.html']);
  await attachRun(testInfo, run);
  expect(run.code, run.stderr).toBe(0);
  const html = join(dir, 'markup.html');
  const page0 = readText(html);

  await step('WHEN an exported message body contains <script>', async () => {
    expect(dataBlock(page0).events.some((e) => (e.payload as { text?: string } | undefined)?.text === MARKUP), 'the data block holds the markup verbatim').toBe(true);
    expect(page0.includes(MARKUP), 'the markup never appears raw in the file').toBe(false);
    await openExport(page, html, lang, m);
  });
  await step('THEN the page shows the literal text and no script runs', async () => {
    const body = page.getByTestId('message-body').filter({ hasText: 'callback & retry' });
    await expect(body).toHaveCount(1);
    expect(await body.textContent(), 'the body is the literal text').toBe(MARKUP);
    await expect(page.getByTestId('message-list').locator('script, img, b')).toHaveCount(0);
    expect(await page.evaluate(() => (window as unknown as { __swInjected?: unknown }).__swInjected), 'no injected code ran').toBeUndefined();
    expect(await page.evaluate(() => document.scripts.length), 'the bootstrap script and the data block only').toBe(2);
    await expectNoNetwork(page, html, requests, problems, cspViolations);
  });
  await step('AND the policy meta tag allows the one bootstrap script by hash, nothing else (ADR-061)', async () => {
    const policy = /<meta http-equiv="Content-Security-Policy" content="([^"]*)"/.exec(page0)?.[1] ?? '';
    const scripts = [...page0.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/g)].filter((s) => !/type="application\/json"/.test(s[1]!));
    expect(scripts, 'one executable script').toHaveLength(1);
    const hash = `'sha256-${createHash('sha256').update(scripts[0]![2]!, 'utf8').digest('base64')}'`;
    const directives = new Map(policy.split(';').map((d) => d.trim().split(/\s+/)).map(([k, ...v]) => [k!, v.join(' ')]));
    expect(directives.get('default-src')).toBe("'none'");
    expect(directives.get('script-src'), 'script-src is exactly the bootstrap hash').toBe(hash);
    expect(policy).not.toMatch(/unsafe-inline|unsafe-eval|unsafe-hashes|strict-dynamic|https?:|\*|'self'/);
    // The policy in force is the meta tag's: the page reads the same text.
    expect(await page.locator('meta[http-equiv="Content-Security-Policy"]').getAttribute('content')).toBe(policy);
  });
  await step('AND it forbids remote scripts, eval, and inline event handlers', async () => {
    await page.evaluate(() => {
      const w = window as unknown as { __swRan: string[] };
      w.__swRan = [];
      const inline = document.createElement('script');
      inline.textContent = 'window.__swRan.push("inline script")';
      document.head.append(inline);
      const remote = document.createElement('script');
      remote.src = 'https://example.invalid/injected.js';
      document.head.append(remote);
      const button = document.createElement('button');
      button.setAttribute('onclick', 'window.__swRan.push("inline handler")');
      document.body.append(button);
      button.click();
      button.remove();
      // eval runs outside the test harness's own evaluation, in a page task.
      setTimeout(() => {
        try {
          (0, eval)('window.__swRan.push("eval")');
        } catch (e) {
          w.__swRan.push(`eval refused: ${(e as Error).name}`);
        }
      }, 0);
    });
    await expect.poll(() => page.evaluate(() => (window as unknown as { __swRan: string[] }).__swRan)).toEqual(['eval refused: EvalError']);
    const directives = (await cspViolations()).map((v) => `${v.directive} ${v.blocked}`);
    expect(directives).toEqual(
      expect.arrayContaining(['script-src-elem inline', 'script-src-elem https://example.invalid/injected.js', 'script-src-attr inline', 'script-src eval']),
    );
    expect(blocked, 'the remote script never reached the network').toEqual([]);
  });
  await scanView('markup in a message body');
});
