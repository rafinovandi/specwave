import { render } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { App } from './components/App';
import { CrewCanvasView } from './components/CrewCanvas';
import { agent, group, sixWay, stateOf, workflow } from './test/crew';
import { emulateReducedMotion, loadStyles, srcFile } from './test/dom';

// dashboard-shell › Reduced motion honoured (NFR-09, FR-43), task 3.2.
const durations = (el: Element) => {
  const s = getComputedStyle(el);
  return { animation: s.animationDuration, transition: s.transitionDuration };
};

describe('reduced motion', () => {
  it('shell elements animate when motion is allowed (control case)', () => {
    loadStyles();
    const { container } = render(<App />);
    expect(durations(container.querySelector('.sw-btn')!).transition).toBe('120ms');
    expect(durations(container.querySelector('.sw-disclosure')!).transition).toBe('120ms');
    expect(durations(container.querySelector('.sw-icon--chevron')!).transition).toBe('160ms');
  });

  it('Reduced motion preference: computed transition and animation durations are zero', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const { container } = render(<App />);
    const els = [
      ...container.querySelectorAll('.sw-region, .sw-btn, .sw-disclosure, .sw-icon--chevron'),
    ];
    expect(els.length).toBeGreaterThan(10);
    for (const el of els) {
      const d = durations(el);
      expect(d.animation, el.className.toString()).toMatch(/^0s(, 0s)*$/);
      expect(d.transition, el.className.toString()).toMatch(/^0s(, 0s)*$/);
    }
  });
});

// crew-canvas-zoom › Zoom and pan without motion (NFR-09, FR-39), task 3.6: no transition on the viewport, the sizer, or the stage.
describe('crew canvas zoom has no motion', () => {
  const zero = /^(0s(, 0s)*)?$/;
  for (const pref of ['no-preference', 'reduce'] as const) {
    it(`the viewport, sizer, and stage have no transition or animation (${pref})`, () => {
      emulateReducedMotion(pref);
      loadStyles();
      const { container } = render(<CrewCanvasView state={sixWay()} />);
      for (const sel of ['.sw-crew__scroll', '.sw-crew__sizer', '.sw-crew__stage']) {
        const el = container.querySelector(sel)!;
        expect(el, sel).not.toBeNull();
        const d = durations(el);
        expect(d.transition, sel).toMatch(zero);
        expect(d.animation, sel).toMatch(zero);
        expect(getComputedStyle(el).transitionProperty, sel).not.toMatch(/transform|width|height/);
      }
    });
  }

  it('no smooth scrolling anywhere in the components', async () => {
    const { readdirSync, readFileSync } = await import('node:fs');
    const { join } = await import('node:path');
    const dir = join(import.meta.dirname, 'components');
    for (const f of readdirSync(dir).filter((n) => /\.(tsx?|css)$/.test(n) && !/\.test\./.test(n))) {
      expect(readFileSync(join(dir, f), 'utf8'), f).not.toMatch(/behavior:\s*['"]smooth['"]|scroll-behavior:\s*smooth/);
    }
  });
});

// crew-card-liveliness › Running cards animate (FR-30, FR-85, NFR-09): three CSS animations on a running card,
// none on any other status, none under reduced motion, and the word and icon stay.
describe('running crew card motion', () => {
  const crew = (status: 'running' | 'blocked' | 'done', paused = false) =>
    stateOf({
      agents: [
        agent('main', { status: 'done' }),
        agent('a1', { type: 'coder', status, paused, activity: 'go test ./...' }),
        agent('r1', { type: 'tester', group: 'r1', status, paused }),
        agent('r2', { type: 'tester', group: 'r1', status, paused }),
      ],
      groups: [group('r1', ['r1', 'r2'], { type: 'tester' })],
    });
  const marks = (root: ParentNode, sel: string) => [...root.querySelectorAll(`${sel} .sw-agent__mark i`)];

  it('motion allowed: the mark squares twinkle in a stagger, and the ring turns', () => {
    emulateReducedMotion('no-preference');
    loadStyles();
    const { container } = render(<CrewCanvasView state={crew('running')} />);
    for (const sel of ['[data-agent="a1"]', '[data-testid="run-card"]']) {
      const squares = marks(container, sel);
      expect(squares.length, sel).toBeGreaterThanOrEqual(6);
      for (const el of squares) {
        const s = getComputedStyle(el);
        expect(s.animationName, sel).toBe('sw-twinkle');
        expect(s.animationDuration, sel).toBe('1.6s');
        expect(s.animationIterationCount, sel).toBe('infinite');
      }
      expect(squares.slice(0, 6).map((el) => getComputedStyle(el).animationDelay || '0s')).toEqual(['0s', '120ms', '240ms', '360ms', '480ms', '600ms']);
    }
    const ring = container.querySelector('[data-agent="a1"] .sw-status__ring')!;
    expect(getComputedStyle(ring).animationName).toBe('sw-spin');
    expect(getComputedStyle(ring).animationDuration).toBe('1s');
    expect(getComputedStyle(ring).display).not.toBe('none');
  });

  it('a running workflow card twinkles its three-bar mark, and a settled one does not', () => {
    emulateReducedMotion('no-preference');
    loadStyles();
    const wf = (status: 'running' | 'done') => stateOf({ agents: [agent('main')], workflows: [workflow('w1', [], { status })] });
    const bars = (c: Element) => [...c.querySelectorAll('[data-testid="workflow-card"] .sw-wfrun__mark i')].map((el) => getComputedStyle(el).animationName);
    const first = render(<CrewCanvasView state={wf('running')} />);
    expect(bars(first.container)).toEqual(['sw-twinkle', 'sw-twinkle', 'sw-twinkle']);
    first.unmount();
    const second = render(<CrewCanvasView state={wf('done')} />);
    expect(bars(second.container)).not.toContain('sw-twinkle');
  });

  it('a running card still shows the word Running and the running icon', () => {
    emulateReducedMotion('no-preference');
    loadStyles();
    const { container } = render(<CrewCanvasView state={crew('running')} />);
    const badge = container.querySelector('[data-agent="a1"] [data-testid="status-badge"]')!;
    expect(badge.textContent).toBe('Running');
    expect(badge.querySelector('svg path')!.getAttribute('d')).toBe('M8 5.5v13l10-6.5z');
  });

  it('Reduced motion: the mark, ring, and band have no running animation, and the word and icon stay', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const { container } = render(<CrewCanvasView state={crew('running')} />);
    for (const el of marks(container, '[data-status="running"]')) {
      expect(getComputedStyle(el).animationName).toBe('none');
      expect(getComputedStyle(el).animationDuration).toMatch(/^0s(, 0s)*$/);
    }
    for (const ring of container.querySelectorAll('.sw-status__ring')) expect(getComputedStyle(ring).display).toBe('none');
    const badge = container.querySelector('[data-agent="a1"] [data-testid="status-badge"]')!;
    expect(badge.textContent).toBe('Running');
    expect(badge.querySelector('svg')).not.toBeNull();
  });

  it('the activity band is a pseudo-element on a running card only, hidden under reduced motion', () => {
    const css = srcFile('components/crew.css');
    const band = /:is\(\.sw-agent, \.sw-run\)\[data-status='running'\] :is\(\.sw-agent__act, \.sw-run__act\)::after \{([^}]*)\}/;
    const rule = band.exec(css)![1]!;
    expect(rule).toMatch(/z-index:\s*-1/);
    expect(rule).toMatch(/animation-name:\s*sw-band/);
    expect(rule).toMatch(/animation-duration:\s*2\.4s/);
    expect(rule).toMatch(/color-mix\(in srgb, var\(--ac\) 14%, transparent\)/);
    expect(css).toMatch(/\.sw-agent__act \{[^}]*isolation:\s*isolate/);
    const reduce = /@media \(prefers-reduced-motion: reduce\) \{([\s\S]*?)\n\}\n/.exec(css.slice(css.indexOf('The global reduced-motion rule leaves')))![1]!;
    expect(reduce).toMatch(/__act\)::after \{[^}]*display:\s*none/);
    expect(reduce).toMatch(/\.sw-status__ring \{[^}]*display:\s*none/);
    // Only opacity and transform are animated.
    const keyframes = [...css.matchAll(/@keyframes (sw-twinkle|sw-spin|sw-band) \{([\s\S]*?)\n\}\n/g)].map((m) => m[2]!);
    expect(keyframes).toHaveLength(3);
    for (const k of keyframes) for (const m of k.matchAll(/^\s+([a-z-]+):/gm)) expect(['opacity', 'transform']).toContain(m[1]);
  });

  it.each([
    ['blocked', false],
    ['done', false],
    ['running', true],
  ] as const)('a %s card (paused: %s) animates nothing', (status, paused) => {
    emulateReducedMotion('no-preference');
    loadStyles();
    const { container } = render(<CrewCanvasView state={crew(status, paused)} />);
    for (const el of marks(container, '[data-agent="a1"]')) expect(getComputedStyle(el).animationName).not.toBe('sw-twinkle');
    for (const el of marks(container, '[data-testid="run-card"]')) expect(getComputedStyle(el).animationName).not.toBe('sw-twinkle');
    expect(container.querySelector('.sw-status__ring')).toBeNull();
  });

  it('nothing animates without a layout cost: no script animation in the card components', async () => {
    const { readFileSync } = await import('node:fs');
    const { join } = await import('node:path');
    for (const f of ['AgentCard.tsx', 'RunCard.tsx']) {
      expect(readFileSync(join(import.meta.dirname, 'components', f), 'utf8'), f).not.toMatch(/requestAnimationFrame|\.animate\(|setInterval/);
    }
  });
});
