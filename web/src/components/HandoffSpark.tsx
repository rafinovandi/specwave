import { useContext, useEffect, useRef, useState } from 'preact/hooks';
import { HANDOFF_CAP, HOLD_MS, type Handoff, type HandoffQueue } from '../state/handoffQueue';
import { replaySpeed } from '../state/replay';
import { WireWalkContext, type Point, type WireWalker } from '../state/wireWalk';
import { shortKind } from './messageIcons';
import { announcement } from './messageText';

/** How long the light takes to cross one wire at 1×. */
export const HOP_MS = 700;
/** A whole walk takes at most this long at 1×, however many wires it crosses. */
export const WALK_MAX_MS = 2100;
/** No wire is crossed faster than this, whatever the speed or the backlog. */
export const HOP_MIN_MS = 120;
/** A reached card keeps its glow this long. */
export const GLOW_MS = 1400;
/** With this many hand-offs waiting, each plays in half the time so the queue clears. */
export const BUSY = 5;
/** A hand-off for a card that is not drawn yet (a start's card appears a frame later) waits this long for it. */
export const SETTLE_MS = 400;
const POLL_MS = 40;
/** A waiting hand-off older than this is a backlog from a hidden tab or view, and is dropped. */
export const STALE_MS = 1000;

const reduced = (): boolean =>
  typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

/**
 * How long a walk of `hops` wires takes, in ms: halved when busy, divided by the replay speed, and never under
 * HOP_MIN_MS a wire, except that at 4x and above it is never longer than a quarter of its 1x time (the replay
 * promise, FR-72), which only a walk of 5 or more wires can reach, so a long walk crosses each wire faster than 120 ms there.
 */
export function walkMs(hops: number, waiting: number, speed: number): number {
  const sp = speed > 0 ? speed : 1;
  const span = Math.min(hops * HOP_MS, WALK_MAX_MS);
  const base = span / (waiting >= BUSY ? 2 : 1) / sp;
  return Math.min(Math.max(hops * HOP_MIN_MS, Math.round(base)), Math.round(span / Math.min(sp, 4)));
}

/** Keyframes along a polyline, spaced by length so the light moves at a steady speed. */
export function frames(path: Point[]): Keyframe[] {
  const lengths = [0];
  for (let i = 1; i < path.length; i++) {
    lengths.push(lengths[i - 1]! + Math.hypot(path[i]!.x - path[i - 1]!.x, path[i]!.y - path[i - 1]!.y));
  }
  const total = lengths[lengths.length - 1]! || 1;
  return path.map((p, i) => ({ transform: `translate(${p.x}px, ${p.y}px)`, offset: lengths[i]! / total }));
}

// The `ease-in-out` curve, cubic-bezier(.42, 0, .58, 1): the time at which the light has covered a fraction of the walk.
const bez = (a: number, b: number, u: number): number => 3 * (1 - u) * (1 - u) * u * a + 3 * (1 - u) * u * u * b + u * u * u;
export function timeAt(fraction: number): number {
  if (fraction <= 0) return 0;
  if (fraction >= 1) return 1;
  let lo = 0;
  let hi = 1;
  for (let i = 0; i < 24; i++) {
    const mid = (lo + hi) / 2;
    if (bez(0, 1, mid) < fraction) lo = mid;
    else hi = mid;
  }
  return bez(0.42, 0.58, (lo + hi) / 2);
}

interface Line {
  key: number;
  text: string;
}

type Props = {
  queue: HandoffQueue;
  /** How long a hand-off waits for a card that is not drawn yet; default SETTLE_MS. */
  settleMs?: number;
  /** The replay speed to divide by; default the running replay's. */
  speed?: () => number;
};

/**
 * Plays queued hand-offs one at a time as a light that walks the wires from
 * the sender's card to the receiver's, card by card, lighting each card it
 * reaches (FR-43). The walk comes from the wire walker context; a hand-off whose
 * card is not drawn is skipped silently. The light is a Web Animations API
 * animation on one element in the crew stage, and the glow is a data attribute
 * on a card, so no inline style is involved (CSP).
 *
 * With `prefers-reduced-motion: reduce` nothing moves and no card lights: each
 * queued hand-off, whether a message, a start, or a finish, is announced in a
 * polite live region instead (NFR-09). A `prompt` item only lights a card, so it
 * is never announced.
 */
export function HandoffSpark({ queue, settleMs = SETTLE_MS, speed = replaySpeed }: Props) {
  const walker = useContext(WireWalkContext);
  const walkerRef = useRef<WireWalker>(walker);
  walkerRef.current = walker;
  const speedRef = useRef(speed);
  speedRef.current = speed;
  const settleRef = useRef(settleMs);
  settleRef.current = settleMs;
  const spark = useRef<HTMLSpanElement>(null);
  const [lines, setLines] = useState<Line[]>([]);
  const seq = useRef(0);

  useEffect(() => {
    let disposed = false;
    let running = false;
    let current: Animation | null = null;
    const timers = new Set<ReturnType<typeof setTimeout>>();
    const lit = new Map<string, { el: HTMLElement; timer: ReturnType<typeof setTimeout> }>();

    // A waiting hand-off from a hidden tab or an unmounted view is a backlog, not news: drop it (design D3).
    const dropStale = (): void => {
      queue.prune((h) => Date.now() - (h.born ?? 0) <= STALE_MS);
    };
    dropStale();
    const onVisible = (): void => {
      if (document.visibilityState === 'visible') dropStale();
    };
    document.addEventListener('visibilitychange', onVisible);

    // Lines are added, not replaced, so a burst is heard whole; the oldest go once more than the queue's cap are listed.
    const announce = (texts: string[]): void => {
      setLines((old) => [...old, ...texts.map((text) => ({ key: ++seq.current, text }))].slice(-HANDOFF_CAP));
    };

    // Marks hand-offs played and says each one in the live region; a `prompt` only lights a card, so it is not said.
    const speak = (batch: Handoff[]): void => {
      for (const h of batch) h.phase = 'played';
      const heard = batch.filter((h) => h.kind !== 'prompt');
      if (heard.length > 0) announce(heard.map(announcement));
    };

    const unlight = (key: string): void => {
      const entry = lit.get(key);
      if (entry === undefined) return;
      clearTimeout(entry.timer);
      entry.el.removeAttribute('data-lit');
      lit.delete(key);
    };

    // Lights a card for GLOW_MS; a card lit again restarts its glow (remove, reflow, set).
    const light = (key: string, kind: string): void => {
      if (reduced()) return;
      const el = walkerRef.current.card?.(key) ?? null;
      if (el === null) return;
      unlight(key);
      void el.offsetWidth;
      el.setAttribute('data-lit', shortKind(kind));
      lit.set(key, { el, timer: setTimeout(() => unlight(key), GLOW_MS) });
    };

    const sleep = (ms: number): Promise<void> =>
      new Promise((resolve) => {
        const id = setTimeout(() => {
          timers.delete(id);
          resolve();
        }, ms);
        timers.add(id);
      });

    // A start or finish waits out HOLD_MS from when the queue took it, still open to its message's kind.
    const hold = async (items: Handoff[]): Promise<void> => {
      let wait = 0;
      for (const h of items) {
        h.phase = 'held';
        if (h.kind === 'start' || h.kind === 'finish') wait = Math.max(wait, (h.born ?? Date.now()) + HOLD_MS - Date.now());
      }
      if (wait > 0) await sleep(wait);
    };

    const play = async (h: Handoff): Promise<void> => {
      const el = spark.current;
      // A card that was just added is drawn a frame later, and its wire a frame after that: wait a moment for both.
      const until = (h.born ?? Date.now()) + settleRef.current;
      let walk = walkerRef.current.walk(h.from, h.to);
      while ((walk === null || !walk.settled) && Date.now() < until && !disposed) {
        await sleep(POLL_MS);
        walk = walkerRef.current.walk(h.from, h.to);
      }
      if (disposed) return;
      // Reduced motion may have been switched on while this hand-off waited (the hold or the settle poll): it is heard, not seen.
      if (reduced()) {
        speak([h]);
        return;
      }
      if (walk === null || typeof el?.animate !== 'function') return;
      h.phase = 'played';
      const first = walk.stops[0];
      if (first === undefined) return;
      const hops = walk.stops.length - 1;
      if (hops < 1 || walk.points.length < 2) {
        light(first.key, h.kind);
        return;
      }
      el.setAttribute('data-kind', shortKind(h.kind));
      el.hidden = false;
      const ms = walkMs(hops, queue.size, speedRef.current());
      // Each card lights when the light reaches it; the sender's now.
      const pending = new Map<number, ReturnType<typeof setTimeout>>();
      walk.stops.forEach((stop, i) => {
        if (i === 0) {
          light(stop.key, h.kind);
          return;
        }
        pending.set(
          i,
          setTimeout(() => {
            pending.delete(i);
            light(stop.key, h.kind);
          }, Math.round(timeAt(stop.offset) * ms)),
        );
      });
      try {
        current = el.animate(frames(walk.points), { duration: ms, easing: 'ease-in-out' });
        await current.finished;
        // A timer a hair behind the end of the animation fires now, so every card on the way lit.
        if (!disposed) {
          for (const [i, id] of [...pending]) {
            clearTimeout(id);
            light(walk.stops[i]!.key, h.kind);
          }
        }
      } catch {
        // Cancelled by unmount, or by the switch to reduced motion, in which case the hand-off is heard instead.
        if (!disposed && reduced()) speak([h]);
      } finally {
        for (const id of pending.values()) clearTimeout(id);
        current = null;
        el.hidden = true;
      }
    };

    // One pump at a time, so hand-offs never overlap. A push while it runs is
    // picked up by its loop, because the loop reads the queue after each play.
    const pump = async (): Promise<void> => {
      if (running) return;
      running = true;
      try {
        while (!disposed) {
          if (reduced()) {
            const batch = queue.drain();
            if (batch.length === 0) break;
            await hold(batch);
            if (disposed) break;
            speak(batch);
            continue;
          }
          const h = queue.shift();
          if (h === undefined) break;
          await hold([h]);
          if (disposed) break;
          if (reduced()) {
            speak([h]);
            continue;
          }
          await play(h);
        }
      } finally {
        running = false;
      }
    };

    // Reduced motion switched on while a light is crossing: stop it at once; play() then announces the hand-off.
    const mq = typeof matchMedia === 'function' ? matchMedia('(prefers-reduced-motion: reduce)') : null;
    const onMotion = (): void => {
      if (reduced()) current?.cancel();
    };
    mq?.addEventListener?.('change', onMotion);

    // Started on a microtask, so hand-offs pushed in the same tick are taken together.
    const off = queue.subscribe(() => queueMicrotask(() => void pump()));
    void pump();
    return () => {
      disposed = true;
      off();
      document.removeEventListener('visibilitychange', onVisible);
      mq?.removeEventListener?.('change', onMotion);
      current?.cancel();
      for (const id of timers) clearTimeout(id);
      for (const key of [...lit.keys()]) unlight(key);
    };
  }, [queue]);

  return (
    <>
      <div class="sw-spark-layer" aria-hidden="true">
        <span class="sw-spark" ref={spark} data-testid="handoff-spark" hidden />
      </div>
      <div class="sw-vh" role="status" aria-live="polite" aria-atomic="false" data-testid="stream-live">
        {lines.map((l) => (
          <p key={l.key}>{l.text}</p>
        ))}
      </div>
    </>
  );
}
