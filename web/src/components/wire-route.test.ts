import { describe, expect, it } from 'vitest';
import { performance } from 'node:perf_hooks';
import { type Box, createRouter, polylinePath, type Pt, ROUTE_MAX_CARDS } from './wire-route';

// crew-canvas › Parent links drawn as wires: a wire joins its two cards and never runs under a third.
const W = 240;
const H = 90;
const card = (left: number, top: number, w = W): Box => ({ left, top, right: left + w, bottom: top + H });

/** Cards in rows that wrap at `width`, 12 px apart across and 20 px apart down, from `top`. */
function wrapRow(keys: string[], left: number, top: number, width: number, boxes: Map<string, Box>): number {
  const per = Math.max(1, Math.floor((width + 12) / (W + 12)));
  let bottom = top;
  keys.forEach((k, i) => {
    const row = Math.floor(i / per);
    const rowCount = Math.min(per, keys.length - row * per);
    const rowWidth = rowCount * W + (rowCount - 1) * 12;
    const x0 = left + (width - rowWidth) / 2 + (i % per) * (W + 12);
    const b = card(x0, top + row * (H + 20));
    boxes.set(k, b);
    bottom = Math.max(bottom, b.bottom);
  });
  return bottom;
}

function sample(pts: Pt[], step = 2): Pt[] {
  const out: Pt[] = [];
  for (let k = 1; k < pts.length; k++) {
    const a = pts[k - 1]!;
    const b = pts[k]!;
    const n = Math.max(1, Math.ceil(Math.hypot(b.x - a.x, b.y - a.y) / step));
    for (let s = 0; s <= n; s++) out.push({ x: a.x + ((b.x - a.x) * s) / n, y: a.y + ((b.y - a.y) * s) / n });
  }
  return out;
}

/** Throws a message when the wire does not start and end on its cards or runs under another card. */
function check(boxes: Map<string, Box>, from: string, to: string, pts: Pt[] | null): void {
  if (pts === null) throw new Error(`${from} -> ${to}: no route`);
  const a = boxes.get(from)!;
  const b = boxes.get(to)!;
  const first = pts[0]!;
  const last = pts[pts.length - 1]!;
  expect(Math.hypot(first.x - (a.left + a.right) / 2, first.y - a.bottom), `${from} -> ${to} start`).toBeLessThan(0.01);
  expect(Math.hypot(last.x - (b.left + b.right) / 2, last.y - b.top), `${from} -> ${to} end`).toBeLessThan(0.01);
  for (let k = 1; k < pts.length; k++) {
    const dx = Math.abs(pts[k]!.x - pts[k - 1]!.x);
    const dy = Math.abs(pts[k]!.y - pts[k - 1]!.y);
    expect(Math.min(dx, dy), `${from} -> ${to} segment ${k} is orthogonal`).toBeLessThan(1);
  }
  for (const p of sample(pts)) {
    for (const [k, r] of boxes) {
      if (k === from || k === to) continue;
      const under = p.x > r.left && p.x < r.right && p.y > r.top && p.y < r.bottom;
      if (under) throw new Error(`${from} -> ${to}: runs under ${k} at ${p.x.toFixed(1)},${p.y.toFixed(1)}`);
    }
  }
  // Never through the end cards either, except at the two ends.
  for (const p of sample(pts)) {
    if (p.y > a.top + 1 && p.y < a.bottom - 1 && p.x > a.left + 1 && p.x < a.right - 1) throw new Error(`${from} -> ${to}: runs through its parent`);
    if (p.y > b.top + 1 && p.y < b.bottom - 1 && p.x > b.left + 1 && p.x < b.right - 1) throw new Error(`${from} -> ${to}: runs through its child`);
  }
}

describe('createRouter', () => {
  it('draws a straight wire down for a child directly below', () => {
    const boxes = new Map([['a', card(100, 0)], ['b', card(100, 110)]]);
    const pts = createRouter(boxes).route('a', 'b');
    check(boxes, 'a', 'b', pts);
    expect(pts).toHaveLength(2);
  });

  it('keeps a six-way fan-out at 400 px, one card per line, clear of the cards between', () => {
    const boxes = new Map<string, Box>();
    boxes.set('main', card(10, 0, 352));
    const keys = [1, 2, 3, 4, 5, 6].map((n) => `k${n}`);
    // Section: 8 px padding inside a 1 px border; cards fill the width.
    let top = 90 + 24 + 8 + 16 + 20;
    for (const k of keys) {
      boxes.set(k, card(19, top, 334));
      top += H + 20;
    }
    const r = createRouter(boxes);
    for (const k of keys) check(boxes, 'main', k, r.route('main', k));
  });

  it('routes a nested child below every line of the depth above', () => {
    const boxes = new Map<string, Box>();
    boxes.set('main', card(520, 0));
    const bottom = wrapRow(['a', 'b', 'c', 'd', 'e', 'f'], 20, 130, 1200, boxes);
    boxes.set('child', card(520, bottom + 20));
    const r = createRouter(boxes);
    for (const k of ['a', 'b', 'c', 'd', 'e', 'f']) check(boxes, 'main', k, r.route('main', k));
    for (const k of ['a', 'c', 'e']) check(boxes, k, 'child', r.route(k, 'child'));
  });

  it('routes into a later section stacked under an earlier one', () => {
    const boxes = new Map<string, Box>();
    boxes.set('main', card(100, 0));
    boxes.set('x1', card(20, 130));
    boxes.set('x2', card(272, 130));
    boxes.set('x3', card(20, 240));
    boxes.set('y1', card(150, 370));
    const r = createRouter(boxes);
    check(boxes, 'main', 'y1', r.route('main', 'y1'));
    check(boxes, 'x1', 'x3', r.route('x1', 'x3'));
  });

  it('routes to a child that is not below its parent', () => {
    const boxes = new Map<string, Box>();
    boxes.set('main', card(300, 0));
    boxes.set('p', card(20, 130));
    boxes.set('q', card(400, 130));
    boxes.set('c', card(400, 240));
    boxes.set('d', card(20, 240));
    const r = createRouter(boxes);
    check(boxes, 'p', 'c', r.route('p', 'c'));
    check(boxes, 'q', 'd', r.route('q', 'd'));
  });

  it('returns null for a card it does not know', () => {
    const boxes = new Map([['a', card(0, 0)], ['b', card(0, 110)]]);
    expect(createRouter(boxes).route('a', 'zz')).toBeNull();
  });

  it('is deterministic', () => {
    const boxes = new Map<string, Box>();
    boxes.set('main', card(400, 0));
    wrapRow(['a', 'b', 'c', 'd', 'e'], 0, 130, 900, boxes);
    const one = createRouter(boxes).route('main', 'e');
    const two = createRouter(boxes).route('main', 'e');
    expect(polylinePath(one!)).toBe(polylinePath(two!));
  });

  it('routes every wire of a 50-card crew without crossing a card, inside a frame budget', () => {
    const boxes = new Map<string, Box>();
    boxes.set('main', card(560, 0));
    let top = 130;
    const sections: string[][] = [];
    for (let s = 0; s < 4; s++) sections.push(Array.from({ length: s === 3 ? 14 : 12 }, (_, i) => `s${s}-${i}`));
    // Two sections side by side on the first band, two on the second.
    let bottom = 0;
    sections.forEach((keys, s) => {
      const side = s % 2;
      if (s === 2) top = bottom + 40;
      const b = wrapRow(keys, side * 640, top, 620, boxes);
      bottom = Math.max(bottom, b);
    });
    const kids = [...boxes.keys()].filter((k) => k !== 'main');
    expect(kids).toHaveLength(50);
    // Every fifth card has a child among the others (a nested wire).
    const jobs: [string, string][] = kids.map((k) => ['main', k]);
    for (let i = 4; i < kids.length; i += 5) jobs.push([kids[i - 1]!, kids[i]!]);
    const t0 = performance.now();
    const r = createRouter(boxes);
    const routed = jobs.map(([a, b]) => [a, b, r.route(a, b)] as const);
    const ms = performance.now() - t0;
    console.log(`routeWires(51 cards, ${jobs.length} wires): ${ms.toFixed(1)} ms`);
    for (const [a, b, pts] of routed) check(boxes, a, b, pts);
    expect(ms).toBeLessThan(250);
  });

  it('has a card cap that keeps the grid small', () => {
    expect(ROUTE_MAX_CARDS).toBeGreaterThanOrEqual(51);
  });
});

describe('polylinePath', () => {
  it('rounds the corners and ends on the last point', () => {
    const d = polylinePath([{ x: 0, y: 0 }, { x: 0, y: 40 }, { x: 60, y: 40 }, { x: 60, y: 80 }]);
    expect(d.startsWith('M0 0L0 32Q0 40 8 40')).toBe(true);
    expect(d.endsWith('L60 80')).toBe(true);
  });
});
