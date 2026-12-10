import { afterEach, describe, expect, it, vi } from 'vitest';
import { FakeServer } from './fake-server';

// dashboard-live-state › Page opened without a token, Token not persisted
// (SEC-02, FR-83): the dashboard's start path in live.ts, which main.tsx runs
// once at load. Each test imports a fresh copy, since live.ts and token.ts
// hold module state (the started driver, the token in memory).
async function freshLive() {
  vi.resetModules();
  return import('./live');
}

/** A token made at run time; no secret-shaped literal in the source. */
const runtimeToken = (): string => `t-${Math.random().toString(36).slice(2)}-${Date.now().toString(36)}`;

afterEach(() => {
  vi.unstubAllGlobals();
  window.history.replaceState(null, '', '/');
});

describe('startDashboardLive (SEC-02, FR-83)', () => {
  it('makes no request for session data without a token, and shows offline with the no-token reason', async () => {
    window.history.replaceState(null, '', '/');
    const fetchSpy = vi.fn(() => new Promise<Response>(() => undefined));
    vi.stubGlobal('fetch', fetchSpy);
    const { startDashboardLive, connection } = await freshLive();
    startDashboardLive();
    expect(connection.get()).toEqual({ state: 'offline', reason: 'no-token' });
    await new Promise((r) => setTimeout(r, 20));
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('with a token in the fragment, removes it from the address bar and sends it only as a bearer header', async () => {
    const token = runtimeToken();
    window.history.replaceState(null, '', `/#token=${token}`);
    const fetchSpy = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => new Promise<Response>(() => undefined)); // the snapshot never answers
    vi.stubGlobal('fetch', fetchSpy);
    const { startDashboardLive, connection } = await freshLive();
    startDashboardLive();
    expect(window.location.hash).toBe('');
    expect(window.location.href).not.toContain(token);
    expect(connection.get().state).toBe('loading');
    await vi.waitFor(() => expect(fetchSpy).toHaveBeenCalledTimes(1));
    const [input, init] = fetchSpy.mock.calls[0]!;
    expect(String(input)).toBe('/v1/state');
    expect(new Headers(init?.headers).get('authorization')).toBe(`Bearer ${token}`);
    expect(init?.credentials).toBe('omit');
    startDashboardLive(); // a second start is ignored
    expect(fetchSpy).toHaveBeenCalledTimes(1);
  });
});

// message-stream › Hand-off animation, command-panel › Latest prompt shown as text (tasks 2.4, 4.1): live.ts starts the
// hand-off feed and the prompt tracker once, for the live, replay, and export drivers, whichever view is mounted.
describe('the observers live.ts starts at load', () => {
  const at = (n: number) => `01HZZZZZZZZZZZZZZZZZZZZZ${String(n).padStart(2, '0')}`;
  const brief = { id: at(1), ts: new Date().toISOString(), kind: 'msg.brief', agent: { id: 'main' }, payload: { from: 'main', to: 'qa', text: 'go' } };

  it('feeds exactly one hand-off per message, and one latest prompt', async () => {
    const { liveStore, onReplaySeek } = await freshLive();
    const { handoffs } = await import('./handoffQueue');
    const { latestPrompt } = await import('./command');
    liveStore.apply(brief);
    expect(handoffs.size).toBe(1);
    expect(handoffs.drain().map((h) => [h.kind, h.from, h.to])).toEqual([['msg.brief', 'main', 'qa']]);
    liveStore.apply({ id: at(2), ts: new Date().toISOString(), session_id: 's', kind: 'note', agent: { id: 'main' }, payload: { type: 'user_prompt', prompt: 'hello', prompt_len: 5 } });
    expect(latestPrompt.get()).toMatchObject({ text: 'hello', fresh: true });
    // A replay seek rebuilds the prompt as history.
    onReplaySeek([]);
    expect(latestPrompt.get()).toBeNull();
  });

  it('plays nothing for a snapshot replace', async () => {
    const { liveStore } = await freshLive();
    const { handoffs } = await import('./handoffQueue');
    const { fold } = await import('./store');
    liveStore.replace(fold([brief]));
    expect(handoffs.size).toBe(0);
  });
});

// session-replay › Approval card in a replay (FR-72, SEC-07, task 3.2 hand-off):
// replayActive is true from the moment the page knows it is a replay, also for
// a replay link that carries no token.
describe('startDashboardReplay (FR-72)', () => {
  it('marks the dashboard read-only for a replay link without a token, and shows offline with the no-token reason', async () => {
    window.history.replaceState(null, '', '/#replay=2');
    const fetchSpy = vi.fn(() => new Promise<Response>(() => undefined));
    vi.stubGlobal('fetch', fetchSpy);
    const { startDashboardReplay, connection } = await freshLive();
    const replay = await import('./replay');
    expect(replay.replayActive.get()).toBe(false);
    expect(startDashboardReplay()).toBe(true);
    expect(replay.replayActive.get()).toBe(true);
    expect(connection.get()).toEqual({ state: 'offline', reason: 'no-token' });
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('leaves an ordinary link alone', async () => {
    window.history.replaceState(null, '', '/#token=x');
    const { startDashboardReplay } = await freshLive();
    const replay = await import('./replay');
    expect(startDashboardReplay()).toBe(false);
    expect(replay.replayActive.get()).toBe(false);
  });
});

// dashboard-live-state › Rejected token dropped (SEC-02, FR-83): a token the
// server answered 401 or 403 leaves memory when the indicator goes offline, so
// a later approval, note, or pause makes no request. A server that is only
// down does not drop it, since the same token works again when it returns.
describe('a rejected token is dropped (SEC-02, FR-83)', () => {
  const answer = (status: number) => new Response(JSON.stringify({ error: 'x' }), { status, headers: { 'Content-Type': 'application/json' } });

  /** After the dashboard shows offline, the actions read the token from memory: none may send a request. */
  async function actionsSendNothing(fetchSpy: ReturnType<typeof vi.fn>, token: string): Promise<void> {
    const { currentToken } = await import('./token');
    expect(currentToken()).toBeNull();
    const before = fetchSpy.mock.calls.length;
    const { postDecision } = await import('./approval');
    const { postNote, pauseAgent } = await import('./steer');
    expect(await postDecision('req1', 'allow')).toEqual({ kind: 'unauthorized' });
    expect(await postNote('ag1', 'hello')).toEqual({ kind: 'unauthorized' });
    expect(await pauseAgent('ag1')).toEqual({ kind: 'unauthorized' });
    expect(fetchSpy.mock.calls.length).toBe(before);
    for (const [, init] of fetchSpy.mock.calls as [unknown, RequestInit | undefined][]) {
      expect(JSON.stringify(init?.headers ?? {})).toContain(token); // the stream or recording request did carry it, once
    }
  }

  it.each([
    [401, 'unauthorized'],
    [403, 'forbidden'],
  ] as const)('live path: %i from /v1/state shows offline (%s), drops the token, and later actions make no request', async (status, reason) => {
    const token = runtimeToken();
    window.history.replaceState(null, '', `/#token=${token}`);
    const fetchSpy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => answer(status));
    vi.stubGlobal('fetch', fetchSpy);
    const { startDashboardLive, connection } = await freshLive();
    startDashboardLive();
    await vi.waitFor(() => expect(connection.get()).toEqual({ state: 'offline', reason }));
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    await actionsSendNothing(fetchSpy, token);
  });

  it.each([
    [401, 'unauthorized'],
    [403, 'forbidden'],
  ] as const)('replay path: %i for the recording shows offline (%s), drops the token, and later actions make no request', async (status, reason) => {
    const token = runtimeToken();
    window.history.replaceState(null, '', `/#token=${token}&replay=2`);
    const fetchSpy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => answer(status));
    vi.stubGlobal('fetch', fetchSpy);
    const { startDashboardReplay, connection } = await freshLive();
    expect(startDashboardReplay()).toBe(true);
    await vi.waitFor(() => expect(connection.get()).toEqual({ state: 'offline', reason }));
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    await actionsSendNothing(fetchSpy, token);
  });

  // dashboard-live-state › Replay fetch sends no credentials, through the real path.
  it('replay path: the recording request carries the bearer header, credentials omit, and no token in the URL', async () => {
    const token = runtimeToken();
    window.history.replaceState(null, '', `/#token=${token}&replay=2`);
    const fetchSpy = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => answer(401));
    vi.stubGlobal('fetch', fetchSpy);
    const { startDashboardReplay, connection } = await freshLive();
    startDashboardReplay();
    await vi.waitFor(() => expect(connection.get().state).toBe('offline'));
    const [input, init] = fetchSpy.mock.calls[0]!;
    expect(String(input)).toBe('/v1/stream');
    expect(String(input)).not.toContain('token');
    expect(new Headers(init?.headers).get('authorization')).toBe(`Bearer ${token}`);
    expect(init?.credentials).toBe('omit');
  });

  it('handleConnection keeps the token for every state but a refusal', async () => {
    const token = runtimeToken();
    window.history.replaceState(null, '', `/#token=${token}`);
    const { handleConnection, connection } = await freshLive();
    const { takeToken, currentToken } = await import('./token');
    expect(takeToken()).toBe(token);
    for (const c of [
      { state: 'loading', reason: '' },
      { state: 'connected', reason: '' },
      { state: 'reconnecting', reason: '' },
      { state: 'resyncing', reason: '' },
      { state: 'offline', reason: 'failures' },
      { state: 'offline', reason: 'no-token' },
      { state: 'offline', reason: '' },
      { state: 'connected', reason: 'unauthorized' }, // a reason on a state that is not offline proves nothing
    ] as const) {
      handleConnection(c);
      expect(connection.get()).toEqual(c);
      expect(currentToken()).toBe(token);
    }
    handleConnection({ state: 'offline', reason: 'forbidden' });
    expect(connection.get()).toEqual({ state: 'offline', reason: 'forbidden' });
    expect(currentToken()).toBeNull();
  });

  // QA (stage 3): the trigger the proposal names, a server restarted with a new
  // per-start token, through the real live driver. A stream drop answered with
  // the same token keeps it (FR-83: the dashboard recovers without a reload);
  // the reconnect the restarted server refuses on /v1/stream drops it (SEC-02).
  it('live path: a dropped stream keeps the token; a reconnect refused with 401 after a restart drops it', async () => {
    const token = runtimeToken();
    const server = new FakeServer();
    server.token = token;
    window.history.replaceState(null, '', `/#token=${token}`);
    vi.stubGlobal('fetch', server.fetch);
    const { startDashboardLive, connection } = await freshLive();
    const { currentToken } = await import('./token');
    const seen: string[] = [];
    connection.subscribe((c) => seen.push(`${c.state}:${c.reason}`));
    startDashboardLive();
    await vi.waitFor(() => expect(connection.get().state).toBe('connected'), { timeout: 5000 });

    // The same server closes the stream: the client reconnects with the same token and keeps it.
    const streams = server.streamCalls;
    server.dropStreams();
    await vi.waitFor(() => expect(server.streamCalls).toBeGreaterThan(streams), { timeout: 5000 });
    await vi.waitFor(() => expect(connection.get().state).toBe('connected'), { timeout: 5000 });
    expect(seen).toContain('reconnecting:');
    expect(currentToken()).toBe(token);

    // The server restarts with a new token: the next /v1/stream answers 401.
    server.token = runtimeToken();
    server.dropStreams();
    await vi.waitFor(() => expect(connection.get()).toEqual({ state: 'offline', reason: 'unauthorized' }), { timeout: 5000 });
    expect(server.calls.at(-1)).toMatchObject({ path: '/v1/stream', authorization: `Bearer ${token}`, credentials: 'omit' });
    expect(currentToken()).toBeNull();

    const before = server.calls.length;
    const { postDecision } = await import('./approval');
    const { postNote, pauseAgent } = await import('./steer');
    expect(await postDecision('req1', 'allow')).toEqual({ kind: 'unauthorized' });
    expect(await postNote('ag1', 'hello')).toEqual({ kind: 'unauthorized' });
    expect(await pauseAgent('ag1')).toEqual({ kind: 'unauthorized' });
    expect(server.calls.length).toBe(before);
  }, 20_000);
});
