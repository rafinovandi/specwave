// Helpers for the session-replay browser check (OpenSpec change
// add-session-replay): start `specwave replay <file>` on a free loopback port
// (`--port 0`, so never 4777) from a scratch project directory, read the
// dashboard link it prints, and stop it with an interrupt. Also writes the
// recordings the spec needs besides the golden sessions, with fixed ULIDs and
// timestamps (no wall clock), so every run replays the same bytes.
import { spawn, type ChildProcess } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { NAME } from '../../src/brand';
import { repoRoot } from './server';

export const BIN = resolve(process.env.SW_E2E_BIN ?? join(repoRoot, 'dist', NAME + (process.platform === 'win32' ? '.exe' : '')));
export const SESSIONS = join(repoRoot, 'testdata', 'sessions');

/** The printed link: `<name> dashboard: http://127.0.0.1:<port>/#token=<token>&replay=<speed>` (TRD §7.1). */
const LINK = /dashboard: (http:\/\/127\.0\.0\.1:(\d+)\/#token=([A-Za-z0-9_-]+)&replay=(\d+))\n/;

/** Never let a token reach a log, an error message, or the report. */
export const redact = (s: string): string => s.replace(/token=[A-Za-z0-9_-]+/g, 'token=[redacted]');

export interface ReplayServer {
  /** http://127.0.0.1:<port> */
  base: string;
  port: number;
  token: string;
  /** The speed in the printed link. */
  speed: number;
  /** The printed link, verbatim. */
  link: string;
  stdout(): string;
  stderr(): string;
  child: ChildProcess;
  /** Interrupts the server (Ctrl-C) and resolves with its exit code. */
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
 * Runs `<bin> replay <file> --port 0 --open=false <args…>` in `cwd` and waits
 * for the dashboard link. `--open=false`: open_browser defaults to true, and
 * the browser under test is Playwright's, never the user's.
 */
export async function startReplay(file: string, args: string[], cwd: string, timeoutMs = 20_000): Promise<ReplayServer> {
  const child = spawn(BIN, ['replay', file, '--port', '0', '--open=false', ...args], { cwd, stdio: ['ignore', 'pipe', 'pipe'] });
  let out = '';
  let err = '';
  child.stdout!.setEncoding('utf8').on('data', (d: string) => (out += d));
  child.stderr!.setEncoding('utf8').on('data', (d: string) => (err += d));
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const m = LINK.exec(out);
    if (m) {
      const stop = async (): Promise<number | null> => {
        if (child.exitCode === null && child.signalCode === null) child.kill('SIGINT');
        if (!(await waitExit(child, 8_000))) {
          child.kill('SIGKILL');
          await waitExit(child, 2_000);
        }
        return child.exitCode;
      };
      return {
        base: `http://127.0.0.1:${m[2]}`,
        port: Number(m[2]),
        token: m[3]!,
        speed: Number(m[4]),
        link: m[1]!,
        stdout: () => out,
        stderr: () => err,
        child,
        stop,
      };
    }
    if (child.exitCode !== null) throw new Error(`replay ${file} exited ${child.exitCode} before printing a link: ${redact(err)}`);
    if (Date.now() > deadline) {
      child.kill('SIGKILL');
      throw new Error(`replay ${file} printed no link in ${timeoutMs} ms; stdout ${redact(out)} stderr ${redact(err)}`);
    }
    await new Promise((r) => setTimeout(r, 25));
  }
}

/** The non-empty lines of a recording, parsed. */
export function readEvents(file: string): Array<{ id: string; ts?: unknown; kind: string; payload?: Record<string, unknown> }> {
  return new TextDecoder('utf-8')
    .decode(readFileSync(file))
    .split('\n')
    .filter((l) => l.trim() !== '')
    .map((l) => JSON.parse(l) as { id: string; ts?: unknown; kind: string; payload?: Record<string, unknown> });
}

/**
 * Recorded offsets in ms from the first event, never decreasing, as the
 * replay timeline places them (ARCHITECTURE §12): an event without a usable
 * time keeps its predecessor's.
 */
export function offsetsOf(file: string): number[] {
  let base = NaN;
  let prev = 0;
  return readEvents(file).map((e) => {
    const t = typeof e.ts === 'string' ? Date.parse(e.ts) : NaN;
    let off = prev;
    if (Number.isFinite(t)) {
      if (!Number.isFinite(base)) base = t;
      off = Math.max(prev, t - base);
    }
    prev = off;
    return off;
  });
}

// ---------------------------------------------------------------- recordings

const CROCKFORD = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
const T0 = Date.parse('2026-12-01T09:00:00.000Z');

/** A canonical ULID: an 8-character prefix, zeros, and n in two base-32 digits (n < 1024). */
function ulid(prefix: string, n: number): string {
  return prefix + '0'.repeat(16) + CROCKFORD[Math.floor(n / 32)]! + CROCKFORD[n % 32]!;
}

interface Spec {
  at: number;
  agent: Record<string, string>;
  kind: string;
  payload: Record<string, unknown>;
}

function write(file: string, prefix: string, session: string, specs: Spec[]): void {
  const lines = specs.map((s, i) =>
    JSON.stringify({
      v: 0,
      id: ulid(prefix, i),
      ts: new Date(T0 + s.at).toISOString(),
      harness: 'claude-code',
      session_id: session,
      agent: s.agent,
      kind: s.kind,
      payload: s.payload,
    }),
  );
  writeFileSync(file, lines.join('\n') + '\n', { mode: 0o600 });
}

/** Writes the generated recordings into `dir` and returns their paths. */
export function writeRecordings(dir: string): { speedGaps: string; markup: string } {
  mkdirSync(dir, { recursive: true });
  const main = { id: 'main' };

  // Playback speeds (FR-72): a 60 s idle gap (capped at 5 s of wall time),
  // then 2 s gaps, so 1x and 8x differ by 1,750 ms per event.
  const speedGaps = join(dir, 'speed-gaps.events.jsonl');
  const gaps: Spec[] = [{ at: 0, agent: main, kind: 'session.start', payload: { cwd: '/work/e2e' } }];
  for (let i = 1; i <= 13; i++) {
    const call = `c${Math.ceil(i / 2)}`;
    gaps.push({
      at: 60_000 + (i - 1) * 2_000,
      agent: main,
      kind: i % 2 === 1 ? 'tool.pre' : 'tool.post',
      payload: { tool: 'Read', call_id: call, summary: 'Read' },
    });
  }
  write(speedGaps, '01JF8RPS', 'e2e-replay-speed', gaps);

  // Replayed agent text stays text (SEC-09): markup in a brief's text and in
  // agent-originated names a hand-off announcement shows.
  const markup = join(dir, 'markup-brief.events.jsonl');
  const worker = { id: 'w1', type: 'worker', parent_id: 'main', parent_source: 'explicit' };
  write(markup, '01JF8RMK', 'e2e-replay-markup', [
    { at: 0, agent: main, kind: 'session.start', payload: { cwd: '/work/e2e' } },
    { at: 250, agent: worker, kind: 'agent.spawn', payload: {} },
    { at: 500, agent: { id: 'w1' }, kind: 'msg.brief', payload: { from: 'main', to: 'w1', text: '<script>alert(1)</script>' } },
    { at: 750, agent: { id: 'w1' }, kind: 'msg.brief', payload: { from: 'main', to: '<img src=x onerror=alert(2)>', text: '<b>not bold</b>' } },
    { at: 1000, agent: { id: 'w1' }, kind: 'msg.report', payload: { from: '<svg onload=alert(3)>', to: 'main', text: '<script>alert(3)</script>' } },
    { at: 1250, agent: { id: 'w1' }, kind: 'agent.stop', payload: { exit: 'done' } },
    { at: 1500, agent: main, kind: 'session.end', payload: {} },
  ]);
  return { speedGaps, markup };
}
