// Whether an event seen by a store observer is history or plays (design D1, D6). The hand-off feed and the
// command panel's prompt notice share this one rule, so the two never disagree about what is new.
import { isSeeking, replayActive } from './replay';
import type { CrewEvent } from './types';

/** A live event is fresh for this long on the wall clock; older ones (a reconnect's catch-up) are history. */
export const FRESH_MS = 15_000;

export interface FreshOptions {
  /** Milliseconds now; default Date.now. */
  now?: () => number;
  /** How old a live event may be and still play; default FRESH_MS. */
  freshMs?: number;
  /** Whether the page replays a recording or an export; default `replayActive`. */
  replay?: () => boolean;
  /** Whether the replay driver is folding events for a seek; default `isSeeking`. */
  seeking?: () => boolean;
}

/**
 * True when `e`, just applied by `apply` or `applyAll`, is history and plays nothing.
 *
 * In a replay or an export the recorded time is days old, so the wall clock says nothing: an event is history
 * exactly while the driver folds it for a seek, a scrub, or the export's first seek. Live, an event with no
 * usable time, or one older than `freshMs`, is history. A snapshot, a resync, and a backward seek are a `replace`
 * the observer never sees, so they play nothing either.
 */
export function isHistory(e: CrewEvent, o: FreshOptions = {}): boolean {
  if ((o.replay ?? (() => replayActive.get()))()) return (o.seeking ?? isSeeking)();
  const at = typeof e.ts === 'string' ? Date.parse(e.ts) : Number.NaN;
  if (!Number.isFinite(at)) return true;
  return at < (o.now ?? Date.now)() - (o.freshMs ?? FRESH_MS);
}
