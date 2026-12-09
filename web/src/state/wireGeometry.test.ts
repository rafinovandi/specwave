import { afterEach, describe, expect, it } from 'vitest';
import { AGENT_ATTR, MEMBERS_ATTR, domGeometry, translation } from './wireGeometry';

// message-stream › Hand-off spark: the default geometry finds the sender's and receiver's cards on the crew canvas (FR-43).
interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** A card with a fixed box (happy-dom lays nothing out), optionally with a transform and extra attributes. */
function card(parent: Element, box: Box, attrs: Record<string, string>, transform?: string): HTMLElement {
  const el = document.createElement('div');
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
  if (transform !== undefined) el.style.transform = transform;
  place(el, box);
  parent.appendChild(el);
  return el;
}

function place(el: Element, b: Box): void {
  el.getBoundingClientRect = () =>
    ({ left: b.left, top: b.top, width: b.width, height: b.height, right: b.left + b.width, bottom: b.top + b.height, x: b.left, y: b.top }) as DOMRect;
}

afterEach(() => {
  document.body.replaceChildren();
});

describe('domGeometry', () => {
  it('runs a straight line between the centres of the two cards', () => {
    card(document.body, { left: 100, top: 100, width: 200, height: 80 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 400, top: 300, width: 200, height: 80 }, { [AGENT_ATTR]: 'a-1' });
    expect(domGeometry.path('main', 'a-1')).toEqual([
      { x: 200, y: 140 },
      { x: 500, y: 340 },
    ]);
  });

  it('is null for an unknown agent, the same agent twice, and an empty id', () => {
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    expect(domGeometry.path('main', 'ghost')).toBeNull();
    expect(domGeometry.path('ghost', 'main')).toBeNull();
    expect(domGeometry.path('main', 'main')).toBeNull();
    expect(domGeometry.path('', 'main')).toBeNull();
  });

  it('compares an agent id as text, so any id from the log is safe', () => {
    const odd = 'a"] , [x="1';
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 200, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: odd });
    expect(domGeometry.path('main', odd)).toEqual([
      { x: 50, y: 25 },
      { x: 250, y: 25 },
    ]);
  });

  it('finds the run-group card for a member that is not the agent the card shows', () => {
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 300, top: 200, width: 100, height: 50 }, { [AGENT_ATTR]: 'w3', [MEMBERS_ATTR]: JSON.stringify(['w1', 'w2', 'w3']) });
    for (const id of ['w1', 'w2', 'w3']) {
      expect(domGeometry.path('main', id), id).toEqual([
        { x: 50, y: 25 },
        { x: 350, y: 225 },
      ]);
    }
  });

  it('prefers the card that shows the agent over a group that lists it', () => {
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 300, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'g', [MEMBERS_ATTR]: JSON.stringify(['x']) });
    card(document.body, { left: 600, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'x' });
    expect(domGeometry.path('main', 'x')![1]).toEqual({ x: 650, y: 25 });
  });

  it('ignores a malformed members list', () => {
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 300, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'g', [MEMBERS_ATTR]: '{not json' });
    expect(domGeometry.path('main', 'w1')).toBeNull();
  });

  it('starts where the card rests, not where its entry animation has moved it', () => {
    card(document.body, { left: 100, top: 100, width: 200, height: 80 }, { [AGENT_ATTR]: 'main' });
    // Four pixels down mid-animation: the box reported is 4 px lower than where the card settles.
    card(document.body, { left: 400, top: 304, width: 200, height: 80 }, { [AGENT_ATTR]: 'a-1' }, 'matrix(1, 0, 0, 1, 0, 4)');
    expect(domGeometry.path('main', 'a-1')![1]).toEqual({ x: 500, y: 340 });
  });

  // crew-canvas › Wires and hand-offs follow the zoom: a spark meets the card where it settles at any level (FR-39, FR-43).
  it('takes the entry translation back out in screen pixels when the canvas is zoomed', () => {
    card(document.body, { left: 100, top: 100, width: 200, height: 80 }, { [AGENT_ATTR]: 'main' });
    // At 50% the card is 100 px wide on screen (200 px of layout); its 4 px entry translation shows as 2 px.
    const el = card(document.body, { left: 400, top: 302, width: 100, height: 40 }, { [AGENT_ATTR]: 'a-1' }, 'matrix(1, 0, 0, 1, 0, 4)');
    Object.defineProperty(el, 'offsetWidth', { value: 200, configurable: true });
    expect(domGeometry.path('main', 'a-1')![1]).toEqual({ x: 450, y: 320 });
  });

  it('reads a card with no layout width as unscaled', () => {
    card(document.body, { left: 100, top: 100, width: 200, height: 80 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 400, top: 304, width: 200, height: 80 }, { [AGENT_ATTR]: 'a-1' }, 'matrix(1, 0, 0, 1, 0, 4)');
    expect(domGeometry.path('main', 'a-1')![1]).toEqual({ x: 500, y: 340 });
  });

  it('skips a card scrolled out of the canvas that clips it', () => {
    const scroll = document.createElement('div');
    scroll.style.overflowX = 'auto';
    place(scroll, { left: 0, top: 100, width: 500, height: 300 });
    document.body.appendChild(scroll);
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    card(scroll, { left: 300, top: 150, width: 100, height: 50 }, { [AGENT_ATTR]: 'in' });
    card(scroll, { left: 700, top: 150, width: 100, height: 50 }, { [AGENT_ATTR]: 'out' }); // centre at x = 750, beyond the canvas's 500
    expect(domGeometry.path('main', 'in')).not.toBeNull();
    expect(domGeometry.path('main', 'out')).toBeNull();
  });

  it('keeps a card below the fold, so a spark still crosses the visible part of the page', () => {
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 0, top: 900, width: 100, height: 50 }, { [AGENT_ATTR]: 'below' });
    expect(domGeometry.path('main', 'below')).toEqual([
      { x: 50, y: 25 },
      { x: 50, y: 925 },
    ]);
  });

  it('skips a card with no box', () => {
    card(document.body, { left: 0, top: 0, width: 100, height: 50 }, { [AGENT_ATTR]: 'main' });
    card(document.body, { left: 0, top: 0, width: 0, height: 0 }, { [AGENT_ATTR]: 'hidden' });
    expect(domGeometry.path('main', 'hidden')).toBeNull();
  });
});

describe('translation', () => {
  it('reads a 2D matrix and treats anything else as no movement', () => {
    expect(translation('matrix(1, 0, 0, 1, 3, 4)')).toEqual([3, 4]);
    expect(translation('none')).toEqual([0, 0]);
    expect(translation('matrix3d(1,0,0,0,0,1,0,0,0,0,1,0,3,4,0,1)')).toEqual([0, 0]);
    expect(translation('matrix(1, 0, 0, 1, x, 4)')).toEqual([0, 0]);
  });
});
