// @vitest-environment node
// FR-84, NFR-08 (change speed-up-browser-checks): the browser shard planner,
// runner and coverage proof. Spec release-artifacts, requirements "Browser
// checks run as shards behind one check" (every scenario) and "CI records
// artifacts only on failure" (Re-run passes).
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import {
  DEFAULT_WEIGHT_MS,
  SPLIT_ABOVE_MS,
  compareCoverage,
  coverage,
  coverageReport,
  escapeRegExp,
  grepAlternative,
  grepFor,
  invocationsFor,
  loadPlan,
  parseArgs,
  parseList,
  planShards,
  playwrightArgs,
  readTable,
  readTimings,
  refreshTable,
  runShard,
  shareWallTime,
  unitOfKey,
  verifyPlan,
} from './e2e-shard.mjs';

// ------------------------------------------------------------ fake Playwright

/** A config: one spec file, specs [{ titles, tags }], run on every project. */
function fakeConfig(name, projects, specs) {
  return { name, file: `${name}.spec.ts`, projects, specs };
}

/** The JSON report `playwright test --list --reporter=json` would print. */
function listReport(cfg, keep = () => true) {
  const specs = [];
  for (const s of cfg.specs) {
    const tests = cfg.projects.filter((p) => keep(p, s)).map((p) => ({ projectName: p, projectId: p, results: [], status: 'skipped' }));
    if (tests.length) specs.push({ title: s.titles.at(-1), tags: s.tags ?? [], tests, file: cfg.file });
  }
  return { config: {}, suites: specs.length ? [{ title: cfg.file, file: cfg.file, specs, suites: [] }] : [], errors: [], stats: {} };
}

/** Playwright's grep title: root '', project, file, titles, tags; joined by spaces. */
function grepTitle(cfg, project, spec) {
  return ['', project, cfg.file, ...spec.titles, ...(spec.tags ?? []).map((t) => `@${t}`)].join(' ');
}

/** Playwright's forceRegExp for --grep. */
function forceRegExp(pattern) {
  const m = pattern.match(/^\/(.*)\/([gi]*)$/);
  return m ? new RegExp(m[1], m[2]) : new RegExp(pattern, 'gi');
}

function argValues(args, flag) {
  const out = [];
  for (let i = 0; i < args.length; i++) if (args[i] === flag) out.push(args[i + 1]);
  return out;
}

/** A list function over fake configs that filters like Playwright does. */
function fakeList(configs) {
  return async (args) => {
    const path = argValues(args, '-c')[0];
    const name = /^e2e\/playwright\.(.+)\.config\.ts$/.exec(path)[1];
    const cfg = configs.find((c) => c.name === name);
    const projects = argValues(args, '--project');
    const grep = argValues(args, '--grep')[0];
    const re = grep ? forceRegExp(grep) : null;
    return listReport(cfg, (p, s) => (!projects.length || projects.includes(p)) && (!re || ((re.lastIndex = 0), re.test(grepTitle(cfg, p, s)))));
  };
}

const CONFIGS = [
  fakeConfig('alpha', ['1280-light', '1280-dark', '400-light'], [
    { titles: ['alpha › one'] },
    { titles: ['alpha › two'], tags: ['FR-1'] },
  ]),
  fakeConfig('demo', ['1280-light', '1280-dark'], [
    { titles: ['demo › Scrub in the demo'], tags: ['FR-72', 'FR-73'] },
    { titles: ['demo › Scrub in the demo again'] },
    { titles: ['demo › Approval (card).x'] },
    { titles: ['demo › No egress'], tags: ['NFR-10'] },
  ]),
  fakeConfig('tiny', ['1280-light'], [{ titles: ['tiny › only'] }]),
];

function unitsOf(configs = CONFIGS) {
  return configs.flatMap((c) => parseList(c.name, listReport(c))).sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
}

function table(units = {}, tests = {}) {
  return { version: 1, source: 'test', measured: '2026-12-07', units, tests };
}

const allKeys = (units) => units.flatMap((u) => u.tests.map((t) => t.key));

/** Every listed test reached by the plan, through the invocations' real arguments. */
async function coveredKeys(plan, configs = CONFIGS) {
  const list = fakeList(configs);
  const keys = [];
  for (const b of plan.shards) {
    for (const inv of invocationsFor(plan, b.shard)) {
      keys.push(...parseList(inv.config, await list(playwrightArgs(inv))).flatMap((u) => u.tests.map((t) => t.key)));
    }
  }
  return keys;
}

const tmp = [];
function scratch() {
  const d = mkdtempSync(join(tmpdir(), 'e2e-shard-test-'));
  tmp.push(d);
  return d;
}
afterEach(() => {
  while (tmp.length) rmSync(tmp.pop(), { recursive: true, force: true });
});

// ------------------------------------------------------------ plan

describe('plan (FR-84, NFR-08)', () => {
  const heavy = table(
    {
      'alpha/1280-dark': 40_000,
      'alpha/1280-light': 30_000,
      'alpha/400-light': 20_000,
      'demo/1280-dark': 150_000,
      'demo/1280-light': 150_000,
      'tiny/1280-light': 5_000,
    },
    { 'demo/1280-light/demo › Scrub in the demo': 114_000 },
  );

  it('gives the same plan twice for the same input (Same plan every time)', () => {
    const a = planShards(unitsOf(), heavy, 4);
    const b = planShards(unitsOf(), structuredClone(heavy), 4);
    expect(b).toEqual(a);
    expect(JSON.stringify(b)).toBe(JSON.stringify(a));
  });

  it('packs longest first onto the lightest shard, lowest index on ties', () => {
    const units = unitsOf([fakeConfig('c', ['a', 'b', 'c', 'd'], [{ titles: ['t'] }])]);
    const plan = planShards(units, table({ 'c/a': 30, 'c/b': 20, 'c/c': 20, 'c/d': 10 }), 2);
    // a(30) -> 1; b(20) -> 2; c(20) -> 2 (20 < 30); d(10) -> 1 (30 < 40)
    expect(plan.shards.map((s) => s.items.map((i) => i.id))).toEqual([['c/a', 'c/d'], ['c/b', 'c/c']]);
    expect(plan.shards.map((s) => s.predictedMs)).toEqual([40, 40]);
    // equal weights: id order, each onto the lowest free index
    const tie = planShards(units, table({ 'c/a': 10, 'c/b': 10, 'c/c': 10, 'c/d': 10 }), 3);
    expect(tie.shards.map((s) => s.items.map((i) => i.id))).toEqual([['c/a', 'c/d'], ['c/b'], ['c/c']]);
  });

  const cases = [
    ['a missing table', () => readTable(join(scratch(), 'none.json'))],
    ['an empty table', () => { const p = join(scratch(), 't.json'); writeFileSync(p, ''); return readTable(p); }],
    ['a corrupt table', () => { const p = join(scratch(), 't.json'); writeFileSync(p, '{"units": '); return readTable(p); }],
    ['a table naming a removed project', () => ({ table: table({ ...heavy.units, 'alpha/320-light': 9_000, 'gone/1280-light': 1 }), status: 'ok' })],
    ['a table missing a new project', () => { const t = structuredClone(heavy); delete t.units['alpha/400-light']; return { table: t, status: 'ok' }; }],
    ['a table with units above splitAbove', () => ({ table: heavy, status: 'ok' })],
  ];
  for (const [name, load] of cases) {
    it(`covers every unit exactly once with ${name} (Duration table missing or stale)`, async () => {
      const { table: t, status } = load();
      const units = unitsOf();
      const plan = planShards(units, t, 3, { tableStatus: status });
      expect(verifyPlan(plan, units)).toEqual([]);
      const keys = await coveredKeys(plan);
      expect(keys.sort()).toEqual(allKeys(units).sort());
      expect(compareCoverage(allKeys(units), [{ shard: 0, keys }]).duplicated).toEqual([]);
    });
  }

  it('reports the table state, unmeasured units at the median, and removed units', () => {
    expect(readTable(join(scratch(), 'none.json')).status).toBe('missing');
    const units = unitsOf();
    const none = planShards(units, table(), 2);
    expect(none.unmeasured).toHaveLength(units.length);
    expect(none.totals.predictedMs).toBe(units.length * DEFAULT_WEIGHT_MS);

    const t = table({ 'alpha/1280-dark': 10, 'alpha/1280-light': 30, 'alpha/400-light': 20, 'gone/x': 5 });
    const plan = planShards(units, t, 2);
    expect(plan.removed).toEqual(['gone/x']);
    expect(plan.unmeasured).toEqual(['demo/1280-dark', 'demo/1280-light', 'tiny/1280-light']);
    const weight = (id) => plan.shards.flatMap((s) => s.items).find((i) => i.id === id).ms;
    expect(weight('tiny/1280-light')).toBe(20); // median of 10, 20, 30
  });

  it('splits a heavy project per test, each test exactly once (A heavy project is split)', () => {
    const units = unitsOf();
    const plan = planShards(units, heavy, 20);
    expect(plan.split).toEqual(['demo/1280-dark', 'demo/1280-light']);
    const items = plan.shards.flatMap((s) => s.items);
    const demoTests = units.filter((u) => u.config === 'demo').flatMap((u) => u.tests.map((t) => t.key));
    expect(items.filter((i) => i.kind === 'test').map((i) => i.id).sort()).toEqual(demoTests.sort());
    expect(items.some((i) => i.kind === 'unit' && i.config === 'demo')).toBe(false);
    // the tests table weighs the named test; the others get an equal share
    expect(items.find((i) => i.id === 'demo/1280-light/demo › Scrub in the demo').ms).toBe(114_000);
    expect(items.find((i) => i.id === 'demo/1280-dark/demo › Scrub in the demo').ms).toBe(150_000 / 4);
    expect(plan.splitAbove).toBe(SPLIT_ABOVE_MS);
  });

  it('keeps a heavy project with one test whole', () => {
    const small = Object.fromEntries(unitsOf().map((u) => [u.id, 1_000]));
    const plan = planShards(unitsOf(), table({ ...small, 'tiny/1280-light': 500_000 }), 2);
    expect(plan.split).toEqual([]);
    expect(plan.shards.flatMap((s) => s.items).find((i) => i.id === 'tiny/1280-light').ms).toBe(500_000);
  });

  it('works with one shard and with more shards than items', async () => {
    const units = unitsOf();
    const one = planShards(units, heavy, 1);
    expect(one.shards).toHaveLength(1);
    expect((await coveredKeys(one)).sort()).toEqual(allKeys(units).sort());

    const many = planShards(units, heavy, 40);
    expect(many.shards).toHaveLength(40);
    expect(many.shards.filter((s) => s.items.length === 0).length).toBe(40 - many.totals.items);
    const empty = many.shards.find((s) => s.items.length === 0);
    expect(invocationsFor(many, empty.shard)).toEqual([]);
    expect((await coveredKeys(many)).sort()).toEqual(allKeys(units).sort());
  });

  it('rejects a shard count that is not 1 to 256', () => {
    for (const n of [0, -1, 1.5, 257, Number.NaN]) expect(() => planShards(unitsOf(), heavy, n)).toThrow(/--shards/);
  });

  it('groups whole units per config and split items with an anchored grep', () => {
    const plan = planShards(unitsOf(), heavy, 1);
    const invs = invocationsFor(plan, 1);
    expect(invs.map((i) => [i.config, i.projects, Boolean(i.grep)])).toEqual([
      ['alpha', ['1280-dark', '1280-light', '400-light'], false],
      ['demo', ['1280-dark', '1280-light'], true],
      ['tiny', ['1280-light'], false],
    ]);
    expect(playwrightArgs(invs[0])).toEqual([
      'test', '-c', 'e2e/playwright.alpha.config.ts', '--project', '1280-dark', '--project', '1280-light', '--project', '400-light',
    ]);
    expect(invs[1].grep.startsWith('/^') && invs[1].grep.endsWith('$/')).toBe(true);
  });

  it('verifyPlan names a dropped, doubled or foreign item', () => {
    const units = unitsOf();
    const plan = planShards(units, heavy, 3);
    const broken = structuredClone(plan);
    const moved = broken.shards[0].items.shift();
    broken.shards[1].items.push({ ...moved }, { ...moved });
    broken.shards[2].items.push({ kind: 'unit', id: 'ghost/x', config: 'ghost', project: 'x', ms: 1 });
    const problems = verifyPlan(broken, units).join('\n');
    expect(problems).toContain(moved.id);
    expect(problems).toContain('ghost/x: not a listed unit or test');
  });
});

// ------------------------------------------------------------ grep

describe('grep of one title (A heavy project is split)', () => {
  const cfg = fakeConfig('g', ['p', 'p-id'], [
    { titles: ['g › a (b).c › d'] },
    { titles: ['g › a (b)xc › d'] },
    { titles: ['g › a (b).c › d extra'] },
    { titles: ['x g › a (b).c › d'] },
    { titles: ['g › [q]+ $1 ^ | \\ / {2} *?'], tags: ['FR-1', 'SEC-2'] },
  ]);
  const re = (project, titles) => forceRegExp(grepFor([grepAlternative(project, cfg.file, titles)]));

  for (const spec of cfg.specs) {
    it(`matches only ${JSON.stringify(spec.titles[0])} on its project`, () => {
      const r = re('p', spec.titles);
      const hits = [];
      for (const p of cfg.projects) for (const s of cfg.specs) if (((r.lastIndex = 0), r.test(grepTitle(cfg, p, s)))) hits.push([p, s.titles[0]]);
      expect(hits).toEqual([['p', spec.titles[0]]]);
    });
  }

  it('is case-sensitive (the /…/ form has no i flag)', () => {
    expect(re('p', ['g › a (b).c › d']).test(grepTitle(cfg, 'p', { titles: ['G › A (b).c › d'] }))).toBe(false);
  });

  it('escapes every regular-expression character', () => {
    const s = '.*+?^${}()|[]\\/';
    expect(new RegExp(`^${escapeRegExp(s)}$`).test(s)).toBe(true);
  });
});

// ------------------------------------------------------------ coverage

describe('coverage (Coverage check names a gap or a duplicate)', () => {
  it('passes for a real plan through the invocation arguments', async () => {
    const units = unitsOf();
    const plan = planShards(units, table({ 'demo/1280-dark': 200_000, 'demo/1280-light': 200_000 }), 5);
    const c = await coverage(plan, { configs: CONFIGS.map((x) => x.name), list: fakeList(CONFIGS) });
    const { ok, text } = coverageReport(c);
    expect(ok).toBe(true);
    expect(text).toBe(`${allKeys(units).length} tests, ${units.length} projects, each exactly once`);
  });

  it('names a dropped and a doubled test and fails', async () => {
    const units = unitsOf();
    const plan = planShards(units, table({ 'demo/1280-dark': 200_000, 'demo/1280-light': 200_000 }), 3);
    const broken = structuredClone(plan);
    // drop one split test, run a whole unit twice
    const s0 = broken.shards.find((s) => s.items.some((i) => i.kind === 'test'));
    const dropped = s0.items.find((i) => i.kind === 'test');
    s0.items = s0.items.filter((i) => i !== dropped);
    const whole = broken.shards.flatMap((s) => s.items).find((i) => i.id === 'tiny/1280-light');
    const other = broken.shards.find((s) => !s.items.some((i) => i.id === 'tiny/1280-light'));
    other.items.push({ ...whole });

    const c = await coverage(broken, { configs: CONFIGS.map((x) => x.name), list: fakeList(CONFIGS) });
    expect(c.missing).toEqual([dropped.id]);
    expect(c.duplicated.map((d) => d.key)).toEqual(['tiny/1280-light/tiny › only']);
    const { ok, text } = coverageReport(c);
    expect(ok).toBe(false);
    expect(text).toContain(`missing: ${dropped.id}`);
    expect(text).toContain('duplicated: tiny/1280-light/tiny › only (shards');
  });

  it('names a config on disk that the plan forgot', async () => {
    const units = unitsOf(CONFIGS.slice(0, 2));
    const plan = planShards(units, table(), 2);
    const c = await coverage(plan, { configs: CONFIGS.map((x) => x.name), list: fakeList(CONFIGS) });
    expect(c.missing).toEqual(['tiny/1280-light/tiny › only']);
  });
});

// ------------------------------------------------------------ run

/** exec stub: writes results.json with the given status per test, records calls. */
function fakeExec(configs, statusOf) {
  const calls = [];
  const exec = async (args, env) => {
    calls.push({ args, env });
    const report = await fakeList(configs)(args);
    let failed = false;
    for (const suite of report.suites) {
      for (const spec of suite.specs) {
        for (const t of spec.tests) {
          const status = statusOf(t.projectName, spec.title, env);
          t.status = status;
          t.results = [{ duration: 1000, status: status === 'unexpected' ? 'failed' : 'passed' }];
          if (status === 'unexpected') failed = true;
        }
      }
    }
    mkdirSync(env.SW_E2E_OUT, { recursive: true });
    writeFileSync(join(env.SW_E2E_OUT, 'results.json'), JSON.stringify(report));
    return failed ? 1 : 0;
  };
  return { exec, calls };
}

function clock(step = 500) {
  let t = 0;
  return () => (t += step);
}

describe('run (CI records artifacts only on failure)', () => {
  const units = unitsOf();
  const weights = Object.fromEntries(units.map((u) => [u.id, u.config === 'demo' ? 200_000 : 10_000]));
  const plan = planShards(units, table(weights), 1);

  it('passes, runs every invocation once with SW_E2E_SKIP_BUILD=1, and writes timings', async () => {
    const out = scratch();
    const { exec, calls } = fakeExec(CONFIGS, () => 'expected');
    const logs = [];
    const code = await runShard({ plan, shard: 1, out, exec, env: { CI: 'true' }, now: clock(), log: (l) => logs.push(l) });
    expect(code).toBe(0);
    expect(calls).toHaveLength(invocationsFor(plan, 1).length);
    expect(new Set(calls.map((c) => c.env.SW_E2E_OUT)).size).toBe(calls.length);
    for (const c of calls) {
      expect(c.env.SW_E2E_SKIP_BUILD).toBe('1');
      expect(c.env.SW_E2E_RECORD).toBeUndefined();
      expect(c.env.SW_E2E_OUT.startsWith(out)).toBe(true);
    }
    const timings = JSON.parse(readFileSync(join(out, 'timings.json'), 'utf8'));
    expect(Object.keys(timings.tests).sort()).toEqual(allKeys(units).sort());
    expect(Object.keys(timings.units).sort()).toEqual(['alpha/1280-dark', 'alpha/1280-light', 'alpha/400-light', 'tiny/1280-light']);
    expect(logs.join('\n')).toContain('Result: passed.');
  });

  it('fails on the first pass even when the re-run passes, and re-runs only the failed test with full recording (Re-run passes)', async () => {
    const out = scratch();
    const target = 'demo › No egress';
    const { exec, calls } = fakeExec(CONFIGS, (p, title, env) =>
      p === '1280-dark' && title === target && env.SW_E2E_RECORD !== 'full' ? 'unexpected' : 'expected',
    );
    const logs = [];
    const code = await runShard({ plan, shard: 1, out, exec, env: { CI: 'true' }, now: clock(), log: (l) => logs.push(l) });
    expect(code).toBe(1);
    const reruns = calls.filter((c) => c.env.SW_E2E_RECORD === 'full');
    expect(reruns).toHaveLength(1);
    const r = reruns[0];
    expect(r.env.SW_E2E_OUT.startsWith(join(out, 'rerun'))).toBe(true);
    expect(argValues(r.args, '--project')).toEqual(['1280-dark']);
    const rerunList = await fakeList(CONFIGS)(r.args);
    expect(parseList('demo', rerunList).flatMap((u) => u.tests.map((t) => t.key))).toEqual([`demo/1280-dark/${target}`]);
    expect(logs.join('\n')).toContain(`demo/1280-dark/${target}: did not reproduce`);
    expect(logs.join('\n')).toContain('Result: **failed** (first pass).');
  });

  it('says reproduced when the re-run fails too, and continues after a failure', async () => {
    const out = scratch();
    const { exec, calls } = fakeExec(CONFIGS, (p, title) => (title === 'alpha › one' && p === '400-light' ? 'unexpected' : 'expected'));
    const logs = [];
    const code = await runShard({ plan, shard: 1, out, exec, env: {}, now: clock(), log: (l) => logs.push(l) });
    expect(code).toBe(1);
    // alpha failed first, demo and tiny still ran
    expect(calls.filter((c) => c.env.SW_E2E_RECORD !== 'full')).toHaveLength(invocationsFor(plan, 1).length);
    expect(logs.join('\n')).toContain('alpha/400-light/alpha › one: reproduced');
  });

  it('fails a shard whose invocation exits non-zero with no results (setup error)', async () => {
    const out = scratch();
    const exec = async () => 1;
    const logs = [];
    const code = await runShard({ plan, shard: 1, out, exec, env: {}, now: clock(), log: (l) => logs.push(l) });
    expect(code).toBe(1);
    expect(logs.join('\n')).toContain('setup or config error');
  });

  it('never reads a results.json left in a reused --out folder', async () => {
    const out = scratch();
    const { exec } = fakeExec(CONFIGS, (p, title) => (title === 'tiny › only' ? 'unexpected' : 'expected'));
    expect(await runShard({ plan, shard: 1, out, exec, env: {}, now: clock(), log: () => {} })).toBe(1);
    // second run in the same folder: every invocation crashes before writing results
    const logs = [];
    expect(await runShard({ plan, shard: 1, out, exec: async () => 1, env: {}, now: clock(), log: (l) => logs.push(l) })).toBe(1);
    expect(logs.join('\n')).not.toContain('reproduced');
    expect(JSON.parse(readFileSync(join(out, 'timings.json'), 'utf8')).tests).toEqual({});
  });

  it('appends the summary to GITHUB_STEP_SUMMARY when set', async () => {
    const out = scratch();
    const summary = join(out, 'summary.md');
    const { exec } = fakeExec(CONFIGS, () => 'expected');
    await runShard({ plan, shard: 1, out, exec, env: { GITHUB_STEP_SUMMARY: summary }, now: clock(), log: () => {} });
    expect(readFileSync(summary, 'utf8')).toContain('### Browser shard 1');
  });
});

// ------------------------------------------------------------ refresh

describe('refresh (Duration table missing or stale)', () => {
  const timingsA = {
    version: 1,
    shard: 1,
    units: { 'alpha/1280-dark': 41_000 },
    tests: {
      'alpha/1280-dark/alpha › one': 20_000,
      'alpha/1280-dark/alpha › two': 21_000,
      'demo/1280-dark/demo › Scrub in the demo': 120_000,
    },
  };
  const timingsB = {
    version: 1,
    shard: 2,
    units: {},
    tests: { 'demo/1280-dark/demo › No egress': 10_000 },
  };
  const old = table(
    { 'alpha/1280-dark': 1, 'tiny/1280-light': 5_000, 'gone/x': 7, 'demo/1280-dark': 1 },
    { 'demo/1280-dark/demo › Old title': 3, 'gone/x/t': 7 },
  );

  it('keeps units it did not measure, sums a split unit over shards, keeps tests only above splitAbove', () => {
    const next = refreshTable(old, [timingsA, timingsB], { source: 'run 1', measured: '2026-12-08' });
    expect(next.units).toEqual({ 'alpha/1280-dark': 41_000, 'demo/1280-dark': 130_000, 'gone/x': 7, 'tiny/1280-light': 5_000 });
    expect(next.tests).toEqual({
      'demo/1280-dark/demo › No egress': 10_000,
      'demo/1280-dark/demo › Scrub in the demo': 120_000,
      'gone/x/t': 7,
    });
    expect(next.source).toBe('run 1');
    expect(next.measured).toBe('2026-12-08');
  });

  it('--prune drops units and tests of removed projects', () => {
    const existing = new Set(['alpha/1280-dark', 'demo/1280-dark', 'tiny/1280-light']);
    const next = refreshTable(old, [timingsA, timingsB], { existing });
    expect(Object.keys(next.units)).toEqual(['alpha/1280-dark', 'demo/1280-dark', 'tiny/1280-light']);
    expect(Object.keys(next.tests).some((k) => k.startsWith('gone/'))).toBe(false);
  });

  it('reads every timings.json under a download folder', () => {
    const dir = scratch();
    mkdirSync(join(dir, 'e2e-timings-1'));
    mkdirSync(join(dir, 'e2e-timings-2'));
    writeFileSync(join(dir, 'e2e-timings-1', 'timings.json'), JSON.stringify(timingsA));
    writeFileSync(join(dir, 'e2e-timings-2', 'timings.json'), JSON.stringify(timingsB));
    writeFileSync(join(dir, 'e2e-timings-2', 'other.json'), '{}');
    expect(readTimings(dir).map((t) => t.shard)).toEqual([1, 2]);
  });
});

// ------------------------------------------------------------ helpers

describe('helpers', () => {
  it('shares wall time in proportion to test durations', () => {
    expect(shareWallTime(10_000, [{ key: 'a', ms: 1_000 }, { key: 'b', ms: 3_000 }])).toEqual({ a: 2_500, b: 7_500 });
    expect(shareWallTime(900, [{ key: 'a', ms: 0 }, { key: 'b', ms: 0 }, { key: 'c', ms: 0 }])).toEqual({ a: 300, b: 300, c: 300 });
  });

  it('finds the unit of a test key whose title has a slash', () => {
    expect(unitOfKey('cfg/proj/a › b/c')).toBe('cfg/proj');
  });

  it('loads a plan from JSON text or a file', () => {
    const plan = planShards(unitsOf(), table(), 2);
    const p = join(scratch(), 'plan.json');
    writeFileSync(p, JSON.stringify(plan));
    expect(loadPlan(JSON.stringify(plan))).toEqual(plan);
    expect(loadPlan(p)).toEqual(plan);
    expect(() => loadPlan('{"version":2}')).toThrow(/not a plan/);
  });

  it('parses flags', () => {
    expect(parseArgs(['--shards', '20', '--out=p.json', 'dir', '--prune'])).toEqual({ _: ['dir'], shards: '20', out: 'p.json', prune: true });
    expect(() => parseArgs(['--shards'])).toThrow(/needs a value/);
  });

  it('parseList refuses a report with errors or duplicate keys', () => {
    expect(() => parseList('x', { suites: [], errors: [{ message: 'boom' }] })).toThrow(/boom/);
    const cfg = fakeConfig('d', ['p'], [{ titles: ['same'] }, { titles: ['same'] }]);
    expect(() => parseList('d', listReport(cfg))).toThrow(/two tests share the key/);
  });

  it('normalises a table: drops bad entries', () => {
    const p = join(scratch(), 't.json');
    writeFileSync(p, JSON.stringify({ units: { a: 1.4, b: -1, c: 'x', d: Infinity }, tests: [] }));
    const { table: t, status } = readTable(p);
    expect(status).toBe('ok');
    expect(t.units).toEqual({ a: 1 });
    expect(t.tests).toEqual({});
  });
});
