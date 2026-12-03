// Browser check for the worktree-labels capability (OpenSpec change
// add-worktree-labels, FR-75, FR-84, FR-85, SEC-09) against the real
// `specwave replay` (global setup: one server per recording, `--port 0`, a
// scratch project dir that must stay empty). One test per scenario the browser
// can show, titled "worktree-labels › <scenario>" as in
// openspec/changes/add-worktree-labels/specs/worktree-labels/spec.md; each
// WHEN/THEN is a step with a full-page screenshot, and every view has an axe
// scan. Every non-loopback request is blocked and fails the run (NFR-10).
//
// Recordings: the golden sessions worktree-six (six backend-engineer
// sub-agents in six worktrees, the recorded Claude Code 2.1.334 shape) and
// worktree-rules (every attribution rule), plus two generated ones
// (support/worktree-recordings.ts): the delta spec's own example paths, and
// six parallel agents of six roles, three with a reported branch. A WHEN step
// reads its condition from the recording and the replay server's GET
// /v1/state; a scenario that needs a moment inside a recording scrubs to it
// with the keyboard. Expected short forms are literals from the design's
// shortening rule (at most 24 code points whole, else "…" + separator + the
// last element), never computed by the code under test.
//
// Not in e2e (no browser surface):
// - "Claude Code worktree payload" (FR-13, ADR-030): what the log records.
//   Go: TestWorktreeHooksStayUnknown (internal/adapter/claudecode, the three
//   recorded payloads, capture on and off) and TestHookWorktreeSeam
//   (internal/api, real handler and pipeline: two unknown_event notes, no
//   worktree.* event); stage 4 seam against the real binary (tasks 5.3).
// - "Observational response" (NFR-05): a hook response. TestHookWorktreeSeam
//   (every answer 200 {}), plugin hooks_test.go (neither hook registered),
//   claudecode.ResponseAllowed; stage 4 seam (tasks 5.3).
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import type { Locator, Page, TestInfo } from '@playwright/test';
import { expect, test } from '../support/fixtures';
import { readEvents, SESSIONS } from '../support/replay';
import { repoRoot } from '../support/server';
import {
  EXAMPLES,
  EXAMPLES_FINISHED_STOP_EVENT,
  EXAMPLES_FROM_CWD_EVENT,
  EXAMPLES_REMOVE_EVENT,
  EXAMPLES_ROOT,
  ROLES,
} from '../support/worktree-recordings';

// ------------------------------------------------------------------ catalogue

type Catalogue = Record<string, string>;
const catalogues: Record<'en' | 'id', Catalogue> = {
  en: JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'en.json'), 'utf8')) as Catalogue,
  id: JSON.parse(readFileSync(join(repoRoot, 'web', 'src', 'i18n', 'id.json'), 'utf8')) as Catalogue,
};

interface Words {
  lang: 'en' | 'id';
  msg(k: string): string;
  fill(k: string, vars: Record<string, string | number>): string;
}

/** The catalogue of the project's locale (en-US, or id-ID for the *-id projects). */
function words(info: TestInfo): Words {
  const lang = String(info.project.use.locale ?? 'en-US').startsWith('id') ? 'id' : 'en';
  const msg = (k: string): string => {
    const v = catalogues[lang][k];
    if (v === undefined) throw new Error(`missing i18n key ${k} in ${lang}`);
    return v;
  };
  const fill = (k: string, vars: Record<string, string | number>): string =>
    msg(k).replace(/\{(\w+)\}/g, (m, n: string) => (Object.hasOwn(vars, n) ? String(vars[n]) : m));
  return { lang, msg, fill };
}

// -------------------------------------------------------------------- servers

type Rec = 'SIX' | 'RULES' | 'EXAMPLES' | 'ROLES';

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; run through e2e/playwright.add-worktree-labels.config.ts`);
  return v;
}
const server = (r: Rec) => ({ base: env(`SW_E2E_WT_${r}_BASE`), token: env(`SW_E2E_WT_${r}_TOKEN`), speed: env(`SW_E2E_WT_${r}_SPEED`) });

const FILES: Record<Rec, () => string> = {
  SIX: () => join(SESSIONS, 'worktree-six.events.jsonl'),
  RULES: () => join(SESSIONS, 'worktree-rules.events.jsonl'),
  EXAMPLES: () => join(env('SW_E2E_WT_RECORDINGS'), 'worktree-examples.events.jsonl'),
  ROLES: () => join(env('SW_E2E_WT_RECORDINGS'), 'worktree-six-roles.events.jsonl'),
};
type Ev = ReturnType<typeof readEvents>[number] & { agent?: { id: string } };
const recording = (r: Rec): Ev[] => readEvents(FILES[r]()) as Ev[];

interface AgentState {
  id: string;
  type: string;
  status: string;
  worktree: string;
  branch: string;
  worktree_source: string;
  worktree_removed: boolean;
}
interface ServerState {
  session: { cwd: string };
  agents: Record<string, AgentState>;
}

/** GET /v1/state of a replay server: the fold of its whole recording. */
async function serverState(r: Rec): Promise<ServerState> {
  const s = server(r);
  const res = await fetch(`${s.base}/v1/state`, { headers: { authorization: `Bearer ${s.token}` } });
  expect(res.status, `GET /v1/state (${r})`).toBe(200);
  return (await res.json()) as ServerState;
}

// ----------------------------------------------------------------------- page

const controls = (page: Page) => page.getByTestId('replay-controls');
const positionText = (page: Page) => page.getByTestId('replay-position');
const scrubber = (page: Page) => page.getByTestId('replay-scrubber');
const card = (page: Page, key: string) => page.locator(`[data-testid="agent-card"][data-key="${key}"]`);
const label = (c: Locator) => c.getByTestId('agent-worktree');
const shortPath = (c: Locator) => label(c).locator('.sw-worktree__path');
const branchOf = (c: Locator) => label(c).getByTestId('agent-branch');
const removedWord = (c: Locator) => label(c).locator('.sw-worktree__removed');
const panel = (page: Page) => page.getByTestId('agent-detail');
const pos = (w: Words, k: number, n: number): string => `${w.msg('replay.event')} ${k} ${w.msg('replay.of')} ${n}`;

/** Opens a replay and waits for the recording to play to its end ("Event n of n"). Returns n. */
async function openEnded(page: Page, r: Rec, w: Words): Promise<number> {
  const s = server(r);
  const n = recording(r).length;
  const res = await page.goto(`${s.base}/#token=${s.token}&replay=${s.speed}`);
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: w.msg('app.title') })).toBeVisible();
  await expect(controls(page), 'replay controls (the recording loaded)').toBeVisible({ timeout: 20_000 });
  await expect(positionText(page)).toHaveText(pos(w, n, n), { timeout: 20_000 });
  await expect(controls(page)).toHaveAttribute('data-state', 'ended');
  return n;
}

/** Scrubs with the keyboard so that exactly the first k events are applied. */
async function seek(page: Page, w: Words, k: number, n: number): Promise<void> {
  await scrubber(page).focus();
  await page.keyboard.press('Home');
  await expect(positionText(page)).toHaveText(pos(w, 0, n));
  for (let i = 0; i < k; i++) await page.keyboard.press('ArrowRight');
  await expect(positionText(page)).toHaveText(pos(w, k, n));
  await expect(controls(page)).not.toHaveAttribute('data-state', 'playing');
}

/** Tab from the top of the page until a card of the tree has focus (the tree is one tab stop). */
async function tabIntoTree(page: Page): Promise<string> {
  await page.locator('body').focus();
  for (let i = 0; i < 80; i++) {
    await page.keyboard.press('Tab');
    const key = await page.evaluate(() => {
      const a = document.activeElement as HTMLElement | null;
      return a?.getAttribute('role') === 'treeitem' ? (a.dataset.key ?? '') : null;
    });
    if (key !== null) return key;
  }
  throw new Error('Tab never reached the crew tree');
}
const focusedKey = (page: Page) => page.evaluate(() => (document.activeElement as HTMLElement | null)?.dataset.key ?? null);
async function arrowTo(page: Page, target: string, key = 'ArrowDown', max = 40): Promise<void> {
  for (let i = 0; i < max && (await focusedKey(page)) !== target; i++) await page.keyboard.press(key);
  expect(await focusedKey(page), `focus reached ${target} with ${key}`).toBe(target);
}

/** Accessible names of the tree items as Chromium exposes them to assistive technology (CDP), by card key. */
async function axNames(page: Page): Promise<Map<string, string>> {
  const cdp = await page.context().newCDPSession(page);
  try {
    await cdp.send('DOM.getDocument', { depth: -1 });
    await cdp.send('Accessibility.enable');
    const { nodes } = await cdp.send('Accessibility.getFullAXTree');
    const out = new Map<string, string>();
    for (const n of nodes) {
      if (n.ignored || n.role?.value !== 'treeitem' || n.backendDOMNodeId === undefined) continue;
      const { object } = await cdp.send('DOM.resolveNode', { backendNodeId: n.backendDOMNodeId });
      const r = await cdp.send('Runtime.callFunctionOn', { objectId: object.objectId!, functionDeclaration: 'function () { return this.dataset.key || ""; }', returnByValue: true });
      out.set(String(r.result.value), String(n.name?.value ?? ''));
    }
    return out;
  } finally {
    await cdp.detach();
  }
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

/** The visible (not visually hidden) parts of a worktree label, in order. */
async function visibleParts(c: Locator): Promise<string[]> {
  return label(c).evaluate((el) => [...el.querySelectorAll(':scope > span:not(.sw-vh)')].map((s) => s.textContent ?? ''));
}

// ---------------------------------------------------------------------- tests

test('worktree-labels › Worktree created', { tag: ['@FR-75'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const want = { id: 'r3', path: '/work/demo/.claude/worktrees/task-3b', short: '…/task-3b', branch: 'change/add-auth-3' };

  await step('WHEN a worktree.create event for an agent carries a path and a branch', async () => {
    const creates = recording('RULES').filter((e) => e.kind === 'worktree.create' && e.agent?.id === want.id);
    const last = creates[creates.length - 1]!;
    expect(last.payload, 'the last worktree.create of r3 in worktree-rules').toMatchObject({ path: want.path, branch: want.branch });
    await openEnded(page, 'RULES', w);
    const st = await serverState('RULES');
    expect(st.agents[want.id], 'projection of r3').toMatchObject({ worktree: want.path, branch: want.branch, worktree_source: 'explicit', worktree_removed: false });
  });

  await step("THEN that agent's worktree is that path and its branch is that branch", async () => {
    const c = card(page, want.id);
    await expect(label(c)).toBeVisible();
    await expect(label(c)).toHaveAttribute('title', want.path);
    await expect(shortPath(c)).toHaveText(want.short);
    await expect(branchOf(c)).toHaveText(want.branch);
    await expect(removedWord(c)).toHaveCount(0);
    const name = (await axNames(page)).get(want.id) ?? '';
    expect(name).toContain(w.fill('worktree.path', { path: want.path }));
    expect(name).toContain(w.fill('worktree.branch', { branch: want.branch }));
    await scanView('worktree-rules at its end: created worktree with a branch');
  });
});

test('worktree-labels › Attribution from cwd', { tag: ['@FR-75'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const a = EXAMPLES.fromCwd;
  const events = recording('EXAMPLES');
  const n = events.length;

  await step('WHEN an agent\'s tool events report cwd /repo/.worktrees/task-3 while the session root is /repo', async () => {
    expect(events[0]!.kind).toBe('session.start');
    expect(events[0]!.payload).toMatchObject({ cwd: EXAMPLES_ROOT });
    const first = events[EXAMPLES_FROM_CWD_EVENT]!;
    expect(first.kind).toBe('tool.pre');
    expect(first.agent?.id).toBe(a.id);
    expect(first.payload).toMatchObject({ cwd: a.worktree });
    // No earlier event of the agent carries a cwd: the tool event is the source.
    expect(events.slice(0, EXAMPLES_FROM_CWD_EVENT).filter((e) => e.agent?.id === a.id && e.payload && 'cwd' in e.payload)).toEqual([]);
    await openEnded(page, 'EXAMPLES', w);
    await seek(page, w, EXAMPLES_FROM_CWD_EVENT, n);
    await expect(card(page, a.id), 'the spawned agent has a card').toBeVisible();
    await expect(label(card(page, a.id)), 'no worktree before its tool event').toHaveCount(0);
    await page.keyboard.press('ArrowRight');
    await expect(positionText(page)).toHaveText(pos(w, EXAMPLES_FROM_CWD_EVENT + 1, n));
  });

  await step("THEN that agent's worktree is /repo/.worktrees/task-3", async () => {
    const c = card(page, a.id);
    await expect(label(c)).toBeVisible();
    await expect(label(c)).toHaveAttribute('title', a.worktree);
    // 23 code points: shown whole.
    await expect(shortPath(c)).toHaveText(a.worktree);
    await expect(branchOf(c)).toHaveCount(0);
    expect((await axNames(page)).get(a.id) ?? '').toContain(w.fill('worktree.path', { path: a.worktree }));
    const st = await serverState('EXAMPLES');
    expect(st.agents[a.id]).toMatchObject({ worktree: a.worktree, branch: '', worktree_source: 'inferred' });
    await scanView('examples after the tool event with the worktree cwd');
  });
});

test('worktree-labels › Agent in session root', { tag: ['@FR-75'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const inRoot = EXAMPLES.inRoot.id;

  await step("WHEN an agent's cwd equals the session root", async () => {
    const cwds = recording('EXAMPLES')
      .filter((e) => (e.agent?.id === inRoot || e.agent?.id === 'main') && e.payload && typeof e.payload.cwd === 'string')
      .map((e) => e.payload!.cwd);
    expect(cwds.length).toBeGreaterThan(2);
    expect(new Set(cwds)).toEqual(new Set([EXAMPLES_ROOT]));
    await openEnded(page, 'EXAMPLES', w);
  });

  await step('THEN no worktree is attributed to it', async () => {
    await expect(card(page, inRoot)).toBeVisible();
    await expect(label(card(page, inRoot))).toHaveCount(0);
    await expect(label(card(page, 'main'))).toHaveCount(0);
    const st = await serverState('EXAMPLES');
    expect(st.agents[inRoot]).toMatchObject({ worktree: '', branch: '', worktree_source: '' });
    expect(st.agents.main).toMatchObject({ worktree: '', worktree_source: '' });
    await scanView('examples at its end: agents in the session root');
  });

  await step('WHEN an agent that had an inferred worktree reports the session root as cwd (worktree-rules r1)', async () => {
    const r1 = recording('RULES').filter((e) => e.agent?.id === 'r1');
    expect(r1[r1.length - 1]!.payload).toMatchObject({ cwd: '/work/demo' });
    await openEnded(page, 'RULES', w);
  });

  await step('THEN no worktree is attributed to it', async () => {
    await expect(card(page, 'r1')).toBeVisible();
    await expect(label(card(page, 'r1'))).toHaveCount(0);
    expect((await serverState('RULES')).agents.r1).toMatchObject({ worktree: '', worktree_source: '' });
  });
});

test('worktree-labels › Six parallel agents', { tag: ['@FR-75', '@FR-32'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  // Golden worktree-six: the recorded Claude Code shape, six backend-engineer
  // sub-agents of main for add-auth, each in <root>/.claude/worktrees/agent-<id>.
  const six = ['a1', 'a2', 'a3', 'a4', 'a5', 'a6'].map((p) => `${p}c0d2e3f4051a2b3`);

  await step('WHEN six agents work in six different worktrees (golden worktree-six)', async () => {
    await openEnded(page, 'SIX', w);
    const st = await serverState('SIX');
    const wts = six.map((id) => st.agents[id]?.worktree ?? '');
    expect(wts).toEqual(six.map((id) => `/work/demo/.claude/worktrees/agent-${id}`));
    expect(six.map((id) => st.agents[id]?.branch)).toEqual(six.map(() => ''));
  });

  await step('THEN each card shows its own shortened path, and the branch when one was reported', async () => {
    const shown = (await page.locator('[data-testid="agent-worktree"] .sw-worktree__path').allTextContents()).sort();
    // Soft: the second recording below still runs, and the report lists every missing path.
    expect.soft(shown, 'shortened worktree paths shown on the canvas, one per agent (FR-75: six parallel agents in six worktrees each show their own)').toEqual(
      six.map((id) => `…/agent-${id}`).sort(),
    );
    await expect.soft(page.getByTestId('agent-branch'), 'no branch was reported').toHaveCount(0);
    // FR-32 draws the six runs of one role as one run-group card; it lists each run's worktree.
    const group = page.locator('[data-testid="agent-card"][data-agent-members]');
    await expect(group).toHaveCount(1);
    await expect(group.getByTestId('agent-worktree')).toHaveCount(6);
    for (const id of six) await expect(group, id).toContainText(w.fill('worktree.path', { path: `/work/demo/.claude/worktrees/agent-${id}` }));
    await scanView('worktree-six at its end');
    // The detail panel lists every run with its full worktree.
    await group.click();
    await expect(panel(page)).toBeVisible();
    expect((await panel(page).getByTestId('detail-member-worktree').allTextContents()).sort(), 'each run\'s full worktree in the detail panel').toEqual(
      six.map((id) => `/work/demo/.claude/worktrees/agent-${id}`).sort(),
    );
    await scanView('worktree-six detail panel');
  });

  await step('WHEN six agents of six roles work in six different worktrees, three with a reported branch (generated)', async () => {
    await openEnded(page, 'ROLES', w);
    const st = await serverState('ROLES');
    for (const r of ROLES) expect(st.agents[r.id], r.id).toMatchObject({ worktree: r.worktree, branch: r.branch });
  });

  await step('THEN each card shows its own shortened path, and the branch when one was reported', async () => {
    for (const r of ROLES) {
      const c = card(page, r.id);
      await expect(shortPath(c), r.id).toHaveText(`…/agent-${r.id}`);
      await expect(label(c), r.id).toHaveAttribute('title', r.worktree);
      if (r.branch === '') await expect(branchOf(c), r.id).toHaveCount(0);
      else await expect(branchOf(c), r.id).toHaveText(r.branch);
    }
    await scanView('six roles at its end');
  });
});

test('worktree-labels › Long path', { tag: ['@FR-75', '@FR-84', '@i18n'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const a = EXAMPLES.long;

  await step('WHEN a worktree path is /Users/a/projects/repo/.worktrees/add-auth-task-3', async () => {
    await openEnded(page, 'EXAMPLES', w);
    expect((await serverState('EXAMPLES')).agents[a.id]).toMatchObject({ worktree: a.worktree });
  });

  await step('THEN the card shows a shortened form ending in add-auth-task-3 and the full path is available to screen readers', async () => {
    const c = card(page, a.id);
    await expect(shortPath(c)).toHaveText('…/add-auth-task-3');
    const shown = (await shortPath(c).textContent()) ?? '';
    expect(shown.endsWith('add-auth-task-3')).toBe(true);
    expect(Array.from(shown).length).toBeLessThan(Array.from(a.worktree).length);
    await expect(shortPath(c)).toBeVisible();
    expect(await visibleParts(c), 'only the short form is shown, no branch, no placeholder').toEqual(['…/add-auth-task-3']);
    expect((await axNames(page)).get(a.id) ?? '', 'accessible name of the card').toContain(w.fill('worktree.path', { path: a.worktree }));
    await scanView('examples at its end: long path');
  });
});

test('worktree-labels › Full path by keyboard', { tag: ['@FR-75', '@FR-84', '@NFR-09', '@i18n'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const a = EXAMPLES.long;

  await step('WHEN a card has keyboard focus', async () => {
    await openEnded(page, 'EXAMPLES', w);
    await tabIntoTree(page);
    await arrowTo(page, a.id);
    await expect(card(page, a.id)).toBeFocused();
  });

  await step('THEN the full worktree path is available without a pointer hover, through the accessible name and the detail panel opened with Enter', async () => {
    // The mouse never moved: no hover, so no title tooltip.
    expect(await card(page, a.id).evaluate((el) => el.matches(':hover'))).toBe(false);
    expect((await axNames(page)).get(a.id) ?? '', 'accessible name of the focused card').toContain(w.fill('worktree.path', { path: a.worktree }));
    await page.keyboard.press('Enter');
    await expect(panel(page)).toBeVisible();
    await expect(panel(page)).toHaveAttribute('data-agent', a.id);
    await expect(panel(page)).toBeFocused();
    const rows = await detailRows(page);
    expect(rows[w.msg('detail.worktree')], 'Worktree row of the detail panel').toBe(a.worktree);
    await expect(panel(page).getByTestId('detail-worktree')).toHaveText(a.worktree);
    await scanView('detail panel opened by keyboard');
  });
});

test('worktree-labels › Markup in branch name', { tag: ['@SEC-09', '@FR-75'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const events = recording('RULES');
  const n = events.length;
  const i = events.findIndex((e) => e.kind === 'worktree.create' && typeof e.payload?.branch === 'string' && (e.payload.branch as string).includes('<b>x</b>'));
  const branch = 'feature/<b>x</b>';

  await step('WHEN a branch name reported by the harness contains <b>x</b>', async () => {
    expect(i, 'worktree-rules has a worktree.create whose branch contains <b>x</b>').toBeGreaterThan(0);
    expect(events[i]!.agent?.id).toBe('r3');
    expect(events[i]!.payload).toMatchObject({ branch });
    await openEnded(page, 'RULES', w);
    await seek(page, w, i + 1, n);
  });

  await step('THEN the card shows the characters literally and creates no element', async () => {
    const c = card(page, 'r3');
    await expect(branchOf(c)).toHaveText(branch);
    expect(await branchOf(c).evaluate((el) => ({ html: el.innerHTML, children: el.childElementCount }))).toEqual({
      html: 'feature/&lt;b&gt;x&lt;/b&gt;',
      children: 0,
    });
    await expect(label(c).locator('b')).toHaveCount(0);
    // The only <b> a card may hold is its run count.
    expect(await c.locator('b').count()).toBe(await c.getByTestId('agent-runs').count());
    expect((await axNames(page)).get('r3') ?? '').toContain(w.fill('worktree.branch', { branch }));
    await c.click();
    await expect(panel(page)).toHaveAttribute('data-agent', 'r3');
    await expect(panel(page).getByTestId('detail-worktree')).toContainText(w.fill('worktree.branch', { branch }));
    await expect(panel(page).getByTestId('detail-worktree').locator('b')).toHaveCount(0);
    await scanView('worktree-rules with the markup branch');
  });
});

test('worktree-labels › No branch reported', { tag: ['@FR-75'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const shown = '…/agent-a6c0d2e3f4051a2b3'; // one run of the run-group card, which lists each run's worktree

  await step('WHEN a worktree was attributed from cwd only', async () => {
    expect(recording('SIX').filter((e) => e.kind.startsWith('worktree.'))).toEqual([]);
    await openEnded(page, 'SIX', w);
    expect((await serverState('SIX')).agents.a6c0d2e3f4051a2b3).toMatchObject({ worktree_source: 'inferred', branch: '' });
  });

  await step('THEN the card shows the shortened path and no branch label', async () => {
    const c = page.getByTestId('agent-card').filter({ has: page.locator('.sw-worktree__path', { hasText: shown }) });
    await expect(c).toHaveCount(1);
    const lab = c.getByTestId('agent-worktree').filter({ has: page.locator('.sw-worktree__path', { hasText: shown }) });
    await expect(lab).toHaveCount(1);
    await expect(lab.locator('.sw-worktree__path')).toHaveText(shown);
    await expect(c.getByTestId('agent-branch')).toHaveCount(0);
    const parts = await lab.evaluate((el) => [...el.querySelectorAll(':scope > span:not(.sw-vh)')].map((x) => x.textContent ?? ''));
    expect(parts, 'the short path only: no branch and no placeholder').toEqual([shown]);
    const key = (await c.getAttribute('data-key')) ?? '';
    const name = (await axNames(page)).get(key) ?? '';
    expect(name).toContain(w.fill('worktree.path', { path: '/work/demo/.claude/worktrees/agent-a6c0d2e3f4051a2b3' }));
    expect(name).not.toContain(w.fill('worktree.branch', { branch: '' }).trim());
    await scanView('worktree-six at its end: no branch');
  });
});

test('worktree-labels › Worktree removed after agent finished', { tag: ['@FR-75', '@FR-85', '@i18n'] }, async ({ page, step, scanView }, info) => {
  const w = words(info);
  const a = EXAMPLES.finished;
  const events = recording('EXAMPLES');
  const n = events.length;
  const short = '…/agent-finished';

  await step('WHEN a worktree.remove event arrives for an agent\'s worktree', async () => {
    expect(events[EXAMPLES_FINISHED_STOP_EVENT]).toMatchObject({ kind: 'agent.stop', agent: { id: a.id } });
    expect(events[EXAMPLES_REMOVE_EVENT]).toMatchObject({ kind: 'worktree.remove', payload: { path: a.worktree } });
    await openEnded(page, 'EXAMPLES', w);
    // The agent has finished; its worktree is not removed yet.
    await seek(page, w, EXAMPLES_REMOVE_EVENT, n);
    await expect(shortPath(card(page, a.id))).toHaveText(short);
    await expect(removedWord(card(page, a.id))).toHaveCount(0);
    await page.keyboard.press('ArrowRight');
    await expect(positionText(page)).toHaveText(pos(w, EXAMPLES_REMOVE_EVENT + 1, n));
  });

  await step('THEN the card shows the path with the word "removed"', async () => {
    const c = card(page, a.id);
    await expect(shortPath(c)).toHaveText(short);
    await expect(label(c)).toHaveAttribute('title', a.worktree);
    await expect(removedWord(c)).toBeVisible();
    await expect(removedWord(c)).toHaveText(w.msg('worktree.removed'));
    await expect(label(c)).toHaveAttribute('data-removed', 'true');
    expect((await axNames(page)).get(a.id) ?? '').toContain(w.msg('worktree.removed'));
    const st = await serverState('EXAMPLES');
    expect(st.agents[a.id]).toMatchObject({ status: 'done', worktree: a.worktree, worktree_removed: true });
    await scanView('examples after the worktree.remove');
  });

  await step('WHEN worktree-rules has played to its end (r4 and r5 removed)', async () => {
    await openEnded(page, 'RULES', w);
  });

  await step('THEN those cards show the path with the word "removed"', async () => {
    for (const [id, s] of [['r4', '…/task-4'], ['r5', '…/task-5']] as const) {
      const c = card(page, id);
      await expect(shortPath(c), id).toHaveText(s);
      await expect(removedWord(c), id).toHaveText(w.msg('worktree.removed'));
    }
    await scanView('worktree-rules at its end: removed worktrees');
  });
});
