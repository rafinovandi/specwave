// Wire routing for the crew canvas (FR-31). A pure function of card boxes: no DOM, no clock.
// A wire leaves its parent's bottom centre, runs only through the gaps between cards, and
// enters its child's top centre from straight above, so no part of it lies under another card
// and every visible piece joins the two cards it belongs to. The route is the cheapest
// orthogonal path (length plus a penalty per bend) on a sparse grid whose lines run through
// the gaps and the card centres; wires from one parent share a trunk when that is cheapest.

export interface Box {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

export interface Pt {
  x: number;
  y: number;
}

/** Clearance kept between a wire and any card edge, px. */
const CLEAR = 3;
/** Distance of a grid line from a card edge, px (half of the smallest layout gap). */
const LANE = 6;
/** Distance of a horizontal lane from a card edge, px. */
const LANE_Y = 10;
/** Cost of one bend, in px of extra length: fewer turns read better. */
const BEND = 24;
/** Nodes expanded per wire before the router gives up (the caller then draws a plain elbow). */
const MAX_EXPANSIONS = 30_000;
/** Beyond this many cards the grid is not built: the caller draws plain elbows (FR-31 is written for up to 50). */
export const ROUTE_MAX_CARDS = 120;

const E = 0;
const W = 1;
const S = 2;
const N = 3;
const DX = [1, -1, 0, 0];
const DY = [0, 0, 1, -1];

const round = (n: number): number => Math.round(n * 10) / 10;

function uniqueSorted(values: number[]): Float64Array {
  const v = Float64Array.from(values.map((n) => Math.round(n * 2) / 2)).sort();
  let n = 0;
  for (let i = 0; i < v.length; i++) if (i === 0 || v[i] !== v[n - 1]) v[n++] = v[i]!;
  return v.slice(0, n);
}

/** Index of the first element greater than `x` (strict). */
function upperBound(a: Float64Array, x: number): number {
  let lo = 0;
  let hi = a.length;
  while (lo < hi) {
    const m = (lo + hi) >> 1;
    if (a[m]! <= x) lo = m + 1;
    else hi = m;
  }
  return lo;
}

/** Index of the first element not less than `x`. */
function lowerBound(a: Float64Array, x: number): number {
  let lo = 0;
  let hi = a.length;
  while (lo < hi) {
    const m = (lo + hi) >> 1;
    if (a[m]! < x) lo = m + 1;
    else hi = m;
  }
  return lo;
}

/** Midlines of the gaps that follow each coordinate in `ends`, up to the next coordinate in `starts`. */
function gapMids(ends: number[], starts: number[]): number[] {
  const s = [...starts].sort((a, b) => a - b);
  const out: number[] = [];
  for (const e of ends) {
    let lo = 0;
    let hi = s.length;
    while (lo < hi) {
      const m = (lo + hi) >> 1;
      if (s[m]! <= e + 2 * LANE) lo = m + 1;
      else hi = m;
    }
    if (lo < s.length) out.push((e + s[lo]!) / 2);
  }
  return out;
}

class Heap {
  private keys: number[] = [];
  private vals: number[] = [];
  get size(): number {
    return this.keys.length;
  }
  push(key: number, val: number): void {
    const k = this.keys;
    const v = this.vals;
    let i = k.length;
    k.push(key);
    v.push(val);
    while (i > 0) {
      const p = (i - 1) >> 1;
      if (k[p]! <= key) break;
      k[i] = k[p]!;
      v[i] = v[p]!;
      i = p;
    }
    k[i] = key;
    v[i] = val;
  }
  pop(): number {
    const k = this.keys;
    const v = this.vals;
    const top = v[0]!;
    const lk = k.pop()!;
    const lv = v.pop()!;
    const n = k.length;
    if (n > 0) {
      let i = 0;
      for (;;) {
        let c = 2 * i + 1;
        if (c >= n) break;
        if (c + 1 < n && k[c + 1]! < k[c]!) c++;
        if (k[c]! >= lk) break;
        k[i] = k[c]!;
        v[i] = v[c]!;
        i = c;
      }
      k[i] = lk;
      v[i] = lv;
    }
    return top;
  }
}

export interface Router {
  /** The corner points of the wire from `from`'s bottom centre to `to`'s top centre, or null when no clear route exists. */
  route(from: string, to: string): Pt[] | null;
}

/** Builds the grid for these card boxes (stage coordinates, px). */
export function createRouter(boxes: ReadonlyMap<string, Box>): Router {
  const ids = [...boxes.keys()];
  const all = ids.map((id) => boxes.get(id)!);
  const lefts = all.map((b) => b.left);
  const rights = all.map((b) => b.right);
  const tops = all.map((b) => b.top);
  const bottoms = all.map((b) => b.bottom);

  const xs = uniqueSorted([
    ...lefts.map((v) => v - LANE),
    ...rights.map((v) => v + LANE),
    ...all.map((b) => (b.left + b.right) / 2),
    ...gapMids(rights, lefts),
  ]);
  const ys = uniqueSorted([
    ...tops.map((v) => v - LANE_Y),
    ...bottoms.map((v) => v + LANE_Y),
    ...gapMids(bottoms, tops),
  ]);
  const nx = xs.length;
  const ny = ys.length;

  const nodeBlocked = new Uint8Array(nx * ny);
  const hBlocked = new Uint8Array(nx * ny); // edge (i,j)-(i+1,j)
  const vBlocked = new Uint8Array(nx * ny); // edge (i,j)-(i,j+1)
  for (const b of all) {
    const L = b.left - CLEAR;
    const R = b.right + CLEAR;
    const T = b.top - CLEAR;
    const B = b.bottom + CLEAR;
    const i0 = upperBound(xs, L); // first x > L
    const i1 = lowerBound(xs, R) - 1; // last x < R
    const j0 = upperBound(ys, T);
    const j1 = lowerBound(ys, B) - 1;
    for (let j = j0; j <= j1; j++) {
      for (let i = i0; i <= i1; i++) nodeBlocked[j * nx + i] = 1;
      for (let i = Math.max(0, i0 - 1); i <= Math.min(nx - 2, i1); i++) hBlocked[j * nx + i] = 1;
    }
    for (let i = i0; i <= i1; i++) {
      for (let j = Math.max(0, j0 - 1); j <= Math.min(ny - 2, j1); j++) vBlocked[j * nx + i] = 1;
    }
  }

  /** A vertical run at `x` from `y1` to `y2` touches no card but `skip` (inflated by CLEAR). */
  const clearVertical = (x: number, y1: number, y2: number, skip: number): boolean => {
    const lo = Math.min(y1, y2);
    const hi = Math.max(y1, y2);
    for (let k = 0; k < all.length; k++) {
      if (k === skip) continue;
      const b = all[k]!;
      if (x > b.left - CLEAR && x < b.right + CLEAR && lo < b.bottom + CLEAR && hi > b.top - CLEAR) return false;
    }
    return true;
  };

  const route = (from: string, to: string): Pt[] | null => {
    const a = boxes.get(from);
    const b = boxes.get(to);
    if (a === undefined || b === undefined) return null;
    const pk = ids.indexOf(from);
    const ck = ids.indexOf(to);
    const px = (a.left + a.right) / 2;
    const pb = a.bottom;
    const cx = (b.left + b.right) / 2;
    const ct = b.top;
    const si = lowerBound(xs, Math.round(px * 2) / 2);
    const gi = lowerBound(xs, Math.round(cx * 2) / 2);
    // First lane below the parent, last lane above the child.
    const sj = upperBound(ys, pb + 2);
    const gj = lowerBound(ys, ct - 2) - 1;
    if (sj >= ny || gj < 0 || si >= nx || gi >= nx) return null;
    if (nodeBlocked[sj * nx + si] === 1 || nodeBlocked[gj * nx + gi] === 1) return null;
    if (!clearVertical(px, pb, ys[sj]!, pk) || !clearVertical(cx, ys[gj]!, ct, ck)) return null;

    const goalX = xs[gi]!;
    const goalY = ys[gj]!;
    const h = (i: number, j: number): number => Math.abs(xs[i]! - goalX) + Math.abs(ys[j]! - goalY);
    const g = new Float64Array(nx * ny * 4).fill(Infinity);
    const from_ = new Int32Array(nx * ny * 4).fill(-1);
    const done = new Uint8Array(nx * ny * 4);
    const heap = new Heap();
    const start = (sj * nx + si) * 4 + S;
    g[start] = ys[sj]! - pb;
    heap.push(g[start]! + h(si, sj), start);

    let expansions = 0;
    let end = -1;
    while (heap.size > 0) {
      const cur = heap.pop();
      if (done[cur] === 1) continue;
      done[cur] = 1;
      const dir = cur & 3;
      const node = cur >> 2;
      const i = node % nx;
      const j = (node - i) / nx;
      if (i === gi && j === gj && dir === S) {
        end = cur;
        break;
      }
      if (++expansions > MAX_EXPANSIONS) return null;
      const gc = g[cur]!;
      const relax = (state: number, cost: number): void => {
        if (cost < g[state]!) {
          g[state] = cost;
          from_[state] = cur;
          const n = state >> 2;
          const ni = n % nx;
          heap.push(cost + h(ni, (n - ni) / nx), state);
        }
      };
      if (i === gi && j === gj) relax(node * 4 + S, gc + BEND);
      for (let d = 0; d < 4; d++) {
        const ni = i + DX[d]!;
        const nj = j + DY[d]!;
        if (ni < 0 || nj < 0 || ni >= nx || nj >= ny) continue;
        if (nodeBlocked[nj * nx + ni] === 1) continue;
        const edge = d === E ? hBlocked[j * nx + i] : d === W ? hBlocked[j * nx + ni] : d === S ? vBlocked[j * nx + i] : vBlocked[nj * nx + i];
        if (edge === 1) continue;
        const len = Math.abs(xs[ni]! - xs[i]!) + Math.abs(ys[nj]! - ys[j]!);
        relax((nj * nx + ni) * 4 + d, gc + len + (d === dir ? 0 : BEND));
      }
    }
    if (end < 0) return null;

    const pts: Pt[] = [{ x: cx, y: ct }];
    for (let s = end; s >= 0; s = from_[s]!) {
      const n = s >> 2;
      const i = n % nx;
      pts.push({ x: xs[i]!, y: ys[(n - i) / nx]! });
    }
    pts.push({ x: px, y: pb });
    pts.reverse();
    // The start and end columns are the card centres exactly, not the rounded grid lines.
    pts[1]!.x = px;
    pts[pts.length - 2]!.x = cx;
    return simplify(pts);
  };

  return { route };
}

/** Drops repeated points and the middle point of every straight run. */
function simplify(pts: Pt[]): Pt[] {
  const out: Pt[] = [];
  for (const p of pts) {
    const last = out[out.length - 1];
    if (last !== undefined && Math.abs(last.x - p.x) < 0.01 && Math.abs(last.y - p.y) < 0.01) continue;
    out.push({ x: p.x, y: p.y });
  }
  const res: Pt[] = [];
  for (let k = 0; k < out.length; k++) {
    const p = out[k]!;
    const a = res[res.length - 1];
    const c = out[k + 1];
    if (a !== undefined && c !== undefined) {
      const sameX = Math.abs(a.x - p.x) < 0.01 && Math.abs(p.x - c.x) < 0.01;
      const sameY = Math.abs(a.y - p.y) < 0.01 && Math.abs(p.y - c.y) < 0.01;
      if (sameX || sameY) continue;
    }
    res.push(p);
  }
  return res;
}

/** An SVG path through `pts` with rounded corners. */
export function polylinePath(pts: Pt[], radius = 8): string {
  const first = pts[0];
  if (first === undefined) return '';
  let d = `M${round(first.x)} ${round(first.y)}`;
  for (let k = 1; k < pts.length; k++) {
    const p = pts[k]!;
    const next = pts[k + 1];
    if (next === undefined) {
      d += `L${round(p.x)} ${round(p.y)}`;
      break;
    }
    const prev = pts[k - 1]!;
    const lin = Math.hypot(p.x - prev.x, p.y - prev.y);
    const lout = Math.hypot(next.x - p.x, next.y - p.y);
    const c = Math.min(radius, lin / 2, lout / 2);
    const bx = p.x + ((prev.x - p.x) / lin) * c;
    const by = p.y + ((prev.y - p.y) / lin) * c;
    const ax = p.x + ((next.x - p.x) / lout) * c;
    const ay = p.y + ((next.y - p.y) / lout) * c;
    d += `L${round(bx)} ${round(by)}Q${round(p.x)} ${round(p.y)} ${round(ax)} ${round(ay)}`;
  }
  return d;
}
