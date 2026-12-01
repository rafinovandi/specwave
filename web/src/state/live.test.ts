import { afterEach, describe, expect, it, vi } from 'vitest';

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
