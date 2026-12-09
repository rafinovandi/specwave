// Test fixtures for the crew canvas: projection states built by hand, so a
// test names exactly the agents, links, groups, and messages it needs.
import { emptyState, newDict } from '../state/store';
import type { Agent, Change, Group, Message, State, WorkflowRun } from '../state/types';

export function agent(id: string, over: Partial<Agent> = {}): Agent {
  return {
    id,
    type: id === 'main' ? '' : id,
    model: '',
    parent_id: id === 'main' ? '' : 'main',
    parent_source: 'explicit',
    change_id: '',
    status: 'running',
    activity: '',
    activity_call_id: '',
    peak_context: 0,
    context_window: 0,
    worktree: '',
    branch: '',
    worktree_source: '',
    worktree_removed: false,
    paused: false,
    notes: [],
    files: [],
    runs: 1,
    group: '',
    workflow_run: '',
    workflow_link: '',
    started_at: '2026-11-30T10:00:00.000Z',
    ended_at: null,
    ...over,
  };
}

export function change(id: string, over: Partial<Change> = {}): Change {
  return { id, title: '', order: 0, stages: newDict(), completed_tasks: 0, total_tasks: 0, archived: false, status: '', ...over };
}

export function message(id: string, from: string, to: string, text: string, kind = 'msg.brief'): Message {
  return { id, kind, from, to, via: '', change_id: '', text, truncated: false, ts: '2026-11-30T10:00:05.000Z' };
}

export function workflow(runId: string, members: string[], over: Partial<WorkflowRun> = {}): WorkflowRun {
  return {
    run_id: runId, task_id: '', name: runId, summary: '', status: 'running', error: '', agent_id: 'main',
    members, started_at: '2026-11-30T10:00:00.000Z', ended_at: null, ...over,
  };
}

export function group(id: string, members: string[], over: Partial<Group> = {}): Group {
  return { id, parent_id: 'main', type: id, change_id: '', agents: members, runs: members.length, latest: members[members.length - 1] ?? id, ...over };
}

/** A State holding the given agents (in order), changes, groups, and messages. */
export function stateOf(
  parts: { agents?: Agent[]; changes?: Change[]; groups?: Group[]; messages?: Message[]; workflows?: WorkflowRun[] } = {},
): State {
  const s = emptyState();
  for (const a of parts.agents ?? []) s.agents[a.id] = a;
  for (const c of parts.changes ?? []) s.changes[c.id] = c;
  for (const g of parts.groups ?? []) s.groups[g.id] = g;
  for (const w of parts.workflows ?? []) s.workflows[w.run_id] = w;
  s.messages = parts.messages ?? [];
  return s;
}

/** An orchestrator and six running sub-agents for change add-auth (spec: Six-way fan-out). */
export function sixWay(): State {
  const names = ['planner', 'coder', 'tester', 'reviewer', 'docs', 'release'];
  return stateOf({
    changes: [change('add-auth', { title: 'Add auth', completed_tasks: 2, total_tasks: 5 })],
    agents: [
      agent('main', { change_id: 'add-auth', activity: 'Reading the plan' }),
      ...names.map((n, i) =>
        agent(`a${i + 1}`, { type: n, change_id: 'add-auth', activity: `Working on ${n}`, started_at: `2026-11-30T10:00:0${i + 1}.000Z` }),
      ),
    ],
  });
}
