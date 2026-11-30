// @vitest-environment node
// Seam check against a real `specwave serve` (dashboard-live-state, task 3.2,
// 3.3): startLive reads /v1/state and /v1/stream from the server the routes
// of add-state-stream-api ship. Skipped unless SPECWAVE_SEAM_URL and
// SPECWAVE_SEAM_TOKEN name a server (the CI unit run has none); the browser
// run of web/e2e covers the same seam with a page.
import { describe, expect, it } from 'vitest';
import { createStore } from './store';
import { startLive } from './stream';
import type { Connection } from './types';

const url = process.env.SPECWAVE_SEAM_URL ?? '';
const token = process.env.SPECWAVE_SEAM_TOKEN ?? '';

describe.skipIf(url === '' || token === '')('real server seam (FR-83)', () => {
  it('loads the snapshot, follows the stream, and ends equal to /v1/state', async () => {
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const states: Connection[] = [];
    const live = startLive({ store, token, baseUrl: url, onConnection: (c) => states.push(c) });
    const deadline = Date.now() + 5000;
    while (!states.some((c) => c.state === 'connected') && Date.now() < deadline) await new Promise((r) => setTimeout(r, 20));
    expect(states.map((c) => c.state)).toContain('connected');
    await new Promise((r) => setTimeout(r, 1500)); // let any live events arrive
    const res = await fetch(`${url}/v1/state`, { headers: { Authorization: `Bearer ${token}` } });
    // /v1/state also carries a read-only `settings` block (add-ui-i18n); the store holds the projection.
    const { settings: _settings, ...server } = (await res.json()) as { cursor: string; settings?: unknown };
    expect(store.getState().cursor).toBe(server.cursor);
    expect(JSON.parse(JSON.stringify(store.getState()))).toEqual(server);
    live.stop();
    await live.done;
  }, 15_000);
});
