// The dashboard's one live store and connection, shared by the components
// (ARCHITECTURE §12). main.tsx starts the driver once at load; tests build
// their own stores with createStore and startLive.
import { setConfiguredLang } from '../i18n';
import { createObservable } from './observable';
import { replayActive, replayRequest, startReplay } from './replay';
import { createStore } from './store';
import { rebuildPauseNotices, steerEnabled, steerFlag, trackPauseNotices } from './steer';
import { startLive, type Live } from './stream';
import { clearToken, takeToken } from './token';
import type { Connection } from './types';

export const liveStore = createStore();
export const connection = createObservable<Connection>({ state: 'loading', reason: '' });
// Reads the reason of an expired pause from the events as they pass (steer.ts), for the card and panel notice.
trackPauseNotices(liveStore);

let live: Live | null = null;

/** `settings.ui.language` from /v1/state: `en`, `id`, or `""` for auto; anything else reads as auto. */
export function uiLanguage(settings: unknown): string {
  const ui = typeof settings === 'object' && settings !== null ? (settings as { ui?: unknown }).ui : undefined;
  const language = typeof ui === 'object' && ui !== null ? (ui as { language?: unknown }).language : undefined;
  return typeof language === 'string' ? language : '';
}

/**
 * The one `onConnection` handler of both drivers: shows the state, and drops
 * the token from memory when the server refused it (`401` or `403`), so a
 * later approval, note, or pause makes no request (SEC-02). `failures` (a
 * server that is only down) keeps it: the same token works when the server
 * comes back (FR-83).
 */
export function handleConnection(c: Connection): void {
  connection.set(c);
  if (c.state === 'offline' && (c.reason === 'unauthorized' || c.reason === 'forbidden')) clearToken();
}

/**
 * Reads the token from the URL fragment (removing it from the address bar)
 * and starts the live driver. Without a token the dashboard cannot read
 * session data, so the connection shows offline with the reason.
 */
export function startDashboardLive(): void {
  if (live !== null) return;
  const token = takeToken();
  if (token === null) {
    connection.set({ state: 'offline', reason: 'no-token' });
    return;
  }
  live = startLive({
    store: liveStore,
    token,
    onConnection: handleConnection,
    onSettings: (s) => {
      setConfiguredLang(uiLanguage(s));
      steerEnabled.set(steerFlag(s));
    },
  });
}

/**
 * Starts the replay driver instead of the live one when the link asks for it
 * (`#replay=<speed>`, FR-72). Returns false, doing nothing, for an ordinary
 * dashboard link. The recording is read with the same in-memory token and
 * drives the same store the components already read.
 */
export function startDashboardReplay(): boolean {
  const speed = replayRequest(window.location.hash);
  if (speed === null) return false;
  // Replay from the moment the page knows it, token or not: no approval,
  // note, or pause action is offered (FR-72, SEC-07).
  replayActive.set(true);
  const token = takeToken();
  if (token === null) {
    connection.set({ state: 'offline', reason: 'no-token' });
    return true;
  }
  void startReplay({ store: liveStore, token, speed, onConnection: handleConnection, onSeek: (shown) => rebuildPauseNotices(shown) });
  return true;
}
