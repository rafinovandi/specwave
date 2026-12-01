import { useContext, useEffect, useRef, useState } from 'preact/hooks';
import { HANDOFF_CAP, type HandoffQueue } from '../state/handoffQueue';
import { WireGeometryContext, type Point } from '../state/wireGeometry';
import { shortKind } from './messageIcons';
import { announcement } from './messageText';

/** How long one hand-off takes to cross its wire. */
export const SPARK_MS = 700;
/** With this many hand-offs waiting, each plays at half the time so the queue clears. */
const BUSY = 5;

const reduced = (): boolean =>
  typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

/** Keyframes along a polyline, spaced by length so the spark moves at a steady speed. */
function frames(path: Point[]): Keyframe[] {
  const lengths = [0];
  for (let i = 1; i < path.length; i++) {
    lengths.push(lengths[i - 1]! + Math.hypot(path[i]!.x - path[i - 1]!.x, path[i]!.y - path[i - 1]!.y));
  }
  const total = lengths[lengths.length - 1]! || 1;
  return path.map((p, i) => ({ transform: `translate(${p.x}px, ${p.y}px)`, offset: lengths[i]! / total }));
}

interface Line {
  key: number;
  text: string;
}

/**
 * Plays queued hand-offs one at a time as a spark along the wire from the
 * sender's card to the receiver's (FR-43). The path comes from the wire
 * geometry context; a hand-off whose card is not on screen is skipped
 * silently. The spark is a Web Animations API animation on one element, so
 * no stylesheet rule or inline style is involved.
 *
 * With `prefers-reduced-motion: reduce` nothing is animated: each queued
 * hand-off is announced in a polite live region instead (NFR-09).
 */
export function HandoffSpark({ queue }: { queue: HandoffQueue }) {
  const geometry = useContext(WireGeometryContext);
  const geometryRef = useRef(geometry);
  geometryRef.current = geometry;
  const spark = useRef<HTMLSpanElement>(null);
  const [lines, setLines] = useState<Line[]>([]);
  const seq = useRef(0);

  useEffect(() => {
    let disposed = false;
    let running = false;
    let current: Animation | null = null;

    // Lines are added, not replaced, so a burst is heard whole; the oldest go once more than the queue's cap are listed.
    const announce = (texts: string[]): void => {
      setLines((old) => [...old, ...texts.map((text) => ({ key: ++seq.current, text }))].slice(-HANDOFF_CAP));
    };

    const play = async (from: string, to: string, kind: string): Promise<void> => {
      const el = spark.current;
      const path = geometryRef.current.path(from, to);
      if (el === null || path === null || path.length < 2 || typeof el.animate !== 'function') return;
      el.setAttribute('data-kind', shortKind(kind));
      el.hidden = false;
      const ms = queue.size >= BUSY ? SPARK_MS / 2 : SPARK_MS;
      try {
        current = el.animate(frames(path), { duration: ms, easing: 'ease-in-out' });
        await current.finished;
      } catch {
        // Cancelled by unmount: nothing to do.
      } finally {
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
            announce(batch.map(announcement));
            continue;
          }
          const h = queue.shift();
          if (h === undefined) break;
          await play(h.from, h.to, h.kind);
        }
      } finally {
        running = false;
      }
    };

    // Started on a microtask, so hand-offs pushed in the same tick are taken together.
    const off = queue.subscribe(() => queueMicrotask(() => void pump()));
    void pump();
    return () => {
      disposed = true;
      off();
      current?.cancel();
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
