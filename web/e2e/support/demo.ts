// Helpers for the demo-session browser check (OpenSpec change
// add-demo-session): run the real `specwave demo` from a scratch project
// directory the way a presenter's clean machine would, read the dashboard
// link it prints, and stop it with an interrupt.
//
// Clean machine (FR-73, "Demo on a clean machine"): PATH holds only a fake
// `openspec` and a fake `claude` that append to a marker file when run, so a
// run that called either is caught; HOME and XDG_CONFIG_HOME are empty scratch
// directories, so no user configuration applies.
//
// No egress (NFR-10, "No egress"): on macOS the demo runs under sandbox-exec
// with every outbound connection denied except loopback (DNS included, as it
// is an outbound socket too); probeSandbox shows the profile refuses a
// connection before the demo is started under it. Elsewhere (the CI runner is
// Linux) the browser-side block in support/fixtures.ts is the check, and the
// spec records that in an annotation.
import { spawn, spawnSync, type ChildProcess } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { BIN, redact } from './replay';

/** The printed link: `<name> dashboard: http://127.0.0.1:<port>/#token=<token>&replay=<speed>` (TRD §7.1). */
const LINK = /dashboard: (http:\/\/127\.0\.0\.1:(\d+)\/#token=([A-Za-z0-9_-]+)&replay=(\d+))\n/;

export const SANDBOX_EXEC = '/usr/bin/sandbox-exec';

/** Denies every outbound connection except to loopback. */
export const NO_EGRESS_PROFILE = '(version 1)(allow default)(deny network-outbound)(allow network-outbound (remote ip "localhost:*"))';

/** TEST-NET-1 (RFC 5737): never routed, so even an unsandboxed probe reaches no host. */
const PROBE_URL = 'http://192.0.2.1/';

export interface CleanMachine {
  /** The only PATH entry: the fake openspec and claude. */
  bin: string;
  home: string;
  /** Written by the fakes when run; absent while neither has run. */
  marker: string;
  /** The demo runs under the no-egress sandbox (macOS with a working sandbox-exec). */
  sandboxed: boolean;
  /** What the sandbox probe showed, for the report. */
  probe: string;
  env: NodeJS.ProcessEnv;
}

/**
 * Shows the no-egress profile refusing a connection: under it, curl to
 * TEST-NET-1 fails at once with "couldn't connect" (exit 7); without a
 * working sandbox it would wait for its timeout (exit 28).
 */
function probeSandbox(): { ok: boolean; detail: string } {
  if (process.platform !== 'darwin') return { ok: false, detail: `no sandbox on ${process.platform}: the browser-side block is the egress check` };
  if (!existsSync(SANDBOX_EXEC)) return { ok: false, detail: `${SANDBOX_EXEC} not found: the browser-side block is the egress check` };
  const started = Date.now();
  const r = spawnSync(SANDBOX_EXEC, ['-p', NO_EGRESS_PROFILE, '/usr/bin/curl', '-sS', '-m', '3', '-o', '/dev/null', PROBE_URL], { encoding: 'utf8' });
  const ms = Date.now() - started;
  const detail = `sandbox-exec probe: curl ${PROBE_URL} under the no-egress profile exited ${r.status} after ${ms} ms (${(r.stderr ?? '').trim()})`;
  return { ok: r.status === 7 && ms < 2_500, detail };
}

/** The clean machine prepared under `dir` (by cleanMachine, in global setup), as a worker sees it. */
export function machineAt(dir: string, sandboxed: boolean, probe: string): CleanMachine {
  const bin = join(dir, 'bin');
  const home = join(dir, 'home');
  const env: NodeJS.ProcessEnv = {
    PATH: bin,
    HOME: home,
    USERPROFILE: home,
    XDG_CONFIG_HOME: join(home, '.config'),
    TMPDIR: process.env.TMPDIR ?? '/tmp',
  };
  if (process.env.SystemRoot) env.SystemRoot = process.env.SystemRoot; // Windows needs it to start any process
  return { bin, home, marker: join(dir, 'tools-run.txt'), sandboxed, probe, env };
}

/** Prepares the clean-machine directories and environment under `dir`, and probes the sandbox. */
export function cleanMachine(dir: string): CleanMachine {
  const probe = probeSandbox();
  const m = machineAt(dir, probe.ok, probe.detail);
  mkdirSync(m.bin, { recursive: true });
  mkdirSync(m.home, { recursive: true });
  for (const name of ['openspec', 'claude']) {
    writeFileSync(join(m.bin, name), `#!/bin/sh\necho "${name} $*" >> '${m.marker}'\n`, { mode: 0o755 });
    writeFileSync(join(m.bin, `${name}.cmd`), `@echo ${name} %*>>"${m.marker}"\r\n`, { mode: 0o755 });
  }
  return m;
}

/** The tools the demo ran on the clean machine (none, when it behaves). */
export function toolsRun(m: CleanMachine): string[] {
  return existsSync(m.marker) ? readFileSync(m.marker, 'utf8').split('\n').filter((l) => l.trim() !== '') : [];
}

export interface DemoServer {
  /** http://127.0.0.1:<port> */
  base: string;
  port: number;
  token: string;
  /** The speed in the printed link. */
  speed: number;
  /** The printed link, verbatim. */
  link: string;
  /** The command line as a user types it (no sandbox wrapper). */
  command: string;
  stdout(): string;
  stderr(): string;
  child: ChildProcess;
  /** Interrupts the demo (Ctrl-C) and resolves with its exit code. */
  stop(): Promise<number | null>;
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

/**
 * Runs `<bin> <args…>` (for example `demo --open=false`) in `cwd` on the clean
 * machine and waits for the dashboard link. Tests always pass `--open=false`:
 * open_browser defaults to true, and the browser under test is Playwright's,
 * never the user's. The demo's port defaults to 0, so it never takes 4777.
 */
export async function startDemo(args: string[], cwd: string, m: CleanMachine, timeoutMs = 20_000): Promise<DemoServer> {
  const argv = m.sandboxed ? [SANDBOX_EXEC, '-p', NO_EGRESS_PROFILE, BIN, ...args] : [BIN, ...args];
  const child = spawn(argv[0]!, argv.slice(1), { cwd, env: m.env, stdio: ['ignore', 'pipe', 'pipe'] });
  let out = '';
  let err = '';
  child.stdout!.setEncoding('utf8').on('data', (d: string) => (out += d));
  child.stderr!.setEncoding('utf8').on('data', (d: string) => (err += d));
  const command = ['specwave', ...args].join(' ');
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const match = LINK.exec(out);
    if (match) {
      const stop = async (): Promise<number | null> => {
        if (child.exitCode === null && child.signalCode === null) child.kill('SIGINT');
        if (!(await waitExit(child, 8_000))) {
          child.kill('SIGKILL');
          await waitExit(child, 2_000);
        }
        return child.exitCode;
      };
      return {
        base: `http://127.0.0.1:${match[2]}`,
        port: Number(match[2]),
        token: match[3]!,
        speed: Number(match[4]),
        link: match[1]!,
        command,
        stdout: () => out,
        stderr: () => err,
        child,
        stop,
      };
    }
    if (child.exitCode !== null) throw new Error(`${command} exited ${child.exitCode} before printing a link: ${redact(err)}`);
    if (Date.now() > deadline) {
      child.kill('SIGKILL');
      throw new Error(`${command} printed no link in ${timeoutMs} ms; stdout ${redact(out)} stderr ${redact(err)}`);
    }
    await new Promise((r) => setTimeout(r, 25));
  }
}
