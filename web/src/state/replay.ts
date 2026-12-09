// The replay driver (FR-72; ARCHITECTURE §12, "one reducer, three drivers").
// It owns a cursor and a timer and feeds the same store.ts reducer the live
// stream and the export feed; the store stays pure. Scrubbing resets the
// store and folds the recorded events from the start up to the chosen point,
// so the state shown at event n is, by construction, the fold of events 1..n
// and the final state equals the live final state for the same log.
import { createObservable, type Observable } from './observable';
import { SseParser } from './sse';
import { emptyState, applyAll, type Store } from './store';
import type { Connection, CrewEvent } from './types';

/** The playback speeds (FR-72). */
export const SPEEDS = [1, 2, 4, 8] as const;
export type Speed = (typeof SPEEDS)[number];

/** Longest wall-clock wait between two events, whatever the recorded gap (FR-72). */
export const MAX_GAP_MS = 5000;

export type Playback = 'playing' | 'paused' | 'ended';

// True while a driver folds events for a seek, a scrub, or an export's first seek (design D6). Observers of the
// store read it synchronously, inside `applyAll`, to tell history from an event that plays (hand-offs, the prompt).
let seeking = 0;

/** Whether the replay driver is folding events for a seek now: those events are history, a tick or a step is not. */
export function isSeeking(): boolean {
  return seeking > 0;
}

/** The speed of the running replay driver, 1 when there is none. For hand-offs, which are shortened by it (FR-43, FR-72). */
export function replaySpeed(): number {
  return replayDriver.get()?.view.get().speed ?? 1;
}

/** What the controls show. */
export interface ReplayView {
  playback: Playback;
  speed: Speed;
  /** Events applied so far: 0 is the empty state, `total` the final one. */
  index: number;
  total: number;
  /** Recorded time of the last applied event since the first event, in ms. */
  elapsedMs: number;
  /** Recorded time from the first to the last event, in ms. */
  durationMs: number;
  /** The event applied last, for the screen-reader announcement; null at the start. */
  last: CrewEvent | null;
}

export interface Replay {
  view: Observable<ReplayView>;
  play(): void;
  pause(): void;
  /** Play when paused or ended (from the start when ended), pause when playing. */
  toggle(): void;
  /** Applies the next event and stays paused. */
  step(): void;
  /** Shows the state after the first `index` events (clamped); the playback state is kept, except that the end ends it. */
  seek(index: number): void;
  /** Shows the state after the last event at or before the recorded time `ms` from the first event. */
  seekToTime(ms: number): void;
  setSpeed(speed: Speed): void;
  /** Stops the timer. The driver is unusable afterwards. */
  dispose(): void;
}

export interface ReplayOptions {
  store: Store;
  events: readonly CrewEvent[];
  /** Initial speed; default 1. */
  speed?: Speed;
  /** Start playing at once; default false. */
  autoplay?: boolean;
  /** Longest wall wait between events; default MAX_GAP_MS. */
  maxGapMs?: number;
  /**
   * Called after the store was replaced (the start, a scrub backward) with the events now shown,
   * for notices read from events as they pass, which a replace does not show an observer.
   */
  onSeek?: (shown: readonly CrewEvent[]) => void;
}

/** Whether n is one of the offered speeds. */
export function isSpeed(n: number): n is Speed {
  return (SPEEDS as readonly number[]).includes(n);
}

/** The recorded time of an event in ms, or NaN when it has none. */
function stamp(e: CrewEvent): number {
  return typeof e.ts === 'string' ? Date.parse(e.ts) : NaN;
}

/**
 * Recorded offsets in ms from the first event, never decreasing: an event
 * without a usable time, or one stamped before its predecessor, keeps the
 * predecessor's time, so gaps are never negative and ties keep file order.
 */
export function offsets(events: readonly CrewEvent[]): number[] {
  const out = new Array<number>(events.length);
  let base = NaN;
  let prev = 0;
  for (let i = 0; i < events.length; i++) {
    const t = stamp(events[i]!);
    let off = prev;
    if (Number.isFinite(t)) {
      if (!Number.isFinite(base)) base = t;
      off = Math.max(prev, t - base);
    }
    out[i] = off;
    prev = off;
  }
  return out;
}

/** Index of the last offset at or before ms (0 when none is), as a count of events. */
function countAtOrBefore(offs: readonly number[], ms: number): number {
  let lo = 0;
  let hi = offs.length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (offs[mid]! <= ms) lo = mid + 1;
    else hi = mid;
  }
  return lo;
}

export function createReplay(opts: ReplayOptions): Replay {
  const { store, events } = opts;
  const maxGap = opts.maxGapMs ?? MAX_GAP_MS;
  const offs = offsets(events);
  const total = events.length;
  const durationMs = total === 0 ? 0 : offs[total - 1]!;
  let index = 0;
  let speed: Speed = opts.speed ?? 1;
  let playing = false;
  let timer: ReturnType<typeof setTimeout> | null = null;
  let disposed = false;
  const view = createObservable<ReplayView>(snapshot());

  function playback(): Playback {
    if (index >= total && total > 0) return 'ended';
    return playing ? 'playing' : 'paused';
  }

  function snapshot(): ReplayView {
    return {
      playback: playback(),
      speed,
      index,
      total,
      elapsedMs: index === 0 ? 0 : offs[index - 1]!,
      durationMs,
      last: index === 0 ? null : events[index - 1]!,
    };
  }

  const publish = (): void => view.set(snapshot());

  function clearTimer(): void {
    if (timer !== null) clearTimeout(timer);
    timer = null;
  }

  /** The wall-clock wait before event i, given the speed: the recorded gap over the speed, at most the cap. */
  function wait(i: number): number {
    const gap = i === 0 ? 0 : offs[i]! - offs[i - 1]!;
    return Math.min(gap / speed, maxGap);
  }

  function schedule(): void {
    clearTimer();
    if (!playing || disposed || index >= total) return;
    timer = setTimeout(tick, wait(index));
  }

  function tick(): void {
    timer = null;
    if (!playing || disposed) return;
    // Events with no wait between them go in together; the cap keeps one tick short.
    let n = 0;
    do {
      store.apply(events[index]!);
      index++;
      n++;
    } while (index < total && n < 500 && wait(index) <= 0);
    if (index >= total) playing = false;
    publish();
    schedule();
  }

  /**
   * Makes the store show the state after the first `target` events. A seek (`isSeek`) is history for
   * observers; a step is not, so it plays like a tick.
   */
  function show(target: number, isSeek = true): void {
    const to = Math.max(0, Math.min(total, Math.trunc(target)));
    if (to === index) return;
    if (isSeek) seeking++;
    try {
      if (to > index) store.applyAll(events.slice(index, to));
      else {
        const shown = events.slice(0, to);
        store.replace(applyAll(emptyState(), shown));
        opts.onSeek?.(shown);
      }
    } finally {
      if (isSeek) seeking--;
    }
    index = to;
  }

  store.replace(emptyState());
  opts.onSeek?.([]);
  if (opts.autoplay === true && total > 0) {
    playing = true;
    publish();
    schedule();
  }

  // Plain closures, so a control can pass a method as a handler without losing `this`.
  const play = (): void => {
    if (disposed || total === 0) return;
    if (index >= total) show(0);
    playing = true;
    publish();
    schedule();
  };
  const pause = (): void => {
    if (disposed) return;
    playing = false;
    clearTimer();
    publish();
  };
  const seek = (target: number): void => {
    if (disposed) return;
    show(target);
    if (index >= total) playing = false;
    publish();
    schedule();
  };
  return {
    view,
    play,
    pause,
    toggle() {
      if (playing && index < total) pause();
      else play();
    },
    step() {
      if (disposed) return;
      playing = false;
      clearTimer();
      show(index + 1, false);
      publish();
    },
    seek,
    seekToTime(ms) {
      seek(countAtOrBefore(offs, ms));
    },
    setSpeed(next) {
      if (disposed || !isSpeed(next)) return;
      speed = next;
      publish();
      schedule(); // the next wait is recomputed at the new speed
    },
    dispose() {
      disposed = true;
      playing = false;
      clearTimer();
    },
  };
}

// ------------------------------------------------------------------ the recording

/** The server refused the request; the reason is the connection's offline reason. */
export class RecordingError extends Error {
  constructor(readonly reason: Connection['reason'], message: string) {
    super(message);
  }
}

export interface LoadOptions {
  token: string;
  baseUrl?: string;
  fetch?: typeof fetch;
  signal?: AbortSignal;
}

/**
 * Reads the whole recording from a replay server: GET /v1/stream with no
 * Last-Event-ID, which the replay server sends as `crew` messages and then
 * ends (ARCHITECTURE §8). The token travels in the Authorization header.
 * A malformed message is skipped; a `resync` message or a refused request is
 * an error, since there is nothing to resume from.
 */
export async function loadRecording(opts: LoadOptions): Promise<CrewEvent[]> {
  const doFetch = opts.fetch ?? ((input, init) => fetch(input, init));
  const res = await doFetch(`${opts.baseUrl ?? ''}/v1/stream`, {
    headers: { Authorization: `Bearer ${opts.token}`, Accept: 'text/event-stream' },
    cache: 'no-store',
    credentials: 'omit',
    ...(opts.signal === undefined ? {} : { signal: opts.signal }),
  });
  if (res.status === 401) throw new RecordingError('unauthorized', 'unauthorized');
  if (res.status === 403) throw new RecordingError('forbidden', 'forbidden');
  if (!res.ok || res.body === null) throw new RecordingError('failures', `status ${res.status}`);
  const parser = new SseParser();
  const decoder = new TextDecoder('utf-8');
  const out: CrewEvent[] = [];
  const take = (text: string): void => {
    for (const m of parser.feed(text).messages) {
      if (m.event === 'resync') throw new RecordingError('failures', 'resync');
      if (m.event !== 'crew') continue;
      try {
        const e: unknown = JSON.parse(m.data);
        if (e !== null && typeof e === 'object' && typeof (e as CrewEvent).kind === 'string') out.push(e as CrewEvent);
      } catch {
        // A damaged line in a recording is skipped, as the reducer skips what it cannot read.
      }
    }
  };
  const reader = res.body.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    take(decoder.decode(value, { stream: true }));
  }
  take(decoder.decode() + '\n\n');
  return out;
}

// -------------------------------------------------------------------- dashboard mode

/** The running replay, or null when the dashboard follows a live session. */
export const replayDriver = createObservable<Replay | null>(null);

/**
 * The speed asked for by the dashboard link's fragment, `#replay=4` (printed
 * by `specwave replay`), or null when the page is not a replay. A bare
 * `#replay` or an unknown speed means 1.
 */
export function replayRequest(hash: string): Speed | null {
  const params = new URLSearchParams(hash.startsWith('#') ? hash.slice(1) : hash);
  if (!params.has('replay')) return null;
  const n = Number(params.get('replay'));
  return isSpeed(n) ? n : 1;
}

/**
 * True from the moment the page knows it is a replay, before the recording
 * has loaded: approval, note, and pause actions are not offered (FR-72,
 * SEC-07). Components that render those actions read it with `useObservable`.
 */
export const replayActive = createObservable<boolean>(false);

export interface StartReplayOptions extends LoadOptions {
  store: Store;
  speed: Speed;
  onConnection: (c: Connection) => void;
  onSeek?: ReplayOptions['onSeek'];
}

/** Loads the recording and starts the driver, playing. Failures show in the connection state; it never throws. */
export async function startReplay(opts: StartReplayOptions): Promise<Replay | null> {
  replayActive.set(true);
  opts.onConnection({ state: 'loading', reason: '' });
  try {
    const events = await loadRecording(opts);
    const driver = createReplay({ store: opts.store, events, speed: opts.speed, autoplay: true, ...(opts.onSeek === undefined ? {} : { onSeek: opts.onSeek }) });
    replayDriver.set(driver);
    opts.onConnection({ state: 'connected', reason: '' });
    return driver;
  } catch (err) {
    const reason = err instanceof RecordingError ? err.reason : 'failures';
    opts.onConnection({ state: 'offline', reason });
    return null;
  }
}
