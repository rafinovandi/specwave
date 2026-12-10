// Helpers for the session-export browser check (OpenSpec change
// add-html-export; FR-70, FR-71, SEC-06, SEC-08, SEC-09, NFR-10).
//
// - writeSecretSession(): a recorded session whose content fields hold fake
//   secrets and prompt text, with fixed ULIDs and timestamps (no wall clock),
//   so every run exports the same bytes. The secrets are built at run time:
//   no source line holds a secret-shaped literal. The log is written as a
//   log from before secret masking, so the export's own masking is what keeps
//   the secrets out (SEC-06).
// - makeProject() and runExport(): a scratch project with its own
//   .specwave store (and optionally a project config file), and the real
//   binary's `export` run in it with a clean environment (no SPECWAVE_*
//   variable, a scratch HOME and XDG_CONFIG_HOME, so no user config applies).
// - test: fixtures for a page opened from file:// with networking disabled.
//   Every request that is not file: is aborted and logged to
//   SW_E2E_BLOCKED_LOG (any logged request fails the run), every request the
//   page makes is recorded, CSP violations and console errors are collected,
//   step() attaches a full-page screenshot after each step (in CI only after
//   a step that threw, ./recording.ts), and scanView() runs axe (serious or
//   critical findings fail the test).
import AxeBuilder from '@axe-core/playwright';
import { test as base, expect, type Page } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import { appendFileSync, copyFileSync, mkdirSync, readFileSync, realpathSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { NAME } from '../../src/brand';
import { recordingMode } from './recording';
import { BIN } from './replay';
import { outRoot, repoRoot } from './server';

export const SPEC = 'add-html-export';
export const OUT = outRoot(SPEC);
export const FIXTURES = join(OUT, 'fixtures');
export const SECRET_LOG = join(FIXTURES, 'secret-session.events.jsonl');
export const SECRET_SESSION = 'e2e-export-secrets';
export const CHANGE = 'add-auth-flow';
export const GOLDEN = 'two-subagents-approval';
export const GOLDEN_SESSION = '7d3e1c90-2a4b-4f6e-8c55-2e00000000b2';
export const GOLDEN_LOG = join(repoRoot, 'testdata', 'sessions', `${GOLDEN}.events.jsonl`);
export const GOLDEN_STATE = join(repoRoot, 'testdata', 'sessions', `${GOLDEN}.state.json`);
export { BIN };

// ------------------------------------------------------------------ fixtures

/** Fake secrets of the shapes internal/redact masks, built at run time. */
export function fixtureSecrets(): Record<string, string> {
  return {
    github: 'gh' + 'p_' + 'Ab3dE6'.repeat(6),
    aws: 'AK' + 'IA' + 'QZ7X'.repeat(4),
    bearer: 'tok9Bz'.repeat(5),
    password: 'Pw-' + 'x7Q'.repeat(6),
    slack: 'xo' + 'xb-' + '1234'.repeat(3) + '-' + 'ab12'.repeat(6),
  };
}

/** Prompt and message text that a redacted export must leave out (FR-71). */
export const PROMPTS = [
  'Refactor the billing module and keep the public API',
  'The migration adds a column to the invoices table',
  'Remember to rotate the staging credentials tomorrow',
  'Summarise the flaky checkout tests for the release notes',
];

/** Markup in a message body: it must show as literal text and never run (SEC-09). */
export const MARKUP =
  '<script>window.__swInjected = "script"</script><img src=x onerror="window.__swInjected = \'img\'"> Check the <b>auth</b> callback & retry';

const CROCKFORD = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
const T0 = Date.parse('2026-12-01T10:00:00.000Z');

/** A canonical ULID: a fixed prefix, zeros, and n in two base-32 digits (n < 1024). */
export function ulid(n: number): string {
  return '01JF9EXP' + '0'.repeat(16) + CROCKFORD[Math.floor(n / 32)]! + CROCKFORD[n % 32]!;
}

interface Line {
  agent: Record<string, string>;
  kind: string;
  payload: Record<string, unknown>;
  change?: string;
  stage?: { id: string; status: string };
}

/**
 * Writes the secret session (a multi-agent fan-out with one approval) to
 * `file` and returns its lines. Content fields carry the fixture secrets and
 * prompts; metadata (tool names, paths, statuses, timings, token counts)
 * carries none of them.
 */
export function writeSecretSession(file: string): string[] {
  const s = fixtureSecrets();
  const text = (i: number): string =>
    `${PROMPTS[i % PROMPTS.length]} token ${s.github} key ${s.aws} Authorization: Bearer ${s.bearer} DB_PASSWORD=${s.password} ${s.slack}`;
  const main = { id: 'main' };
  const sub = (id: string, type: string) => ({ id, type, parent_id: 'main', parent_source: 'explicit', model: 'claude-sonnet' });
  const lines: Line[] = [
    { agent: { id: 'main', model: 'claude-opus' }, kind: 'session.start', payload: { cwd: '/work/e2e-export', permission_mode: 'default', source: 'startup', model: 'claude-opus', transcript_path: '/work/e2e-export/.transcripts/main.jsonl' } },
    { agent: main, kind: 'note', payload: { type: 'user_prompt', prompt: text(0), prompt_hash: '5f0c1e2d3a4b5c6d', prompt_len: text(0).length } },
    { agent: main, kind: 'stage.enter', change: CHANGE, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', skill: 'openspec-apply-change', trigger_id: ulid(1) } },
    { agent: main, kind: 'tool.pre', payload: { tool: 'Agent', call_id: 'call-plan', summary: 'Agent: planner', child_type: 'planner', input: { description: text(1), subagent_type: 'planner' }, prompt: text(1), prompt_hash: '0a1b2c3d4e5f6071', prompt_len: text(1).length } },
    { agent: sub('a-plan', 'planner'), kind: 'agent.spawn', change: CHANGE, payload: { transcript_path: '/work/e2e-export/.transcripts/agent-a-plan.jsonl' } },
    { agent: sub('a-code', 'coder'), kind: 'agent.spawn', change: CHANGE, payload: { transcript_path: '/work/e2e-export/.transcripts/agent-a-code.jsonl' } },
    { agent: sub('a-test', 'tester'), kind: 'agent.spawn', change: CHANGE, payload: { transcript_path: '/work/e2e-export/.transcripts/agent-a-test.jsonl' } },
    { agent: { id: 'a-plan' }, kind: 'msg.brief', change: CHANGE, payload: { from: 'main', to: 'a-plan', text: text(1) } },
    { agent: { id: 'a-code' }, kind: 'msg.brief', change: CHANGE, payload: { from: 'main', to: 'a-code', text: text(2) } },
    { agent: { id: 'a-test' }, kind: 'msg.brief', change: CHANGE, payload: { from: 'main', to: 'a-test', text: MARKUP } },
    { agent: { id: 'a-code' }, kind: 'tool.pre', change: CHANGE, payload: { tool: 'Bash', call_id: 'c1', summary: `curl -H "Authorization: Bearer ${s.bearer}" https://api.example.invalid/v1`, input: { command: `curl -H "Authorization: Bearer ${s.bearer}" https://api.example.invalid/v1` } } },
    { agent: { id: 'a-code' }, kind: 'tool.post', change: CHANGE, payload: { tool: 'Bash', call_id: 'c1', output: `DB_PASSWORD=${s.password} ${PROMPTS[3]}`, duration_ms: 1200 } },
    { agent: { id: 'a-code' }, kind: 'usage.tokens', change: CHANGE, payload: { context_tokens: 58000, peak_context_tokens: 61003, window: 200000 } },
    { agent: { id: 'a-test' }, kind: 'approval.request', change: CHANGE, payload: { request_id: ulid(13), tool: 'Bash', command: `psql "postgres://admin:${s.password}@db.internal/prod"`, summary: `psql ${PROMPTS[2]}`, input: { command: `psql "postgres://admin:${s.password}@db.internal/prod"` } } },
    { agent: { id: 'a-test' }, kind: 'approval.decision', change: CHANGE, payload: { request_id: ulid(13), outcome: 'allow', by: 'user', duration_ms: 4200, message: text(3) } },
    { agent: { id: 'a-test' }, kind: 'tool.fail', change: CHANGE, payload: { tool: 'Bash', call_id: 'c2', error: `connection refused for key ${s.aws}`, duration_ms: 75 } },
    { agent: { id: 'a-plan' }, kind: 'msg.report', change: CHANGE, payload: { from: 'a-plan', to: 'main', text: text(3) } },
    { agent: { id: 'a-plan' }, kind: 'agent.stop', change: CHANGE, payload: { exit: 'done', text: text(0) } },
    { agent: { id: 'a-code' }, kind: 'msg.report', change: CHANGE, payload: { from: 'a-code', to: 'main', text: `Tests pass. ${s.github}` } },
    { agent: { id: 'a-code' }, kind: 'agent.stop', change: CHANGE, payload: { exit: 'done' } },
    { agent: { id: 'a-test' }, kind: 'agent.stop', change: CHANGE, payload: { exit: 'error', text: text(2) } },
    { agent: main, kind: 'task.created', payload: { task_id: '1', subject: PROMPTS[2], text: text(3) } },
    { agent: main, kind: 'note', payload: { type: 'turn_end', text: text(1) } },
    { agent: main, kind: 'stage.exit', change: CHANGE, stage: { id: 'apply', status: 'done' }, payload: { source: 'skill', skill: 'openspec-apply-change' } },
    { agent: main, kind: 'session.end', payload: { cwd: '/work/e2e-export', reason: 'exit' } },
  ];
  const out = lines.map((l, i) =>
    JSON.stringify({
      v: 0,
      id: ulid(i),
      ts: new Date(T0 + i * 1500).toISOString(),
      harness: 'claude-code',
      harness_version: '2.1.332',
      session_id: SECRET_SESSION,
      ...(l.change ? { change_id: l.change } : {}),
      agent: l.agent,
      kind: l.kind,
      ...(l.stage ? { stage: l.stage } : {}),
      payload: l.payload,
      raw_ref: `hook:Fixture#${(i + 1).toString(16).padStart(16, '0')}`,
    }),
  );
  mkdirSync(join(file, '..'), { recursive: true });
  writeFileSync(file, out.join('\n') + '\n', { mode: 0o600 });
  return out;
}

/** The strings a redacted export must not hold: every secret and every prompt. */
export function forbiddenStrings(): string[] {
  return [...Object.values(fixtureSecrets()), ...PROMPTS];
}

/** The forms a string can take inside an HTML file or JSON: as is, JSON-escaped, and script-escaped. */
export function encodings(s: string): string[] {
  const json = JSON.stringify(s).slice(1, -1);
  const script = json.replace(/[<>&]/g, (c) => `\\u00${c.charCodeAt(0).toString(16)}`);
  return [...new Set([s, json, script])];
}

// ------------------------------------------------------------ binary runs

export interface ExportRun {
  /** The command as typed, for the report. */
  cmd: string;
  code: number | null;
  stdout: string;
  stderr: string;
}

/**
 * A scratch project in `dir`: `.specwave/sessions/<id>/events.jsonl` copied
 * from each log (dirs 0700, files 0600, as the store keeps them), and
 * `.specwave/config.yaml` when `config` is given. Returns the directory's
 * real path.
 */
export function makeProject(dir: string, sessions: Array<{ id: string; log: string }>, config?: string): string {
  const store = join(dir, `.${NAME}`);
  for (const s of sessions) {
    const d = join(store, 'sessions', s.id);
    mkdirSync(d, { recursive: true, mode: 0o700 });
    copyFileSync(s.log, join(d, 'events.jsonl'));
  }
  if (config !== undefined) writeFileSync(join(store, 'config.yaml'), config, { mode: 0o600 });
  // The binary names files by its working directory with symlinks resolved
  // (os.Getwd without PWD), so paths compare as real paths (macOS /var).
  return realpathSync(dir);
}

/** Runs `<bin> export <args…>` in `cwd` with a clean environment. */
export function runExport(cwd: string, args: string[]): ExportRun {
  const home = join(OUT, 'home');
  mkdirSync(join(home, 'xdg'), { recursive: true });
  const env: NodeJS.ProcessEnv = { PATH: process.env.PATH ?? '', HOME: home, XDG_CONFIG_HOME: join(home, 'xdg') };
  if (process.platform === 'win32') {
    env.USERPROFILE = home;
    env.SystemRoot = process.env.SystemRoot;
  }
  const r = spawnSync(BIN, ['export', ...args], { cwd, env, encoding: 'utf8', timeout: 30_000 });
  return { cmd: `${NAME} export ${args.join(' ')}`, code: r.status, stdout: r.stdout ?? '', stderr: r.stderr ?? String(r.error ?? '') };
}

/** The data block of an export page, parsed. */
export function dataBlock(html: string): { v: number; content: boolean; events: Array<Record<string, unknown>> } {
  const m = /<script type="application\/json" id="specwave-export">([\s\S]*?)<\/script>/.exec(html);
  if (!m) throw new Error('no data block in the export page');
  return JSON.parse(m[1]!) as { v: number; content: boolean; events: Array<Record<string, unknown>> };
}

/** The non-empty lines of an events file, parsed. */
export function readLines(file: string): Array<Record<string, unknown>> {
  return readFileSync(file, 'utf8')
    .split('\n')
    .filter((l) => l.trim() !== '')
    .map((l) => JSON.parse(l) as Record<string, unknown>);
}

export const fileUrl = (path: string): string => pathToFileURL(path).href;

// ------------------------------------------------------------ page fixtures

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; run through e2e/playwright.${SPEC}.config.ts`);
  return v;
}

export type AxeSummary = { id: string; impact: string | null | undefined; help: string; nodes: string[] };
export type Step = <T>(title: string, body: () => Promise<T>) => Promise<T>;
export type CspViolation = { directive: string; blocked: string };

type Fixtures = {
  /** Requests the guard aborted: anything that is not file: (NFR-10). */
  blocked: string[];
  /** Every request the page made, in order. */
  requests: string[];
  /** Console errors and page errors. */
  problems: string[];
  step: Step;
  scanView: (label: string) => Promise<AxeSummary[]>;
  /** The CSP violations the page reported so far. */
  cspViolations: () => Promise<CspViolation[]>;
  guard: void;
};

/**
 * Waits for fonts and for every running transition or animation that ends to
 * finish. An animation with infinite iterations never ends (a running card's
 * twinkle, ring, and band, crew-card-liveliness, FR-30), so it is not waited for.
 */
export async function settle(page: Page): Promise<void> {
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  await page.waitForFunction(() =>
    document.getAnimations().every((a) => {
      const end = a.effect?.getComputedTiming().endTime;
      return a.playState !== 'running' || !(typeof end === 'number' && Number.isFinite(end));
    }),
  );
}

export const test = base.extend<Fixtures>({
  blocked: async ({}, use) => {
    await use([]);
  },
  requests: async ({}, use) => {
    await use([]);
  },
  problems: async ({}, use) => {
    await use([]);
  },

  // Networking disabled: the context is offline, and every request that is
  // not a file: URL is aborted and logged before it can leave the machine.
  context: async ({ context, blocked }, use, testInfo) => {
    const log = env('SW_E2E_BLOCKED_LOG');
    await context.setOffline(true);
    await context.route('**/*', async (route) => {
      const req = route.request();
      if (req.url().startsWith('file:')) return route.continue();
      blocked.push(req.url());
      appendFileSync(log, JSON.stringify({ project: testInfo.project.name, test: testInfo.title, method: req.method(), url: req.url() }) + '\n');
      return route.abort('blockedbyclient');
    });
    await context.addInitScript(() => {
      const w = window as unknown as { __swCsp: Array<{ directive: string; blocked: string }> };
      w.__swCsp = [];
      document.addEventListener('securitypolicyviolation', (e) => w.__swCsp.push({ directive: e.effectiveDirective, blocked: e.blockedURI }));
    });
    await use(context);
  },

  cspViolations: async ({ page }, use) => {
    await use(() => page.evaluate(() => (window as unknown as { __swCsp?: CspViolation[] }).__swCsp ?? []));
  },

  guard: [
    async ({ page, blocked, requests, problems }, use, testInfo) => {
      page.on('request', (r) => requests.push(r.url()));
      page.on('console', (m) => {
        if (m.type() === 'error') problems.push(`console: ${m.text()}`);
      });
      page.on('pageerror', (e) => problems.push(`pageerror: ${String(e)}`));
      page.on('dialog', (d) => {
        problems.push(`dialog: ${d.type()} ${d.message()}`);
        void d.dismiss();
      });
      await use();
      await testInfo.attach('requests.txt', { body: requests.join('\n') || '(none)', contentType: 'text/plain' });
      if (blocked.length) await testInfo.attach('blocked-requests.txt', { body: blocked.join('\n'), contentType: 'text/plain' });
      expect(blocked, 'requests that would leave the page: an export loads nothing (NFR-10)').toEqual([]);
    },
    { auto: true },
  ],

  step: async ({ page }, use, testInfo) => {
    // full: a screenshot after every step (local runs); failure: only after a
    // step whose body threw (CI, ./recording.ts). Steps are numbered either way.
    const everyStep = recordingMode() === 'full';
    const shoot = async (index: number, title: string): Promise<void> => {
      const slug = title.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 60);
      const file = testInfo.outputPath(`step-${String(index).padStart(2, '0')}-${slug}.png`);
      try {
        await page.screenshot({ path: file, fullPage: true });
        await testInfo.attach(`step ${index}: ${title}`, { path: file, contentType: 'image/png' });
      } catch {
        // the page closed after a failure; Playwright's own screenshot remains
      }
    };
    let n = 0;
    const step: Step = (title, body) =>
      base.step(title, async () => {
        let threw = false;
        try {
          return await body();
        } catch (err) {
          threw = true;
          throw err;
        } finally {
          n += 1;
          if (everyStep || threw) await shoot(n, title);
        }
      });
    await use(step);
  },

  scanView: async ({ page }, use, testInfo) => {
    const log = env('SW_E2E_AXE_LOG');
    await use(async (label) => {
      await settle(page);
      const results = await new AxeBuilder({ page }).analyze();
      const all: AxeSummary[] = results.violations.map((v) => ({ id: v.id, impact: v.impact, help: v.help, nodes: v.nodes.map((n) => n.target.join(' ')) }));
      const theme = await page.evaluate(() => ({
        dataTheme: document.documentElement.getAttribute('data-theme'),
        prefersDark: matchMedia('(prefers-color-scheme: dark)').matches,
        lang: document.documentElement.lang,
      }));
      appendFileSync(
        log,
        JSON.stringify({ project: testInfo.project.name, test: testInfo.title, view: label, theme, passes: results.passes.length, incomplete: results.incomplete.map((v) => v.id), violations: all }) + '\n',
      );
      await testInfo.attach(`axe: ${label}`, { body: JSON.stringify({ theme, violations: all, incomplete: results.incomplete }, null, 2), contentType: 'application/json' });
      const bad = all.filter((v) => v.impact === 'serious' || v.impact === 'critical');
      expect(bad, `axe serious/critical findings in view "${label}" (FR-84, NFR-09)`).toEqual([]);
      return all;
    });
  },
});

export { expect };
