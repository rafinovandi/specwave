// Where the crew canvas draws each agent, as the hand-off spark needs it
// (ARCHITECTURE §12). The spark asks for the points of the wire from one
// agent's card to another's, in viewport coordinates. A context carries the
// answer, so the crew canvas can supply its own (curved wires, a scrolled
// canvas) and tests can supply a fixed one.
import { createContext } from 'preact';

export interface Point {
  x: number;
  y: number;
}

export interface WireGeometry {
  /**
   * The points a spark follows from the sender's card to the receiver's, at
   * least two, or null when either card is not rendered (the hand-off is then
   * skipped silently).
   */
  path(from: string, to: string): Point[] | null;
}

/** The attribute a crew card carries so the default geometry can find it: the agent it shows. */
export const AGENT_ATTR = 'data-agent-id';
/**
 * The other agents a run-group card stands for (FR-32), as a JSON array of ids. A hand-off to or from an
 * earlier run of a grouped agent starts or ends at the group's one card.
 */
export const MEMBERS_ATTR = 'data-agent-members';

/** The x and y translation of a computed `transform` value (`none` or a 2D matrix), 0 and 0 otherwise. */
export function translation(transform: string): [number, number] {
  const m = /^matrix\(([^)]*)\)$/.exec(transform.trim());
  if (m === null) return [0, 0];
  const v = m[1]!.split(',').map((n) => Number.parseFloat(n));
  const tx = v[4];
  const ty = v[5];
  return v.length === 6 && tx !== undefined && ty !== undefined && Number.isFinite(tx) && Number.isFinite(ty) ? [tx, ty] : [0, 0];
}

function members(el: Element): string[] {
  const raw = el.getAttribute(MEMBERS_ATTR);
  if (raw === null) return [];
  try {
    const v: unknown = JSON.parse(raw);
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

/** The card for an agent: the one showing it, else the run-group card that lists it. */
function cardOf(id: string): Element | null {
  // An agent id is any string from the log, so compare it as text rather than build a selector.
  let grouped: Element | null = null;
  for (const el of document.querySelectorAll(`[${AGENT_ATTR}], [${MEMBERS_ATTR}]`)) {
    if (el.getAttribute(AGENT_ATTR) === id) return el;
    if (grouped === null && members(el).includes(id)) grouped = el;
  }
  return grouped;
}

/** Whether `p` is inside every ancestor that clips its content (a scrolled canvas hides cards outside its box). */
function unclipped(el: Element, p: Point): boolean {
  // The page itself is not a clip: a card below the fold still anchors a spark that crosses the visible part.
  for (let a = el.parentElement; a !== null && a !== document.body && a !== document.documentElement; a = a.parentElement) {
    const s = getComputedStyle(a);
    if (s.overflowX === 'visible' && s.overflowY === 'visible') continue;
    const r = a.getBoundingClientRect();
    if (p.x < r.left || p.x > r.right || p.y < r.top || p.y > r.bottom) return false;
  }
  return true;
}

/**
 * The resting centre of an agent's card in viewport coordinates, or null when no card shows it, it has no
 * box, or its centre is scrolled out of view. A card's entry animation moves it by a transform, which is
 * taken back out, so a spark meets the card where it settles (as the crew canvas does for its wires).
 */
function centre(id: string): Point | null {
  if (typeof document === 'undefined' || id === '') return null;
  const el = cardOf(id);
  if (el === null) return null;
  const r = el.getBoundingClientRect();
  if (r.width === 0 && r.height === 0) return null;
  const [tx, ty] = translation(getComputedStyle(el).transform);
  // The translation is in the card's own pixels; a zoomed canvas (FR-39) draws them scaled, which the box shows.
  const w = el instanceof HTMLElement ? el.offsetWidth : 0;
  const k = w > 0 && r.width > 0 ? r.width / w : 1;
  const p = { x: r.left - tx * k + r.width / 2, y: r.top - ty * k + r.height / 2 };
  return unclipped(el, p) ? p : null;
}

/** The default: a straight line between the centres of the two cards found by `data-agent-id` (or `data-agent-members`). */
export const domGeometry: WireGeometry = {
  path(from, to) {
    const a = centre(from);
    const b = centre(to);
    return a !== null && b !== null && from !== to ? [a, b] : null;
  },
};

export const WireGeometryContext = createContext<WireGeometry>(domGeometry);
