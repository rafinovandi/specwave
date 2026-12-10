// Types for the dashboard projection and the events that feed it. State
// mirrors the Go projection (internal/project, ARCHITECTURE §6) field for
// field, so a /v1/state snapshot and a fold of the same events are the same
// document. Every field is always present: strings "", numbers 0, booleans
// false, lists [], maps {}, times null.

/** An ISO 8601 UTC time with three fractional digits (Date.prototype.toISOString), or null. */
export type Time = string | null;

/**
 * A map keyed by an id from the log. Ids such as `__proto__` and
 * `constructor` are ordinary keys (testdata/sessions/README.md, "Prototype
 * keys"), so a Dict has a null prototype; read it with `has`/`get` from
 * store.ts, never with `in` or `d[id] ?? ...`.
 */
export type Dict<T> = Record<string, T>;

export type AgentStatus = 'queued' | 'running' | 'blocked' | 'done' | 'failed';
export type RequestStatus = 'pending' | 'resolved';
export type NoteStatus = 'queued' | 'delivered' | 'expired' | 'withdrawn';
export type StageStatus = 'queued' | 'running' | 'done' | 'blocked' | 'failed';
/** A workflow run's projected status (FR-36); a launch shows as running. */
export type WorkflowStatus = 'running' | 'done' | 'failed' | 'unknown';
export type WorkflowLink = 'explicit' | 'inferred' | '';
/** How an agent's worktree was found (FR-75): a worktree event, or its cwd. */
export type WorktreeSource = 'explicit' | 'inferred' | '';

export interface Session {
  id: string;
  harness: string;
  harness_version: string;
  cwd: string;
  /** The first non-empty session.start cwd, never moved: the worktree attribution root (FR-75). */
  root: string;
  permission_mode: string;
  started_at: Time;
  ended_at: Time;
  end_reason: string;
}

export interface Change {
  id: string;
  title: string;
  order: number;
  stages: Dict<StageStatus>;
  completed_tasks: number;
  total_tasks: number;
  archived: boolean;
  /** The CLI's word for the change (in-progress, no-tasks, complete, ...) from `change.sync`; "" until one carries it (FR-74). */
  status: string;
}

export interface Note {
  id: string;
  text: string;
  status: NoteStatus;
  /** The hook that delivered or expired it: tool.pre, tool.post, agent.stop, session.end. */
  via: string;
  queued_at: Time;
  /** null unless delivered. */
  delivered_at: Time;
}

export interface Agent {
  id: string;
  type: string;
  model: string;
  parent_id: string;
  parent_source: string;
  change_id: string;
  status: AgentStatus;
  activity: string;
  activity_call_id: string;
  peak_context: number;
  context_window: number;
  worktree: string;
  branch: string;
  /** explicit (a worktree event), inferred (the agent's cwd), or "" (FR-75). */
  worktree_source: WorktreeSource;
  /** Set by worktree.remove; the path and branch stay. */
  worktree_removed: boolean;
  paused: boolean;
  notes: Note[];
  /** Distinct files the agent has written, first write first, at most 64 of 256 code points (ADR-077). */
  files: string[];
  runs: number;
  /** Id of the agent's run group, "" for none (FR-32). */
  group: string;
  /** Run id of the agent's workflow run, "" for none (FR-37). */
  workflow_run: string;
  /** How the agent was linked to its run: explicit, inferred, or "" (FR-37). */
  workflow_link: WorkflowLink;
  started_at: Time;
  ended_at: Time;
}

/**
 * A run group (FR-32): the sub-agents that share a parent, a type and a
 * change. `id` is the id of its first member (`agents[0]`).
 */
export interface Group {
  id: string;
  parent_id: string;
  type: string;
  /** "" is Unassigned (FR-33). */
  change_id: string;
  /** Member agent ids, in order of joining. */
  agents: string[];
  /** The sum of the members' runs. */
  runs: number;
  /** The member with the latest started_at, ties to the later member. */
  latest: string;
}

/** A harness workflow run (FR-36): background agents started by one workflow call. */
export interface WorkflowRun {
  run_id: string;
  task_id: string;
  name: string;
  summary: string;
  status: WorkflowStatus;
  error: string;
  /** The agent that launched the run. */
  agent_id: string;
  /** Linked agent ids, in order of linking (FR-37). */
  members: string[];
  started_at: Time;
  /** Set on done or failed; null otherwise. */
  ended_at: Time;
}

export interface Message {
  id: string;
  kind: string;
  from: string;
  to: string;
  via: string;
  change_id: string;
  text: string;
  truncated: boolean;
  ts: Time;
}

export interface Request {
  id: string;
  agent_id: string;
  change_id: string;
  tool: string;
  command: string;
  /** The payload summary: the arguments of a tool with no command (FR-63). The tool name with capture off. */
  summary: string;
  status: RequestStatus;
  outcome: string;
  by: string;
  requested_at: Time;
  decided_at: Time;
}

export interface Dropped {
  agents: number;
  changes: number;
  requests: number;
  notes: number;
  workflows: number;
}

/**
 * The session's OpenSpec availability and version notice (FR-25, FR-26), from
 * a change.sync. Stable codes shown as text; all four read "" until the first
 * reconciliation.
 */
export interface OpenSpecStatus {
  state: string;
  reason: string;
  version: string;
  notice: string;
}

export interface State {
  session: Session;
  changes: Dict<Change>;
  agents: Dict<Agent>;
  /** Run groups by id (FR-32). */
  groups: Dict<Group>;
  /** Workflow runs by run id (FR-36, FR-37). */
  workflows: Dict<WorkflowRun>;
  /** Oldest first, newest last; at most 1,000. */
  messages: Message[];
  requests: Dict<Request>;
  /** Id of the last applied event (FR-83). */
  cursor: string;
  dropped: Dropped;
  openspec: OpenSpecStatus;
}

/**
 * A CrewEvent as the server encodes it (ARCHITECTURE §5). The reducer reads
 * every field defensively: a missing or mistyped one reads as empty, and
 * `payload` is whatever JSON the producer sent.
 */
export interface CrewEvent {
  v?: number;
  id: string;
  ts?: string;
  harness?: string;
  harness_version?: string;
  session_id?: string;
  change_id?: string;
  agent?: {
    id?: string;
    type?: string;
    parent_id?: string;
    parent_source?: string;
    model?: string;
  };
  kind: string;
  stage?: { id?: string; status?: string };
  payload?: unknown;
  raw_ref?: string;
}

/** What the connection indicator shows (FR-83). `loading` and `resyncing` show as reconnecting. */
export type ConnectionState = 'loading' | 'connected' | 'reconnecting' | 'resyncing' | 'offline';

/** Why the connection is offline, when the client knows. */
export type ConnectionReason = 'no-token' | 'unauthorized' | 'forbidden' | 'failures' | '';

export interface Connection {
  state: ConnectionState;
  reason: ConnectionReason;
}
