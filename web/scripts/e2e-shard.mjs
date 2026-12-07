#!/usr/bin/env node
// Sharded browser checks (FR-84, NFR-08; change speed-up-browser-checks,
// design decisions 1 to 3, 6, 8 and 11). Node built-ins only.
//
//   plan --shards N [--table FILE] [--out FILE] [--github-output FILE]
//       Lists every web/e2e/playwright.*.config.ts with
//       `playwright test --list --reporter=json` (four at a time). A unit is
//       <config>/<project>; a unit whose weight is above SPLIT_ABOVE_MS is
//       split into one item per test. Weights come from the duration table
//       (web/e2e/durations.json); an unmeasured unit weighs the median of the
//       measured ones (DEFAULT_WEIGHT_MS when none is). The unit list always
//       comes from --list, never from the table, so a missing, empty, corrupt
//       or stale table changes only the balance. Items are packed longest
//       first onto the lightest shard (ties: id, then lowest shard index), and
//       the plan is checked in memory: every unit exactly once. --out writes
//       the plan as one line of JSON; --github-output appends `shards=[1,...]`
//       and `plan=<json>` for a GitHub job output.
//
//   run --plan PLAN --shard K --out DIR
//       PLAN is a plan file or the plan JSON itself. Runs the shard's
//       invocations one after another with SW_E2E_SKIP_BUILD=1 and one
//       SW_E2E_OUT per invocation under DIR, never stopping at a failure:
//       whole units grouped per config into one invocation with several
//       --project flags, split items per config with --project and an
//       anchored --grep of their titles. Then re-runs each failed test alone
//       with SW_E2E_RECORD=full into DIR/rerun (exit code ignored) and writes
//       DIR/timings.json. The first pass alone decides the exit code: 1 when
//       any first-pass invocation failed, even when the re-run passes.
//
//   coverage --plan PLAN
//       Re-lists every invocation of every shard with its exact flags and
//       compares the union with the unfiltered list of every config on disk:
//       prints each missing, duplicated or unexpected test and exits 1, else
//       prints "<n> tests, <m> projects, each exactly once".
//
//   refresh DIR [--table FILE] [--prune]
//       Merges every timings.json under DIR (as downloaded with
//       `gh run download <run> -p 'e2e-timings-*' -D DIR`) into the table.
//       Entries for units it did not measure stay; --prune drops units that
//       --list no longer shows.
//
// run and coverage append a Markdown summary to $GITHUB_STEP_SUMMARY when
// that variable is set; plan prints its summary on stdout only (the workflow
// tees it into the step summary). Nothing here opens a port or reaches the network; the
// configs' own global setup picks a free loopback port that is never 4777.
import { spawn } from 'node:child_process';
import { appendFileSync, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

export const webDir = resolve(dirname(fileURLToPath(import.meta.url)), '..');
export const e2eDir = join(webDir, 'e2e');
export const defaultTable = join(e2eDir, 'durations.json');
export const SPLIT_ABOVE_MS = 100_000;
export const DEFAULT_WEIGHT_MS = 60_000;
export const LIST_CONCURRENCY = 4;
export const MAX_SHARDS = 256;
const CONFIG_FILE = /^playwright\.(.+)\.config\.ts$/;
// Tags sit between title elements in Playwright's grep title ("@FR-73").
const TAGS = '(?: @\\S+)*';

// ---------------------------------------------------------------- configs

/** Config names (the <name> of playwright.<name>.config.ts), sorted. */
export function configNames(dir = e2eDir) {
  return readdirSync(dir)
    .map((f) => CONFIG_FILE.exec(f)?.[1])
    .filter((n) => typeof n === 'string')
    .sort(byCodeUnit);
}

/** The config path relative to web/, as passed to `playwright test -c`. */
export function configPath(config) {
  return `e2e/playwright.${config}.config.ts`;
}

function byCodeUnit(a, b) {
  return a < b ? -1 : a > b ? 1 : 0;
}

// ---------------------------------------------------------------- reports

/**
 * Calls fn(spec, titles, file) for every spec of a Playwright JSON report.
 * titles are the describe titles and the spec title; file is the file suite's
 * title, the one that appears in the grep title.
 */
export function walkReport(report, fn) {
  const visit = (suite, file, titles) => {
    for (const spec of suite.specs ?? []) fn(spec, [...titles, spec.title], file);
    for (const child of suite.suites ?? []) visit(child, file, [...titles, child.title]);
  };
  for (const fileSuite of report.suites ?? []) {
    const file = fileSuite.title;
    for (const spec of fileSuite.specs ?? []) fn(spec, [spec.title], file);
    for (const child of fileSuite.suites ?? []) visit(child, file, [child.title]);
  }
}

/** Test key: <config>/<project>/<titles joined by " › ">. */
export function testKey(config, project, titles) {
  return `${config}/${project}/${titles.join(' › ')}`;
}

/** The <config>/<project> unit id of a test key. */
export function unitOfKey(key) {
  const a = key.indexOf('/');
  const b = key.indexOf('/', a + 1);
  return a < 0 || b < 0 ? key : key.slice(0, b);
}

/** Escapes every regular-expression character, and `/` for the /…/ form. */
export function escapeRegExp(s) {
  return s.replace(/[.*+?^${}()|[\]\\/]/g, '\\$&');
}

/**
 * The alternative that matches exactly one test in Playwright's grep title,
 * which is "<root ''> <project> <file> <describe…> <title>" with each
 * element's tags after it, joined by spaces.
 */
export function grepAlternative(project, file, titles) {
  return [project, file, ...titles].map(escapeRegExp).join(`${TAGS} `) + TAGS;
}

/** One anchored, case-sensitive grep (the /…/ form) for several alternatives. */
export function grepFor(alternatives) {
  return `/^\\s*(?:${alternatives.join('|')})$/`;
}

/**
 * Units of one config from its --list JSON report: [{ id, config, project,
 * tests: [{ key, project, file, titles, grep }] }], sorted by id. Throws on a
 * report error, a project name with "/", or two tests with one key.
 */
export function parseList(config, report) {
  if (report.errors?.length) {
    throw new Error(`${config}: playwright reported ${report.errors.map((e) => e.message ?? String(e)).join('; ')}`);
  }
  const units = new Map();
  const seen = new Set();
  walkReport(report, (spec, titles, file) => {
    for (const t of spec.tests ?? []) {
      const project = t.projectName;
      if (typeof project !== 'string' || project === '' || project.includes('/')) {
        throw new Error(`${config}: project name ${JSON.stringify(project)} cannot be a unit id`);
      }
      const key = testKey(config, project, titles);
      if (seen.has(key)) throw new Error(`${config}: two tests share the key ${key}`);
      seen.add(key);
      const id = `${config}/${project}`;
      if (!units.has(id)) units.set(id, { id, config, project, tests: [] });
      units.get(id).tests.push({ key, project, file, titles, grep: grepAlternative(project, file, titles) });
    }
  });
  return [...units.values()].sort((a, b) => byCodeUnit(a.id, b.id));
}

// ---------------------------------------------------------------- table

/**
 * Reads the duration table. Never throws: a missing, empty or corrupt file
 * gives an empty table and says so in status.
 */
export function readTable(path) {
  const empty = { version: 1, source: '', measured: '', units: {}, tests: {} };
  if (!existsSync(path)) return { table: empty, status: 'missing' };
  let raw;
  try {
    raw = readFileSync(path, 'utf8');
  } catch {
    return { table: empty, status: 'unreadable' };
  }
  if (raw.trim() === '') return { table: empty, status: 'empty' };
  let parsed;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { table: empty, status: 'corrupt' };
  }
  return normalizeTable(parsed);
}

/** Keeps only well-formed entries (finite, non-negative milliseconds). */
export function normalizeTable(parsed) {
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    return { table: { version: 1, source: '', measured: '', units: {}, tests: {} }, status: 'corrupt' };
  }
  const clean = (obj) => {
    const out = {};
    if (obj && typeof obj === 'object' && !Array.isArray(obj)) {
      for (const [k, v] of Object.entries(obj)) if (typeof v === 'number' && Number.isFinite(v) && v >= 0) out[k] = Math.round(v);
    }
    return out;
  };
  const table = {
    version: 1,
    source: typeof parsed.source === 'string' ? parsed.source : '',
    measured: typeof parsed.measured === 'string' ? parsed.measured : '',
    units: clean(parsed.units),
    tests: clean(parsed.tests),
  };
  const status = Object.keys(table.units).length === 0 ? 'empty' : 'ok';
  return { table, status };
}

function median(values) {
  if (values.length === 0) return DEFAULT_WEIGHT_MS;
  const s = [...values].sort((a, b) => a - b);
  const m = Math.floor(s.length / 2);
  return s.length % 2 ? s[m] : Math.round((s[m - 1] + s[m]) / 2);
}

// ---------------------------------------------------------------- plan

/**
 * Packs the units onto `shards` shards. Pure: the same units, table, count
 * and split size always give the same plan.
 */
export function planShards(units, table, shards, { splitAbove = SPLIT_ABOVE_MS, tableStatus = 'ok' } = {}) {
  if (!Number.isInteger(shards) || shards < 1 || shards > MAX_SHARDS) {
    throw new Error(`--shards must be an integer from 1 to ${MAX_SHARDS}, got ${shards}`);
  }
  const unitIds = new Set(units.map((u) => u.id));
  const measured = units.filter((u) => Object.hasOwn(table.units, u.id)).map((u) => table.units[u.id]);
  const fallback = median(measured);
  const unmeasured = units.filter((u) => !Object.hasOwn(table.units, u.id)).map((u) => u.id);
  const removed = Object.keys(table.units).filter((id) => !unitIds.has(id)).sort(byCodeUnit);

  const items = [];
  const split = [];
  for (const u of units) {
    const weight = Object.hasOwn(table.units, u.id) ? table.units[u.id] : fallback;
    if (weight > splitAbove && u.tests.length > 1) {
      split.push(u.id);
      const share = Math.round(weight / u.tests.length);
      for (const t of u.tests) {
        const ms = Object.hasOwn(table.tests, t.key) ? table.tests[t.key] : share;
        items.push({ kind: 'test', id: t.key, config: u.config, project: u.project, ms, grep: t.grep });
      }
    } else {
      items.push({ kind: 'unit', id: u.id, config: u.config, project: u.project, ms: weight, tests: u.tests.length });
    }
  }
  items.sort((a, b) => b.ms - a.ms || byCodeUnit(a.id, b.id));

  const bins = Array.from({ length: shards }, (_, i) => ({ shard: i + 1, predictedMs: 0, items: [] }));
  for (const item of items) {
    let best = bins[0];
    for (const b of bins) if (b.predictedMs < best.predictedMs) best = b;
    best.items.push(item);
    best.predictedMs += item.ms;
  }
  for (const b of bins) b.items.sort(itemOrder);

  const plan = {
    version: 1,
    shardCount: shards,
    splitAbove,
    table: { status: tableStatus, source: table.source, measured: table.measured },
    totals: {
      configs: new Set(units.map((u) => u.config)).size,
      projects: units.length,
      tests: units.reduce((n, u) => n + u.tests.length, 0),
      items: items.length,
      predictedMs: items.reduce((n, i) => n + i.ms, 0),
    },
    split,
    unmeasured,
    removed,
    shards: bins,
  };
  const problems = verifyPlan(plan, units);
  if (problems.length) throw new Error(`plan does not cover every unit exactly once:\n${problems.join('\n')}`);
  return plan;
}

function itemOrder(a, b) {
  return byCodeUnit(a.config, b.config) || byCodeUnit(a.kind, b.kind) || byCodeUnit(a.id, b.id);
}

/** In-memory check: every unit whole exactly once, or each of its tests exactly once. */
export function verifyPlan(plan, units) {
  const problems = [];
  const whole = new Map();
  const tests = new Map();
  for (const b of plan.shards) {
    for (const i of b.items) {
      const m = i.kind === 'unit' ? whole : tests;
      m.set(i.id, [...(m.get(i.id) ?? []), b.shard]);
    }
  }
  const known = new Set();
  for (const u of units) {
    known.add(u.id);
    const w = whole.get(u.id) ?? [];
    const keys = u.tests.map((t) => t.key);
    keys.forEach((k) => known.add(k));
    const parts = keys.filter((k) => tests.has(k));
    if (w.length > 1) problems.push(`${u.id}: in shards ${w.join(', ')}`);
    if (w.length === 1 && parts.length) problems.push(`${u.id}: whole and split`);
    if (w.length === 0) {
      for (const k of keys) {
        const s = tests.get(k) ?? [];
        if (s.length !== 1) problems.push(`${k}: in ${s.length ? `shards ${s.join(', ')}` : 'no shard'}`);
      }
    }
  }
  for (const id of [...whole.keys(), ...tests.keys()]) if (!known.has(id)) problems.push(`${id}: not a listed unit or test`);
  return problems;
}

/**
 * The invocations of one shard, in run order: per config, its whole units in
 * one invocation, then its split items in one invocation with a grep.
 */
export function invocationsFor(plan, shard) {
  const bin = plan.shards.find((b) => b.shard === shard);
  if (!bin) throw new Error(`plan has no shard ${shard} (1 to ${plan.shardCount})`);
  const byConfig = new Map();
  for (const i of bin.items) {
    if (!byConfig.has(i.config)) byConfig.set(i.config, { whole: [], split: [] });
    byConfig.get(i.config)[i.kind === 'unit' ? 'whole' : 'split'].push(i);
  }
  const out = [];
  for (const config of [...byConfig.keys()].sort(byCodeUnit)) {
    const { whole, split } = byConfig.get(config);
    if (whole.length) {
      out.push({ config, projects: uniq(whole.map((i) => i.project)), grep: null, items: whole.map((i) => i.id), ms: sum(whole) });
    }
    if (split.length) {
      out.push({ config, projects: uniq(split.map((i) => i.project)), grep: grepFor(split.map((i) => i.grep)), items: split.map((i) => i.id), ms: sum(split) });
    }
  }
  return out;
}

function uniq(xs) {
  return [...new Set(xs)].sort(byCodeUnit);
}

function sum(items) {
  return items.reduce((n, i) => n + i.ms, 0);
}

/** Arguments for `playwright` (after the CLI path) of one invocation. */
export function playwrightArgs(inv, extra = []) {
  const args = ['test', '-c', configPath(inv.config)];
  for (const p of inv.projects) args.push('--project', p);
  if (inv.grep) args.push('--grep', inv.grep);
  return [...args, ...extra];
}

/** Parses --plan: the plan JSON itself (starts with "{") or a file path. */
export function loadPlan(value) {
  if (!value) throw new Error('--plan is required');
  const text = value.trimStart().startsWith('{') ? value : readFileSync(value, 'utf8');
  const plan = JSON.parse(text);
  if (plan?.version !== 1 || !Array.isArray(plan.shards)) throw new Error('not a plan (version 1 with shards)');
  return plan;
}

// ---------------------------------------------------------------- playwright

const playwrightCli = join(webDir, 'node_modules', '@playwright', 'test', 'cli.js');

/** Runs playwright with inherited output; resolves to the exit code. */
export function execPlaywright(args, env) {
  return new Promise((ok) => {
    const child = spawn(process.execPath, [playwrightCli, ...args], { cwd: webDir, env, stdio: 'inherit' });
    child.on('error', () => ok(127));
    child.on('exit', (code, signal) => ok(code ?? (signal ? 128 : 1)));
  });
}

/** Runs `playwright ... --list --reporter=json` and returns the parsed report. */
export function listPlaywright(args, env = process.env) {
  return new Promise((ok, fail) => {
    const child = spawn(process.execPath, [playwrightCli, ...args, '--list', '--reporter=json'], {
      cwd: webDir,
      env,
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    const out = [];
    const err = [];
    child.stdout.on('data', (d) => out.push(d));
    child.stderr.on('data', (d) => err.push(d));
    child.on('error', fail);
    child.on('exit', (code) => {
      const text = Buffer.concat(out).toString('utf8');
      try {
        ok(JSON.parse(text));
      } catch {
        fail(new Error(`playwright ${args.join(' ')} --list exited ${code}: ${Buffer.concat(err).toString('utf8').trim() || text.slice(0, 400)}`));
      }
    });
  });
}

/** Runs fn over xs with at most `limit` in flight; results keep input order. */
export async function mapLimit(xs, limit, fn) {
  const results = new Array(xs.length);
  let next = 0;
  const worker = async () => {
    while (next < xs.length) {
      const i = next++;
      results[i] = await fn(xs[i], i);
    }
  };
  await Promise.all(Array.from({ length: Math.min(limit, xs.length) }, worker));
  return results;
}

/** Lists every config: units sorted by id. */
export async function listUnits(configs = configNames(), list = listPlaywright) {
  const per = await mapLimit(configs, LIST_CONCURRENCY, async (c) => parseList(c, await list(['test', '-c', configPath(c)])));
  return per.flat().sort((a, b) => byCodeUnit(a.id, b.id));
}

// ---------------------------------------------------------------- run

/** Every test of a results.json: { key, unit, project, file, titles, status, ms }. */
export function readResults(report, config) {
  const out = [];
  walkReport(report, (spec, titles, file) => {
    for (const t of spec.tests ?? []) {
      const ms = (t.results ?? []).reduce((n, r) => n + (Number.isFinite(r.duration) ? r.duration : 0), 0);
      const key = testKey(config, t.projectName, titles);
      out.push({ key, unit: unitOfKey(key), project: t.projectName, file, titles, status: t.status, ms });
    }
  });
  return out;
}

function readJson(path) {
  try {
    return JSON.parse(readFileSync(path, 'utf8'));
  } catch {
    return null;
  }
}

/**
 * Shares one invocation's wall time over its tests in proportion to their
 * durations (equal shares when none took time), so a unit's weight includes
 * its part of the setup and start-up cost.
 */
export function shareWallTime(wallMs, tests) {
  const total = tests.reduce((n, t) => n + t.ms, 0);
  const out = {};
  for (const t of tests) out[t.key] = Math.round(total > 0 ? (wallMs * t.ms) / total : wallMs / tests.length);
  return out;
}

/** An empty folder: a reused --out never feeds an old results.json into the verdict. */
function fresh(dir) {
  rmSync(dir, { recursive: true, force: true });
  mkdirSync(dir, { recursive: true });
}

const slug = (s) => s.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '').slice(0, 60);
const minutes = (ms) => `${(ms / 60_000).toFixed(2)} min`;

/**
 * Runs one shard. exec(args, env) resolves to an exit code; the configs write
 * results.json under env.SW_E2E_OUT. Returns the exit code of the shard.
 */
export async function runShard({ plan, shard, out, exec = execPlaywright, env = process.env, now = Date.now, log = console.log }) {
  const invocations = invocationsFor(plan, shard);
  const bin = plan.shards.find((b) => b.shard === shard);
  mkdirSync(out, { recursive: true });
  const group = env.GITHUB_ACTIONS === 'true';
  const timings = {
    version: 1,
    shard,
    run: env.GITHUB_RUN_ID ?? '',
    plannedMs: bin.predictedMs,
    actualMs: 0,
    units: {},
    tests: {},
    invocations: [],
  };
  const failed = [];
  const notes = [];
  let firstPassFailed = false;
  const started = now();

  for (const [n, inv] of invocations.entries()) {
    const dir = join(out, `${String(n + 1).padStart(2, '0')}-${inv.config}${inv.grep ? '-split' : ''}`);
    fresh(dir);
    const args = playwrightArgs(inv);
    if (group) log(`::group::e2e ${inv.config} ${inv.projects.join(' ')}${inv.grep ? ' (split)' : ''}`);
    log(`e2e-shard: playwright ${args.join(' ')}`);
    const t0 = now();
    const code = await exec(args, { ...env, SW_E2E_SKIP_BUILD: '1', SW_E2E_OUT: dir });
    const wall = now() - t0;
    if (group) log('::endgroup::');
    const report = readJson(join(dir, 'results.json'));
    const tests = report ? readResults(report, inv.config) : [];
    const bad = tests.filter((t) => t.status === 'unexpected' || t.status === 'flaky');
    if (code !== 0 || bad.length) firstPassFailed = true;
    if (code !== 0 && bad.length === 0) {
      notes.push(`${inv.config} (${inv.projects.join(', ')}): exit ${code} with no failed test in results.json (setup or config error)`);
    }
    failed.push(...bad.map((t) => ({ ...t, config: inv.config })));
    const shares = shareWallTime(wall, tests);
    Object.assign(timings.tests, shares);
    if (!inv.grep) for (const t of tests) timings.units[t.unit] = (timings.units[t.unit] ?? 0) + shares[t.key];
    timings.invocations.push({ config: inv.config, projects: inv.projects, split: Boolean(inv.grep), ms: wall, exit: code, tests: tests.length });
  }
  timings.actualMs = now() - started;

  const reruns = [];
  for (const [n, t] of failed.entries()) {
    const dir = join(out, 'rerun', `${String(n + 1).padStart(2, '0')}-${t.config}-${slug(t.project)}`);
    fresh(dir);
    const inv = { config: t.config, projects: [t.project], grep: grepFor([grepAlternative(t.project, t.file, t.titles)]) };
    log(`e2e-shard: re-run with full recording: ${t.key}`);
    await exec(playwrightArgs(inv), { ...env, SW_E2E_SKIP_BUILD: '1', SW_E2E_OUT: dir, SW_E2E_RECORD: 'full' });
    const again = readJson(join(dir, 'results.json'));
    const r = again ? readResults(again, t.config).find((x) => x.key === t.key) : undefined;
    const verdict = !r ? 'no result' : r.status === 'expected' ? 'did not reproduce' : r.status === 'skipped' ? 'skipped' : 'reproduced';
    reruns.push({ key: t.key, verdict, dir: relative(out, dir) });
  }

  writeFileSync(join(out, 'timings.json'), JSON.stringify(timings, null, 2) + '\n');

  const lines = [
    `### Browser shard ${shard}`,
    '',
    `Planned ${minutes(timings.plannedMs)}, actual ${minutes(timings.actualMs)} (test invocations only), ${invocations.length} invocation(s).`,
    '',
    '| config | projects | split | exit | tests | time |',
    '|---|---|---|---|---|---|',
    ...timings.invocations.map((i) => `| ${i.config} | ${i.projects.join(', ')} | ${i.split ? 'yes' : 'no'} | ${i.exit} | ${i.tests} | ${minutes(i.ms)} |`),
  ];
  if (notes.length) lines.push('', ...notes.map((x) => `- ${x}`));
  if (reruns.length) {
    lines.push('', 'Failed tests, re-run alone with full recording (the first pass decides the result):', '');
    for (const r of reruns) lines.push(`- ${r.key}: ${r.verdict} (${r.dir})`);
  }
  lines.push('', firstPassFailed ? 'Result: **failed** (first pass).' : 'Result: passed.');
  const text = lines.join('\n');
  log(text);
  appendSummary(env, text);
  return firstPassFailed ? 1 : 0;
}

// ---------------------------------------------------------------- coverage

/**
 * Compares the full list (key → true) with the lists of every invocation of
 * every shard. Returns missing, duplicated and unexpected keys.
 */
export function compareCoverage(fullKeys, shardLists) {
  const where = new Map();
  for (const { shard, keys } of shardLists) for (const k of keys) where.set(k, [...(where.get(k) ?? []), shard]);
  const full = new Set(fullKeys);
  const missing = [...full].filter((k) => !where.has(k)).sort(byCodeUnit);
  const duplicated = [...where.entries()]
    .filter(([, s]) => s.length > 1)
    .map(([key, shards]) => ({ key, shards }))
    .sort((a, b) => byCodeUnit(a.key, b.key));
  const unexpected = [...where.keys()].filter((k) => !full.has(k)).sort(byCodeUnit);
  return { missing, duplicated, unexpected, tests: full.size, projects: new Set([...full].map(unitOfKey)).size };
}

export function coverageReport(c) {
  const ok = !c.missing.length && !c.duplicated.length && !c.unexpected.length;
  const lines = [];
  for (const k of c.missing) lines.push(`missing: ${k}`);
  for (const d of c.duplicated) lines.push(`duplicated: ${d.key} (shards ${d.shards.join(', ')})`);
  for (const k of c.unexpected) lines.push(`unexpected: ${k}`);
  lines.push(
    ok
      ? `${c.tests} tests, ${c.projects} projects, each exactly once`
      : `coverage failed: ${c.missing.length} missing, ${c.duplicated.length} duplicated, ${c.unexpected.length} unexpected of ${c.tests} tests`,
  );
  return { ok, text: lines.join('\n') };
}

export async function coverage(plan, { configs = configNames(), list = listPlaywright } = {}) {
  const full = await mapLimit(configs, LIST_CONCURRENCY, async (c) => parseList(c, await list(['test', '-c', configPath(c)])));
  const fullKeys = full.flat().flatMap((u) => u.tests.map((t) => t.key));
  const jobs = plan.shards.flatMap((b) => invocationsFor(plan, b.shard).map((inv) => ({ shard: b.shard, inv })));
  const lists = await mapLimit(jobs, LIST_CONCURRENCY, async ({ shard, inv }) => ({
    shard,
    keys: parseList(inv.config, await list(playwrightArgs(inv))).flatMap((u) => u.tests.map((t) => t.key)),
  }));
  return compareCoverage(fullKeys, lists);
}

// ---------------------------------------------------------------- refresh

/** Every timings.json under dir (recursive), parsed; unreadable ones skipped. */
export function readTimings(dir) {
  const out = [];
  const visit = (d) => {
    for (const name of readdirSync(d).sort(byCodeUnit)) {
      const p = join(d, name);
      if (statSync(p).isDirectory()) visit(p);
      else if (name === 'timings.json') {
        const t = readJson(p);
        if (t && t.version === 1) out.push(t);
      }
    }
  };
  visit(dir);
  return out;
}

/**
 * Merges shard timings into the table. Whole units take the measured value; a
 * split unit is the sum of its tests over every shard. tests keeps entries
 * only for units above splitAbove. Unmeasured units stay unless prune is given
 * the set of units that exist.
 */
export function refreshTable(table, timingsList, { splitAbove = SPLIT_ABOVE_MS, existing = null, source = 'refresh', measured = '' } = {}) {
  const wholeMs = {};
  const testMs = {};
  for (const t of timingsList) {
    Object.assign(wholeMs, t.units ?? {});
    Object.assign(testMs, t.tests ?? {});
  }
  const unitMs = { ...wholeMs };
  for (const [key, ms] of Object.entries(testMs)) {
    const u = unitOfKey(key);
    if (!Object.hasOwn(wholeMs, u)) unitMs[u] = (unitMs[u] ?? 0) + ms;
  }
  const units = { ...table.units };
  const tests = { ...table.tests };
  for (const [u, ms] of Object.entries(unitMs)) {
    units[u] = Math.round(ms);
    for (const k of Object.keys(tests)) if (unitOfKey(k) === u) delete tests[k];
    if (units[u] > splitAbove) for (const [k, v] of Object.entries(testMs)) if (unitOfKey(k) === u) tests[k] = Math.round(v);
  }
  if (existing) {
    for (const u of Object.keys(units)) if (!existing.has(u)) delete units[u];
    for (const k of Object.keys(tests)) if (!existing.has(unitOfKey(k))) delete tests[k];
  }
  const sorted = (o) => Object.fromEntries(Object.entries(o).sort(([a], [b]) => byCodeUnit(a, b)));
  return { version: 1, source, measured, units: sorted(units), tests: sorted(tests) };
}

// ---------------------------------------------------------------- summary

function appendSummary(env, text) {
  if (env.GITHUB_STEP_SUMMARY) appendFileSync(env.GITHUB_STEP_SUMMARY, text + '\n\n');
}

/** Human summary of a plan. */
export function planSummary(plan, tablePath) {
  const loads = plan.shards.map((b) => b.predictedMs);
  const max = Math.max(...loads);
  const mean = loads.reduce((a, b) => a + b, 0) / loads.length;
  const lines = [
    `plan: ${plan.shardCount} shards, ${plan.totals.configs} configs, ${plan.totals.projects} projects, ${plan.totals.tests} tests, ${plan.totals.items} items` +
      (plan.split.length ? ` (${plan.split.length} projects split per test: ${plan.split.join(', ')})` : ''),
    `table: ${tablePath} ${plan.table.status}` +
      (plan.table.source ? ` (source ${plan.table.source}${plan.table.measured ? `, measured ${plan.table.measured}` : ''})` : '') +
      `; unmeasured ${plan.unmeasured.length}, removed ${plan.removed.length}`,
  ];
  if (plan.unmeasured.length) lines.push(`unmeasured (weighed as the median): ${plan.unmeasured.join(', ')}`);
  if (plan.removed.length) lines.push(`removed (in the table, not listed; ignored): ${plan.removed.join(', ')}`);
  lines.push(`predicted: max ${minutes(max)}, mean ${minutes(mean)}, max/mean ${(max / mean).toFixed(2)}`);
  for (const b of plan.shards) lines.push(`shard ${String(b.shard).padStart(2)}  ${minutes(b.predictedMs)}  ${b.items.map((i) => i.id).join(', ') || '(empty)'}`);
  return lines.join('\n');
}

// ---------------------------------------------------------------- cli

export function parseArgs(argv) {
  const opts = { _: [] };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (!a.startsWith('--')) {
      opts._.push(a);
      continue;
    }
    const eq = a.indexOf('=');
    const name = eq > 0 ? a.slice(2, eq) : a.slice(2);
    if (name === 'prune') opts.prune = true;
    else if (eq > 0) opts[name] = a.slice(eq + 1);
    else if (i + 1 < argv.length) opts[name] = argv[++i];
    else throw new Error(`--${name} needs a value`);
  }
  return opts;
}

function toInt(name, v) {
  if (typeof v !== 'string' || !/^\d+$/.test(v)) throw new Error(`--${name} must be a whole number`);
  return Number(v);
}

export async function main(argv, env = process.env) {
  const [cmd, ...rest] = argv;
  const opts = parseArgs(rest);
  if (cmd === 'plan') {
    const tablePath = resolve(opts.table ?? defaultTable);
    const { table, status } = readTable(tablePath);
    const units = await listUnits();
    const plan = planShards(units, table, toInt('shards', opts.shards), { tableStatus: status });
    const json = JSON.stringify(plan);
    if (opts.out) writeFileSync(resolve(opts.out), json + '\n');
    if (opts['github-output']) {
      appendFileSync(resolve(opts['github-output']), `shards=${JSON.stringify(plan.shards.map((b) => b.shard))}\nplan=${json}\n`);
    }
    const shown = relative(process.cwd(), tablePath);
    const text = planSummary(plan, shown && !shown.startsWith('..') ? shown : tablePath);
    console.log(text);
    return 0;
  }
  if (cmd === 'run') {
    if (!opts.out) throw new Error('--out is required');
    return runShard({ plan: loadPlan(opts.plan), shard: toInt('shard', opts.shard), out: resolve(opts.out), env });
  }
  if (cmd === 'coverage') {
    const { ok, text } = coverageReport(await coverage(loadPlan(opts.plan)));
    console.log(text);
    appendSummary(env, ['### Browser shard coverage', '', '```', text, '```'].join('\n'));
    return ok ? 0 : 1;
  }
  if (cmd === 'refresh') {
    const dir = opts._[0];
    if (!dir) throw new Error('refresh needs the folder of downloaded e2e-timings-* artifacts');
    const tablePath = resolve(opts.table ?? defaultTable);
    const { table } = readTable(tablePath);
    const timings = readTimings(resolve(dir));
    if (!timings.length) throw new Error(`no timings.json under ${dir}`);
    const runs = [...new Set(timings.map((t) => t.run).filter(Boolean))].sort(byCodeUnit);
    const existing = opts.prune ? new Set((await listUnits()).map((u) => u.id)) : null;
    const next = refreshTable(table, timings, {
      existing,
      source: runs.length ? `run ${runs.join(', ')}` : 'refresh',
      measured: new Date().toISOString().slice(0, 10),
    });
    writeFileSync(tablePath, JSON.stringify(next, null, 2) + '\n');
    console.log(`refresh: ${timings.length} timings file(s), ${Object.keys(next.units).length} units, ${Object.keys(next.tests).length} tests -> ${tablePath}`);
    return 0;
  }
  throw new Error('usage: e2e-shard.mjs plan --shards N | run --plan PLAN --shard K --out DIR | coverage --plan PLAN | refresh DIR [--prune]');
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main(process.argv.slice(2)).then(
    (code) => process.exit(code),
    (err) => {
      console.error(`e2e-shard: ${err instanceof Error ? err.message : String(err)}`);
      process.exit(1);
    },
  );
}
