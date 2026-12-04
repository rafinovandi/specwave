import { afterEach, describe, expect, it, vi } from 'vitest';
import { FakeServer, frame } from './fake-server';
import { clearToken } from './token';
import { createStore, fold, type Store } from './store';
import { startLive, type Live } from './stream';
import type { Connection, CrewEvent } from './types';

// dashboard-live-state › Initial snapshot then live events, Resume after a
// dropped connection (tasks 3.2, 3.3; FR-83, G3, SEC-02, NFR-01): the stream
// client against a fake server. The real /v1/state and /v1/stream routes
// (add-state-stream-api) are checked by seam.test.ts and the Playwright run
// of web/e2e/specs/add-ui-live-state.spec.ts.

let seq = 0;
function ev(kind: string, agent: string, payload?: unknown): CrewEvent {
  seq += 1;
  return {
    v: 0,
    id: `01JDK3W8Q2M7X4T9B6N5J${seq.toString(32).toUpperCase().padStart(5, '0')}`,
    ts: `2026-11-30T12:00:00.${String(seq % 1000).padStart(3, '0')}Z`,
    harness: 'claude-code',
    session_id: 's1',
    agent: { id: agent },
    kind,
    ...(payload === undefined ? {} : { payload }),
  };
}

const wire = (s: unknown): unknown => JSON.parse(JSON.stringify(s));

interface Rig {
  server: FakeServer;
  store: Store;
  states: Connection[];
  delays: number[];
  live: Live;
}

const running: Live[] = [];
afterEach(() => {
  for (const l of running.splice(0)) l.stop();
  clearToken();
});

/** Starts a client on a fresh fake server with short retries; no timer waits for real time. */
function rig(setup: (server: FakeServer) => void = () => undefined, extra: Partial<Parameters<typeof startLive>[0]> = {}): Rig {
  const server = new FakeServer();
  setup(server);
  const store = extra.store ?? createStore({ schedule: (cb) => queueMicrotask(cb) });
  const states: Connection[] = [];
  const delays: number[] = [];
  const live = startLive({
    store,
    token: server.token,
    fetch: server.fetch,
    onConnection: (c) => states.push(c),
    sleep: (ms) => {
      delays.push(ms);
      return new Promise((r) => setTimeout(r, 1));
    },
    ...extra,
  });
  running.push(live);
  return { server, store, states, delays, live };
}

const last = (r: Rig): Connection => r.states[r.states.length - 1] ?? { state: 'loading', reason: '' };
const connected = (r: Rig) => vi.waitFor(() => expect(last(r).state).toBe('connected'));
const cursorIs = (r: Rig, id: string) => vi.waitFor(() => expect(r.store.getState().cursor).toBe(id));

describe('snapshot, then the stream after its cursor (FR-83, G3)', () => {
  it('loads /v1/state, then streams with Last-Event-ID set to the snapshot cursor, bearer token on both', async () => {
    const e = [ev('session.start', 'main'), ev('agent.spawn', 'a1'), ev('tool.pre', 'a1', { summary: 'x' })];
    const r = rig((s) => s.append(...e));
    await connected(r);
    expect(r.server.calls.map((c) => [c.path, c.lastEventId])).toEqual([
      ['/v1/state', null],
      ['/v1/stream', e[2]!.id],
    ]);
    expect(r.server.calls.every((c) => c.authorization === 'Bearer tok-test')).toBe(true);
    // Every request goes out without ambient credentials (SEC-02): the snapshot and the stream.
    expect(r.server.calls.map((c) => c.credentials)).toEqual(['omit', 'omit']);
    expect(wire(r.store.getState())).toEqual(r.server.snapshot());
  });

  it('applies events published after it connects, once each', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    const more = [ev('agent.spawn', 'a1'), ev('msg.brief', 'a1', { text: 'hi' }), ev('tool.pre', 'a1', { summary: 'y' })];
    r.server.publish(...more);
    await cursorIs(r, more[2]!.id);
    expect(r.store.getState().messages).toHaveLength(1);
    expect(r.store.getState().agents['a1']!.runs).toBe(1);
    expect(wire(r.store.getState())).toEqual(r.server.snapshot());
  });

  it('ignores events at or before the snapshot cursor, so none is applied twice', async () => {
    const e = [ev('agent.spawn', 'a1'), ev('msg.brief', 'a1', { text: 'once' }), ev('msg.report', 'a1', { text: 'twice?' })];
    const r = rig((s) => s.append(...e));
    await connected(r);
    // A server that also sent the logged events again, then a new one.
    r.server.send(e.map(frame).join(''));
    const next = ev('msg.followup', 'a1', { text: 'new' });
    r.server.publish(next);
    await cursorIs(r, next.id);
    expect(r.store.getState().messages.map((m) => m.text)).toEqual(['once', 'twice?', 'new']);
    expect(r.store.getState().agents['a1']!.runs).toBe(1);
    expect(r.server.stateCalls).toBe(1);
  });

  it('shows loading, then connected', async () => {
    const r = rig();
    await connected(r);
    expect(r.states.map((s) => s.state)).toEqual(['loading', 'connected']);
  });

  it('skips a damaged frame and a frame without id and kind', async () => {
    const r = rig();
    await connected(r);
    const good = ev('agent.spawn', 'a1');
    r.server.send('event: crew\ndata: {not json\n\nevent: crew\ndata: {"x":1}\n\n: ping\n\n');
    r.server.publish(good);
    await cursorIs(r, good.id);
    expect(Object.keys(r.store.getState().agents)).toEqual(['a1']);
  });
});

describe('resume after a dropped connection (FR-83)', () => {
  it('reconnects with Last-Event-ID and takes the missed events, without fetching /v1/state again', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    const seen = ev('agent.spawn', 'a1');
    r.server.publish(seen);
    await cursorIs(r, seen.id);

    r.server.dropStreams();
    const missed = [ev('tool.pre', 'a1', { summary: 'while away' }), ev('msg.brief', 'a1', { text: 'also missed' })];
    r.server.append(...missed);
    await vi.waitFor(() => expect(r.server.streamCalls).toBe(2));
    await cursorIs(r, missed[1]!.id);

    const resumed = r.server.calls.filter((c) => c.path === '/v1/stream')[1]!;
    expect(resumed.lastEventId).toBe(seen.id);
    expect(r.server.stateCalls).toBe(1);
    expect(wire(r.store.getState())).toEqual(r.server.snapshot());
    expect(r.states.map((s) => s.state)).toContain('reconnecting');
    expect(last(r).state).toBe('connected');
  });

  it('survives a server restart: reconnects and matches /v1/state afterwards', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main'), ev('agent.spawn', 'a1')));
    await connected(r);
    r.server.goDown();
    await vi.waitFor(() => expect(last(r).state).not.toBe('connected'));
    const during = [ev('tool.pre', 'a1', { summary: 'during restart' }), ev('agent.stop', 'a1', { exit: 'completed' })];
    r.server.append(...during);
    r.server.up = true;
    await cursorIs(r, during[1]!.id);
    await connected(r);
    expect(wire(r.store.getState())).toEqual(r.server.snapshot());
    expect(wire(r.store.getState())).toEqual(wire(fold(r.server.log)));
  });

  it('fetches a fresh snapshot when the server cannot continue from the cursor', async () => {
    // The log is replaced (a store reset) by one whose events are older than the client's cursor.
    const fresh = [ev('session.start', 'main'), ev('agent.spawn', 'b1'), ev('agent.spawn', 'b2')];
    const r = rig((s) => {
      s.replayAllWhenUnknown = true;
      s.append(ev('session.start', 'main'), ev('agent.spawn', 'a1'));
    });
    await connected(r);
    // The old cursor is no longer in the log, so the server replays the whole session from its start.
    r.server.log.length = 0;
    r.server.append(...fresh);
    r.server.dropStreams();
    await vi.waitFor(() => expect(r.server.stateCalls).toBe(2));
    await cursorIs(r, fresh[2]!.id);
    await connected(r);
    expect(Object.keys(r.store.getState().agents).sort()).toEqual(['b1', 'b2', 'main']);
    expect(wire(r.store.getState())).toEqual(r.server.snapshot());
    expect(r.states.map((s) => s.state)).toContain('resyncing');
  });

  it('fetches a fresh snapshot when the server sends a resync event', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    r.server.append(ev('agent.spawn', 'a1'), ev('agent.spawn', 'a2'));
    r.server.send('event: resync\ndata: {}\n\n');
    await vi.waitFor(() => expect(r.server.stateCalls).toBe(2));
    await vi.waitFor(() => expect(Object.keys(r.store.getState().agents).sort()).toEqual(['a1', 'a2', 'main']));
    await connected(r);
    expect(wire(r.store.getState())).toEqual(r.server.snapshot());
  });

  it.each(['behind', 'unknown_id', 'session'])('takes a fresh snapshot on `resync` with reason %s, without an id line', async (reason) => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    r.server.append(ev('agent.spawn', 'a1'));
    r.server.send(`event: resync\ndata: {"reason":"${reason}"}\n\n`);
    await vi.waitFor(() => expect(r.server.stateCalls).toBe(2));
    await vi.waitFor(() => expect(Object.keys(r.store.getState().agents).sort()).toEqual(['a1', 'main']));
    expect(wire(r.store.getState())).toEqual(r.server.snapshot());
  });

  it('goes live without a snapshot when the server holds the cursor only in memory (no replay, no resync)', async () => {
    // A degraded store: the server answers an id its log does not hold with a live stream and no replay
    // (user decision 2026-12-01, ARCHITECTURE §8). Nothing is missed, so no snapshot is fetched.
    const r = rig((s) => {
      s.replayAllWhenUnknown = false;
      s.append(ev('session.start', 'main'), ev('agent.spawn', 'a1'));
    });
    await connected(r);
    const cursor = r.store.getState().cursor;
    r.server.log.pop(); // the cursor event is no longer in the log the stream reads
    r.server.dropStreams();
    await vi.waitFor(() => expect(r.server.streamCalls).toBe(2));
    expect(r.server.calls.filter((c) => c.path === '/v1/stream')[1]?.lastEventId).toBe(cursor);
    await connected(r);
    const next = ev('agent.spawn', 'a2');
    r.server.publish(next);
    await cursorIs(r, next.id);
    expect(r.server.stateCalls).toBe(1);
    expect(r.states.map((s) => s.state)).not.toContain('resyncing');
    expect(Object.keys(r.store.getState().agents).sort()).toEqual(['a1', 'a2', 'main']);
  });

  it('drops a stream that goes silent past the idle limit and reconnects', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')), { idleMs: 30 });
    await connected(r);
    await vi.waitFor(() => expect(r.server.streamCalls).toBeGreaterThanOrEqual(2));
    expect(r.states.map((s) => s.state)).toContain('reconnecting');
  });
});

describe('ending a read', () => {
  // Node 20's fetch reaches the caller's AbortSignal through a WeakRef, so after a garbage
  // collection aborting does not end a read in progress. A fetch that ignores the signal stands
  // in for that: stop() and the idle drop must end the read by cancelling the reader.
  function deaf(server: FakeServer): { fetch: typeof fetch; cancelled: () => number } {
    let cancelled = 0;
    const fetchIgnoringAbort = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      if (!String(input).endsWith('/v1/stream')) return server.fetch(input, init);
      const body = new ReadableStream<Uint8Array>({
        start: (c) => c.enqueue(new TextEncoder().encode(': ping\n\n')),
        pull: () => new Promise<void>(() => undefined),
        cancel: () => {
          cancelled += 1;
        },
      });
      return Promise.resolve(new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } }));
    };
    return { fetch: fetchIgnoringAbort as typeof fetch, cancelled: () => cancelled };
  }

  it('stop() ends a read that the fetch would not abort', async () => {
    const server = new FakeServer();
    const d = deaf(server);
    const states: Connection[] = [];
    const live = startLive({ store: createStore({ schedule: (cb) => queueMicrotask(cb) }), token: server.token, fetch: d.fetch, onConnection: (c) => states.push(c), idleMs: 1e9 });
    running.push(live);
    await vi.waitFor(() => expect(states.map((s) => s.state)).toContain('connected'));
    live.stop();
    await Promise.race([live.done, new Promise((_, rej) => setTimeout(() => rej(new Error('done did not resolve after stop()')), 2000))]);
    expect(d.cancelled()).toBe(1);
  });

  it('the idle drop ends a read that the fetch would not abort, and reconnects', async () => {
    const server = new FakeServer();
    const d = deaf(server);
    const live = startLive({
      store: createStore({ schedule: (cb) => queueMicrotask(cb) }),
      token: server.token,
      fetch: d.fetch,
      onConnection: () => undefined,
      idleMs: 30,
      sleep: () => new Promise((r) => setTimeout(r, 1)),
    });
    running.push(live);
    await vi.waitFor(() => expect(d.cancelled()).toBeGreaterThanOrEqual(2));
  });
});

describe('connection state and backoff (FR-83)', () => {
  it('doubles the delay from 500 ms up to 10 s, and goes offline after 3 failures in a row', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    r.server.goDown();
    await vi.waitFor(() => expect(r.delays.length).toBeGreaterThanOrEqual(7));
    expect(r.delays.slice(0, 7)).toEqual([500, 1000, 2000, 4000, 8000, 10_000, 10_000]);
    const names = r.states.map((s) => s.state);
    expect(names.slice(0, 5)).toEqual(['loading', 'connected', 'reconnecting', 'reconnecting', 'offline']);
    expect(last(r)).toEqual({ state: 'offline', reason: 'failures' });
    // It stays offline while retrying: no flapping for a screen reader.
    expect(names.filter((n) => n === 'reconnecting')).toHaveLength(2);
  });

  it('comes back from offline without a reload once the server returns', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    r.server.goDown();
    await vi.waitFor(() => expect(last(r).state).toBe('offline'));
    const missed = ev('agent.spawn', 'a1');
    r.server.append(missed);
    r.server.up = true;
    await connected(r);
    await cursorIs(r, missed.id);
  });

  it('keeps retrying when the first snapshot fails, and loads it when the server appears', async () => {
    const r = rig((s) => {
      s.append(ev('session.start', 'main'));
      s.up = false;
    });
    await vi.waitFor(() => expect(['reconnecting', 'offline']).toContain(last(r).state));
    expect(r.store.getState().session.id).toBe('');
    r.server.up = true;
    await connected(r);
    expect(r.store.getState().session.id).toBe('s1');
  });

  it('a stream that opens and closes at once still counts as failing', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    for (let i = 0; i < 4; i++) {
      r.server.dropStreams();
      await vi.waitFor(() => expect(r.server.streamCalls).toBeGreaterThan(i + 1));
    }
    expect(r.delays.slice(0, 3)).toEqual([500, 1000, 2000]);
  });

  it('goes offline for good on 401, with the reason, and does not retry', async () => {
    const r = rig(undefined, { token: 'a-different-token' });
    await r.live.done;
    expect(last(r)).toEqual({ state: 'offline', reason: 'unauthorized' });
    expect(r.server.calls).toHaveLength(1);
    expect(r.delays).toEqual([]);
  });

  it('goes offline for good on 403 from the Host/Origin guard', async () => {
    const states: Connection[] = [];
    const refuse = () => Promise.resolve({ ok: false, status: 403, headers: new Headers(), body: null } as unknown as Response);
    const live = startLive({ store: createStore(), token: 'x', fetch: refuse, onConnection: (c) => states.push(c) });
    await live.done;
    expect(states.at(-1)).toEqual({ state: 'offline', reason: 'forbidden' });
  });

  it('treats a stream route that answers 404 as a failure to retry', async () => {
    const r = rig((s) => {
      s.streamStatus = 404;
    });
    await vi.waitFor(() => expect(r.delays.length).toBeGreaterThanOrEqual(3));
    expect(last(r).state).toBe('offline');
    expect(r.store.getState().session.id).toBe(''); // the snapshot loaded (empty), the stream never did
  });

  it('stop() ends the loop and stops reporting', async () => {
    const r = rig((s) => s.append(ev('session.start', 'main')));
    await connected(r);
    r.live.stop();
    await r.live.done;
    const n = r.states.length;
    r.server.goDown();
    await new Promise((res) => setTimeout(res, 20));
    expect(r.states).toHaveLength(n);
    expect(r.server.openStreams).toBe(0);
  });
});

describe('token handling (SEC-02)', () => {
  it('never puts the token in a URL, storage, a cookie, or the console', async () => {
    const setItem = vi.spyOn(Storage.prototype, 'setItem');
    const logs = [vi.spyOn(console, 'log'), vi.spyOn(console, 'warn'), vi.spyOn(console, 'error'), vi.spyOn(console, 'info'), vi.spyOn(console, 'debug')];
    const urls: string[] = [];
    const server = new FakeServer();
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const states: Connection[] = [];
    const live = startLive({
      store,
      token: server.token,
      fetch: (input, init) => {
        urls.push(String(input));
        return server.fetch(input, init);
      },
      onConnection: (c) => states.push(c),
    });
    running.push(live);
    await vi.waitFor(() => expect(states.at(-1)?.state).toBe('connected'));
    server.publish(ev('agent.spawn', 'a1'));
    server.goDown();
    await vi.waitFor(() => expect(states.map((s) => s.state)).toContain('reconnecting'));
    expect(urls.length).toBeGreaterThanOrEqual(2);
    expect(urls.some((u) => u.includes(server.token) || u.includes('token'))).toBe(false);
    expect(setItem).not.toHaveBeenCalled();
    for (const key of Object.keys(localStorage)) expect(localStorage.getItem(key)).not.toContain(server.token);
    expect(JSON.stringify({ ...sessionStorage })).not.toContain(server.token);
    expect(document.cookie).not.toContain(server.token);
    for (const spy of logs) expect(spy).not.toHaveBeenCalled();
  });
});

describe('batching and latency (NFR-01, task 3.4)', () => {
  it('one chunk of many events makes one notification', async () => {
    const frames: Array<() => void> = [];
    const r = rig(undefined, { store: createStore({ schedule: (cb) => frames.push(cb) }) });
    await vi.waitFor(() => expect(last(r).state).toBe('connected'));
    while (frames.length > 0) frames.shift()!(); // the snapshot's own notification
    const seen = vi.fn();
    r.store.subscribe(seen);
    const events = Array.from({ length: 50 }, () => ev('tool.pre', 'a1', { summary: 's' }));
    r.server.send(events.map(frame).join(''));
    await cursorIs(r, events[49]!.id);
    expect(frames).toHaveLength(1);
    frames.shift()!();
    expect(seen).toHaveBeenCalledTimes(1);
  });

  it('shows every event of a 200 events/s burst within one second of its publish time', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date', 'performance'] });
    try {
      const server = new FakeServer();
      // The store notifies on a 16 ms frame, as requestAnimationFrame does at 60 Hz.
      const store = createStore({ schedule: (cb) => void setTimeout(cb, 16) });
      const states: Connection[] = [];
      const live = startLive({ store, token: server.token, fetch: server.fetch, onConnection: (c) => states.push(c), idleMs: 1e9 });
      running.push(live);
      await vi.advanceTimersByTimeAsync(10);
      expect(states.at(-1)?.state).toBe('connected');

      const published = new Map<string, number>(); // event id -> publish time
      const rendered = new Map<string, number>(); // event id -> first time a render could show it
      let lastSeen = '';
      const events = Array.from({ length: 200 }, () => ev('msg.brief', 'a1', { text: 'burst' }));
      store.subscribe((s) => {
        for (const m of s.messages) if (!rendered.has(m.id)) rendered.set(m.id, Date.now());
        lastSeen = s.cursor;
      });
      for (const e of events) {
        published.set(e.id, Date.now());
        server.publish(e);
        await vi.advanceTimersByTimeAsync(5); // 200 events in one second
      }
      await vi.advanceTimersByTimeAsync(50);
      expect(lastSeen).toBe(events[199]!.id);
      expect(store.getState().messages).toHaveLength(200);
      const worst = Math.max(...events.map((e) => (rendered.get(e.id) ?? Infinity) - (published.get(e.id) ?? 0)));
      expect(worst).toBeLessThan(1000);
      expect(worst).toBeLessThanOrEqual(40); // in practice one frame
    } finally {
      vi.useRealTimers();
    }
  });
});
