// Global setup for playwright.add-html-export.config.ts. Builds the binary
// with `make build` (unless SW_E2E_SKIP_BUILD=1), writes the secret fixture
// session (support/export.ts), and checks that the binary embeds the built
// export page, not the script-free placeholder. No server is started: each
// test runs the real `export` command in its own scratch project and opens
// the written file from file://.
//
// Exposed to workers through process.env:
//   SW_E2E_BLOCKED_LOG  JSON lines, one per blocked request (any fails the run, NFR-10)
//   SW_E2E_AXE_LOG      JSON lines, one per axe scan
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { BIN, dataBlock, makeProject, OUT, runExport, SECRET_LOG, SECRET_SESSION, writeSecretSession } from './support/export';
import { repoRoot } from './support/server';

export default async function globalSetup(): Promise<() => Promise<void>> {
  mkdirSync(OUT, { recursive: true });
  if (process.env.SW_E2E_SKIP_BUILD !== '1') {
    const build = spawnSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
    if (build.status !== 0) throw new Error(`make build failed (exit ${build.status})`);
  }
  if (!existsSync(BIN)) throw new Error(`binary not found: ${BIN}`);

  const lines = writeSecretSession(SECRET_LOG);
  const blockedLog = join(OUT, 'blocked-requests.jsonl');
  const axeLog = join(OUT, 'axe.jsonl');
  writeFileSync(blockedLog, '');
  writeFileSync(axeLog, '');

  // The binary must carry the built export page (one hashed script); a
  // binary built without the web bundle writes the placeholder page.
  const pre = join(OUT, 'preflight');
  rmSync(pre, { recursive: true, force: true });
  makeProject(pre, [{ id: SECRET_SESSION, log: SECRET_LOG }]);
  const r = runExport(pre, ['-o', 'pre.html']);
  if (r.code !== 0) throw new Error(`${r.cmd} exited ${r.code}: ${r.stderr}`);
  if (/built without the dashboard bundle/.test(r.stderr)) throw new Error(`${BIN} has no export bundle; run make build`);
  const page = readFileSync(join(pre, 'pre.html'), 'utf8');
  if (!/<meta http-equiv="Content-Security-Policy" content="[^"]*script-src 'sha256-/.test(page)) throw new Error('the export page has no script hash in its CSP meta tag');
  if (dataBlock(page).events.length !== lines.length) throw new Error('the preflight export lost events');

  process.env.SW_E2E_BLOCKED_LOG = blockedLog;
  process.env.SW_E2E_AXE_LOG = axeLog;
  console.log(`[e2e] ${BIN}: export page ok; fixture ${SECRET_LOG} (${lines.length} events); output ${OUT}`);

  return async () => {
    // NFR-10: any blocked request fails the run, even if a test swallowed it.
    const blocked = readFileSync(blockedLog, 'utf8').trim();
    console.log(`[e2e] blocked requests: ${blocked ? blocked.split('\n').length : 0} (${blockedLog})`);
    if (blocked) throw new Error(`the export page made requests (NFR-10):\n${blocked}`);
  };
}
