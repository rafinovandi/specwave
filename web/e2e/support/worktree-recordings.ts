// Recordings for the worktree-labels browser check (OpenSpec change
// add-worktree-labels, FR-75) besides the golden sessions worktree-six and
// worktree-rules: the delta spec's own example values, which no golden
// carries, and six parallel agents of six roles. Fixed ULIDs and timestamps,
// no wall clock, so every run replays the same bytes. Written by the global
// setup into the run's scratch output, never into the repository.
import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const CROCKFORD = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
const T0 = Date.parse('2026-12-01T10:00:00.000Z');
const STEP_MS = 100;
const MODEL = 'claude-opus-4-5';

/** A canonical ULID: an 8-character prefix, zeros, and n in two base-32 digits (n < 1024). */
function ulid(prefix: string, n: number): string {
  return prefix + '0'.repeat(16) + CROCKFORD[Math.floor(n / 32)]! + CROCKFORD[n % 32]!;
}

type AgentRef = { id: string; type?: string; parent_id?: string; parent_source?: string; model?: string };
interface Line {
  agent: AgentRef;
  kind: string;
  change?: string;
  payload: Record<string, unknown>;
}

function write(file: string, prefix: string, session: string, lines: Line[]): void {
  const out = lines.map((l, i) =>
    JSON.stringify({
      v: 0,
      id: ulid(prefix, i),
      ts: new Date(T0 + i * STEP_MS).toISOString(),
      harness: 'claude-code',
      session_id: session,
      ...(l.change === undefined ? {} : { change_id: l.change }),
      agent: l.agent,
      kind: l.kind,
      payload: l.payload,
    }),
  );
  writeFileSync(file, out.join('\n') + '\n', { mode: 0o600 });
}

const MAIN: AgentRef = { id: 'main', model: MODEL };
const sub = (id: string, type: string): AgentRef => ({ id, type, parent_id: 'main', parent_source: 'inferred', model: MODEL });
const start = (cwd: string): Line => ({
  agent: MAIN,
  kind: 'session.start',
  payload: { cwd, permission_mode: 'default', source: 'startup', model: MODEL },
});
const tool = (agent: AgentRef, call: string, summary: string, cwd: string, change?: string): Line => ({
  agent,
  kind: 'tool.pre',
  ...(change === undefined ? {} : { change }),
  payload: { tool: 'Bash', call_id: call, summary, cwd },
});

// ------------------------------------------------------ the spec's examples

/** Session root of the examples recording ("Attribution from cwd": the session root is `/repo`). */
export const EXAMPLES_ROOT = '/repo';
export const EXAMPLES = {
  /** "Attribution from cwd": tool events report this cwd; no other event does. */
  fromCwd: { id: 'task3', type: 'backend-engineer', worktree: '/repo/.worktrees/task-3' },
  /** "Agent in session root": a sub-agent whose cwd equals the root. */
  inRoot: { id: 'inroot', type: 'qa-engineer' },
  /** "Long path". */
  long: { id: 'longpath', type: 'frontend-engineer', worktree: '/Users/a/projects/repo/.worktrees/add-auth-task-3' },
  /** "Worktree removed after agent finished": stops, then main removes its worktree. */
  finished: { id: 'finished', type: 'docs-keeper', worktree: '/repo/.claude/worktrees/agent-finished' },
} as const;

/** Index (0-based) of the first event that carries the `fromCwd` agent's worktree. */
export const EXAMPLES_FROM_CWD_EVENT = 2;
/** Index of the `agent.stop` and of the `worktree.remove` of the `finished` agent. */
export const EXAMPLES_FINISHED_STOP_EVENT = 9;
export const EXAMPLES_REMOVE_EVENT = 10;

function examples(): Line[] {
  const fromCwd = sub(EXAMPLES.fromCwd.id, EXAMPLES.fromCwd.type);
  const inRoot = sub(EXAMPLES.inRoot.id, EXAMPLES.inRoot.type);
  const long = sub(EXAMPLES.long.id, EXAMPLES.long.type);
  const finished = sub(EXAMPLES.finished.id, EXAMPLES.finished.type);
  const lines: Line[] = [
    start(EXAMPLES_ROOT),
    // The spawn reports no cwd, so only the tool events attribute the worktree.
    { agent: fromCwd, kind: 'agent.spawn', change: 'add-auth', payload: {} },
    tool(fromCwd, 'call-01', 'go test ./...', EXAMPLES.fromCwd.worktree, 'add-auth'),
    { agent: { ...fromCwd }, kind: 'tool.post', change: 'add-auth', payload: { tool: 'Bash', call_id: 'call-01', summary: 'go test ./...', cwd: EXAMPLES.fromCwd.worktree } },
    tool(MAIN, 'call-02', 'git status', EXAMPLES_ROOT, 'add-auth'),
    { agent: inRoot, kind: 'agent.spawn', change: 'add-auth', payload: { cwd: EXAMPLES_ROOT } },
    tool(inRoot, 'call-03', 'pnpm test', EXAMPLES_ROOT, 'add-auth'),
    { agent: long, kind: 'agent.spawn', change: 'add-auth', payload: { cwd: EXAMPLES.long.worktree } },
    { agent: finished, kind: 'agent.spawn', change: 'add-auth', payload: { cwd: EXAMPLES.finished.worktree } },
    { agent: finished, kind: 'agent.stop', change: 'add-auth', payload: { exit: 'done', cwd: EXAMPLES.finished.worktree } },
    { agent: MAIN, kind: 'worktree.remove', payload: { path: EXAMPLES.finished.worktree } },
    tool(long, 'call-04', 'pnpm build', EXAMPLES.long.worktree, 'add-auth'),
  ];
  if (lines[EXAMPLES_FROM_CWD_EVENT]!.agent.id !== EXAMPLES.fromCwd.id) throw new Error('EXAMPLES_FROM_CWD_EVENT is stale');
  if (lines[EXAMPLES_FINISHED_STOP_EVENT]!.kind !== 'agent.stop') throw new Error('EXAMPLES_FINISHED_STOP_EVENT is stale');
  if (lines[EXAMPLES_REMOVE_EVENT]!.kind !== 'worktree.remove') throw new Error('EXAMPLES_REMOVE_EVENT is stale');
  return lines;
}

// --------------------------------------------- six parallel agents, six roles

export const ROLES_ROOT = '/work/demo';
/** Six sub-agents of six roles, each in its own worktree; three get a branch from a worktree.create. */
export const ROLES = [
  { id: 'b1', type: 'backend-engineer', branch: 'worktree-agent-b1' },
  { id: 'f2', type: 'frontend-engineer', branch: '' },
  { id: 'q3', type: 'qa-engineer', branch: 'worktree-agent-q3' },
  { id: 'd4', type: 'docs-keeper', branch: '' },
  { id: 's5', type: 'security-reviewer', branch: 'worktree-agent-s5' },
  { id: 'r6', type: 'release-engineer', branch: '' },
].map((r) => ({ ...r, worktree: `${ROLES_ROOT}/.claude/worktrees/agent-${r.id}` }));

function roles(): Line[] {
  const lines: Line[] = [start(ROLES_ROOT)];
  for (const r of ROLES) {
    const a = sub(r.id, r.type);
    lines.push({ agent: a, kind: 'agent.spawn', change: 'add-auth', payload: { cwd: r.worktree } });
    if (r.branch !== '') lines.push({ agent: a, kind: 'worktree.create', change: 'add-auth', payload: { path: r.worktree, branch: r.branch } });
  }
  ROLES.forEach((r, i) => lines.push(tool(sub(r.id, r.type), `call-${10 + i}`, 'go test ./...', r.worktree, 'add-auth')));
  return lines;
}

/** Writes both recordings into `dir` and returns their paths. */
export function writeWorktreeRecordings(dir: string): { examples: string; roles: string } {
  mkdirSync(dir, { recursive: true });
  const ex = join(dir, 'worktree-examples.events.jsonl');
  const ro = join(dir, 'worktree-six-roles.events.jsonl');
  write(ex, '01JFWTEX', 'e2e-worktree-examples', examples());
  write(ro, '01JFWTR0', 'e2e-worktree-six-roles', roles());
  return { examples: ex, roles: ro };
}
