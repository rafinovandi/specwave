import { describe, expect, it, vi } from 'vitest';
import { createObservable } from './observable';
import { createStore } from './store';
import {
  MAX_NOTE,
  noteBody,
  noteLength,
  notePauseEvent,
  pauseKey,
  rebuildPauseNotices,
  dismissPauseNotice,
  pauseAgent,
  pauseLifted,
  postNote,
  resumeAgent,
  steerFlag,
  trackPauseNotices,
  withdrawNote,
} from './steer';
import type { CrewEvent } from './types';

// steer-composer: the calls and notices behind the composer (FR-67, FR-6A, FR-6C, SEC-02, SEC-11).
const TOKEN = 'tok-for-tests';

function reply(status: number, body?: unknown): typeof fetch {
  return vi.fn(async () => new Response(body === undefined ? null : JSON.stringify(body), { status })) as unknown as typeof fetch;
}
const lastCall = (f: typeof fetch): { url: string; init: RequestInit } => {
  const [url, init] = (f as unknown as { mock: { calls: [string, RequestInit][] } }).mock.calls[0]!;
  return { url, init };
};

describe('steer requests', () => {
  it('FR-67: posts exactly the typed text, with the token in the header and never in the URL', async () => {
    const f = reply(201, { note_id: 'n1' });
    const text = '  Use the scratch database, not staging.\n<b>x</b> \u{1F600}  ';
    const r = await postNote('ag 1', text, { fetch: f, token: TOKEN, session: 's/1' });
    expect(r).toEqual({ kind: 'ok', noteId: 'n1' });
    const { url, init } = lastCall(f);
    expect(url).toBe('/v1/agents/ag%201/notes?session=s%2F1');
    expect(url).not.toContain(TOKEN);
    expect(init.method).toBe('POST');
    expect((init.headers as Record<string, string>).Authorization).toBe(`Bearer ${TOKEN}`);
    expect(JSON.parse(init.body as string)).toEqual({ text });
    expect(init.body).toBe(noteBody(text));
    expect(init.credentials).toBe('omit');
  });

  it('without a session the selector is left out', async () => {
    const f = reply(201, { note_id: 'n1' });
    await postNote('ag1', 'x', { fetch: f, token: TOKEN });
    expect(lastCall(f).url).toBe('/v1/agents/ag1/notes');
  });

  it('SEC-02: with no token nothing is sent', async () => {
    const f = reply(201);
    expect(await postNote('ag1', 'x', { fetch: f, token: null })).toEqual({ kind: 'unauthorized' });
    expect(await pauseAgent('ag1', { fetch: f, token: '' })).toEqual({ kind: 'unauthorized' });
    expect(f).not.toHaveBeenCalled();
  });

  it('withdraws with DELETE on the note, and pauses and resumes with PUT and DELETE', async () => {
    const f1 = reply(204);
    expect(await withdrawNote('ag1', 'n/1', { fetch: f1, token: TOKEN })).toEqual({ kind: 'ok' });
    expect(lastCall(f1).url).toBe('/v1/agents/ag1/notes/n%2F1');
    expect(lastCall(f1).init.method).toBe('DELETE');
    expect(lastCall(f1).init.body).toBeUndefined();
    const f2 = reply(204);
    await pauseAgent('ag1', { fetch: f2, token: TOKEN });
    expect([lastCall(f2).url, lastCall(f2).init.method]).toEqual(['/v1/agents/ag1/pause', 'PUT']);
    const f3 = reply(204);
    await resumeAgent('ag1', { fetch: f3, token: TOKEN });
    expect([lastCall(f3).url, lastCall(f3).init.method]).toEqual(['/v1/agents/ag1/pause', 'DELETE']);
  });

  it('maps the answers: 403 steering_disabled, 401, 409 and 503 with their codes, and a network failure', async () => {
    const o = { token: TOKEN };
    expect(await postNote('a', 'x', { ...o, fetch: reply(403, { error: 'steering_disabled' }) })).toEqual({ kind: 'disabled' });
    // A 403 from the Host/Origin guard is not "steering is off".
    expect(await postNote('a', 'x', { ...o, fetch: reply(403, { error: 'forbidden' }) })).toEqual({ kind: 'unauthorized' });
    expect(await postNote('a', 'x', { ...o, fetch: reply(401) })).toEqual({ kind: 'unauthorized' });
    expect(await withdrawNote('a', 'n', { ...o, fetch: reply(409, { error: 'not_queued' }) })).toEqual({ kind: 'refused', status: 409, code: 'not_queued' });
    expect(await postNote('a', 'x', { ...o, fetch: reply(409, { error: 'queue_full' }) })).toEqual({ kind: 'refused', status: 409, code: 'queue_full' });
    expect(await postNote('a', 'x', { ...o, fetch: reply(503, { error: 'busy' }) })).toEqual({ kind: 'refused', status: 503, code: 'busy' });
    expect(await postNote('a', 'x', { ...o, fetch: reply(409, { error: 'something_new' }) })).toEqual({ kind: 'refused', status: 409, code: '' });
    expect(await postNote('a', 'x', { ...o, fetch: reply(500) })).toEqual({ kind: 'error' });
    const down = vi.fn(async () => {
      throw new TypeError('network');
    }) as unknown as typeof fetch;
    expect(await postNote('a', 'x', { ...o, fetch: down })).toEqual({ kind: 'error' });
  });
});

describe('note length and flags', () => {
  it('counts Unicode code points, as the server does', () => {
    expect(noteLength('\u{1F600}'.repeat(MAX_NOTE))).toBe(MAX_NOTE);
    expect('\u{1F600}'.repeat(MAX_NOTE).length).toBe(2 * MAX_NOTE);
    expect(noteLength('')).toBe(0);
  });

  it('reads settings.interaction.steer, and null for anything else', () => {
    expect(steerFlag({ ui: { language: '' }, interaction: { steer: true } })).toBe(true);
    expect(steerFlag({ interaction: { steer: false } })).toBe(false);
    for (const bad of [undefined, null, {}, { interaction: null }, { interaction: { steer: 'yes' } }, 'x']) expect(steerFlag(bad)).toBeNull();
  });
});

const ev = (kind: string, agent: string, payload?: unknown): CrewEvent => ({ id: '01JDK3W8Q2M7X4T9B6N5H00001', kind, agent: { id: agent }, ...(payload === undefined ? {} : { payload }) });

/** The set key of an event built by `ev` (it has no session id). */
const k = (agent: string): string => pauseKey('', agent);

describe('pause notices (FR-6C)', () => {
  it('an agent.resume with reason expired marks the agent; a user resume or a new pause does not', () => {
    const lifted = createObservable<ReadonlySet<string>>(new Set());
    notePauseEvent(ev('agent.resume', 'ag1', { reason: 'user' }), lifted);
    expect([...lifted.get()]).toEqual([]);
    notePauseEvent(ev('agent.resume', 'ag1', { reason: 'expired' }), lifted);
    expect([...lifted.get()]).toEqual([k('ag1')]);
    notePauseEvent(ev('agent.resume', 'ag2', { reason: 'expired' }), lifted);
    expect([...lifted.get()].sort()).toEqual([k('ag1'), k('ag2')]);
    notePauseEvent(ev('agent.pause', 'ag1', { reason: 'user' }), lifted);
    expect([...lifted.get()]).toEqual([k('ag2')]);
    notePauseEvent(ev('tool.pre', 'ag2'), lifted);
    notePauseEvent({ id: 'x', kind: 'agent.resume', payload: { reason: 'expired' } }, lifted); // no agent id
    expect([...lifted.get()]).toEqual([k('ag2')]);
  });

  it('keys the notice by session and agent: main of another session is not marked (D2)', () => {
    const lifted = createObservable<ReadonlySet<string>>(new Set());
    notePauseEvent({ ...ev('agent.resume', 'main', { reason: 'expired' }), session_id: 's1' }, lifted);
    expect(lifted.get().has(pauseKey('s1', 'main'))).toBe(true);
    expect(lifted.get().has(pauseKey('s2', 'main'))).toBe(false);
    dismissPauseNotice('s2', 'main', lifted);
    expect(lifted.get().size).toBe(1);
    dismissPauseNotice('s1', 'main', lifted);
    expect(lifted.get().size).toBe(0);
  });

  it('rebuildPauseNotices sets the notices to those of the events shown, and an empty list clears them', () => {
    const lifted = createObservable<ReadonlySet<string>>(new Set());
    const events = [ev('agent.pause', 'a', { reason: 'user' }), ev('agent.resume', 'a', { reason: 'expired' }), ev('agent.resume', 'b', { reason: 'user' })];
    rebuildPauseNotices(events, lifted);
    expect([...lifted.get()]).toEqual([k('a')]);
    rebuildPauseNotices(events.slice(0, 1), lifted);
    expect([...lifted.get()]).toEqual([]);
    rebuildPauseNotices(events, lifted);
    rebuildPauseNotices([], lifted);
    expect(lifted.get().size).toBe(0);
  });

  it('reads the reason from the store as events arrive, one by one or in a batch, and stops when asked', () => {
    const store = createStore({ schedule: (cb) => cb() });
    const lifted = createObservable<ReadonlySet<string>>(new Set());
    const stop = trackPauseNotices(store, lifted);
    store.apply(ev('agent.resume', 'a', { reason: 'expired' }));
    store.applyAll([ev('agent.resume', 'b', { reason: 'expired' })]);
    expect([...lifted.get()].sort()).toEqual([k('a'), k('b')]);
    stop();
    store.apply(ev('agent.resume', 'c', { reason: 'expired' }));
    expect(lifted.get().has(k('c'))).toBe(false);
    expect(pauseLifted.get().size).toBe(0); // the default set is untouched
  });
});

describe('Store.observe', () => {
  it('sees each event of apply and applyAll in order, but not a replace, and an observer error does not stop the fold', () => {
    const errors: unknown[] = [];
    const store = createStore({ schedule: (cb) => cb(), onError: (e) => errors.push(e) });
    const seen: string[] = [];
    store.observe(() => {
      throw new Error('boom');
    });
    const off = store.observe((e) => seen.push(e.kind));
    store.apply(ev('session.start', 'main'));
    store.applyAll(new Set([ev('tool.pre', 'main'), ev('tool.post', 'main')]));
    store.replace(store.getState());
    expect(seen).toEqual(['session.start', 'tool.pre', 'tool.post']);
    expect(errors.length).toBe(3);
    expect(Object.keys(store.getState().agents)).toEqual(['main']);
    off();
    store.apply(ev('tool.pre', 'main'));
    expect(seen.length).toBe(3);
  });
});
