// The change board's lanes (FR-74, change add-change-board). Pure functions of
// the projection: which lane a change is in, the changes of each lane in the
// switcher's order, and the running agents of a change. Nothing here is stored;
// live, replay, and export derive the same lanes from the same state.
import { listChanges, type ChangeEntry } from './selection';
import type { Change, State } from './types';

/** The four lanes in board order. The ids are not shown; every label comes from the catalogue. */
export const LANES = ['no-tasks', 'in-progress', 'complete', 'archived'] as const;
export type LaneId = (typeof LANES)[number];

/**
 * The lane a change is in. Archived wins over everything. Otherwise the CLI's
 * task counts decide: no tasks, all done, or some left. The CLI's `status`
 * word is only a tie-break for a change whose counts read zero while the word
 * says tasks exist (`in-progress`, `complete`), which means the counts never
 * arrived; any other word, including one from a future OpenSpec, leaves a
 * zero-task change in "No tasks", so an unknown word never hides a change or
 * moves it somewhere the counts do not put it.
 */
export function laneOf(change: Change): LaneId {
  if (change.archived) return 'archived';
  const total = change.total_tasks;
  if (total > 0) return change.completed_tasks === total ? 'complete' : 'in-progress';
  if (change.status === 'complete') return 'complete';
  if (change.status === 'in-progress') return 'in-progress';
  return 'no-tasks';
}

export type Lanes = Record<LaneId, ChangeEntry[]>;

/**
 * The known changes of the projection split by lane, each lane in the
 * switcher's order (latest activity first). The Unassigned entry is not a
 * change and is left out.
 */
export function groupByLane(state: State): Lanes {
  const out: Lanes = { 'no-tasks': [], 'in-progress': [], complete: [], archived: [] };
  for (const entry of listChanges(state)) {
    if (entry.change !== null) out[laneOf(entry.change)].push(entry);
  }
  return out;
}

/**
 * Agents of a change that are running now (FR-34 `running`; a blocked agent is
 * waiting on the user and is not counted). The server gives a change to the
 * agent that set off a stage signal, in practice the orchestrator, and sub-
 * agents carry none (FR-33), so this counts the agents the projection ties to
 * the change and never guesses at the others.
 */
export function runningAgents(state: State, changeId: string): number {
  let n = 0;
  for (const id of Object.keys(state.agents)) {
    const a = state.agents[id]!;
    if (a.change_id === changeId && a.status === 'running') n++;
  }
  return n;
}
