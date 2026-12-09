// Global setup for playwright.crew-card-liveliness.config.ts. Builds the binary
// with `make build` (unless SW_E2E_SKIP_BUILD=1), prepares a clean machine
// (support/demo.ts: only a fake openspec and claude on PATH, an empty HOME, so
// no user configuration applies, and on macOS a sandbox that denies every
// outbound connection but loopback), writes the generated recordings
// (support/liveliness-recordings.ts), and starts on that machine, from one
// scratch project directory under SW_E2E_OUT, `--port 0` (never 4777):
//   DEMO       `specwave demo --open=false`: the bundled demo session (FR-73)
//   THREE, EIGHT, CHILD, WORKFLOW, MOTION, FANOUT, MESSAGES, TASKS, FILES
//              `specwave replay` of each generated recording
//   RUNGROUPS  `specwave replay` of testdata/sessions/run-groups.events.jsonl
//   FILESGOLD  `specwave replay` of testdata/sessions/files-touched.events.jsonl
//   FANOUT20   `specwave replay` of testdata/sessions/fanout-20.events.jsonl
//
// Exposed to workers through process.env:
//   SW_E2E_BASE_URL                  the demo server, http://127.0.0.1:<port>
//   SW_E2E_CCL_<NAME>_BASE / _TOKEN  each server and its per-run token (never
//                                    logged)
//   SW_E2E_CCL_RECORDINGS            directory of the generated recordings
//   SW_E2E_BLOCKED_LOG               JSON lines, one per blocked non-loopback request
//   SW_E2E_AXE_LOG                   JSON lines, one per axe scan
//
// Teardown interrupts every server and fails the run unless each exited 0, the
// project directory is still empty (demo and replay write no file), neither
// fake tool ran, and no non-loopback request was blocked (NFR-10).
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { cleanMachine, startDemo, toolsRun, type DemoServer } from './support/demo';
import { writeLivelinessRecordings } from './support/liveliness-recordings';
import { BIN, SESSIONS } from './support/replay';
import { outRoot, repoRoot } from './support/server';

export default async function globalSetup(): Promise<() => Promise<void>> {
  const out = outRoot('crew-card-liveliness');
  mkdirSync(out, { recursive: true });

  if (process.env.SW_E2E_SKIP_BUILD !== '1') {
    const build = spawnSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
    if (build.status !== 0) throw new Error(`make build failed (exit ${build.status})`);
  }
  if (!existsSync(BIN)) throw new Error(`binary not found: ${BIN}`);

  // Demo and replay write no file (FR-72, FR-73); the project directory must stay empty.
  const projects = join(out, 'projects');
  rmSync(projects, { recursive: true, force: true });
  const project = join(projects, 'shared');
  mkdirSync(project, { recursive: true });
  const machineDir = join(out, 'clean-machine');
  rmSync(machineDir, { recursive: true, force: true });
  const machine = cleanMachine(machineDir);
  const recDir = join(out, 'recordings');
  rmSync(recDir, { recursive: true, force: true });
  const rec = writeLivelinessRecordings(recDir);

  const blockedLog = join(out, 'blocked-requests.jsonl');
  const axeLog = join(out, 'axe.jsonl');
  writeFileSync(blockedLog, '');
  writeFileSync(axeLog, '');

  const replay = (file: string): string[] => ['replay', file, '--port', '0', '--open=false'];
  const commands: Record<string, string[]> = {
    DEMO: ['demo', '--open=false'],
    ...Object.fromEntries(Object.entries(rec).map(([name, file]) => [name, replay(file)])),
    RUNGROUPS: replay(join(SESSIONS, 'run-groups.events.jsonl')),
    FILESGOLD: replay(join(SESSIONS, 'files-touched.events.jsonl')),
    FANOUT20: replay(join(SESSIONS, 'fanout-20.events.jsonl')),
  };
  const servers: DemoServer[] = [];
  try {
    for (const [name, args] of Object.entries(commands)) {
      const s = await startDemo(args, project, machine);
      servers.push(s);
      if (s.port === 4777) throw new Error(`${s.command} took port 4777`);
      process.env[`SW_E2E_CCL_${name}_BASE`] = s.base;
      process.env[`SW_E2E_CCL_${name}_TOKEN`] = s.token;
      console.log(`[e2e] ${name}: ${s.command.split(' ').slice(0, 3).join(' ')} on ${s.base} (pid ${s.child.pid}) in ${project}`);
    }
  } catch (err) {
    for (const s of servers) await s.stop();
    throw err;
  }
  console.log(`[e2e] ${machine.probe}`);
  process.env.SW_E2E_BASE_URL = process.env.SW_E2E_CCL_DEMO_BASE;
  process.env.SW_E2E_CCL_RECORDINGS = recDir;
  process.env.SW_E2E_BLOCKED_LOG = blockedLog;
  process.env.SW_E2E_AXE_LOG = axeLog;

  return async () => {
    const problems: string[] = [];
    for (const s of servers) {
      const code = await s.stop();
      console.log(`[e2e] pid ${s.child.pid} (${s.command.split(' ').slice(0, 2).join(' ')}) stopped (code ${code}, signal ${s.child.signalCode})`);
      if (code !== 0) problems.push(`${s.command} exited ${code}, want 0 after an interrupt`);
    }
    const left = readdirSync(project);
    if (left.length > 0) problems.push(`a server wrote into the project directory ${project}: ${left.join(', ')}`);
    const ran = toolsRun(machine);
    if (ran.length > 0) problems.push(`a server ran a tool on the clean machine (FR-73): ${ran.join('; ')}`);
    // NFR-10: any blocked request fails the run, even if a test swallowed it.
    const blocked = readFileSync(blockedLog, 'utf8').trim();
    console.log(`[e2e] blocked non-loopback requests: ${blocked ? blocked.split('\n').length : 0} (${blockedLog})`);
    if (blocked) problems.push(`non-loopback requests were made (NFR-10):\n${blocked}`);
    if (problems.length > 0) throw new Error(problems.join('\n'));
  };
}
