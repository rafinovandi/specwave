// The arithmetic of the crew canvas zoom (FR-39, ADR-078). Pure functions on
// numbers: no DOM, no clock, no storage. CrewCanvas.tsx wires them to the
// viewport; the tests here pin the maths without a browser.

/** The smallest and the largest zoom level, as fractions of the normal size. */
export const MIN = 0.25;
export const MAX = 2;

/** The steps of the zoom buttons and keys, the browser's familiar ladder. */
export const STEPS: readonly number[] = [0.25, 0.33, 0.5, 0.67, 0.75, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2];

/** Within this distance two levels are the same level (float noise from the wheel). */
const EPS = 1e-6;

/** `level` held inside the range; a level that is not a number reads as 100%. */
export function clamp(level: number): number {
  if (!Number.isFinite(level)) return 1;
  return Math.min(MAX, Math.max(MIN, level));
}

/** A level rounded to four decimals, so the same gesture always lands on the same number. */
export function settle(level: number): number {
  return Math.round(clamp(level) * 10000) / 10000;
}

/** The next ladder step strictly above `level`, or the maximum. A level set by the wheel (0.83) steps to the next rung (0.9). */
export function stepUp(level: number): number {
  for (const s of STEPS) if (s > level + EPS) return s;
  return MAX;
}

/** The next ladder step strictly below `level`, or the minimum. */
export function stepDown(level: number): number {
  for (let i = STEPS.length - 1; i >= 0; i--) {
    const s = STEPS[i]!;
    if (s < level - EPS) return s;
  }
  return MIN;
}

/** Pixels one wheel line and one wheel page stand for (`deltaMode` 1 and 2). */
const LINE_PX = 16;
const PAGE_PX = 800;
/** One wheel event never moves the level by more than this many pixels' worth. */
const MAX_DELTA = 60;
const SENSITIVITY = 0.002;

/**
 * The factor one Ctrl or Cmd wheel event multiplies the level by: lines count
 * 16 px and pages 800 px, one event is limited to 60 px, and a turn towards the
 * viewer (positive `deltaY`) zooms out.
 */
export function wheelFactor(deltaY: number, deltaMode: number): number {
  if (!Number.isFinite(deltaY)) return 1;
  const px = deltaMode === 1 ? deltaY * LINE_PX : deltaMode === 2 ? deltaY * PAGE_PX : deltaY;
  const d = Math.max(-MAX_DELTA, Math.min(MAX_DELTA, px));
  return Math.exp(-d * SENSITIVITY);
}

/**
 * The scroll position, on one axis, that keeps the content point under
 * `anchor` where it was when the level goes from `level` to `next`.
 *
 * `anchor` is the pointer in viewport pixels, `scroll` the current scroll,
 * and `offset` where the scaled content starts inside the scroll area (the
 * padding plus the centring margin) at `level`; `nextOffset` is the same at
 * `next` and defaults to `offset`. The content point is `(scroll + anchor -
 * offset) / level`, and it is `c * next + nextOffset - anchor` afterwards.
 */
export function zoomAt(level: number, next: number, anchor: number, scroll: number, offset: number, nextOffset: number = offset): number {
  const c = (scroll + anchor - offset) / level;
  return c * next + nextOffset - anchor;
}

/**
 * The largest level at which a crew of `contentW` by `contentH` layout pixels
 * fits in a viewport `viewW` wide and at most `viewMaxH` tall: never above 100%,
 * never below 25%. A size that is not usable leaves the other one to decide.
 */
export function fitLevel(contentW: number, contentH: number, viewW: number, viewMaxH: number): number {
  const ratio = (view: number, content: number): number => (content > 0 && view > 0 ? view / content : Number.POSITIVE_INFINITY);
  const r = Math.min(ratio(viewW, contentW), ratio(viewMaxH, contentH));
  return Number.isFinite(r) ? Math.min(1, Math.max(MIN, r)) : 1;
}

/** A rectangle in screen pixels. */
export interface Rect {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

function delta(lo: number, hi: number, viewLo: number, viewHi: number, margin: number): number {
  const room = viewHi - viewLo - 2 * margin;
  // Larger than the room: show its start (the top or left edge), never its middle.
  if (hi - lo > room) return lo - (viewLo + margin);
  if (lo < viewLo + margin) return lo - (viewLo + margin);
  if (hi > viewHi - margin) return hi - (viewHi - margin);
  return 0;
}

/**
 * The smallest scroll `{dx, dy}` that shows `card` whole inside `view` with
 * `margin` pixels to spare, or its top-left corner when it is larger than the
 * view. Both rectangles are in the same screen pixels; add the result to the
 * scroll position.
 */
export function reveal(card: Rect, view: Rect, margin = 8): { dx: number; dy: number } {
  return {
    dx: delta(card.left, card.right, view.left, view.right, margin),
    dy: delta(card.top, card.bottom, view.top, view.bottom, margin),
  };
}
