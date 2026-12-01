// One shared one-second clock for every component that shows an age
// (approval inbox today). A single interval runs while at least one
// component is mounted, so ten cards cost one timer, not ten.
import { useEffect, useState } from 'preact/hooks';

const listeners = new Set<(now: number) => void>();
let timer: ReturnType<typeof setInterval> | null = null;

/** Starts the shared timer on the first subscriber and stops it with the last. */
export function subscribeTicker(fn: (now: number) => void, ms = 1000): () => void {
  listeners.add(fn);
  if (timer === null) {
    timer = setInterval(() => {
      const now = Date.now();
      for (const l of [...listeners]) l(now);
    }, ms);
  }
  return () => {
    listeners.delete(fn);
    if (listeners.size === 0 && timer !== null) {
      clearInterval(timer);
      timer = null;
    }
  };
}

/** Milliseconds now, refreshed once a second. Pass `fixed` to freeze it (tests). */
export function useNow(fixed?: number): number {
  const [now, setNow] = useState(fixed ?? Date.now());
  useEffect(() => {
    if (fixed !== undefined) {
      setNow(fixed);
      return undefined;
    }
    setNow(Date.now());
    return subscribeTicker(setNow);
  }, [fixed]);
  return now;
}
