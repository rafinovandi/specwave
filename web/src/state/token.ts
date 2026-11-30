// The session token (SEC-02). `serve --open` prints a link whose fragment
// carries it, `http://127.0.0.1:<port>/#token=<token>`. The page reads it
// once, keeps it in this module's memory, and removes it from the address bar
// so it is not left in the page's history entry or shown on screen. It is
// never written to localStorage, sessionStorage, a cookie, or a log, and a
// reload needs the link again (ARCHITECTURE §8).

let token: string | null = null;

/**
 * Reads `token` from the URL fragment into memory and removes it from the
 * address bar with history.replaceState (other fragment parameters stay).
 * Returns the token held in memory, or null when the page never had one.
 */
export function takeToken(loc: Pick<Location, 'hash' | 'pathname' | 'search'> = window.location, hist: History = window.history): string | null {
  const params = new URLSearchParams(loc.hash.startsWith('#') ? loc.hash.slice(1) : loc.hash);
  if (!params.has('token')) return token;
  const value = params.get('token') ?? '';
  token = value === '' ? token : value;
  params.delete('token');
  const rest = params.toString();
  hist.replaceState(hist.state, '', loc.pathname + loc.search + (rest === '' ? '' : `#${rest}`));
  return token;
}

/** The token in memory, or null. */
export function currentToken(): string | null {
  return token;
}

/** Forgets the token (tests, and when the server rejects it). */
export function clearToken(): void {
  token = null;
}
