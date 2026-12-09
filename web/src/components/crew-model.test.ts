import { describe, expect, it } from 'vitest';
import { agent, change, group, sixWay, stateOf, workflow } from '../test/crew';
import { accentOf, buildCrew, displayStatus } from './crew-model';

// crew-canvas › One card per agent, Parent links, Grouped runs, Unassigned agents (FR-30 to FR-33).
describe('buildCrew', () => {
  it('Six-way fan-out: seven cards, the orchestrator at the root and six children beneath it', () => {
    const m = buildCrew(sixWay());
    expect(m.order).toHaveLength(7);
    expect(m.root).toBe('main');
    const root = m.cards.get('main')!;
    expect(root.depth).toBe(0);
    expect(root.children).toEqual(['a1', 'a2', 'a3', 'a4', 'a5', 'a6']);
    for (const k of root.children) {
      const c = m.cards.get(k)!;
      expect(c.parent).toBe('main');
      expect(c.depth).toBe(1);
      expect(c.setsize).toBe(6);
    }
    expect(m.cards.get('a4')!.posinset).toBe(4);
    expect(m.sections.map((s) => s.change)).toEqual(['add-auth']);
    expect(m.sections[0]!.rows).toEqual([{ depth: 1, keys: ['a1', 'a2', 'a3', 'a4', 'a5', 'a6'] }]);
    expect(m.edges).toHaveLength(6);
  });

  it('puts a nested agent on the row below its parent', () => {
    const m = buildCrew(
      stateOf({
        agents: [
          agent('main'),
          agent('lead', { change_id: 'c' }),
          agent('helper', { parent_id: 'lead', change_id: 'c', started_at: '2026-11-30T10:00:05.000Z' }),
        ],
      }),
    );
    expect(m.cards.get('helper')!.depth).toBe(2);
    expect(m.sections[0]!.rows.map((r) => r.depth)).toEqual([1, 2]);
    expect(m.cards.get('helper')!.link).toBe('explicit');
  });

  it('Inferred parent: the wire is inferred, solid only when explicit', () => {
    const m = buildCrew(
      stateOf({ agents: [agent('main'), agent('a', { parent_source: 'inferred' }), agent('b', { parent_source: 'explicit' })] }),
    );
    expect(m.cards.get('a')!.link).toBe('inferred');
    expect(m.cards.get('b')!.link).toBe('explicit');
  });

  it('Unknown parent: the card hangs under the orchestrator with an unknown link', () => {
    const m = buildCrew(
      stateOf({
        agents: [
          agent('main'),
          agent('orphan', { parent_id: '', parent_source: 'unknown' }),
          agent('lost', { parent_id: 'nobody', parent_source: 'explicit' }),
        ],
      }),
    );
    for (const k of ['orphan', 'lost']) {
      expect(m.cards.get(k)!.parent).toBe('main');
      expect(m.cards.get(k)!.link).toBe('unknown');
    }
  });

  it('without an orchestrator a parentless card is a root with no wire', () => {
    const m = buildCrew(stateOf({ agents: [agent('lonely', { parent_id: '' })] }));
    expect(m.root).toBeNull();
    expect(m.cards.get('lonely')!.parent).toBeNull();
    expect(m.edges).toEqual([]);
    expect(m.cards.get('lonely')!.depth).toBe(0);
  });

  it('Role ran three times: one card per run group, with the group run count and the latest member shown', () => {
    const m = buildCrew(
      stateOf({
        agents: [
          agent('main'),
          agent('r1', { type: 'reviewer', group: 'r1', status: 'done', activity: 'old' }),
          agent('r2', { type: 'reviewer', group: 'r1', status: 'done' }),
          agent('r3', { type: 'reviewer', group: 'r1', status: 'running', activity: 'newest' }),
        ],
        groups: [group('r1', ['r1', 'r2', 'r3'], { type: 'reviewer', latest: 'r3', runs: 3 })],
      }),
    );
    expect(m.order).toEqual(['main', 'r1', 'run:r1', 'run:r2', 'run:r3']);
    const c = m.cards.get('r1')!;
    expect(c.agent.id).toBe('r3');
    expect(c.runs).toBe(3);
    expect(c.members.map((a) => a.id)).toEqual(['r1', 'r2', 'r3']);
  });

  it('a child of a grouped agent hangs under the group card', () => {
    const m = buildCrew(
      stateOf({
        agents: [
          agent('main'),
          agent('w1', { type: 'worker', group: 'w1' }),
          agent('w2', { type: 'worker', group: 'w1' }),
          agent('kid', { parent_id: 'w2' }),
        ],
        groups: [group('w1', ['w1', 'w2'], { type: 'worker' })],
      }),
    );
    expect(m.cards.get('kid')!.parent).toBe('w1');
    expect(m.cards.get('kid')!.depth).toBe(2);
  });

  it('Agent without change: sections follow board order, then unlisted ids, then Unassigned last', () => {
    const m = buildCrew(
      stateOf({
        changes: [change('b', { order: 1, title: 'B title' }), change('a', { order: 0 })],
        agents: [
          agent('main'),
          agent('x', { change_id: '' }),
          agent('y', { change_id: 'b' }),
          agent('z', { change_id: 'a' }),
          agent('w', { change_id: 'ghost' }),
        ],
      }),
    );
    expect(m.sections.map((s) => s.change)).toEqual(['a', 'b', 'ghost', '']);
    expect(m.sections.map((s) => s.name)).toEqual(['a', 'B title', 'ghost', '']);
  });

  it('cuts a link cycle in a hand-built state instead of looping', () => {
    const m = buildCrew(stateOf({ agents: [agent('main'), agent('p', { parent_id: 'q' }), agent('q', { parent_id: 'p' })] }));
    expect(m.order).toHaveLength(3);
    expect(m.cards.get('p')!.depth).toBeGreaterThanOrEqual(1);
    expect(m.cards.get('q')!.depth).toBeGreaterThanOrEqual(1);
  });

  it('treats prototype names as ordinary ids', () => {
    const m = buildCrew(stateOf({ agents: [agent('main'), agent('__proto__', { parent_id: 'constructor' }), agent('constructor')] }));
    expect(m.cards.get('__proto__')!.parent).toBe('constructor');
  });

  it('the layout signature ignores text but follows structure', () => {
    const base = sixWay();
    const sig = buildCrew(base).signature;
    const text = sixWay();
    text.agents['a1']!.activity = 'something else';
    text.agents['a1']!.status = 'blocked';
    expect(buildCrew(text).signature).toBe(sig);
    const more = sixWay();
    more.agents['a7'] = agent('a7', { type: 'extra', change_id: 'add-auth' });
    expect(buildCrew(more).signature).not.toBe(sig);
    const moved = sixWay();
    moved.agents['a1']!.parent_source = 'inferred';
    expect(buildCrew(moved).signature).not.toBe(sig);
  });
});

describe('displayStatus and accentOf', () => {
  it('a paused agent that would read queued or running reads paused; blocked and done stay', () => {
    expect(displayStatus(agent('a', { paused: true, status: 'running' }))).toBe('paused');
    expect(displayStatus(agent('a', { paused: true, status: 'queued' }))).toBe('paused');
    expect(displayStatus(agent('a', { paused: true, status: 'blocked' }))).toBe('blocked');
    expect(displayStatus(agent('a', { paused: true, status: 'done' }))).toBe('done');
    expect(displayStatus(agent('a', { status: 'failed' }))).toBe('failed');
  });

  it('the accent is a stable function of the type; the orchestrator is slate', () => {
    expect(accentOf('reviewer', false)).toBe(accentOf('reviewer', false));
    expect(accentOf('anything', true)).toBe('slate');
    expect(accentOf('', false)).toBe('slate');
    expect(new Set(['a', 'b', 'c', 'd', 'e', 'f', 'g', 'h'].map((t) => accentOf(t, false))).size).toBeGreaterThan(2);
  });
});

// crew-card-liveliness › Grouped runs show a run count (FR-32, ADR-077): run sub-cards in the model.
describe('buildCrew run sub-cards', () => {
  const runs = (n: number, over: (i: number) => Parameters<typeof agent>[1] = () => ({})) => {
    const ids = Array.from({ length: n }, (_, i) => `r${i + 1}`);
    return stateOf({
      agents: [
        agent('main'),
        ...ids.map((id, i) =>
          agent(id, { type: 'backend-engineer', group: 'r1', started_at: `2026-11-30T10:00:${String(i + 1).padStart(2, '0')}.000Z`, ...over(i) }),
        ),
      ],
      groups: [group('r1', ids, { type: 'backend-engineer', latest: ids[n - 1]!, runs: n })],
    });
  };

  it('One run has no sub-card and no "Run i of n" place', () => {
    const m = buildCrew(runs(1));
    expect(m.order).toEqual(['main', 'r1']);
    const c = m.cards.get('r1')!;
    expect(c.runKeys).toEqual([]);
    expect(c.latestRun).toBe(0);
    expect(c.earlierRuns).toBe(0);
  });

  it('Three runs: a sub-card per run in join order, one level below the head, between the head and its children', () => {
    const state = runs(3);
    state.agents.kid = agent('kid', { parent_id: 'r3' });
    const m = buildCrew(state);
    expect(m.order).toEqual(['main', 'r1', 'run:r1', 'run:r2', 'run:r3', 'kid']);
    const head = m.cards.get('r1')!;
    expect(head.runKeys).toEqual(['run:r1', 'run:r2', 'run:r3']);
    expect(head.children).toEqual(['run:r1', 'run:r2', 'run:r3', 'kid']);
    expect(head.latestRun).toBe(3);
    expect(head.agent.id).toBe('r3');
    const run2 = m.cards.get('run:r2')!;
    expect(run2).toMatchObject({ runOf: 'r1', runIndex: 2, parent: 'r1', depth: head.depth + 1, posinset: 2, setsize: 4, members: [state.agents.r2], workflow: null });
    expect(m.cards.get('kid')).toMatchObject({ parent: 'r1', depth: 2, posinset: 4, setsize: 4 });
  });

  it('a run takes no part in rows or wires', () => {
    const m = buildCrew(runs(3));
    expect(m.sections.flatMap((s) => s.rows.flatMap((r) => r.keys))).toEqual(['r1']);
    expect(m.edges).toEqual([{ from: 'main', to: 'r1', link: 'explicit' }]);
  });

  it('More than six runs: only the newest six get sub-cards and the rest are one count', () => {
    const m = buildCrew(runs(8));
    const head = m.cards.get('r1')!;
    expect(head.runKeys).toEqual(['run:r3', 'run:r4', 'run:r5', 'run:r6', 'run:r7', 'run:r8']);
    expect(head.earlierRuns).toBe(2);
    expect(head.latestRun).toBe(8);
    expect(head.members).toHaveLength(8);
    expect(m.cards.get('run:r3')!.runIndex).toBe(3);
    expect(m.cards.get('run:r8')!.setsize).toBe(6);
    expect(m.cards.has('run:r1')).toBe(false);
  });

  it('exactly six runs have no earlier line', () => {
    expect(buildCrew(runs(6)).cards.get('r1')!.earlierRuns).toBe(0);
  });

  it('a member that belongs to a workflow run is drawn under it and has no sub-card here', () => {
    const state = runs(3, (i) => (i === 1 ? { workflow_run: 'wf1', workflow_link: 'explicit' } : {}));
    state.workflows.wf1 = workflow('wf1', ['r2']);
    const m = buildCrew(state);
    expect(m.cards.get('r1')!.runKeys).toEqual(['run:r1', 'run:r3']);
    expect(m.cards.get('r1')!.latestRun).toBe(2);
    expect(m.cards.has('run:r2')).toBe(false);
    expect(m.cards.get('r2')!.parent).toBe('wf:wf1');
    expect(m.cards.get('wf:wf1')!.members.map((a) => a.id)).toEqual(['r2']);
  });

  it('when the latest member of the group is a workflow run member, the head shows the latest of its own runs', () => {
    const state = runs(3, (i) => (i === 2 ? { workflow_run: 'wf1', workflow_link: 'explicit' } : {}));
    state.workflows.wf1 = workflow('wf1', ['r3']);
    expect(state.groups.r1!.latest).toBe('r3');
    const head = buildCrew(state).cards.get('r1')!;
    expect(head.agent.id).toBe('r2');
    expect(head.members.map((a) => a.id)).toEqual(['r1', 'r2']);
    expect(head.latestRun).toBe(2);
  });

  it('a group left with one member outside workflow runs has no sub-card', () => {
    const state = runs(2, (i) => (i === 1 ? { workflow_run: 'wf1', workflow_link: 'explicit' } : {}));
    state.workflows.wf1 = workflow('wf1', ['r2']);
    expect(buildCrew(state).cards.get('r1')!.runKeys).toEqual([]);
  });

  it('a collapsed workflow run hides a head under it together with its runs', () => {
    const state = runs(3, () => ({ parent_id: 'm1' }));
    state.agents.m1 = agent('m1', { type: 'member', workflow_run: 'wf1', workflow_link: 'explicit' });
    state.workflows.wf1 = workflow('wf1', ['m1']);
    expect(buildCrew(state).cards.has('run:r1')).toBe(true);
    const m = buildCrew(state, new Set(['wf:wf1']));
    expect([...m.cards.keys()].filter((k) => k.startsWith('run:'))).toEqual([]);
    expect(m.order).not.toContain('r1');
  });

  it('the layout signature changes with the run count, so wires are measured again', () => {
    expect(buildCrew(runs(3)).signature).not.toBe(buildCrew(runs(4)).signature);
    expect(buildCrew(runs(7)).signature).not.toBe(buildCrew(runs(8)).signature);
  });

  it('the orchestrator and a workflow run card never have runs', () => {
    const m = buildCrew(runs(3));
    expect(m.cards.get('main')!.runKeys).toEqual([]);
  });
});
