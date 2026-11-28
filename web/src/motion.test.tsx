import { render } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { App } from './components/App';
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
