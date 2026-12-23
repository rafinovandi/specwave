// Global setup for playwright.agent-detail-dismiss.config.ts. Uses the binary
// `make build` left in dist/ (it runs `make build` itself unless
// SW_E2E_SKIP_BUILD=1), then starts `<binary> serve --port 0 --open=false`
// from a scratch project under SW_E2E_OUT, so its store and run files stay
// there. The server gets a clean environment: an empty HOME and
// XDG_CONFIG_HOME under SW_E2E_OUT and no SPECWAVE_* variables, so no user
// configuration applies (store.capture_content keeps its default, true).
// The scratch project's own .specwave/config.yaml turns steering on
// (interaction.steer: true, docs/CONFIG.md), so the drawer's note box takes
// text: "Unsent note kept" and "Unsent note kept on a click of the open card"
// type a real draft.
// --port 0 never takes 4777; the chosen port is read from run/server.json.
//
// Copied from crew-wires-drawer.setup.ts, whose steering lines the change
// first added there (tasks.md 3.6, user decision 2026-12-19: the files owned by
// crew-wires-drawer stay as on main).
//
// Exposed to workers through process.env:
//   SW_E2E_BASE_URL     http://127.0.0.1:<port>
//   SW_E2E_DISMISS_RUN  the server's run dir (token, 0600; never logged)
//   SW_E2E_BLOCKED_LOG  JSON lines, one per blocked non-loopback request
//   SW_E2E_AXE_LOG      JSON lines, one per axe scan
//
// Teardown interrupts the server and fails the run unless it stopped, or if
// any non-loopback request was blocked (NFR-10).
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { createWriteStream, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { NAME } from '../src/brand';
import { outRoot, repoRoot } from './support/server';

function waitExit(child: ChildProcess, ms: number): Promise<boolean> {
  if (child.exitCode !== null || child.signalCode !== null) return Promise.resolve(true);
  return new Promise((ok) => {
    const timer = setTimeout(() => ok(false), ms);
    child.once('exit', () => {
      clearTimeout(timer);
      ok(true);
    });
  });
}

export default async function globalSetup(): Promise<() => Promise<void>> {
  const out = outRoot('agent-detail-dismiss');
  mkdirSync(out, { recursive: true });

  if (process.env.SW_E2E_SKIP_BUILD !== '1') {
    const build = spawnSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
    if (build.status !== 0) throw new Error(`make build failed (exit ${build.status})`);
  }
  const exe = process.platform === 'win32' ? '.exe' : '';
  const bin = resolve(process.env.SW_E2E_BIN ?? join(repoRoot, 'dist', NAME + exe));
  if (!existsSync(bin)) throw new Error(`binary not found: ${bin}`);

  // A new scratch project and home every run, so the dashboard starts with no session data.
  const project = join(out, 'project');
  const home = join(out, 'home');
  rmSync(project, { recursive: true, force: true });
  rmSync(home, { recursive: true, force: true });
  mkdirSync(project, { recursive: true });
  mkdirSync(join(home, '.config'), { recursive: true });
  // Steering on from the project file (the store keeps the 0700 dir as it is; the file is 0600 like the rest).
  mkdirSync(join(project, `.${NAME}`), { recursive: true, mode: 0o700 });
  writeFileSync(join(project, `.${NAME}`, 'config.yaml'), 'interaction:\n  steer: true\n', { mode: 0o600 });

  const blockedLog = join(out, 'blocked-requests.jsonl');
  const axeLog = join(out, 'axe.jsonl');
  writeFileSync(blockedLog, '');
  writeFileSync(axeLog, '');

  const env: NodeJS.ProcessEnv = {
    PATH: process.platform === 'win32' ? (process.env.PATH ?? '') : '/usr/bin:/bin:/usr/sbin:/sbin',
    HOME: home,
    USERPROFILE: home,
    XDG_CONFIG_HOME: join(home, '.config'),
    TMPDIR: process.env.TMPDIR ?? '/tmp',
  };
  if (process.env.SystemRoot) env.SystemRoot = process.env.SystemRoot;

  const log = createWriteStream(join(out, 'server.log'));
  const child = spawn(bin, ['serve', '--port', '0', '--open=false'], { cwd: project, env, stdio: ['ignore', 'pipe', 'pipe'] });
  child.stdout?.pipe(log);
  child.stderr?.pipe(log);

  const run = join(project, `.${NAME}`, 'run');
  const serverJson = join(run, 'server.json');
  let base = '';
  const deadline = Date.now() + 15_000;
  let last = '';
  while (base === '') {
    if (child.exitCode !== null) throw new Error(`serve exited early with code ${child.exitCode}`);
    if (Date.now() > deadline) {
      child.kill('SIGKILL');
      throw new Error(`serve --port 0 not healthy after 15 s (${last})`);
    }
    try {
      const info = JSON.parse(readFileSync(serverJson, 'utf8')) as { port: number; pid: number; host: string };
      if (info.pid !== child.pid) throw new Error(`server.json pid ${info.pid} is not ${child.pid}`);
      if (info.port === 4777 || !(info.port > 0)) throw new Error(`server.json port ${info.port}`);
      const url = `http://127.0.0.1:${info.port}`;
      const res = await fetch(`${url}/healthz`);
      if (res.ok) base = url;
      else last = `healthz ${res.status}`;
    } catch (err) {
      last = String(err);
    }
    if (base === '') await new Promise((r) => setTimeout(r, 50));
  }
  if (!existsSync(join(run, 'token'))) throw new Error('serve wrote no run/token');

  process.env.SW_E2E_BASE_URL = base;
  process.env.SW_E2E_DISMISS_RUN = run;
  process.env.SW_E2E_BLOCKED_LOG = blockedLog;
  process.env.SW_E2E_AXE_LOG = axeLog;
  console.log(`[e2e] ${bin} serve --port 0 -> ${base} (pid ${child.pid}) in ${project}`);

  return async () => {
    child.kill('SIGTERM');
    if (!(await waitExit(child, 6_000))) {
      child.kill('SIGKILL');
      await waitExit(child, 2_000);
    }
    log.end();
    console.log(`[e2e] server pid ${child.pid} stopped (code ${child.exitCode}, signal ${child.signalCode})`);
    if (child.exitCode === null && child.signalCode === null) throw new Error(`serve pid ${child.pid} did not stop`);
    // NFR-10: any blocked request fails the run, even if a test swallowed it.
    const blocked = readFileSync(blockedLog, 'utf8').trim();
    console.log(`[e2e] blocked non-loopback requests: ${blocked ? blocked.split('\n').length : 0} (${blockedLog})`);
    if (blocked) throw new Error(`non-loopback requests were made (NFR-10):\n${blocked}`);
  };
}
