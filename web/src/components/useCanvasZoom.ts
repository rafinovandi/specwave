// Zoom, pan, fit, and keep-in-view for the crew canvas (FR-39, ADR-078).
//
// The DOM is viewport (native scroll) > sizer > stage. The stage keeps the
// layout it has at 100% and is scaled by a CSS transform; the sizer has the
// scaled size, so the browser's own scroll range, scrollbars, and touch
// scrolling match what is drawn. The level lives in `crewZoom` (memory only);
// the maths is in `crew-zoom.ts`. Every write to the DOM goes through the
// CSSOM (`style.setProperty`, `style.width`), which a strict CSP allows; no
// style attribute is ever set. Nothing here animates: a level and a scroll
// are applied in one step (NFR-09).
import { useEffect, useLayoutEffect, useRef } from 'preact/hooks';
import { createObservable, type Observable } from '../state/observable';
import { crewZoom } from '../state/view';
import { clamp, fitLevel, reveal, settle, stepDown, stepUp, wheelFactor, zoomAt, type Rect } from './crew-zoom';

/** The buttons of the toolbar act through these. */
export interface ZoomControls {
  zoomIn(): void;
  zoomOut(): void;
  reset(): void;
  fit(): void;
}

export interface CanvasZoom {
  /** The level to announce, or null before there is one. Buttons and keys set it at once; a wheel or pinch after it settles. */
  announced: Observable<number | null>;
  controls: ZoomControls;
  /** The `+`, `-`, and `0` keys inside the canvas; true when the key was taken. */
  onKey(e: KeyboardEvent): boolean;
  /**
   * Scrolls a card that just got keyboard focus into view, without changing the level. `inset` is the width, at
   * the inline end, that something over the viewport covers (the detail drawer, ADR-080): the card is brought
   * into the free part.
   */
  revealCard(el: HTMLElement, inset?: number): void;
  viewport: { current: HTMLDivElement | null };
  sizer: { current: HTMLDivElement | null };
}

/** A press that moves less than this many pixels is a click, not a pan. */
const PAN_THRESHOLD = 4;
/** A wheel or pinch announces its level this long after the last event, so one gesture announces once. */
const SETTLE_MS = 500;
/** How long a pan keeps swallowing the click that follows its release. */
const CLICK_GUARD_MS = 100;

const px = (v: string): number => {
  const n = Number.parseFloat(v);
  return Number.isFinite(n) ? n : 0;
};

const EDITABLE = 'input, textarea, select, [contenteditable=""], [contenteditable="true"]';
/** Where Space keeps its own meaning: a card, a button, a link, or a text field. */
const OWN_SPACE = `[role="treeitem"], [role="button"], button, a[href], ${EDITABLE}`;

function focusVisible(el: Element): boolean {
  try {
    return el.matches(':focus-visible');
  } catch {
    return false;
  }
}

interface Point {
  x: number;
  y: number;
}

type Els = {
  viewport: { current: HTMLDivElement | null };
  sizer: { current: HTMLDivElement | null };
  stage: { current: HTMLElement | null };
};

type Controller = CanvasZoom & { layout(): void; attach(): () => void; observe(extra: Iterable<Element>): () => void; dispose(): void };

function create(els: Els, zoom: Observable<number>): Controller {
  const announced = createObservable<number | null>(null);
  // The stage's layout size at 100%, as last measured: its width, and the extent of its content.
  let size = { w: 0, cw: 0, ch: 0 };
  let frame = 0;
  let target: number | null = null;
  let anchor: Point | null = null;
  // The scroll position the last zoom asked for, with its fractions, and what the browser read back right after the
  // write. Chromium keeps whole pixels, and which whole pixel a fraction lands on is not plain rounding (on Linux, with
  // classic scrollbars, 1.67 can read back as 0 and 1.63 as 2), so reading `scrollLeft` back every frame would add the
  // rounding up over a gesture. `wanted` is used while the browser's value is still where it left it (`read`, or
  // within a pixel of `wanted`), and dropped when the viewer scrolled or the browser clamped elsewhere.
  let wanted: Point | null = null;
  let read: Point | null = null;
  let settleTimer: ReturnType<typeof setTimeout> | undefined;

  const pads = (vp: HTMLElement) => {
    const cs = getComputedStyle(vp);
    return { l: px(cs.paddingLeft), r: px(cs.paddingRight), t: px(cs.paddingTop), b: px(cs.paddingBottom) };
  };

  /** Where the scaled content starts inside the scroll area, on x: the padding plus the margin that centres a sizer narrower than the stage. */
  const offsetX = (vp: HTMLElement, level: number): number => pads(vp).l + Math.max(0, (size.w - size.cw * level) / 2);
  const offsetY = (vp: HTMLElement): number => pads(vp).t;

  /** Writes the level and the scaled size: the stage variable and the sizer's width and height. */
  const paint = (): void => {
    const st = els.stage.current;
    const sz = els.sizer.current;
    if (st === null || sz === null) return;
    const level = zoom.get();
    st.style.setProperty('--sw-zoom', String(level));
    if (size.cw > 0) sz.style.setProperty('width', `${size.cw * level}px`);
    else sz.style.removeProperty('width');
    if (size.ch > 0) sz.style.setProperty('height', `${size.ch * level}px`);
    else sz.style.removeProperty('height');
  };

  /** Measures the stage at its 100% layout and paints; the rows wrap for the canvas width at 100%, whatever the level. */
  const layout = (): void => {
    const vp = els.viewport.current;
    const st = els.stage.current;
    if (vp === null || st === null) return;
    const p = pads(vp);
    const w = Math.max(0, vp.clientWidth - p.l - p.r);
    if (w > 0) st.style.width = `${w}px`;
    else st.style.removeProperty('width');
    size = { w, cw: st.scrollWidth, ch: st.scrollHeight };
    paint();
  };

  const unsubscribe = zoom.subscribe(paint);

  const centre = (): Point => {
    const vp = els.viewport.current!;
    const r = vp.getBoundingClientRect();
    const active = document.activeElement;
    if (active instanceof HTMLElement && vp.contains(active)) {
      const card = active.closest<HTMLElement>('[role="treeitem"]');
      if (card !== null) {
        const c = card.getBoundingClientRect();
        return { x: (c.left + c.right) / 2, y: (c.top + c.bottom) / 2 };
      }
    }
    return { x: r.left + vp.clientWidth / 2, y: r.top + vp.clientHeight / 2 };
  };

  /** Applies a level keeping the content point under `at` (client pixels) where it was. */
  const applyAt = (next: number, at: Point): void => {
    const vp = els.viewport.current;
    if (vp === null) return;
    const prev = zoom.get();
    const level = settle(next);
    if (level === prev) return;
    const r = vp.getBoundingClientRect();
    const ax = at.x - r.left - vp.clientLeft;
    const ay = at.y - r.top - vp.clientTop;
    const held = (now: number, w: number | undefined, r: number | undefined): number =>
      w !== undefined && r !== undefined && (Math.abs(now - r) <= 1 || Math.abs(now - w) <= 1) ? w : now;
    const from = {
      x: held(vp.scrollLeft, wanted?.x, read?.x),
      y: held(vp.scrollTop, wanted?.y, read?.y),
    };
    const sx = Math.max(0, zoomAt(prev, level, ax, from.x, offsetX(vp, prev), offsetX(vp, level)));
    const sy = Math.max(0, zoomAt(prev, level, ay, from.y, offsetY(vp), offsetY(vp)));
    // The sizer is resized (by the subscriber) before the scroll is set, or the browser clamps to the old range.
    zoom.set(level);
    // Whole pixels are written: a fraction is quantized by the browser in ways that can be off by more than a pixel.
    vp.scrollLeft = Math.round(sx);
    vp.scrollTop = Math.round(sy);
    wanted = { x: sx, y: sy };
    read = { x: vp.scrollLeft, y: vp.scrollTop };
  };

  const flush = (): void => {
    frame = 0;
    const t = target;
    const a = anchor;
    target = null;
    anchor = null;
    if (t === null || a === null) return;
    applyAt(t, a);
  };

  /** Asks for a level at the next animation frame; wheel and pinch events of one frame become one write. */
  const request = (next: number, at: Point): void => {
    target = clamp(next);
    anchor = at;
    if (frame === 0) frame = requestAnimationFrame(flush);
  };

  const announceNow = (): void => {
    if (settleTimer !== undefined) clearTimeout(settleTimer);
    settleTimer = undefined;
    wanted = null;
    read = null;
    announced.set(zoom.get());
  };
  const announceLater = (): void => {
    if (settleTimer !== undefined) clearTimeout(settleTimer);
    settleTimer = setTimeout(() => {
      settleTimer = undefined;
      wanted = null;
      read = null;
      announced.set(zoom.get());
    }, SETTLE_MS);
  };

  const stepTo = (next: number): void => {
    if (els.viewport.current === null) return;
    applyAt(next, centre());
    announceNow();
  };

  const fit = (): void => {
    const vp = els.viewport.current;
    if (vp === null) return;
    layout();
    const p = pads(vp);
    const cs = getComputedStyle(vp);
    const maxH = cs.maxHeight.endsWith('px') ? px(cs.maxHeight) : window.innerHeight * 0.85;
    const room = cs.boxSizing === 'border-box' ? maxH - p.t - p.b : maxH;
    const level = settle(fitLevel(size.cw, size.ch, Math.max(0, vp.clientWidth - p.l - p.r), room));
    zoom.set(level);
    wanted = null;
    read = null;
    // Centred across (a crew narrower than the canvas is centred by the sizer's margin), top first down.
    vp.scrollTop = 0;
    vp.scrollLeft = Math.max(0, (vp.scrollWidth - vp.clientWidth) / 2);
    announceNow();
  };

  const controls: ZoomControls = {
    zoomIn: () => stepTo(stepUp(zoom.get())),
    zoomOut: () => stepTo(stepDown(zoom.get())),
    reset: () => stepTo(1),
    fit,
  };

  const onKey = (e: KeyboardEvent): boolean => {
    if (e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return false;
    const target = e.target;
    if (target instanceof Element && target.closest(EDITABLE) !== null) return false;
    if (e.key === '+' || e.key === '=') controls.zoomIn();
    else if (e.key === '-') controls.zoomOut();
    else if (e.key === '0') controls.reset();
    else return false;
    e.preventDefault();
    return true;
  };

  const revealCard = (el: HTMLElement, inset = 0): void => {
    const vp = els.viewport.current;
    // A mouse press may be the start of a drag, so only keyboard focus moves the canvas.
    if (vp === null || !focusVisible(el)) return;
    wanted = null;
    read = null;
    const v = vp.getBoundingClientRect();
    const covered = Number.isFinite(inset) ? Math.min(Math.max(0, inset), vp.clientWidth) : 0;
    const view: Rect = { left: v.left + vp.clientLeft, top: v.top + vp.clientTop, right: v.left + vp.clientLeft + vp.clientWidth - covered, bottom: v.top + vp.clientTop + vp.clientHeight };
    const d = reveal(el.getBoundingClientRect(), view);
    if (d.dx !== 0) vp.scrollLeft = Math.max(0, vp.scrollLeft + d.dx);
    if (d.dy !== 0) vp.scrollTop = Math.max(0, vp.scrollTop + d.dy);
    // Then the page, by the smallest amount that shows the card in the window.
    const w = reveal(el.getBoundingClientRect(), { left: 0, top: 0, right: window.innerWidth, bottom: window.innerHeight }, 0);
    if ((w.dx !== 0 || w.dy !== 0) && typeof window.scrollBy === 'function') window.scrollBy({ left: w.dx, top: w.dy, behavior: 'auto' });
  };

  const attach = (): (() => void) => {
    const vp = els.viewport.current;
    if (vp === null) return () => {};
    const off: (() => void)[] = [];
    const on = <E extends Event>(target: EventTarget, type: string, fn: (e: E) => void, opts?: AddEventListenerOptions | boolean): void => {
      target.addEventListener(type, fn as EventListener, opts);
      off.push(() => target.removeEventListener(type, fn as EventListener, opts));
    };

    // Ctrl or Cmd plus the wheel zooms (a trackpad pinch arrives so in Chrome, Edge, and Firefox); a plain wheel is never taken.
    on<WheelEvent>(vp, 'wheel', (e) => {
      if (!e.ctrlKey && !e.metaKey) return;
      e.preventDefault();
      request((target ?? zoom.get()) * wheelFactor(e.deltaY, e.deltaMode), { x: e.clientX, y: e.clientY });
      announceLater();
    }, { passive: false });

    // Safari sends gestures instead.
    if (typeof (window as unknown as { GestureEvent?: unknown }).GestureEvent !== 'undefined') {
      let base = 1;
      on<Event>(vp, 'gesturestart', (e) => {
        e.preventDefault();
        base = zoom.get();
      });
      on<Event>(vp, 'gesturechange', (e) => {
        e.preventDefault();
        const g = e as Event & { scale?: number; clientX?: number; clientY?: number };
        if (typeof g.scale !== 'number') return;
        const r = vp.getBoundingClientRect();
        request(base * g.scale, { x: g.clientX ?? r.left + vp.clientWidth / 2, y: g.clientY ?? r.top + vp.clientHeight / 2 });
        announceLater();
      });
      on<Event>(vp, 'gestureend', (e) => e.preventDefault());
    }

    // Pointers: two touches pinch; a mouse or pen press that moves 4 px (or any press while Space is held) pans.
    const touches = new Map<number, Point>();
    let pinch: { dist: number; level: number } | null = null;
    let press: { id: number; x: number; y: number; sl: number; st: number; panning: boolean } | null = null;
    let hover = false;
    let armed = false;
    let swallow = false;
    let swallowTimer: ReturnType<typeof setTimeout> | undefined;

    const spread = (): { dist: number; mid: Point } => {
      const [a, b] = [...touches.values()];
      return { dist: Math.hypot(a!.x - b!.x, a!.y - b!.y), mid: { x: (a!.x + b!.x) / 2, y: (a!.y + b!.y) / 2 } };
    };
    const beginPan = (e: PointerEvent): void => {
      if (press === null) return;
      press.panning = true;
      vp.classList.add('sw-crew__scroll--panning');
      window.getSelection()?.removeAllRanges();
      try {
        vp.setPointerCapture?.(e.pointerId);
      } catch {
        // The pointer is already gone; the pan simply ends.
      }
    };
    const endPress = (e: PointerEvent): void => {
      if (press === null || press.id !== e.pointerId) return;
      if (press.panning) {
        // The click that follows a pan is not a click on a card.
        swallow = true;
        if (swallowTimer !== undefined) clearTimeout(swallowTimer);
        swallowTimer = setTimeout(() => {
          swallow = false;
        }, CLICK_GUARD_MS);
        vp.classList.remove('sw-crew__scroll--panning');
        try {
          vp.releasePointerCapture?.(e.pointerId);
        } catch {
          // Already released.
        }
      }
      press = null;
    };
    const onScrollbar = (e: PointerEvent): boolean => {
      const r = vp.getBoundingClientRect();
      return e.clientX - r.left >= vp.clientLeft + vp.clientWidth || e.clientY - r.top >= vp.clientTop + vp.clientHeight;
    };

    on<PointerEvent>(vp, 'pointerdown', (e) => {
      if (e.pointerType === 'touch') {
        touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (touches.size === 2) pinch = { dist: spread().dist, level: zoom.get() };
        return;
      }
      if (e.button !== 0 || onScrollbar(e)) return;
      swallow = false;
      press = { id: e.pointerId, x: e.clientX, y: e.clientY, sl: vp.scrollLeft, st: vp.scrollTop, panning: false };
      if (armed) {
        e.preventDefault();
        beginPan(e);
      }
    });
    on<PointerEvent>(vp, 'pointermove', (e) => {
      hover = true;
      if (e.pointerType === 'touch') {
        if (!touches.has(e.pointerId)) return;
        touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
        if (pinch !== null && touches.size === 2 && pinch.dist > 0) {
          const s = spread();
          request(pinch.level * (s.dist / pinch.dist), s.mid);
          announceLater();
        }
        return;
      }
      if (press === null || press.id !== e.pointerId) return;
      const dx = e.clientX - press.x;
      const dy = e.clientY - press.y;
      if (!press.panning && Math.hypot(dx, dy) >= PAN_THRESHOLD) beginPan(e);
      if (press.panning) {
        wanted = null;
        read = null;
        vp.scrollLeft = Math.max(0, press.sl - dx);
        vp.scrollTop = Math.max(0, press.st - dy);
      }
    });
    const up = (e: PointerEvent): void => {
      if (e.pointerType === 'touch') {
        touches.delete(e.pointerId);
        pinch = null;
        return;
      }
      endPress(e);
    };
    on<PointerEvent>(vp, 'pointerup', up);
    // A cancelled pointer drops the gesture: pinch is best effort, and the buttons always work.
    on<PointerEvent>(vp, 'pointercancel', up);
    on<PointerEvent>(vp, 'pointerover', () => {
      hover = true;
    });
    on<PointerEvent>(vp, 'pointerleave', () => {
      hover = false;
    });
    on<MouseEvent>(vp, 'click', (e) => {
      if (!swallow) return;
      swallow = false;
      e.stopPropagation();
      e.preventDefault();
    }, true);

    // Space arms pan mode over the canvas, but never takes Space from a card, a button, or a text field.
    const space = (e: KeyboardEvent): boolean => e.key === ' ' || e.code === 'Space';
    on<KeyboardEvent>(document, 'keydown', (e) => {
      if (!space(e) || e.ctrlKey || e.metaKey || e.altKey) return;
      if (!armed) {
        const active = document.activeElement;
        if (!hover || (active instanceof Element && active.closest(OWN_SPACE) !== null)) return;
        armed = true;
        vp.classList.add('sw-crew__scroll--armed');
      }
      e.preventDefault();
    });
    on<KeyboardEvent>(document, 'keyup', (e) => {
      if (!space(e) || !armed) return;
      armed = false;
      vp.classList.remove('sw-crew__scroll--armed');
    });

    return () => {
      for (const f of off) f();
      vp.classList.remove('sw-crew__scroll--armed', 'sw-crew__scroll--panning');
      if (swallowTimer !== undefined) clearTimeout(swallowTimer);
    };
  };

  /** Re-measures when the canvas, the stage, or a card changes size; deferred to a frame, so a resize never loops. */
  const observe = (extra: Iterable<Element>): (() => void) => {
    if (typeof ResizeObserver === 'undefined') return () => {};
    let queued = 0;
    const ro = new ResizeObserver(() => {
      if (queued !== 0) return;
      queued = requestAnimationFrame(() => {
        queued = 0;
        layout();
      });
    });
    if (els.viewport.current !== null) ro.observe(els.viewport.current);
    if (els.stage.current !== null) ro.observe(els.stage.current);
    for (const el of extra) ro.observe(el);
    return () => {
      ro.disconnect();
      if (queued !== 0) cancelAnimationFrame(queued);
    };
  };

  const dispose = (): void => {
    unsubscribe();
    if (frame !== 0) cancelAnimationFrame(frame);
    frame = 0;
    if (settleTimer !== undefined) clearTimeout(settleTimer);
  };

  return { announced, controls, onKey, revealCard, viewport: els.viewport, sizer: els.sizer, layout, attach, observe, dispose };
}

/**
 * The zoom of one crew canvas. `live` is whether the viewport is rendered (an
 * empty canvas has none); `signature` changes when a card is added or removed
 * and `cards` holds the card elements, so a change of layout re-measures.
 * The level is read from `crewZoom` on mount and never written by anything
 * but the viewer's own zoom, fit, and reset.
 */
export function useCanvasZoom(
  live: boolean,
  stage: { current: HTMLElement | null },
  cards: { current: Map<string, HTMLElement> },
  signature: string,
  zoom: Observable<number> = crewZoom,
): CanvasZoom {
  const viewport = useRef<HTMLDivElement | null>(null);
  const sizer = useRef<HTMLDivElement | null>(null);
  const ctl = useRef<Controller | null>(null);
  if (ctl.current === null) ctl.current = create({ viewport, sizer, stage }, zoom);
  const c = ctl.current;

  useLayoutEffect(() => {
    if (live) c.layout();
  }, [live, signature, c]);

  useEffect(() => {
    if (!live) return;
    const detach = c.attach();
    return detach;
  }, [live, c]);

  useEffect(() => {
    if (!live) return;
    return c.observe(cards.current.values());
  }, [live, signature, c, cards]);

  useEffect(() => () => c.dispose(), [c]);
  return c;
}
