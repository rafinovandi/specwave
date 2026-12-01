// workflow-runs › the reducer's workflow rules (add-workflow-runs, FR-36,
// FR-37), the same cases as internal/project/workflows_test.go; the golden
// sessions (parity.test.ts) cover the paths a real log takes.
import { describe, expect, it } from 'vitest';
import { emptyState, fold, hydrate, MAX_WORKFLOWS } from './store';
import type { CrewEvent } from './types';

let n = 0;
function ev(kind: string, agent: string, payload: Record<string, unknown> | unknown[] | null): CrewEvent {
  n++;
  return {
    v: 0,
    id: `01JDK3W8Q2M7X4T9B6N5R0${String(n).padStart(4, '0')}`,
    ts: new Date(Date.UTC(2026, 10, 28, 3, 14, 15, n)).toISOString(),
    harness: 'claude-code',
    session_id: 'sess-1',
    agent: { id: agent },
    kind,
    payload,
  } as CrewEvent;
}
const wf = (p: Record<string, unknown> | unknown[] | null) => ev('workflow.run', 'main', p);
const spawn = (agent: string, p: Record<string, unknown>) => ev('agent.spawn', agent, p);
const stop = (agent: string, p: Record<string, unknown>) => ev('agent.stop', agent, p);

describe('workflow.run status machine', () => {
  it('launched shows running; done and failed set ended_at; unknown keeps it', () => {
    const launch = wf({ run_id: 'wf_1', task_id: 'w1', name: 'review-changes', summary: 'Review', status: 'launched' });
    let s = fold([launch]);
    expect(s.workflows['wf_1']).toEqual({
      run_id: 'wf_1', task_id: 'w1', name: 'review-changes', summary: 'Review', status: 'running', error: '',
      agent_id: 'main', members: [], started_at: launch.ts, ended_at: null,
    });
    const done = wf({ run_id: 'wf_1', status: 'done' });
    s = fold([launch, done]);
    expect(s.workflows['wf_1']!.status).toBe('done');
    expect(s.workflows['wf_1']!.ended_at).toBe(done.ts);
    s = fold([launch, wf({ run_id: 'wf_1', status: 'unknown' })]);
    expect(s.workflows['wf_1']!.ended_at).toBeNull();
    s = fold([launch, done, wf({ run_id: 'wf_1', status: 'running' })]);
    expect(s.workflows['wf_1']!.ended_at).toBeNull();
    expect(s.workflows['wf_1']!.name).toBe('review-changes');
  });

  it('session.end turns a running run unknown and keeps a done one', () => {
    const s = fold([
      wf({ run_id: 'wf_1', status: 'launched' }),
      wf({ run_id: 'wf_2', status: 'launched' }),
      wf({ run_id: 'wf_2', status: 'done' }),
      ev('session.end', 'main', {}),
    ]);
    expect(s.workflows['wf_1']!.status).toBe('unknown');
    expect(s.workflows['wf_2']!.status).toBe('done');
  });

  it('ignores a missing run id, an unknown status, and a payload that is not an object', () => {
    const s = fold([
      wf({ status: 'done' }),
      wf({ run_id: 'wf_1', status: 'completed' }),
      wf([1]),
      wf(null),
      wf({ run_id: 7, status: 'done' }),
    ]);
    expect(Object.keys(s.workflows)).toEqual([]);
  });

  it('caps runs at 256 and counts the refusals; an existing run still updates', () => {
    const evs: CrewEvent[] = [];
    for (let i = 0; i < MAX_WORKFLOWS + 3; i++) evs.push(wf({ run_id: `wf_${i}`, status: 'launched' }));
    evs.push(wf({ run_id: 'wf_0', status: 'done' }));
    const s = fold(evs);
    expect(Object.keys(s.workflows)).toHaveLength(MAX_WORKFLOWS);
    expect(s.dropped.workflows).toBe(3);
    expect(s.workflows['wf_0']!.status).toBe('done');
  });

  it('a run id named after an Object.prototype member is an ordinary key', () => {
    const s = fold([wf({ run_id: '__proto__', status: 'launched' }), spawn('a1', { workflow_run_id: '__proto__', workflow_link: 'inferred' })]);
    expect(Object.hasOwn(s.workflows, '__proto__')).toBe(true);
    expect(s.workflows['__proto__']!.members).toEqual(['a1']);
  });
});

describe('workflow link', () => {
  const launch = () => [wf({ run_id: 'wf_1', status: 'launched' }), wf({ run_id: 'wf_2', status: 'launched' })];

  it('inferred at spawn, upgraded to explicit at stop, one membership', () => {
    const s = fold([...launch(), spawn('a1', { workflow_run_id: 'wf_1', workflow_link: 'inferred' }),
      spawn('a1', { workflow_run_id: 'wf_1', workflow_link: 'inferred' }),
      stop('a1', { workflow_run_id: 'wf_1', workflow_link: 'explicit' })]);
    expect([s.agents['a1']!.workflow_run, s.agents['a1']!.workflow_link]).toEqual(['wf_1', 'explicit']);
    expect(s.workflows['wf_1']!.members).toEqual(['a1']);
  });

  it('an explicit link moves a wrong inference; an inference never replaces an explicit link', () => {
    let s = fold([...launch(), spawn('a1', { workflow_run_id: 'wf_1', workflow_link: 'inferred' }),
      stop('a1', { workflow_run_id: 'wf_2', workflow_link: 'explicit' })]);
    expect(s.workflows['wf_1']!.members).toEqual([]);
    expect(s.workflows['wf_2']!.members).toEqual(['a1']);
    s = fold([...launch(), stop('a1', { workflow_run_id: 'wf_1', workflow_link: 'explicit' }),
      spawn('a1', { workflow_run_id: 'wf_2', workflow_link: 'inferred' })]);
    expect(s.agents['a1']!.workflow_run).toBe('wf_1');
    expect(s.workflows['wf_2']!.members).toEqual([]);
  });

  it('no link to a run not in State, nor with a bad link source', () => {
    const s = fold([spawn('a0', { workflow_run_id: 'wf_1', workflow_link: 'explicit' }), ...launch(),
      spawn('a1', { workflow_run_id: 'wf_9', workflow_link: 'explicit' }),
      spawn('a2', { workflow_run_id: 'wf_1', workflow_link: 'guess' })]);
    for (const a of ['a0', 'a1', 'a2']) expect(s.agents[a]!.workflow_run).toBe('');
    expect(s.workflows['wf_1']!.members).toEqual([]);
  });
});

describe('hydrate', () => {
  it('reads workflows and the agent link fields, and tolerates damage', () => {
    const s = hydrate({
      workflows: { wf_1: { run_id: 'wf_1', status: 'weird', members: ['a1', 7] } },
      agents: { a1: { id: 'a1', workflow_run: 'wf_1', workflow_link: 'maybe' } },
      dropped: { workflows: 2 },
    });
    expect(s.workflows['wf_1']!.status).toBe('unknown');
    expect(s.workflows['wf_1']!.members).toEqual(['a1']);
    expect(s.agents['a1']!.workflow_link).toBe('');
    expect(s.dropped.workflows).toBe(2);
    expect(emptyState().workflows).toEqual({});
  });
});
