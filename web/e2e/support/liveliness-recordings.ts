// Recordings for the crew-card-liveliness browser check (crew-canvas; FR-30,
// FR-32, FR-34, FR-35, FR-82, SEC-09; ADR-077). Written by the global setup,
// served by `specwave replay`, and read back by the spec, so the WHEN step of a
// scenario reads its condition from the same bytes the server folds. Built with
// SessionLog (support/crew-sessions.ts): fixed canonical ULIDs and fixed
// timestamps from 2026-11-30T10:00:00.000Z in 100 ms steps, no wall clock, so
// every run and every platform replays the same file. The one value that looks
// like a digest (a capture-off brief's text_hash) is computed at run time.
//
//   three     "Three runs of one role", "Keyboard reaches each run", "Run group
//             members count one by one": three runs of backend-engineer under
//             an orchestrator seen only through its stage signal (queued, so
//             the run group is the only running card)
//   eight     "More than six runs": runGroupSession(8) (support/crew-sessions.ts)
//   child     "Child wires leave below the runs", "Run text rendered as text",
//             "One run has no sub-card", "Role ran three times"
//   workflow  "Workflow members stay under their run"
//   motion    "Running card animates", "Paused card is still", "Held card is
//             still", "Reduced motion", "Paused agent is not counted as running"
//   fanout    "Fan-out counts", "Counts in Bahasa Indonesia", "Keyboard order
//             unchanged": five running sub-agents and one blocked one beside a
//             queued orchestrator
//   messages  the six "Last message to the agent on its card" scenarios
//   tasks     the four "Change task progress on the card" scenarios
//   files     "Three files written", "Nothing written", "Full list", and the
//             session the "Redacted export" scenario exports
import { createHash } from 'node:crypto';
import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { CHANGE, runGroupSession, SessionLog, type AgentRef } from './crew-sessions';

const CWD = '/workspace/project';
const OPUS = 'claude-opus-4-5';
const SONNET = 'claude-sonnet-4-5';

// ------------------------------------------------------------------ helpers

const sessionStart = (log: SessionLog): SessionLog =>
  log.add('session.start', { id: 'main', model: OPUS }, { payload: { cwd: CWD, permission_mode: 'default', source: 'startup', model: OPUS } });

const stageEnter = (log: SessionLog, change = CHANGE): SessionLog =>
  log.add('stage.enter', { id: 'main' }, { change, stage: { id: 'apply', status: 'running' }, payload: { source: 'skill', signal: 'openspec-apply-change' } });

const sub = (id: string, type: string, parent = 'main'): AgentRef => ({ id, type, parent_id: parent, parent_source: 'explicit', model: SONNET });

/** An agent.spawn; an empty `change` leaves change_id out, as the server writes an agent with no change. */
const spawn = (log: SessionLog, a: AgentRef, change: string, extra: Record<string, unknown> = {}): SessionLog =>
  log.add('agent.spawn', a, { ...(change !== '' ? { change } : {}), payload: { cwd: CWD, ...extra } });

const brief = (log: SessionLog, to: string, from: string, payload: Record<string, unknown>): SessionLog =>
  log.add('msg.brief', { id: to }, { payload: { from, to, ...payload } });

const report = (log: SessionLog, from: string, to: string, text: string): SessionLog => log.add('msg.report', { id: from }, { payload: { from, to, text } });

const pre = (log: SessionLog, id: string, call: string, tool: string, summary: string, extra: Record<string, unknown> = {}): SessionLog =>
  log.add('tool.pre', { id }, { payload: { tool, call_id: call, summary, ...extra } });

const post = (log: SessionLog, id: string, call: string, tool: string, extra: Record<string, unknown> = {}): SessionLog =>
  log.add('tool.post', { id }, { payload: { tool, call_id: call, ...extra } });

const stop = (log: SessionLog, id: string): SessionLog => log.add('agent.stop', { id }, { payload: { exit: 'done' } });

/** n runs of one role under the orchestrator: runs 1 to n-1 report and finish, run n keeps `activity` in flight. */
function runs(log: SessionLog, ids: readonly string[], role: string, activity: string): SessionLog {
  ids.forEach((id, i) => {
    const call = `toolu_${id.replace(/-/g, '_')}`;
    spawn(log, sub(id, role), CHANGE);
    brief(log, id, 'main', { text: `Implement task 1.${i + 1} of ${CHANGE}.` });
    const last = i === ids.length - 1;
    pre(log, id, call, 'Bash', last ? activity : 'go build ./...');
    if (last) return;
    post(log, id, call, 'Bash');
    report(log, id, 'main', `Task 1.${i + 1} of ${CHANGE} is done.`);
    stop(log, id);
  });
  return log;
}

// --------------------------------------------------------------- recordings

/** "Three runs of one role": backend-engineer three times, the first two done, the third running `go test ./...`. */
export const THREE = {
  session: 'e2e-ccl-three-runs',
  role: 'backend-engineer',
  runs: ['be-run-1', 'be-run-2', 'be-run-3'],
  activity: 'go test ./...',
} as const;

function threeRuns(): SessionLog {
  // The orchestrator is known only from its stage signal, so it stays queued and the
  // run group is the only sub-agent card beside it ("Run group members count one by one").
  const log = stageEnter(new SessionLog(THREE.session));
  return runs(log, THREE.runs, THREE.role, THREE.activity);
}

/** "Child wires leave below the runs", "Run text rendered as text", "One run has no sub-card", "Role ran three times". */
export const CHILD = {
  session: 'e2e-ccl-child-wires',
  role: 'backend-engineer',
  runs: ['bw-run-1', 'bw-run-2', 'bw-run-3'],
  /** The third run's activity: markup that must stay text (SEC-09). */
  markup: '<b>x</b>',
  child: { id: 'bw-tester', type: 'tester', activity: 'go test ./internal/auth/...' },
  single: { id: 'bw-front', type: 'frontend-engineer', activity: 'web/src/components/Login.tsx' },
  resumed: { id: 'bw-review', type: 'reviewer', activity: 'TODO(auth)' },
} as const;

function childWires(): SessionLog {
  const log = stageEnter(sessionStart(new SessionLog(CHILD.session)));
  runs(log, CHILD.runs, CHILD.role, CHILD.markup);
  // The third run spawns a tester of its own.
  const parent = CHILD.runs[2];
  spawn(log, sub(CHILD.child.id, CHILD.child.type, parent), CHANGE);
  brief(log, CHILD.child.id, parent, { text: 'Write the session tests.' });
  pre(log, CHILD.child.id, 'toolu_bw_tester', 'Bash', CHILD.child.activity);
  // A role that ran once: a run group of one member.
  spawn(log, sub(CHILD.single.id, CHILD.single.type), CHANGE);
  pre(log, CHILD.single.id, 'toolu_bw_front', 'Edit', CHILD.single.activity);
  // One agent id that ran three times (resumed twice): runs 3 on its own entry.
  spawn(log, sub(CHILD.resumed.id, CHILD.resumed.type), CHANGE);
  stop(log, CHILD.resumed.id);
  spawn(log, sub(CHILD.resumed.id, CHILD.resumed.type), CHANGE);
  stop(log, CHILD.resumed.id);
  spawn(log, sub(CHILD.resumed.id, CHILD.resumed.type), CHANGE);
  pre(log, CHILD.resumed.id, 'toolu_bw_review', 'Grep', CHILD.resumed.activity);
  return log;
}

/** "Workflow members stay under their run": builder ran twice on its own, then once inside a workflow run. */
export const WORKFLOW = {
  session: 'e2e-ccl-workflow',
  role: 'builder',
  runs: ['bd-run-1', 'bd-run-2'],
  activity: 'make lint',
  member: 'bd-wf-1',
  runId: 'wf_e2e00001-bld',
  name: 'build-all',
} as const;

function workflowMember(): SessionLog {
  const log = sessionStart(new SessionLog(WORKFLOW.session));
  WORKFLOW.runs.forEach((id, i) => {
    spawn(log, sub(id, WORKFLOW.role), '');
    brief(log, id, 'main', { text: `Build step ${i + 1}.` });
    pre(log, id, `toolu_${id.replace(/-/g, '_')}`, 'Bash', i === 0 ? 'make build' : WORKFLOW.activity);
    if (i === 0) {
      post(log, id, `toolu_${id.replace(/-/g, '_')}`, 'Bash');
      stop(log, id);
    }
  });
  pre(log, 'main', 'toolu_wf_e2e_1', 'Workflow', WORKFLOW.name);
  post(log, 'main', 'toolu_wf_e2e_1', 'Workflow');
  log.add('workflow.run', { id: 'main' }, { payload: { call_id: 'toolu_wf_e2e_1', name: WORKFLOW.name, run_id: WORKFLOW.runId, status: 'launched', task_id: 'wftaske2e1' } });
  // The same role (same parent, type, and change, so the same run group) inside the workflow run.
  spawn(log, { id: WORKFLOW.member, type: WORKFLOW.role, parent_id: 'main', parent_source: 'unknown' }, '', {
    workflow_run_id: WORKFLOW.runId,
    workflow_link: 'explicit',
  });
  pre(log, WORKFLOW.member, 'toolu_bd_wf_1', 'Bash', 'make test');
  return log;
}

/** "Running card animates" and the still cards: one running agent paused by the last event, one held on an approval. */
export const MOTION = {
  session: 'e2e-ccl-motion',
  work: { id: 'mo-work', type: 'backend-engineer', activity: 'go test ./...' },
  held: { id: 'mo-held', type: 'release-engineer', command: 'git push origin main' },
} as const;

function motion(): SessionLog {
  const log = stageEnter(sessionStart(new SessionLog(MOTION.session)));
  spawn(log, sub(MOTION.work.id, MOTION.work.type), CHANGE);
  brief(log, MOTION.work.id, 'main', { text: 'Run the auth tests.' });
  pre(log, MOTION.work.id, 'toolu_mo_work', 'Bash', MOTION.work.activity);
  spawn(log, sub(MOTION.held.id, MOTION.held.type), CHANGE);
  brief(log, MOTION.held.id, 'main', { text: 'Push the release branch.' });
  log.add('approval.request', { id: MOTION.held.id }, {
    change: CHANGE,
    payload: (id) => ({ request_id: id, tool: 'Bash', command: MOTION.held.command, summary: MOTION.held.command }),
  });
  pre(log, 'main', 'toolu_mo_wait', 'TaskOutput', 'Waiting for 2 agents');
  // The user pauses the running agent (the last event).
  return log.add('agent.pause', { id: MOTION.work.id }, { payload: { reason: 'user' } });
}

/** "Fan-out counts": five running sub-agents and one blocked one beside an orchestrator that is not running. */
export const FANOUT = {
  session: 'e2e-ccl-fanout',
  running: [
    { id: 'fo-planner', type: 'planner', tool: 'Read', summary: 'openspec/changes/add-auth/design.md' },
    { id: 'fo-backend', type: 'backend', tool: 'Edit', summary: 'internal/auth/session.go' },
    { id: 'fo-frontend', type: 'frontend', tool: 'Edit', summary: 'web/src/components/Login.tsx' },
    { id: 'fo-tester', type: 'tester', tool: 'Bash', summary: 'go test ./internal/auth/...' },
    { id: 'fo-reviewer', type: 'reviewer', tool: 'Grep', summary: 'TODO(auth)' },
  ],
  held: { id: 'fo-docs', type: 'docs-writer', command: 'rm -rf docs/old' },
} as const;

function fanout(): SessionLog {
  // No session.start: the orchestrator is seen only through its stage signal, so it is queued, not running.
  const log = stageEnter(new SessionLog(FANOUT.session));
  for (const r of FANOUT.running) {
    spawn(log, sub(r.id, r.type), CHANGE);
    brief(log, r.id, 'main', { text: `You are the ${r.type} for ${CHANGE}.` });
    pre(log, r.id, `toolu_${r.id.replace(/-/g, '_')}`, r.tool, r.summary);
  }
  spawn(log, sub(FANOUT.held.id, FANOUT.held.type), CHANGE);
  brief(log, FANOUT.held.id, 'main', { text: `You are the ${FANOUT.held.type} for ${CHANGE}.` });
  return log.add('approval.request', { id: FANOUT.held.id }, {
    change: CHANGE,
    payload: (id) => ({ request_id: id, tool: 'Bash', command: FANOUT.held.command, summary: FANOUT.held.command }),
  });
}

/** 600 code points, astral ones among them, so a cut by UTF-16 units would differ from a cut by code points. */
const LONG_UNITS = Array.from('Write the account settings guide: sign-in, recovery \u{1F4D8}, and sessions \u{1D4AE}. ');
export const LONG_BRIEF = Array.from({ length: 600 }, (_, i) => LONG_UNITS[i % LONG_UNITS.length]).join('');

/** The six "Last message to the agent on its card" scenarios. */
export const MESSAGES = {
  session: 'e2e-ccl-messages',
  /** The delta spec's agent `a1`. */
  front: { id: 'a1', type: 'frontend-engineer', text: 'Implement the login form' },
  back: { id: 'msg-back', type: 'backend-engineer', report: 'Session store done: the tests pass.' },
  long: { id: 'msg-long', type: 'docs-writer' },
  markup: { id: 'msg-markup', type: 'security-auditor', text: '<img src=x onerror=alert(1)>' },
  hidden: { id: 'msg-hidden', type: 'qa-engineer', len: 57 },
  none: { id: 'msg-none', type: 'explorer' },
} as const;

function messages(): SessionLog {
  const M = MESSAGES;
  const log = stageEnter(sessionStart(new SessionLog(M.session)));
  spawn(log, sub(M.front.id, M.front.type), CHANGE);
  brief(log, M.front.id, 'main', { text: M.front.text });
  pre(log, M.front.id, 'toolu_msg_front', 'Edit', 'web/src/components/Login.tsx');
  spawn(log, sub(M.back.id, M.back.type), CHANGE);
  brief(log, M.back.id, 'main', { text: 'Build the session store.' });
  pre(log, M.back.id, 'toolu_msg_back', 'Bash', 'go test ./internal/auth/...');
  post(log, M.back.id, 'toolu_msg_back', 'Bash');
  report(log, M.back.id, 'main', M.back.report);
  spawn(log, sub(M.long.id, M.long.type), CHANGE);
  brief(log, M.long.id, 'main', { text: LONG_BRIEF });
  spawn(log, sub(M.markup.id, M.markup.type), CHANGE);
  brief(log, M.markup.id, 'main', { text: M.markup.text });
  // Capture off: the adapter keeps only the body's keyed hash and length, no text.
  spawn(log, sub(M.hidden.id, M.hidden.type), CHANGE);
  brief(log, M.hidden.id, 'main', { text_hash: createHash('sha256').update('e2e capture-off brief').digest('hex'), text_len: M.hidden.len });
  spawn(log, sub(M.none.id, M.none.type), CHANGE);
  return pre(log, M.none.id, 'toolu_msg_none', 'Read', 'README.md');
}

/** The four "Change task progress on the card" scenarios; the last event is the second sync of add-auth. */
export const TASKS = {
  session: 'e2e-ccl-tasks',
  noTasks: 'fix-typo',
  auth: { id: 'ta-auth', type: 'backend-engineer' },
  free: { id: 'ta-free', type: 'helper' },
  typo: { id: 'ta-typo', type: 'docs-writer' },
} as const;

function tasks(): SessionLog {
  const T = TASKS;
  const log = stageEnter(sessionStart(new SessionLog(T.session)));
  log.add('change.sync', { id: 'main' }, { change: CHANGE, payload: { source: 'cli', completedTasks: 3, totalTasks: 10, status: 'in-progress' } });
  spawn(log, sub(T.auth.id, T.auth.type), CHANGE);
  brief(log, T.auth.id, 'main', { text: 'Implement tasks 1.1 to 1.4.' });
  pre(log, T.auth.id, 'toolu_ta_auth', 'Bash', 'go test ./internal/auth/...');
  spawn(log, sub(T.free.id, T.free.type), '');
  pre(log, T.free.id, 'toolu_ta_free', 'WebFetch', 'docs.example.test/retry');
  stageEnter(log, T.noTasks);
  log.add('change.sync', { id: 'main' }, { change: T.noTasks, payload: { source: 'cli', completedTasks: 0, totalTasks: 0, status: 'no-tasks' } });
  spawn(log, sub(T.typo.id, T.typo.type), T.noTasks);
  pre(log, T.typo.id, 'toolu_ta_typo', 'Edit', 'README.md');
  pre(log, 'main', 'toolu_ta_wait', 'TaskOutput', 'Waiting for 3 agents');
  return log.add('change.sync', { id: 'main' }, { change: CHANGE, payload: { source: 'cli', completedTasks: 4, totalTasks: 10, status: 'in-progress' } });
}

/** Files touched: completed writes as the adapter logs them, with the neutral payload key `file` (ADR-077). */
export const FILES = {
  session: 'e2e-ccl-files',
  three: { id: 'fi-three', type: 'backend-engineer', writes: ['/workspace/project/a.go', '/workspace/project/b.go', '/workspace/project/a.go', '/workspace/project/c.go'] },
  reader: { id: 'fi-read', type: 'explorer' },
  many: { id: 'fi-many', type: 'code-generator', count: 70 },
} as const;

export const manyFile = (i: number): string => `/workspace/project/gen/part-${String(i).padStart(2, '0')}.ts`;

function files(): SessionLog {
  const F = FILES;
  const log = stageEnter(sessionStart(new SessionLog(F.session)));
  spawn(log, sub(F.three.id, F.three.type), CHANGE);
  F.three.writes.forEach((file, i) => {
    pre(log, F.three.id, `toolu_fi_three_${i + 1}`, 'Edit', file, { file });
    post(log, F.three.id, `toolu_fi_three_${i + 1}`, 'Edit', { file });
  });
  spawn(log, sub(F.reader.id, F.reader.type), CHANGE);
  pre(log, F.reader.id, 'toolu_fi_read_1', 'Read', '/workspace/project/README.md');
  post(log, F.reader.id, 'toolu_fi_read_1', 'Read');
  pre(log, F.reader.id, 'toolu_fi_read_2', 'Grep', 'TODO');
  post(log, F.reader.id, 'toolu_fi_read_2', 'Grep');
  spawn(log, sub(F.many.id, F.many.type), CHANGE);
  for (let i = 1; i <= F.many.count; i++) {
    pre(log, F.many.id, `toolu_fi_many_${i}`, 'Write', manyFile(i), { file: manyFile(i) });
    post(log, F.many.id, `toolu_fi_many_${i}`, 'Write', { file: manyFile(i) });
  }
  return log;
}

/** The run-group recording of support/crew-sessions.ts for "More than six runs". */
export const EIGHT_RUNS = 8;

/** Every generated recording by server name. */
export const RECORDINGS = {
  THREE: { file: 'three-runs.events.jsonl', build: threeRuns },
  EIGHT: { file: 'eight-runs.events.jsonl', build: () => runGroupSession(EIGHT_RUNS) },
  CHILD: { file: 'child-wires.events.jsonl', build: childWires },
  WORKFLOW: { file: 'workflow-member.events.jsonl', build: workflowMember },
  MOTION: { file: 'motion.events.jsonl', build: motion },
  FANOUT: { file: 'fanout-counts.events.jsonl', build: fanout },
  MESSAGES: { file: 'last-messages.events.jsonl', build: messages },
  TASKS: { file: 'change-tasks.events.jsonl', build: tasks },
  FILES: { file: 'files-written.events.jsonl', build: files },
} as const;

export type RecordingName = keyof typeof RECORDINGS;

/** Writes every generated recording into `dir` (files 0600) and returns their paths by name. */
export function writeLivelinessRecordings(dir: string): Record<RecordingName, string> {
  mkdirSync(dir, { recursive: true });
  const out = {} as Record<RecordingName, string>;
  for (const [name, r] of Object.entries(RECORDINGS) as [RecordingName, (typeof RECORDINGS)[RecordingName]][]) {
    const file = join(dir, r.file);
    writeFileSync(file, r.build().jsonl(), { mode: 0o600 });
    out[name] = file;
  }
  return out;
}
