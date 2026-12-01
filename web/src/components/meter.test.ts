import { describe, expect, it } from 'vitest';
import { meterLevel, meterPercent, meterVisible } from './meter';

// crew-canvas › Peak context meter (FR-51, FR-52), task 2.2.
const W = 200_000;

describe('meterLevel', () => {
  it.each([
    { pct: 79, peak: 158_000, level: 'ok' },
    { pct: 80, peak: 160_000, level: 'warning' },
    { pct: 82, peak: 164_000, level: 'warning' },
    { pct: 94, peak: 188_000, level: 'warning' },
    { pct: 95, peak: 190_000, level: 'critical' },
    { pct: 100, peak: 200_000, level: 'critical' },
  ] as const)('$pct% of the window is $level', ({ peak, level }) => {
    expect(meterLevel(peak, W)).toBe(level);
  });

  it('does not round 79.9999% up into warning, nor 94.9999% up into critical', () => {
    expect(meterLevel(159_999, W)).toBe('ok');
    expect(meterLevel(189_999, W)).toBe('warning');
  });

  it('is unknown without a window', () => {
    expect(meterLevel(150, 0)).toBe('unknown');
    expect(meterLevel(150, -1)).toBe('unknown');
    expect(meterLevel(150, Number.NaN)).toBe('unknown');
  });

  it('a peak above the window is critical', () => {
    expect(meterLevel(250_000, W)).toBe('critical');
  });
});

describe('meterVisible and meterPercent', () => {
  it('hides the meter for no data, never zero', () => {
    expect(meterVisible(0)).toBe(false);
    expect(meterVisible(-5)).toBe(false);
    expect(meterVisible(1)).toBe(true);
  });

  it('rounds the percentage down and clamps the bar', () => {
    expect(meterPercent(159_999, W)).toBe(79);
    expect(meterPercent(160_000, W)).toBe(80);
    expect(meterPercent(250_000, W)).toBe(100);
    expect(meterPercent(10, 0)).toBe(0);
  });
});
