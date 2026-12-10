import { describe, expect, it } from 'vitest';
import { eid, msgEvent, syncStore } from '../test/messages';
import { COALESCE_MS, createHandoffQueue, feedHandoffs, HANDOFF_CAP, toHandoff, type Handoff } from './handoffQueue';
import type { Message, CrewEvent } from './types';

// message-stream › Hand-off animation, Start and finish hand-offs, Hand-off backlog stays bounded (tasks 2.3; FR-43, ARCHITECTURE §12).
const h = (n: number): Handoff => ({ id: eid(n), kind: 'msg.brief', from: 'main', to: 'a', via: '', ts: 0 });
const ids = (xs: Handoff[]): string[] => xs.map((x) => x.id);

describe('handoffQueue', () => {
  it('hands out hand-offs in the order they were pushed', () => {
    const q = createHandoffQueue();
    for (const n of [3, 1, 2]) q.push(h(n));
    expect(q.size).toBe(3);
    expect([q.shift()?.id, q.shift()?.id, q.shift()?.id, q.shift()]).toEqual([eid(3), eid(1), eid(2), undefined]);
  });

  it('keeps at most 20 waiting and drops the oldest first', () => {
    expect(HANDOFF_CAP).toBe(20);
    const q = createHandoffQueue();
    for (let n = 1; n <= 25; n++) q.push(h(n));
    expect(q.size).toBe(20);
    expect(q.dropped).toBe(5);
    expect(ids(q.drain())).toEqual(Array.from({ length: 20 }, (_, i) => eid(i + 6)));
    expect(q.size).toBe(0);
  });

  it('tells subscribers after each push, until they unsubscribe', () => {
    const q = createHandoffQueue();
    let calls = 0;
    const off = q.subscribe(() => calls++);
    q.push(h(1));
    q.push(h(2));
    off();
    q.push(h(3));
    expect(calls).toBe(2);
  });

  it('stamps the wall time a hand-off was taken, and knows what is waiting', () => {
    const q = createHandoffQueue();
    const a = h(1);
    const before = Date.now();
    q.push(a);
    expect(a.born).toBeGreaterThanOrEqual(before);
    expect(q.has(a)).toBe(true);
    q.shift();
    expect(q.has(a)).toBe(false);
  });

  it('prunes by a test without counting the cap drop', () => {
    const q = createHandoffQueue();
    for (let n = 1; n <= 4; n++) q.push(h(n));
    expect(q.prune((x) => x.id !== eid(2) && x.id !== eid(3))).toBe(2);
    expect(ids(q.drain())).toEqual([eid(1), eid(4)]);
    expect(q.dropped).toBe(0);
  });

  it('turns a message into a hand-off with its recorded time, and no time into 0', () => {
    const m = { id: 'x', kind: 'msg.relay', from: 'a', to: 'b', via: 'v', change_id: '', text: 't', truncated: false, ts: '2026-11-30T10:00:05.000Z' } satisfies Message;
    expect(toHandoff(m)).toEqual({ id: 'x', kind: 'msg.relay', from: 'a', to: 'b', via: 'v', ts: Date.parse(m.ts) });
    expect(toHandoff({ ...m, ts: null }).ts).toBe(0);
  });
});

describe('feedHandoffs', () => {
  const NOW = Date.UTC(2026, 10, 30, 3, 14, 15, 0);
  const at = (secondsAgo: number) => NOW - secondsAgo * 1000;
  const live = { now: () => NOW, replay: () => false };

  /** An agent.spawn or agent.stop event at `time` ms. */
  const agentEvent = (n: number, kind: 'agent.spawn' | 'agent.stop', id: string, time: number, parent = 'main'): CrewEvent => ({
    id: eid(n),
    ts: new Date(time).toISOString(),
    kind,
    agent: { id, parent_id: parent },
    payload: {},
  });

  const setup = (options: Parameters<typeof feedHandoffs>[2] = live) => {
    const store = syncStore();
    const q = createHandoffQueue();
    const off = feedHandoffs(store, q, options);
    return { store, q, off };
  };

  it('queues each new message once, oldest first, even when two arrive in one batch', () => {
    const { store, q } = setup();
    store.applyAll([msgEvent(1, 'brief', { at: at(1) }), msgEvent(2, 'report', { at: at(1) })]);
    store.apply(msgEvent(3, 'relay', { at: at(0), via: 'x' }));
    expect(q.drain().map((x) => [x.id, x.kind, x.via])).toEqual([
      [eid(1), 'msg.brief', ''],
      [eid(2), 'msg.report', ''],
      [eid(3), 'msg.relay', 'x'],
    ]);
  });

  it('a snapshot replace plays nothing, and neither does what the store already held', () => {
    const store = syncStore();
    store.apply(msgEvent(1, 'brief', { at: at(1) }));
    const q = createHandoffQueue();
    feedHandoffs(store, q, live);
    store.replace(store.getState());
    expect(q.size).toBe(0);
  });

  it('a live event older than 15 s plays nothing (a reconnect catch-up)', () => {
    const { store, q } = setup();
    store.apply(msgEvent(2, 'report', { at: at(300) }));
    store.apply(msgEvent(3, 'report', { at: at(2) }));
    expect(ids(q.drain())).toEqual([eid(3)]);
  });

  it('a replay tick with an old recorded time plays, and a seek plays nothing', () => {
    let seeking = false;
    const { store, q } = setup({ replay: () => true, seeking: () => seeking, now: () => NOW });
    store.apply(msgEvent(1, 'brief', { at: at(86_400 * 5) }));
    expect(ids(q.drain())).toEqual([eid(1)]);
    seeking = true;
    store.applyAll([msgEvent(2, 'brief', { at: at(86_400 * 5) }), msgEvent(3, 'report', { from: 'explore-1', to: 'main', at: at(86_400 * 5) })]);
    expect(q.size).toBe(0);
  });

  it('stops queuing after unsubscribe', () => {
    const { store, q, off } = setup();
    off();
    store.apply(msgEvent(1, 'brief', { at: at(1) }));
    expect(q.size).toBe(0);
  });

  it('skips a message with no sender or receiver', () => {
    const { store, q } = setup();
    store.apply({ ...msgEvent(1, 'brief', { at: at(1) }), payload: { from: '', to: 'a' } });
    expect(q.size).toBe(0);
  });

  describe('start and finish hand-offs', () => {
    it('Start with no paired brief: an agent.spawn plays from its parent, from main when it has none', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.spawn', 'backend-engineer', at(1)));
      store.apply(agentEvent(2, 'agent.spawn', 'qa', at(1), ''));
      store.apply(agentEvent(3, 'agent.spawn', 'child', at(1), 'qa'));
      expect(q.drain().map((x) => [x.kind, x.from, x.to])).toEqual([
        ['start', 'main', 'backend-engineer'],
        ['start', 'main', 'qa'],
        ['start', 'qa', 'child'],
      ]);
    });

    it('never plays for the orchestrator itself', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.spawn', 'main', at(1), ''));
      store.apply(agentEvent(2, 'agent.stop', 'main', at(1), ''));
      expect(q.size).toBe(0);
    });

    it('an agent.stop plays from the agent to the parent its state records', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.spawn', 'qa', at(5), 'lead'));
      q.drain();
      store.apply(agentEvent(2, 'agent.stop', 'qa', at(1), ''));
      expect(q.drain().map((x) => [x.kind, x.from, x.to])).toEqual([['finish', 'qa', 'lead']]);
    });

    it('a failed agent finishes the same way', () => {
      const { store, q } = setup();
      store.apply({ ...agentEvent(1, 'agent.stop', 'qa', at(1)), payload: { exit: 'error' } });
      expect(q.drain().map((x) => [x.kind, x.from, x.to])).toEqual([['finish', 'qa', 'main']]);
    });

    it('Start with a brief: spawn plus brief in either order gives one hand-off, under the brief', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.spawn', 'qa-engineer', at(1)));
      store.apply(msgEvent(2, 'brief', { from: 'main', to: 'qa-engineer', at: at(1), via: 'v' }));
      expect(q.drain().map((x) => [x.id, x.kind, x.via])).toEqual([[eid(2), 'msg.brief', 'v']]);
      store.apply(msgEvent(3, 'brief', { from: 'main', to: 'dev', at: at(1) }));
      store.apply(agentEvent(4, 'agent.spawn', 'dev', at(1)));
      expect(q.drain().map((x) => [x.id, x.kind])).toEqual([[eid(3), 'msg.brief']]);
    });

    it('Finish then report: stop then report within 5 s gives one, under the report', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.stop', 'qa-engineer', at(3)));
      store.apply(msgEvent(2, 'report', { from: 'qa-engineer', to: 'main', at: at(1) }));
      expect(q.drain().map((x) => [x.kind, x.from, x.to])).toEqual([['msg.report', 'qa-engineer', 'main']]);
    });

    it('stop then report 6 s later gives two', () => {
      expect(COALESCE_MS).toBe(5000);
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.stop', 'qa-engineer', at(8)));
      store.apply(msgEvent(2, 'report', { from: 'qa-engineer', to: 'main', at: at(2) }));
      expect(q.drain().map((x) => x.kind)).toEqual(['finish', 'msg.report']);
    });

    it('a start the player holds but has not played takes its brief\'s kind; one that has played does not', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.spawn', 'qa', at(1)));
      const held = q.shift()!;
      held.phase = 'held'; // taken out of the queue, still waiting for its card or its beat
      store.apply(msgEvent(2, 'brief', { from: 'main', to: 'qa', at: at(1), via: 'v' }));
      expect([held.id, held.kind, held.via]).toEqual([eid(2), 'msg.brief', 'v']);
      expect(q.size).toBe(0);
      store.apply(agentEvent(3, 'agent.spawn', 'dev', at(2)));
      const played = q.shift()!;
      played.phase = 'played';
      store.apply(msgEvent(4, 'brief', { from: 'main', to: 'dev', at: at(2) }));
      expect(played.kind).toBe('start');
      expect(q.size).toBe(0);
    });

    it('a message after its twin has played or is playing is dropped; the list still has it', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.spawn', 'qa', at(1)));
      expect(q.shift()?.kind).toBe('start'); // now playing: no longer waiting
      store.apply(msgEvent(2, 'brief', { from: 'main', to: 'qa', at: at(1) }));
      expect(q.size).toBe(0);
      expect(store.getState().messages).toHaveLength(1);
    });

    it('coalesces by recorded time, so a replay of old events coalesces too', () => {
      const { store, q } = setup({ replay: () => true, seeking: () => false });
      const old = Date.UTC(2026, 2, 1);
      store.apply(agentEvent(1, 'agent.spawn', 'qa', old));
      store.apply(msgEvent(2, 'brief', { from: 'main', to: 'qa', at: old + 2000 }));
      expect(q.drain().map((x) => x.kind)).toEqual(['msg.brief']);
    });

    it('the opposite direction and other pairs do not coalesce; two messages of one pair both play', () => {
      const { store, q } = setup();
      store.apply(agentEvent(1, 'agent.spawn', 'qa', at(1)));
      store.apply(msgEvent(2, 'report', { from: 'qa', to: 'main', at: at(1) }));
      store.apply(msgEvent(3, 'brief', { from: 'main', to: 'other', at: at(1) }));
      store.apply(msgEvent(4, 'brief', { from: 'main', to: 'other', at: at(1) }));
      expect(q.drain().map((x) => x.kind)).toEqual(['start', 'msg.report', 'msg.brief', 'msg.brief']);
    });

    it('keeps its coalescing table bounded', () => {
      const { store, q } = setup();
      for (let n = 1; n <= 300; n++) store.apply(agentEvent(n, 'agent.spawn', `a${n}`, at(1) + n * 10_000));
      expect(q.size).toBe(HANDOFF_CAP);
    });
  });

  it('a seek forgets what waited and what was coalesced, so nothing from before the jump plays after it', () => {
    let seeking = false;
    const { store, q, off } = setup({ replay: () => true, seeking: () => seeking });
    store.apply(agentEvent(1, 'agent.spawn', 'qa', at(1)));
    store.apply(msgEvent(2, 'brief', { from: 'main', to: 'x', at: at(1) }));
    expect(q.size).toBe(2);
    seeking = true;
    store.apply(msgEvent(3, 'brief', { from: 'main', to: 'y', at: at(1) }));
    expect(q.size).toBe(0);
    seeking = false;
    // The spawn was shown by the seek; stepping its brief must not be taken for the earlier play's twin.
    q.push({ id: 'z', kind: 'start', from: 'main', to: 'qa', via: '', ts: 0 });
    off.reset();
    expect(q.size).toBe(0);
    store.apply(msgEvent(4, 'brief', { from: 'main', to: 'qa', at: at(1) }));
    expect(q.drain().map((h) => h.kind)).toEqual(['msg.brief']);
  });

  it('Burst of messages: 30 in a burst leave 20 waiting and 10 dropped, and the list holds all 30', () => {
    const { store, q } = setup();
    store.applyAll(Array.from({ length: 30 }, (_, i) => msgEvent(i + 1, 'brief', { at: at(1), to: `a${i}` })));
    expect(q.size).toBe(20);
    expect(q.dropped).toBe(10);
    expect(store.getState().messages).toHaveLength(30);
    expect(q.shift()?.id).toBe(eid(11));
  });
});
