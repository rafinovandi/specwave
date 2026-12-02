// Reading the projection's message ring for the stream (FR-42).
import { has } from './store';
import type { Message, State } from './types';

/** The most messages the list keeps in the DOM (FR-42). */
export const LIST_CAP = 150;

/**
 * The messages of one change, newest first, at most `cap` of them. The ring
 * is oldest first, so this walks back from the end and stops at the cap.
 * An empty `changeId` is the Unassigned group (FR-33). With `withUnassigned`,
 * the messages that have no change come with those of `changeId`: the server
 * writes a change on a message only from a stage signal, so in a real session
 * most messages are Unassigned and would never show under a change (FR-25).
 */
export function listMessages(state: State, changeId: string, cap: number = LIST_CAP, withUnassigned = false): Message[] {
  const out: Message[] = [];
  const ring = state.messages;
  for (let i = ring.length - 1; i >= 0 && out.length < cap; i--) {
    const m = ring[i]!;
    if (m.change_id === changeId || (withUnassigned && m.change_id === '')) out.push(m);
  }
  return out;
}

/**
 * The change the stream follows when none is chosen: the one the newest
 * message belongs to, else the first change by order, else Unassigned. The
 * stream uses it only when state/selection.ts has no change to select (no
 * change is known yet); it also takes the choice as a prop.
 */
export function defaultChange(state: State): string {
  const ring = state.messages;
  if (ring.length > 0) return ring[ring.length - 1]!.change_id;
  let best: string | null = null;
  let bestOrder = Infinity;
  for (const id of Object.keys(state.changes)) {
    const c = state.changes[id]!;
    if (c.order < bestOrder) {
      best = id;
      bestOrder = c.order;
    }
  }
  return best !== null && has(state.changes, best) ? best : '';
}
