// The decision call (FR-64, FR-65; ARCHITECTURE §8 `POST /v1/approvals/{id}/decision`).
// The UI never decides by itself: this runs only from a click. The result of
// the call does not move a card; the `approval.decision` event does.
import { currentToken } from './token';

/** Longest denial reason, in Unicode code points (ARCHITECTURE §8). */
export const MAX_REASON = 2000;

export type DecisionResult =
  | { kind: 'ok' }
  /** 409: already decided, expired, or released (another tab, the terminal, or the timeout). */
  | { kind: 'conflict' }
  /** 404: the server no longer holds this request (for example after a restart). */
  | { kind: 'gone' }
  /** 401 or 403: the server did not accept this session. */
  | { kind: 'unauthorized' }
  /** Anything else: the call may be retried. */
  | { kind: 'error' };

export interface DecideOptions {
  /** Where the server is; default is the page's own origin. */
  baseUrl?: string;
  fetch?: typeof fetch;
  /** The session token; default the one held in memory by token.ts. */
  token?: string | null;
  signal?: AbortSignal;
}

/** Cuts text to at most max code points; whole code points only. */
export function cutCodePoints(text: string, max: number = MAX_REASON): string {
  const points = Array.from(text);
  return points.length <= max ? text : points.slice(0, max).join('');
}

/** The request body: `{"outcome":"allow"}` or `{"outcome":"deny"}` with an optional `message`. */
export function decisionBody(outcome: 'allow' | 'deny', message?: string): string {
  if (outcome === 'allow') return JSON.stringify({ outcome });
  const reason = message === undefined || message.trim() === '' ? '' : cutCodePoints(message);
  return JSON.stringify(reason === '' ? { outcome } : { outcome, message: reason });
}

/** Posts one decision with the session token in the Authorization header (never the URL). Never throws. */
export async function postDecision(
  id: string,
  outcome: 'allow' | 'deny',
  message?: string,
  opts: DecideOptions = {},
): Promise<DecisionResult> {
  const token = opts.token === undefined ? currentToken() : opts.token;
  if (token === null || token === '') return { kind: 'unauthorized' };
  const doFetch = opts.fetch ?? ((input, init) => fetch(input, init));
  try {
    const res = await doFetch(`${opts.baseUrl ?? ''}/v1/approvals/${encodeURIComponent(id)}/decision`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json', Accept: 'application/json' },
      body: decisionBody(outcome, message),
      ...(opts.signal === undefined ? {} : { signal: opts.signal }),
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
    });
    if (res.ok) return { kind: 'ok' };
    if (res.status === 409) return { kind: 'conflict' };
    if (res.status === 404) return { kind: 'gone' };
    if (res.status === 401 || res.status === 403) return { kind: 'unauthorized' };
    return { kind: 'error' };
  } catch {
    return { kind: 'error' };
  }
}
