import { afterEach, describe, expect, it } from 'vitest';
import { FakeServer } from './fake-server';
import { uiLanguage } from './live';
import { createStore } from './store';
import { startLive, type Live } from './stream';
import { clearToken } from './token';

// dashboard-i18n › Language from configuration (FR-82, task 2.3 client half): the snapshot's
// `settings` block reaches the language module. The server field is checked in internal/api.

const running: Live[] = [];
afterEach(() => {
  for (const l of running.splice(0)) l.stop();
  clearToken();
});

describe('uiLanguage', () => {
  it.each([
    [{ ui: { language: 'id' } }, 'id'],
    [{ ui: { language: 'en' } }, 'en'],
    [{ ui: { language: '' } }, ''],
    [{ ui: { language: 7 } }, ''],
    [{ ui: null }, ''],
    [{}, ''],
    [null, ''],
    [undefined, ''],
    ['id', ''],
  ])('reads %j as %j', (settings, want) => {
    expect(uiLanguage(settings)).toBe(want);
  });
});

describe('snapshot settings', () => {
  it('passes the settings block of /v1/state to onSettings', async () => {
    const server = new FakeServer();
    const fetchWithSettings: typeof fetch = async (input, init) => {
      const res = await server.fetch(input, init);
      if (new URL(String(input), 'http://127.0.0.1:4777').pathname !== '/v1/state') return res;
      const body = (await res.json()) as Record<string, unknown>;
      return new Response(JSON.stringify({ ...body, settings: { ui: { language: 'id' } } }), {
        status: 200,
        headers: { 'content-type': 'application/json' },
      });
    };
    const seen: unknown[] = [];
    const live = startLive({
      store: createStore({ schedule: (cb) => queueMicrotask(cb) }),
      token: server.token,
      fetch: fetchWithSettings,
      onConnection: () => undefined,
      onSettings: (s) => seen.push(s),
    });
    running.push(live);
    const deadline = Date.now() + 3000;
    while (seen.length === 0 && Date.now() < deadline) await new Promise((r) => setTimeout(r, 10));
    expect(seen).toEqual([{ ui: { language: 'id' } }]);
    expect(uiLanguage(seen[0])).toBe('id');
  });

  it('a snapshot with no settings block gives undefined, which reads as auto', async () => {
    const server = new FakeServer();
    const seen: unknown[] = [];
    const live = startLive({
      store: createStore({ schedule: (cb) => queueMicrotask(cb) }),
      token: server.token,
      fetch: server.fetch,
      onConnection: () => undefined,
      onSettings: (s) => seen.push(s),
    });
    running.push(live);
    const deadline = Date.now() + 3000;
    while (seen.length === 0 && Date.now() < deadline) await new Promise((r) => setTimeout(r, 10));
    expect(seen).toEqual([undefined]);
    expect(uiLanguage(seen[0])).toBe('');
  });
});
