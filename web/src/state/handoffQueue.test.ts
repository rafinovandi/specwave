import { describe, expect, it } from 'vitest';
import { eid, msgEvent, syncStore } from '../test/messages';
import { createHandoffQueue, feedHandoffs, HANDOFF_CAP, type Handoff } from './handoffQueue';

// message-stream › Hand-off animation (task 3.1; FR-43, ARCHITECTURE §12).
const h = (n: number): Handoff => ({ id: eid(n), kind: 'msg.brief', from: 'main', to: 'a', via: '' });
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
});

describe('feedHandoffs', () => {
  const NOW = Date.UTC(2026, 10, 30, 3, 14, 15, 0);
  const at = (secondsAgo: number) => NOW - secondsAgo * 1000;

  it('queues each new message once, oldest first, even when two arrive in one batch', () => {
    const store = syncStore();
    const q = createHandoffQueue();
    feedHandoffs(store, q, { now: () => NOW });
    store.applyAll([msgEvent(1, 'brief', { at: at(1) }), msgEvent(2, 'report', { at: at(1) })]);
    store.apply(msgEvent(3, 'relay', { at: at(0), via: 'x' }));
    expect(q.drain().map((x) => [x.id, x.kind, x.via])).toEqual([
      [eid(1), 'msg.brief', ''],
      [eid(2), 'msg.report', ''],
      [eid(3), 'msg.relay', 'x'],
    ]);
  });

  it('does not queue what the store already held, or a snapshot of history', () => {
    const store = syncStore();
    store.apply(msgEvent(1, 'brief', { at: at(1) }));
    const q = createHandoffQueue();
    feedHandoffs(store, q, { now: () => NOW });
    store.apply(msgEvent(2, 'report', { at: at(300) })); // new id, old time: history
    store.apply(msgEvent(3, 'report', { at: at(2) }));
    expect(ids(q.drain())).toEqual([eid(3)]);
  });

  it('skips an id at or before the newest it has seen (a re-fetched snapshot)', () => {
    const store = syncStore();
    const q = createHandoffQueue();
    feedHandoffs(store, q, { now: () => NOW });
    store.apply(msgEvent(5, 'brief', { at: at(1) }));
    store.replace(store.getState());
    expect(ids(q.drain())).toEqual([eid(5)]);
  });

  it('stops queuing after unsubscribe', () => {
    const store = syncStore();
    const q = createHandoffQueue();
    const off = feedHandoffs(store, q, { now: () => NOW });
    off();
    store.apply(msgEvent(1, 'brief', { at: at(1) }));
    expect(q.size).toBe(0);
  });
});
