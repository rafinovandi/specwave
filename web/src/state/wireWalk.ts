// Where a hand-off light travels on the crew canvas (FR-43, ARCHITECTURE §12). It walks the wires the canvas
// draws: from the sender's card up to the nearest card both share, then down to the receiver's, hop by hop. The
// default walker reads the rendered DOM only (card `data-key`, `data-agent-id`, `data-agent-members`, and the
// `data-from` and `data-to` of each wire), so it follows collapsed runs, the change scope, the router's bends, and
// the zoom without any coordinate maths of its own. A context carries the walker so tests can supply a fixed one.
import { createContext } from 'preact';

export interface Point {
  x: number;
  y: number;
}

/** A card the light reaches: its key (`data-key`) and how far along the walk it is, 0 at the sender and 1 at the receiver. */
export interface WalkStop {
  key: string;
  offset: number;
}

export interface Walk {
  /** The polyline in stage coordinates, from the sender's card to the receiver's. Empty when both are one card. */
  points: Point[];
  /** Every card on the way, in order, the sender's first and the receiver's last. One stop when both are one card. */
  stops: WalkStop[];
  /** False while a wire it follows has no path yet (a card just drawn), so the caller may wait a moment for it. */
  settled: boolean;
}

export interface WireWalker {
  /** The walk from one agent's card to another's, or null when either card is not rendered (the hand-off is skipped silently). */
  walk(from: string, to: string): Walk | null;
  /** The element of a card by its key, to light it; absent from a fixed test walker. */
  card?(key: string): HTMLElement | null;
}

/** The attribute a crew card carries so the walker can find it: the agent it shows. */
export const AGENT_ATTR = 'data-agent-id';
/**
 * The other agents a run-group card stands for (FR-32), as a JSON array of ids. A hand-off to or from an
 * earlier run of a grouped agent starts or ends at the group's one card.
 */
export const MEMBERS_ATTR = 'data-agent-members';
/** The attribute every card (agent, run group, workflow run) carries: its key in the crew tree. */
export const KEY_ATTR = 'data-key';

/** The most points taken from one wire. */
export const MAX_POINTS_PER_HOP = 48;
/** The deepest chain the walker climbs, a guard against a cycle in hand-built markup. */
const MAX_DEPTH = 64;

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
function cardOfAgent(doc: Document, id: string): HTMLElement | null {
  // An agent id is any string from the log, so compare it as text rather than build a selector.
  let grouped: HTMLElement | null = null;
  for (const el of doc.querySelectorAll<HTMLElement>(`[${AGENT_ATTR}], [${MEMBERS_ATTR}]`)) {
    if (el.getAttribute(KEY_ATTR) === null) continue;
    if (el.getAttribute(AGENT_ATTR) === id) return el;
    if (grouped === null && members(el).includes(id)) grouped = el;
  }
  return grouped;
}

function cardOfKey(doc: Document, key: string): HTMLElement | null {
  for (const el of doc.querySelectorAll<HTMLElement>(`[${KEY_ATTR}]`)) if (el.getAttribute(KEY_ATTR) === key) return el;
  return null;
}

/** The centre of a card in stage coordinates, or null when it has no box. Entry transforms are taken out, and the zoom divided out. */
function anchor(el: HTMLElement): Point | null {
  const stage = el.closest<HTMLElement>('.sw-crew__stage');
  const r = el.getBoundingClientRect();
  if (stage === null || (r.width === 0 && r.height === 0)) return null;
  const base = stage.getBoundingClientRect();
  const w = stage.offsetWidth;
  const s = w > 0 && base.width > 0 ? base.width / w : 1;
  const [tx, ty] = translation(getComputedStyle(el).transform);
  return { x: (r.left - base.left) / s - tx + r.width / s / 2, y: (r.top - base.top) / s - ty + r.height / s / 2 };
}

/**
 * The first and last point of an SVG path's `d`, for a browser without `getTotalLength` (and the test DOM). Reads
 * the absolute commands the canvas writes (M, L, H, V, Q, C); anything else gives null.
 */
export function pathEnds(d: string): [Point, Point] | null {
  const cmds = d.match(/[A-Za-z][^A-Za-z]*/g);
  if (cmds === null) return null;
  let cur: Point | null = null;
  let start: Point | null = null;
  for (const c of cmds) {
    const op = c[0]!;
    const n = (c.slice(1).match(/-?\d*\.?\d+/g) ?? []).map(Number);
    switch (op) {
      case 'M':
      case 'L':
        if (n.length < 2) return null;
        cur = { x: n[n.length - 2]!, y: n[n.length - 1]! };
        break;
      case 'Q':
      case 'C':
        if (n.length < 4 || cur === null) return null;
        cur = { x: n[n.length - 2]!, y: n[n.length - 1]! };
        break;
      case 'H':
        if (n.length < 1 || cur === null) return null;
        cur = { x: n[n.length - 1]!, y: cur.y };
        break;
      case 'V':
        if (n.length < 1 || cur === null) return null;
        cur = { x: cur.x, y: n[n.length - 1]! };
        break;
      case 'Z':
      case 'z':
        break;
      default:
        return null;
    }
    start ??= cur;
  }
  return start === null || cur === null ? null : [start, cur];
}

/** The points of a wire's path from its start to its end, at most `MAX_POINTS_PER_HOP`; null when it has no path yet. */
function sample(path: SVGPathElement): Point[] | null {
  const d = path.getAttribute('d') ?? '';
  if (d === '') return null;
  if (typeof path.getTotalLength === 'function' && typeof path.getPointAtLength === 'function') {
    try {
      const len = path.getTotalLength();
      if (Number.isFinite(len) && len > 0) {
        const n = Math.max(2, Math.min(MAX_POINTS_PER_HOP, Math.ceil(len / 12) + 1));
        const out: Point[] = [];
        for (let i = 0; i < n; i++) {
          const p = path.getPointAtLength((len * i) / (n - 1));
          out.push({ x: p.x, y: p.y });
        }
        return out;
      }
    } catch {
      // Fall through to the end points.
    }
  }
  const ends = pathEnds(d);
  return ends === null ? null : [ends[0], ends[1]];
}

/** The keys from `key` up to the root, following each wire's `data-from`. */
function chainOf(key: string, parentOf: Map<string, string>): string[] {
  const out = [key];
  const seen = new Set(out);
  for (let k = parentOf.get(key); k !== undefined && !seen.has(k) && out.length < MAX_DEPTH; k = parentOf.get(k)) {
    out.push(k);
    seen.add(k);
  }
  return out;
}

/**
 * The walker over the rendered canvas. Cards are found by `data-agent-id`, then `data-agent-members`; parents by the
 * `path.sw-wire[data-to=<key>]` wires. Two cards with no card in common get one straight segment between their
 * centres, and a wire with no path yet is replaced by a straight hop and reported as not settled.
 */
export function domWalker(doc: Document | null = typeof document === 'undefined' ? null : document): WireWalker {
  return {
    card(key) {
      return doc === null ? null : cardOfKey(doc, key);
    },
    walk(from, to) {
      if (doc === null || from === '' || to === '') return null;
      const a = cardOfAgent(doc, from);
      const b = cardOfAgent(doc, to);
      const aKey = a?.getAttribute(KEY_ATTR);
      const bKey = b?.getAttribute(KEY_ATTR);
      if (a === null || b === null || aKey == null || bKey == null) return null;
      if (aKey === bKey) return { points: [], stops: [{ key: aKey, offset: 0 }], settled: true };

      const wires = new Map<string, SVGPathElement>();
      const parentOf = new Map<string, string>();
      for (const w of doc.querySelectorAll<SVGPathElement>('path.sw-wire[data-to]')) {
        const child = w.getAttribute('data-to');
        const parent = w.getAttribute('data-from');
        if (child === null || parent === null) continue;
        wires.set(child, w);
        parentOf.set(child, parent);
      }
      const up = chainOf(aKey, parentOf);
      const down = chainOf(bKey, parentOf);
      const downSet = new Set(down);
      const ia = up.findIndex((k) => downSet.has(k));

      // The hops in order: [from key, to key, wire, reversed].
      const hops: { from: string; to: string; wire: SVGPathElement | undefined; reversed: boolean }[] = [];
      if (ia >= 0) {
        const ib = down.indexOf(up[ia]!);
        for (let i = 0; i < ia; i++) hops.push({ from: up[i]!, to: up[i + 1]!, wire: wires.get(up[i]!), reversed: true });
        for (let j = ib - 1; j >= 0; j--) hops.push({ from: down[j + 1]!, to: down[j]!, wire: wires.get(down[j]!), reversed: false });
      } else {
        hops.push({ from: aKey, to: bKey, wire: undefined, reversed: false });
      }

      let settled = true;
      const points: Point[] = [];
      const ends: { key: string; at: number }[] = [{ key: aKey, at: 0 }];
      let length = 0;
      const add = (p: Point): void => {
        const last = points[points.length - 1];
        if (last !== undefined) {
          const d = Math.hypot(p.x - last.x, p.y - last.y);
          if (d === 0) return;
          length += d;
        }
        points.push(p);
      };
      for (const hop of hops) {
        let pts = hop.wire === undefined ? null : sample(hop.wire);
        if (pts !== null && hop.reversed) pts = [...pts].reverse();
        if (pts === null) {
          // A wire not drawn yet, or no common card: a straight hop between the two cards.
          if (hop.wire !== undefined) settled = false;
          const pa = anchor(cardOfKey(doc, hop.from) ?? a);
          const pb = anchor(cardOfKey(doc, hop.to) ?? b);
          if (pa === null || pb === null) return null;
          pts = [pa, pb];
        }
        for (const p of pts) add(p);
        ends.push({ key: hop.to, at: length });
      }
      if (points.length < 2) return null;
      const total = length > 0 ? length : 1;
      return { points, stops: ends.map((e) => ({ key: e.key, offset: Math.min(1, e.at / total) })), settled };
    },
  };
}

/** The default walker reads the page; the crew canvas needs no provider. */
export const WireWalkContext = createContext<WireWalker>(domWalker());
