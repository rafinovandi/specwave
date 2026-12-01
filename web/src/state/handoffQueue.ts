// The hand-off queue (FR-43; ARCHITECTURE §12). A small first-in, first-out
// list between the store, which learns of a message, and HandoffSpark, which
// plays one hand-off at a time. Animation never drives state: the store
// pushes here and moves on, so a burst costs a queue slot, not a render.
import { compareCodePoints, millis } from './text';
import type { Store } from './store';
import type { Message } from './types';

/** The most hand-offs held waiting; past this the oldest waiting one is dropped. The list still shows every message. */
export const HANDOFF_CAP = 20;

/** A message arriving is fresh for this long; older ones (history in a snapshot) do not play. */
export const FRESH_MS = 15_000;

/** What a hand-off needs: who sent what to whom. No body, so the queue never holds agent text beyond ids. */
export interface Handoff {
  id: string;
  kind: string;
  from: string;
  to: string;
  via: string;
}

export interface HandoffQueue {
  /** Adds a hand-off at the end; when more than the cap are waiting, the oldest waiting one is dropped. */
  push(h: Handoff): void;
  /** Removes and returns the oldest waiting hand-off, or undefined. */
  shift(): Handoff | undefined;
  /** Removes and returns every waiting hand-off, oldest first. */
  drain(): Handoff[];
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
      items.push(h);
      while (items.length > cap) {
        items.shift();
        dropped++;
      }
      for (const fn of [...listeners]) fn();
    },
    shift: () => items.shift(),
    drain: () => items.splice(0, items.length),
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

/** The dashboard's one queue, fed by MessageStream and played by HandoffSpark. */
export const handoffs: HandoffQueue = createHandoffQueue();

/** The hand-off for a projected message. */
export function toHandoff(m: Message): Handoff {
  return { id: m.id, kind: m.kind, from: m.from, to: m.to, via: m.via };
}

export interface FeedOptions {
  /** Milliseconds now; default Date.now. */
  now?: () => number;
  /** How old a message may be and still play; default FRESH_MS. */
  freshMs?: number;
}

/**
 * Pushes each message that is new to the store onto the queue, oldest first,
 * so two messages that arrive in the same frame play in arrival order.
 *
 * A message is new when its id sorts after the newest one seen (ids are
 * ULIDs, so they sort in arrival order) and its time is recent: the first
 * snapshot, or one fetched after a reconnect, holds history that must not
 * play. Returns the unsubscribe function.
 */
export function feedHandoffs(store: Store, queue: HandoffQueue, options: FeedOptions = {}): () => void {
  const now = options.now ?? Date.now;
  const freshMs = options.freshMs ?? FRESH_MS;
  const newest = (messages: readonly Message[]): string => (messages.length > 0 ? messages[messages.length - 1]!.id : '');
  let last = newest(store.getState().messages);
  return store.subscribe((state) => {
    const ring = state.messages;
    const fresh: Message[] = [];
    // The ring is oldest first: walk back from the newest until a seen id.
    for (let i = ring.length - 1; i >= 0; i--) {
      const m = ring[i]!;
      if (compareCodePoints(m.id, last) <= 0) break;
      fresh.push(m);
    }
    if (fresh.length === 0) return;
    last = ring[ring.length - 1]!.id;
    const cutoff = now() - freshMs;
    for (let i = fresh.length - 1; i >= 0; i--) {
      const m = fresh[i]!;
      if (m.ts !== null && millis(m.ts) >= cutoff) queue.push(toHandoff(m));
    }
  });
}
