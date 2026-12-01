// Global setup for the e2e runs: builds the binary with `make build`, starts
// `<binary> serve --port <free port>` from a scratch project directory (its
// .specwave store lives there, never in the repository), and stops it after
// the run. Never uses port 4777, so a developer's own server is untouched.
//
// Environment:
//   SW_E2E_OUT         output root (scratch project, logs); default under the OS temp dir
//   SW_E2E_SKIP_BUILD  "1" skips `make build` and uses an existing binary
//   SW_E2E_BIN         binary to run instead of <repo>/dist/<name>
//
// Exposed to workers through process.env:
//   SW_E2E_BASE_URL     http://127.0.0.1:<port>
//   SW_E2E_BLOCKED_LOG  JSON lines, one per blocked non-loopback request
//   SW_E2E_AXE_LOG      JSON lines, one per axe scan
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { createWriteStream, existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { NAME } from '../../src/brand';

const here = fileURLToPath(new URL('.', import.meta.url));
export const repoRoot = resolve(here, '../../..');
const RESERVED_PORT = 4777; // the default port; a dev server may be on it

/** Output root for one spec's run: logs, scratch project, report. */
export function outRoot(spec: string): string {
  return resolve(process.env.SW_E2E_OUT ?? join(tmpdir(), `${NAME}-e2e`, spec));
}

function freePort(): Promise<number> {
  return new Promise((ok, fail) => {
    const srv = createServer();
    srv.once('error', fail);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      srv.close(() => (typeof addr === 'object' && addr ? ok(addr.port) : fail(new Error('no port'))));
    });
  });
}

async function pickPort(): Promise<number> {
  for (;;) {
    const p = await freePort();
    if (p !== RESERVED_PORT) return p;
  }
}

async function waitHealthy(url: string, child: ChildProcess, ms: number): Promise<void> {
  const deadline = Date.now() + ms;
  let last = '';
  while (Date.now() < deadline) {
    if (child.exitCode !== null) throw new Error(`server exited early with code ${child.exitCode}`);
    try {
      const res = await fetch(`${url}/healthz`);
      if (res.ok) return;
      last = `status ${res.status}`;
    } catch (err) {
      last = String(err);
    }
    await new Promise((r) => setTimeout(r, 50));
  }
  throw new Error(`server at ${url} not healthy after ${ms} ms (${last})`);
}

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

export function makeGlobalSetup(spec: string) {
  return async function globalSetup(): Promise<() => Promise<void>> {
    const out = outRoot(spec);
    mkdirSync(out, { recursive: true });

    if (process.env.SW_E2E_SKIP_BUILD !== '1') {
      const build = spawnSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
      if (build.status !== 0) throw new Error(`make build failed (exit ${build.status})`);
    }
    const exe = process.platform === 'win32' ? '.exe' : '';
    const bin = resolve(process.env.SW_E2E_BIN ?? join(repoRoot, 'dist', NAME + exe));
    if (!existsSync(bin)) throw new Error(`binary not found: ${bin}`);

    // Scratch project with its own store; recreated every run so the
    // dashboard starts with no session data.
    const project = join(out, 'project');
    rmSync(project, { recursive: true, force: true });
    mkdirSync(project, { recursive: true });

    const blockedLog = join(out, 'blocked-requests.jsonl');
    const axeLog = join(out, 'axe.jsonl');
    writeFileSync(blockedLog, '');
    writeFileSync(axeLog, '');

    const port = await pickPort();
    const baseURL = `http://127.0.0.1:${port}`;
    const log = createWriteStream(join(out, 'server.log'));
    // --open=false: a foreground serve otherwise prints the dashboard link with
    // its token and opens it in the user's default browser (open_browser).
    const child = spawn(bin, ['serve', '--port', String(port), '--open=false'], { cwd: project, stdio: ['ignore', 'pipe', 'pipe'] });
    child.stdout?.pipe(log);
    child.stderr?.pipe(log);
    await waitHealthy(baseURL, child, 10_000);

    // The store is the scratch one: server.json sits under the scratch project.
    const serverJson = join(project, `.${NAME}`, 'run', 'server.json');
    const info = JSON.parse(readFileSync(serverJson, 'utf8')) as { port: number; pid: number };
    if (info.port !== port || info.pid !== child.pid) {
      throw new Error(`server.json ${JSON.stringify(info)} does not match port ${port} pid ${child.pid}`);
    }
    const sessions = join(project, `.${NAME}`, 'sessions');
    if (existsSync(sessions) && readdirSync(sessions).length > 0) throw new Error('scratch store is not empty');

    process.env.SW_E2E_BASE_URL = baseURL;
    process.env.SW_E2E_BLOCKED_LOG = blockedLog;
    process.env.SW_E2E_AXE_LOG = axeLog;
    console.log(`[e2e] ${bin} serve --port ${port} (pid ${child.pid}) in ${project}`);

    return async () => {
      child.kill('SIGTERM');
      if (!(await waitExit(child, 6_000))) {
        child.kill('SIGKILL');
        await waitExit(child, 2_000);
      }
      log.end();
      console.log(`[e2e] server pid ${child.pid} stopped (code ${child.exitCode}, signal ${child.signalCode})`);
      if (existsSync(serverJson)) console.log(`[e2e] warning: ${serverJson} left behind`);

      // NFR-10: any blocked request fails the run, even if a test swallowed it.
      const blocked = readFileSync(blockedLog, 'utf8').trim();
      console.log(`[e2e] blocked non-loopback requests: ${blocked ? blocked.split('\n').length : 0} (${blockedLog})`);
      if (blocked) throw new Error(`non-loopback requests were made (NFR-10):\n${blocked}`);
    };
  };
}
