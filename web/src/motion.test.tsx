import { render } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { App } from './components/App';
import { CrewCanvasView } from './components/CrewCanvas';
import { sixWay } from './test/crew';
import { emulateReducedMotion, loadStyles } from './test/dom';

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
