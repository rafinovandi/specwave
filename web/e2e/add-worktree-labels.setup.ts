// Global setup for playwright.add-worktree-labels.config.ts. Builds the binary
// with `make build` (unless SW_E2E_SKIP_BUILD=1), writes the generated
// recordings (support/worktree-recordings.ts), and starts one `specwave replay`
// per recording from a scratch project directory under SW_E2E_OUT (`--port 0`,
// never 4777; replay writes no file, so the directory must stay empty):
//   six       testdata/sessions/worktree-six.events.jsonl (golden)
//   rules     testdata/sessions/worktree-rules.events.jsonl (golden)
//   examples  the delta spec's example paths (generated)
//   roles     six parallel agents of six roles (generated)
//
// Exposed to workers through process.env:
//   SW_E2E_BASE_URL                 the `six` server, http://127.0.0.1:<port>
//   SW_E2E_WT_<NAME>_BASE / _TOKEN / _SPEED  each server, its per-run token (never
//                                   logged), and the speed in its printed link
//   SW_E2E_WT_RECORDINGS            directory of the generated recordings
//   SW_E2E_BLOCKED_LOG              JSON lines, one per blocked non-loopback request
//   SW_E2E_AXE_LOG                  JSON lines, one per axe scan
//
// Teardown interrupts every server, requires exit 0 and an empty project
// directory, and fails the run on any blocked request (NFR-10).
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { BIN, SESSIONS, startReplay, type ReplayServer } from './support/replay';
import { outRoot, repoRoot } from './support/server';
import { writeWorktreeRecordings } from './support/worktree-recordings';

export default async function globalSetup(): Promise<() => Promise<void>> {
  const out = outRoot('add-worktree-labels');
  mkdirSync(out, { recursive: true });

  if (process.env.SW_E2E_SKIP_BUILD !== '1') {
    const build = spawnSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
    if (build.status !== 0) throw new Error(`make build failed (exit ${build.status})`);
  }
  if (!existsSync(BIN)) throw new Error(`binary not found: ${BIN}`);

  const project = join(out, 'project');
  rmSync(project, { recursive: true, force: true });
  mkdirSync(project, { recursive: true });
  const recDir = join(out, 'recordings');
  const rec = writeWorktreeRecordings(recDir);

  const blockedLog = join(out, 'blocked-requests.jsonl');
  const axeLog = join(out, 'axe.jsonl');
  writeFileSync(blockedLog, '');
  writeFileSync(axeLog, '');

  const files: Record<string, string> = {
    SIX: join(SESSIONS, 'worktree-six.events.jsonl'),
    RULES: join(SESSIONS, 'worktree-rules.events.jsonl'),
    EXAMPLES: rec.examples,
    ROLES: rec.roles,
  };
  const servers: ReplayServer[] = [];
  try {
    for (const [name, file] of Object.entries(files)) {
      const s = await startReplay(file, [], project);
      servers.push(s);
      process.env[`SW_E2E_WT_${name}_BASE`] = s.base;
      process.env[`SW_E2E_WT_${name}_TOKEN`] = s.token;
      process.env[`SW_E2E_WT_${name}_SPEED`] = String(s.speed);
      console.log(`[e2e] ${BIN} replay ${file} on ${s.base} (pid ${s.child.pid}) in ${project}`);
    }
  } catch (err) {
    for (const s of servers) await s.stop();
    throw err;
  }
  process.env.SW_E2E_BASE_URL = process.env.SW_E2E_WT_SIX_BASE;
  process.env.SW_E2E_WT_RECORDINGS = recDir;
  process.env.SW_E2E_BLOCKED_LOG = blockedLog;
  process.env.SW_E2E_AXE_LOG = axeLog;

  return async () => {
    const problems: string[] = [];
    for (const s of servers) {
      const code = await s.stop();
      console.log(`[e2e] replay pid ${s.child.pid} stopped (code ${code}, signal ${s.child.signalCode})`);
      if (code !== 0) problems.push(`replay server ${s.base} exited ${code}, want 0 after an interrupt`);
    }
    const left = readdirSync(project);
    if (left.length > 0) problems.push(`replay wrote into the project directory: ${left.join(', ')}`);
    const blocked = readFileSync(blockedLog, 'utf8').trim();
    console.log(`[e2e] blocked non-loopback requests: ${blocked ? blocked.split('\n').length : 0} (${blockedLog})`);
    if (blocked) problems.push(`non-loopback requests were made (NFR-10):\n${blocked}`);
    if (problems.length > 0) throw new Error(problems.join('\n'));
  };
}
