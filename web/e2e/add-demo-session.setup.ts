// Global setup for playwright.add-demo-session.config.ts. Builds the binary
// with `make build` (unless SW_E2E_SKIP_BUILD=1), prepares the clean machine
// (support/demo.ts: only a fake openspec and claude on PATH, an empty HOME,
// and on macOS a sandbox that denies every outbound connection but loopback),
// and starts one shared `specwave demo --open=false` (port 0, never 4777) from
// a scratch project directory under SW_E2E_OUT. Tests that need their own
// demo start one with startDemo.
//
// Exposed to workers through process.env:
//   SW_E2E_BASE_URL       the shared demo server, http://127.0.0.1:<port>
//   SW_E2E_DEMO_TOKEN     its per-run token (from the printed link; never logged)
//   SW_E2E_DEMO_MACHINE   the clean machine's directory (support/demo.ts machineAt)
//   SW_E2E_DEMO_SANDBOX   "1" when the demo runs under the no-egress sandbox
//   SW_E2E_DEMO_PROBE     what the sandbox probe showed
//   SW_E2E_BLOCKED_LOG    JSON lines, one per blocked non-loopback request
//   SW_E2E_AXE_LOG        JSON lines, one per axe scan
//
// Teardown interrupts the server and fails the run unless it exited 0, the
// project directory is still empty (the demo writes no file), neither fake
// tool ran, and no non-loopback request was blocked.
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { cleanMachine, startDemo, toolsRun } from './support/demo';
import { BIN } from './support/replay';
import { outRoot, repoRoot } from './support/server';

export default async function globalSetup(): Promise<() => Promise<void>> {
  const out = outRoot('add-demo-session');
  mkdirSync(out, { recursive: true });

  if (process.env.SW_E2E_SKIP_BUILD !== '1') {
    const build = spawnSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
    if (build.status !== 0) throw new Error(`make build failed (exit ${build.status})`);
  }
  if (!existsSync(BIN)) throw new Error(`binary not found: ${BIN}`);

  // The demo writes no file (FR-73); every project directory must stay empty.
  const projects = join(out, 'projects');
  rmSync(projects, { recursive: true, force: true });
  const shared = join(projects, 'shared');
  mkdirSync(shared, { recursive: true });
  const machineDir = join(out, 'clean-machine');
  rmSync(machineDir, { recursive: true, force: true });
  const machine = cleanMachine(machineDir);

  const blockedLog = join(out, 'blocked-requests.jsonl');
  const axeLog = join(out, 'axe.jsonl');
  writeFileSync(blockedLog, '');
  writeFileSync(axeLog, '');

  const srv = await startDemo(['demo', '--open=false'], shared, machine);
  process.env.SW_E2E_BASE_URL = srv.base;
  process.env.SW_E2E_DEMO_TOKEN = srv.token;
  process.env.SW_E2E_DEMO_MACHINE = machineDir;
  process.env.SW_E2E_DEMO_SANDBOX = machine.sandboxed ? '1' : '0';
  process.env.SW_E2E_DEMO_PROBE = machine.probe;
  process.env.SW_E2E_BLOCKED_LOG = blockedLog;
  process.env.SW_E2E_AXE_LOG = axeLog;
  console.log(`[e2e] ${srv.command} on ${srv.base} (pid ${srv.child.pid}) in ${shared}; ${machine.probe}`);

  return async () => {
    const code = await srv.stop();
    console.log(`[e2e] demo pid ${srv.child.pid} stopped (code ${code}, signal ${srv.child.signalCode})`);
    const problems: string[] = [];
    if (code !== 0) problems.push(`shared demo server exited ${code}, want 0 after an interrupt`);
    for (const dir of readdirSync(projects)) {
      const left = readdirSync(join(projects, dir));
      if (left.length > 0) problems.push(`the demo wrote into ${join(projects, dir)}: ${left.join(', ')}`);
    }
    const ran = toolsRun(machine);
    if (ran.length > 0) problems.push(`the demo ran a tool on the clean machine (FR-73): ${ran.join('; ')}`);
    // NFR-10: any blocked request fails the run, even if a test swallowed it.
    const blocked = readFileSync(blockedLog, 'utf8').trim();
    console.log(`[e2e] blocked non-loopback requests: ${blocked ? blocked.split('\n').length : 0} (${blockedLog})`);
    if (blocked) problems.push(`non-loopback requests were made (NFR-10):\n${blocked}`);
    if (problems.length > 0) throw new Error(problems.join('\n'));
  };
}
