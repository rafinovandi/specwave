import { describe, expect, it, vi } from 'vitest';
import { apply, applyAll, createStore, emptyState, fold, get, has, hydrate } from './store';
import { compareCodePoints, stamp, truncate, wellFormed } from './text';
import type { CrewEvent, State } from './types';

// dashboard-live-state › Reducer parity with the server projector (task 2.2; NFR-07, ARCHITECTURE §12):
// one group per rule. The golden sessions (parity.test.ts) cover the whole
// table; these tests name each rule so a failure points at it.

let seq = 0;
const ids = (n: number): string => `01JDK3W8Q2M7X4T9B6N5H${n.toString(32).toUpperCase().padStart(5, '0')}`;

function ev(kind: string, agent: string, payload?: unknown, extra: Partial<CrewEvent> = {}): CrewEvent {
  seq += 1;
  return {
    v: 0,
    id: ids(seq),
    ts: `2026-11-30T10:00:${String(Math.floor(seq / 1000) % 60).padStart(2, '0')}.${String(seq % 1000).padStart(3, '0')}Z`,
    harness: 'claude-code',
    session_id: 's1',
    agent: { id: agent },
    kind,
    ...(payload === undefined ? {} : { payload }),
    ...extra,
  };
}

const wire = (s: State): State => JSON.parse(JSON.stringify(s)) as State;
const agent = (s: State, id: string) => {
  const a = get(s.agents, id);
  if (!a) throw new Error(`no agent ${id}`);
  return a;
};

describe('unknown kinds (NFR-07)', () => {
  it('only move the cursor, whatever else the event names', () => {
    const base = fold([ev('session.start', 'main', { cwd: '/w' })]);
    const e = ev('future.kind', 'ghost', { text: 'x' }, { change_id: 'nope', harness_version: '9' });
    const next = apply(base, e);
    expect(next.cursor).toBe(e.id);
    expect({ ...wire(next), cursor: '' }).toEqual({ ...wire(base), cursor: '' });
  });

  it('treat a note like an unknown kind', () => {
    const base = fold([ev('session.start', 'main')]);
    const next = apply(base, ev('note', 'other', { type: 'user_prompt' }, { change_id: 'c' }));
    expect(Object.keys(next.agents)).toEqual(['main']);
    expect(Object.keys(next.changes)).toEqual([]);
  });

  it('kinds the projector has no rule for yet only run the common step', () => {
    const s = fold([ev('steer.queued', 'main', { text: 'x' }, { change_id: 'add-auth', harness_version: '2.1' })]);
    expect(s.session.harness_version).toBe('2.1');
    expect(has(s.changes, 'add-auth')).toBe(true);
    expect(agent(s, 'main').status).toBe('queued');
  });
});

describe('common step', () => {
  it('takes session id and harness from the first event and the version from the latest', () => {
    const s = fold([
      ev('tool.pre', 'main', {}, { session_id: 'first', harness: 'h1', harness_version: '1' }),
      ev('tool.pre', 'main', {}, { session_id: 'second', harness: 'h2', harness_version: '2' }),
    ]);
    expect(s.session).toMatchObject({ id: 'first', harness: 'h1', harness_version: '2' });
  });

  it('numbers changes from 0 in order of first appearance', () => {
    const s = fold(['a', 'b', 'a', 'c'].map((c) => ev('tool.pre', 'main', {}, { change_id: c })));
    expect(Object.values(s.changes).map((c) => [c.id, c.order])).toEqual([['a', 0], ['b', 1], ['c', 2]]);
  });

  it('creates an agent queued, and lets the latest non-empty identity win', () => {
    const s = fold([
      ev('tool.pre', 'a1', {}, { agent: { id: 'a1', type: 't1', model: 'm1', parent_id: 'main', parent_source: 'inferred' } }),
      ev('tool.post', 'a1', {}, { agent: { id: 'a1', type: '', model: 'm2' } }),
    ]);
    // tool.pre made it live, so only the identity is under test here.
    expect(agent(s, 'a1')).toMatchObject({ type: 't1', model: 'm2', parent_id: 'main', parent_source: 'inferred' });
  });

  it('keeps an agent Unassigned until a known change names it, and never names a missing change', () => {
    const s = fold([ev('tool.pre', 'a1', {}), ev('tool.pre', 'a1', {}, { change_id: 'c1' })]);
    expect(agent(s, 'a1').change_id).toBe('c1');
    expect(fold([ev('tool.pre', 'a1', {})]).agents['a1']?.change_id).toBe('');
  });

  it('creates no agent for an empty agent id', () => {
    expect(Object.keys(fold([ev('tool.pre', '', {})]).agents)).toEqual([]);
  });
});

describe('agent status (FR-34)', () => {
  const run = (...events: CrewEvent[]) => fold(events);

  it('session.start and agent.spawn make an agent running; tool events wake only a queued one', () => {
    expect(agent(run(ev('session.start', 'main')), 'main').status).toBe('running');
    expect(agent(run(ev('agent.spawn', 'a1')), 'a1').status).toBe('running');
    expect(agent(run(ev('tool.post', 'a1', {})), 'a1').status).toBe('running');
    const s = run(ev('agent.spawn', 'a1'), ev('agent.stop', 'a1', {}), ev('tool.pre', 'a1', {}));
    expect(agent(s, 'a1').status).toBe('done');
  });

  it('agent.stop fails only on exit "error" or "failed", case-sensitively', () => {
    const exit = (v: unknown) => agent(run(ev('agent.stop', 'a1', v === undefined ? {} : { exit: v })), 'a1').status;
    expect(exit('error')).toBe('failed');
    expect(exit('failed')).toBe('failed');
    expect(exit('Error')).toBe('done');
    expect(exit('completed')).toBe('done');
    expect(exit(undefined)).toBe('done');
    expect(exit(1)).toBe('done');
  });

  it('session.end finishes its own agent unless it failed, and leaves others running', () => {
    const s = run(ev('agent.spawn', 'a1'), ev('agent.spawn', 'main'), ev('session.end', 'main', { reason: 'clear' }));
    expect(agent(s, 'main').status).toBe('done');
    expect(agent(s, 'a1').status).toBe('running');
    expect(s.session.end_reason).toBe('clear');
    const failed = run(ev('agent.stop', 'main', { exit: 'error' }), ev('session.end', 'main', {}));
    expect(agent(failed, 'main').status).toBe('failed');
  });

  it('counts runs and resets start and end on a respawn', () => {
    const s = run(ev('agent.spawn', 'a1'), ev('agent.stop', 'a1', {}), ev('agent.spawn', 'a1'));
    expect(agent(s, 'a1')).toMatchObject({ runs: 2, ended_at: null, status: 'running' });
  });

  it('session.start reopens an ended session and keeps the first start time', () => {
    const first = ev('session.start', 'main', { cwd: '/a', permission_mode: 'default' });
    const s = run(first, ev('session.end', 'main', { reason: 'x' }), ev('session.start', 'main', { cwd: '' }));
    expect(s.session).toMatchObject({ cwd: '/a', started_at: stamp(first.ts), ended_at: null, end_reason: '' });
  });
});

describe('activity (FR-30)', () => {
  const act = (...events: CrewEvent[]) => agent(fold(events), 'a1');

  it('uses the summary, else the tool name', () => {
    expect(act(ev('tool.pre', 'a1', { tool: 'Bash', summary: 'Bash: ls', call_id: 'c' })).activity).toBe('Bash: ls');
    expect(act(ev('tool.pre', 'a1', { tool: 'Bash', call_id: 'c' })).activity).toBe('Bash');
    expect(act(ev('tool.pre', 'a1', { tool: 'Bash', summary: 7 })).activity).toBe('Bash');
  });

  it('is cleared only by the end of the same call, or when either side has no call id', () => {
    const pre = (call?: string) => ev('tool.pre', 'a1', { tool: 'T', summary: 's', ...(call ? { call_id: call } : {}) });
    const post = (call?: string) => ev('tool.post', 'a1', call ? { call_id: call } : {});
    expect(act(pre('c2'), post('c1')).activity).toBe('s');
    expect(act(pre('c2'), post('c2')).activity).toBe('');
    expect(act(pre('c2'), post()).activity).toBe('');
    expect(act(pre(), post('c1')).activity).toBe('');
    expect(act(pre('c2'), ev('tool.fail', 'a1', { call_id: 'c2' })).activity).toBe('');
  });

  it('an end by another agent with the same call id changes nothing', () => {
    const s = fold([ev('tool.pre', 'a1', { summary: 's', call_id: 'c' }), ev('tool.post', 'a2', { call_id: 'c' })]);
    expect(agent(s, 'a1').activity).toBe('s');
  });
});

describe('requests', () => {
  const request = (agentId: string, id: string, command = 'make') =>
    ev('approval.request', agentId, { request_id: id, tool: 'Bash', command });
  const decision = (id: string, outcome = 'allow') => ev('approval.decision', 'main', { request_id: id, outcome, by: 'user' });

  it('blocks the agent while any request is pending, and frees it with the last decision', () => {
    let s = fold([ev('agent.spawn', 'a1'), request('a1', 'r1'), request('a1', 'r2')]);
    expect(agent(s, 'a1').status).toBe('blocked');
    s = apply(s, ev('tool.pre', 'a1', { summary: 'x' }));
    expect(agent(s, 'a1').status).toBe('blocked');
    s = apply(s, decision('r1'));
    expect(agent(s, 'a1').status).toBe('blocked');
    s = apply(s, decision('r2', 'deny'));
    expect(agent(s, 'a1').status).toBe('running');
    expect(s.requests['r2']).toMatchObject({ status: 'resolved', outcome: 'deny', by: 'user' });
  });

  it('keys by the event id when there is no request_id, and first request and first decision win', () => {
    const first = ev('approval.request', 'a1', { tool: 'Bash', command: 'one' });
    const s = fold([first, request('a1', first.id, 'two'), decision(first.id, 'allow'), decision(first.id, 'deny')]);
    expect(s.requests[first.id]).toMatchObject({ command: 'one', outcome: 'allow' });
  });

  it('replaces a resolved request with a repeat, from any agent', () => {
    const s = fold([request('a1', 'r'), decision('r'), request('a2', 'r', 'again')]);
    expect(s.requests['r']).toMatchObject({ agent_id: 'a2', status: 'pending', command: 'again', decided_at: null });
    expect(agent(s, 'a2').status).toBe('blocked');
    expect(agent(s, 'a1').status).toBe('running'); // its own request was resolved; the repeat is a2's
  });

  it('keeps an outcome as text, never interpreting it', () => {
    const s = fold([request('a1', 'r'), decision('r', 'Allow please')]);
    expect(s.requests['r']?.outcome).toBe('Allow please');
  });

  it('ignores a decision for an unknown request', () => {
    const s = fold([request('a1', 'r'), decision('nope')]);
    expect(s.requests['r']?.status).toBe('pending');
  });
});

describe('messages (FR-44)', () => {
  const msg = (text: unknown, kind = 'msg.brief') => ev(kind, 'a1', { from: 'main', to: 'a1', text });

  it('cuts text at 2,000 code points, not UTF-16 units, and flags only a cut', () => {
    const emoji = '\u{1F642}';
    const s = fold([msg('a'.repeat(1999) + emoji + emoji), msg('a'.repeat(2000)), msg(emoji.repeat(2000)), msg(emoji.repeat(2001))]);
    const m = s.messages;
    expect(Array.from(m[0]!.text)).toHaveLength(2000);
    expect(m.map((x) => x.truncated)).toEqual([true, false, false, true]);
    expect(m[0]!.text.endsWith(emoji)).toBe(true);
    expect(m[2]!.text.length).toBe(4000);
  });

  it('keeps the newest 1,000 messages, oldest first', () => {
    const events = Array.from({ length: 1005 }, (_, i) => msg(`m${i}`));
    const s = fold(events);
    expect(s.messages).toHaveLength(1000);
    expect(s.messages[0]!.text).toBe('m5');
    expect(s.messages[999]!.text).toBe('m1004');
  });

  it('uses the full event kind, and a change only when it is in changes', () => {
    const s = fold([ev('msg.relay', 'a1', { from: 'a', to: 'b', via: 'c', text: 't' }, { change_id: 'c1' })]);
    expect(s.messages[0]).toMatchObject({ kind: 'msg.relay', via: 'c', change_id: 'c1', truncated: false });
    expect(fold([msg('x')]).messages[0]!.change_id).toBe('');
  });

  it('reads a non-string text as empty', () => {
    expect(fold([msg(42)]).messages[0]).toMatchObject({ text: '', truncated: false });
  });
});

describe('caps', () => {
  it('admits main beyond 512 agents and counts the refused events', () => {
    const events = Array.from({ length: 515 }, (_, i) => ev('agent.spawn', `ag-${i}`));
    events.push(ev('session.start', 'main'), ev('tool.pre', 'ag-514', { summary: 'x' }));
    const s = fold(events);
    expect(Object.keys(s.agents)).toHaveLength(513);
    expect(has(s.agents, 'main')).toBe(true);
    expect(s.dropped.agents).toBe(4);
  });

  it('refuses a 257th change and names no change on its agent, message or request', () => {
    const events = Array.from({ length: 258 }, (_, i) => ev('tool.pre', 'main', {}, { change_id: `c-${i}` }));
    events.push(
      ev('msg.brief', 'new', { text: 't' }, { change_id: 'c-257' }),
      ev('approval.request', 'new', { request_id: 'r' }, { change_id: 'c-257' }),
    );
    const s = fold(events);
    expect(Object.keys(s.changes)).toHaveLength(256);
    expect(s.dropped.changes).toBe(4);
    expect(agent(s, 'new').change_id).toBe('');
    expect(s.messages[0]!.change_id).toBe('');
    expect(s.requests['r']!.change_id).toBe('');
  });

  it('refuses a 257th pending request without blocking its agent', () => {
    const events = Array.from({ length: 257 }, (_, i) => ev('approval.request', i === 256 ? 'late' : 'a1', { request_id: `r-${i}` }));
    const s = fold(events);
    expect(Object.keys(s.requests)).toHaveLength(256);
    expect(s.dropped.requests).toBe(1);
    expect(has(s.agents, 'late') ? agent(s, 'late').status : 'queued').toBe('queued');
  });

  it('evicts the resolved request with the oldest decided_at, ties by smaller id in code-point order', () => {
    const events: CrewEvent[] = [];
    // All 1,001 decided in the same millisecond, so the id order decides.
    const ts = '2026-11-30T11:00:00.000Z';
    for (let i = 0; i < 1001; i++) {
      const id = i === 0 ? '\u{1F642}' : `p-${String(i).padStart(4, '0')}`; // U+1F642 sorts after every ASCII id
      events.push({ ...ev('approval.request', 'a1', { request_id: id }), ts });
    }
    for (let i = 0; i < 1001; i++) {
      const id = i === 0 ? '\u{1F642}' : `p-${String(i).padStart(4, '0')}`;
      events.push({ ...ev('approval.decision', 'main', { request_id: id, outcome: 'allow' }), ts });
    }
    // 1,001 pending would be refused at 256: fold the requests in rounds instead.
    let s = emptyState();
    for (let i = 0; i < 1001; i += 200) {
      s = applyAll(s, events.slice(i, Math.min(i + 200, 1001)));
      s = applyAll(s, events.slice(1001 + i, 1001 + Math.min(i + 200, 1001)));
    }
    expect(Object.keys(s.requests)).toHaveLength(1000);
    expect(has(s.requests, 'p-0001')).toBe(false); // smallest id by code point
    expect(has(s.requests, '\u{1F642}')).toBe(true);
  });

  it('sorts a null decided_at before every real time', () => {
    const events: CrewEvent[] = [];
    for (let i = 0; i < 1001; i++) {
      events.push({ ...ev('approval.request', 'a1', { request_id: `r${i}` }), ts: '2026-11-30T11:00:00.000Z' });
      events.push({ ...ev('approval.decision', 'main', { request_id: `r${i}` }), ts: i === 700 ? '0001-01-01T00:00:00Z' : '2026-11-30T11:00:01.000Z' });
    }
    const s = fold(events);
    expect(has(s.requests, 'r700')).toBe(false);
    expect(Object.keys(s.requests)).toHaveLength(1000);
  });
});

describe('run groups (FR-32)', () => {
  const sub = (kind: string, id: string, extra: Partial<CrewEvent['agent']> = {}, ev2: Partial<CrewEvent> = {}, payload?: unknown): CrewEvent =>
    ev(kind, id, payload, { agent: { id, type: 'reviewer', parent_id: 'main', ...extra }, ...ev2 });

  it('puts sequential runs of one role under one group with the summed runs and the latest run', () => {
    const s = fold([sub('agent.spawn', 'r1'), sub('agent.spawn', 'r2'), sub('agent.spawn', 'r3')]);
    expect(Object.keys(s.groups)).toEqual(['r1']);
    expect(s.groups.r1).toMatchObject({ agents: ['r1', 'r2', 'r3'], runs: 3, latest: 'r3', type: 'reviewer', parent_id: 'main' });
    expect(agent(s, 'r3').group).toBe('r1');
  });

  it('never groups main or an agent without a parent or a type', () => {
    const s = fold([
      ev('agent.spawn', 'main', undefined, { agent: { id: 'main', type: 'lead', parent_id: 'x' } }),
      ev('agent.spawn', 'p', undefined, { agent: { id: 'p', type: 'reviewer' } }),
      ev('agent.spawn', 't', undefined, { agent: { id: 't', parent_id: 'main' } }),
    ]);
    expect(s.groups).toEqual({});
    expect(['main', 'p', 't'].map((id) => agent(s, id).group)).toEqual(['', '', '']);
  });

  it('moves an agent whose parent link is corrected, re-keying the group it left', () => {
    const s = fold([
      sub('agent.spawn', 'w1'),
      sub('agent.spawn', 'w2'),
      sub('tool.pre', 'w1', { parent_id: 'lead' }),
    ]);
    expect(Object.keys(s.groups).sort()).toEqual(['w1', 'w2']);
    expect(s.groups.w2).toMatchObject({ agents: ['w2'], runs: 1, latest: 'w2' });
    expect(agent(s, 'w2').group).toBe('w2');
    expect(s.groups.w1).toMatchObject({ parent_id: 'lead', agents: ['w1'] });
  });

  it('re-keys a group whose first member left and repoints the remaining members', () => {
    const s = fold([
      sub('agent.spawn', 'a'), sub('agent.spawn', 'b'), sub('agent.spawn', 'c'),
      sub('tool.pre', 'a', { parent_id: 'other' }),
    ]);
    expect(s.groups.b).toMatchObject({ id: 'b', agents: ['b', 'c'], runs: 2 });
    expect(has(s.groups, 'a')).toBe(true); // a's own new group
    expect(agent(s, 'b').group).toBe('b');
    expect(agent(s, 'c').group).toBe('b');
  });

  it('keeps a one-member group when its agent is corrected to a new parent', () => {
    const s = fold([sub('agent.spawn', 'a'), sub('tool.pre', 'a', { type: '' }, {}, {})]);
    expect(Object.keys(s.groups)).toEqual(['a']); // empty type keeps the latest non-empty one
    const moved = apply(s, ev('tool.pre', 'a', {}, { agent: { id: 'a', parent_id: 'elsewhere' } }));
    expect(Object.keys(moved.groups)).toEqual(['a']);
    expect(moved.groups.a?.parent_id).toBe('elsewhere');
  });

  it('keys a group by change id, so a later change assignment moves the agent', () => {
    const s = fold([sub('agent.spawn', 'a'), sub('tool.pre', 'a', {}, { change_id: 'add-auth' })]);
    expect(s.groups.a).toMatchObject({ change_id: 'add-auth', agents: ['a'] });
  });

  it('counts a resume under the same id in the group and ties go to the later member', () => {
    const s = fold([
      sub('agent.spawn', 'a', {}, { ts: '2026-11-30T10:00:00.000Z' }),
      sub('agent.spawn', 'b', {}, { ts: '2026-11-30T10:00:01.000Z' }),
      sub('agent.spawn', 'a', {}, { ts: '2026-11-30T10:00:02.000Z' }),
    ]);
    expect(s.groups.a).toMatchObject({ runs: 3, latest: 'a' });
    const tie = fold([
      sub('agent.spawn', 'a', {}, { ts: '2026-11-30T10:00:00.000Z' }),
      sub('agent.spawn', 'b', {}, { ts: '2026-11-30T10:00:00.000Z' }),
    ]);
    expect(tie.groups.a?.latest).toBe('b');
  });

  it('treats object-prototype names as ordinary group and agent ids', () => {
    const s = fold([sub('agent.spawn', '__proto__'), sub('agent.spawn', 'constructor')]);
    expect(Object.keys(s.groups)).toEqual(['__proto__']);
    expect(get(s.groups, '__proto__')?.agents).toEqual(['__proto__', 'constructor']);
    expect(Object.getPrototypeOf(s.groups)).toBeNull();
  });

  it('does not change the input state and shares untouched groups', () => {
    const base = fold([sub('agent.spawn', 'a'), sub('agent.spawn', 'x', { type: 'tester' })]);
    const before = JSON.stringify(base);
    const next = apply(base, sub('agent.spawn', 'b'));
    expect(JSON.stringify(base)).toBe(before);
    expect(next.groups.x).toBe(base.groups.x);
    expect(next.groups.a).not.toBe(base.groups.a);
  });

  it('hydrates groups and an agent group back to the same document', () => {
    const s = fold([sub('agent.spawn', 'a'), sub('agent.spawn', 'b')]);
    expect(wire(hydrate(wire(s)))).toEqual(wire(s));
  });
});

describe('usage.tokens (FR-50, FR-51, FR-52)', () => {
  const usage = (payload: unknown, agentId = 'a'): CrewEvent => ev('usage.tokens', agentId, payload);

  it('sets the peak and the window, the latest reading winning', () => {
    const s = fold([usage({ peak_context_tokens: 9000, window: 200000 }), usage({ peak_context_tokens: 8000, window: 1000000 })]);
    expect(agent(s, 'a')).toMatchObject({ peak_context: 8000, context_window: 1000000 });
  });

  it('reads a window that is absent, negative or invalid as no denominator', () => {
    for (const w of [undefined, -5, 'x', 1.5, 2 ** 53]) {
      const s = fold([usage({ peak_context_tokens: 100, window: w })]);
      expect(agent(s, 'a')).toMatchObject({ peak_context: 100, context_window: 0 });
    }
  });

  it('ignores a reading with no valid peak, so a zero never replaces a real one', () => {
    const bad = [0, '7', 2500.5, -3, 2 ** 53, true, [7], null, undefined];
    for (const peak of bad) {
      const s = fold([usage({ peak_context_tokens: 100, window: 200 }), usage({ peak_context_tokens: peak, window: 1 })]);
      expect(agent(s, 'a')).toMatchObject({ peak_context: 100, context_window: 200 });
    }
    const s = fold([usage({ peak_context_tokens: 100, window: 200 }), usage('not an object' as unknown)]);
    expect(agent(s, 'a').peak_context).toBe(100);
  });

  it('reads whole numbers written 3000.0 or 2e5 and the largest safe integer', () => {
    const s = apply(emptyState(), JSON.parse('{"id":"01JDK3W8Q2M7X4T9B6N5Z00001","kind":"usage.tokens","agent":{"id":"a"},"payload":{"peak_context_tokens":3000.0,"window":2e5}}') as CrewEvent);
    expect(agent(s, 'a')).toMatchObject({ peak_context: 3000, context_window: 200000 });
    const m = fold([usage({ peak_context_tokens: Number.MAX_SAFE_INTEGER })]);
    expect(agent(m, 'a').peak_context).toBe(Number.MAX_SAFE_INTEGER);
  });

  it('hides the meter only for the flag true, even with numbers in the same event', () => {
    const base = [usage({ peak_context_tokens: 100, window: 200 })];
    expect(agent(fold([...base, usage({ unavailable: true })]), 'a')).toMatchObject({ peak_context: 0, context_window: 0 });
    expect(agent(fold([...base, usage({ unavailable: true, peak_context_tokens: 5, window: 9 })]), 'a')).toMatchObject({ peak_context: 0, context_window: 0 });
    for (const flag of ['true', 1, [true]]) {
      expect(agent(fold([...base, usage({ unavailable: flag })]), 'a').peak_context).toBe(100);
    }
    expect(agent(fold([...base, usage({ unavailable: 1, peak_context_tokens: 110, window: 200 })]), 'a').peak_context).toBe(110);
  });

  it('leaves a new agent queued: a meter reading is not activity', () => {
    expect(agent(fold([usage({ peak_context_tokens: 1 })]), 'a').status).toBe('queued');
  });
});

describe('change.sync and stage events (FR-22 to FR-26)', () => {
  const sync = (change: string, payload: unknown): CrewEvent => {
    const e = ev('change.sync', '', payload, { change_id: change });
    delete e.agent;
    return e;
  };
  const stage = (change: string, id: string, status: string): CrewEvent =>
    ev('stage.enter', 'main', { source: 'skill' }, { change_id: change, stage: { id, status } });
  const stages = (s: State, change: string) => ({ ...(get(s.changes, change)?.stages ?? {}) });

  it('starts with an empty OpenSpec status', () => {
    expect(emptyState().openspec).toEqual({ state: '', reason: '', version: '', notice: '' });
  });

  it('replaces the session status whole, cutting each member at 256 code points', () => {
    const long = 'v'.repeat(300);
    let s = fold([sync('', { openspec: { state: 'available', reason: 'x', version: long, notice: 'n' } })]);
    expect(s.openspec).toEqual({ state: 'available', reason: 'x', version: 'v'.repeat(256), notice: 'n' });
    s = apply(s, sync('', { openspec: { state: 'unavailable' } }));
    expect(s.openspec).toEqual({ state: 'unavailable', reason: '', version: '', notice: '' });
  });

  it('ignores an openspec member that is not an object, and non-string members read as empty', () => {
    const base = fold([sync('', { openspec: { state: 'available', version: '1.2' } })]);
    for (const bad of [null, 'x', 7, true, ['state']]) {
      expect(apply(base, sync('', { openspec: bad })).openspec).toEqual(base.openspec);
    }
    expect(apply(base, sync('', { openspec: { state: 3, reason: ['a'], version: null } })).openspec).toEqual({
      state: '', reason: '', version: '', notice: '',
    });
  });

  it('creates no agent and sets no agent field, even when the event names one', () => {
    const s = fold([
      ev('session.start', 'main', undefined, { change_id: 'c1' }),
      ev('change.sync', 'ghost', { totalTasks: 2 }, { change_id: 'c2', agent: { id: 'main', type: 'x' } }),
    ]);
    expect(Object.keys(s.agents)).toEqual(['main']);
    expect(agent(s, 'main').change_id).toBe('c1');
    expect(agent(s, 'main').type).toBe('');
    expect(get(s.changes, 'c2')?.total_tasks).toBe(2);
  });

  it('reads task counts only as integers from 0 to 1,000,000', () => {
    let s = fold([sync('c', { completedTasks: 3, totalTasks: 5 })]);
    const counts = () => [get(s.changes, 'c')?.completed_tasks, get(s.changes, 'c')?.total_tasks];
    expect(counts()).toEqual([3, 5]);
    for (const bad of ['4', 4.5, -1, 1_000_001, null, true, [4], { v: 4 }, 1e400]) {
      s = apply(s, sync('c', { completedTasks: bad, totalTasks: bad }));
      expect(counts()).toEqual([3, 5]);
    }
    s = apply(s, sync('c', { completedTasks: 3.0, totalTasks: 1e1 }));
    expect(counts()).toEqual([3, 10]);
    s = apply(s, sync('c', { completedTasks: 0, totalTasks: 1_000_000 }));
    expect(counts()).toEqual([0, 1_000_000]);
    s = apply(s, sync('c', { completedTasks: -0 }));
    expect(Object.is(get(s.changes, 'c')?.completed_tasks, 0)).toBe(true);
  });

  it('reads stages by name: unknown ids, statuses, and non-strings are ignored', () => {
    const s = fold([sync('c', {
      stages: { explore: 'done', apply: 'running', verify: 'failed', nope: 'done', tasks: 'bogus', specs: 5, design: null, __proto__: 'done', constructor: 'done' },
    })]);
    expect(stages(s, 'c')).toEqual({ explore: 'done', apply: 'running', verify: 'failed' });
    for (const bad of [[], 'done', null, 7]) {
      expect(stages(apply(s, sync('c', { stages: bad })), 'c')).toEqual(stages(s, 'c'));
    }
  });

  it('never lowers a running stage with queued; every other status replaces it', () => {
    let s = fold([sync('c', { stages: { apply: 'running' } })]);
    s = apply(s, sync('c', { stages: { apply: 'queued' } }));
    expect(stages(s, 'c').apply).toBe('running');
    s = apply(s, sync('c', { stages: { apply: 'blocked' } }));
    expect(stages(s, 'c').apply).toBe('blocked');
    s = apply(s, sync('c', { stages: { apply: 'queued' } }));
    expect(stages(s, 'c').apply).toBe('queued');
    s = apply(s, sync('c', { stages: { apply: 'done' } }));
    expect(stages(s, 'c').apply).toBe('done');
  });

  it('archived true sets the archive stage done; false and non-booleans change nothing', () => {
    let s = fold([sync('c', { archived: true })]);
    expect(get(s.changes, 'c')?.archived).toBe(true);
    expect(stages(s, 'c').archive).toBe('done');
    for (const bad of [null, 'true', 1, [true]]) {
      s = apply(s, sync('c', { archived: bad }));
      expect(get(s.changes, 'c')?.archived).toBe(true);
    }
    s = apply(s, sync('c', { archived: false }));
    expect(get(s.changes, 'c')?.archived).toBe(false);
    expect(stages(s, 'c').archive).toBe('done');
  });

  it('status (FR-74): a JSON string replaces it, cut to 256 code points; anything else changes nothing', () => {
    let s = fold([sync('c', { completedTasks: 3, totalTasks: 8 })]);
    expect(get(s.changes, 'c')?.status).toBe('');
    s = apply(s, sync('c', { status: 'in-progress' }));
    for (const bad of [null, 7, true, ['complete'], { a: 1 }]) {
      s = apply(s, sync('c', { status: bad }));
      expect(get(s.changes, 'c')?.status).toBe('in-progress');
    }
    s = apply(s, sync('c', {}));
    expect(get(s.changes, 'c')?.status).toBe('in-progress');
    s = apply(s, sync('c', { status: 'complete' }));
    expect(get(s.changes, 'c')?.status).toBe('complete');
    s = apply(s, sync('c', { status: '' }));
    expect(get(s.changes, 'c')?.status).toBe('');
    s = apply(s, sync('c', { status: 'é'.repeat(300) }));
    expect(Array.from(get(s.changes, 'c')?.status ?? '')).toHaveLength(256);
    // A session-level sync (no change) never reaches a change.
    const before = get(s.changes, 'c')?.status;
    s = apply(s, ev('change.sync', 'main', { status: 'x', openspec: { state: 'available' } }));
    expect(get(s.changes, 'c')?.status).toBe(before);
  });

  it('with a change the cap refused it updates no change and counts the drop once', () => {
    let s = emptyState();
    s = applyAll(s, Array.from({ length: 256 }, (_, i) => ev('session.start', 'main', undefined, { change_id: `c${i}` })));
    s = apply(s, sync('over', { completedTasks: 1, stages: { apply: 'done' } }));
    expect(has(s.changes, 'over')).toBe(false);
    expect(s.dropped.changes).toBe(1);
  });

  it('a payload that is not an object changes nothing but the cursor', () => {
    const base = fold([sync('c', { completedTasks: 2 })]);
    for (const bad of [null, [], 'x', 3]) {
      const e = sync('c', bad);
      const next = apply(base, e);
      expect(next.cursor).toBe(e.id);
      expect({ ...wire(next), cursor: '' }).toEqual({ ...wire(base), cursor: '' });
    }
  });

  describe('inference ranks below the CLI', () => {
    it('sets an unset, queued, or running stage', () => {
      let s = fold([stage('c', 'specs', 'running')]);
      expect(stages(s, 'c').specs).toBe('running');
      s = apply(s, stage('c', 'specs', 'done'));
      expect(stages(s, 'c').specs).toBe('done');
      s = fold([sync('c', { stages: { design: 'queued' } }), stage('c', 'design', 'running')]);
      expect(stages(s, 'c').design).toBe('running');
    });

    it('never replaces done, blocked, or failed; a later change.sync does', () => {
      for (const cli of ['done', 'blocked', 'failed']) {
        let s = fold([sync('c', { stages: { apply: cli } }), stage('c', 'apply', 'running'), stage('c', 'apply', 'queued')]);
        expect(stages(s, 'c').apply).toBe(cli);
        s = apply(s, sync('c', { stages: { apply: 'running' } }));
        expect(stages(s, 'c').apply).toBe('running');
      }
    });

    it('does not let queued lower running', () => {
      const s = fold([stage('c', 'apply', 'running'), stage('c', 'apply', 'queued')]);
      expect(stages(s, 'c').apply).toBe('running');
    });

    it('needs a known change, stage id, and status', () => {
      const base = fold([ev('session.start', 'main', undefined, { change_id: 'c' })]);
      const none = (e: CrewEvent) => {
        const next = apply(base, e);
        expect({ ...wire(next), cursor: '' }).toEqual({ ...wire(base), cursor: '' });
      };
      none(stage('c', 'bogus', 'running'));
      none(stage('c', 'apply', 'bogus'));
      none(ev('stage.exit', 'main', {}, { change_id: 'c' }));
      none(ev('stage.exit', 'main', {}, { change_id: 'c', stage: {} }));
      none(stage('', 'apply', 'running'));
    });

    it('sets no stage on a change the cap refused', () => {
      let s = applyAll(emptyState(), Array.from({ length: 256 }, (_, i) => ev('session.start', 'main', undefined, { change_id: `c${i}` })));
      s = apply(s, stage('over', 'apply', 'running'));
      expect(has(s.changes, 'over')).toBe(false);
      expect(s.dropped.changes).toBe(1);
    });

    it('creates the change through the common step when the event names it', () => {
      const s = fold([stage('fresh', 'explore', 'running')]);
      expect(has(s.changes, 'fresh')).toBe(true);
      expect(stages(s, 'fresh').explore).toBe('running');
    });

    it('reads a stage id such as __proto__ as an unknown id', () => {
      const s = fold([stage('c', '__proto__', 'running'), stage('c', 'constructor', 'running')]);
      expect(stages(s, 'c')).toEqual({});
    });
  });

  it('shares untouched changes and does not modify the input state', () => {
    const base = fold([sync('a', { totalTasks: 1 }), sync('b', { totalTasks: 2 })]);
    const frozen = JSON.stringify(base);
    const next = apply(base, sync('a', { completedTasks: 1, stages: { apply: 'running' } }));
    expect(JSON.stringify(base)).toBe(frozen);
    expect(next.changes.b).toBe(base.changes.b);
    expect(next.changes.a).not.toBe(base.changes.a);
    expect(next.openspec).toBe(base.openspec);
  });

  it('round trips through hydrate', () => {
    const s = fold([
      sync('', { openspec: { state: 'available', version: '2.2.0', notice: 'version_above_tested' } }),
      sync('c', { completedTasks: 1, totalTasks: 4, stages: { apply: 'running' }, archived: false }),
    ]);
    expect(wire(hydrate(wire(s)))).toEqual(wire(s));
  });
});

describe('text helpers', () => {
  it('wellFormed replaces unpaired surrogates and keeps pairs', () => {
    expect(wellFormed('a\ud800b\udc00c')).toBe('a�b�c');
    expect(wellFormed('\ude42\ud83d')).toBe('��');
    expect(wellFormed('x\ud83d🙂y')).toBe('x�\u{1F642}y');
    expect(wellFormed('pair \u{1F642}')).toBe('pair \u{1F642}');
  });

  it('truncate counts code points and copies the result', () => {
    expect(truncate('ab\u{1F642}cd', 3)).toEqual({ text: 'ab\u{1F642}', cut: true });
    expect(truncate('ab', 2)).toEqual({ text: 'ab', cut: false });
    expect(truncate('́'.repeat(5), 3).text).toBe('́́́');
  });

  it('compareCodePoints orders by code point, not UTF-16 unit', () => {
    // U+FF5E is one unit above any surrogate, U+1F642 starts with a surrogate: units order them the other way.
    expect('\u{1F642}' < '～').toBe(true);
    expect(compareCodePoints('\u{1F642}', '～')).toBe(1);
    expect(compareCodePoints('a', 'a')).toBe(0);
    expect(compareCodePoints('a', 'ab')).toBe(-1);
  });

  it('stamp writes toISOString form, drops sub-millisecond digits and maps unusable times to null', () => {
    expect(stamp('2026-11-30T10:00:00.1Z')).toBe('2026-11-30T10:00:00.100Z');
    expect(stamp('2026-11-30T10:00:00.123456789Z')).toBe('2026-11-30T10:00:00.123Z');
    expect(stamp('2026-11-30T17:00:00+07:00')).toBe('2026-11-30T10:00:00.000Z');
    expect(stamp('0001-01-01T00:00:00Z')).toBeNull();
    expect(stamp('0000-06-01T00:00:00Z')).toBe('0000-06-01T00:00:00.000Z');
    expect(stamp('0000-01-01T00:00:00+01:00')).toBeNull(); // UTC year -1
    expect(stamp('2026-02-30T00:00:00Z')).toBeNull();
    expect(stamp('')).toBeNull();
    expect(stamp(undefined)).toBeNull();
    expect(stamp('yesterday')).toBeNull();
  });
});

describe('parity hazards', () => {
  it('treats Object.prototype names as ordinary ids', () => {
    const s = fold([
      ev('agent.spawn', '__proto__', {}, { change_id: 'constructor' }),
      ev('approval.request', 'constructor', { request_id: 'hasOwnProperty', tool: 'toString' }),
      ev('tool.pre', 'valueOf', { summary: 's', call_id: '__proto__' }),
    ]);
    expect(Object.keys(s.agents).sort()).toEqual(['__proto__', 'constructor', 'valueOf']);
    expect(has(s.changes, 'constructor')).toBe(true);
    expect(s.requests['hasOwnProperty']?.agent_id).toBe('constructor');
    expect(Object.getPrototypeOf(s.agents)).toBeNull();
    expect(({} as Record<string, unknown>)['summary']).toBeUndefined();
  });

  it('never reads through, or copies, a __proto__ payload key', () => {
    const payload = JSON.parse('{"__proto__":{"summary":"polluted"},"tool":"Read"}') as unknown;
    const s = fold([ev('tool.pre', 'a1', payload)]);
    expect(agent(s, 'a1').activity).toBe('Read');
    expect(({} as Record<string, unknown>)['summary']).toBeUndefined();
  });

  it('reads a payload that is not an object as empty', () => {
    for (const p of [null, 'text', 7, [1, 2], undefined]) {
      expect(agent(fold([ev('tool.pre', 'a1', p)]), 'a1').activity).toBe('');
    }
  });

  it('matches ids that differ only by a lone surrogate, as Go does after U+FFFD replacement', () => {
    const s = fold([
      ev('tool.pre', 'a1', { summary: 's', call_id: 'c\ud800' }),
      ev('tool.post', 'a1', { call_id: 'c\udc00' }),
    ]);
    expect(agent(s, 'a1').activity).toBe('');
  });
});

describe('immutability and sharing', () => {
  it('never changes the state it is given, and shares what it did not touch', () => {
    const base = fold([ev('agent.spawn', 'a1'), ev('agent.spawn', 'a2'), ev('msg.brief', 'a1', { text: 't' })]);
    const frozen = JSON.stringify(base);
    const next = apply(base, ev('tool.pre', 'a1', { summary: 'x' }));
    expect(JSON.stringify(base)).toBe(frozen);
    expect(next).not.toBe(base);
    expect(next.agents).not.toBe(base.agents);
    expect(next.agents['a2']).toBe(base.agents['a2']);
    expect(next.messages).toBe(base.messages);
    expect(next.requests).toBe(base.requests);
    expect(next.changes).toBe(base.changes);
  });

  it('applyAll gives the result of applying one at a time', () => {
    const events = [ev('agent.spawn', 'a1'), ev('approval.request', 'a1', { request_id: 'r' }), ev('msg.brief', 'a1', { text: 'x' }), ev('approval.decision', 'a1', { request_id: 'r' })];
    let one = emptyState();
    for (const e of events) one = apply(one, e);
    expect(wire(applyAll(emptyState(), events))).toEqual(wire(one));
  });

  it('never throws on malformed events', () => {
    const junk = [{}, { kind: 5 }, { id: 3, kind: 'tool.pre', agent: 'x', payload: 'y' }, { kind: 'tool.pre', agent: { id: 7 } }];
    expect(() => fold(junk as unknown as CrewEvent[])).not.toThrow();
  });
});

describe('hydrate', () => {
  it('reads a snapshot into a State the reducer continues from', () => {
    const live = fold([ev('agent.spawn', 'a1'), ev('approval.request', 'a1', { request_id: 'r' })]);
    const snap = hydrate(JSON.parse(JSON.stringify(live)));
    expect(wire(snap)).toEqual(wire(live));
    const after = apply(snap, ev('approval.decision', 'main', { request_id: 'r', outcome: 'allow' }));
    expect(agent(after, 'a1').status).toBe('running');
  });

  it('turns missing or mistyped parts into empty ones', () => {
    expect(wire(hydrate(null))).toEqual(wire(emptyState()));
    expect(wire(hydrate({ agents: 'x', messages: {}, cursor: 5 }))).toEqual(wire(emptyState()));
  });
});

describe('createStore', () => {
  it('applies at once and notifies once per scheduled frame', () => {
    const frames: Array<() => void> = [];
    const store = createStore({ schedule: (cb) => frames.push(cb) });
    const seen = vi.fn();
    store.subscribe(seen);
    const events = [ev('agent.spawn', 'a1'), ev('tool.pre', 'a1', { summary: 'x' }), ev('tool.post', 'a1', {})];
    for (const e of events) store.apply(e);
    expect(store.getState().cursor).toBe(events[2]!.id);
    expect(seen).not.toHaveBeenCalled();
    expect(frames).toHaveLength(1);
    frames.shift()!();
    expect(seen).toHaveBeenCalledTimes(1);
    expect(seen.mock.calls[0]![0]).toBe(store.getState());
    store.apply(ev('tool.pre', 'a1', {}));
    expect(frames).toHaveLength(1);
  });

  it('stops notifying after unsubscribe, and one throwing listener does not starve the others', () => {
    const frames: Array<() => void> = [];
    const thrown: unknown[] = [];
    const store = createStore({ schedule: (cb) => frames.push(cb), onError: (err) => thrown.push(err) });
    const a = vi.fn();
    const b = vi.fn();
    store.subscribe(() => {
      throw new Error('boom');
    });
    const off = store.subscribe(a);
    store.subscribe(b);
    store.apply(ev('agent.spawn', 'a1'));
    frames.shift()!();
    off();
    store.apply(ev('agent.spawn', 'a2'));
    frames.shift()!();
    expect(a).toHaveBeenCalledTimes(1);
    expect(b).toHaveBeenCalledTimes(2);
    expect(thrown).toHaveLength(2);
  });

  it('replace swaps the whole state', () => {
    const store = createStore({ schedule: () => undefined });
    store.apply(ev('agent.spawn', 'a1'));
    store.replace(emptyState());
    expect(Object.keys(store.getState().agents)).toEqual([]);
  });
});

describe('worktree attribution root (FR-75)', () => {
  // worktree-labels › Agent in session root: a resumed or compacted session
  // reports where it is now (a subdirectory, a worktree) as its cwd; the
  // attribution root stays the first start's cwd.
  it('keeps the root at the first non-empty session.start cwd', () => {
    let s = fold([
      ev('session.start', 'main', { permission_mode: 'default' }),
      ev('session.start', 'main', { cwd: '/repo' }),
      ev('session.start', 'main', { cwd: '/repo/web', source: 'compact' }),
    ]);
    expect(s.session).toMatchObject({ cwd: '/repo/web', root: '/repo' });
    s = applyAll(s, [
      ev('agent.spawn', 'd1', { cwd: '/repo' }),
      ev('agent.spawn', 'd2', { cwd: '/repo/internal' }),
      ev('agent.spawn', 'd3', { cwd: '/repo/.claude/worktrees/t3/web' }),
    ]);
    expect(agent(s, 'd1').worktree).toBe('');
    expect(agent(s, 'd2').worktree).toBe('');
    expect(agent(s, 'd3').worktree).toBe('/repo/.claude/worktrees/t3');
  });
  it('keeps main labelled in its worktree after a compaction there', () => {
    let s = fold([
      ev('session.start', 'main', { cwd: '/repo' }),
      ev('tool.post', 'main', { tool: 'EnterWorktree', cwd: '/repo/.claude/worktrees/wt' }),
      ev('session.start', 'main', { cwd: '/repo/.claude/worktrees/wt', source: 'compact' }),
      ev('tool.pre', 'main', { tool: 'Bash', call_id: 'c1', cwd: '/repo/.claude/worktrees/wt/internal' }),
    ]);
    expect(agent(s, 'main')).toMatchObject({ worktree: '/repo/.claude/worktrees/wt', worktree_source: 'inferred' });
    s = apply(s, ev('tool.post', 'main', { tool: 'ExitWorktree', cwd: '/repo' }));
    expect(agent(s, 'main')).toMatchObject({ worktree: '', worktree_source: '' });
  });
  it('carries the root through hydrate', () => {
    const s = fold([ev('session.start', 'main', { cwd: '/repo' }), ev('session.start', 'main', { cwd: '/repo/web' })]);
    const h = hydrate(wire(s));
    expect(h.session.root).toBe('/repo');
    expect(agent(apply(h, ev('agent.spawn', 'd1', { cwd: '/repo' })), 'd1').worktree).toBe('');
  });
});

// crew-card-liveliness › Files touched per agent (FR-30, ADR-077, NFR-07): tool.post only, `file` before
// `file_hash`, 256 code points, distinct, at most 64. internal/project/files_test.go holds the same cases.
describe('files touched (ADR-077)', () => {
  const post = (file?: unknown, extra: Record<string, unknown> = {}, who = 'a1') =>
    ev('tool.post', who, { tool: 'Edit', call_id: 'c', ...(file === undefined ? {} : { file }), ...extra });
  const files = (...events: CrewEvent[]) => agent(fold(events), 'a1').files;

  it('lists distinct files in order of first write', () => {
    expect(files(post('/r/a.go'), post('/r/b.go'), post('/r/a.go'), post('/r/c.go'))).toEqual(['/r/a.go', '/r/b.go', '/r/c.go']);
  });

  it('adds nothing for a tool.pre or a tool.fail: a pending or failed write touched no file', () => {
    expect(files(ev('tool.pre', 'a1', { file: '/r/c.go', call_id: 'c' }), ev('tool.fail', 'a1', { file: '/r/c.go', call_id: 'c' }))).toEqual([]);
  });

  it('takes file_hash when there is no file (capture off), and file first when both are present', () => {
    expect(files(post(undefined, { file_hash: '9f2c' }))).toEqual(['9f2c']);
    expect(files(post('/r/a.go', { file_hash: '9f2c' }))).toEqual(['/r/a.go']);
    expect(files(post('', { file_hash: '9f2c' }))).toEqual(['9f2c']);
  });

  it('ignores an empty or non-string value, and any other payload key', () => {
    expect(files(post(''), post(7), post(null), post(['/r/a.go']), post(undefined, { path: '/r/a.go' }), ev('tool.post', 'a1', null))).toEqual([]);
  });

  it('holds the first 64 of 70 distinct files and fails no event', () => {
    const list = files(...Array.from({ length: 70 }, (_, i) => post(`/r/f${i}.go`)));
    expect(list).toHaveLength(64);
    expect(list[0]).toBe('/r/f0.go');
    expect(list[63]).toBe('/r/f63.go');
  });

  it('a file already listed is still found at the cap, and a full list takes no new one', () => {
    const full = Array.from({ length: 64 }, (_, i) => post(`/r/f${i}.go`));
    expect(files(...full, post('/r/f3.go'), post('/r/new.go'))).toHaveLength(64);
  });

  it('cuts at 256 code points, so two paths that share them merge, and counts code points not UTF-16 units', () => {
    const head = '/'.padEnd(256, 'a');
    expect(files(post(`${head}b`), post(`${head}c`))).toEqual([head]);
    const wide = '\u{1F600}'.repeat(300);
    expect(files(post(wide))[0]).toBe('\u{1F600}'.repeat(256));
  });

  it('makes a lone surrogate well formed before the cut and the comparison', () => {
    expect(files(post('/r/\uD800.go'), post('/r/�.go'))).toEqual(['/r/�.go']);
  });

  it('holds __proto__ and constructor as paths, like any other string', () => {
    const s = fold([post('__proto__'), post('constructor'), post('__proto__')]);
    expect(agent(s, 'a1').files).toEqual(['__proto__', 'constructor']);
    expect(Object.getPrototypeOf(agent(s, 'a1'))).toBe(Object.prototype);
  });

  it('keeps one agent\'s files apart from another\'s', () => {
    const s = fold([post('/r/a.go', {}, 'a1'), post('/r/a.go', {}, 'a2'), post('/r/b.go', {}, 'a2')]);
    expect([agent(s, 'a1').files, agent(s, 'a2').files]).toEqual([['/r/a.go'], ['/r/a.go', '/r/b.go']]);
  });

  it('an older log folds to empty lists, and the input state is never changed', () => {
    const before = fold([ev('agent.spawn', 'a1', {}), ev('tool.pre', 'a1', { tool: 'Edit', call_id: 'c' })]);
    expect(agent(before, 'a1').files).toEqual([]);
    const frozen = wire(before);
    const after = apply(before, post('/r/a.go'));
    expect(agent(after, 'a1').files).toEqual(['/r/a.go']);
    expect(before).toEqual(frozen);
  });

  it('survives hydrate, and a snapshot from an older server reads as empty', () => {
    const s = fold([post('/r/a.go')]);
    expect(agent(hydrate(wire(s)), 'a1').files).toEqual(['/r/a.go']);
    const old = wire(s);
    delete (old.agents.a1 as { files?: string[] }).files;
    expect(agent(hydrate(old), 'a1').files).toEqual([]);
    expect(agent(apply(hydrate(old), post('/r/b.go')), 'a1').files).toEqual(['/r/b.go']);
  });
});
