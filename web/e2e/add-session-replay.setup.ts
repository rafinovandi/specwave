// Global setup for playwright.add-session-replay.config.ts. Builds the binary
// with `make build` (unless SW_E2E_SKIP_BUILD=1), writes the generated
// recordings, and starts one shared `specwave replay` of the golden session
// two-subagents-approval from a scratch project directory under SW_E2E_OUT.
// Tests that need another recording or speed start their own (support/replay.ts).
//
// Exposed to workers through process.env:
//   SW_E2E_BASE_URL       the shared replay server, http://127.0.0.1:<port>
//   SW_E2E_REPLAY_TOKEN   its per-run token (from the printed link; never logged)
//   SW_E2E_BLOCKED_LOG    JSON lines, one per blocked non-loopback request
//   SW_E2E_AXE_LOG        JSON lines, one per axe scan
//
// Teardown interrupts the server, requires exit 0, requires that replay wrote
// nothing into the project directory, and fails the run on any blocked request.
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { BIN, SESSIONS, startReplay, writeRecordings } from './support/replay';
import { outRoot, repoRoot } from './support/server';

export default async function globalSetup(): Promise<() => Promise<void>> {
  const out = outRoot('add-session-replay');
  mkdirSync(out, { recursive: true });

  if (process.env.SW_E2E_SKIP_BUILD !== '1') {
    const build = spawnSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
    if (build.status !== 0) throw new Error(`make build failed (exit ${build.status})`);
  }
  if (!existsSync(BIN)) throw new Error(`binary not found: ${BIN}`);

  // Replay writes no file (TRD §7.1); this directory must stay empty.
  const project = join(out, 'project');
  rmSync(project, { recursive: true, force: true });
  mkdirSync(project, { recursive: true });
  writeRecordings(join(out, 'recordings'));

  const blockedLog = join(out, 'blocked-requests.jsonl');
  const axeLog = join(out, 'axe.jsonl');
  writeFileSync(blockedLog, '');
  writeFileSync(axeLog, '');

  const shared = await startReplay(join(SESSIONS, 'two-subagents-approval.events.jsonl'), [], project);
  process.env.SW_E2E_BASE_URL = shared.base;
  process.env.SW_E2E_REPLAY_TOKEN = shared.token;
  process.env.SW_E2E_BLOCKED_LOG = blockedLog;
  process.env.SW_E2E_AXE_LOG = axeLog;
  console.log(`[e2e] ${BIN} replay two-subagents-approval.events.jsonl on ${shared.base} (pid ${shared.child.pid}) in ${project}`);

  return async () => {
    const code = await shared.stop();
    console.log(`[e2e] replay pid ${shared.child.pid} stopped (code ${code}, signal ${shared.child.signalCode})`);
    const problems: string[] = [];
    if (code !== 0) problems.push(`shared replay server exited ${code}, want 0 after an interrupt`);
    const left = readdirSync(project);
    if (left.length > 0) problems.push(`replay wrote into the project directory: ${left.join(', ')}`);
    // NFR-10: any blocked request fails the run, even if a test swallowed it.
    const blocked = readFileSync(blockedLog, 'utf8').trim();
    console.log(`[e2e] blocked non-loopback requests: ${blocked ? blocked.split('\n').length : 0} (${blockedLog})`);
    if (blocked) problems.push(`non-loopback requests were made (NFR-10):\n${blocked}`);
    if (problems.length > 0) throw new Error(problems.join('\n'));
  };
}
