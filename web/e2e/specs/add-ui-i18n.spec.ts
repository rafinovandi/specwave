// Browser check for the dashboard-i18n capability (OpenSpec change
// add-ui-i18n) against the real `specwave serve` that global setup starts
// (scratch project under SW_E2E_OUT, a free port, never 4777). The page opens
// with the server's token, so /v1/state (with its settings block) and
// /v1/stream are the server's own; live events are recorded Claude Code hook
// payloads (testdata/hooks/claude-code/2.1.332) posted to
// POST /v1/hooks/claude-code. One test per scenario the browser can show,
// titled "dashboard-i18n › <scenario>" as in
// openspec/changes/add-ui-i18n/specs/dashboard-i18n/spec.md; each WHEN/THEN is
// a step with a full-page screenshot, and axe runs in both locales. Tests run
// one at a time (workers: 1): the live-session test posts events, and the page
// follows the server's current session.
//
// Not in e2e (covered elsewhere):
// - "Locale parity", "No literal strings": a CI script, not a page.
//   web/scripts/i18n.test.mjs (checkParity, checkLiterals, checkKeys) and
//   `pnpm --dir web lint` (task 3.3).
// - "Brief in English, UI in Indonesian", "Markup in agent text": no view
//   renders a brief yet (add-message-stream); web/src/components/
//   LanguageSwitcher.test.tsx › agent text (task 4.3).
// - "Blocked agent in Bahasa Indonesia": the status word of a blocked card is
//   LanguageSwitcher.test.tsx › status badge (task 4.2); the tests below show
//   running agent cards and the open detail panel in both languages on the
//   real crew canvas (add-crew-canvas).
// - "Export opened by another user": no HTML export exists yet
//   (add-html-export). An export has no server settings, so it resolves as a
//   page with no snapshot does: web/src/i18n/i18n.test.ts › resolveLang and
//   LanguageSwitcher.test.tsx › "opens in Indonesian ... (an export, too)".
// - "Switch during a live session", the selected agent: the test below selects
//   the orchestrator's card on the crew canvas (its detail panel opens), then
//   switches language: the card and the panel change language and the
//   selection stays. The switch only notifies useLang() subscribers and never
//   touches the store (LanguageSwitcher.test.tsx keeps page state).
//
// Beyond the scenarios: the requirement "Initial language from configuration"
// also says the dashboard starts in the language `ui.language` sets, and its
// scenarios cover only `auto`. The last test runs a server of its own with
// `ui.language: id`, the one check of config → /v1/state → stream → i18n in
// a browser (a stored choice still wins).
import { spawnSync, type SpawnSyncReturns } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import type { Page, TestInfo } from '@playwright/test';
import { NAME } from '../../src/brand';
import { expect, settle, test } from '../support/fixtures';
import { outRoot, repoRoot } from '../support/server';

type Catalogue = Record<string, string>;
const load = (f: string): Catalogue => JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', `${f}.json`), 'utf8')) as Catalogue;
const cat = { en: load('en'), id: load('id') };
type Lang = keyof typeof cat;
const other = (l: Lang): Lang => (l === 'en' ? 'id' : 'en');
const en = cat.en;
const id = cat.id;

const LANG_KEY = `${NAME}.lang`;
const OUT = outRoot('add-ui-i18n');
const RUN = join(OUT, 'project', `.${NAME}`, 'run'); // the global server's run dir
const FIXTURES = join(repoRoot, 'testdata', 'hooks', 'claude-code', '2.1.332');
const BIN = resolve(process.env.SW_E2E_BIN ?? join(repoRoot, 'dist', NAME + (process.platform === 'win32' ? '.exe' : '')));
// The agent detail is a drawer the crew canvas opens on demand, not a region (agent-detail-drawer, FR-80, ADR-080).
const REGIONS = ['inbox', 'switcher', 'board', 'pipeline', 'crew', 'stream'] as const;

const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
const fill = (s: string, params: Record<string, string>) => s.replace(/\{(\w+)\}/g, (m, k: string) => params[k] ?? m);

// ------------------------------------------------------------------ server

/** The token of the server whose run dir this is (SEC-02: written by serve, 0600). */
const serverToken = (run = RUN): string => readFileSync(join(run, 'token'), 'utf8').trim();

type StateBody = { cursor: string; settings: { ui: { language: string } } };

/** GET /v1/state as the dashboard reads it. */
async function serverState(server: string, token: string): Promise<StateBody> {
  const res = await fetch(`${server}/v1/state`, { headers: { authorization: `Bearer ${token}` } });
  expect(res.status, 'GET /v1/state').toBe(200);
  return (await res.json()) as StateBody;
}

/** Posts recorded hook payloads (by fixture name) for one session, as Claude Code's HTTP hooks would. */
async function postHooks(server: string, session: string, ...names: string[]): Promise<void> {
  for (const name of names) {
    const body = JSON.parse(readFileSync(join(FIXTURES, `${name}.json`), 'utf8')) as Record<string, unknown>;
    body.session_id = session;
    const res = await fetch(`${server}/v1/hooks/claude-code`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify(body),
    });
    expect(res.status, `POST ${name}`).toBe(200);
    await res.arrayBuffer();
  }
}

const sessionFor = (info: TestInfo, tag: string): string => `e2e-i18n-${info.project.name}-${tag}-${Date.now().toString(36)}`;

/** The binary, with no SPECWAVE_* variable from this shell, so only the project's config.yaml counts. */
function cli(args: string[], cwd: string): SpawnSyncReturns<string> {
  const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('SPECWAVE_')));
  return spawnSync(BIN, args, { cwd, env, encoding: 'utf8', timeout: 30_000 });
}

// -------------------------------------------------------------------- page

async function open(page: Page, url: string, l: Lang): Promise<void> {
  const res = await page.goto(url);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 2, name: cat[l]['inbox.title'], exact: true })).toBeVisible();
  await settle(page);
}

const indicator = (page: Page) => page.getByTestId('connection-indicator');
const group = (page: Page) => page.getByRole('group', { name: new RegExp(`^(${esc(en['lang.label']!)}|${esc(id['lang.label']!)})$`) });
const option = (page: Page, l: Lang) => group(page).getByRole('button', { name: new RegExp(`^${esc(en[`lang.code.${l}`]!)}:`) });

/** The indicator shows Connected, in l, as its word and in its accessible name. */
async function expectConnected(page: Page, l: Lang): Promise<void> {
  await expect(indicator(page)).toHaveAttribute('data-state', 'connected', { timeout: 15_000 });
  await expect(indicator(page)).toHaveAccessibleName(`${cat[l]['conn.label']}: ${cat[l]['conn.connected']}`);
  await expect(page.getByTestId('connection-word')).toHaveText(cat[l]['conn.connected']!);
}

/**
 * A message with words of its own. A format that is only slots and unit letters ("{s}s", "{m}m {s}s", the
 * durations) reads the same in every language and would match any text that ends in that letter, such as
 * "Belum ada aktivitas", so it cannot tell one language from the other.
 */
const hasWords = (message: string): boolean => (message.replace(/\{\w+\}/g, '').match(/\p{L}/gu) ?? []).length >= 3;

/** Messages of the other language that read differently in l (`{slot}` matches any text). */
const foreign: Record<Lang, RegExp[]> = { en: [], id: [] };
for (const l of ['en', 'id'] as const) {
  const mine = cat[l];
  const theirs = cat[other(l)];
  const own = new Set(Object.values(mine));
  foreign[l] = Object.keys(theirs)
    .filter((k) => theirs[k] !== mine[k] && !own.has(theirs[k]!) && hasWords(theirs[k]!))
    .map((k) => new RegExp(`^${theirs[k]!.split(/\{\w+\}/).map(esc).join('.+')}$`));
}
/** A text, or one of its "label: value" parts, is a message of the other language. */
const inOtherLanguage = (text: string, l: Lang): boolean =>
  [text, ...text.split(/:\s*/)]
    .map((s) => s.trim().replace(/:$/, ''))
    .filter(Boolean)
    .some((p) => foreign[l].some((re) => re.test(p)));

/**
 * Every text a person sees or hears: rendered text nodes (visually hidden live regions included), aria-labels, the title.
 * Not the agents' own words, which are never translated (a card's current activity, SEC-09): they are not UI messages.
 */
const shownTexts = (page: Page): Promise<string[]> =>
  page.evaluate(() => {
    const out: string[] = [];
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n !== null; n = walker.nextNode()) {
      const s = (n.textContent ?? '').trim();
      const el = n.parentElement;
      if (s === '' || el === null || el.closest('[hidden], [aria-hidden="true"]') !== null || !el.checkVisibility()) continue;
      if (el.closest('.sw-agent__act:not(.sw-agent__act--none)') !== null) continue;
      out.push(s);
    }
    for (const el of document.querySelectorAll('[aria-label]')) if (el.closest('[hidden]') === null) out.push(el.getAttribute('aria-label') ?? '');
    out.push(document.title);
    return out;
  });

/** The page is in l: <html lang>, every region title, the header controls, and no message of the other language anywhere. */
async function expectLanguage(page: Page, l: Lang): Promise<void> {
  const c = cat[l];
  await expect(page.locator('html')).toHaveAttribute('lang', l);
  for (const k of REGIONS) await expect(page.getByRole('heading', { level: 2, name: c[`${k}.title`], exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: new RegExp(`^${esc(c['theme.label']!)}:`) })).toBeVisible();
  await expect(group(page)).toHaveAccessibleName(c['lang.label']!);
  await expect(option(page, l)).toHaveAttribute('aria-pressed', 'true');
  await expect(option(page, other(l))).toHaveAttribute('aria-pressed', 'false');
  const texts = await shownTexts(page);
  expect(texts.filter((s) => inOtherLanguage(s, l)), `text left in ${other(l)} with the UI in ${l}`).toEqual([]);
  // Not vacuous: the page shows many messages that exist only in l.
  expect(texts.filter((s) => inOtherLanguage(s, other(l))).length, `messages shown in ${l}`).toBeGreaterThanOrEqual(2 * REGIONS.length);
}

/** Layout with the longer Indonesian strings: no horizontal scroll, no overlap or clipping in the header (WCAG 1.4.10). */
async function expectFits(page: Page, l: Lang): Promise<void> {
  const problems = await page.evaluate(() => {
    const found: string[] = [];
    if (document.documentElement.scrollWidth > document.documentElement.clientWidth) {
      found.push(`page scrolls sideways (${document.documentElement.scrollWidth} > ${document.documentElement.clientWidth})`);
    }
    const textRect = (el: Element | null): DOMRect | undefined => {
      if (!el) return undefined;
      const range = document.createRange();
      range.selectNodeContents(el);
      return range.getBoundingClientRect();
    };
    const items: [string, DOMRect | undefined][] = [
      ['title', textRect(document.querySelector('.sw-brand__name'))],
      ['tagline', textRect(document.querySelector('.sw-brand__tag'))],
      ...[...document.querySelectorAll('.sw-brand__mark')].map((m): [string, DOMRect] => ['logo', m.getBoundingClientRect()]),
      ['connection indicator', document.querySelector('.sw-conn__pill')?.getBoundingClientRect()],
      ['connection hint', textRect(document.querySelector('.sw-conn__hint'))],
      ...[...document.querySelectorAll('.sw-lang__opt')].map((b): [string, DOMRect] => [`language ${b.getAttribute('lang')}`, b.getBoundingClientRect()]),
      ['theme toggle', document.querySelector('.sw-theme')?.getBoundingClientRect()],
    ];
    const boxes = items.filter((x): x is [string, DOMRect] => x[1] !== undefined && x[1].width > 0 && x[1].height > 0);
    for (let i = 0; i < boxes.length; i++) {
      const [an, a] = boxes[i]!;
      if (a.left < 0 || a.right > innerWidth + 0.5) found.push(`${an} is outside the viewport`);
      for (let j = i + 1; j < boxes.length; j++) {
        const [bn, b] = boxes[j]!;
        if (a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5) found.push(`${an} overlaps ${bn}`);
      }
    }
    for (const el of document.querySelectorAll('.sw-top button, .sw-conn__pill')) {
      if (el.scrollWidth > el.clientWidth + 1) found.push(`${el.getAttribute('aria-label') ?? el.textContent} is clipped`);
    }
    return found;
  });
  expect(problems, `layout in ${l} (NFR-09, WCAG 2.2 SC 1.4.10)`).toEqual([]);
}

/** Copies every chunk the page's stream reader receives into window.__streamText (observation only). */
async function tapStream(page: Page): Promise<void> {
  await page.addInitScript(() => {
    const w = window as unknown as { __streamText: string };
    w.__streamText = '';
    const dec = new TextDecoder();
    const read = ReadableStreamDefaultReader.prototype.read;
    ReadableStreamDefaultReader.prototype.read = async function (this: ReadableStreamDefaultReader<unknown>) {
      const r = await read.call(this);
      if (!r.done && r.value instanceof Uint8Array) w.__streamText += dec.decode(r.value, { stream: true });
      return r;
    } as typeof read;
  });
}
const streamText = (page: Page) => page.evaluate(() => (window as unknown as { __streamText: string }).__streamText);

/** From now on, records every data-state the indicator shows, and keeps the element to compare later. */
const watchIndicator = (page: Page) =>
  page.evaluate(() => {
    const w = window as unknown as { __states: string[]; __indicator: Element };
    const el = document.querySelector('[data-testid="connection-indicator"]')!;
    w.__indicator = el;
    w.__states = [el.getAttribute('data-state') ?? ''];
    new MutationObserver(() => w.__states.push(el.getAttribute('data-state') ?? '')).observe(el, { attributes: true, attributeFilter: ['data-state'] });
  });

// ------------------------------------------------------------------- tests

test.describe('browser prefers Indonesian', () => {
  test.use({ locale: 'id-ID' });

  test('dashboard-i18n › Auto with Indonesian browser', { tag: ['@FR-82'] }, async ({ page, step, scanView, baseURL }, info) => {
    const token = serverToken();
    // A live session, so the crew region shows the canvas (agent cards), not its empty state.
    await postHooks(baseURL!, sessionFor(info, 'auto'), 'session-start', 'pre-tool-use-agent', 'subagent-start');
    await step('WHEN ui.language is auto and the browser prefers id-ID', async () => {
      expect((await serverState(baseURL!, token)).settings.ui.language, 'the server sends "" for auto').toBe('');
      expect(await page.evaluate(() => navigator.languages)).toEqual(['id-ID']);
      await open(page, `/#token=${token}`, 'id');
    });
    await step('THEN the dashboard renders in Bahasa Indonesia, also after the settings arrive', async () => {
      await expectConnected(page, 'id'); // the snapshot, with its settings block, has been applied
      await expectLanguage(page, 'id');
      // Regions with nothing to show have their disclosure; the crew canvas shows the agents and the message
      // stream the brief the live session sent (add-message-stream) instead. The stage pipeline shows its
      // disclosure until the server's OpenSpec poller first answers for this session, then the
      // unavailable notice (FR-25: the scratch project has no openspec folder; add-stage-pipeline-ui).
      for (const k of REGIONS.filter((r) => r !== 'crew' && r !== 'stream' && r !== 'pipeline')) await expect(page.getByRole('button', { name: `${id['empty.more']}: ${id[`${k}.title`]}` })).toBeVisible();
      const pipeline = page.locator('[data-region="pipeline"]');
      await expect(pipeline.getByRole('button', { name: `${id['empty.more']}: ${id['pipeline.title']}` }).or(pipeline.getByText(id['openspec.unavailable']!, { exact: true }))).toBeVisible();
      await expect(page.getByTestId('message-list')).toHaveAccessibleName(id['stream.list']!);
      await expect(page.getByRole('tree', { name: id['crew.tree'], exact: true })).toBeVisible();
      const cards = page.getByTestId('agent-card');
      await expect(cards.first().getByText(id['crew.orchestrator']!, { exact: true })).toBeVisible();
      await expect(cards.first().getByText(id['status.running']!, { exact: true })).toBeVisible();
      expect(await page.evaluate(() => document.title)).toBe(id['app.title']);
      expect(await page.evaluate((k) => localStorage.getItem(k), LANG_KEY), 'nothing is stored until the user chooses').toBeNull();
      await expectFits(page, 'id');
    });
    await step('axe: Bahasa Indonesia', () => scanView('id, auto'));
  });
});

test.describe('browser prefers French', () => {
  test.use({ locale: 'fr-FR' });

  test('dashboard-i18n › Unsupported browser language', { tag: ['@FR-82'] }, async ({ page, step, scanView, baseURL }) => {
    const token = serverToken();
    await step('WHEN ui.language is auto and the browser prefers fr-FR', async () => {
      expect((await serverState(baseURL!, token)).settings.ui.language).toBe('');
      expect(await page.evaluate(() => navigator.languages)).toEqual(['fr-FR']);
      await open(page, `/#token=${token}`, 'en');
    });
    await step('THEN the dashboard renders in English', async () => {
      await expectConnected(page, 'en');
      await expectLanguage(page, 'en');
      expect(await page.evaluate((k) => localStorage.getItem(k), LANG_KEY)).toBeNull();
    });
    await step('axe: English', () => scanView('en, fr browser'));
  });
});

test.describe('browser prefers English', () => {
  test.use({ locale: 'en-US' });

  test('dashboard-i18n › Switch during a live session', { tag: ['@FR-82', '@FR-83'] }, async ({ page, step, scanView, baseURL }, info) => {
    const server = baseURL!;
    const token = serverToken();
    const session = sessionFor(info, 'live');
    const calls: string[] = [];
    page.on('request', (r) => {
      const path = new URL(r.url()).pathname;
      if (path.startsWith('/v1/')) calls.push(path);
    });
    await tapStream(page);
    await postHooks(server, session, 'session-start', 'user-prompt-submit');
    await open(page, `/#token=${token}`, 'en');
    await expectConnected(page, 'en');
    await expectLanguage(page, 'en');
    // Select the orchestrator on the crew canvas: its detail drawer opens over the canvas (ADR-080).
    const orchestrator = page.getByTestId('agent-card').first();
    await expect(orchestrator.getByText(en['crew.orchestrator']!, { exact: true })).toBeVisible();
    await settle(page);
    await orchestrator.click();
    await expect(orchestrator).toHaveAttribute('aria-selected', 'true');
    const detail = page.getByTestId('agent-detail');
    await expect(detail).toHaveAccessibleName(en['crew.orchestrator']!);
    await expect(detail.getByText(en['detail.role']!, { exact: true })).toBeVisible();
    await page.evaluate(() => ((window as unknown as { marker: string }).marker = 'same document'));
    await watchIndicator(page);
    const callsBefore = calls.length;
    const before = (await serverState(server, token)).cursor;
    let streamedBefore = 0;
    // At 560 px or less the drawer is a modal sheet (agent-detail-drawer, ADR-080): the header, and the switcher in it,
    // are inert behind it, so the viewer closes the sheet, switches, and opens the card again. Wide, the non-modal
    // drawer stays open across the switch (checked below).
    const sheet = (await detail.getAttribute('data-mode')) === 'sheet';
    const closeSheet = async (): Promise<void> => {
      if (!sheet) return;
      await page.keyboard.press('Escape');
      await expect(detail).toHaveCount(0);
    };
    const reopen = async (): Promise<void> => {
      if (!sheet) return;
      await orchestrator.click();
      await expect(detail).toBeVisible();
    };

    await step('WHEN the user switches from English to Bahasa Indonesia while events are streaming', async () => {
      await closeSheet();
      streamedBefore = (await streamText(page)).length;
      const feed = (async () => {
        for (const name of ['pre-tool-use-agent', 'subagent-start', 'pre-tool-use-bash-subagent', 'post-tool-use-bash-subagent']) {
          await postHooks(server, session, name);
          await new Promise((r) => setTimeout(r, 150));
        }
      })();
      await option(page, 'id').click();
      await feed;
    });

    await step('THEN all visible text changes language, the connection indicator stays connected, and the stream keeps delivering', async () => {
      await expectLanguage(page, 'id');
      await reopen();
      // The selected agent: its card and the open detail panel change language, and the selection stays.
      await expect(orchestrator, 'the selection stays').toHaveAttribute('aria-selected', 'true');
      await expect(orchestrator.getByText(id['crew.orchestrator']!, { exact: true })).toBeVisible();
      await expect(orchestrator.getByText(id['status.running']!, { exact: true })).toBeVisible();
      await expect(detail, 'the panel stays open').toBeVisible();
      await expect(detail).toHaveAccessibleName(id['crew.orchestrator']!);
      await expect(detail.getByText(id['detail.role']!, { exact: true })).toBeVisible();
      await expect(detail.getByRole('button', { name: id['detail.close']!, exact: true })).toBeVisible();
      await expect(detail.getByText(en['detail.role']!, { exact: true }), 'no English left in the panel').toHaveCount(0);
      // An agent that started while switching shows up in Indonesian, too.
      await expect(page.getByTestId('agent-card')).toHaveCount(2);
      expect(await page.evaluate(() => (window as unknown as { marker?: string }).marker), 'no reload').toBe('same document');
      await expectConnected(page, 'id');
      const seen = await page.evaluate(() => {
        const w = window as unknown as { __states: string[]; __indicator: Element };
        return { states: w.__states, same: document.querySelector('[data-testid="connection-indicator"]') === w.__indicator };
      });
      expect(seen.states, 'the indicator never left Connected').toEqual(['connected']);
      expect(seen.same, 'the indicator element was not replaced').toBe(true);
      // Every event posted after the switch arrives on the same stream connection.
      let last = before;
      await expect
        .poll(
          async () => {
            last = (await serverState(server, token)).cursor;
            return last !== before && (await streamText(page)).slice(streamedBefore).includes(`id: ${last}\n`);
          },
          { timeout: 15_000, message: 'the newest event reached the page on the open stream' },
        )
        .toBe(true);
      expect(calls.slice(callsBefore), 'no new /v1/state or /v1/stream request: the stream was not reopened').toEqual([]);
      await expectFits(page, 'id');
    });
    await step('axe: Bahasa Indonesia, live, detail open', () => scanView('id, live after switch'));

    await step('AND switching back restores English on the same connection', async () => {
      await closeSheet();
      await option(page, 'en').click();
      await expectLanguage(page, 'en');
      await expectConnected(page, 'en');
      await reopen();
      await expect(orchestrator).toHaveAttribute('aria-selected', 'true');
      await expect(detail).toHaveAccessibleName(en['crew.orchestrator']!);
      await expect(detail.getByText(en['detail.role']!, { exact: true })).toBeVisible();
      expect(calls.slice(callsBefore)).toEqual([]);
    });
    await step('axe: English, live, detail open', () => scanView('en, live after switch back'));
  });

  test('dashboard-i18n › Choice remembered', { tag: ['@FR-82'] }, async ({ page, step, scanView }) => {
    const token = serverToken();
    await open(page, `/#token=${token}`, 'en');
    await step('WHEN the user reloads the dashboard after choosing Bahasa Indonesia', async () => {
      await option(page, 'id').click();
      await expectLanguage(page, 'id');
      expect(await page.evaluate((k) => localStorage.getItem(k), LANG_KEY)).toBe('id');
      await page.reload();
    });
    await step('THEN the dashboard opens in Bahasa Indonesia', async () => {
      await expect(page.getByRole('heading', { level: 2, name: id['inbox.title'], exact: true })).toBeVisible();
      await settle(page);
      await expectLanguage(page, 'id');
      // The reload dropped the token (SEC-02), so the indicator's instruction shows too, in Indonesian.
      await expect(page.getByText(id['conn.hint.no-token']!, { exact: true })).toBeVisible();
      await expectFits(page, 'id');
    });
    await step('axe: Bahasa Indonesia after reload', () => scanView('id, reloaded'));
  });

  test('dashboard-i18n › Switch with the keyboard', { tag: ['@FR-82', '@FR-84', '@NFR-09'] }, async ({ page, step, scanView }) => {
    await open(page, `/#token=${serverToken()}`, 'en');
    await expectConnected(page, 'en');
    await step('WHEN the user tabs to the switcher and selects Bahasa Indonesia with the keyboard', async () => {
      expect(await page.evaluate(() => document.activeElement === document.body), 'focus starts at the top').toBe(true);
      await page.keyboard.press('Tab');
      await expect(indicator(page), 'the first stop is the connection indicator').toBeFocused();
      await page.keyboard.press('Tab');
      await expect(option(page, 'en')).toBeFocused();
      await page.keyboard.press('Tab');
      await expect(option(page, 'id')).toBeFocused();
      await page.keyboard.press('Enter');
    });
    await step('THEN the UI changes language, focus stays on the switcher with a visible focus ring, and the live region announces the change', async () => {
      await expectLanguage(page, 'id');
      await expect(option(page, 'id')).toBeFocused();
      const ring = await option(page, 'id').evaluate((el) => {
        const cs = getComputedStyle(el);
        return { visible: el.matches(':focus-visible'), style: cs.outlineStyle, width: parseFloat(cs.outlineWidth) };
      });
      expect(ring.visible).toBe(true);
      expect(ring.style).not.toBe('none');
      expect(ring.width).toBeGreaterThanOrEqual(2);
      const live = group(page).getByRole('status');
      await expect(live).toHaveAttribute('aria-live', 'polite');
      await expect(live).toHaveText(fill(id['lang.announce']!, { language: id['lang.name.id']! }));
    });
    await step('axe: after keyboard switch', () => scanView('id, keyboard'));
    await step('AND Space on EN switches back and announces it in English', async () => {
      await page.keyboard.press('Shift+Tab');
      await expect(option(page, 'en')).toBeFocused();
      await page.keyboard.press('Space');
      await expectLanguage(page, 'en');
      await expect(option(page, 'en')).toBeFocused();
      await expect(group(page).getByRole('status')).toHaveText(fill(en['lang.announce']!, { language: en['lang.name.en']! }));
    });
  });

  test('dashboard-i18n › Initial language from configuration: ui.language id', { tag: ['@FR-82'] }, async ({ page, step, scanView }, info) => {
    // A server of its own whose project config sets ui.language (TRD §7.3).
    const dir = join(OUT, `configured-${info.project.name}`);
    rmSync(dir, { recursive: true, force: true });
    mkdirSync(join(dir, `.${NAME}`), { recursive: true, mode: 0o700 });
    writeFileSync(join(dir, `.${NAME}`, 'config.yaml'), 'ui:\n  language: id\n', { mode: 0o600 });
    const run = join(dir, `.${NAME}`, 'run');
    try {
      const up = cli(['serve', '--port', '0', '--detach', '--quiet'], dir);
      expect(up.status, up.stdout + up.stderr).toBe(0);
      const { port } = JSON.parse(readFileSync(join(run, 'server.json'), 'utf8')) as { port: number };
      expect(port).not.toBe(4777);
      const base = `http://127.0.0.1:${port}`;
      const token = serverToken(run);

      await step('WHEN ui.language is id and the browser prefers en-US', async () => {
        expect((await serverState(base, token)).settings.ui.language).toBe('id');
        expect(await page.evaluate(() => navigator.languages)).toEqual(['en-US']);
        const res = await page.goto(`${base}/#token=${token}`);
        expect(res?.status()).toBe(200);
      });
      await step('THEN the dashboard renders in Bahasa Indonesia once the settings arrive', async () => {
        await expectConnected(page, 'id');
        await expectLanguage(page, 'id');
        expect(await page.evaluate((k) => localStorage.getItem(k), LANG_KEY), 'the setting is not stored as a choice').toBeNull();
        await expectFits(page, 'id');
      });
      await step('axe: Bahasa Indonesia from ui.language', () => scanView('id, configured'));
      await step('AND a choice made in this browser wins over ui.language on the next load', async () => {
        await option(page, 'en').click();
        await page.goto('about:blank'); // a new document, not a fragment change on the open one
        await page.goto(`${base}/#token=${token}`);
        await expectConnected(page, 'en'); // the settings (id) have arrived again
        await expectLanguage(page, 'en');
      });
    } finally {
      const stop = cli(['stop'], dir);
      if (existsSync(join(run, 'server.json'))) throw new Error(`server in ${dir} still running after stop: ${stop.stdout}${stop.stderr}`);
    }
  });
});
