import { describe, expect, it } from 'vitest';
import { agent, change, stateOf } from '../test/crew';
import { groupByLane, LANES, laneOf, runningAgents, type LaneId } from './lanes';
import type { Change } from './types';

// change-board › Lanes by phase (FR-74), task 2.2.
const c = (over: Partial<Change>): Change => change('c', over);

describe('laneOf', () => {
  const table: [string, Partial<Change>, LaneId][] = [
    ['no tasks', { total_tasks: 0, status: 'no-tasks' }, 'no-tasks'],
    ['no tasks, no status word yet', { total_tasks: 0 }, 'no-tasks'],
    ['3 of 8 done', { completed_tasks: 3, total_tasks: 8, status: 'in-progress' }, 'in-progress'],
    ['0 of 5 done', { completed_tasks: 0, total_tasks: 5 }, 'in-progress'],
    ['8 of 8 done', { completed_tasks: 8, total_tasks: 8, status: 'complete' }, 'complete'],
    ['1 of 1 done', { completed_tasks: 1, total_tasks: 1 }, 'complete'],
    ['archived', { archived: true, completed_tasks: 2, total_tasks: 8 }, 'archived'],
    ['archived wins over all tasks complete', { archived: true, completed_tasks: 8, total_tasks: 8, status: 'complete' }, 'archived'],
    ['archived wins over no tasks', { archived: true, total_tasks: 0 }, 'archived'],
    // The counts decide; the CLI word is only a tie-break when the counts never arrived (read as 0 of 0).
    ['counts missing, the CLI says in-progress', { status: 'in-progress' }, 'in-progress'],
    ['counts missing, the CLI says complete', { status: 'complete' }, 'complete'],
    ['counts missing, the CLI says no-tasks', { status: 'no-tasks' }, 'no-tasks'],
    ['counts present, a contradicting word is ignored', { completed_tasks: 2, total_tasks: 4, status: 'complete' }, 'in-progress'],
    ['counts present and complete, a contradicting word is ignored', { completed_tasks: 4, total_tasks: 4, status: 'in-progress' }, 'complete'],
    ['an unknown word from a future OpenSpec with no tasks stays in No tasks', { status: 'awaiting-review' }, 'no-tasks'],
    ['an unknown word with tasks follows the counts', { completed_tasks: 1, total_tasks: 3, status: 'awaiting-review' }, 'in-progress'],
    ['an unknown word, every task done', { completed_tasks: 3, total_tasks: 3, status: 'awaiting-review' }, 'complete'],
    ['more done than total is not complete', { completed_tasks: 9, total_tasks: 8 }, 'in-progress'],
  ];
  for (const [name, over, want] of table) {
    it(`${name} is in ${want}`, () => expect(laneOf(c(over))).toBe(want));
  }
});

describe('groupByLane', () => {
  it('puts each change of a mixed projection in exactly one lane', () => {
    const s = stateOf({
      changes: [
        change('none', { order: 0, status: 'no-tasks' }),
        change('part', { order: 1, completed_tasks: 3, total_tasks: 8, status: 'in-progress' }),
        change('full', { order: 2, completed_tasks: 8, total_tasks: 8, status: 'complete' }),
        change('gone', { order: 3, archived: true, completed_tasks: 8, total_tasks: 8 }),
      ],
    });
    const lanes = groupByLane(s);
    expect(LANES.map((l) => lanes[l].map((e) => e.id))).toEqual([['none'], ['part'], ['full'], ['gone']]);
  });

  it('leaves the Unassigned entry out and keeps the switcher order inside a lane', () => {
    const s = stateOf({
      changes: [change('older', { order: 0, total_tasks: 2 }), change('newer', { order: 1, total_tasks: 2 })],
      agents: [agent('x1', { change_id: '' })],
    });
    const lanes = groupByLane(s);
    expect(lanes['in-progress'].map((e) => e.id)).toEqual(['newer', 'older']);
    expect(LANES.flatMap((l) => lanes[l]).some((e) => e.id === '')).toBe(false);
  });

  it('an empty projection has four empty lanes', () => {
    const lanes = groupByLane(stateOf());
    expect(LANES.map((l) => lanes[l].length)).toEqual([0, 0, 0, 0]);
  });
});

describe('runningAgents', () => {
  it('counts the running agents tied to the change, and no others', () => {
    const s = stateOf({
      changes: [change('add-auth'), change('add-billing')],
      agents: [
        agent('main', { change_id: 'add-auth' }),
        agent('a1', { change_id: 'add-auth' }),
        agent('a2', { change_id: 'add-auth', status: 'done' }),
        agent('a3', { change_id: 'add-auth', status: 'blocked' }),
        agent('b1', { change_id: 'add-billing' }),
        agent('u1', { change_id: '' }),
      ],
    });
    expect(runningAgents(s, 'add-auth')).toBe(2);
    expect(runningAgents(s, 'add-billing')).toBe(1);
    expect(runningAgents(s, 'nope')).toBe(0);
  });

  it('is safe for ids that are Object.prototype names', () => {
    expect(runningAgents(stateOf({ agents: [agent('a', { change_id: 'x' })] }), '__proto__')).toBe(0);
  });
});
