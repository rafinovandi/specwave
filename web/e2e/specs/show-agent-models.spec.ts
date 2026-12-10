// Browser check for OpenSpec change show-agent-models (crew-canvas and
// demo-session deltas; FR-30, FR-35, FR-73, FR-82, FR-84, SEC-09) against the
// real binary: `specwave demo` and three `specwave replay` servers on a clean
// machine (global setup show-agent-models.setup.ts: `--port 0`, never 4777, a
// scratch project directory that must stay empty). One test per scenario the
// browser can show, titled "<capability> › <scenario>" as in
// openspec/changes/show-agent-models/specs/; each WHEN/THEN is a step with a
// full-page screenshot, and every view has an axe scan with no serious or
// critical finding. Every non-loopback request is blocked and fails the run
// (NFR-10).
//
// Data: the bundled demo (every agent named by the context meter's readings,
// design D5), two generated recordings with the delta spec's own model ids
// (support/model-recordings.ts), and the golden session agent-models (task
// 4.1). A WHEN step reads its condition from the recording and from the
// serving binary's GET /v1/state, the Go fold of the same bytes. Expected card
// labels are literals from the delta spec ("Claude Opus", "Claude Sonnet",
// "Claude Haiku"), never computed by the code under test
// (web/src/components/model-label.ts).
//
// Not in e2e:
// - crew-canvas "Six-way fan-out" and "Open by keyboard", demo-session "Demo
//   content is complete": unchanged scenarios of the modified requirements,
//   already browser checks in add-crew-canvas.spec.ts and
//   add-demo-session.spec.ts; the stage 4 regression runs those titles with
//   --grep (tasks 7.4), after "Six-way fan-out" learned the family label.
// - context-metering (model on each reading, model-change reading, adopted
//   tails, lifecycle): no view of its own; what reaches the card is checked
//   here through the demo's readings. Go: internal/enrich/transcript
//   TestReadingCarriesModel, TestModelSwitchEmitsOnce, TestAdoptTail;
//   internal/api TestOrchestratorModelWithoutSessionStart,
//   TestMeterModelFromFixtures, TestAdoptFailOpen_NFR05.
// - claude-code-adapter (transcript_path on prompt and turn-end notes, the
//   hook response unchanged): a hook payload and response. Go:
//   internal/adapter/claudecode TestPromptAndStopNotesNameTranscript;
//   cmd/specwave TestBinaryAdoptingHooksFailOpen_NFR05.
// - state-projection (the latest event naming a model wins, old logs, parity):
//   Go internal/project TestGoldenSessions/agent-models,
//   TestAgentModelsGolden_FR30, TestGoldenAgentModelIsLatestNamed_FR30;
//   web/src/state/parity.test.ts.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page } from '@playwright/test';
import { createReplay, loadRecording } from '../../src/state/replay';
import { createStore } from '../../src/state/store';
import { expect, test } from '../support/fixtures';
import { FAMILY, FAMILY_SESSION, MARKUP, MARKUP_SESSION, OPUS_ID } from '../support/model-recordings';
import { readEvents, SESSIONS } from '../support/replay';
import { repoRoot } from '../support/server';

// ------------------------------------------------------------------ catalogs

type Lang = 'en' | 'id';
type Catalog = Record<string, string>;
const load = (lang: Lang): Catalog => JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', `${lang}.json`), 'utf8')) as Catalog;
const catalogs: Record<Lang, Catalog> = { en: load('en'), id: load('id') };
const word = (lang: Lang, k: string): string => {
  const v = catalogs[lang][k];
  if (v === undefined) throw new Error(`missing i18n key ${k} in ${lang}`);
  return v;
};
const msg = (k: string): string => word('en', k);

// The card labels the delta spec names (crew-canvas › Family labels), as literals.
const OPUS = 'Claude Opus';
const SONNET = 'Claude Sonnet';
const HAIKU = 'Claude Haiku';
/** The bundled demo's model ids (design D5) and the label each card must read. */
const DEMO_LABELS: Record<string, string> = {
  'claude-opus-5-5': OPUS,
  'claude-sonnet-4-5-20250929': SONNET,
  'claude-haiku-4-5-20251001': HAIKU,
};
/** True when the id has the family word as one of its alphanumeric tokens (a fact about the data, not the view). */
const names = (id: string, family: string): boolean => id.toLowerCase().split(/[^a-z0-9]+/).includes(family);

// ------------------------------------------------------------------- servers

type Name = 'DEMO' | 'FAMILY' | 'MARKUP' | 'MODELS';

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; run through e2e/playwright.show-agent-models.config.ts`);
  return v;
}
const server = (n: Name) => ({ base: env(`SW_E2E_SAM_${n}_BASE`), token: env(`SW_E2E_SAM_${n}_TOKEN`) });

/** The file each server plays: the demo binary embeds testdata/sessions/demo.events.jsonl (TestEmbeddedLogEqualsGoldenLog). */
const FILES: Record<Name, () => string> = {
  DEMO: () => join(SESSIONS, 'demo.events.jsonl'),
  FAMILY: () => join(env('SW_E2E_SAM_RECORDINGS'), 'family-labels.events.jsonl'),
  MARKUP: () => join(env('SW_E2E_SAM_RECORDINGS'), 'markup-model.events.jsonl'),
  MODELS: () => join(SESSIONS, 'agent-models.events.jsonl'),
};
type Ev = ReturnType<typeof readEvents>[number] & { session_id?: string; agent?: { id: string; model?: string } };
const recording = (n: Name): Ev[] => readEvents(FILES[n]()) as Ev[];

interface AgentState {
  id: string;
  type: string;
  model: string;
  status: string;
  parent_id: string;
}
interface ServerState {
  session: { id: string };
  agents: Record<string, AgentState>;
}

/** GET /v1/state of a server: the Go fold of its whole recording. */
async function serverState(n: Name): Promise<ServerState> {
  const s = server(n);
  const res = await fetch(`${s.base}/v1/state`, { headers: { authorization: `Bearer ${s.token}` } });
  expect(res.status, `GET /v1/state (${n})`).toBe(200);
  return (await res.json()) as ServerState;
}

// ---------------------------------------------------------------------- page

const controls = (page: Page) => page.getByTestId('replay-controls');
const positionText = (page: Page) => page.getByTestId('replay-position');
const scrubber = (page: Page) => page.getByTestId('replay-scrubber');
const cards = (page: Page) => page.getByTestId('agent-card');
const card = (page: Page, agent: string) => page.locator(`[data-testid="agent-card"][data-agent="${agent}"]`);
/** The card's model line (AgentCard.tsx): absent when the model is empty. */
const modelLine = (c: Locator) => c.locator('.sw-agent__meta');
const panel = (page: Page) => page.getByTestId('agent-detail');
const pos = (k: number, n: number, lang: Lang = 'en'): string => `${word(lang, 'replay.event')} ${k} ${word(lang, 'replay.of')} ${n}`;

/** Opens a server's dashboard link at `speed` and waits for its replay controls; returns the recording's length. */
async function open(page: Page, n: Name, speed = 1): Promise<number> {
  const s = server(n);
  const total = recording(n).length;
  const res = await page.goto(`${s.base}/#token=${s.token}&replay=${speed}`);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await expect(controls(page), 'replay controls (the recording loaded)').toBeVisible({ timeout: 20_000 });
  await expect(scrubber(page)).not.toHaveAttribute('max', '0');
  return total;
}

/** Waits until every event is applied: "Event n of n", Ended. */
async function waitEnded(page: Page, total: number, timeout = 20_000, lang: Lang = 'en'): Promise<void> {
  await expect(positionText(page)).toHaveText(pos(total, total, lang), { timeout });
  await expect(controls(page)).toHaveAttribute('data-state', 'ended');
}

/** Moves to the end with the scrubber's End key (FR-84): every event applied at once. */
async function jumpToEnd(page: Page, total: number): Promise<void> {
  await scrubber(page).focus();
  await page.keyboard.press('End');
  await waitEnded(page, total, 5_000);
}

/** Opens a recording and waits for it to play to its end. */
async function openEnded(page: Page, n: Name): Promise<number> {
  const total = await open(page, n);
  await waitEnded(page, total);
  return total;
}

async function chooseLanguage(page: Page, lang: Lang): Promise<void> {
  const button = page.getByRole('button', { name: `${word(lang, `lang.code.${lang}`)}: ${word(lang, `lang.name.${lang}`)}` });
  await button.click();
  await expect(button).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('html')).toHaveAttribute('lang', lang);
}

/** What a model line holds: its text, its markup, and how many elements are inside it. */
async function lineOf(c: Locator): Promise<{ text: string; html: string; children: number }> {
  return modelLine(c).evaluate((el) => ({ text: el.textContent ?? '', html: el.innerHTML, children: el.childElementCount }));
}

/** The detail panel's rows, label → text. */
async function detailRows(page: Page): Promise<Record<string, string>> {
  return panel(page).evaluate((el) => {
    const out: Record<string, string> = {};
    for (const dt of el.querySelectorAll('dl > dt')) {
      const dd = dt.nextElementSibling;
      out[dt.textContent?.trim() ?? ''] = (dd?.textContent ?? '').replace(/\s+/g, ' ').trim();
    }
    return out;
  });
}

/** Tab from the top of the page until a card of the crew tree has focus (the tree is one tab stop). */
async function tabIntoTree(page: Page): Promise<void> {
  await page.locator('body').focus();
  for (let i = 0; i < 80; i++) {
    await page.keyboard.press('Tab');
    if (await page.evaluate(() => document.activeElement?.getAttribute('role') === 'treeitem')) return;
  }
  throw new Error('Tab never reached the crew tree');
}
const focusedKey = (page: Page) => page.evaluate(() => (document.activeElement as HTMLElement | null)?.dataset.key ?? null);
async function arrowTo(page: Page, target: string, max = 40): Promise<void> {
  for (let i = 0; i < max && (await focusedKey(page)) !== target; i++) await page.keyboard.press('ArrowDown');
  expect(await focusedKey(page), `focus reached ${target} with ArrowDown`).toBe(target);
}

// --------------------------------------------------------------------- tests

test('crew-canvas › Family labels', { tag: ['@FR-30'] }, async ({ page, step, scanView }) => {
  const want: Record<keyof typeof FAMILY, string> = { main: OPUS, a1: SONNET, a2: HAIKU, a3: SONNET };

  await step(`WHEN the projection holds main with model ${FAMILY.main.model}, a1 with ${FAMILY.a1.model}, a2 with ${FAMILY.a2.model}, and a3 with ${FAMILY.a3.model}`, async () => {
    const events = recording('FAMILY');
    expect(events.every((e) => e.session_id === FAMILY_SESSION), 'one recorded session').toBe(true);
    const st = await serverState('FAMILY');
    expect(Object.keys(st.agents).sort()).toEqual(['a1', 'a2', 'a3', 'main']);
    for (const id of Object.keys(FAMILY) as (keyof typeof FAMILY)[]) expect(st.agents[id]?.model, `model of ${id}`).toBe(FAMILY[id].model);
    await openEnded(page, 'FAMILY');
    await expect(cards(page)).toHaveCount(4);
  });

  await step(`THEN their cards read "${OPUS}", "${SONNET}", "${HAIKU}", and "${SONNET}"`, async () => {
    for (const id of Object.keys(FAMILY) as (keyof typeof FAMILY)[]) {
      const c = card(page, id);
      await expect(modelLine(c), `model line of ${id}`).toHaveText(want[id]);
      const line = await lineOf(c);
      expect(line, `${id}: the label is one text node`).toEqual({ text: want[id], html: want[id], children: 0 });
      // The card names the family only; the exact id stays in the detail panel (D4).
      expect(await c.textContent(), `${id}: the card does not show the exact id`).not.toContain(FAMILY[id].model);
    }
  });
  await scanView('family labels (en)');

  await step('AND the bundled demo shows its agents the same way: the orchestrator "Claude Opus", the Sonnet sub-agents "Claude Sonnet", the docs writer "Claude Haiku"', async () => {
    const st = await serverState('DEMO');
    await jumpToEnd(page, await open(page, 'DEMO', 8));
    await expect(cards(page)).toHaveCount(Object.keys(st.agents).length);
    const seen = new Set<string>();
    for (const a of Object.values(st.agents)) {
      const label = DEMO_LABELS[a.model];
      expect(label, `the demo's model ${a.model} (${a.id}) is one of the families this test knows`).toBeDefined();
      await expect(modelLine(card(page, a.id)), `model line of ${a.id} (${a.type || 'orchestrator'})`).toHaveText(label!);
      seen.add(label!);
    }
    expect([...seen].sort(), 'the demo shows three families').toEqual([HAIKU, OPUS, SONNET]);
  });
  await scanView('demo ended: family labels');
});

test('crew-canvas › Unknown model id shown as text', { tag: ['@SEC-09', '@FR-30'] }, async ({ page, step, scanView }) => {
  await step(`WHEN an agent's model is ${MARKUP.model}`, async () => {
    const events = recording('MARKUP');
    expect(events.every((e) => e.session_id === MARKUP_SESSION), 'one recorded session').toBe(true);
    expect(events.some((e) => e.agent?.id === MARKUP.id && e.agent.model === MARKUP.model), 'the recording names the markup id').toBe(true);
    const st = await serverState('MARKUP');
    expect(st.agents[MARKUP.id]?.model, 'the projection keeps the id verbatim').toBe(MARKUP.model);
    expect(st.agents.main?.model).toBe(OPUS_ID);
    await openEnded(page, 'MARKUP');
  });

  await step(`THEN its card shows the characters ${MARKUP.model} literally and no element is created`, async () => {
    const c = card(page, MARKUP.id);
    await expect(modelLine(c)).toHaveText(MARKUP.model);
    expect(await lineOf(c), 'one text node, the markup escaped').toEqual({ text: MARKUP.model, html: '&lt;b&gt;custom-model&lt;/b&gt;', children: 0 });
    await expect(c.locator('b'), 'no <b> inside the card').toHaveCount(0);
    await expect(page.locator('b', { hasText: 'custom-model' }), 'no <b> made from the id anywhere on the page').toHaveCount(0);
    // The markup id has no family word, so it is shown unchanged; beside it the orchestrator's Opus id still reads as its family.
    await expect(modelLine(card(page, 'main'))).toHaveText(OPUS);
  });
  await scanView('markup model id on a card');

  await step('AND its detail panel shows the same characters as text in the Model row', async () => {
    await card(page, MARKUP.id).click();
    await expect(panel(page)).toHaveAttribute('data-agent', MARKUP.id);
    expect((await detailRows(page))[msg('detail.model')]).toBe(MARKUP.model);
    const dd = await panel(page).evaluate((el, label) => {
      const dt = [...el.querySelectorAll('dl > dt')].find((d) => d.textContent?.trim() === label);
      const v = dt?.nextElementSibling;
      return { html: v?.innerHTML ?? '', children: v?.childElementCount ?? -1 };
    }, msg('detail.model'));
    expect(dd, 'the Model row is one text node').toEqual({ html: '&lt;b&gt;custom-model&lt;/b&gt;', children: 0 });
    await expect(panel(page).locator('b')).toHaveCount(0);
  });
  await scanView('markup model id in the detail panel');
});

test('crew-canvas › No model', { tag: ['@FR-30', '@FR-85'] }, async ({ page, step, scanView }) => {
  const id = 'a2';

  await step("WHEN an agent's model is empty: a2 of the golden session agent-models, whose only reading names no model (the old shape)", async () => {
    const events = recording('MODELS');
    const own = events.filter((e) => e.agent?.id === id);
    expect(own.map((e) => e.kind), 'a2 is spawned and has one reading').toEqual(['agent.spawn', 'usage.tokens']);
    expect(own.every((e) => (e.agent?.model ?? '') === ''), 'no event of a2 names a model').toBe(true);
    const st = await serverState('MODELS');
    expect(st.agents[id], 'projection of a2').toMatchObject({ model: '', status: 'running', type: 'test-engineer' });
    await openEnded(page, 'MODELS');
  });

  await step('THEN its card has no model line', async () => {
    const c = card(page, id);
    await expect(c).toBeVisible();
    await expect(c.locator('.sw-agent__name')).toHaveText('test-engineer');
    await expect(modelLine(c)).toHaveCount(0);
    // The cards beside it that do have a model keep their line: the orchestrator's Sonnet, and the a1/a3 run group shows a3's Haiku.
    await expect(modelLine(card(page, 'main'))).toHaveText(SONNET);
    await expect(modelLine(card(page, 'a3'))).toHaveText(HAIKU);
  });

  await step('AND its status word and icon are shown as before', async () => {
    const badge = card(page, id).getByTestId('status-badge');
    await expect(badge).toHaveAttribute('data-status', 'running');
    await expect(badge).toContainText(msg('status.running'));
    await expect(badge.locator('svg.sw-icon')).toBeVisible();
    await expect(card(page, id)).toHaveAttribute('data-status', 'running');
  });
  await scanView('card with no model');

  await step('AND its detail panel reads Unknown in the Model row', async () => {
    await card(page, id).click();
    await expect(panel(page)).toHaveAttribute('data-agent', id);
    expect((await detailRows(page))[msg('detail.model')]).toBe(msg('detail.modelUnknown'));
  });
  await scanView('detail panel with no model');
});

test('crew-canvas › Label in both languages', { tag: ['@FR-82', '@FR-30'] }, async ({ page, step, scanView }) => {
  await step('WHEN the user switches the dashboard language from English to Bahasa Indonesia', async () => {
    const st = await serverState('FAMILY');
    expect(st.agents.main?.model).toBe('claude-opus-4-5-20251101');
    const total = await openEnded(page, 'FAMILY');
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
    await expect(card(page, 'main').locator('.sw-agent__name')).toHaveText(word('en', 'crew.orchestrator'));
    await expect(modelLine(card(page, 'main'))).toHaveText(OPUS);
    await chooseLanguage(page, 'id');
    // The switch took: the card's own words are now Indonesian.
    await expect(card(page, 'main').locator('.sw-agent__name')).toHaveText(word('id', 'crew.orchestrator'));
    await expect(card(page, 'main').getByTestId('status-badge')).toContainText(word('id', 'status.running'));
    await expect(positionText(page)).toHaveText(pos(total, total, 'id'));
  });

  await step('THEN a card with model claude-opus-4-5-20251101 still reads "Claude Opus"', async () => {
    await expect(modelLine(card(page, 'main'))).toHaveText(OPUS);
    // The other family labels are product names too, the same in both languages.
    await expect(modelLine(card(page, 'a1'))).toHaveText(SONNET);
    await expect(modelLine(card(page, 'a2'))).toHaveText(HAIKU);
    await expect(modelLine(card(page, 'a3'))).toHaveText(SONNET);
  });
  await scanView('family labels (id)');
});

test('crew-canvas › Exact model id', { tag: ['@FR-35', '@FR-30', '@FR-84'] }, async ({ page, step, scanView }) => {
  const SONNET_ID = 'claude-sonnet-4-5-20250929';
  let agent = '';
  let key = '';

  await step(`WHEN the detail panel opens for a card that reads "Claude Sonnet" and whose model is ${SONNET_ID}: the demo's backend engineer, opened with Enter`, async () => {
    const st = await serverState('DEMO');
    const a = Object.values(st.agents).find((x) => x.type === 'backend-engineer');
    expect(a, 'the demo has a backend engineer').toBeDefined();
    expect(a!.model).toBe(SONNET_ID);
    agent = a!.id;
    await jumpToEnd(page, await open(page, 'DEMO', 8));
    const c = card(page, agent);
    await expect(modelLine(c)).toHaveText(SONNET);
    key = (await c.getAttribute('data-key')) ?? '';
    await tabIntoTree(page);
    await page.keyboard.press('Home'); // the first card of the tree, then down to the backend engineer
    await arrowTo(page, key);
    await expect(c).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', agent);
    await expect(panel(page)).toBeFocused();
  });

  await step(`THEN the panel's Model row shows ${SONNET_ID}`, async () => {
    const rows = await detailRows(page);
    expect(rows[msg('detail.role')]).toBe('backend-engineer');
    expect(rows[msg('detail.model')], 'the exact id, not the label').toBe(SONNET_ID);
  });
  await scanView('detail panel: exact model id');

  await step('AND Escape closes it and returns focus to the card', async () => {
    await page.keyboard.press('Escape');
    await expect(panel(page)).toHaveCount(0);
    await expect(page.locator(`[data-testid="agent-card"][data-key="${key}"]`)).toBeFocused();
  });
});

test('demo-session › Demo agents have models', { tag: ['@FR-73', '@FR-30'] }, async ({ page, step, scanView }, info) => {
  let st: ServerState | undefined;
  let folded: ServerState | undefined;

  await step('WHEN the bundled demo log is folded into a projection: `specwave demo` plays it to its end (8x), the server folds it (GET /v1/state), and the stream the page reads is folded by the same driver and reducer', async () => {
    const total = await open(page, 'DEMO', 8);
    await waitEnded(page, total, 60_000);
    st = await serverState('DEMO');
    const s = server('DEMO');
    const events = await loadRecording({ token: s.token, baseUrl: s.base });
    expect(events.length, 'the stream sends every event of the bundled log').toBe(total);
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    createReplay({ store, events, speed: 8 }).seek(events.length);
    folded = JSON.parse(JSON.stringify(store.getState())) as ServerState;
    const models = Object.fromEntries(Object.values(st.agents).map((a) => [a.id, `${a.type || 'orchestrator'}: ${a.model}`]));
    await info.attach('demo agents and models (GET /v1/state)', { body: JSON.stringify(models, null, 2), contentType: 'application/json' });
  });

  await step('THEN every agent has a non-empty model: in the projection and on every card', async () => {
    const agents = Object.values(st!.agents);
    expect(agents.length, 'the orchestrator and five sub-agents').toBe(6);
    for (const a of agents) {
      expect(a.model, `model of ${a.id} (GET /v1/state)`).not.toBe('');
      expect(folded!.agents[a.id]?.model, `model of ${a.id} (the reducer's fold)`).toBe(a.model);
    }
    await expect(cards(page)).toHaveCount(6);
    for (const c of await cards(page).all()) {
      await expect(modelLine(c), `model line of ${await c.getAttribute('data-agent')}`).toHaveCount(1);
      await expect(modelLine(c)).not.toHaveText('');
    }
  });

  await step("THEN the orchestrator's names the Opus family", async () => {
    expect(names(st!.agents.main!.model, 'opus'), `main's model ${st!.agents.main!.model}`).toBe(true);
    await expect(modelLine(card(page, 'main'))).toHaveText(OPUS);
  });

  await step("AND at least one sub-agent's names another family", async () => {
    const subs = Object.values(st!.agents).filter((a) => a.id !== 'main');
    const other = subs.filter((a) => !names(a.model, 'opus') && (names(a.model, 'sonnet') || names(a.model, 'haiku')));
    expect(other.length, 'sub-agents of another family (GET /v1/state)').toBeGreaterThanOrEqual(1);
    let shown = 0;
    for (const a of subs) {
      const text = (await modelLine(card(page, a.id)).textContent()) ?? '';
      if (text === SONNET || text === HAIKU) shown += 1;
    }
    expect(shown, 'sub-agent cards that read "Claude Sonnet" or "Claude Haiku"').toBeGreaterThanOrEqual(1);
    expect(shown).toBe(other.length);
  });
  await scanView('demo ended: every agent has a model');
});
