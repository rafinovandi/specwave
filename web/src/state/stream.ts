// The live driver: a snapshot from GET /v1/state, then GET /v1/stream with
// Last-Event-ID set to the snapshot's cursor, reconnecting with backoff and
// resynchronising from a fresh snapshot when the stream cannot continue
// (FR-83; ARCHITECTURE §8). Events reach the same store.ts reducer the
// replay and export drivers use.
//
// The stream is read with fetch rather than EventSource. EventSource cannot
// send a Last-Event-ID on its first request, so events published between the
// snapshot and the stream opening would be lost, it cannot send an
// Authorization header (the token would travel in the URL), and its own
// retry timing cannot be capped or counted. The server contract is the same:
// text/event-stream frames, `Last-Event-ID` in, a `: ping` comment every 15 s.
import { SseParser } from './sse';
import { hydrate, type Store } from './store';
import type { Connection, ConnectionState, CrewEvent } from './types';

export interface LiveOptions {
  store: Store;
  /** The session token, held in memory only. Sent as `Authorization: Bearer`. */
  token: string;
  /** Receives every change of the connection state. */
  onConnection: (c: Connection) => void;
  /** Receives the read-only `settings` block of each snapshot (`ui.language`), as sent and unchecked. */
  onSettings?: (settings: unknown) => void;
  /** Where the server is; default is the page's own origin. */
  baseUrl?: string;
  fetch?: typeof fetch;
  /** Milliseconds now; default Date.now. */
  now?: () => number;
  /** Resolves after ms, or early when the signal aborts. Default setTimeout. */
  sleep?: (ms: number, signal: AbortSignal) => Promise<void>;
  /** First retry delay, doubled per consecutive failure. Default 500. */
  baseBackoffMs?: number;
  /** Longest retry delay. Default 10,000. */
  maxBackoffMs?: number;
  /** Consecutive failures before the state becomes offline. Default 3. */
  offlineAfter?: number;
  /** A stream with no bytes for this long (the server pings every 15 s) is dropped. Default 45,000. */
  idleMs?: number;
}

export interface Live {
  /** Ends the connection and the retry loop. */
  stop(): void;
  /** Resolves when the loop has ended (after stop, or on an authorisation failure). */
  done: Promise<void>;
}

/** The server refused the token or the request's origin; retrying cannot help. */
class RefusedError extends Error {
  constructor(readonly status: number) {
    super(`refused with ${status}`);
  }
}

/** The stream cannot continue from the cursor: fetch a fresh snapshot. */
class ResyncError extends Error {}

const SETTLED_MS = 5000; // a connection that lasted this long was a working one

const defaultSleep = (ms: number, signal: AbortSignal): Promise<void> =>
  new Promise((resolve) => {
    if (signal.aborted) return resolve();
    const timer = setTimeout(done, ms);
    const onAbort = (): void => done();
    function done(): void {
      clearTimeout(timer);
      signal.removeEventListener('abort', onAbort);
      resolve();
    }
    signal.addEventListener('abort', onAbort, { once: true });
  });

/** Starts the live driver. It never throws; failures show in the connection state. */
export function startLive(opts: LiveOptions): Live {
  const { store, token } = opts;
  const baseUrl = opts.baseUrl ?? '';
  const doFetch = opts.fetch ?? ((input, init) => fetch(input, init));
  const now = opts.now ?? Date.now;
  const sleep = opts.sleep ?? defaultSleep;
  const baseBackoff = opts.baseBackoffMs ?? 500;
  const maxBackoff = opts.maxBackoffMs ?? 10_000;
  const offlineAfter = opts.offlineAfter ?? 3;
  const idleMs = opts.idleMs ?? 45_000;
  const life = new AbortController();

  const setState = (state: ConnectionState, reason: Connection['reason'] = ''): void => {
    if (!life.signal.aborted) opts.onConnection({ state, reason });
  };

  const request = (path: string, accept: string, signal: AbortSignal, extra: Record<string, string> = {}): Promise<Response> =>
    doFetch(baseUrl + path, {
      headers: { Authorization: `Bearer ${token}`, Accept: accept, ...extra },
      signal,
      cache: 'no-store',
      credentials: 'omit',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
    });

  const check = (res: Response): void => {
    if (res.status === 401 || res.status === 403) throw new RefusedError(res.status);
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
  };

  async function loadSnapshot(): Promise<void> {
    const res = await request('/v1/state', 'application/json', life.signal);
    check(res);
    const body: unknown = await res.json();
    store.replace(hydrate(body));
    if (opts.onSettings !== undefined && typeof body === 'object' && body !== null) {
      opts.onSettings((body as { settings?: unknown }).settings);
    }
  }

  /** Reads one stream connection until it ends. Resolves with whether any frame arrived. */
  async function readStream(resuming: boolean, stats: { opened: number; frames: number }): Promise<void> {
    const conn = new AbortController();
    let reader: ReadableStreamDefaultReader<Uint8Array> | undefined;
    // Abort alone is not enough in Node 20's fetch: its internal controller is reached through a
    // WeakRef, so after a garbage collection the read would never end. Cancelling the reader does.
    const stopConn = (): void => {
      conn.abort();
      reader?.cancel().catch(() => undefined);
    };
    life.signal.addEventListener('abort', stopConn, { once: true });
    let idle: ReturnType<typeof setTimeout> | undefined;
    const armIdle = (): void => {
      clearTimeout(idle);
      idle = setTimeout(stopConn, idleMs);
    };
    try {
      const cursor = store.getState().cursor;
      const res = await request('/v1/stream', 'text/event-stream', conn.signal, cursor === '' ? {} : { 'Last-Event-ID': cursor });
      check(res);
      if (!(res.headers.get('content-type') ?? '').startsWith('text/event-stream') || res.body === null) {
        throw new Error('not an event stream');
      }
      stats.opened = now();
      setState('connected');
      armIdle();
      reader = res.body.getReader();
      const decoder = new TextDecoder('utf-8');
      const parser = new SseParser();
      let first = true;
      for (;;) {
        const { done, value } = await reader.read();
        if (done) return;
        armIdle();
        const { messages } = parser.feed(decoder.decode(value, { stream: true }));
        const batch: CrewEvent[] = [];
        let last = store.getState().cursor;
        for (const m of messages) {
          if (m.event === 'resync') throw new ResyncError();
          if (m.event !== 'crew') continue;
          const ev = parseEvent(m.data);
          if (ev === null) continue;
          // A resumed stream must start after the cursor; one that starts at or before it
          // ignored our Last-Event-ID (the id is not in its log), so the state may differ.
          if (first && resuming && cursor !== '' && ev.id <= cursor) throw new ResyncError();
          first = false;
          stats.frames++;
          if (last !== '' && ev.id <= last) continue; // already in the snapshot, or already applied
          batch.push(ev);
          last = ev.id;
        }
        if (batch.length > 0) store.applyAll(batch);
      }
    } finally {
      clearTimeout(idle);
      life.signal.removeEventListener('abort', stopConn);
      conn.abort();
    }
  }

  async function run(): Promise<void> {
    let failures = 0;
    let resyncs = 0;
    let needSnapshot = true;
    setState('loading');
    while (!life.signal.aborted) {
      const stats = { opened: 0, frames: 0 };
      try {
        let resuming = true;
        if (needSnapshot) {
          await loadSnapshot();
          needSnapshot = false;
          resuming = false;
        }
        await readStream(resuming, stats);
        resyncs = 0;
      } catch (err) {
        if (life.signal.aborted) return;
        if (err instanceof RefusedError) {
          setState('offline', err.status === 401 ? 'unauthorized' : 'forbidden');
          return;
        }
        if (err instanceof ResyncError) {
          needSnapshot = true;
          setState('resyncing');
          // A server that keeps asking for a resync before sending anything must not be hammered.
          if (stats.frames > 0) resyncs = 0;
          if (stats.frames > 0 || ++resyncs < 3) continue;
        }
      }
      if (life.signal.aborted) return;
      // The stream ended or failed. A connection that carried frames or lasted a while was a
      // working one, so it resets the count; the next failure starts a new run.
      if (stats.opened > 0 && (stats.frames > 0 || now() - stats.opened >= SETTLED_MS)) failures = 0;
      failures += 1;
      setState(failures >= offlineAfter ? 'offline' : 'reconnecting', failures >= offlineAfter ? 'failures' : '');
      // Once offline the state stays offline while retries go on, so a screen reader is not
      // told "reconnecting" and "offline" again every ten seconds.
      await sleep(Math.min(maxBackoff, baseBackoff * 2 ** (failures - 1)), life.signal);
    }
  }

  const done = run().catch(() => undefined);
  return { stop: () => life.abort(), done };
}

/** Parses one `crew` frame; null when it is not a CrewEvent. */
function parseEvent(data: string): CrewEvent | null {
  try {
    const v: unknown = JSON.parse(data);
    if (v !== null && typeof v === 'object' && typeof (v as CrewEvent).id === 'string' && typeof (v as CrewEvent).kind === 'string') {
      return v as CrewEvent;
    }
  } catch {
    // a damaged frame is skipped; the next snapshot or replay repairs the state
  }
  return null;
}
