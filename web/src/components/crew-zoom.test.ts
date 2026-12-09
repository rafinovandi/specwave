import { describe, expect, it } from 'vitest';
import { clamp, fitLevel, MAX, MIN, reveal, settle, STEPS, stepDown, stepUp, wheelFactor, zoomAt } from './crew-zoom';

// crew-canvas-zoom › task 2.1: the pure zoom maths (design D2).
describe('range and steps', () => {
  it('keeps the level between 25% and 200%', () => {
    expect([MIN, MAX]).toEqual([0.25, 2]);
    expect(clamp(0.1)).toBe(0.25);
    expect(clamp(5)).toBe(2);
    expect(clamp(1.3)).toBe(1.3);
    expect(clamp(Number.NaN)).toBe(1);
    expect(settle(0.123456789)).toBe(0.25);
    expect(settle(0.8333333)).toBe(0.8333);
  });

  it('steps from a ladder level to the next rung', () => {
    expect(stepUp(1)).toBe(1.1);
    expect(stepDown(1)).toBe(0.9);
    expect(stepUp(0.25)).toBe(0.33);
    expect(stepDown(2)).toBe(1.75);
  });

  it('steps from a level between rungs to the next rung in that direction', () => {
    expect(stepUp(0.83)).toBe(0.9);
    expect(stepDown(0.83)).toBe(0.75);
    expect(stepUp(1.6)).toBe(1.75);
    expect(stepDown(1.6)).toBe(1.5);
  });

  it('stops at the limits', () => {
    expect(stepUp(2)).toBe(2);
    expect(stepUp(1.9999)).toBe(2);
    expect(stepDown(0.25)).toBe(0.25);
    expect(stepDown(0.2)).toBe(0.25);
    expect(STEPS[0]).toBe(MIN);
    expect(STEPS[STEPS.length - 1]).toBe(MAX);
  });
});

describe('wheelFactor', () => {
  it('zooms in for a turn away from the viewer and out for a turn towards it', () => {
    expect(wheelFactor(-30, 0)).toBeGreaterThan(1);
    expect(wheelFactor(30, 0)).toBeLessThan(1);
    expect(wheelFactor(0, 0)).toBe(1);
  });

  it('counts lines as 16 px and pages as 800 px, and limits one event to 60 px', () => {
    expect(wheelFactor(1, 1)).toBeCloseTo(wheelFactor(16, 0), 10);
    expect(wheelFactor(1, 2)).toBeCloseTo(wheelFactor(60, 0), 10);
    expect(wheelFactor(500, 0)).toBeCloseTo(Math.exp(-0.12), 10);
    expect(wheelFactor(-500, 0)).toBeCloseTo(Math.exp(0.12), 10);
  });

  it('ignores a delta that is not a number', () => {
    expect(wheelFactor(Number.NaN, 0)).toBe(1);
  });
});

describe('zoomAt', () => {
  it('keeps the content point under the anchor within half a pixel', () => {
    for (const [level, next, anchor, scroll, offset] of [
      [1, 1.5, 300, 120, 24],
      [1, 0.5, 410, 0, 24],
      [0.5, 2, 77, 40, 24],
      [2, 0.25, 500, 900, 24],
    ] as const) {
      const before = (scroll + anchor - offset) / level;
      const s2 = zoomAt(level, next, anchor, scroll, offset);
      expect((s2 + anchor - offset) / next).toBeCloseTo(before, 6);
      expect(Math.abs((before * next + offset - s2) - anchor)).toBeLessThan(0.5);
    }
  });

  it('follows a content offset that changes with the level (a centred sizer)', () => {
    const s2 = zoomAt(1, 0.5, 200, 0, 24, 24 + 250);
    expect((s2 + 200 - 274) / 0.5).toBeCloseTo((0 + 200 - 24) / 1, 6);
  });

  it('is the identity when the level does not change', () => {
    expect(zoomAt(1.25, 1.25, 321, 77, 24)).toBeCloseTo(77, 8);
  });
});

describe('fitLevel', () => {
  it('fits a large crew at the largest level that shows all of it', () => {
    expect(fitLevel(2000, 800, 1000, 600)).toBeCloseTo(0.5, 8);
    expect(fitLevel(1000, 1200, 1000, 600)).toBeCloseTo(0.5, 8);
  });

  it('is 1 for a crew that already fits, never larger', () => {
    expect(fitLevel(400, 300, 1000, 600)).toBe(1);
  });

  it('is 0.25 for a crew too large even at 25%', () => {
    expect(fitLevel(9000, 9000, 1000, 600)).toBe(0.25);
  });

  it('reads an empty or unmeasured crew as 1', () => {
    expect(fitLevel(0, 0, 1000, 600)).toBe(1);
    expect(fitLevel(1000, 500, 0, 0)).toBe(1);
  });
});

describe('reveal', () => {
  const view = { left: 100, top: 100, right: 600, bottom: 400 };

  it('does not move for a card inside the view', () => {
    expect(reveal({ left: 150, top: 150, right: 300, bottom: 250 }, view)).toEqual({ dx: 0, dy: 0 });
  });

  it('moves by the smallest amount for a card off each side', () => {
    expect(reveal({ left: 50, top: 150, right: 200, bottom: 250 }, view)).toEqual({ dx: -58, dy: 0 });
    expect(reveal({ left: 500, top: 150, right: 700, bottom: 250 }, view)).toEqual({ dx: 108, dy: 0 });
    expect(reveal({ left: 150, top: 20, right: 300, bottom: 80 }, view)).toEqual({ dx: 0, dy: -88 });
    expect(reveal({ left: 150, top: 380, right: 300, bottom: 480 }, view)).toEqual({ dx: 0, dy: 88 });
  });

  it('shows the top-left corner of a card larger than the view', () => {
    expect(reveal({ left: 300, top: 250, right: 1300, bottom: 1250 }, view)).toEqual({ dx: 192, dy: 142 });
    expect(reveal({ left: -500, top: -500, right: 900, bottom: 900 }, view)).toEqual({ dx: -608, dy: -608 });
  });

  it('honours the margin argument', () => {
    expect(reveal({ left: 95, top: 150, right: 300, bottom: 250 }, view, 0)).toEqual({ dx: -5, dy: 0 });
  });
});
