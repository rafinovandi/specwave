// The browser-side reducer and store (ARCHITECTURE §12, "one reducer, three
// drivers": live SSE, replay, and static export all feed this code).
//
// `apply` mirrors Go's project.Apply rule for rule. The rule table and the
// JavaScript hazards are in testdata/sessions/README.md, and parity.test.ts
// folds every golden session through this file. A change to a projection
// rule changes both reducers and the golden files together.
//
// Unlike Go's Apply, which may mutate its input, `apply` never touches the
// state it is given: it returns a new State that shares every untouched
// object with the old one, so a component can compare by reference.
import { compareCodePoints, limit, MAX_IDENT, MAX_TEXT, millis, stamp, truncate, wellFormed } from './text';
import type {
  Agent,
  AgentStatus,
  Change,
  CrewEvent,
  Dict,
  Group,
  Message,
  Note,
  NoteStatus,
  OpenSpecStatus,
  Request,
  Session,
  State,
  StageStatus,
  Time,
  WorkflowLink,
  WorkflowRun,
  WorkflowStatus,
} from './types';
import { cwdUpdate, worktreeSourceOf } from './worktree';

// Caps (internal/project/state.go).
export const MAX_AGENTS = 512;
export const MAX_CHANGES = 256;
export const MAX_PENDING_REQUESTS = 256;
/** Steering notes kept per agent (FR-6A); a new one beyond it removes the oldest note no longer queued. */
export const MAX_NOTES_PER_AGENT = 20;
/** Distinct files an agent's `files` list holds (Go's MaxFilesPerAgent, ADR-077). */
export const MAX_FILES_PER_AGENT = 64;
export const RESOLVED_REQUEST_CAPACITY = 1000;
export const MESSAGE_CAPACITY = 1000;
/** Go's MaxWorkflows (FR-36). */
export const MAX_WORKFLOWS = 256;
/** The largest completedTasks or totalTasks a change.sync is read at (Go's MaxTaskCount). */
export const MAX_TASK_COUNT = 1_000_000;
/** The orchestrator, always admitted beyond MAX_AGENTS. */
export const MAIN_AGENT_ID = 'main';

/** The v0 event kinds (internal/event). Any other kind is folded as a note. */
const KNOWN_KINDS: ReadonlySet<string> = new Set([
  'session.start', 'session.end',
  'stage.enter', 'stage.exit',
  'change.sync',
  'agent.spawn', 'agent.stop',
  'msg.brief', 'msg.report', 'msg.relay', 'msg.followup', 'msg.resume', 'msg.error',
  'tool.pre', 'tool.post', 'tool.fail',
  'task.created', 'task.completed',
  'approval.request', 'approval.decision',
  'steer.queued', 'steer.delivered', 'steer.expired', 'steer.withdrawn',
  'agent.pause', 'agent.resume',
  'worktree.create', 'worktree.remove',
  'usage.tokens',
  'workflow.run',
  'note',
]);

// ---------------------------------------------------------------- dictionaries

/** A new empty Dict (null prototype, so `__proto__` and `constructor` are ordinary keys). */
export function newDict<T>(): Dict<T> {
  return Object.create(null) as Dict<T>;
}

/** Whether id is an own key of d. */
export function has<T>(d: Dict<T>, id: string): boolean {
  return Object.hasOwn(d, id);
}

/** d[id], or undefined when id is not an own key. */
export function get<T>(d: Dict<T>, id: string): T | undefined {
  return Object.hasOwn(d, id) ? d[id] : undefined;
}

function copyDict<T>(d: Dict<T>): Dict<T> {
  return Object.assign(newDict<T>(), d);
}

// ---------------------------------------------------------------------- state

function emptySession(): Session {
  return {
    id: '', harness: '', harness_version: '', cwd: '', root: '', permission_mode: '',
    started_at: null, ended_at: null, end_reason: '',
  };
}

/** An empty State, as Go's project.New. */
export function emptyState(): State {
  return {
    session: emptySession(),
    changes: newDict(),
    agents: newDict(),
    groups: newDict(),
    workflows: newDict(),
    messages: [],
    requests: newDict(),
    cursor: '',
    dropped: { agents: 0, changes: 0, requests: 0, notes: 0, workflows: 0 },
    openspec: { state: '', reason: '', version: '', notice: '' },
  };
}

// ------------------------------------------------------------------- event read

/** An event after limitEvent: ids cut, ts in stored form, payload read as an object. */
interface Ev {
  id: string;
  kind: string;
  ts: Time;
  harness: string;
  harnessVersion: string;
  sessionId: string;
  changeId: string;
  agent: { id: string; type: string; parentId: string; parentSource: string; model: string };
  /** The envelope's stage, each member a string or "" (Go's Event.Stage; absent reads as empty). */
  stage: { id: string; status: string };
  payload: Record<string, unknown> | null;
}

function ident(v: unknown): string {
  return typeof v === 'string' ? limit(wellFormed(v), MAX_IDENT) : '';
}

function obj(v: unknown): Record<string, unknown> | null {
  return v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
}

/**
 * Go's limitEvent plus payload reading: every envelope identifier is made
 * well formed and cut to 256 code points before any rule runs, and ts takes
 * its stored form.
 */
function readEvent(e: CrewEvent): Ev {
  const ag = obj(e.agent);
  const st = obj(e.stage);
  return {
    id: ident(e.id),
    kind: typeof e.kind === 'string' ? e.kind : '',
    ts: stamp(e.ts),
    harness: ident(e.harness),
    harnessVersion: ident(e.harness_version),
    sessionId: ident(e.session_id),
    changeId: ident(e.change_id),
    agent: {
      id: ident(ag?.id),
      type: ident(ag?.type),
      parentId: ident(ag?.parent_id),
      parentSource: ident(ag?.parent_source),
      model: ident(ag?.model),
    },
    stage: {
      id: typeof st?.id === 'string' ? st.id : '',
      status: typeof st?.status === 'string' ? st.status : '',
    },
    payload: obj(e.payload),
  };
}

/** The member `key` when it is a JSON string (made well formed), else "". Exact key, own property only. */
function pstr(p: Record<string, unknown> | null, key: string): string {
  if (p === null || !Object.hasOwn(p, key)) return '';
  const v = p[key];
  return typeof v === 'string' ? wellFormed(v) : '';
}
const pident = (p: Record<string, unknown> | null, key: string): string => limit(pstr(p, key), MAX_IDENT);
const ptext = (p: Record<string, unknown> | null, key: string): string => limit(pstr(p, key), MAX_TEXT);

// ---------------------------------------------------------------------- draft

/** Pending and resolved request counts, derived from `requests` (Go's requestIndex). */
interface Index {
  pending: Map<string, number>;
  pendingTotal: number;
  resolved: number;
}

type Handler = (d: Draft, e: Ev, agentId: string | null) => void;

/**
 * A working copy of a State for one batch of events. Collections and entries
 * are copied the first time a rule writes to them and then changed in place,
 * so folding n events copies each collection once, not n times, and
 * everything the batch did not touch stays shared with the input state.
 */
class Draft {
  s: State;
  private owned = new Set<object>();
  private idx: Index | null = null;

  constructor(base: State) {
    this.s = { ...base };
  }

  private own<T extends object>(o: T): T {
    this.owned.add(o);
    return o;
  }

  session(): Session {
    if (!this.owned.has(this.s.session)) this.s.session = this.own({ ...this.s.session });
    return this.s.session;
  }

  openspec(): OpenSpecStatus {
    if (!this.owned.has(this.s.openspec)) this.s.openspec = this.own({ ...this.s.openspec });
    return this.s.openspec;
  }

  dropped(): State['dropped'] {
    if (!this.owned.has(this.s.dropped)) this.s.dropped = this.own({ ...this.s.dropped });
    return this.s.dropped;
  }

  private agents(): Dict<Agent> {
    if (!this.owned.has(this.s.agents)) this.s.agents = this.own(copyDict(this.s.agents));
    return this.s.agents;
  }

  private groups(): Dict<Group> {
    if (!this.owned.has(this.s.groups)) this.s.groups = this.own(copyDict(this.s.groups));
    return this.s.groups;
  }

  /** The group for writing (its member list copied too); it must exist. */
  group(id: string): Group {
    const all = this.groups();
    let g = all[id] as Group;
    if (!this.owned.has(g)) {
      g = this.own({ ...g, agents: g.agents.slice() });
      all[id] = g;
    }
    return g;
  }

  private workflowsDict(): Dict<WorkflowRun> {
    if (!this.owned.has(this.s.workflows)) this.s.workflows = this.own(copyDict(this.s.workflows));
    return this.s.workflows;
  }

  /** The workflow run for writing (its member list copied too); it must exist. */
  workflow(id: string): WorkflowRun {
    const all = this.workflowsDict();
    let w = all[id] as WorkflowRun;
    if (!this.owned.has(w)) {
      w = this.own({ ...w, members: w.members.slice() });
      all[id] = w;
    }
    return w;
  }

  addWorkflow(w: WorkflowRun): void {
    this.workflowsDict()[w.run_id] = this.own(w);
  }

  private changes(): Dict<Change> {
    if (!this.owned.has(this.s.changes)) this.s.changes = this.own(copyDict(this.s.changes));
    return this.s.changes;
  }

  private requests(): Dict<Request> {
    if (!this.owned.has(this.s.requests)) this.s.requests = this.own(copyDict(this.s.requests));
    return this.s.requests;
  }

  messages(): Message[] {
    if (!this.owned.has(this.s.messages)) this.s.messages = this.own(this.s.messages.slice());
    return this.s.messages;
  }

  /** The change for writing (its stages copied too); it must exist. */
  change(id: string): Change {
    const all = this.changes();
    let c = all[id] as Change;
    if (!this.owned.has(c)) {
      c = this.own({ ...c, stages: copyDict(c.stages) });
      this.own(c.stages);
      all[id] = c;
    }
    return c;
  }

  /** The agent for writing; it must exist. */
  agent(id: string): Agent {
    const all = this.agents();
    let a = all[id] as Agent;
    if (!this.owned.has(a)) {
      a = this.own({ ...a });
      all[id] = a;
    }
    return a;
  }

  /** The agent's notes for writing (the list copied the first time); the agent must exist. */
  notes(agentId: string): Note[] {
    const a = this.agent(agentId);
    if (!this.owned.has(a.notes)) a.notes = this.own(a.notes.slice());
    return a.notes;
  }

  /** The agent's files list for writing (the list copied the first time); the agent must exist. */
  files(agentId: string): string[] {
    const a = this.agent(agentId);
    if (!this.owned.has(a.files)) a.files = this.own(a.files.slice());
    return a.files;
  }

  /** The agent's queued note `id` for writing, else undefined: a note leaves queued once. */
  queuedNote(agentId: string | null, id: string): Note | undefined {
    if (agentId === null) return undefined;
    const i = noteIndex(this.s.agents[agentId] as Agent, id);
    if (i < 0 || (this.s.agents[agentId] as Agent).notes[i]?.status !== 'queued') return undefined;
    const notes = this.notes(agentId);
    const n = (notes[i] as Note);
    if (!this.owned.has(n)) {
      const w = this.own({ ...n });
      notes[i] = w;
      return w;
    }
    return n;
  }

  request(id: string): Request {
    const all = this.requests();
    let r = all[id] as Request;
    if (!this.owned.has(r)) {
      r = this.own({ ...r });
      all[id] = r;
    }
    return r;
  }

  addRequest(r: Request): void {
    this.requests()[r.id] = this.own(r);
  }

  /** Removes a resolved request. */
  removeRequest(id: string): void {
    const idx = this.index();
    delete this.requests()[id];
    idx.resolved--;
  }

  /**
   * Removes the resolved request with the oldest decided_at (null sorts as Go's
   * zero time, before any real time), ties broken by the smaller id in code-point
   * order. It reads only what State holds, so a reducer resynchronised from
   * /v1/state removes the same one.
   */
  evictResolved(): void {
    let key: string | null = null;
    let at = 0;
    for (const [k, r] of Object.entries(this.s.requests)) {
      if (r.status === 'pending') continue;
      const t = millis(r.decided_at);
      if (key === null || t < at || (t === at && compareCodePoints(k, key) < 0)) {
        key = k;
        at = t;
      }
    }
    if (key !== null) this.removeRequest(key);
  }

  index(): Index {
    if (this.idx === null) {
      const x: Index = { pending: new Map(), pendingTotal: 0, resolved: 0 };
      for (const r of Object.values(this.s.requests)) {
        if (r.status === 'pending') {
          x.pending.set(r.agent_id, (x.pending.get(r.agent_id) ?? 0) + 1);
          x.pendingTotal++;
        } else {
          x.resolved++;
        }
      }
      this.idx = x;
    }
    return this.idx;
  }

  hasPending(agentId: string): boolean {
    return (this.index().pending.get(agentId) ?? 0) > 0;
  }

  /** Marks an agent that is (again) alive: blocked while it has a pending request, else running (FR-34). */
  setLive(agentId: string): void {
    this.agent(agentId).status = this.hasPending(agentId) ? 'blocked' : 'running';
  }

  /** `id` when that change is in `changes`, else "": no field names a missing change. */
  changeRef(id: string): string {
    return has(this.s.changes, id) ? id : '';
  }

  apply(raw: CrewEvent): void {
    const e = readEvent(raw);
    this.s.cursor = e.id;
    if (!KNOWN_KINDS.has(e.kind) || e.kind === 'note') return;
    const agentId = this.common(e);
    HANDLERS.get(e.kind)?.(this, e, agentId);
    if (agentId !== null) this.applyGroups(agentId, e.kind === 'agent.spawn');
  }

  // ----------------------------------------------------------- run groups (FR-32)

  /**
   * The run-grouping step (Go's applyGroups), run after the kind's rule for
   * the event's agent. An agent whose key is unchanged stays where it is (an
   * agent.spawn recounts its group); otherwise it leaves its group and joins
   * the group of its new key, created with the agent's id when there is none.
   */
  private applyGroups(agentId: string, spawn: boolean): void {
    const ag = this.s.agents[agentId] as Agent;
    let g = get(this.s.groups, ag.group);
    if (g !== undefined && !g.agents.includes(ag.id)) g = undefined; // a stale reference
    if (g !== undefined && groupable(ag) && sameKey(g, ag)) {
      if (spawn) this.respawned(g.id, ag);
      return;
    }
    if (g !== undefined) this.leave(g.id, ag.id);
    if (this.s.agents[agentId]?.group !== '') this.agent(agentId).group = '';
    if (!groupable(ag)) return;
    let h = this.findGroup(ag);
    if (h === undefined) {
      h = this.own<Group>({
        id: ag.id, parent_id: ag.parent_id, type: ag.type, change_id: ag.change_id,
        agents: [], runs: 0, latest: '',
      });
      this.groups()[h.id] = h;
    } else {
      h = this.group(h.id);
    }
    h.agents.push(ag.id);
    this.agent(agentId).group = h.id;
    this.recount(h.id);
  }

  /** Removes the agent from the group: an empty group is deleted; one whose first member left takes the next member's id. */
  private leave(groupId: string, agentId: string): void {
    const g = this.group(groupId);
    g.agents = g.agents.filter((m) => m !== agentId);
    if (g.agents.length === 0) {
      delete this.groups()[g.id];
      return;
    }
    const first = g.agents[0] as string;
    if (g.id !== first) {
      const all = this.groups();
      delete all[g.id];
      g.id = first;
      all[first] = g;
      for (const m of g.agents) {
        if (has(this.s.agents, m)) this.agent(m).group = first;
      }
    }
    this.recount(g.id);
  }

  /** The group whose key is the agent's; the smallest id in code-point order when a hand-built state holds several. */
  private findGroup(ag: Agent): Group | undefined {
    let found: Group | undefined;
    let key = '';
    for (const [id, g] of Object.entries(this.s.groups)) {
      if (sameKey(g, ag) && (found === undefined || compareCodePoints(id, key) < 0)) {
        found = g;
        key = id;
      }
    }
    return found;
  }

  /** The group after its member started one more run: O(1) when the start is the new latest, else a recount. */
  private respawned(groupId: string, ag: Agent): void {
    const g = this.s.groups[groupId] as Group;
    const cur = get(this.s.agents, g.latest);
    if (cur !== undefined && cur !== ag && millis(ag.started_at) > millis(cur.started_at)) {
      const w = this.group(groupId);
      w.runs++;
      w.latest = ag.id;
      return;
    }
    this.recount(groupId);
  }

  /** Sets the group's runs and latest from its members (missing members are skipped). */
  private recount(groupId: string): void {
    const g = this.group(groupId);
    let runs = 0;
    let latest: Agent | undefined;
    for (const m of g.agents) {
      const a = get(this.s.agents, m);
      if (a === undefined) continue;
      runs += a.runs;
      if (latest === undefined || millis(a.started_at) >= millis(latest.started_at)) latest = a;
    }
    g.runs = runs;
    g.latest = latest === undefined ? '' : latest.id;
  }

  /**
   * What every known, non-note event says about the session, its change, and
   * its agent. Returns the agent's id, or null when the event names none or
   * the agent cap refused it.
   */
  private common(e: Ev): string | null {
    const sess = this.s.session;
    if ((sess.id === '' && e.sessionId !== '') || (sess.harness === '' && e.harness !== '') ||
        (e.harnessVersion !== '' && sess.harness_version !== e.harnessVersion)) {
      const w = this.session();
      if (w.id === '') w.id = e.sessionId;
      if (w.harness === '') w.harness = e.harness;
      if (e.harnessVersion !== '') w.harness_version = e.harnessVersion;
    }

    if (e.changeId !== '' && !has(this.s.changes, e.changeId)) {
      const all = this.changes();
      const n = Object.keys(all).length;
      if (n >= MAX_CHANGES) {
        this.dropped().changes++;
      } else {
        all[e.changeId] = this.own({
          id: e.changeId, title: '', order: n, stages: newDict(),
          completed_tasks: 0, total_tasks: 0, archived: false, status: '',
        });
      }
    }

    // change.sync is the OpenSpec poller's result, not agent activity: it takes
    // only the session and change parts above (FR-33).
    const id = e.agent.id;
    if (id === '' || e.kind === 'change.sync') return null;
    if (!has(this.s.agents, id)) {
      if (Object.keys(this.s.agents).length >= MAX_AGENTS && id !== MAIN_AGENT_ID) {
        this.dropped().agents++;
        return null;
      }
      this.agents()[id] = this.own<Agent>({
        id, type: '', model: '', parent_id: '', parent_source: '', change_id: '',
        status: 'queued', activity: '', activity_call_id: '', peak_context: 0, context_window: 0,
        worktree: '', branch: '', worktree_source: '', worktree_removed: false,
        paused: false, notes: [], files: [], runs: 0, group: '',
        workflow_run: '', workflow_link: '', started_at: e.ts, ended_at: null,
      });
    }
    // Latest non-empty value wins; change_id only when that change is known.
    const cur = this.s.agents[id] as Agent;
    const change = this.changeRef(e.changeId);
    if ((e.agent.type !== '' && e.agent.type !== cur.type) ||
        (e.agent.model !== '' && e.agent.model !== cur.model) ||
        (e.agent.parentId !== '' && e.agent.parentId !== cur.parent_id) ||
        (e.agent.parentSource !== '' && e.agent.parentSource !== cur.parent_source) ||
        (change !== '' && change !== cur.change_id)) {
      const a = this.agent(id);
      if (e.agent.type !== '') a.type = e.agent.type;
      if (e.agent.model !== '') a.model = e.agent.model;
      if (e.agent.parentId !== '') a.parent_id = e.agent.parentId;
      if (e.agent.parentSource !== '') a.parent_source = e.agent.parentSource;
      if (change !== '') a.change_id = change;
    }
    return id;
  }
}

/** A sub-agent with a parent and a type belongs to a run group; the orchestrator never does. */
function groupable(ag: Agent): boolean {
  return ag.id !== MAIN_AGENT_ID && ag.parent_id !== '' && ag.type !== '';
}

function sameKey(g: Group, ag: Agent): boolean {
  return g.parent_id === ag.parent_id && g.type === ag.type && g.change_id === ag.change_id;
}

/**
 * A count read from a payload: a JSON number that is a whole number from 1
 * to 2^53 - 1 (1, 1.0 and 1e0 alike), else 0. Never Number() or parseInt: the
 * string "7", true, and [7] are not counts.
 */
function pcount(p: Record<string, unknown> | null, key: string): number {
  if (p === null || !Object.hasOwn(p, key)) return 0;
  const v = p[key];
  return typeof v === 'number' && Number.isSafeInteger(v) && v >= 1 ? v : 0;
}

/** A flag is the JSON literal true, never truthiness. */
function pflag(p: Record<string, unknown> | null, key: string): boolean {
  return p !== null && Object.hasOwn(p, key) && p[key] === true;
}

function clearActivity(a: Agent): void {
  a.activity = '';
  a.activity_call_id = '';
}

// -------------------------------------------------------------------- handlers

const HANDLERS: ReadonlyMap<string, Handler> = new Map<string, Handler>([
  ['session.start', (d, e, id) => {
    const s = d.session();
    const cwd = ptext(e.payload, 'cwd');
    if (cwd !== '') s.cwd = cwd;
    // The root is the first non-empty cwd: a resumed or compacted session
    // reports where it is now, which never moves the root (FR-75).
    if (s.root === '') s.root = cwd;
    const mode = pident(e.payload, 'permission_mode');
    if (mode !== '') s.permission_mode = mode;
    if (s.started_at === null) s.started_at = e.ts;
    s.ended_at = null;
    s.end_reason = '';
    if (id !== null) {
      d.setLive(id);
      d.agent(id).ended_at = null;
    }
  }],

  ['session.end', (d, e, id) => {
    const s = d.session();
    s.ended_at = e.ts;
    s.end_reason = pident(e.payload, 'reason');
    // Every pause of the session lifts, not only the event's agent's (add-soft-pause).
    for (const k of Object.keys(d.s.agents)) {
      if ((d.s.agents[k] as Agent).paused) d.agent(k).paused = false;
    }
    // Running workflow runs end as unknown: no end signal arrived (FR-36).
    for (const [rid, w] of Object.entries(d.s.workflows)) {
      if (w.status === 'running') d.workflow(rid).status = 'unknown';
    }
    if (id !== null) {
      const a = d.agent(id);
      if (a.status !== 'failed') a.status = 'done';
      clearActivity(a);
      a.ended_at = e.ts;
    }
  }],

  ['agent.spawn', (d, e, id) => {
    if (id === null) return;
    linkWorkflow(d, e, id);
    d.setLive(id);
    const a = d.agent(id);
    a.runs++;
    a.started_at = e.ts;
    a.ended_at = null;
    clearActivity(a);
    attributeCwd(d, e, id);
  }],

  ['agent.stop', (d, e, id) => {
    if (id === null) return;
    linkWorkflow(d, e, id);
    const exit = pstr(e.payload, 'exit');
    const a = d.agent(id);
    a.status = exit === 'error' || exit === 'failed' ? 'failed' : 'done';
    clearActivity(a);
    a.ended_at = e.ts;
    a.paused = false;
    attributeCwd(d, e, id);
  }],

  // A pause (FR-6C) needs an open session and an agent that is not done or failed.
  ['agent.pause', (d, _e, id) => {
    if (id === null || d.s.session.ended_at !== null) return;
    const st = (d.s.agents[id] as Agent).status;
    if (st === 'queued' || st === 'running' || st === 'blocked') d.agent(id).paused = true;
  }],

  // A resume lifts a pause whatever its reason (user or expired).
  ['agent.resume', (d, _e, id) => {
    if (id !== null && (d.s.agents[id] as Agent).paused) d.agent(id).paused = false;
  }],

  ['tool.pre', (d, e, id) => {
    if (id === null) return;
    const a = d.agent(id);
    a.activity = ptext(e.payload, 'summary') || ptext(e.payload, 'tool');
    a.activity_call_id = pident(e.payload, 'call_id');
    if (a.status === 'queued') d.setLive(id);
    attributeCwd(d, e, id);
  }],

  ['tool.post', (d, e, id) => {
    toolEnd(d, e, id);
    if (id !== null) addFile(d, e, id);
  }],
  ['tool.fail', toolEnd],

  // Worktree rules (FR-75, internal/project/worktree.go).
  ['worktree.create', (d, e, id) => {
    const path = ptext(e.payload, 'path');
    if (id === null || path === '') return;
    Object.assign(d.agent(id), {
      worktree: path, branch: pident(e.payload, 'branch'), worktree_source: 'explicit', worktree_removed: false,
    });
  }],

  ['worktree.remove', (d, e, id) => {
    let path = ptext(e.payload, 'path');
    if (path === '' && id !== null) path = (d.s.agents[id] as Agent).worktree;
    if (path === '') return;
    for (const [k, a] of Object.entries(d.s.agents)) {
      if (a.worktree === path && !a.worktree_removed) d.agent(k).worktree_removed = true;
    }
  }],

  ['approval.request', (d, e, agentId) => {
    const rid = pident(e.payload, 'request_id') || e.id;
    const old = get(d.s.requests, rid);
    if (old !== undefined) {
      if (old.status === 'pending') return; // first wins: tool, command, and summary never change
      d.removeRequest(rid); // a repeat after resolution is a new request, from any agent
    }
    const idx = d.index();
    if (idx.pendingTotal >= MAX_PENDING_REQUESTS) {
      d.dropped().requests++;
      return;
    }
    const r: Request = {
      id: rid,
      agent_id: agentId ?? '',
      change_id: d.changeRef(e.changeId),
      tool: ptext(e.payload, 'tool'),
      command: ptext(e.payload, 'command'),
      summary: ptext(e.payload, 'summary'),
      status: 'pending',
      outcome: '',
      by: '',
      requested_at: e.ts,
      decided_at: null,
    };
    if (agentId !== null) d.agent(agentId).status = 'blocked';
    d.addRequest(r);
    idx.pending.set(r.agent_id, (idx.pending.get(r.agent_id) ?? 0) + 1);
    idx.pendingTotal++;
  }],

  ['approval.decision', (d, e) => {
    const rid = pident(e.payload, 'request_id');
    const found = get(d.s.requests, rid);
    if (found === undefined || found.status !== 'pending') return; // first decision wins
    const idx = d.index(); // before the request changes, so the counts are still its own
    const r = d.request(rid);
    r.status = 'resolved';
    r.outcome = pident(e.payload, 'outcome');
    r.by = pident(e.payload, 'by');
    r.decided_at = e.ts;
    const left = (idx.pending.get(r.agent_id) ?? 0) - 1;
    if (left <= 0) idx.pending.delete(r.agent_id);
    else idx.pending.set(r.agent_id, left);
    idx.pendingTotal--;
    idx.resolved++;
    if (idx.resolved > RESOLVED_REQUEST_CAPACITY) d.evictResolved();
    const ag = get(d.s.agents, r.agent_id);
    if (ag !== undefined && ag.status === 'blocked') d.setLive(r.agent_id);
  }],

  // The agent's context meter (FR-50, FR-52): the latest valid reading wins, and
  // a reading with no valid peak changes nothing.
  ['usage.tokens', (d, e, id) => {
    if (id === null) return;
    if (pflag(e.payload, 'unavailable')) {
      const a = get(d.s.agents, id) as Agent;
      if (a.peak_context !== 0 || a.context_window !== 0) {
        const w = d.agent(id);
        w.peak_context = 0;
        w.context_window = 0;
      }
      return;
    }
    const peak = pcount(e.payload, 'peak_context_tokens');
    if (peak === 0) return;
    const w = d.agent(id);
    w.peak_context = peak;
    w.context_window = pcount(e.payload, 'window');
  }],

  ['steer.queued', steerQueued],
  ['steer.delivered', steerDelivered],
  ['steer.expired', steerClosed],
  ['steer.withdrawn', steerClosed],

  ['workflow.run', (d, e, id) => workflowRun(d, e, id)],

  ['change.sync', (d, e) => changeSync(d, e)],
  ['stage.enter', (d, e) => stageEvent(d, e)],
  ['stage.exit', (d, e) => stageEvent(d, e)],

  ['msg.brief', message],
  ['msg.report', message],
  ['msg.relay', message],
  ['msg.followup', message],
  ['msg.resume', message],
  ['msg.error', message],
]);

// ------------------------------------------------- OpenSpec sync (FR-22 to FR-26)

const STAGE_IDS: readonly string[] = ['explore', 'propose', 'specs', 'design', 'tasks', 'apply', 'verify', 'archive'];
const STAGE_STATUSES: ReadonlySet<string> = new Set(['queued', 'running', 'done', 'blocked', 'failed']);

/** A JSON number holding an integer from 0 to MAX_TASK_COUNT (null, strings, and fractions are not counts). */
function ptaskCount(p: Record<string, unknown> | null, key: string): number | null {
  if (p === null || !Object.hasOwn(p, key)) return null;
  const v = p[key];
  if (typeof v !== 'number' || !Number.isInteger(v) || v < 0 || v > MAX_TASK_COUNT) return null;
  return v === 0 ? 0 : v; // -0 reads as 0
}

/** Sets a stage: a queued status never lowers a running one, any other status replaces it. */
function setStage(c: Change, id: string, st: StageStatus): void {
  if (st === 'queued' && get(c.stages, id) === 'running') return;
  c.stages[id] = st;
}

/**
 * change.sync (Go's applyChangeSync). payload.openspec, an object, replaces the
 * session's OpenSpec status whole; completedTasks, totalTasks, status (a JSON
 * string, the CLI's word for the change), stages, and
 * archived update the event's change when it is in State. An absent or invalid
 * member leaves its field as it was. The CLI's done and blocked win over
 * inference.
 */
function changeSync(d: Draft, e: Ev): void {
  const p = e.payload;
  if (p !== null && Object.hasOwn(p, 'openspec')) {
    const o = obj(p.openspec);
    if (o !== null) {
      const w = d.openspec();
      w.state = pident(o, 'state');
      w.reason = pident(o, 'reason');
      w.version = pident(o, 'version');
      w.notice = pident(o, 'notice');
    }
  }
  if (!has(d.s.changes, e.changeId)) return;
  const done = ptaskCount(p, 'completedTasks');
  const total = ptaskCount(p, 'totalTasks');
  const status = p !== null && Object.hasOwn(p, 'status') && typeof p.status === 'string' ? pident(p, 'status') : null;
  const raw = p !== null && Object.hasOwn(p, 'stages') ? obj(p.stages) : null;
  const archived = p !== null && Object.hasOwn(p, 'archived') && typeof p.archived === 'boolean' ? p.archived : null;
  const c = d.change(e.changeId);
  if (done !== null) c.completed_tasks = done;
  if (total !== null) c.total_tasks = total;
  if (status !== null) c.status = status;
  if (raw !== null) {
    for (const id of STAGE_IDS) {
      const st = pstr(raw, id);
      if (STAGE_STATUSES.has(st)) setStage(c, id, st as StageStatus);
    }
  }
  if (archived !== null) {
    c.archived = archived;
    if (archived) setStage(c, 'archive', 'done');
  }
}

/**
 * stage.enter and stage.exit (Go's applyStage): inferred from skills and
 * openspec commands. They need a change in State and a known stage id and
 * status, and replace the stage's status only while it is unset, queued, or
 * running; done, blocked, and failed change only with a later change.sync.
 */
function stageEvent(d: Draft, e: Ev): void {
  if (!has(d.s.changes, e.changeId)) return;
  if (!STAGE_IDS.includes(e.stage.id) || !STAGE_STATUSES.has(e.stage.status)) return;
  const cur = get(get(d.s.changes, e.changeId)!.stages, e.stage.id);
  if (cur !== undefined && cur !== 'queued' && cur !== 'running') return;
  setStage(d.change(e.changeId), e.stage.id, e.stage.status as StageStatus);
}

/** The index of the agent's note `id`, or -1; an empty id matches nothing. */
function noteIndex(ag: Agent, id: string): number {
  return id === '' ? -1 : ag.notes.findIndex((n) => n.id === id);
}

/**
 * steer.queued (Go's applySteerQueued): adds a queued note to the event's
 * agent. No note_id, or one the agent already has, changes nothing (first
 * wins). At MAX_NOTES_PER_AGENT the agent's oldest note that is no longer
 * queued goes first; when every note is queued the new one is refused and
 * counted in dropped.notes.
 */
function steerQueued(d: Draft, e: Ev, id: string | null): void {
  const nid = pident(e.payload, 'note_id');
  if (id === null || nid === '' || noteIndex(d.s.agents[id] as Agent, nid) >= 0) return;
  const cur = (d.s.agents[id] as Agent).notes;
  let drop = -1;
  if (cur.length >= MAX_NOTES_PER_AGENT) {
    drop = cur.findIndex((n) => n.status !== 'queued');
    if (drop < 0) {
      d.dropped().notes++;
      return;
    }
  }
  const notes = d.notes(id);
  if (drop >= 0) notes.splice(drop, 1);
  notes.push({ id: nid, text: ptext(e.payload, 'text'), status: 'queued', via: '', queued_at: e.ts, delivered_at: null });
}

/**
 * steer.delivered (Go's applySteerDelivered): marks the queued note
 * delivered with its hook (via) and the time. A block at agent.stop sends the
 * agent back to work: it is live again and ended_at is cleared (FR-69).
 */
function steerDelivered(d: Draft, e: Ev, id: string | null): void {
  const n = d.queuedNote(id, pident(e.payload, 'note_id'));
  if (n === undefined || id === null) return;
  n.status = 'delivered';
  n.via = pident(e.payload, 'via');
  n.delivered_at = e.ts;
  if (n.via === 'agent.stop') {
    d.setLive(id);
    d.agent(id).ended_at = null;
  }
}

/** steer.expired and steer.withdrawn (Go's applySteerClosed): the queued note becomes expired (with via) or withdrawn. */
function steerClosed(d: Draft, e: Ev, id: string | null): void {
  const n = d.queuedNote(id, pident(e.payload, 'note_id'));
  if (n === undefined) return;
  if (e.kind === 'steer.expired') {
    n.status = 'expired';
    n.via = pident(e.payload, 'via');
  } else {
    n.status = 'withdrawn';
  }
}

/** workflow.run payload statuses and the projected status each gives (Go's workflowStatus). */
const WORKFLOW_STATUS: ReadonlyMap<string, WorkflowStatus> = new Map<string, WorkflowStatus>([
  ['launched', 'running'],
  ['running', 'running'],
  ['done', 'done'],
  ['failed', 'failed'],
  ['unknown', 'unknown'],
]);

/**
 * workflow.run (Go's applyWorkflowRun, FR-36): creates the run named by
 * run_id (unless MAX_WORKFLOWS is reached), then sets its status; done and
 * failed set ended_at, running clears it, unknown keeps it.
 */
function workflowRun(d: Draft, e: Ev, agentId: string | null): void {
  const id = pident(e.payload, 'run_id');
  const status = WORKFLOW_STATUS.get(pstr(e.payload, 'status'));
  if (id === '' || status === undefined) return;
  if (!has(d.s.workflows, id)) {
    if (Object.keys(d.s.workflows).length >= MAX_WORKFLOWS) {
      d.dropped().workflows++;
      return;
    }
    d.addWorkflow({
      run_id: id, task_id: '', name: '', summary: '', status: 'running', error: '',
      agent_id: agentId ?? '', members: [], started_at: e.ts, ended_at: null,
    });
  }
  const w = d.workflow(id);
  const task = pident(e.payload, 'task_id');
  if (task !== '') w.task_id = task;
  const name = pident(e.payload, 'name');
  if (name !== '') w.name = name;
  const summary = ptext(e.payload, 'summary');
  if (summary !== '') w.summary = summary;
  const error = ptext(e.payload, 'error');
  if (error !== '') w.error = error;
  w.status = status;
  if (status === 'running') w.ended_at = null;
  else if (status === 'done' || status === 'failed') w.ended_at = e.ts;
}

/**
 * The workflow link step of agent.spawn and agent.stop (Go's linkWorkflow,
 * FR-37): payload workflow_run_id names a run in State and workflow_link is
 * explicit or inferred. An explicit link is never replaced by an inferred
 * one; a link to another run moves the agent.
 */
function linkWorkflow(d: Draft, e: Ev, agentId: string): void {
  const id = pident(e.payload, 'workflow_run_id');
  const link = pstr(e.payload, 'workflow_link');
  if (!has(d.s.workflows, id) || (link !== 'explicit' && link !== 'inferred')) return;
  const cur = d.s.agents[agentId] as Agent;
  if (cur.workflow_link === 'explicit' && link === 'inferred') return;
  if (cur.workflow_run !== id) {
    if (has(d.s.workflows, cur.workflow_run)) {
      const old = d.workflow(cur.workflow_run);
      old.members = old.members.filter((m) => m !== agentId);
    }
    const w = d.workflow(id);
    if (!w.members.includes(agentId)) w.members.push(agentId);
  }
  if (cur.workflow_run !== id || cur.workflow_link !== link) {
    const a = d.agent(agentId);
    a.workflow_run = id;
    a.workflow_link = link as WorkflowLink;
  }
}

/** tool.post and tool.fail clear the activity when the call matches, or either side has no call id. */
function toolEnd(d: Draft, e: Ev, id: string | null): void {
  if (id === null) return;
  const call = pident(e.payload, 'call_id');
  const a = d.agent(id);
  if (a.activity_call_id === '' || call === '' || call === a.activity_call_id) clearActivity(a);
  if (a.status === 'queued') d.setLive(id);
  attributeCwd(d, e, id);
}

/**
 * A completed write names its file (ADR-077): tool.post only, the payload's `file`, else `file_hash`, cut to
 * 256 code points, kept once, at most MAX_FILES_PER_AGENT. A failed or pending write touched no file. The
 * membership test is on an array by exact string, never a map keyed by the path (`__proto__` is a path).
 */
function addFile(d: Draft, e: Ev, id: string): void {
  const file = pident(e.payload, 'file') || pident(e.payload, 'file_hash');
  if (file === '') return;
  const cur = (d.s.agents[id] as Agent).files;
  if (cur.length >= MAX_FILES_PER_AGENT || cur.includes(file)) return;
  d.files(id).push(file);
}

/** The cwd rule after agent.spawn, agent.stop and tool.* (FR-75): see worktree.ts. */
function attributeCwd(d: Draft, e: Ev, id: string): void {
  const u = cwdUpdate(d.s.agents[id] as Agent, d.s.session.root, ptext(e.payload, 'cwd'));
  if (u !== null) Object.assign(d.agent(id), u);
}

/** A msg.* event joins the ring; its text is cut to 2,000 code points (FR-44). */
function message(d: Draft, e: Ev): void {
  const { text, cut } = truncate(pstr(e.payload, 'text'), MAX_TEXT);
  const ring = d.messages();
  ring.push({
    id: e.id,
    kind: e.kind,
    from: pident(e.payload, 'from'),
    to: pident(e.payload, 'to'),
    via: pident(e.payload, 'via'),
    change_id: d.changeRef(e.changeId),
    text,
    truncated: cut,
    ts: e.ts,
  });
  if (ring.length > MESSAGE_CAPACITY) ring.shift();
}

// ------------------------------------------------------------------ public API

/**
 * Folds events into state in order and returns the result. The input state is
 * not modified. Equivalent to calling `apply` once per event, but copies each
 * collection once for the whole batch.
 */
export function applyAll(state: State, events: Iterable<CrewEvent>): State {
  const d = new Draft(state);
  for (const e of events) d.apply(e);
  return d.s;
}

/** Folds one event into state and returns the new State (Go's project.Apply). Never throws. */
export function apply(state: State, event: CrewEvent): State {
  return applyAll(state, [event]);
}

/** Folds events in order from an empty State (Go's project.Fold). */
export function fold(events: Iterable<CrewEvent>): State {
  return applyAll(emptyState(), events);
}

// -------------------------------------------------------------------- hydrate

const str = (v: unknown): string => (typeof v === 'string' ? v : '');
const num = (v: unknown): number => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
const time = (v: unknown): Time => stamp(v);

function dictOf<T>(raw: unknown, conv: (v: Record<string, unknown>) => T): Dict<T> {
  const out = newDict<T>();
  const o = obj(raw);
  if (o === null) return out;
  for (const key of Object.keys(o)) {
    const v = obj(o[key]);
    if (v !== null) out[key] = conv(v);
  }
  return out;
}

/**
 * Builds a State from a /v1/state document (the JSON the Go projector
 * writes). Anything missing or mistyped reads as empty, so a snapshot from a
 * newer server (extra fields) or a damaged one never throws.
 */
export function hydrate(raw: unknown): State {
  const root = obj(raw) ?? {};
  const s = obj(root.session) ?? {};
  const dr = obj(root.dropped) ?? {};
  const os = obj(root.openspec) ?? {};
  const messages = Array.isArray(root.messages) ? root.messages : [];
  return {
    session: {
      id: str(s.id), harness: str(s.harness), harness_version: str(s.harness_version),
      cwd: str(s.cwd), root: str(s.root), permission_mode: str(s.permission_mode),
      started_at: time(s.started_at), ended_at: time(s.ended_at), end_reason: str(s.end_reason),
    },
    changes: dictOf(root.changes, (c): Change => ({
      id: str(c.id), title: str(c.title), order: num(c.order),
      stages: stagesOf(c.stages),
      completed_tasks: num(c.completed_tasks), total_tasks: num(c.total_tasks), archived: c.archived === true,
      status: str(c.status),
    })),
    agents: dictOf(root.agents, (a): Agent => ({
      id: str(a.id), type: str(a.type), model: str(a.model), parent_id: str(a.parent_id),
      parent_source: str(a.parent_source), change_id: str(a.change_id),
      status: (str(a.status) || 'queued') as AgentStatus,
      activity: str(a.activity), activity_call_id: str(a.activity_call_id),
      peak_context: num(a.peak_context), context_window: num(a.context_window),
      worktree: str(a.worktree), branch: str(a.branch),
      worktree_source: worktreeSourceOf(a.worktree_source), worktree_removed: a.worktree_removed === true,
      paused: a.paused === true,
      notes: (Array.isArray(a.notes) ? a.notes : []).flatMap((n) => {
        const o = obj(n);
        return o === null ? [] : [{
          id: str(o.id), text: str(o.text), status: str(o.status) as NoteStatus, via: str(o.via),
          queued_at: time(o.queued_at), delivered_at: time(o.delivered_at),
        }];
      }),
      files: Array.isArray(a.files) ? a.files.filter((f): f is string => typeof f === 'string') : [],
      runs: num(a.runs), group: str(a.group),
      workflow_run: str(a.workflow_run), workflow_link: linkOf(a.workflow_link),
      started_at: time(a.started_at), ended_at: time(a.ended_at),
    })),
    groups: dictOf(root.groups, (g): Group => ({
      id: str(g.id), parent_id: str(g.parent_id), type: str(g.type), change_id: str(g.change_id),
      agents: Array.isArray(g.agents) ? g.agents.filter((m): m is string => typeof m === 'string') : [],
      runs: num(g.runs), latest: str(g.latest),
    })),
    workflows: dictOf(root.workflows, (w): WorkflowRun => ({
      run_id: str(w.run_id), task_id: str(w.task_id), name: str(w.name), summary: str(w.summary),
      status: WORKFLOW_STATUS.get(str(w.status)) ?? 'unknown', error: str(w.error), agent_id: str(w.agent_id),
      members: Array.isArray(w.members) ? w.members.filter((m): m is string => typeof m === 'string') : [],
      started_at: time(w.started_at), ended_at: time(w.ended_at),
    })),
    messages: messages.slice(-MESSAGE_CAPACITY).flatMap((m): Message[] => {
      const o = obj(m);
      return o === null ? [] : [{
        id: str(o.id), kind: str(o.kind), from: str(o.from), to: str(o.to), via: str(o.via),
        change_id: str(o.change_id), text: str(o.text), truncated: o.truncated === true, ts: time(o.ts),
      }];
    }),
    requests: dictOf(root.requests, (r): Request => ({
      id: str(r.id), agent_id: str(r.agent_id), change_id: str(r.change_id), tool: str(r.tool),
      command: str(r.command), summary: str(r.summary), status: r.status === 'resolved' ? 'resolved' : 'pending',
      outcome: str(r.outcome), by: str(r.by), requested_at: time(r.requested_at), decided_at: time(r.decided_at),
    })),
    cursor: str(root.cursor),
    dropped: {
      agents: num(dr.agents), changes: num(dr.changes), requests: num(dr.requests),
      notes: num(dr.notes), workflows: num(dr.workflows),
    },
    openspec: { state: str(os.state), reason: str(os.reason), version: str(os.version), notice: str(os.notice) },
  };
}

function linkOf(v: unknown): WorkflowLink {
  return v === 'explicit' || v === 'inferred' ? v : '';
}

function stagesOf(raw: unknown): Dict<Change['stages'][string]> {
  const out = newDict<Change['stages'][string]>();
  const o = obj(raw);
  if (o !== null) for (const k of Object.keys(o)) out[k] = str(o[k]) as Change['stages'][string];
  return out;
}

// ---------------------------------------------------------------------- store

export interface Store {
  /** The current state. Always up to date, even between notifications. */
  getState(): State;
  /** Calls listener with the new state, at most once per animation frame. Returns an unsubscribe function. */
  subscribe(listener: (state: State) => void): () => void;
  /** Folds one event in at once. */
  apply(event: CrewEvent): void;
  /** Folds a batch of events in at once. */
  applyAll(events: Iterable<CrewEvent>): void;
  /** Replaces the whole state, for example with a fresh /v1/state snapshot. */
  replace(state: State): void;
  /**
   * Calls listener with each event folded in by `apply` or `applyAll`, at once and in order (not for
   * `replace`). For notices that need what the projection does not keep, such as an `agent.resume`
   * reason. Returns an unsubscribe function.
   */
  observe(listener: (event: CrewEvent) => void): () => void;
}

export interface StoreOptions {
  initial?: State;
  /** Runs cb once, soon; default requestAnimationFrame, or a 16 ms timer where there is none. */
  schedule?: (cb: () => void) => void;
  /** Receives an error thrown by a subscriber; default rethrows it outside the notification loop. */
  onError?: (err: unknown) => void;
}

const defaultSchedule = (cb: () => void): void => {
  if (typeof requestAnimationFrame === 'function') requestAnimationFrame(() => cb());
  else setTimeout(cb, 16);
};

/**
 * A store around the reducer. State changes apply immediately (so
 * `getState()` and the cursor are exact), and subscribers are told once per
 * animation frame however many events arrived, which keeps a burst of
 * 200 events a second to at most one render per frame (NFR-01).
 */
export function createStore(options: StoreOptions = {}): Store {
  const schedule = options.schedule ?? defaultSchedule;
  const onError =
    options.onError ??
    ((err: unknown): void => {
      queueMicrotask(() => {
        throw err;
      });
    });
  let state = options.initial ?? emptyState();
  const listeners = new Set<(s: State) => void>();
  const observers = new Set<(e: CrewEvent) => void>();
  let queued = false;
  const seen = (e: CrewEvent): void => {
    for (const fn of [...observers]) {
      try {
        fn(e);
      } catch (err) {
        onError(err);
      }
    }
  };

  const flush = (): void => {
    queued = false;
    for (const fn of [...listeners]) {
      try {
        fn(state);
      } catch (err) {
        onError(err);
      }
    }
  };
  const changed = (): void => {
    if (queued) return;
    queued = true;
    schedule(flush);
  };

  return {
    getState: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    apply(event) {
      state = apply(state, event);
      if (observers.size > 0) seen(event);
      changed();
    },
    applyAll(events) {
      if (observers.size === 0) state = applyAll(state, events);
      else {
        // One batch fold keeps the copy-once cost; the observers read each event, not the states between.
        const list = Array.isArray(events) ? (events as CrewEvent[]) : [...events];
        state = applyAll(state, list);
        for (const e of list) seen(e);
      }
      changed();
    },
    replace(next) {
      state = next;
      changed();
    },
    observe(listener) {
      observers.add(listener);
      return () => {
        observers.delete(listener);
      };
    },
  };
}
