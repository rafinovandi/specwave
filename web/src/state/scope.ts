// The selected change (FR-80, change add-stage-pipeline-ui). One model shared
// by the stage pipeline, the crew canvas, and the message stream: the switcher
// writes it, they read it. It lives in browser memory only, never in the URL
// fragment (which carries the token) and never in storage.
//
// The choice has two parts. `pinned` is what the user picked, or null. The
// selected change is the pinned one while it is still in the projection, and
// otherwise the change with the most recent activity (auto). So selection
// follows activity until the first explicit pick, then sticks; a pinned
// change that disappears returns to auto. Everything here is a pure function
// of the projection and the pin, so live, replay, and export agree.
import { createObservable, type Observable } from './observable';
import { get, has, MAIN_AGENT_ID, newDict } from './store';
import type { Agent, Change, Dict, State, StageStatus } from './types';


/** The eight stages in order (FR-23). */
export const STAGES = ['explore', 'propose', 'specs', 'design', 'tasks', 'apply', 'verify', 'archive'] as const;
export type StageId = (typeof STAGES)[number];

/** The status the projection holds for a stage; a stage it has not reported is queued. */
export function stageStatus(change: Change, id: StageId): StageStatus {
  return get(change.stages, id) ?? 'queued';
}

/**
 * The stage a change is at: the last running stage, else the last blocked or
 * failed one, else the furthest done one, else null (nothing has started).
 */
export function currentStage(change: Change): StageId | null {
  const last = (want: (s: StageStatus) => boolean): StageId | null => {
    for (let i = STAGES.length - 1; i >= 0; i--) {
      if (want(stageStatus(change, STAGES[i]!))) return STAGES[i]!;
    }
    return null;
  };
  return last((s) => s === 'running') ?? last((s) => s === 'blocked' || s === 'failed') ?? last((s) => s === 'done');
}

/** The newer of two ISO times (the fixed `…T03:14:15.100Z` form sorts as text); null counts as none. */
function newer(a: string, b: string | null): string {
  return b !== null && b > a ? b : a;
}

/**
 * The latest time anything happened to each change: an agent of it starting
 * or ending, a message of it, a request of it. "" is a change with none.
 * The orchestrator counts once it has a change: the server writes a change on
 * the agent that set off a stage signal, which in a real run is `main` alone,
 * while its sub-agents and the messages stay Unassigned. Without a change it
 * is no activity at all (its start is only the session's).
 */
export function activityByChange(state: State): Map<string, string> {
  const out = new Map<string, string>();
  const touch = (changeId: string, ...times: (string | null)[]): void => {
    let at = out.get(changeId) ?? '';
    for (const time of times) at = newer(at, time);
    out.set(changeId, at);
  };
  for (const id of Object.keys(state.agents)) {
    const a = state.agents[id]!;
    if (a.id !== MAIN_AGENT_ID || a.change_id !== '') touch(a.change_id, a.started_at, a.ended_at);
  }
  for (const m of state.messages) touch(m.change_id, m.ts);
  for (const id of Object.keys(state.requests)) {
    const r = state.requests[id]!;
    touch(r.change_id, r.requested_at, r.decided_at);
  }
  return out;
}

export interface ChangeEntry {
  /** The change id; "" is the Unassigned entry (FR-33). */
  id: string;
  change: Change | null;
  /** The latest activity time, "" for none. */
  activity: string;
  archived: boolean;
}

/**
 * The switcher's list: known changes by latest activity (newest first, ties
 * to the newest change), archived ones last. When any agent, message, or
 * request has no change, an Unassigned entry closes the list.
 */
export function listChanges(state: State): ChangeEntry[] {
  const activity = activityByChange(state);
  const entries: ChangeEntry[] = [];
  for (const id of Object.keys(state.changes)) {
    const change = state.changes[id]!;
    entries.push({ id, change, activity: activity.get(id) ?? '', archived: change.archived });
  }
  entries.sort((a, b) => {
    if (a.archived !== b.archived) return a.archived ? 1 : -1;
    if (a.activity !== b.activity) return a.activity > b.activity ? -1 : 1;
    const order = (b.change?.order ?? 0) - (a.change?.order ?? 0);
    if (order !== 0) return order;
    return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
  });
  if (hasUnassigned(state, activity)) {
    entries.push({ id: '', change: null, activity: activity.get('') ?? '', archived: false });
  }
  return entries;
}

function hasUnassigned(state: State, activity: Map<string, string>): boolean {
  return activity.has('') && Object.keys(state.changes).length > 0;
}

/** True when `id` can be selected in this projection: a known change, or "" while Unassigned has entries. */
export function isSelectable(state: State, id: string): boolean {
  if (id === '') return hasUnassigned(state, activityByChange(state));
  return has(state.changes, id);
}

/**
 * The change shown when the user has not picked one: the most recently active,
 * else null when the projection has no change (nothing to scope to).
 */
export function mostActiveChange(state: State): string | null {
  const known = listChanges(state).filter((e) => e.id !== '');
  const first = known.find((e) => !e.archived) ?? known[0];
  return first === undefined ? null : first.id;
}

/**
 * The selected change: the pin while it is still selectable, else the most
 * recently active change, else null. null means no change is known and no
 * view scopes itself.
 */
export function resolveSelection(state: State, pinned: string | null): string | null {
  if (pinned !== null && isSelectable(state, pinned)) return pinned;
  return mostActiveChange(state);
}

/** A user's pick, in memory. */
export interface Selection {
  /** The user's explicit pick, or null while the selection follows activity. */
  pinned: Observable<string | null>;
  select(id: string): void;
  /** Back to following activity. */
  follow(): void;
}

export function createSelection(): Selection {
  const pinned = createObservable<string | null>(null);
  return { pinned, select: (id) => pinned.set(id), follow: () => pinned.set(null) };
}


/**
 * The projection narrowed to one change for the crew canvas: the orchestrator,
 * the agents of that change, and the agents with no change, their run groups,
 * and the workflow runs they launched or belong to. The server gives a change
 * to the agent that set off a stage signal (in practice `main`) and to nothing
 * else, so a sub-agent has none; those stay visible under every change as the
 * trailing Unassigned group (FR-33, FR-25) instead of vanishing the moment the
 * pipeline has a change to show. For "" only the unassigned agents remain.
 * Messages, requests, and the other fields are shared as they are.
 */
export function scopeToChange(state: State, changeId: string): State {
  const agents: Dict<Agent> = newDict();
  for (const id of Object.keys(state.agents)) {
    const a = state.agents[id]!;
    if (a.id === MAIN_AGENT_ID || a.change_id === changeId || a.change_id === '') agents[id] = a;
  }
  const groups: State['groups'] = newDict();
  for (const id of Object.keys(state.groups)) {
    const g = state.groups[id]!;
    if (g.change_id !== changeId && g.change_id !== '') continue;
    groups[id] = { ...g, agents: g.agents.filter((m) => has(agents, m)) };
  }
  const workflows: State['workflows'] = newDict();
  for (const id of Object.keys(state.workflows)) {
    const w = state.workflows[id]!;
    const launcher = get(agents, w.agent_id);
    // The orchestrator launches every recorded run, so its run belongs to no change by launcher alone:
    // it is kept by a member in scope, or, with no member yet (just launched, or failed at its script
    // check), under every entry so that it never disappears (FR-36).
    const kept =
      (launcher !== undefined && (launcher.id !== MAIN_AGENT_ID || w.members.length === 0)) ||
      w.members.some((m) => has(agents, m) && m !== MAIN_AGENT_ID);
    if (kept) workflows[id] = { ...w, members: w.members.filter((m) => has(agents, m)) };
  }
  return { ...state, agents, groups, workflows };
}
