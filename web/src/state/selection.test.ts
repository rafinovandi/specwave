import { describe, expect, it } from 'vitest';
import { agent, change, group, message, stateOf, workflow } from '../test/crew';
import { changeAt } from '../test/stages';
import {
  activityByChange,
  createSelection,
  currentStage,
  isSelectable,
  listChanges,
  mostActiveChange,
  resolveSelection,
  scopeToChange,
  stageStatus,
} from './selection';
import type { Message } from './types';

const msg = (id: string, changeId: string, ts: string): Message => ({ ...message(id, 'main', 'a', 'x'), change_id: changeId, ts });
const T = (s: number): string => `2026-11-30T10:00:${String(s).padStart(2, '0')}.000Z`;

// stage-pipeline-view › Default selection, task 2.1.
describe('selection', () => {
  it('Default selection: the change with the most recent activity', () => {
    const s = stateOf({
      changes: [change('old', { order: 0 }), change('new', { order: 1 }), change('mid', { order: 2 })],
      messages: [msg('1', 'new', T(5)), msg('2', 'old', T(9)), msg('3', 'new', T(7))],
    });
    expect(mostActiveChange(s)).toBe('old');
    expect(resolveSelection(s, null)).toBe('old');
  });

  it('counts an agent starting or ending as activity', () => {
    const s = stateOf({
      changes: [change('a'), change('b', { order: 1 })],
      agents: [agent('x', { change_id: 'a', started_at: T(1), ended_at: T(30) }), agent('y', { change_id: 'b', started_at: T(20) })],
    });
    expect(activityByChange(s).get('a')).toBe(T(30));
    expect(mostActiveChange(s)).toBe('a');
  });

  it('with no activity, the newest change wins, and an archived change only when nothing else is left', () => {
    const s = stateOf({ changes: [change('a', { order: 0 }), change('b', { order: 1 }), change('c', { order: 2, archived: true })] });
    expect(mostActiveChange(s)).toBe('b');
    const only = stateOf({ changes: [change('z', { archived: true })] });
    expect(mostActiveChange(only)).toBe('z');
  });

  it('is null when no change is known, so nothing scopes itself', () => {
    expect(mostActiveChange(stateOf())).toBeNull();
    expect(resolveSelection(stateOf({ messages: [msg('1', '', T(1))] }), null)).toBeNull();
  });

  it('Explicit pick: sticks while activity moves to another change', () => {
    const before = stateOf({ changes: [change('a'), change('b', { order: 1 })], messages: [msg('1', 'b', T(1))] });
    const sel = createSelection();
    expect(resolveSelection(before, sel.pinned.get())).toBe('b');
    sel.select('a');
    const after = stateOf({ changes: [change('a'), change('b', { order: 1 })], messages: [msg('1', 'b', T(1)), msg('2', 'b', T(9))] });
    expect(resolveSelection(after, sel.pinned.get())).toBe('a');
    sel.follow();
    expect(resolveSelection(after, sel.pinned.get())).toBe('b');
  });

  it('New change arrival: auto follows the newest, a pin does not move', () => {
    const one = stateOf({ changes: [change('a')] });
    const two = stateOf({ changes: [change('a'), change('b', { order: 1 })] });
    expect(resolveSelection(one, null)).toBe('a');
    expect(resolveSelection(two, null)).toBe('b');
    expect(resolveSelection(two, 'a')).toBe('a');
  });

  it('Selected change disappears: falls back to the most recent', () => {
    const s = stateOf({ changes: [change('b', { order: 1 })] });
    expect(isSelectable(s, 'gone')).toBe(false);
    expect(resolveSelection(s, 'gone')).toBe('b');
  });

  it('treats prototype-ish ids as ordinary ids', () => {
    const s = stateOf({ changes: [] });
    s.changes['__proto__'] = change('__proto__');
    expect(isSelectable(s, '__proto__')).toBe(true);
    expect(isSelectable(stateOf({ changes: [change('a')] }), '__proto__')).toBe(false);
    expect(isSelectable(stateOf({ changes: [change('a')] }), 'constructor')).toBe(false);
  });
});

describe('listChanges', () => {
  it('lists by activity, archived last, and adds Unassigned only when something is unassigned', () => {
    const s = stateOf({
      changes: [change('a', { order: 0 }), change('b', { order: 1, archived: true }), change('c', { order: 2 })],
      messages: [msg('1', 'a', T(9)), msg('2', 'c', T(3)), msg('3', 'b', T(20))],
    });
    expect(listChanges(s).map((e) => e.id)).toEqual(['a', 'c', 'b']);
    s.messages.push(msg('4', '', T(1)));
    expect(listChanges(s).map((e) => e.id)).toEqual(['a', 'c', 'b', '']);
    expect(isSelectable(s, '')).toBe(true);
  });

  it('has no Unassigned entry when no change is known', () => {
    expect(listChanges(stateOf({ messages: [msg('1', '', T(1))] }))).toEqual([]);
  });
});

describe('currentStage', () => {
  it('is the running stage, else the blocked or failed one, else the furthest done', () => {
    expect(currentStage(changeAt('c', 'apply', 'running'))).toBe('apply');
    expect(currentStage(changeAt('c', 'tasks', 'blocked'))).toBe('tasks');
    expect(currentStage(changeAt('c', 'verify', 'failed'))).toBe('verify');
    expect(currentStage(changeAt('c', 'apply', 'queued'))).toBe('tasks');
    expect(currentStage(change('c'))).toBeNull();
    const c = changeAt('c', 'archive', 'done');
    expect(currentStage(c)).toBe('archive');
    expect(stageStatus(c, 'apply')).toBe('done');
    expect(stageStatus(change('c'), 'apply')).toBe('queued');
  });
});

// The server writes a change only on stage events, change.sync, and correlator messages, and gives it to the agent
// that set the signal off: in a real apply run that is `main` alone. Reverting the orchestrator clause of
// `activityByChange` makes the newest change by order win here instead (QA stage 5, round 2).
describe('server-shaped projection', () => {
  const server = (): ReturnType<typeof stateOf> =>
    stateOf({
      changes: [change('add-html-export', { order: 0 }), change('add-stage-pipeline-ui', { order: 1 }), change('add-change-board', { order: 2 })],
      agents: [
        agent('main', { change_id: 'add-html-export', started_at: T(1) }),
        agent('s1', { parent_id: 'main', type: 'worker', started_at: T(5), ended_at: T(9) }),
      ],
      messages: [msg('1', '', T(6)), msg('2', '', T(8))],
    });

  it("Default selection: the orchestrator's change counts as activity, though it is not the newest by order", () => {
    const s = server();
    expect(activityByChange(s).get('add-html-export')).toBe(T(1));
    expect(mostActiveChange(s)).toBe('add-html-export');
    expect(resolveSelection(s, null)).toBe('add-html-export');
    expect(listChanges(s).map((e) => e.id)).toEqual(['add-html-export', 'add-change-board', 'add-stage-pipeline-ui', '']);
  });

  it('an orchestrator with no change is no activity, so Unassigned does not appear from it alone', () => {
    const s = stateOf({ changes: [change('a'), change('b', { order: 1 })], agents: [agent('main')] });
    expect(activityByChange(s).has('')).toBe(false);
    expect(listChanges(s).map((e) => e.id)).toEqual(['b', 'a']);
  });
});

describe('scopeToChange', () => {
  it("keeps the orchestrator, the change's agents, the unassigned agents, and their groups and workflow runs", () => {
    const s = stateOf({
      agents: [
        agent('main'),
        agent('a1', { change_id: 'a', group: 'a1' }),
        agent('b1', { change_id: 'b', group: 'b1' }),
        agent('u1'),
        agent('w1', { change_id: 'a', workflow_run: 'run-a' }),
        agent('w2', { change_id: 'b', workflow_run: 'run-b' }),
        agent('u2', { group: 'u2' }),
      ],
      groups: [group('a1', ['a1'], { change_id: 'a' }), group('b1', ['b1'], { change_id: 'b' }), group('u2', ['u2'], { change_id: '' })],
      workflows: [workflow('run-a', ['w1']), workflow('run-b', ['w2'])],
    });
    const scoped = scopeToChange(s, 'a');
    expect(Object.keys(scoped.agents)).toEqual(['main', 'a1', 'u1', 'w1', 'u2']);
    expect(Object.keys(scoped.groups)).toEqual(['a1', 'u2']);
    expect(Object.keys(scoped.workflows)).toEqual(['run-a']);
    expect(Object.keys(scopeToChange(s, '').agents)).toEqual(['main', 'u1', 'u2']);
    expect(Object.keys(s.agents)).toHaveLength(7);
    expect(Object.getPrototypeOf(scoped.agents)).toBeNull();
  });

  // FR-36: a run launched by the orchestrator with no member (just launched, or failed at its script check)
  // must stay visible once a change is known.
  it('keeps a member-less run launched by the orchestrator under every entry, and drops a run whose members are elsewhere', () => {
    const s = stateOf({
      changes: [change('a'), change('b')],
      agents: [agent('main'), agent('a1', { change_id: 'a' }), agent('b1', { change_id: 'b' })],
      workflows: [
        workflow('bare', [], { status: 'failed' }),
        workflow('run-a', ['a1']),
        workflow('run-b', ['b1']),
      ],
    });
    expect(Object.keys(scopeToChange(s, 'a').workflows)).toEqual(['bare', 'run-a']);
    expect(Object.keys(scopeToChange(s, 'b').workflows)).toEqual(['bare', 'run-b']);
    expect(Object.keys(scopeToChange(s, '').workflows)).toEqual(['bare']);
  });

  // FR-25, FR-33: the server tags only the orchestrator, so the sub-agents are Unassigned and must show
  // under the selected change, not only once the user picks Unassigned. Reverting the `''` clause hides them.
  it('shows server-shaped crew (only main tagged) under the selected change, with its run group and workflow run', () => {
    const s = stateOf({
      changes: [change('add-stage-pipeline-ui', { order: 0 }), change('add-html-export', { order: 1 })],
      agents: [
        agent('main', { change_id: 'add-html-export' }),
        agent('s1', { parent_id: 'main', type: 'worker', group: 's1' }),
        agent('s2', { parent_id: 'main', type: 'reviewer', group: 's2', workflow_run: 'run-u' }),
      ],
      groups: [group('s1', ['s1'], { change_id: '' }), group('s2', ['s2'], { change_id: '' })],
      workflows: [workflow('run-u', ['s2'])],
    });
    for (const pick of ['add-html-export', 'add-stage-pipeline-ui', '']) {
      const scoped = scopeToChange(s, pick);
      expect(Object.keys(scoped.agents)).toEqual(['main', 's1', 's2']);
      expect(Object.keys(scoped.groups)).toEqual(['s1', 's2']);
      expect(Object.keys(scoped.workflows)).toEqual(['run-u']);
    }
  });
});
