import { afterEach, describe, expect, it, vi } from 'vitest';
import { domWalker, pathEnds, translation, MAX_POINTS_PER_HOP } from './wireWalk';

// message-stream › Hand-off animation: Light follows the wire, Walk through the chain, Report up the chain, Card not on the canvas (task 3.1; FR-43).
interface CardSpec {
  key: string;
  agent?: string;
  members?: string[];
}
interface WireSpec {
  from: string;
  to: string;
  d: string;
}

const SVG = 'http://www.w3.org/2000/svg';

/** A stage with cards and wires, as CrewCanvas draws them (only the attributes the walker reads). */
function mount(cards: CardSpec[], wires: WireSpec[]): HTMLElement {
  const stage = document.createElement('div');
  stage.className = 'sw-crew__stage';
  const svg = document.createElementNS(SVG, 'svg');
  for (const w of wires) {
    const p = document.createElementNS(SVG, 'path');
    p.setAttribute('class', 'sw-wire');
    p.setAttribute('data-from', w.from);
    p.setAttribute('data-to', w.to);
    p.setAttribute('d', w.d);
    svg.appendChild(p);
  }
  stage.appendChild(svg);
  cards.forEach((c, i) => {
    const el = document.createElement('div');
    el.setAttribute('data-key', c.key);
    el.setAttribute('data-n', String(i));
    if (c.agent !== undefined) el.setAttribute('data-agent-id', c.agent);
    if (c.members !== undefined) el.setAttribute('data-agent-members', JSON.stringify(c.members));
    stage.appendChild(el);
  });
  document.body.appendChild(stage);
  return stage;
}

afterEach(() => {
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

const keys = (w: ReturnType<ReturnType<typeof domWalker>['walk']>): string[] => (w === null ? [] : w.stops.map((s) => s.key));

// main -> wf:r1 -> member; main -> qa -> child
const tree = (): HTMLElement =>
  mount(
    [
      { key: 'main', agent: 'main' },
      { key: 'wf:r1' },
      { key: 'member', agent: 'member' },
      { key: 'qa', agent: 'qa' },
      { key: 'child', agent: 'child' },
    ],
    [
      { from: 'main', to: 'wf:r1', d: 'M100 50V100' },
      { from: 'wf:r1', to: 'member', d: 'M100 150V200' },
      { from: 'main', to: 'qa', d: 'M300 50V100' },
      { from: 'qa', to: 'child', d: 'M300 150V200' },
    ],
  );

describe('domWalker', () => {
  it('Walk through the chain: main to a workflow member passes the run card, in order', () => {
    tree();
    const walk = domWalker().walk('main', 'member');
    expect(keys(walk)).toEqual(['main', 'wf:r1', 'member']);
    expect(walk!.stops.map((s) => s.offset)).toEqual([0, expect.any(Number), 1]);
    expect(walk!.stops[1]!.offset).toBeGreaterThan(0);
    expect(walk!.stops[1]!.offset).toBeLessThan(1);
    expect(walk!.points[0]).toEqual({ x: 100, y: 50 });
    expect(walk!.points[walk!.points.length - 1]).toEqual({ x: 100, y: 200 });
    expect(walk!.settled).toBe(true);
  });

  it('Report up the chain: a child reporting to its parent walks one wire, reversed', () => {
    tree();
    const walk = domWalker().walk('child', 'qa');
    expect(keys(walk)).toEqual(['child', 'qa']);
    expect(walk!.points).toEqual([
      { x: 300, y: 200 },
      { x: 300, y: 150 },
    ]);
  });

  it('goes up to the nearest shared card and down: two siblings meet at their parent', () => {
    tree();
    const walk = domWalker().walk('child', 'member');
    expect(keys(walk)).toEqual(['child', 'qa', 'main', 'wf:r1', 'member']);
    const offsets = walk!.stops.map((s) => s.offset);
    expect(offsets).toEqual([...offsets].sort((a, b) => a - b));
  });

  it('a grouped member ends at the group card', () => {
    mount(
      [
        { key: 'main', agent: 'main' },
        { key: 'qa-1', agent: 'qa-3', members: ['qa-1', 'qa-2', 'qa-3'] },
      ],
      [{ from: 'main', to: 'qa-1', d: 'M10 0V40' }],
    );
    expect(keys(domWalker().walk('main', 'qa-2'))).toEqual(['main', 'qa-1']);
    expect(keys(domWalker().walk('qa-1', 'main'))).toEqual(['qa-1', 'main']);
  });

  it('Card not on the canvas: a missing card gives null', () => {
    tree();
    expect(domWalker().walk('main', 'ghost')).toBeNull();
    expect(domWalker().walk('ghost', 'main')).toBeNull();
    expect(domWalker().walk('', 'main')).toBeNull();
  });

  it('two agents on one card light that card only', () => {
    mount([{ key: 'qa-1', agent: 'qa-2', members: ['qa-1', 'qa-2'] }], []);
    const walk = domWalker().walk('qa-1', 'qa-2');
    expect(walk).toEqual({ points: [], stops: [{ key: 'qa-1', offset: 0 }], settled: true });
  });

  it('finds an agent id that looks like a selector', () => {
    mount([{ key: 'main', agent: 'main' }, { key: 'a"]b', agent: 'a"]b' }], [{ from: 'main', to: 'a"]b', d: 'M0 0V10' }]);
    expect(keys(domWalker().walk('main', 'a"]b'))).toEqual(['main', 'a"]b']);
  });

  it('with no card in common walks one straight segment between the card centres', () => {
    mount([{ key: 'x', agent: 'x' }, { key: 'y', agent: 'y' }], []);
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const n = Number(this.dataset.n ?? 0);
      return { x: 0, y: 100 * n, left: 0, top: 100 * n, width: 100, height: 50, right: 100, bottom: 100 * n + 50, toJSON: () => ({}) } as DOMRect;
    });
    const walk = domWalker().walk('x', 'y');
    expect(keys(walk)).toEqual(['x', 'y']);
    expect(walk!.points).toHaveLength(2);
  });

  it('a wire with no path yet is a straight hop and not settled', () => {
    tree();
    document.querySelector('path[data-to="qa"]')!.setAttribute('d', '');
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const n = Number(this.dataset.n ?? 0);
      return { x: 0, y: 100 * n, left: 0, top: 100 * n, width: 100, height: 50, right: 100, bottom: 100 * n + 50, toJSON: () => ({}) } as DOMRect;
    });
    const walk = domWalker().walk('main', 'qa');
    expect(keys(walk)).toEqual(['main', 'qa']);
    expect(walk!.settled).toBe(false);
  });

  it('samples a wire by its own length, at most 48 points a hop, when the browser measures paths', () => {
    tree();
    const wire = document.querySelector<SVGPathElement>('path[data-to="wf:r1"]')!;
    Object.assign(wire, {
      getTotalLength: () => 10_000,
      getPointAtLength: (at: number) => ({ x: 100, y: 50 + at / 200 }),
    });
    const walk = domWalker().walk('main', 'wf:r1'.replace('wf:r1', 'member'));
    // 48 points from the sampled hop, then the two points of the member's wire (no measuring there).
    expect(walk!.points.length).toBe(MAX_POINTS_PER_HOP + 2);
    expect(walk!.points[1]!.y).toBeGreaterThan(walk!.points[0]!.y);
  });

  it('reads one chain through a cycle without looping', () => {
    mount([{ key: 'a', agent: 'a' }, { key: 'b', agent: 'b' }], [
      { from: 'a', to: 'b', d: 'M0 0V10' },
      { from: 'b', to: 'a', d: 'M0 10V0' },
    ]);
    expect(domWalker().walk('a', 'b')).not.toBeNull();
  });

  it('finds a card by key, to light it', () => {
    tree();
    expect(domWalker().card!('wf:r1')?.getAttribute('data-key')).toBe('wf:r1');
    expect(domWalker().card!('nope')).toBeNull();
  });
});

describe('pathEnds', () => {
  it('reads the first and last point of the commands the canvas writes', () => {
    expect(pathEnds('M10 20V100')).toEqual([{ x: 10, y: 20 }, { x: 10, y: 100 }]);
    expect(pathEnds('M0 0V10Q0 18 8 18H92Q100 18 100 26V50')).toEqual([{ x: 0, y: 0 }, { x: 100, y: 50 }]);
    expect(pathEnds('M5 5C5 20 90 20 90 40')).toEqual([{ x: 5, y: 5 }, { x: 90, y: 40 }]);
    expect(pathEnds('M1.5 -2.5L30 4')).toEqual([{ x: 1.5, y: -2.5 }, { x: 30, y: 4 }]);
  });

  it('gives null for what it cannot read', () => {
    expect(pathEnds('')).toBeNull();
    expect(pathEnds('M10')).toBeNull();
    expect(pathEnds('M0 0a5 5 0 0 1 5 5')).toBeNull();
  });
});

describe('translation', () => {
  it('reads a 2D matrix and ignores the rest', () => {
    expect(translation('matrix(1, 0, 0, 1, 12, -4)')).toEqual([12, -4]);
    expect(translation('none')).toEqual([0, 0]);
  });
});
