import { act, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setLang } from '../i18n';
import { crewZoom } from '../state/view';
import { agent, change, sixWay, stateOf } from '../test/crew';
import { srcFile } from '../test/dom';
import { CrewCanvasView } from './CrewCanvas';

// crew-canvas-zoom (FR-39, ADR-078): zoom, pan, fit, and keep-in-view of the crew canvas, tasks 3.1 to 3.5, 4.2.
// happy-dom lays nothing out, so each test gives the viewport and the stage the sizes it needs.
const cards = () => screen.queryAllByTestId('agent-card');
const viewport = () => screen.getByTestId('crew-viewport') as HTMLElement;
const stage = () => screen.getByTestId('crew-canvas') as HTMLElement;
const sizer = () => viewport().querySelector('.sw-crew__sizer') as HTMLElement;
const frame = () => act(() => new Promise<void>((r) => setTimeout(r, 40)));

interface Sizes {
  viewW?: number;
  viewH?: number;
  stageW?: number;
  stageH?: number;
}

/** The sizes happy-dom cannot compute: the viewport's client box and the stage's content extent. */
function stubLayout({ viewW = 1000, viewH = 500, stageW = 2000, stageH = 1000 }: Sizes = {}): void {
  const cls = (el: Element, c: string) => el.classList.contains(c);
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
    return cls(this, 'sw-crew__scroll') ? viewW : 0;
  });
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockImplementation(function (this: HTMLElement) {
    return cls(this, 'sw-crew__scroll') ? viewH : 0;
  });
  vi.spyOn(Element.prototype, 'scrollWidth', 'get').mockImplementation(function (this: Element) {
    return cls(this, 'sw-crew__stage') ? stageW : cls(this, 'sw-crew__scroll') ? viewW : 0;
  });
  vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockImplementation(function (this: Element) {
    return cls(this, 'sw-crew__stage') ? stageH : 0;
  });
}

const rect = (left: number, top: number, width: number, height: number) =>
  ({ x: left, y: top, left, top, width, height, right: left + width, bottom: top + height, toJSON: () => ({}) }) as DOMRect;

/** A viewport box, and a card box that moves with the viewport's scroll (card i sits 300 px right of card i-1). */
function stubBoxes(viewW = 1000, viewH = 500): void {
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    if (this.classList.contains('sw-crew__scroll')) return rect(0, 0, viewW, viewH);
    if (this.dataset.testid === 'agent-card') {
      const i = cards().indexOf(this);
      const vp = viewport();
      return rect(100 + i * 300 - vp.scrollLeft, 100 - vp.scrollTop, 240, 100);
    }
    return rect(0, 0, 0, 0);
  });
}

/** A wheel event happy-dom can carry modifier keys on (its WheelEvent has none). */
function wheel(target: Element, init: { ctrl?: boolean; meta?: boolean; deltaY: number; deltaMode?: number; x?: number; y?: number }): MouseEvent {
  const e = new MouseEvent('wheel', { bubbles: true, cancelable: true, ctrlKey: init.ctrl ?? false, metaKey: init.meta ?? false, clientX: init.x ?? 0, clientY: init.y ?? 0 });
  Object.defineProperties(e, { deltaY: { value: init.deltaY }, deltaMode: { value: init.deltaMode ?? 0 } });
  target.dispatchEvent(e);
  return e;
}

const ptr = (target: Element, type: string, id: number, x: number, y: number, kind = 'mouse', button = 0) =>
  fireEvent(target, new PointerEvent(type, { bubbles: true, cancelable: true, pointerId: id, pointerType: kind, clientX: x, clientY: y, button }));

beforeEach(() => crewZoom.set(1));
afterEach(() => {
  vi.restoreAllMocks();
  crewZoom.set(1);
  setLang('en');
  delete (window as unknown as { GestureEvent?: unknown }).GestureEvent;
});

describe('viewport, sizer, and stage (task 3.1)', () => {
  it('renders the crew inside viewport > sizer > stage with the toolbar above, and writes sizes through the CSSOM only', () => {
    stubLayout();
    const { container } = render(<CrewCanvasView state={sixWay()} />);
    expect(cards()).toHaveLength(7);
    expect(screen.getAllByRole('treeitem')).toHaveLength(7);
    expect(screen.getByRole('tree', { name: 'Agents by parent' })).toBeTruthy();
    expect(stage().parentElement).toBe(sizer());
    expect(sizer().parentElement).toBe(viewport());
    expect(stage().style.width).toBe('1000px');
    expect(stage().style.getPropertyValue('--sw-zoom')).toBe('1');
    expect(sizer().style.width).toBe('2000px');
    expect(sizer().style.height).toBe('1000px');
    expect(screen.getByRole('group', { name: 'Zoom' })).toBeTruthy();
    // Sizes go through the CSSOM (style.setProperty), never a style attribute in markup or setAttribute: a hash-only style-src allows that (design D1, D10).
    for (const file of ['components/CrewCanvas.tsx', 'components/useCanvasZoom.ts', 'components/CanvasZoomBar.tsx']) {
      expect(srcFile(file), file).not.toMatch(/\bstyle=|setAttribute\(\s*['"]style['"]|cssText|innerHTML/);
    }
    expect(container.querySelector('svg.sw-wires')).not.toBeNull();
  });

  it('the empty canvas has no toolbar and no viewport', () => {
    render(<CrewCanvasView state={stateOf()} />);
    expect(screen.queryByTestId('crew-zoom')).toBeNull();
    expect(screen.queryByTestId('crew-viewport')).toBeNull();
  });

  it('starts at the level in memory and scales the sizer with it', () => {
    stubLayout();
    crewZoom.set(0.5);
    render(<CrewCanvasView state={sixWay()} />);
    expect(stage().style.getPropertyValue('--sw-zoom')).toBe('0.5');
    expect(sizer().style.width).toBe('1000px');
    expect(sizer().style.height).toBe('500px');
    expect(screen.getByTestId('zoom-level').textContent).toBe('50%');
  });
});

describe('wheel (task 3.2)', () => {
  it('Ctrl plus wheel zooms around the pointer and is cancelled', async () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    viewport().scrollLeft = 300;
    const e = wheel(cards()[1]!, { ctrl: true, deltaY: -30, x: 400, y: 100 });
    expect(e.defaultPrevented).toBe(true);
    await waitFor(() => expect(crewZoom.get()).toBeGreaterThan(1));
    const s = crewZoom.get();
    expect(s).toBeCloseTo(Math.exp(0.06), 3);
    // The content point under the pointer: (300 + 400) / 1 before, (scroll' + 400) / s after.
    expect((viewport().scrollLeft + 400) / s).toBeCloseTo(700, 0);
    expect(Number.parseFloat(sizer().style.width)).toBeCloseTo(2000 * s, 1);
    expect(stage().style.getPropertyValue('--sw-zoom')).toBe(String(s));
    expect(screen.getByTestId('zoom-level').textContent).toBe(`${Math.round(s * 100)}%`);
  });

  it('Cmd plus wheel zooms out for a turn towards the viewer, and one gesture announces once, after it settles', async () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    const e = wheel(cards()[0]!, { meta: true, deltaY: 40, x: 10, y: 10 });
    expect(e.defaultPrevented).toBe(true);
    wheel(cards()[0]!, { meta: true, deltaY: 40, x: 10, y: 10 });
    await waitFor(() => expect(crewZoom.get()).toBeLessThan(1));
    expect(screen.getByTestId('crew-zoom-live').textContent).toBe('');
    await waitFor(() => expect(screen.getByTestId('crew-zoom-live').textContent).toBe(`Zoom ${Math.round(crewZoom.get() * 100)}%`), { timeout: 1500 });
  });

  it('Plain wheel is not taken: not cancelled, level unchanged', async () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    const e = wheel(cards()[0]!, { deltaY: -120, x: 50, y: 50 });
    expect(e.defaultPrevented).toBe(false);
    await frame();
    expect(crewZoom.get()).toBe(1);
  });

  it('Clamped range: stays at 200% going in and at 25% going out', async () => {
    stubLayout();
    crewZoom.set(2);
    render(<CrewCanvasView state={sixWay()} />);
    wheel(cards()[0]!, { ctrl: true, deltaY: -60 });
    await frame();
    expect(crewZoom.get()).toBe(2);
    crewZoom.set(0.25);
    wheel(cards()[0]!, { ctrl: true, deltaY: 60 });
    await frame();
    expect(crewZoom.get()).toBe(0.25);
  });

  it('counts a wheel in lines as 16 px each', async () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    wheel(cards()[0]!, { ctrl: true, deltaY: -2, deltaMode: 1 });
    await waitFor(() => expect(crewZoom.get()).toBeGreaterThan(1));
    expect(crewZoom.get()).toBeCloseTo(Math.exp(32 * 0.002), 3);
  });
});

describe('keys and buttons (tasks 3.2, 4.1)', () => {
  it('Keys inside the canvas: - then 0 zoom out one step then reset, and focus stays on the card', async () => {
    stubLayout();
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    cards()[2]!.focus();
    await user.keyboard('-');
    expect(crewZoom.get()).toBe(0.9);
    expect(screen.getByTestId('crew-zoom-live').textContent).toBe('Zoom 90%');
    await user.keyboard('0');
    expect(crewZoom.get()).toBe(1);
    expect(document.activeElement).toBe(cards()[2]);
    await user.keyboard('+');
    expect(crewZoom.get()).toBe(1.1);
    await user.keyboard('=');
    expect(crewZoom.get()).toBe(1.25);
  });

  it('the key is cancelled when taken; Ctrl plus + and + outside the canvas are left alone', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    const card = cards()[0]!;
    expect(fireEvent.keyDown(card, { key: '+' })).toBe(false);
    expect(crewZoom.get()).toBe(1.1);
    crewZoom.set(1);
    expect(fireEvent.keyDown(card, { key: '+', ctrlKey: true })).toBe(true);
    expect(fireEvent.keyDown(card, { key: '+', metaKey: true })).toBe(true);
    expect(fireEvent.keyDown(card, { key: '+', altKey: true })).toBe(true);
    expect(crewZoom.get()).toBe(1);
    expect(fireEvent.keyDown(document.body, { key: '+' })).toBe(true);
    expect(crewZoom.get()).toBe(1);
  });

  it('zoom in and zoom out buttons step the ladder; the percentage button resets', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    fireEvent.click(screen.getByTestId('zoom-in'));
    expect(crewZoom.get()).toBe(1.1);
    expect(screen.getByTestId('crew-zoom-live').textContent).toBe('Zoom 110%');
    fireEvent.click(screen.getByTestId('zoom-out'));
    fireEvent.click(screen.getByTestId('zoom-out'));
    expect(crewZoom.get()).toBe(0.9);
    fireEvent.click(screen.getByTestId('zoom-level'));
    expect(crewZoom.get()).toBe(1);
  });

  it('Limits shown on the buttons: at 25% zoom out is aria-disabled and does nothing', () => {
    stubLayout();
    crewZoom.set(0.25);
    render(<CrewCanvasView state={sixWay()} />);
    const out = screen.getByTestId('zoom-out');
    expect(out.getAttribute('aria-disabled')).toBe('true');
    fireEvent.click(out);
    expect(crewZoom.get()).toBe(0.25);
    expect(screen.getByTestId('zoom-in').getAttribute('aria-disabled')).toBeNull();
  });

  it('tabs through the four toolbar buttons and then into the tree', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    const seen: string[] = [];
    for (let i = 0; i < 5; i++) {
      await user.tab();
      const el = document.activeElement as HTMLElement;
      seen.push(el.dataset.testid ?? '');
    }
    expect(seen).toEqual(['zoom-out', 'zoom-level', 'zoom-in', 'zoom-fit', 'agent-card']);
  });
});

describe('pan (task 3.2)', () => {
  it('Drag that starts on a card pans and does not open the detail panel', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    viewport().scrollLeft = 400;
    const card = cards()[1]!;
    ptr(card, 'pointerdown', 1, 300, 100);
    ptr(card, 'pointermove', 1, 100, 100);
    expect(viewport().scrollLeft).toBe(600);
    expect(viewport().classList.contains('sw-crew__scroll--panning')).toBe(true);
    ptr(card, 'pointerup', 1, 100, 100);
    expect(viewport().classList.contains('sw-crew__scroll--panning')).toBe(false);
    fireEvent.click(card);
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    // The next, ordinary click still reaches the card.
    fireEvent.click(card);
    expect(screen.getByTestId('agent-detail')).toBeTruthy();
  });

  it('Click still selects: a press that moves 2 px opens the detail panel', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    const card = cards()[1]!;
    ptr(card, 'pointerdown', 1, 300, 100);
    ptr(card, 'pointermove', 1, 302, 100);
    ptr(card, 'pointerup', 1, 302, 100);
    fireEvent.click(card);
    expect(viewport().scrollLeft).toBe(0);
    expect(screen.getByTestId('agent-detail').dataset.agent).toBe(card.dataset.agent);
  });

  it('Drag pans on the background too, and a secondary button does not', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    viewport().scrollTop = 80;
    ptr(viewport(), 'pointerdown', 1, 500, 300, 'mouse', 2);
    ptr(viewport(), 'pointermove', 1, 400, 200);
    expect(viewport().scrollTop).toBe(80);
    ptr(viewport(), 'pointerup', 1, 400, 200, 'mouse', 2);
    ptr(viewport(), 'pointerdown', 2, 500, 300);
    ptr(viewport(), 'pointermove', 2, 400, 200);
    expect(viewport().scrollLeft).toBe(100);
    expect(viewport().scrollTop).toBe(180);
    ptr(viewport(), 'pointerup', 2, 400, 200);
  });

  it('Space and drag: holding Space over the canvas arms pan mode, releasing ends it', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    ptr(viewport(), 'pointerover', 1, 100, 100);
    expect(fireEvent.keyDown(document.body, { key: ' ' })).toBe(false);
    expect(viewport().classList.contains('sw-crew__scroll--armed')).toBe(true);
    // Armed: even a press on a card pans at once, with no 4 px threshold.
    viewport().scrollLeft = 50;
    ptr(cards()[0]!, 'pointerdown', 1, 100, 100);
    ptr(cards()[0]!, 'pointermove', 1, 99, 100);
    expect(viewport().scrollLeft).toBe(51);
    ptr(cards()[0]!, 'pointermove', 1, 60, 100);
    expect(viewport().scrollLeft).toBe(90);
    ptr(cards()[0]!, 'pointerup', 1, 60, 100);
    fireEvent.keyUp(document.body, { key: ' ' });
    expect(viewport().classList.contains('sw-crew__scroll--armed')).toBe(false);
  });

  it('Space does not arm pan mode while the pointer is elsewhere', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    expect(fireEvent.keyDown(document.body, { key: ' ' })).toBe(true);
    expect(viewport().classList.contains('sw-crew__scroll--armed')).toBe(false);
  });

  it('Space on a card keeps its meaning: it opens the detail panel and no pan mode starts', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    ptr(viewport(), 'pointerover', 1, 100, 100);
    cards()[0]!.focus();
    fireEvent.keyDown(cards()[0]!, { key: ' ' });
    expect(screen.getByTestId('agent-detail')).toBeTruthy();
    expect(viewport().classList.contains('sw-crew__scroll--armed')).toBe(false);
  });

  it('Space on a toolbar button is not taken either', () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    ptr(viewport(), 'pointerover', 1, 100, 100);
    screen.getByTestId('zoom-in').focus();
    expect(fireEvent.keyDown(screen.getByTestId('zoom-in'), { key: ' ' })).toBe(true);
    expect(viewport().classList.contains('sw-crew__scroll--armed')).toBe(false);
  });
});

describe('pinch (task 3.2)', () => {
  it('Pinch zooms: two touch pointers moving apart zoom in around their midpoint', async () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    viewport().scrollLeft = 100;
    ptr(viewport(), 'pointerdown', 1, 100, 100, 'touch');
    ptr(viewport(), 'pointerdown', 2, 300, 100, 'touch');
    ptr(viewport(), 'pointermove', 2, 500, 100, 'touch');
    await waitFor(() => expect(crewZoom.get()).toBe(2));
    // The point between the fingers (x 300 at the start, 300 at the end) stays put.
    expect((viewport().scrollLeft + 300) / 2).toBeCloseTo((100 + 300) / 1, 0);
  });

  it('Pinch zooms: a browser that rounds scroll positions to whole pixels does not make the point drift over a long gesture', async () => {
    stubLayout({ viewW: 1000, viewH: 500, stageW: 2000, stageH: 1000 });
    render(<CrewCanvasView state={sixWay()} />);
    const vp = viewport();
    // Chromium keeps whole pixels at a device pixel ratio of 1 (10.4 reads back as 10, 10.5 as 11).
    let sl = 0;
    let st = 0;
    Object.defineProperty(vp, 'scrollLeft', { configurable: true, get: () => sl, set: (v: number) => void (sl = Math.round(v)) });
    Object.defineProperty(vp, 'scrollTop', { configurable: true, get: () => st, set: (v: number) => void (st = Math.round(v)) });
    sl = 100;
    st = 37;
    const mid = { x: 300, y: 120 };
    const content = { x: (sl + mid.x) / 1, y: (st + mid.y) / 1 };
    ptr(vp, 'pointerdown', 1, mid.x - 40, mid.y, 'touch');
    ptr(vp, 'pointerdown', 2, mid.x + 40, mid.y, 'touch');
    // 96 moves, one frame each, from 80 px apart to 128 px apart (1.6 times).
    for (let i = 1; i <= 96; i++) {
      const d = 40 + (24 * i) / 96;
      ptr(vp, 'pointermove', 1, mid.x - d, mid.y, 'touch');
      ptr(vp, 'pointermove', 2, mid.x + d, mid.y, 'touch');
      await act(() => new Promise<void>((r) => requestAnimationFrame(() => r())));
    }
    await waitFor(() => expect(crewZoom.get()).toBeCloseTo(1.6, 2));
    const s = crewZoom.get();
    expect(Math.abs((sl + mid.x) / s - content.x) * s, 'x drift in pixels').toBeLessThanOrEqual(1);
    expect(Math.abs((st + mid.y) / s - content.y) * s, 'y drift in pixels').toBeLessThanOrEqual(1);
  });

  it('Pinch zooms: a canvas with a scrollbar gutter and a browser that lands a fractional scroll on a pixel that is not the nearest one does not make the point drift', async () => {
    // Classic scrollbars (Linux): the client box is 15 px narrower than the offset box, and Chromium, which keeps whole
    // pixels, read 1.67 back as 0 and 1.63 as 2 there (CI run of PR #89: the point drifted 5 px to the right).
    stubLayout({ viewW: 985, viewH: 485, stageW: 985, stageH: 1000 });
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.classList.contains('sw-crew__scroll') ? 1000 : 0;
    });
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(function (this: HTMLElement) {
      return this.classList.contains('sw-crew__scroll') ? 500 : 0;
    });
    stubBoxes(1000, 500);
    render(<CrewCanvasView state={sixWay()} />);
    const vp = viewport();
    expect(vp.clientWidth).toBeLessThan(vp.offsetWidth);
    // A whole pixel is kept exactly; a fraction lands on the pixel below the nearest one half the time (an odd quantizer, not rounding).
    const land = (v: number): number => (Number.isInteger(v) ? v : Math.floor(v * 7) % 2 === 0 ? Math.floor(v) - 1 : Math.round(v));
    let sl = 0;
    let st = 0;
    Object.defineProperty(vp, 'scrollLeft', { configurable: true, get: () => sl, set: (v: number) => void (sl = Math.max(0, land(v))) });
    Object.defineProperty(vp, 'scrollTop', { configurable: true, get: () => st, set: (v: number) => void (st = Math.max(0, land(v))) });
    const mid = { x: 472, y: 360 };
    // No padding in this layout (happy-dom loads no stylesheet), so the content point is the pixel under the fingers.
    const content = { x: mid.x, y: mid.y };
    ptr(vp, 'pointerdown', 1, mid.x - 40, mid.y, 'touch');
    ptr(vp, 'pointerdown', 2, mid.x + 40, mid.y, 'touch');
    for (let i = 1; i <= 48; i++) {
      const d = 40 + (24 * i) / 48;
      ptr(vp, 'pointermove', 1, mid.x - d, mid.y, 'touch');
      ptr(vp, 'pointermove', 2, mid.x + d, mid.y, 'touch');
      await act(() => new Promise<void>((r) => requestAnimationFrame(() => r())));
    }
    await waitFor(() => expect(crewZoom.get()).toBeCloseTo(1.6, 2));
    const s = crewZoom.get();
    expect(Math.abs((sl + mid.x) - content.x * s), 'x drift in pixels').toBeLessThanOrEqual(2);
    expect(Math.abs((st + mid.y) - content.y * s), 'y drift in pixels').toBeLessThanOrEqual(2);
  });

  it('a touch pointer that is cancelled drops the gesture', async () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    ptr(viewport(), 'pointerdown', 1, 100, 100, 'touch');
    ptr(viewport(), 'pointerdown', 2, 300, 100, 'touch');
    ptr(viewport(), 'pointercancel', 2, 300, 100, 'touch');
    ptr(viewport(), 'pointermove', 1, 0, 100, 'touch');
    await frame();
    expect(crewZoom.get()).toBe(1);
  });

  it('one touch finger never zooms or pans by script', async () => {
    stubLayout();
    render(<CrewCanvasView state={sixWay()} />);
    ptr(viewport(), 'pointerdown', 1, 100, 100, 'touch');
    ptr(viewport(), 'pointermove', 1, 20, 100, 'touch');
    await frame();
    expect(crewZoom.get()).toBe(1);
    expect(viewport().scrollLeft).toBe(0);
  });

  it('Safari gestures zoom by their scale and are cancelled', async () => {
    stubLayout();
    (window as unknown as { GestureEvent: unknown }).GestureEvent = class {};
    render(<CrewCanvasView state={sixWay()} />);
    const gesture = (type: string, extra: Record<string, number> = {}) => {
      const e = new Event(type, { bubbles: true, cancelable: true });
      Object.defineProperties(e, Object.fromEntries(Object.entries(extra).map(([k, v]) => [k, { value: v }])));
      viewport().dispatchEvent(e);
      return e;
    };
    expect(gesture('gesturestart').defaultPrevented).toBe(true);
    expect(gesture('gesturechange', { scale: 1.5, clientX: 200, clientY: 100 }).defaultPrevented).toBe(true);
    await waitFor(() => expect(crewZoom.get()).toBe(1.5));
    expect(gesture('gestureend').defaultPrevented).toBe(true);
  });
});

describe('Fit (task 4.2)', () => {
  it('Large crew: drops to the largest level at which the whole crew shows, at the top', () => {
    stubLayout({ viewW: 1000, stageW: 2000, stageH: 1000 });
    render(<CrewCanvasView state={sixWay()} />);
    viewport().scrollTop = 200;
    fireEvent.click(screen.getByTestId('zoom-fit'));
    // 1000 / 2000 wide, (85% of the 768 px window, the cap agent-detail-drawer raised from 75%) / 1000 tall: the width decides.
    expect(crewZoom.get()).toBe(0.5);
    expect(viewport().scrollTop).toBe(0);
    expect(sizer().style.width).toBe('1000px');
    expect(sizer().style.height).toBe('500px');
    expect(screen.getByTestId('crew-zoom-live').textContent).toBe('Zoom 50%');
  });

  it('Small crew: stays at 100%, never larger', () => {
    stubLayout({ viewW: 1000, stageW: 400, stageH: 300 });
    crewZoom.set(0.5);
    render(<CrewCanvasView state={stateOf({ agents: [agent('main'), agent('a')] })} />);
    fireEvent.click(screen.getByTestId('zoom-fit'));
    expect(crewZoom.get()).toBe(1);
  });

  it('Crew too large for 25%: sets 25% and shows the top', () => {
    stubLayout({ viewW: 1000, stageW: 9000, stageH: 9000 });
    render(<CrewCanvasView state={sixWay()} />);
    viewport().scrollTop = 300;
    fireEvent.click(screen.getByTestId('zoom-fit'));
    expect(crewZoom.get()).toBe(0.25);
    expect(viewport().scrollTop).toBe(0);
  });

  it('is a one shot: a crew that grows afterwards does not refit', async () => {
    stubLayout({ stageW: 2000, stageH: 1000 });
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    fireEvent.click(screen.getByTestId('zoom-fit'));
    expect(crewZoom.get()).toBe(0.5);
    const more = { ...s, agents: Object.assign(Object.create(null), s.agents, { late: agent('late', { type: 'late', change_id: 'add-auth' }) }) };
    rerender(<CrewCanvasView state={more} />);
    await frame();
    expect(crewZoom.get()).toBe(0.5);
  });
});

describe('focused card kept in view (task 3.3)', () => {
  it('End at 200% scrolls the viewport to the last card and keeps the level', async () => {
    stubLayout();
    stubBoxes();
    crewZoom.set(2);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    cards()[0]!.focus();
    expect(viewport().scrollLeft).toBe(0);
    await user.keyboard('{End}');
    expect(document.activeElement).toBe(cards()[6]);
    const r = cards()[6]!.getBoundingClientRect();
    expect(viewport().scrollLeft).toBeGreaterThan(0);
    expect(r.right).toBeLessThanOrEqual(1000);
    expect(r.left).toBeGreaterThanOrEqual(0);
    expect(crewZoom.get()).toBe(2);
  });

  it('ArrowDown onto a visible card leaves the scroll alone', async () => {
    stubLayout();
    stubBoxes();
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    cards()[0]!.focus();
    await user.keyboard('{ArrowDown}');
    expect(document.activeElement).toBe(cards()[1]);
    expect(viewport().scrollLeft).toBe(0);
    expect(viewport().scrollTop).toBe(0);
  });

  it('Home brings the first card back into view', async () => {
    stubLayout();
    stubBoxes();
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    cards()[6]!.focus();
    viewport().scrollLeft = 1500;
    await user.keyboard('{Home}');
    // The card was 1400 px left of the view: scrolled back by the smallest amount, leaving the 8 px margin.
    expect(viewport().scrollLeft).toBe(92);
    expect(cards()[0]!.getBoundingClientRect().left).toBe(8);
  });

  it('Detail panel at any zoom: Enter then Escape at 50% returns focus to the card', async () => {
    stubLayout();
    stubBoxes();
    crewZoom.set(0.5);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    cards()[1]!.focus();
    await user.keyboard('{Enter}');
    expect(document.activeElement).toBe(screen.getByTestId('agent-detail'));
    await user.keyboard('{Escape}');
    expect(screen.queryByTestId('agent-detail')).toBeNull();
    expect(document.activeElement).toBe(cards()[1]);
    expect(crewZoom.get()).toBe(0.5);
  });

  it('Keyboard-only traversal while zoomed: every card is reachable at 25% and announces its level and parent', async () => {
    stubLayout();
    stubBoxes();
    crewZoom.set(0.25);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    cards()[0]!.focus();
    const seen = [(document.activeElement as HTMLElement).dataset.agent];
    for (let i = 0; i < 6; i++) {
      await user.keyboard('{ArrowDown}');
      seen.push((document.activeElement as HTMLElement).dataset.agent);
    }
    expect(seen).toEqual(['main', 'a1', 'a2', 'a3', 'a4', 'a5', 'a6']);
    const el = document.activeElement as HTMLElement;
    expect(document.getElementById(el.getAttribute('aria-describedby')!)!.textContent).toBe('Level 2, child of Orchestrator, link confirmed');
  });
});

describe('wires follow the zoom (task 3.5)', () => {
  const state = () => stateOf({ changes: [change('c')], agents: [agent('main'), agent('exp', { type: 'x', change_id: 'c', parent_source: 'explicit' })] });
  const wire = () => screen.getAllByTestId('wire')[0]!;

  function stubScaled(s: number): void {
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
      return this.classList.contains('sw-crew__stage') ? 100 : 0;
    });
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      if (this.dataset.testid === 'agent-card') return this.dataset.agent === 'main' ? rect(100 * s, 0, 100 * s, 50 * s) : rect(100 * s, 100 * s, 100 * s, 50 * s);
      return rect(0, 0, 100 * s, 400 * s);
    });
  }

  it.each([1, 0.5, 2])('the wire path is the same in stage pixels at a scale of %s', async (s) => {
    stubScaled(s);
    render(<CrewCanvasView state={state()} />);
    await waitFor(() => expect(wire().getAttribute('d')).toBe('M150 50L150 100'));
  });

  it('Zoom without a re-measure: no card or stage is measured and the paths stay put', async () => {
    stubScaled(1);
    stubLayout();
    render(<CrewCanvasView state={state()} />);
    await waitFor(() => expect(wire().getAttribute('d')).toBe('M150 50L150 100'));
    await frame();
    const spy = vi.mocked(HTMLElement.prototype.getBoundingClientRect);
    spy.mockClear();
    wheel(cards()[0]!, { ctrl: true, deltaY: -40, x: 20, y: 20 });
    await waitFor(() => expect(crewZoom.get()).toBeGreaterThan(1));
    await frame();
    const measured = spy.mock.contexts.filter((el) => (el as HTMLElement).dataset?.testid === 'agent-card' || (el as HTMLElement).classList?.contains('sw-crew__stage'));
    expect(measured).toEqual([]);
    expect(wire().getAttribute('d')).toBe('M150 50L150 100');
  });
});

describe('viewport stays stable (task 3.4)', () => {
  it('Agent arrives while zoomed: the level and the scroll are kept', async () => {
    stubLayout();
    crewZoom.set(1.5);
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    viewport().scrollLeft = 222;
    viewport().scrollTop = 33;
    const more = { ...s, agents: Object.assign(Object.create(null), s.agents, { late: agent('late', { type: 'late', change_id: 'add-auth' }) }) };
    rerender(<CrewCanvasView state={more} />);
    await frame();
    expect(cards()).toHaveLength(8);
    expect(crewZoom.get()).toBe(1.5);
    expect(viewport().scrollLeft).toBe(222);
    expect(viewport().scrollTop).toBe(33);
  });

  it('Language switch and change switch keep the level', async () => {
    stubLayout();
    crewZoom.set(0.75);
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    act(() => setLang('id'));
    rerender(<CrewCanvasView state={s} />);
    expect(screen.getByTestId('zoom-level').textContent).toBe('75%');
    expect(screen.getByRole('group', { name: 'Perbesaran' })).toBeTruthy();
    rerender(<CrewCanvasView state={s} changeId="add-auth" />);
    expect(crewZoom.get()).toBe(0.75);
    expect(stage().style.getPropertyValue('--sw-zoom')).toBe('0.75');
  });

  it('Back from the board view: an unmount and a remount restore the level', () => {
    stubLayout();
    crewZoom.set(0.5);
    const first = render(<CrewCanvasView state={sixWay()} />);
    first.unmount();
    render(<CrewCanvasView state={sixWay()} />);
    expect(screen.getByTestId('zoom-level').textContent).toBe('50%');
    expect(stage().style.getPropertyValue('--sw-zoom')).toBe('0.5');
  });
});

describe('Cards keep their content at every zoom level', () => {
  it('Status at 25%: the word Blocked and its icon stay; markup in activity stays text at 200%', () => {
    stubLayout();
    crewZoom.set(0.25);
    const bad = '<img src=x onerror=alert(1)>';
    const { container } = render(<CrewCanvasView state={stateOf({ agents: [agent('main'), agent('a', { status: 'blocked', activity: bad })] })} />);
    const badge = cards()[1]!.querySelector('[data-testid="status-badge"]')!;
    expect(badge.textContent).toBe('Blocked');
    expect(badge.querySelector('svg')).not.toBeNull();
    crewZoom.set(2);
    expect(container.querySelector('img')).toBeNull();
    expect(cards()[1]!.querySelector('[data-testid="agent-activity"]')!.textContent).toBe(bad);
  });
});

describe('Zoom level kept in memory only', () => {
  it('Nothing stored: zooming, panning, and fitting leave storage, cookies, and the fragment alone', async () => {
    stubLayout();
    const before = [localStorage.length, sessionStorage.length, document.cookie, location.hash];
    const setItem = vi.spyOn(Storage.prototype, 'setItem');
    render(<CrewCanvasView state={sixWay()} />);
    fireEvent.click(screen.getByTestId('zoom-in'));
    fireEvent.click(screen.getByTestId('zoom-fit'));
    wheel(cards()[0]!, { ctrl: true, deltaY: -30 });
    ptr(viewport(), 'pointerdown', 1, 100, 100);
    ptr(viewport(), 'pointermove', 1, 10, 10);
    ptr(viewport(), 'pointerup', 1, 10, 10);
    await frame();
    expect([localStorage.length, sessionStorage.length, document.cookie, location.hash]).toEqual(before);
    expect(setItem).not.toHaveBeenCalled();
  });
});
