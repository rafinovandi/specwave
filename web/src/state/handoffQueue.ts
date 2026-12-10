// The hand-off queue and its feed (FR-43; ARCHITECTURE §12). A small first-in,
// first-out list between the store, which learns of a message, a start, or a
// finish, and HandoffSpark, which plays one hand-off at a time. Animation never
// drives state: the feed pushes here and moves on, so a burst costs a queue
// slot, not a render.
import { isHistory, FRESH_MS, type FreshOptions } from './fresh';
import { replayActive } from './replay';
import { get, MAIN_AGENT_ID, type Store } from './store';
import type { CrewEvent, Message } from './types';

export { FRESH_MS };

/** The most hand-offs held waiting; past this the oldest waiting one is dropped. The list still shows every message. */
export const HANDOFF_CAP = 20;

/**
 * The player holds a start or finish this long (wall clock) before it plays or is announced, so a message the
 * correlator emitted with it, which the server flushes as its own SSE frame and the stream may apply as a second batch,
 * can still give it its kind (FR-43: arriving together is one hand-off).
 */
export const HOLD_MS = 60;

/** A start or finish and a message for the same two agents in the same direction within this recorded time play once. */
export const COALESCE_MS = 5000;

/** The kinds a hand-off has besides the six `msg.*` ones: an agent's start, its finish, and the prompt's light on the orchestrator. */
export type EdgeKind = 'start' | 'finish' | 'prompt';

/** What a hand-off needs: who sent what to whom. No body, so the queue never holds agent text beyond ids. */
export interface Handoff {
  id: string;
  /** A `msg.*` kind, or `start`, `finish`, `prompt` (the last lights a card and travels nowhere). */
  kind: string;
  from: string;
  to: string;
  via: string;
  /** The recorded time of the event in ms, 0 when it has none. Coalescing reads it, never the wall clock. */
  ts: number;
  /** Wall-clock ms when the queue took it; set by `push`. A hand-off for a card that is not drawn yet waits only a short while. */
  born?: number;
  /**
   * Where the player is with it: `held` once it has taken it out of the queue and is still waiting (for a start's
   * card, or the hold for a brief) and nothing has moved or been announced; `played` once it animates or is announced.
   * The feed may still give a `held` start or finish its message's kind; a `played` one is final.
   */
  phase?: 'held' | 'played';
}

export interface HandoffQueue {
  /** Adds a hand-off at the end; when more than the cap are waiting, the oldest waiting one is dropped. */
  push(h: Handoff): void;
  /** Removes and returns the oldest waiting hand-off, or undefined. */
  shift(): Handoff | undefined;
  /** Removes and returns every waiting hand-off, oldest first. */
  drain(): Handoff[];
  /** Whether this very hand-off is still waiting. */
  has(h: Handoff): boolean;
  /** Drops every waiting hand-off for which `keep` is false; returns how many went. Not counted in `dropped`. */
  prune(keep: (h: Handoff) => boolean): number;
  /** How many are waiting. */
  readonly size: number;
  /** How many were dropped for the cap since the queue was made. */
  readonly dropped: number;
  /** Calls listener after each push. Returns an unsubscribe function. */
  subscribe(listener: () => void): () => void;
}

export function createHandoffQueue(cap: number = HANDOFF_CAP): HandoffQueue {
  const items: Handoff[] = [];
  const listeners = new Set<() => void>();
  let dropped = 0;
  return {
    push(h) {
      if (h.born === undefined) h.born = Date.now();
      items.push(h);
      while (items.length > cap) {
        items.shift();
        dropped++;
      }
      for (const fn of [...listeners]) fn();
    },
    shift: () => items.shift(),
    drain: () => items.splice(0, items.length),
    has: (h) => items.includes(h),
    prune(keep) {
      const before = items.length;
      const kept = items.filter(keep);
      items.splice(0, items.length, ...kept);
      return before - kept.length;
    },
    get size() {
      return items.length;
    },
    get dropped() {
      return dropped;
    },
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

/** The dashboard's one queue, fed by `feedHandoffs` (live.ts) and by a click on a message, and played by HandoffSpark. */
export const handoffs: HandoffQueue = createHandoffQueue();

/** The hand-off for a projected message. */
export function toHandoff(m: Message): Handoff {
  const at = m.ts === null ? Number.NaN : Date.parse(m.ts);
  return { id: m.id, kind: m.kind, from: m.from, to: m.to, via: m.via, ts: Number.isFinite(at) ? at : 0 };
}

export interface FeedOptions extends FreshOptions {
  /** How far apart, in recorded ms, a start or finish and a message may be and still play once; default COALESCE_MS. */
  coalesceMs?: number;
}

const str = (payload: unknown, key: string): string => {
  if (payload === null || typeof payload !== 'object' || !Object.hasOwn(payload, key)) return '';
  const v = (payload as Record<string, unknown>)[key];
  return typeof v === 'string' ? v : '';
};

const agentId = (e: CrewEvent): string => (typeof e.agent?.id === 'string' ? e.agent.id : '');

/** The hand-off an event stands for, or null when it stands for none. `state` is read for an agent's parent at its stop. */
function handoffOf(e: CrewEvent, store: Store, at: number): Handoff | null {
  const ts = Number.isFinite(at) ? at : 0;
  if (e.kind.startsWith('msg.')) {
    const from = str(e.payload, 'from');
    const to = str(e.payload, 'to');
    if (from === '' || to === '') return null;
    return { id: e.id, kind: e.kind, from, to, via: str(e.payload, 'via'), ts };
  }
  if (e.kind === 'agent.spawn') {
    const id = agentId(e);
    if (id === '' || id === MAIN_AGENT_ID) return null;
    const parent = typeof e.agent?.parent_id === 'string' && e.agent.parent_id !== '' ? e.agent.parent_id : MAIN_AGENT_ID;
    return parent === id ? null : { id: e.id, kind: 'start', from: parent, to: id, via: '', ts };
  }
  if (e.kind === 'agent.stop') {
    const id = agentId(e);
    if (id === '' || id === MAIN_AGENT_ID) return null;
    const own = typeof e.agent?.parent_id === 'string' ? e.agent.parent_id : '';
    const parent = own !== '' ? own : (get(store.getState().agents, id)?.parent_id || MAIN_AGENT_ID);
    return parent === id ? null : { id: e.id, kind: 'finish', from: id, to: parent, via: '', ts };
  }
  return null;
}

const isEdge = (h: Handoff): boolean => h.kind === 'start' || h.kind === 'finish';

interface Recent {
  h: Handoff;
  edge: boolean;
  at: number;
}

/**
 * Pushes a hand-off for each message, agent start, and agent finish the store
 * applies, in the order it applies them, so two that arrive in the same frame
 * play in arrival order (design D1). It reads `store.observe`, so a snapshot, a
 * resync, and a backward replay seek (a `replace`) play nothing, and neither
 * does an event that `isHistory` calls history.
 *
 * A start or finish and a message between the same two agents in the same
 * direction within `COALESCE_MS` of recorded time play once, under the
 * message's kind: a message upgrades a waiting or held twin in place (one the player took but has not yet played or announced), and an event
 * whose twin is already playing or played is dropped. The message list still
 * shows the message. A scrub or a seek of a replay (`reset`, and any event applied as history while a replay runs)
 * also empties what waits and forgets what was coalesced, so nothing from before the jump plays after it.
 * Returns the unsubscribe function, with a `reset` method for a backward seek, which the store does not show an observer.
 */
export function feedHandoffs(store: Store, queue: HandoffQueue, options: FeedOptions = {}): (() => void) & { reset(): void } {
  const span = options.coalesceMs ?? COALESCE_MS;
  const now = options.now ?? Date.now;
  const recent = new Map<string, Recent>();
  const reset = (): void => {
    recent.clear();
    queue.prune(() => false);
  };
  const off = store.observe((e) => {
    if (isHistory(e, options)) {
      // In a replay, history is a seek: what waited from before it no longer matches what is shown.
      if ((options.replay ?? (() => replayActive.get()))()) reset();
      return;
    }
    const parsed = typeof e.ts === 'string' ? Date.parse(e.ts) : Number.NaN;
    const h = handoffOf(e, store, parsed);
    if (h === null) return;
    const at = Number.isFinite(parsed) ? parsed : now();
    const key = `${h.from}\u0000${h.to}`;
    const edge = isEdge(h);
    const twin = recent.get(key);
    if (twin !== undefined && twin.edge !== edge && Math.abs(at - twin.at) <= span) {
      // One hand-off for the pair. A waiting start or finish takes the message's kind in place; every other case drops this one.
      if (!edge && (queue.has(twin.h) || twin.h.phase === 'held')) {
        twin.h.id = h.id;
        twin.h.kind = h.kind;
        twin.h.via = h.via;
        twin.edge = false;
      }
      return;
    }
    if (recent.size >= 64) for (const [k, r] of recent) if (at - r.at > span) recent.delete(k);
    recent.set(key, { h, edge, at });
    queue.push(h);
  });
  return Object.assign(off, { reset });
}
