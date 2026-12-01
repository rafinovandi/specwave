// The dashboard's one live store and connection, shared by the components
// (ARCHITECTURE §12). main.tsx starts the driver once at load; tests build
// their own stores with createStore and startLive.
import { setConfiguredLang } from '../i18n';
import { createObservable } from './observable';
import { createStore } from './store';
import { startLive, type Live } from './stream';
import { takeToken } from './token';
import type { Connection } from './types';

export const liveStore = createStore();
export const connection = createObservable<Connection>({ state: 'loading', reason: '' });

let live: Live | null = null;

/** `settings.ui.language` from /v1/state: `en`, `id`, or `""` for auto; anything else reads as auto. */
export function uiLanguage(settings: unknown): string {
  const ui = typeof settings === 'object' && settings !== null ? (settings as { ui?: unknown }).ui : undefined;
  const language = typeof ui === 'object' && ui !== null ? (ui as { language?: unknown }).language : undefined;
  return typeof language === 'string' ? language : '';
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
    onConnection: (c) => connection.set(c),
    onSettings: (s) => setConfiguredLang(uiLanguage(s)),
  });
}
