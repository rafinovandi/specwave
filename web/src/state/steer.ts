// Steering calls and flags (FR-67, FR-6A, FR-6C; ARCHITECTURE §8 Steering, §12).
// The UI never composes or sends a note by itself: these run only from a
// click or the submit shortcut, with the text the person typed, unchanged.
// A result does not move a card; the `steer.*` and `agent.*` events do
// (no optimistic rows, so live, replay, and export read the same).
import { createObservable } from './observable';
import type { Store } from './store';
import { currentToken } from './token';
import type { CrewEvent } from './types';

/** Longest note, in Unicode code points (TRD FR-67). */
export const MAX_NOTE = 2000;

/** The number of Unicode code points in text (what the server counts). */
export function noteLength(text: string): number {
  return Array.from(text).length;
}

/**
 * Whether the server has steering on, from `settings.interaction.steer` of
 * /v1/state: true or false, or null before the first snapshot and for a
 * server that sends no such field (the composer then waits for a 403 to
 * say it is off).
 */
export const steerEnabled = createObservable<boolean | null>(null);

/** `settings.interaction.steer` as true, false, or null when absent or not a boolean. */
export function steerFlag(settings: unknown): boolean | null {
  const s = typeof settings === 'object' && settings !== null ? (settings as { interaction?: unknown }).interaction : undefined;
  const v = typeof s === 'object' && s !== null ? (s as { steer?: unknown }).steer : undefined;
  return typeof v === 'boolean' ? v : null;
}

/** The error codes the notes and pause routes answer with (ARCHITECTURE §8). */
export type SteerCode =
  | 'steering_disabled'
  | 'invalid_note'
  | 'invalid_pause'
  | 'agent_not_running'
  | 'agent_ambiguous'
  | 'queue_full'
  | 'not_queued'
  | 'pause_full'
  | 'busy'
  | '';

export type SteerResult =
  | { kind: 'ok'; noteId?: string }
  /** 403 `steering_disabled`: `interaction.steer` is off on the server. */
  | { kind: 'disabled' }
  /** 401, or no token in memory. */
  | { kind: 'unauthorized' }
  /** 400, 409, 503: the server refused; `code` says why. */
  | { kind: 'refused'; status: number; code: SteerCode }
  /** A network failure or any other status; the call may be retried. */
  | { kind: 'error' };

export interface SteerOptions {
  /** Where the server is; default is the page's own origin. */
  baseUrl?: string;
  fetch?: typeof fetch;
  /** The session token; default the one held in memory by token.ts. */
  token?: string | null;
  signal?: AbortSignal;
  /** The session the call is for (`?session=`); omitted selects by agent id alone. */
  session?: string;
}

const CODES: ReadonlySet<string> = new Set<SteerCode>([
  'steering_disabled', 'invalid_note', 'invalid_pause', 'agent_not_running', 'agent_ambiguous', 'queue_full', 'not_queued', 'pause_full', 'busy',
]);

async function call(method: string, path: string, body: string | undefined, opts: SteerOptions): Promise<SteerResult> {
  const token = opts.token === undefined ? currentToken() : opts.token;
  if (token === null || token === '') return { kind: 'unauthorized' };
  const doFetch = opts.fetch ?? ((input, init) => fetch(input, init));
  const query = opts.session === undefined || opts.session === '' ? '' : `?session=${encodeURIComponent(opts.session)}`;
  try {
    const res = await doFetch(`${opts.baseUrl ?? ''}${path}${query}`, {
      method,
      headers: {
        Authorization: `Bearer ${token}`,
        Accept: 'application/json',
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      },
      ...(body === undefined ? {} : { body }),
      ...(opts.signal === undefined ? {} : { signal: opts.signal }),
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
    });
    if (res.ok) {
      if (res.status !== 201) return { kind: 'ok' };
      try {
        const j: unknown = await res.json();
        const id = typeof j === 'object' && j !== null ? (j as { note_id?: unknown }).note_id : undefined;
        return typeof id === 'string' ? { kind: 'ok', noteId: id } : { kind: 'ok' };
      } catch {
        return { kind: 'ok' };
      }
    }
    if (res.status === 401) return { kind: 'unauthorized' };
    let code: SteerCode = '';
    try {
      const j: unknown = await res.json();
      const c = typeof j === 'object' && j !== null ? (j as { error?: unknown }).error : undefined;
      if (typeof c === 'string' && CODES.has(c)) code = c as SteerCode;
    } catch {
      /* no body: the status alone */
    }
    // A 403 with another body is the Host/Origin guard: the server did not accept this page.
    if (res.status === 403) return code === 'steering_disabled' ? { kind: 'disabled' } : { kind: 'unauthorized' };
    if (res.status === 400 || res.status === 409 || res.status === 503) return { kind: 'refused', status: res.status, code };
    return { kind: 'error' };
  } catch {
    return { kind: 'error' };
  }
}

const agentPath = (agentId: string): string => `/v1/agents/${encodeURIComponent(agentId)}`;

/** The request body of a note: exactly the typed text, in the one `text` member. */
export const noteBody = (text: string): string => JSON.stringify({ text });

/** POST /v1/agents/{id}/notes: queues `text`, verbatim, for the agent. Never throws. */
export const postNote = (agentId: string, text: string, opts: SteerOptions = {}): Promise<SteerResult> =>
  call('POST', `${agentPath(agentId)}/notes`, noteBody(text), opts);

/** DELETE /v1/agents/{id}/notes/{note_id}: withdraws a note that is still queued. Never throws. */
export const withdrawNote = (agentId: string, noteId: string, opts: SteerOptions = {}): Promise<SteerResult> =>
  call('DELETE', `${agentPath(agentId)}/notes/${encodeURIComponent(noteId)}`, undefined, opts);

/** PUT /v1/agents/{id}/pause. Never throws. */
export const pauseAgent = (agentId: string, opts: SteerOptions = {}): Promise<SteerResult> =>
  call('PUT', `${agentPath(agentId)}/pause`, undefined, opts);

/** DELETE /v1/agents/{id}/pause. Never throws. */
export const resumeAgent = (agentId: string, opts: SteerOptions = {}): Promise<SteerResult> =>
  call('DELETE', `${agentPath(agentId)}/pause`, undefined, opts);

/** The calls a composer makes; tests and the e2e fake server replace them. */
export interface SteerApi {
  post: typeof postNote;
  withdraw: typeof withdrawNote;
  pause: typeof pauseAgent;
  resume: typeof resumeAgent;
}

export const liveSteerApi: SteerApi = { post: postNote, withdraw: withdrawNote, pause: pauseAgent, resume: resumeAgent };

// ------------------------------------------------------- pause lifted notice

/**
 * The key of an agent in the pause-lifted set: the session and the agent id.
 * Every session has an orchestrator called `main`, so the id alone would carry
 * a notice from one session to the next.
 */
export const pauseKey = (session: string, agentId: string): string => `${session}\u0000${agentId}`;

/**
 * Agents whose pause lifted by itself (`agent.resume` with `reason: expired`,
 * FR-6C), by `pauseKey`. The projection does not keep the reason, so this reads it
 * from the event as it goes by; a new pause for the agent clears it, and so
 * does `dismissPauseNotice`. It is a notice, not state: a reload shows none.
 */
export const pauseLifted = createObservable<ReadonlySet<string>>(new Set());

export function dismissPauseNotice(session: string, agentId: string, lifted: typeof pauseLifted = pauseLifted): void {
  const key = pauseKey(session, agentId);
  if (!lifted.get().has(key)) return;
  const next = new Set(lifted.get());
  next.delete(key);
  lifted.set(next);
}

/** The set after one event: the same set when the event changes nothing. */
function liftedAfter(cur: ReadonlySet<string>, e: CrewEvent): ReadonlySet<string> {
  if (e.kind !== 'agent.pause' && e.kind !== 'agent.resume') return cur;
  const id = e.agent?.id;
  if (typeof id !== 'string' || id === '') return cur;
  const key = pauseKey(typeof e.session_id === 'string' ? e.session_id : '', id);
  if (e.kind === 'agent.pause') {
    if (!cur.has(key)) return cur;
    const next = new Set(cur);
    next.delete(key);
    return next;
  }
  const reason = typeof e.payload === 'object' && e.payload !== null ? (e.payload as { reason?: unknown }).reason : undefined;
  if (reason !== 'expired' || cur.has(key)) return cur;
  return new Set(cur).add(key);
}

/** Folds one event into the pause-lifted notice set. Reads only the kind, the session and agent ids, and `payload.reason`. */
export function notePauseEvent(e: CrewEvent, lifted: typeof pauseLifted = pauseLifted): void {
  const next = liftedAfter(lifted.get(), e);
  if (next !== lifted.get()) lifted.set(next);
}

/**
 * Sets the notices to exactly those of `events` (a replay seek: the store was
 * replaced, and observers do not see a replace). An empty list clears them.
 */
export function rebuildPauseNotices(events: readonly CrewEvent[], lifted: typeof pauseLifted = pauseLifted): void {
  let cur: ReadonlySet<string> = new Set();
  for (const e of events) cur = liftedAfter(cur, e);
  if (cur.size > 0 || lifted.get().size > 0) lifted.set(cur);
}

/** Starts reading `agent.pause` and `agent.resume` events from the store; returns the stop function. */
export function trackPauseNotices(store: Pick<Store, 'observe'>, lifted: typeof pauseLifted = pauseLifted): () => void {
  return store.observe((e) => notePauseEvent(e, lifted));
}
