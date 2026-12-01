import { describe, expect, it } from 'vitest';
import { agent, change, group, sixWay, stateOf } from '../test/crew';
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
    expect(m.order).toEqual(['main', 'r1']);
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
